// Package pi 读取本机 Pi 会话的当前分支，写操作只交给独占的 Pi RPC 进程。
package pi

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

type adapter struct {
	index  Index
	binary string
	root   string
}

// New 使用已锁定的程序路径。留空的 sessionRoot 按 Pi 的目录优先级解析。
func New(binary, sessionRoot string) native.Adapter {
	if sessionRoot == emptyField {
		sessionRoot = os.Getenv(sessionRootVar)
	}
	if sessionRoot == emptyField {
		agent := os.Getenv(agentDirVar)
		if agent == emptyField {
			home, err := os.UserHomeDir()
			if err != nil {
				return &adapter{binary: binary}
			}
			agent = filepath.Join(home, defaultAgent)
		}
		sessionRoot = filepath.Join(agent, sessionsDir)
	}
	return &adapter{binary: binary, root: filepath.Clean(sessionRoot)}
}

var versionNumber = regexp.MustCompile(versionExpression)

// 已实测 Pi 1.6.1 的 agent_settled 和 prompt disposition。
var knownVersion = regexp.MustCompile(knownVersionExpression)

func (a *adapter) version(ctx context.Context, cwd string) (string, error) {
	cmd, stdin, stdout, err := native.Start(ctx, a.binary, cwd, []string{versionArg})
	if err != nil {
		return emptyField, err
	}
	defer native.Close(cmd, stdin, stdout)
	raw, err := io.ReadAll(io.LimitReader(stdout, maxVersion))
	version := strings.TrimSpace(string(raw))
	if err != nil || len(raw) >= maxVersion || !versionNumber.MatchString(version) {
		return emptyField, native.ErrUnsupported
	}
	return version, nil
}

func (a *adapter) Scan(ctx context.Context, cwd string) (native.Snapshot, error) {
	return a.ScanFiles(
		ctx,
		cwd,
		&a.index,
		nil,
	)
}

func (a *adapter) ScanFiles(
	ctx context.Context,
	cwd string,
	index *Index,
	writing map[string]native.Target,
) (native.Snapshot, error) {
	if !filepath.IsAbs(a.root) || a.root == filesystemRoot {
		return native.Snapshot{}, native.ErrUnsupported
	}
	if cwd == emptyField {
		cwd = filesystemRoot
	}
	ctx, cancel := context.WithTimeout(ctx, responseTimeout)
	defer cancel()
	version, err := a.version(ctx, cwd)
	if err != nil {
		return native.Snapshot{}, err
	}
	out := native.Snapshot{Binary: a.binary, Status: enum.AgentStatusReady, Version: version,
		Capabilities: []string{enum.AgentActionHistory}}
	if knownVersion.MatchString(version) {
		if err := a.probe(ctx, cwd, &out); err != nil && !errors.Is(err, native.ErrUnsupported) {
			return native.Snapshot{}, err
		}
	}
	err = a.scan(
		ctx,
		&out,
		index,
		writing,
	)
	if err != nil || out.Skipped > emptyList && len(out.Sessions) == emptyList {
		return native.Snapshot{Status: enum.AgentStatusDegraded, Skipped: out.Skipped}, err
	}
	omitFixedEfforts(&out)
	return out, nil
}

func (a *adapter) probe(ctx context.Context, cwd string, out *native.Snapshot) error {
	r, err := connect(ctx, a.binary, cwd, emptyField)
	if err != nil {
		return err
	}
	defer r.close()
	state, err := r.state(ctx)
	if err != nil {
		return err
	}
	out.Capabilities = append(out.Capabilities, enum.AgentActionRename, enum.AgentActionArchive)
	models, err := r.models(ctx)
	out.ModelSelection = !errors.Is(err, native.ErrUnsupported)
	if err == nil {
		out.Models = r.checkCurrent(ctx, state.Model, models)
	}
	if out.ModelSelection && len(out.Models) == emptyList {
		return nil
	}
	if state.Model != nil && state.Model.ID != emptyField && state.Model.Provider != emptyField {
		out.Capabilities = append(out.Capabilities, enum.AgentActionSend)
		if a.accepts(state.File) {
			out.Capabilities = append(out.Capabilities, enum.AgentActionCreate)
		}
	}
	return nil
}

func (a *adapter) Run(ctx context.Context, target native.Target, in wire.TaskInput, emit func(wire.Event) error) error {
	if err := target.Check(in); err != nil {
		return err
	}
	if target.Harness != enum.AgentHarnessPi {
		return native.ErrUnsupported
	}
	if path, err := filepath.EvalSymlinks(a.binary); err != nil || path != target.Binary {
		return native.ErrTargetChanged
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	op := operation{adapter: a, target: target, input: in, emit: emit, before: &session{}}
	if target.File != emptyField {
		file, err := a.open(target.File)
		if err != nil {
			return err
		}
		defer closeRead(file)
		if err := op.load(ctx, file); err != nil {
			return err
		}
		if in.Action != enum.AgentActionHistory {
			defer unlock(file)
		}
	}
	done := wire.Event{Type: enum.AgentEventDone, SessionID: in.SessionID, Title: in.Title}
	var err error
	switch in.Action {
	case enum.AgentActionHistory:
		err = op.history()
	case enum.AgentActionArchive:
		err = a.archive(ctx, target, in)
	default:
		err = op.write(ctx, &done)
	}
	if err != nil || ctx.Err() != nil {
		return cmp.Or(ctx.Err(), err)
	}
	if target.RecordWrite != nil && op.confirmed {
		target.RecordWrite(op.before.FileInfo)
	}
	return emit(done)
}

func (s *session) matches(target native.Target) bool {
	return s.ID == target.NativeID && s.CWD == cmp.Or(target.RecordedCWD, target.CWD) && os.SameFile(target.FileInfo, s.FileInfo)
}

type operation struct {
	*adapter
	target       native.Target
	input        wire.TaskInput
	emit         func(wire.Event) error
	before       *session
	state        result
	confirmed    bool
	switching    bool
	levels       []string
	terminatedAt int64
}

func (op *operation) read(ctx context.Context, file *os.File) (*session, error) {
	options := readOptions{
		readText: op.input.Action != enum.AgentActionArchive && op.input.Action != enum.AgentActionRename,
	}
	var meta *session
	if op.input.Action == enum.AgentActionCreate || op.input.Action == enum.AgentActionSend && op.before.FileInfo != nil {
		// 必须先看到最终叶子才能区分本轮与并发追加的旁支；复用同一只读句柄，不缓存整份正文。
		var err error
		meta, err = readSession(ctx, file, readOptions{})
		if err != nil {
			return nil, err
		}
		if _, err := file.Seek(noPrefix, io.SeekStart); err != nil {
			return nil, native.ErrNative
		}
		base := op.before.leaf
		if op.input.Action == enum.AgentActionCreate {
			base = emptyField
		}
		options.required = meta.turnMessages(base)
	}
	if op.target.FileInfo != nil && (op.target.RecordWrite != nil || op.target.Model != nil) {
		options.prefix = op.target.FileInfo.Size()
	}
	s, err := readSession(ctx, file, options)
	if err != nil {
		return nil, err
	}
	if meta != nil && (s.leaf != meta.leaf || s.FileInfo.Size() != meta.FileInfo.Size() || !s.UpdatedAt.Equal(meta.UpdatedAt)) {
		return nil, native.ErrBusy
	}
	s.Busy = s.Busy || s.waiting(op.terminatedAt)
	return s, nil
}

func (op *operation) load(ctx context.Context, file *os.File) error {
	if op.input.Action != enum.AgentActionHistory {
		if err := lock(file); err != nil {
			return err
		}
	}
	s, err := op.read(ctx, file)
	if err != nil {
		return err
	}
	if !s.matches(op.target) || !op.target.CheckFile() {
		return native.ErrTargetChanged
	}
	if err := s.checkWritable(); err != nil && op.input.Action != enum.AgentActionHistory {
		return err
	}
	op.before = s
	return nil
}

func (op *operation) history() error {
	page, err := op.before.history(op.input)
	if err != nil {
		return err
	}
	return op.emit(page)
}

func (op *operation) write(ctx context.Context, done *wire.Event) error {
	r, err := connect(ctx, op.target.Binary, op.target.CWD, op.target.File)
	if err != nil {
		return err
	}
	defer r.close()
	op.state, err = r.state(ctx)
	if err != nil {
		return err
	}
	if err := op.verifyState(); err != nil {
		return err
	}
	if op.input.Action != enum.AgentActionRename {
		if err := op.generate(ctx, r, done); err != nil {
			return err
		}
	}
	if op.input.Title != emptyField {
		if err := op.target.Check(op.input); err != nil {
			return err
		}
		if err := op.verifyFile(); err != nil {
			return err
		}
		return op.rename(ctx, r)
	}
	return nil
}

func (op *operation) verifyState() error {
	s := &op.state
	if !op.accepts(s.File) {
		return native.ErrTargetChanged
	}
	if op.input.Action == enum.AgentActionCreate {
		if _, err := os.Lstat(s.File); !errors.Is(err, os.ErrNotExist) || *s.Count != emptyList {
			return native.ErrTargetChanged
		}
		dir, err := op.folder(s.File, false)
		if err != nil {
			return err
		}
		closeRead(dir)
	} else if s.File != op.target.File || s.ID != op.target.NativeID {
		return native.ErrTargetChanged
	}
	if op.input.Action != enum.AgentActionRename &&
		(s.Model == nil || s.Model.ID == emptyField || s.Model.Provider == emptyField) {
		return native.ErrUnsupported
	}
	return nil
}

// 回调可能因网络背压阻塞。只有文件归属、身份和链接数仍符合要求才能实际写入。
func (op *operation) verifyFile() error {
	s := op.before
	if s.FileInfo == nil {
		return op.verifyState()
	}
	file, err := op.open(s.File)
	if err != nil {
		return err
	}
	defer closeRead(file)
	info, err := file.Stat()
	if err != nil || !os.SameFile(s.FileInfo, info) || info.Size() != s.FileInfo.Size() || !info.ModTime().Equal(s.FileInfo.ModTime()) {
		return native.ErrTargetChanged
	}
	return nil
}

func (op *operation) generate(ctx context.Context, r *rpc, done *wire.Event) error {
	in := op.input
	if err := r.checkPrompt(ctx, in.Text); err != nil {
		return err
	}
	if in.Action == enum.AgentActionCreate {
		if op.target.RecordCreate != nil {
			op.target.RecordCreate(op.state.File)
		}
		done.SessionID = native.SessionID(in.Harness, in.WorkspaceID, op.state.ID)
		if err := op.emit(wire.Event{Type: enum.AgentEventBound, SessionID: done.SessionID}); err != nil {
			return err
		}
	} else if err := op.history(); err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := op.emit(wire.Event{Type: enum.AgentEventUser, MessageID: in.TaskID, Text: in.Text, CreatedAt: &now}); err != nil {
		return err
	}
	if err := op.target.Check(in); err != nil {
		return err
	}
	if err := op.verifyFile(); err != nil {
		return err
	}
	if op.target.Model != nil {
		if err := op.selectModel(ctx, r); err != nil {
			return err
		}
	}
	t := &turn{id: native.VisibleID(in.TaskID, op.state.ID), text: in.Text, emit: op.emit,
		legacy: op.target.Model == nil && !in.FollowNative}
	if err := r.generate(ctx, t); err != nil {
		return err
	}
	if last := t.replies[len(t.replies)-lastReplyOffset]; last.reason == toolUse {
		op.terminatedAt = last.at // 只有已核实的 agent_settled 才能走到这里。
	}
	saved, err := op.persisted(ctx)
	if err != nil {
		return err
	}
	replies, err := t.verify(op.before, saved)
	if err != nil {
		return err
	}
	if err := op.checkWrittenSettings(saved); err != nil {
		return err
	}
	if err := t.fillTools(replies); err != nil {
		return err
	}
	// 旁支或其他未核实的记录必须等重扫，不影响已核实的本轮回复。
	op.confirmed = op.confirmedAppend(saved, t.userParent, userMessageCount+len(t.replies)+t.results)
	op.before = saved
	return nil
}

func (op *operation) persisted(ctx context.Context) (*session, error) {
	file, err := op.open(op.state.File)
	if err != nil {
		return nil, err
	}
	defer closeRead(file)
	saved, err := op.read(ctx, file)
	if err != nil {
		return nil, err
	}
	if err := saved.checkWritable(); err != nil {
		return nil, err
	}
	if saved.ID != op.state.ID || saved.CWD != cmp.Or(op.target.RecordedCWD, op.target.CWD) {
		return nil, native.ErrTargetChanged
	}
	if op.before.FileInfo != nil && !os.SameFile(op.before.FileInfo, saved.FileInfo) {
		return nil, native.ErrTargetChanged
	}
	return saved, nil
}

func (op *operation) rename(ctx context.Context, r *rpc) error {
	if _, err := r.call(ctx, command{Type: setName, Name: op.input.Title}, nil); err != nil {
		return err
	}
	state, err := r.state(ctx)
	if err != nil {
		return err
	}
	if state.ID != op.state.ID || state.File != op.state.File {
		return native.ErrTargetChanged
	}
	if selected := op.target.Model; selected != nil &&
		(state.Model == nil || !state.Model.matches(selected) || state.Level != op.state.Level) {
		return native.ErrTargetChanged
	}
	saved, err := op.persisted(ctx)
	if err != nil {
		return err
	}
	if err := op.checkWrittenSettings(saved); err != nil {
		return err
	}
	if state.Name != op.input.Title || saved.Title != op.input.Title {
		return native.ErrNative
	}
	op.confirmed = saved.appended(op.before, titleEntryCount) && saved.titleID == saved.leaf &&
		saved.nodes[saved.leaf].parent == op.before.leaf
	op.before = saved
	return nil
}
