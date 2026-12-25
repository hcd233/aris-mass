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
	Type    string                 `json:"type"`
	Version int                    `json:"version"`
	ID      string                 `json:"id"`
	Parent  sonic.NoCopyRawMessage `json:"parentId"`
	CWD     string                 `json:"cwd"`
	Name    string                 `json:"name"`
	Time    time.Time              `json:"timestamp"`
	Message message                `json:"message"`
}

type message struct {
	Role      string                 `json:"role"`
	Content   sonic.NoCopyRawMessage `json:"content"`
	Timestamp int64                  `json:"timestamp"`
	Stop      string                 `json:"stopReason"`
}

type block struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func (m message) text() (string, error) {
	if m.Role != roleAssistant && m.Role != roleUser {
		return emptyField, nil
	}
	var text string
	if len(m.Content) > noBytes && m.Content[firstByte] == '"' {
		if sonic.Unmarshal(m.Content, &text) != nil {
			return emptyField, native.ErrTargetChanged
		}
		return text, nil
	}
	var blocks []block
	if sonic.Unmarshal(m.Content, &blocks) != nil || blocks == nil {
		return emptyField, native.ErrTargetChanged
	}
	var body strings.Builder
	for _, b := range blocks {
		if b.Type == textKind {
			body.WriteString(b.Text)
		}
	}
	return body.String(), nil
}

type node struct {
	parent  string
	at      int64
	stop    string
	visible wire.Message
}

type session struct {
	native.Session
	leaf     string
	titleID  string
	prefix   []byte
	nodes    map[string]node
	bytes    int
	readOnly bool
}

func (s *session) add(e entry, readText bool) error {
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
	var n node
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
	case modelChange, thinkingChange, usage, compaction, contextEdit, branchSummary, custom, customMessage, label:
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
	text, err := m.text()
	if err != nil {
		return err
	}
	s.bytes += len(text)
	if s.bytes > maxText {
		return native.ErrOutputLimit
	}
	n.visible.Text = text
	return nil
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
	return len(s.prefix) > noPrefix && bytes.Equal(s.prefix, before.prefix) && len(s.nodes) == len(before.nodes)+count
}

func readSession(ctx context.Context, file *os.File, readText bool, prefix int64) (*session, error) {
	before, err := file.Stat()
	if err != nil {
		return nil, native.ErrNative
	}
	s := &session{nodes: map[string]node{}}
	var source io.Reader = file
	var digest hash.Hash
	if prefix > noPrefix {
		// 两次读取只对同样长度的原文件计算摘要，避免另开文件或缓存正文。
		digest = sha256.New()
		source = io.MultiReader(io.TeeReader(io.LimitReader(file, prefix), digest), file)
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
	}
	s.Busy = s.Busy || s.waiting()
	return s, nil
}

// 独立终端未必持有文件锁，在有效的用户输入与助手落盘之间也禁止写入。
func (s *session) waiting() bool {
	for id := s.leaf; id != emptyField; {
		n := s.nodes[id]
		switch n.visible.Role {
		case roleUser:
			return true
		case roleAssistant:
			return n.stop == pending || n.stop == deferred || n.stop == toolUse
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

func (s *session) history(in wire.TaskInput) (wire.Event, error) {
	messages := []wire.Message{}
	root := emptyField
	for id := s.leaf; id != emptyField; {
		n := s.nodes[id]
		root, id = id, n.parent
		if n.visible.Text != emptyField {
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
		out.Sessions = append(out.Sessions, s)
		return nil
	})
	return err
}

func (a *adapter) metadata(ctx context.Context, path string, actions []string) (native.Session, error) {
	file, err := a.open(path)
	if err != nil {
		return native.Session{}, err
	}
	defer closeRead(file)
	s, err := readSession(ctx, file, false, noPrefix)
	if err != nil {
		return native.Session{}, err
	}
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
