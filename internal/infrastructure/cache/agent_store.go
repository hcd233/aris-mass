package cache

import (
	"context"
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/command"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/query"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/redis/go-redis/v9"
)

//go:embed agent_catalog.lua
var catalogLua string

var catalogScript = newAgentScript(catalogLua)

// 只在装载脚本时注入编译期数字，所有入口与客户端沿用同一组协议边界。
func newAgentScript(body string) *redis.Script {
	limits := fmt.Sprintf(
		agentLuaLimits,
		(constant.AgentOfflineSeconds * time.Second).Milliseconds(),
		constant.AgentMaxRunning,
		constant.AgentStageTTL/time.Second,
		constant.AgentMaxMachines,
	)
	return redis.NewScript(limits + expireLua + body)
}

type AgentStore struct {
	client  *redis.Client
	readers chan struct{}
}

func NewAgentStore(client *redis.Client) *AgentStore {
	options := client.Options()
	size := options.PoolSize
	if options.MaxActiveConns > 0 {
		size = min(size, options.MaxActiveConns)
	}
	// 等待事件的长连接最多占一半，给普通请求和上行事件留出余量。
	return &AgentStore{client: client, readers: make(chan struct{}, size/2)}
}

func agentPrefix(user uint) string { return fmt.Sprintf(constant.AgentUserKeyTemplate, user) }

func machineKeys(prefix, id string) []string {
	return []string{prefix + "machines", fmt.Sprintf(constant.AgentMachineKeyTemplate, prefix, id)}
}

// 设备写入脚本的最后一个键固定为同一用户槽的撤权标记，包括候选目录的二次提交。
func deviceKeys(a port.Actor, extra ...string) []string {
	keys := append(machineKeys(agentPrefix(a.UserID), a.MachineID), extra...)
	return append(keys, fmt.Sprintf(constant.AgentRevokedKeyTemplate, a.UserID, a.APIKeyID))
}

func (s *AgentStore) agentRun(ctx context.Context, script *redis.Script, keys, args []string) ([]string, error) {
	return agentResult(script.Run(ctx, s.client, keys, args))
}

func agentResult(cmd *redis.Cmd) ([]string, error) {
	out, err := cmd.StringSlice()
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrInternal, err, "agent store")
	}
	switch out[0] {
	case agentMissing:
		return nil, ierr.ErrDataNotExists
	case agentInvalid:
		return nil, ierr.ErrBadRequest
	case agentDenied:
		return nil, ierr.ErrNoPermission
	case agentConflict:
		return nil, ierr.ErrResourceLocked
	case agentDuplicate:
		return nil, ierr.ErrDataExists
	case agentLimited:
		return nil, ierr.ErrTooManyRequests
	}
	return out, nil
}

func (s *AgentStore) Register(ctx context.Context, a port.Actor, in wire.RegisterInput) (wire.RegisterResult, error) {
	var result wire.RegisterResult
	if err := command.ValidateRegister(a, in); err != nil {
		return result, err
	}
	machine := wire.Machine{
		MachineID: a.MachineID, Name: in.Name, OS: in.OS, Arch: in.Arch, Version: in.Version,
		Harnesses: []wire.Harness{}, ActiveTasks: []wire.TaskSummary{},
	}
	if in.ProtocolVersion == constant.AgentProtocolV2 {
		machine.ProtocolVersion = in.ProtocolVersion
	}
	info, err := sonic.MarshalString(machine)
	if err != nil {
		return result, ierr.ErrBadRequest
	}
	keys := deviceKeys(a)
	args := []string{agentRegister, a.MachineID, in.BootID, strconv.FormatUint(uint64(a.APIKeyID), agentDecimal),
		info, strconv.Itoa(in.ProtocolVersion)}
	out, err := s.agentRun(ctx, catalogScript, keys, args)
	if err != nil {
		return result, err
	}
	result = wire.RegisterResult{
		MachineID:        a.MachineID,
		HeartbeatSeconds: constant.AgentHeartbeatSeconds,
		OfflineSeconds:   constant.AgentOfflineSeconds,
	}
	result.ServerTime, result.CatalogRevisions, err = agentClock(out)
	return result, err
}

func agentClock(out []string) (time.Time, map[string]int64, error) {
	now, err := strconv.ParseInt(out[1], agentDecimal, agentIntBits)
	if err != nil {
		return time.Time{}, nil, ierr.ErrInternal
	}
	revisions := map[string]int64{}
	for i, h := range []string{enum.AgentHarnessCodex, enum.AgentHarnessPi} {
		var rev int64
		if out[i+2] != "" {
			rev, err = strconv.ParseInt(out[i+2], agentDecimal, agentIntBits)
			if err != nil {
				return time.Time{}, nil, ierr.ErrInternal
			}
		}
		revisions[h] = rev
	}
	return time.UnixMilli(now).UTC(), revisions, nil
}

func (s *AgentStore) Machines(ctx context.Context, a port.Actor) (wire.MachineList, error) {
	list := wire.MachineList{Machines: []wire.Machine{}}
	if a.UserID == 0 {
		return list, ierr.ErrUnauthorized
	}
	prefix := agentPrefix(a.UserID)
	ids, err := s.client.ZRevRange(ctx, prefix+"machines", 0, constant.AgentMaxMachines-1).Result()
	if err != nil {
		return list, ierr.Wrap(ierr.ErrInternal, err, "agent machines")
	}
	for batch := range slices.Chunk(ids, agentMachineBatch) {
		cmds, err := s.machineBatch(ctx, prefix, batch)
		if err != nil {
			return wire.MachineList{}, err
		}
		if err := appendMachines(&list, cmds); err != nil {
			return wire.MachineList{}, err
		}
	}
	return list, nil
}

// 每台设备仍在一条脚本内结算到期任务，但每批只需一次 Redis 往返。
func (s *AgentStore) machineBatch(ctx context.Context, prefix string, ids []string) ([]*redis.Cmd, error) {
	pipe := s.client.Pipeline()
	cmds := make([]*redis.Cmd, len(ids))
	for attempt := range 2 {
		for i, id := range ids {
			cmds[i] = catalogScript.EvalSha(ctx, pipe, machineKeys(prefix, id), agentMachine, id)
		}
		_, err := pipe.Exec(ctx)
		if err == nil {
			break
		}
		// Pipeline 只排队，Script.Run 无法在入队时检测 NOSCRIPT。
		if attempt > 0 || !redis.HasErrorPrefix(err, agentNoScript) {
			return nil, ierr.Wrap(ierr.ErrInternal, err, "read agent machines")
		}
		if err := catalogScript.Load(ctx, s.client).Err(); err != nil {
			return nil, ierr.Wrap(ierr.ErrInternal, err, "load agent catalog script")
		}
	}
	return cmds, nil
}

func appendMachines(list *wire.MachineList, cmds []*redis.Cmd) error {
	for _, cmd := range cmds {
		out, err := agentResult(cmd)
		if err == ierr.ErrDataNotExists {
			continue
		}
		if err != nil {
			return err
		}
		var m wire.Machine
		seen, err := strconv.ParseInt(out[2], agentDecimal, agentIntBits)
		if err != nil || sonic.UnmarshalString(out[1], &m) != nil {
			return ierr.ErrInternal
		}
		m.LastSeenAt = time.UnixMilli(seen).UTC()
		m.Online = out[3] == agentTrue
		for i := 4; i < agentMachineFields; i += 2 {
			if out[i] == "" {
				continue
			}
			var h wire.Harness
			if sonic.UnmarshalString(out[i], &h) != nil {
				return ierr.ErrInternal
			}
			h.Status = out[i+1]
			m.Harnesses = append(m.Harnesses, h)
		}
		for _, data := range out[agentMachineFields:] {
			task, err := taskSummary(data)
			if err != nil {
				return err
			}
			m.ActiveTasks = append(m.ActiveTasks, task)
		}
		list.Machines = append(list.Machines, m)
	}
	return nil
}

func (s *AgentStore) Catalog(ctx context.Context, a port.Actor, in wire.CatalogQuery) (wire.CatalogPage, error) {
	var page wire.CatalogPage
	if err := query.ValidateCatalog(a, in); err != nil {
		return page, err
	}
	prefix := agentPrefix(a.UserID)
	keys := append(machineKeys(prefix, in.MachineID), fmt.Sprintf(constant.AgentCatalogKeyTemplate, prefix, in.MachineID, in.Harness, in.CatalogID))
	out, err := s.agentRun(ctx, catalogScript, keys, []string{agentPage, in.MachineID, in.Harness, strconv.Itoa(in.Part)})
	if err != nil {
		return page, err
	}
	if sonic.UnmarshalString(out[1], &page) != nil {
		return page, ierr.ErrInternal
	}
	page.CatalogID = in.CatalogID
	for i := range page.Sessions {
		page.Sessions[i].UpdatedAt = page.Sessions[i].UpdatedAt.UTC()
	}
	return page, nil
}
