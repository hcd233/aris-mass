package agent

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/hcd233/aris-mass/internal/client/agent/native"
	"github.com/hcd233/aris-mass/internal/client/agent/pi"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/samber/lo"
)

// CatalogInput 固定本批次身份。Discover 每次从启动时捕获的可信 PATH 探测，未安装时返回 nil。
type CatalogInput struct {
	BootID       string
	Events       *EventLog
	CWD          string
	Registration wire.RegisterResult
	Discover     func(harness string) native.Adapter
	Report       func(context.Context, wire.ReportInput) (wire.ReportResult, error)
}

type Catalog struct {
	input CatalogInput
	start os.FileInfo
	mu    sync.Mutex
	tools map[string]*toolCatalog
	poll  uint64
}

type catalogTask struct {
	id     string
	action string
	file   string
}

type toolCatalog struct {
	files          pi.Index
	summary        wire.Harness
	skipped        int
	targets        map[string]native.Target
	models         map[string]native.Model // nil 表示不支持枚举，空表明确禁止生成。
	active         map[string]catalogTask
	pending        bool
	hasSyncFailure bool
	revision       int64
	generation     int64
	published      int64
	confirmed      string
	waitPoll       uint64
	cancel         context.CancelFunc
	wake           chan struct{}
}

func NewCatalog(in CatalogInput) *Catalog {
	c := &Catalog{input: in, tools: map[string]*toolCatalog{}}
	if path, err := filepath.EvalSymlinks(in.CWD); err == nil && filepath.IsAbs(path) {
		c.input.CWD = path
		if info, err := os.Lstat(path); err == nil && info.IsDir() {
			c.start = info
		}
	}
	for name := range harnesses {
		revision, ok := in.Registration.CatalogRevisions[name]
		tool := &toolCatalog{
			summary:  wire.Harness{Harness: name},
			revision: revision,
			active:   map[string]catalogTask{},
			wake:     make(chan struct{}, wakeBuffer),
		}
		if !ok || revision < minRevision {
			tool.waitPoll = pollStep
		}
		c.tools[name] = tool
	}
	return c
}

// 启动目录只在启动时授权一次。原路径被替换后，重扫也不能授权新的目录。
func (c *Catalog) startDir() (cwd string, identity os.FileInfo) {
	path := c.input.CWD
	info, err := os.Lstat(path)
	if err != nil || c.start == nil || !info.IsDir() || !os.SameFile(info, c.start) {
		return emptyField, nil
	}
	return path, info
}

// Status 返回本地摘要，不含会话标题、原生 ID 或程序路径。
func (c *Catalog) Status(name string) wire.Harness {
	c.mu.Lock()
	defer c.mu.Unlock()
	tool := c.tools[name]
	if tool == nil {
		return wire.Harness{}
	}
	summary := tool.summary
	summary.Capabilities = slices.Clone(summary.Capabilities)
	return summary
}

// Skipped 返回本轮扫描跳过的损坏记录数，仅供本机状态查看。
func (c *Catalog) Skipped(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if tool := c.tools[name]; tool != nil {
		return tool.skipped
	}
	return noSkipped
}

// 目标和选择必须来自同一代本机快照，调用者持有目录锁。
func (t *toolCatalog) lookup(in wire.TaskInput) (native.Target, bool) {
	target, ok := t.targets[cmp.Or(in.SessionID, in.WorkspaceID)]
	generates := in.Action == enum.AgentActionSend || in.Action == enum.AgentActionCreate
	if !ok || generates && t.models != nil && len(t.models) == emptyList {
		return native.Target{}, false
	}
	if in.ModelKey != emptyField {
		model, exists := t.models[in.ModelKey]
		if !exists {
			return native.Target{}, false
		}
		model.Option.Efforts = slices.Clone(model.Option.Efforts)
		target.Model, target.Effort = &model, in.Effort
	}
	return target, true
}

// Resolve 只在目标仍可执行时占用它。成功后调用方须在终态确认或失去租约时调用 Finish。
func (c *Catalog) Resolve(in wire.TaskInput) (native.Target, error) {
	c.mu.Lock()
	tool := c.tools[in.Harness]
	if tool == nil || tool.summary.Status != enum.AgentStatusReady {
		c.mu.Unlock()
		return native.Target{}, lo.Ternary(in.ModelKey != emptyField, native.ErrTargetChanged, native.ErrUnsupported)
	}
	lock := cmp.Or(in.SessionID, in.TaskID)
	if tool.active[lock].id != emptyField {
		c.mu.Unlock()
		return native.Target{}, native.ErrBusy
	}
	published := tool.published
	target, ok := tool.lookup(in)
	c.mu.Unlock()
	if !ok {
		return native.Target{}, native.ErrTargetChanged
	}
	if err := target.Check(in); err != nil {
		return native.Target{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	// 文件系统检查不持锁，期间若有发布，旧句柄已不再可信。
	if tool.summary.Status != enum.AgentStatusReady || tool.published != published {
		return native.Target{}, native.ErrTargetChanged
	}
	if tool.active[lock].id != emptyField {
		return native.Target{}, native.ErrBusy
	}
	tool.active[lock] = catalogTask{id: in.TaskID, action: in.Action}
	if in.Action != enum.AgentActionHistory {
		tool.invalidate()
	}
	if in.Harness == enum.AgentHarnessPi && in.Action == enum.AgentActionCreate {
		target.RecordCreate = func(path string) {
			c.mu.Lock()
			defer c.mu.Unlock()
			if task := tool.active[lock]; task.id == in.TaskID {
				task.file = path
				tool.active[lock] = task
			}
		}
	}
	if target.FileInfo != nil && (in.Action == enum.AgentActionSend || in.Action == enum.AgentActionRename) {
		// 下一任务可能随触发重扫的同一轮 poll 到达。只接纳当前任务确认的同一文件。
		target.RecordWrite = func(saved os.FileInfo) {
			c.mu.Lock()
			defer c.mu.Unlock()
			if tool.active[lock].id != in.TaskID {
				return
			}
			current := tool.targets[lock]
			if saved != nil && os.SameFile(current.FileInfo, saved) {
				current.FileInfo = saved
				tool.targets[lock] = current
			}
		}
	}
	target.Capabilities = slices.Clone(target.Capabilities)
	return target, nil
}

// 新建获得会话 ID 前不能判断哪些目标正在写入。绑定后只保护对应会话。
func (c *Catalog) bind(in wire.TaskInput, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	tool := c.tools[in.Harness]
	task := tool.active[in.TaskID]
	if task.id != in.TaskID || task.action != enum.AgentActionCreate || tool.active[id].id != emptyField {
		return native.ErrBusy
	}
	delete(tool.active, in.TaskID)
	tool.active[id] = task
	if tool.pending {
		tool.requestScan()
	}
	return nil
}

func (c *Catalog) Finish(in wire.TaskInput) {
	c.mu.Lock()
	defer c.mu.Unlock()
	tool := c.tools[in.Harness]
	if tool == nil || in.TaskID == emptyField {
		return
	}
	key := in.SessionID
	if in.Action == enum.AgentActionCreate {
		key, _ = lo.FindKeyBy(tool.active, func(_ string, task catalogTask) bool { return task.id == in.TaskID })
	}
	if task := tool.active[key]; task.id != in.TaskID || task.action != in.Action {
		return
	}
	delete(tool.active, key)
	if in.Action != enum.AgentActionHistory {
		tool.invalidate()
		tool.waitPoll = c.poll + pollStep
		return
	}
	tool.requestScan()
}

func (t *toolCatalog) invalidate() {
	if t.cancel != nil {
		t.cancel()
	}
}

func (t *toolCatalog) requestScan() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// BeginPoll 只在首发新 pollId 前调用。同一 pollId 的重试必须复用返回值。
func (c *Catalog) BeginPoll() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.poll++
	return c.poll
}

// ApplyPoll 只接受最近一次完整轮询，阻止冲突或写入前发出的迟到回执触发重扫。
func (c *Catalog) ApplyPoll(token uint64, revisions map[string]int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if token == noPendingPoll || token != c.poll {
		return
	}
	for name, tool := range c.tools {
		if rev, ok := revisions[name]; !ok || rev < minRevision || rev < tool.revision {
			// 版本表整批拒收，只标记本次回执本应解除等待的工具。
			for _, waiting := range c.tools {
				if waiting.waitPoll != noPendingPoll && token >= waiting.waitPoll {
					c.updateSync(waiting, ierr.ErrProxyResponse)
				}
			}
			return
		}
	}
	for name, tool := range c.tools {
		rev := revisions[name]
		if token < tool.waitPoll || tool.waitPoll == noPendingPoll && tool.revision == rev {
			continue
		}
		tool.revision = rev
		tool.waitPoll = noPendingPoll
		tool.invalidate()
		tool.requestScan()
	}
}

type localIndex struct {
	digest  string
	report  wire.ReportInput
	targets map[string]native.Target
	models  map[string]native.Model
	writing map[string]native.Target
	dirs    map[string]string
	base    native.Target
}

func (idx *localIndex) workspace(path string) string {
	if id, ok := idx.dirs[path]; ok {
		return id
	}
	if !filepath.IsAbs(path) || !utf8.ValidString(path) || strings.IndexByte(path, forbiddenPathByte) >= firstIndex {
		return emptyField
	}
	target := idx.base
	if path != target.CWD {
		canonical, err := filepath.EvalSymlinks(path)
		target.CWD, target.DirInfo = filepath.Clean(path), nil
		if err == nil {
			target.CWD = canonical
			if info, err := os.Lstat(canonical); err == nil && info.IsDir() {
				target.DirInfo = info
			}
		}
	}
	id := native.WorkspaceID(target.Harness, target.CWD)
	idx.dirs[path] = id
	if _, ok := idx.targets[id]; ok {
		return id
	}
	idx.targets[id] = target
	idx.report.Workspaces = append(idx.report.Workspaces, wire.Workspace{
		WorkspaceID: id, Path: target.CWD, Available: target.DirInfo != nil,
	})
	return id
}

func (idx *localIndex) session(s native.Session) bool {
	if strings.TrimSpace(s.ID) == emptyField || s.UpdatedAt.IsZero() {
		return false
	}
	workspace := idx.workspace(s.CWD)
	if workspace == emptyField {
		return false
	}
	target := idx.targets[workspace]
	id := native.SessionID(target.Harness, workspace, s.ID)
	if _, dup := idx.targets[id]; dup {
		return false
	}
	target.NativeID = s.ID
	target.RecordedCWD = s.CWD
	_, writing := idx.writing[id]
	if writing {
		// 写入中的元数据可能只更新了一半，不能据此授予任何能力。
		s.Busy, s.Capabilities = true, nil
		s.ModelKey, s.Effort = emptyField, emptyField
	}
	target.Busy = s.Busy
	if target.Harness == enum.AgentHarnessPi {
		target.File, target.FileInfo = s.File, s.FileInfo
		if !writing && !target.CheckFile() {
			return false
		}
	}
	target.Capabilities = lo.Filter(idx.report.Capabilities, func(action string, _ int) bool {
		if action == enum.AgentActionCreate || !slices.Contains(s.Capabilities, action) {
			return false
		}
		return action == enum.AgentActionHistory || !target.Busy && target.DirInfo != nil
	})
	idx.targets[id] = target
	title := strings.TrimSpace(s.Title)
	if !wire.ValidTitle(title) {
		title = unnamedSessionPrefix + id[:titleIDLength]
	}
	modelKey, effort := s.Selection()
	idx.report.Sessions = append(idx.report.Sessions, wire.Session{
		WorkspaceID: workspace, SessionID: id, Title: title, UpdatedAt: s.UpdatedAt.UTC(),
		Busy: s.Busy, Capabilities: target.Capabilities, ModelKey: modelKey, Effort: effort,
	})
	return true
}

// 模型表只有完整、无歧义时才可用。坏表与空表均保留读取历史的能力。
func (idx *localIndex) indexModels(snapshot native.Snapshot) {
	if !snapshot.ModelSelection {
		return
	}
	idx.report.ModelSelection = true
	idx.models = make(map[string]native.Model, len(snapshot.Models))
	for _, model := range snapshot.Models {
		if _, dup := idx.models[model.Option.Key]; dup || !model.Valid(idx.base.Harness) {
			clear(idx.models)
			idx.report.Models = nil
			return
		}
		model.Option.Efforts = slices.Clone(model.Option.Efforts)
		idx.models[model.Option.Key] = model
		idx.report.Models = append(idx.report.Models, model.Option)
	}
}

func (idx *localIndex) build(ctx context.Context, snapshot native.Snapshot) bool {
	if !filepath.IsAbs(snapshot.Binary) {
		return false
	}
	binary, err := filepath.EvalSymlinks(snapshot.Binary)
	if err != nil {
		return false
	}
	info, err := os.Lstat(binary)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&executableBits == noPermissions {
		return false
	}
	actions := []string{
		enum.AgentActionCreate, enum.AgentActionHistory, enum.AgentActionSend, enum.AgentActionRename, enum.AgentActionArchive,
	}
	idx.indexModels(snapshot)
	idx.report.Capabilities = lo.Filter(actions, func(action string, _ int) bool {
		if idx.models != nil && len(idx.models) == emptyList && (action == enum.AgentActionCreate || action == enum.AgentActionSend) {
			return false
		}
		return slices.Contains(snapshot.Capabilities, action)
	})
	idx.base.Binary = binary
	idx.base.BinaryInfo = info
	idx.base.Capabilities = idx.report.Capabilities
	idx.report.Version = snapshot.Version
	idx.targets = map[string]native.Target{}
	idx.dirs = map[string]string{}
	if idx.workspace(idx.base.CWD) == emptyField {
		return false
	}
	for _, s := range snapshot.Sessions {
		if ctx.Err() != nil || !idx.session(s) {
			return false
		}
	}
	return true
}
