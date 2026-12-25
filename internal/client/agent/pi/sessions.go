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
	"time"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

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

func (s *session) add(e entry, readText bool) error {
	if e.ID == "" || e.Time.IsZero() || e.Type == "" {
		return native.ErrTargetChanged
	}
	if s.ID == "" {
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
		if err := s.addMessage(&n, e, readText); err != nil {
			return err
		}
	case modelChange:
		if e.Provider != "" && e.ModelID != "" {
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

func (s *session) addMessage(n *node, e entry, readText bool) error {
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
	if !readText {
		return nil
	}
	var err error
	switch m.Role {
	case roleUser:
		n.visible.Text, err = m.text()
	case roleAssistant:
		n.body, err = m.project()
	case roleToolResult:
		n.result = m.outcome()
	default:
		return nil
	}
	s.bytes += len(m.Content)
	if s.bytes > maxText {
		return native.ErrOutputLimit
	}
	return err
}

// 保留无换行的末尾供下次扫描。显式 parentId 必须指向已读条目或为 null。
func (s *session) split(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) > 0 && !bytes.ContainsRune(data, '\n') {
		s.Busy = true
		return len(data), nil, nil
	}
	return bufio.ScanLines(data, atEOF)
}

// 只有本轮所有新增条目都已核实且原有字节不变，才可在重扫前更新文件快照。
func (s *session) appended(before *session, count int) bool {
	return len(s.prefix) > 0 && bytes.Equal(s.prefix, before.digest) && len(s.nodes) == len(before.nodes)+count
}

func readSession(ctx context.Context, file *os.File, readText bool, prefix int64) (*session, error) {
	before, err := file.Stat()
	if err != nil {
		return nil, native.ErrNative
	}
	s := &session{nodes: map[string]node{}}
	var source io.Reader = file
	var digest, full hash.Hash
	if prefix > 0 {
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
		if !utf8.Valid(sc.Bytes()) || sonic.Unmarshal(sc.Bytes(), &e) != nil {
			return nil, native.ErrTargetChanged
		}
		if err := s.add(e, readText); err != nil {
			return nil, err
		}
	}
	if sc.Err() != nil {
		return nil, native.ErrNative
	}
	if s.ID == "" {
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
	if readText {
		s.linkResults()
	}
	return s, nil
}

// 独立终端未必持有文件锁，在有效的用户输入与助手落盘之间也禁止写入。
func (s *session) waiting(terminatedAt int64) bool {
	for id := s.leaf; id != ""; {
		n := s.nodes[id]
		switch n.visible.Role {
		case roleUser:
			return true
		case roleAssistant:
			if n.stop == toolUse {
				return terminatedAt == 0 || n.at != terminatedAt || !n.body.completeTools()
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
	for id := s.leaf; id != ""; {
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
			pending = pending[:0]
		}
		id = n.parent
	}
}

func (s *session) history(in wire.TaskInput) (wire.Event, error) {
	messages := []wire.Message{}
	root := ""
	for id := s.leaf; id != ""; {
		n := s.nodes[id]
		root, id = id, n.parent
		if n.body != nil {
			n.body.history(&n.visible, native.VisibleID(s.ID, n.visible.MessageID))
		}
		if n.visible.Text != "" || len(n.visible.Parts) != 0 {
			messages = append(messages, n.visible)
		}
	}
	slices.Reverse(messages)
	return native.History(in, root, messages)
}

func (a *adapter) scan(ctx context.Context, out *native.Snapshot) error {
	info, err := os.Lstat(a.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.IsDir() || !owned(info) {
		return native.ErrTargetChanged
	}
	fixed := map[string]string{}
	for _, model := range out.Models {
		if model.FixedEffort != "" {
			fixed[model.Option.Key] = model.FixedEffort
		}
	}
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
		s, err := a.metadata(ctx, path, out.Capabilities)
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
		if s.Effort != "" && s.Effort == fixed[s.ModelKey] {
			s.Effort = ""
		}
		out.Sessions = append(out.Sessions, s)
		return nil
	})
	return err
}

// 仅恢复活动分支上的明确选择，不把进程默认值或某次实际响应模型当成偏好。
func (s *session) selection() {
	var haveLevel, haveModel bool
	for id := s.leaf; id != "" && (!haveLevel || !haveModel); {
		n := s.nodes[id]
		if n.kind == modelChange && !haveModel {
			s.ModelKey, haveModel = n.modelKey, true
		}
		if n.kind == thinkingChange && !haveLevel {
			s.Effort, haveLevel = n.level, true
		}
		id = n.parent
	}
	if s.ModelKey == "" {
		s.Effort = ""
	}
}

func (a *adapter) metadata(ctx context.Context, path string, actions []string) (native.Session, error) {
	file, err := a.open(path)
	if err != nil {
		return native.Session{}, err
	}
	defer closeRead(file)
	s, err := readSession(ctx, file, false, 0)
	if err != nil {
		return native.Session{}, err
	}
	s.selection()
	// JSONL 不保存工具 terminate 或 agent_settled，独立扫描不能据此授权写操作。
	s.Busy = s.Busy || s.waiting(0)
	s.Capabilities = []string{enum.AgentActionHistory}
	if s.checkWritable() == nil && slices.Contains(actions, enum.AgentActionArchive) {
		if err := lock(file); err == nil {
			unlock(file)
			s.Capabilities = slices.DeleteFunc(slices.Clone(actions), func(action string) bool { return action == enum.AgentActionCreate })
		} else {
			s.Busy = errors.Is(err, native.ErrBusy)
		}
	}
	return s.Session, nil
}
