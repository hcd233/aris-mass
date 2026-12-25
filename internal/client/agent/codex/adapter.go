// Package codex 通过独占 app-server 的标准流访问原生会话。
package codex

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

type adapter struct{ binary string }

func New(binary string) native.Adapter { return &adapter{binary: binary} }

// 0.180 系列已实测 paginated / full、恢复、命名和归档。旧版本无 includeTurns 回退。
var versionPattern = regexp.MustCompile(versionExpression)

func protocolVersion(agent string) string {
	parts := versionPattern.FindStringSubmatch(agent)
	if parts == nil {
		return emptyField
	}
	return parts[versionCapture]
}

func (r *rpc) writable() bool {
	parts := strings.SplitN(r.version, versionSeparator, versionComponents)
	minor, err := strconv.Atoi(parts[minorIndex])
	return r.provider != emptyField && err == nil && parts[majorIndex] == knownMajor && minor >= knownMinor
}

type thread struct {
	ID          string                 `json:"id"`
	CWD         string                 `json:"cwd"`
	Name        string                 `json:"name"`
	UpdatedAt   int64                  `json:"updatedAt"`
	Source      sonic.NoCopyRawMessage `json:"source"`
	Parent      string                 `json:"parentThreadId"`
	Provider    string                 `json:"modelProvider"`
	HistoryMode string                 `json:"historyMode"`
	Archived    bool                   `json:"archived"`
	Ephemeral   bool                   `json:"ephemeral"`
	Status      struct {
		Type string `json:"type"`
	} `json:"status"`
}

var sources = []string{sourceCLI, sourceVSCode, sourceAppServer}

func (t thread) visible() bool {
	var source string
	internal := t.Archived || t.Ephemeral || t.Parent != emptyField
	return !internal && sonic.Unmarshal(t.Source, &source) == nil && slices.Contains(sources, source)
}

func (t thread) canWrite(provider string) error {
	if t.Status.Type == threadActive {
		return native.ErrBusy
	}
	if t.Provider != provider || (t.Status.Type != threadIdle && t.Status.Type != threadUnloaded) {
		return native.ErrUnsupported
	}
	return nil
}

func (a *adapter) Scan(ctx context.Context, cwd string) (native.Snapshot, error) {
	if a.binary == emptyField {
		return native.Snapshot{Status: enum.AgentStatusMissing}, nil
	}
	r, err := open(ctx, a.binary, cmp.Or(cwd, fallbackCWD))
	if err != nil {
		return native.Snapshot{}, err
	}
	defer r.close()
	snapshot := native.Snapshot{
		Status: enum.AgentStatusReady, Binary: a.binary, Version: r.version,
		Capabilities: []string{enum.AgentActionHistory},
	}
	write := r.writable()
	if write {
		snapshot.Capabilities = append(snapshot.Capabilities,
			enum.AgentActionCreate, enum.AgentActionSend, enum.AgentActionRename, enum.AgentActionArchive)
	}
	err = r.list(ctx, emptyField, func(t thread) {
		if !t.visible() {
			return
		}
		if strings.TrimSpace(t.ID) == emptyField || !filepath.IsAbs(t.CWD) || t.UpdatedAt <= epochSeconds {
			snapshot.Skipped++
			return
		}
		capabilities := []string{enum.AgentActionHistory}
		if !write && t.HistoryMode != paginated {
			capabilities = []string{}
		}
		if write && t.canWrite(r.provider) == nil {
			capabilities = append(capabilities, enum.AgentActionSend, enum.AgentActionRename, enum.AgentActionArchive)
		}
		snapshot.Sessions = append(snapshot.Sessions, native.Session{
			ID: t.ID, CWD: t.CWD, Title: t.Name, UpdatedAt: time.Unix(t.UpdatedAt, noNanoseconds).UTC(),
			Busy: t.Status.Type == threadActive, Capabilities: capabilities,
		})
	})
	if err != nil || snapshot.Skipped > emptyList && len(snapshot.Sessions) == emptyList {
		return native.Snapshot{Status: enum.AgentStatusDegraded, Skipped: snapshot.Skipped}, err
	}
	supported, err := r.probeTurns(ctx, snapshot.Sessions)
	if err != nil {
		return native.Snapshot{Status: enum.AgentStatusDegraded, Skipped: snapshot.Skipped}, err
	}
	if !supported {
		snapshot.Capabilities = slices.DeleteFunc(snapshot.Capabilities, requiresTurns)
		for i := range snapshot.Sessions {
			session := &snapshot.Sessions[i]
			session.Capabilities = slices.DeleteFunc(session.Capabilities, requiresTurns)
		}
	} else if write {
		// 枚举异常时发布空模型表，保留已验证的历史能力。
		models, err := r.models(ctx)
		if ctx.Err() != nil || errors.Is(err, native.ErrApprovalRequired) {
			return native.Snapshot{}, cmp.Or(ctx.Err(), err)
		}
		snapshot.ModelSelection = !errors.Is(err, native.ErrUnsupported)
		snapshot.Models = models
	}
	return snapshot, nil
}

func requiresTurns(action string) bool {
	return action == enum.AgentActionHistory || action == enum.AgentActionCreate || action == enum.AgentActionSend
}

// 每轮扫描重新探测，不跨程序版本缓存能力。空目录用固定非法 ID 区分方法存在与未知方法。
func (r *rpc) probeTurns(ctx context.Context, sessions []native.Session) (bool, error) {
	id := probeThreadID
	for _, session := range sessions {
		if slices.Contains(session.Capabilities, enum.AgentActionHistory) {
			id = session.ID
			break
		}
	}
	result, err := r.call(ctx, turnsList, parameters{ThreadID: id, ItemsView: threadUnloaded, Limit: latestTurnLimit})
	if id == probeThreadID && errors.Is(err, native.ErrTargetChanged) {
		return true, nil
	}
	if errors.Is(err, native.ErrUnsupported) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var turns []turn
	if sonic.Unmarshal(result.Data, &turns) != nil || turns == nil {
		return false, native.ErrNative
	}
	return len(turns) == emptyList || len(turns) == latestTurnLimit &&
		turns[firstTurn].ItemsView == threadUnloaded && len(turns[firstTurn].Items) == emptyList, nil
}

// 显式向所有提供方查询活动线程。单个目标也沿用同一筛选，避免 thread/read 读到已归档的线程。
func (r *rpc) list(ctx context.Context, id string, visit func(thread)) error {
	p := parameters{ModelProviders: &[]string{}, Archived: new(bool), SourceKinds: sources}
	if id != emptyField {
		p.IncludedIDs = []string{id}
	}
	seen := map[string]bool{}
	for range maxCursorPages {
		result, err := r.call(ctx, threadList, p)
		if err != nil {
			return err
		}
		var page []thread
		if sonic.Unmarshal(result.Data, &page) != nil || page == nil {
			return native.ErrUnsupported
		}
		for _, t := range page {
			if id == emptyField || t.ID == id {
				visit(t)
			}
		}
		if result.Next == emptyField {
			return nil
		}
		if seen[result.Next] {
			return native.ErrNative
		}
		seen[result.Next] = true
		p.Cursor = result.Next
	}
	return native.ErrOutputLimit
}

func (r *rpc) verify(t thread, target native.Target, action string) error {
	if !t.visible() || t.ID == emptyField || t.ID != target.NativeID {
		return native.ErrTargetChanged
	}
	if !filepath.IsAbs(t.CWD) || (t.CWD != target.CWD && t.CWD != target.RecordedCWD) {
		return native.ErrTargetChanged
	}
	if action == enum.AgentActionHistory {
		if !r.writable() && t.HistoryMode != paginated {
			return native.ErrUnsupported
		}
		return nil
	}
	if target.Model != nil && t.Provider != target.Model.Provider {
		return native.ErrTargetChanged
	}
	return t.canWrite(r.provider)
}

func (r *rpc) active(ctx context.Context, target native.Target, action string) error {
	var current thread
	var count int
	err := r.list(ctx, target.NativeID, func(t thread) { current = t; count++ })
	if err != nil {
		return err
	}
	if count != uniqueThread {
		return native.ErrTargetChanged
	}
	return r.verify(current, target, action)
}

func (a *adapter) Run(ctx context.Context, target native.Target, in wire.TaskInput, emit func(wire.Event) error) error {
	if err := target.Check(in); err != nil {
		return err
	}
	if target.Harness != enum.AgentHarnessCodex {
		return native.ErrUnsupported
	}
	if path, err := filepath.EvalSymlinks(a.binary); err != nil || path != target.Binary {
		return native.ErrTargetChanged
	}
	cwd := target.CWD
	if target.DirInfo == nil {
		cwd = fallbackCWD
	}
	r, err := open(ctx, target.Binary, cwd)
	if err != nil {
		return err
	}
	defer r.close()
	if target.Model != nil && (!r.writable() || r.provider != target.Model.Provider) {
		return native.ErrTargetChanged
	}
	if in.Action != enum.AgentActionHistory && !r.writable() {
		return native.ErrUnsupported
	}
	if in.Action != enum.AgentActionCreate {
		if err := r.active(ctx, target, in.Action); err != nil {
			return err
		}
	}
	done := wire.Event{Type: enum.AgentEventDone, SessionID: in.SessionID}
	switch in.Action {
	case enum.AgentActionArchive:
		err = r.archive(ctx, target.NativeID)
	case enum.AgentActionRename:
		done.Title = in.Title
		err = r.rename(ctx, target, in.Title)
	case enum.AgentActionHistory:
		err = r.baseline(ctx, target, in, emit)
	case enum.AgentActionCreate, enum.AgentActionSend:
		record := target.RecordRoutedModel
		target.RecordRoutedModel = func(name string) {
			done.RoutedModel = name
			if record != nil {
				record(name)
			}
		}
		done.SessionID, err = r.generate(ctx, target, in, emit)
		done.Title = in.Title
	default:
		return native.ErrUnsupported
	}
	if err != nil {
		return cmp.Or(ctx.Err(), err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return emit(done)
}

func (r *rpc) rename(ctx context.Context, target native.Target, name string) error {
	p := parameters{ThreadID: target.NativeID, Name: name}
	if _, err := r.call(ctx, threadName, p); err != nil {
		return err
	}
	result, err := r.call(ctx, threadRead, parameters{ThreadID: target.NativeID})
	if err != nil {
		return err
	}
	if err := r.verify(result.Thread, target, enum.AgentActionRename); err != nil {
		return err
	}
	if result.Thread.Name != name {
		return native.ErrNative
	}
	return nil
}

func (r *rpc) archive(ctx context.Context, id string) error {
	if _, err := r.call(ctx, threadArchive, parameters{ThreadID: id}); err != nil {
		return err
	}
	active := false
	if err := r.list(ctx, id, func(thread) { active = true }); err != nil {
		return err
	}
	if active {
		return native.ErrNative
	}
	return nil
}

func (r *rpc) create(ctx context.Context, target native.Target) (string, error) {
	result, err := r.call(ctx, threadStart, parameters{CWD: target.CWD})
	if err != nil {
		return emptyField, err
	}
	target.NativeID = result.Thread.ID
	if err := r.verify(result.Thread, target, enum.AgentActionCreate); err != nil {
		return emptyField, err
	}
	if result.Provider != r.provider {
		if target.Model != nil {
			return emptyField, native.ErrTargetChanged
		}
		return emptyField, native.ErrUnsupported
	}
	return target.NativeID, nil
}

func (r *rpc) generate(ctx context.Context, target native.Target, in wire.TaskInput, emit func(wire.Event) error) (string, error) {
	sessionID := in.SessionID
	id := target.NativeID
	if in.Action == enum.AgentActionCreate {
		var err error
		id, err = r.create(ctx, target)
		if err != nil {
			return emptyField, err
		}
		sessionID = native.SessionID(in.Harness, in.WorkspaceID, id)
		if err := emit(wire.Event{Type: enum.AgentEventBound, SessionID: sessionID}); err != nil {
			return emptyField, err
		}
	} else if err := r.baseline(ctx, target, in, emit); err != nil {
		return emptyField, err
	}
	s := stream{threadID: id, cwd: target.CWD, emit: emit, record: target.RecordRoutedModel}
	if target.Model != nil {
		models, err := r.models(ctx)
		if errors.Is(err, native.ErrApprovalRequired) {
			return emptyField, err
		}
		if err := target.CheckModel(models); err != nil {
			return emptyField, err
		}
		s.models = models
	}
	now := time.Now().UTC()
	if err := emit(wire.Event{Type: enum.AgentEventUser, MessageID: in.TaskID, Text: in.Text, CreatedAt: &now}); err != nil {
		return emptyField, err
	}
	// 回调受上行背压影响，真正提交前按原始目标再次核对目录和程序身份。
	if err := target.Check(in); err != nil {
		return emptyField, err
	}
	if err := s.startTurn(ctx, r, target, in); err != nil {
		return emptyField, err
	}
	if in.Title != emptyField {
		target.NativeID = id
		if err := r.rename(ctx, target, in.Title); err != nil {
			return emptyField, err
		}
	}
	return sessionID, nil
}
