package cache

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/query"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/util"
	"github.com/redis/go-redis/v9"
)

//go:embed agent_replay.lua
var replayLua string

var replayScript = redis.NewScript(expireLua + replayLua)

func (s *AgentStore) Task(ctx context.Context, a port.Actor, id string) (wire.TaskSummary, error) {
	keys, args, err := s.replayArgs(ctx, a, wire.StreamQuery{ID: id})
	if err != nil {
		return wire.TaskSummary{}, err
	}
	return s.replaySummary(ctx, keys, args)
}

func (s *AgentStore) Latest(ctx context.Context, a port.Actor, in wire.Target) (*wire.TaskSummary, error) {
	if err := query.ValidateLatest(a, in); err != nil {
		return nil, err
	}
	keys := machineKeys(agentPrefix(a.UserID), in.MachineID)
	args := []string{agentLatest, in.MachineID, in.Harness, in.WorkspaceID, in.SessionID}
	out, err := s.agentRun(ctx, replayScript, keys, args)
	if err != nil || len(out) == 1 {
		return nil, err
	}
	task, err := taskSummary(out[1])
	if err != nil {
		return nil, err
	}
	return &task, nil
}

// 机器只从当前用户的任务记录获取，脚本内再核对读取权限。
func (s *AgentStore) replayArgs(ctx context.Context, a port.Actor, in wire.StreamQuery) (keys, args []string, err error) {
	if err := query.ValidateStream(a, in); err != nil {
		return nil, nil, err
	}
	prefix := agentPrefix(a.UserID)
	key := fmt.Sprintf(constant.AgentTaskKeyTemplate, prefix, in.ID)
	id, err := s.client.HGet(ctx, key, agentMachineID).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil, ierr.ErrDataNotExists
	}
	if err != nil {
		return nil, nil, ierr.Wrap(ierr.ErrInternal, err, "agent replay")
	}
	return machineKeys(prefix, id), []string{agentTask, id, in.ID, strconv.FormatInt(in.After, agentDecimal)}, nil
}

func (s *AgentStore) replaySummary(ctx context.Context, keys, args []string) (wire.TaskSummary, error) {
	out, err := s.agentRun(ctx, replayScript, keys, args)
	if err != nil {
		return wire.TaskSummary{}, err
	}
	return taskSummary(out[1])
}

// AcquireReader 在同一次原子检查中校验游标并登记订阅。释放名额不影响正在执行的任务。
func (s *AgentStore) AcquireReader(ctx context.Context, a port.Actor, in wire.StreamQuery, ttl time.Duration) (func(), error) {
	keys, args, err := s.replayArgs(ctx, a, in)
	if err != nil {
		return nil, err
	}
	select {
	case s.readers <- struct{}{}:
	default:
		// 本机满额也先核实读取权限和在线状态，不登记新读者。
		if _, err := s.agentRun(ctx, replayScript, keys, args); err != nil {
			return nil, err
		}
		return nil, ierr.ErrTooManyRequests
	}
	token := uuid.NewString()
	args[0] = agentSubscribe
	args = append(args, token, strconv.FormatInt(ttl.Milliseconds(), agentDecimal), strconv.Itoa(agentReaderLimit))
	cleanup := util.CopyContextValues(ctx)
	releaseReader := func() {
		<-s.readers
		release, cancel := context.WithTimeout(cleanup, agentReaderCleanup)
		defer cancel()
		// 连接断开时仍尝试立即回收，Redis 不可用时由订阅 TTL 兜底。
		s.client.ZRem(release, agentPrefix(a.UserID)+"readers", token)
	}
	if _, err := s.agentRun(ctx, replayScript, keys, args); err != nil {
		// 回执丢失时 Redis 可能已登记本次订阅，仅回收自己的令牌。
		releaseReader()
		return nil, err
	}
	return releaseReader, nil
}

// Read 首次回放及追尾共用 Redis Stream ID，单次等待有界，避免断线后长期占用连接。
func (s *AgentStore) Read(ctx context.Context, a port.Actor, in wire.StreamQuery) ([]wire.StreamEvent, error) {
	keys, args, err := s.replayArgs(ctx, a, in)
	if err != nil {
		return nil, err
	}
	task, err := s.replaySummary(ctx, keys, args)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf(constant.AgentEventsKeyTemplate, agentPrefix(a.UserID), in.ID)
	read := &redis.XReadArgs{Streams: []string{key, args[3] + "-0"}, Count: agentReadBatch, Block: -1}
	if in.After == task.LastSeq {
		if task.State != enum.AgentStateRunning && task.State != enum.AgentStateQueued {
			return nil, nil
		}
		read.Block = agentReadBlock
	}
	for {
		streams, readErr := s.client.XRead(ctx, read).Result()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if readErr != nil && !errors.Is(readErr, redis.Nil) {
			return nil, ierr.Wrap(ierr.ErrInternal, readErr, "agent read")
		}
		// XREAD 可能已拿到随后被归档的正文。返回给写入器之前一定要复核。
		current, err := s.replaySummary(ctx, keys, args)
		if err != nil {
			return nil, err
		}
		if len(streams) > 0 {
			return decodeReplay(streams[0].Messages, in, current.LastSeq)
		}
		if read.Block < 0 || current.LastSeq == in.After {
			return []wire.StreamEvent{}, nil
		}
		// 等待结束后的结算可能刚好写入中断终态，从原游标立即再取一次。
		read.Block = -1
	}
}

func decodeReplay(messages []redis.XMessage, in wire.StreamQuery, last int64) ([]wire.StreamEvent, error) {
	events := make([]wire.StreamEvent, len(messages))
	for i, item := range messages {
		event := &events[i]
		data, ok := item.Values["data"].(string)
		if !ok || sonic.UnmarshalString(data, event) != nil {
			return nil, ierr.ErrInternal
		}
		seq := in.After + int64(i) + 1
		if event.TaskID != in.ID || event.Seq != seq || seq > last || item.ID != strconv.FormatInt(seq, agentDecimal)+"-0" {
			return nil, ierr.ErrInternal
		}
	}
	return events, nil
}
