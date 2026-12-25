package pi

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

type block struct {
	Type      string                 `json:"type"`
	Text      string                 `json:"text"`
	Thinking  string                 `json:"thinking"`
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	Arguments sonic.NoCopyRawMessage `json:"arguments"`
	Hidden    bool                   `json:"hidden"`
	Redacted  bool                   `json:"redacted"`
}

func (m message) blocks() ([]block, error) {
	if m.Hidden || m.Redacted {
		return nil, nil
	}
	if len(m.Content) > noBytes && m.Content[firstByte] == '"' {
		var text string
		if sonic.Unmarshal(m.Content, &text) != nil {
			return nil, native.ErrTargetChanged
		}
		return []block{{Type: textKind, Text: text}}, nil
	}
	var blocks []block
	if sonic.Unmarshal(m.Content, &blocks) != nil || blocks == nil {
		return nil, native.ErrTargetChanged
	}
	return blocks, nil
}

func (m message) text() (string, error) {
	blocks, err := m.blocks()
	if err != nil {
		return emptyField, err
	}
	var body strings.Builder
	for _, b := range blocks {
		if b.Type == textKind && !b.Hidden && !b.Redacted {
			body.WriteString(b.Text)
		}
	}
	return body.String(), nil
}

// 消息内用内容索引和调用标识核对持久快照，对外再用各自的消息作用域隔离。
type contents struct {
	parts     []wire.Part
	calls     map[string]int
	toolCount int
	explicit  map[int]bool // 有明确内容或省略裁决即禁止回填；不代表调用完成。
}

func (b block) part(index int) (wire.Part, bool) {
	p := wire.Part{ID: strconv.Itoa(index)}
	switch b.Type {
	case textKind:
		p.Type, p.Text = enum.AgentPartText, b.Text
	case thinkingKind:
		if b.Thinking == emptyField || privateText(b.Thinking, argumentRoot) {
			return p, false
		}
		p.Type, p.Text = enum.AgentPartReasoning, b.Thinking
	case callKind:
		if strings.TrimSpace(b.ID) == emptyField {
			return p, false
		}
		p.Type, p.Phase, p.Name = enum.AgentPartTool, started, b.Name
		p.CallID = native.VisibleID(b.ID)
		p.Input, p.Redacted = arguments(b.Arguments)
	default:
		return p, false
	}
	safe, err := native.SafePart(p)
	if p.Type == enum.AgentPartReasoning && safe.Text != p.Text && privateText(safe.Text, argumentRoot) {
		return p, false
	}
	return safe, err == nil
}

// 跨块才可识别的凭据不能通过多个单独的安全投影拼回来。
func (c *contents) checkThoughts(thoughts []string) {
	if _, hidden, _ := native.SafeDetailBlocks(thoughts); !hidden && !slices.ContainsFunc(thoughts, fragment) &&
		!argumentEcho.MatchString(strings.Join(thoughts, emptyField)) {
		return
	}
	for i, p := range c.parts {
		if p.Type == enum.AgentPartReasoning {
			c.parts[i].Text = redactedText
		}
	}
}

func (c *contents) add(part wire.Part, call string) {
	if part.Type == enum.AgentPartTool {
		if c.calls == nil {
			c.calls = map[string]int{}
			c.explicit = map[int]bool{}
		}
		if _, duplicate := c.calls[call]; duplicate {
			c.calls[call] = missingPart
			return
		}
		c.calls[call] = len(c.parts)
	}
	c.parts = append(c.parts, part)
}

func (m message) project() (*contents, error) {
	blocks, err := m.blocks()
	if err != nil {
		return nil, err
	}
	body := &contents{}
	thoughts := []string{}
	var hiddenThought bool
	for i, b := range blocks {
		if b.Type == callKind {
			body.toolCount++
		}
		if b.Type == thinkingKind && (b.Hidden || b.Redacted) {
			hiddenThought = true
		}
		if b.Hidden || b.Redacted || b.Type == thinkingKind && hiddenThought {
			continue
		}
		if b.Type == thinkingKind && b.Thinking != emptyField {
			thoughts = append(thoughts, b.Thinking)
		}
		safe, ok := b.part(i)
		if !ok {
			continue
		}
		body.add(safe, b.ID)
	}
	if len(thoughts) > singlePart {
		body.checkThoughts(thoughts)
	}
	if len(body.parts) > singlePart && body.plain() {
		var text strings.Builder
		for _, p := range body.parts {
			text.WriteString(p.Text)
		}
		body.parts = body.parts[:singlePart]
		body.parts[firstPart].Text = text.String()
	}
	return body, nil
}

func (c *contents) visible(scope string, i int) wire.Part {
	p := c.parts[i]
	if i == firstPart && p.Type == enum.AgentPartText {
		p.ID = scope // 旧 delta 在消费端等价于 messageId 同名的首块。
	} else {
		p.ID = native.VisibleID(scope, p.ID, p.Type)
	}
	if p.Type == enum.AgentPartTool {
		p.CallID = native.VisibleID(scope, p.CallID)
	}
	return p
}

func (c *contents) plain() bool {
	return !slices.ContainsFunc(c.parts, func(p wire.Part) bool { return p.Type != enum.AgentPartText })
}

func (c *contents) history(m *wire.Message, scope string) {
	if len(c.parts) == singlePart && c.parts[firstPart].Type == enum.AgentPartText {
		m.Text = c.parts[firstPart].Text
		return
	}
	m.Parts = make([]wire.Part, len(c.parts))
	for i := range c.parts {
		m.Parts[i] = c.visible(scope, i)
	}
}

type resultBlock struct {
	Data     sonic.NoCopyRawMessage `json:"data"`
	Type     string                 `json:"type"`
	Text     *string                `json:"text"`
	Hidden   bool                   `json:"hidden"`
	Redacted bool                   `json:"redacted"`
}

func (b resultBlock) valid() bool {
	if b.Type == imageKind {
		// 只验证 data 是非空字符串，不解码或传递图片。
		return len(b.Data) > emptyJSONStringBytes && b.Data[firstByte] == '"'
	}
	return b.Type == textKind && b.Text != nil
}

type outcome struct {
	call, name, phase string
	output            *string
	redacted, cut     bool
	hasContent        bool
	malformed         bool
}

func (m message) outcome() *outcome {
	if m.CallID == emptyField {
		return nil
	}
	out := &outcome{call: m.CallID, name: m.ToolName, phase: finished}
	if m.IsError == nil {
		out.malformed = true
		return out
	}
	if *m.IsError {
		out.phase = failed
	}
	out.redacted = m.Hidden || m.Redacted
	if len(m.Content) == noBytes {
		out.hasContent = out.redacted
		return out
	}
	// Pi 的工具结果必须是内容数组。损坏的对象不是已确认的空结果或遮蔽结果。
	var blocks []resultBlock
	if sonic.Unmarshal(m.Content, &blocks) != nil || blocks == nil {
		out.malformed = true
		return out
	}
	texts := []string{}
	for _, b := range blocks {
		if !b.valid() {
			out.malformed = true
			return out
		}
		// 不跨越不可见块拼接，也不能把后面的无标记尾片作为独立结果重新发布。
		if b.Type == imageKind || b.Hidden || b.Redacted {
			out.redacted = true
		}
		if !out.redacted {
			texts = append(texts, *b.Text)
		}
	}
	out.hasContent = true
	if len(blocks) == emptyList && !out.redacted {
		out.output = new(string)
	} else if len(texts) != emptyList {
		out.setOutput(texts)
	}
	return out
}

// Pi 校验失败会在错误正文中重新序列化原始参数，不能只清洗 toolCall.arguments。
var argumentEcho = regexp.MustCompile(argumentEchoExpression)

func (out *outcome) setOutput(texts []string) {
	flat := strings.Join(texts, emptyField)
	if argumentEcho.MatchString(flat) || slices.ContainsFunc(texts, fragment) {
		out.redacted = true
		return
	}
	// URI 标记可能跨块，后续块也可能全是没有标记的载荷。只保留已知安全前缀。
	if native.HasBinaryDetail(flat) {
		out.redacted = true
		i := slices.IndexFunc(texts, native.HasBinaryDetail)
		if i <= firstPart {
			return
		}
		texts = texts[:i]
	}
	if slices.ContainsFunc(texts, func(text string) bool { return privateText(text, argumentRoot) }) {
		out.redacted = true
		return
	}
	text, hidden, cut := native.SafeDetailBlocks(texts)
	out.redacted, out.cut = out.redacted || hidden, cut
	// 规范化可能去掉插在回显标记或 JSON 之前的 ANSI 和控制符，按实际发布值再判一次。
	if hidden && cut || privateText(text, argumentRoot) {
		out.redacted = true
		return
	}
	out.output = &text
}

// 隐藏、重号或无法安全关联的调用不构成完整工具批次。
func (c *contents) completeTools() bool {
	if c == nil || c.toolCount == emptyList || c.toolCount != len(c.calls) {
		return false
	}
	for _, i := range c.calls {
		if i < firstPart || !c.explicit[i] {
			return false
		}
	}
	return true
}

func (c *contents) index(call, name string) int {
	i, ok := c.calls[call]
	if !ok || i < firstPart || name != emptyField && c.parts[i].Name != name {
		return missingPart
	}
	return i
}

func sameDetail(a, b *string) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// 只有字段省略才保留已有值；显式空数组、隐藏内容均替换同一调用上的旧快照。
func (c *contents) apply(result *outcome) int {
	if result == nil {
		return missingPart
	}
	i := c.index(result.call, result.name)
	if i < firstPart {
		return missingPart
	}
	p := &c.parts[i]
	if result.malformed {
		// 损坏并非缺省：关闭调用关联以阻止重放和终止证明，但仍要 put 清除旧展示。
		c.calls[result.call] = missingPart
		c.explicit[i] = true
		p.Phase, p.Output, p.Redacted = started, nil, true
		return i
	}
	if c.explicit[i] && p.Output == nil && p.Redacted {
		// 遮蔽只锁定正文，仍按最新有效结果更新状态。
		if p.Phase == result.phase {
			return missingPart
		}
		p.Phase = result.phase
		return i
	}
	if result.hasContent {
		c.explicit[i] = true
	}
	unchanged := !result.hasContent || sameDetail(p.Output, result.output)
	if p.Phase == result.phase && unchanged && (!result.redacted || p.Redacted) && (!result.cut || p.Truncated) {
		return missingPart
	}
	p.Phase = result.phase
	if result.hasContent {
		p.Output = result.output
	}
	p.Redacted = p.Redacted || result.redacted
	p.Truncated = p.Truncated || result.cut
	return i
}

var internalField = regexp.MustCompile(internalFieldExpression)

// 仅投影完整参数对象，含内部对象的参数整体省略。认证信息由 SafePart 统一处理。
func arguments(raw sonic.NoCopyRawMessage) (*string, bool) {
	if len(raw) == noBytes || string(raw) == nullParent {
		return nil, false
	}
	var fields map[string]sonic.NoCopyRawMessage
	if sonic.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, true
	}
	var hidden bool
	for key, value := range fields {
		if strings.EqualFold(key, hiddenField) || strings.EqualFold(key, redactedField) {
			return nil, true
		}
		if internalField.MatchString(key) || native.HasBinaryDetail(key) || privateValue(value, argumentRoot) {
			delete(fields, key)
			hidden = true
		}
	}
	data, err := sonic.ConfigStd.Marshal(fields)
	if err != nil {
		return nil, true
	}
	text := string(data)
	return &text, hidden
}

// 不能只删去一个未闭合对象，否则后续块可能只剩敏感值。
func fragment(text string) bool {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, jsonObjectStart) || strings.HasPrefix(text, objectsPrefix) || strings.HasPrefix(text, stringsPrefix) {
		return !sonic.Valid([]byte(text))
	}
	return false
}

func privateText(text string, depth int) bool {
	if native.HasBinaryDetail(text) || argumentEcho.MatchString(text) {
		return true
	}
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, jsonObjectStart) || strings.HasPrefix(text, jsonArrayStart) && strings.HasSuffix(text, jsonArrayEnd) {
		return privateValue(sonic.NoCopyRawMessage(text), depth+depthStep)
	}
	return false
}

func privateValue(raw sonic.NoCopyRawMessage, depth int) bool {
	if len(raw) == noBytes || depth > maxArgDepth {
		return true
	}
	switch raw[firstByte] {
	case '{':
		var fields map[string]sonic.NoCopyRawMessage
		if sonic.Unmarshal(raw, &fields) != nil {
			return true
		}
		for key, value := range fields {
			if internalField.MatchString(key) || native.HasBinaryDetail(key) || privateValue(value, depth+depthStep) {
				return true
			}
		}
	case '[':
		var argv []string
		if sonic.Unmarshal(raw, &argv) == nil && len(argv) > singleArgument {
			if _, hidden, _ := native.SafeDetailBlocks(argv); hidden {
				return true
			}
		}
		var values []sonic.NoCopyRawMessage
		return sonic.Unmarshal(raw, &values) != nil || slices.ContainsFunc(values, func(value sonic.NoCopyRawMessage) bool {
			return privateValue(value, depth+depthStep)
		})
	case '"':
		var text string
		return sonic.Unmarshal(raw, &text) != nil || privateText(text, depth)
	}
	return false
}
