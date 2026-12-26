package pi

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"golang.org/x/sys/unix"
)

// 节点长期持有 ID、角色等短字段，不能让这些字符串连带保留整行正文。
var sessionJSON = sonic.Config{CopyString: true}.Froze()

type entry struct {
	Type     string                 `json:"type"`
	Version  int                    `json:"version"`
	ID       string                 `json:"id"`
	Parent   sonic.NoCopyRawMessage `json:"parentId"`
	CWD      string                 `json:"cwd"`
	Name     string                 `json:"name"`
	Time     time.Time              `json:"timestamp"`
	Message  message                `json:"message"`
	Provider string                 `json:"provider"`
	ModelID  string                 `json:"modelId"`
	Level    string                 `json:"thinkingLevel"`
}

type message struct {
	Role      string                 `json:"role"`
	Content   sonic.NoCopyRawMessage `json:"content"`
	Timestamp int64                  `json:"timestamp"`
	Stop      string                 `json:"stopReason"`
	CallID    string                 `json:"toolCallId"`
	ToolName  string                 `json:"toolName"`
	IsError   *bool                  `json:"isError"`
	Hidden    bool                   `json:"hidden"`
	Redacted  bool                   `json:"redacted"`
}

type node struct {
	kind     string
	modelKey string
	level    string
	parent   string
	at       int64
	stop     string
	visible  wire.Message
	body     *contents
	result   *outcome
}

type session struct {
	native.Session
	leaf     string
	titleID  string
	prefix   []byte
	digest   []byte
	nodes    map[string]node
	bytes    int
	readOnly bool
}

type readOptions struct {
	readText bool
	required map[string]bool
	prefix   int64
}

func (s *session) add(e entry, options readOptions) error {
	if e.ID == emptyField || e.Time.IsZero() || e.Type == emptyField {
		return native.ErrTargetChanged
	}
	if s.ID == emptyField {
		if e.Type != sessionHeader || e.Version != sessionVersion || !filepath.IsAbs(e.CWD) {
			return native.ErrTargetChanged
		}
		s.ID, s.CWD = e.ID, e.CWD
		return nil
	}
	if _, ok := s.nodes[e.ID]; ok || e.Type == sessionHeader {
		return native.ErrTargetChanged
	}
	n := node{kind: e.Type}
	if string(e.Parent) != nullParent {
		if sonic.Unmarshal(e.Parent, &n.parent) != nil {
			return native.ErrTargetChanged
		}
		if _, ok := s.nodes[n.parent]; !ok {
			return native.ErrTargetChanged
		}
	}
	switch e.Type {
	case sessionInfo:
		if wire.ValidTitle(e.Name) {
			s.Title = e.Name
			s.titleID = e.ID
		}
	case sessionMessage:
		if err := s.addMessage(&n, e, options); err != nil {
			return err
		}
	case modelChange:
		if e.Provider != emptyField && e.ModelID != emptyField {
			n.modelKey = native.ModelKey(enum.AgentHarnessPi, e.Provider, e.ModelID)
		}
	case thinkingChange:
		if slices.Contains(strings.Fields(levelOrder), e.Level) {
			n.level = e.Level
		}
	case usage, compaction, contextEdit, branchSummary, custom, customMessage, label:
	default:
		return native.ErrTargetChanged
	}
	s.leaf = e.ID
	s.nodes[e.ID] = n
	return nil
}

func (s *session) addMessage(n *node, e entry, options readOptions) error {
	m := e.Message
	// 新格式仍可提取已知角色的历史，但无法确认整份文件可安全改写。
	switch m.Role {
	case roleUser, roleSystem, roleToolResult, roleBash, roleBranch, roleCompaction, custom:
	case roleAssistant:
		switch m.Stop {
		case stop, length, toolUse, pending, deferred, stopError, stopAborted:
		default:
			s.readOnly = true
		}
	default:
		s.readOnly = true
	}
	n.stop, n.at = m.Stop, m.Timestamp
	n.visible = wire.Message{MessageID: e.ID, Role: m.Role, CreatedAt: e.Time}
	if m.Role != roleUser && m.Role != roleAssistant && m.Role != roleToolResult {
		return nil
	}
	needed := options.required == nil || options.required[e.ID]
	if needed {
		s.bytes += len(m.Content)
	}
	// 即使只读元数据或略过旁支，也要逐行核实正文结构，不能把损坏的文件交给写操作。
	if !options.readText || !needed {
		if m.Role == roleToolResult {
			return nil
		}
		_, err := m.blocks()
		return err
	}
	if s.bytes > maxText {
		return native.ErrOutputLimit
	}
	var err error
	switch m.Role {
	case roleUser:
		n.visible.Text, err = m.text()
	case roleAssistant:
		n.body, err = m.project()
	case roleToolResult:
		n.result = m.outcome()
	}
	return err
}

// 只有本轮活动分支上的用户、成功回复及其工具结果需要正文；其余节点仍参加结构和追加校验。
func (s *session) turnMessages(base string) map[string]bool {
	required := map[string]bool{}
	for id := s.leaf; id != base && id != emptyField; {
		n := s.nodes[id]
		switch n.visible.Role {
		case roleUser, roleToolResult:
			required[id] = true
		case roleAssistant:
			required[id] = successful(n.stop)
		}
		id = n.parent
	}
	return required
}

// 保留无换行的末尾供下次扫描。显式 parentId 必须指向已读条目或为 null。
func (s *session) split(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) > noBytes && !bytes.ContainsRune(data, '\n') {
		s.Busy = true
		return len(data), nil, nil
	}
	return bufio.ScanLines(data, atEOF)
}

// 只有本轮所有新增条目都已核实且原有字节不变，才可在重扫前更新文件快照。
func (s *session) appended(before *session, count int) bool {
	return len(s.prefix) > noPrefix && bytes.Equal(s.prefix, before.digest) && len(s.nodes) == len(before.nodes)+count
}

func readSession(ctx context.Context, file *os.File, options readOptions) (*session, error) {
	before, err := file.Stat()
	if err != nil {
		return nil, native.ErrNative
	}
	s := &session{nodes: map[string]node{}}
	var source io.Reader = file
	var digest, full hash.Hash
	if prefix := options.prefix; prefix > noPrefix {
		// 两次读取只对同样长度的原文件计算摘要，避免另开文件或缓存正文。
		digest = sha256.New()
		source = io.MultiReader(io.TeeReader(io.LimitReader(file, prefix), digest), file)
		// 模型切换已追加元数据时，完整摘要还要用于核对随后 prompt 的写入。
		if before.Size() > prefix {
			full = sha256.New()
			source = io.TeeReader(source, full)
		}
	}
	sc := bufio.NewScanner(source)
	sc.Buffer(nil, maxLine)
	sc.Split(s.split)
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(s.nodes) >= maxEntries {
			return nil, native.ErrOutputLimit
		}
		var e entry
		if !utf8.Valid(sc.Bytes()) || sessionJSON.Unmarshal(sc.Bytes(), &e) != nil {
			return nil, native.ErrTargetChanged
		}
		if err := s.add(e, options); err != nil {
			return nil, err
		}
	}
	if sc.Err() != nil {
		return nil, native.ErrNative
	}
	if s.ID == emptyField {
		return nil, native.ErrTargetChanged
	}
	info, err := file.Stat()
	if err != nil || info.Size() != before.Size() || !info.ModTime().Equal(before.ModTime()) {
		return nil, native.ErrBusy
	}
	s.File, s.FileInfo, s.UpdatedAt = file.Name(), info, info.ModTime().UTC()
	if digest != nil {
		s.prefix = digest.Sum(nil)
		s.digest = s.prefix
		if full != nil {
			s.digest = full.Sum(nil)
		}
	}
	if options.readText {
		s.linkResults()
	}
	return s, nil
}

// 独立终端未必持有文件锁，在有效的用户输入与助手落盘之间也禁止写入。
func (s *session) waiting(terminatedAt int64) bool {
	for id := s.leaf; id != emptyField; {
		n := s.nodes[id]
		switch n.visible.Role {
		case roleUser:
			return true
		case roleAssistant:
			if n.stop == toolUse {
				return terminatedAt == unsetTimestamp || n.at != terminatedAt || !n.body.completeTools()
			}
			return n.stop == pending || n.stop == deferred
		}
		id = n.parent
	}
	return false
}

func (s *session) checkWritable() error {
	if s.readOnly {
		return native.ErrUnsupported
	}
	if s.Busy {
		return native.ErrBusy
	}
	return nil
}

// 结果只归属同一分支上最近的助手轮，遇到新的用户/助手就不能再回填旧调用。
func (s *session) linkResults() {
	pending := []*outcome{}
	for id := s.leaf; id != emptyField; {
		n := s.nodes[id]
		if n.result != nil {
			pending = append(pending, n.result)
		}
		if n.body != nil {
			for _, result := range slices.Backward(pending) {
				n.body.apply(result)
			}
		}
		if n.visible.Role == roleUser || n.visible.Role == roleAssistant {
			pending = pending[:emptyList]
		}
		id = n.parent
	}
}

func (s *session) history(in wire.TaskInput) (wire.Event, error) {
	messages := []wire.Message{}
	root := emptyField
	for id := s.leaf; id != emptyField; {
		n := s.nodes[id]
		root, id = id, n.parent
		if n.body != nil {
			n.body.history(&n.visible, native.VisibleID(s.ID, n.visible.MessageID))
		}
		if n.visible.Text != emptyField || len(n.visible.Parts) != emptyList {
			messages = append(messages, n.visible)
		}
	}
	slices.Reverse(messages)
	return native.History(in, root, messages)
}

// Index 只保存最近一次完整扫描的本机元信息和文件身份，不保留正文、父链或文件锁状态。
type Index struct {
	mu    sync.Mutex
	files map[string]fileMetadata
}

type fileMetadata struct {
	native.Session
	changed      unix.Timespec
	readOnly     bool
	isOverBudget bool
}

// 原生进程可能正追加半条记录，只沿用已确认的句柄和同一文件的标题，不授予新能力。
func (m fileMetadata) busySession(target native.Target) native.Session {
	s := native.Session{
		ID: target.NativeID, CWD: target.RecordedCWD, File: target.File, FileInfo: target.FileInfo,
		UpdatedAt: target.FileInfo.ModTime(), Busy: true,
	}
	if m.ID == s.ID && os.SameFile(m.FileInfo, target.FileInfo) {
		s.Title = m.Title
	}
	return s
}

func (a *adapter) scan(
	ctx context.Context,
	out *native.Snapshot,
	index *Index,
	writing map[string]native.Target,
) error {
	index.mu.Lock()
	defer index.mu.Unlock()
	info, err := os.Lstat(a.root)
	if errors.Is(err, os.ErrNotExist) {
		index.files = nil
		return nil
	}
	if err != nil || !info.IsDir() || !owned(info) {
		return native.ErrTargetChanged
	}
	byFile := make(map[string]native.Target, len(writing))
	for _, target := range writing {
		byFile[target.File] = target
	}
	next := map[string]fileMetadata{}
	seen := map[string]bool{}
	err = filepath.WalkDir(a.root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return native.ErrNative
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !d.Type().IsRegular() || filepath.Ext(path) != jsonl {
			return nil
		}
		cached := index.files[path]
		var s native.Session
		var err error
		if target, ok := byFile[path]; ok {
			if target.FileInfo == nil {
				// 新建尚无可信旧句柄，等任务结束再扫描首次落盘结果。
				return nil
			}
			s = cached.busySession(target)
		} else {
			s, err = a.metadata(
				ctx,
				path,
				out.Capabilities,
				&cached,
			)
		}
		if errors.Is(err, native.ErrTargetChanged) {
			out.Skipped++
			return nil
		}
		if err != nil {
			return err
		}
		if seen[s.ID] {
			return native.ErrTargetChanged
		}
		seen[s.ID] = true
		next[path] = cached
		out.Sessions = append(out.Sessions, s)
		return nil
	})
	if err == nil {
		index.files = next
	}
	return err
}

// 仅恢复活动分支上的明确选择，不把进程默认值或某次实际响应模型当成偏好。
func (s *session) selection() {
	var haveLevel, haveModel bool
	for id := s.leaf; id != emptyField && (!haveLevel || !haveModel); {
		n := s.nodes[id]
		if n.kind == modelChange && !haveModel {
			s.ModelKey, haveModel = n.modelKey, true
		}
		if n.kind == thinkingChange && !haveLevel {
			s.Effort, haveLevel = n.level, true
		}
		id = n.parent
	}
	if s.ModelKey == emptyField {
		s.Effort = emptyField
	}
}

func (a *adapter) metadata(
	ctx context.Context,
	path string,
	actions []string,
	cached *fileMetadata,
) (native.Session, error) {
	file, err := a.open(path)
	if err != nil {
		return native.Session{}, err
	}
	defer closeRead(file)
	info, err := file.Stat()
	if err != nil {
		return native.Session{}, native.ErrNative
	}
	// 编辑器可能原地等长改写并恢复 mtime；校验已打开文件的 ctime，不能复用旧会话身份。
	var stat unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &stat); err != nil {
		return native.Session{}, native.ErrNative
	}
	prior := cached.FileInfo
	if !os.SameFile(prior, info) || cached.changed != stat.Ctim || prior.Size() != info.Size() || !prior.ModTime().Equal(info.ModTime()) {
		parsed, err := readSession(ctx, file, readOptions{})
		if err != nil {
			return native.Session{}, err
		}
		parsed.selection()
		// JSONL 不保存工具 terminate 或 agent_settled，独立扫描不能据此授权写操作。
		parsed.Busy = parsed.Busy || parsed.waiting(unsetTimestamp)
		*cached = fileMetadata{
			Session: parsed.Session, changed: stat.Ctim, readOnly: parsed.readOnly, isOverBudget: parsed.bytes > maxText,
		}
	}
	// 锁和工具版本可能独立于文件变化；只修改本轮副本的能力。
	s := cached.Session
	s.Capabilities = []string{enum.AgentActionHistory}
	if !cached.readOnly && !s.Busy && slices.Contains(actions, enum.AgentActionArchive) {
		if err := lock(file); err == nil {
			unlock(file)
			s.Capabilities = slices.DeleteFunc(slices.Clone(actions), func(action string) bool { return action == enum.AgentActionCreate })
		} else {
			s.Busy = errors.Is(err, native.ErrBusy)
		}
	}
	if cached.isOverBudget {
		s.Capabilities = slices.DeleteFunc(s.Capabilities, func(action string) bool {
			return action == enum.AgentActionHistory || action == enum.AgentActionSend
		})
	}
	return s, nil
}
