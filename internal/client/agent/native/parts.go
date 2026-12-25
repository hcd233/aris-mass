package native

import (
	"regexp"
	"strings"
	"unicode/utf8"

	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

var partToken = regexp.MustCompile(partIdentifierExpression)

func validPartToken(value string) bool {
	return partToken.MatchString(value) && !secretText.MatchString(value)
}

// VisibleID 在适配器已核实的会话、轮次和原生条目标识上派生稳定、不透明的展示 ID。
func VisibleID(scope ...string) string {
	return tupleID(scope...)
}

// SafePart 只投影对应类型的可见字段，工具指针不得与原生增量共用。
func SafePart(p wire.Part) (wire.Part, error) {
	if !validPartToken(p.ID) {
		return wire.Part{}, ErrNative
	}
	out := wire.Part{ID: p.ID, Type: p.Type}
	switch p.Type {
	case enum.AgentPartText:
		if p.Text == emptyField || !utf8.ValidString(p.Text) {
			return wire.Part{}, ErrNative
		}
		out.Text = p.Text
	case enum.AgentPartReasoning:
		text, _, cut := SafeDetail(p.Text)
		if text == emptyField {
			return wire.Part{}, ErrNative
		}
		out.Text, out.Summary, out.Truncated = text, p.Summary, cut || p.Truncated
	case enum.AgentPartTool:
		if !validPartToken(p.CallID) || !validPartToken(p.Name) {
			return wire.Part{}, ErrNative
		}
		if p.Phase != toolStarted && p.Phase != toolFinished && p.Phase != toolFailed {
			return wire.Part{}, ErrNative
		}
		out.CallID, out.Name, out.Phase = p.CallID, p.Name, p.Phase
		out.Redacted, out.Truncated = p.Redacted, p.Truncated
		out.Input = projectDetail(p.Input, &out)
		if p.Phase != toolStarted {
			out.Output = projectDetail(p.Output, &out)
		}
	default:
		return wire.Part{}, ErrNative
	}
	return out, nil
}

// OmitDetail 在页或任务额度不足时保留块的位置、状态和身份，不再传输可选详情。
func OmitDetail(p wire.Part) wire.Part {
	switch p.Type {
	case enum.AgentPartTool:
		if p.Input != nil || p.Output != nil {
			p.Input, p.Output, p.Truncated = nil, nil, true
		}
	case enum.AgentPartReasoning:
		p.Text, p.Truncated = omittedText, true
	}
	return p
}

func projectDetail(value *string, p *wire.Part) *string {
	if value == nil {
		return nil
	}
	text, hidden, cut := SafeDetail(*value)
	p.Redacted = p.Redacted || hidden
	p.Truncated = p.Truncated || cut
	return &text
}

// EmitPart 仅正文可增量发送。思考和工具须在确认可见且内容完整后 put；工具更新携带完整快照。
func EmitPart(messageID, op string, part wire.Part, emit func(wire.Event) error) error {
	if !validPartToken(messageID) || op != enum.AgentOpPut && (op != enum.AgentOpAppend || part.Type != enum.AgentPartText) {
		return ErrNative
	}
	p, err := SafePart(part)
	if err != nil {
		return err
	}
	for {
		chunk := p
		if p.Type == enum.AgentPartText {
			chunk.Text = strings.Clone(prefix(p.Text, maxDeltaBytes))
		}
		if err := emit(wire.Event{Type: enum.AgentEventPart, MessageID: messageID, Op: op, Part: &chunk}); err != nil {
			return err
		}
		if len(chunk.Text) == len(p.Text) {
			return nil
		}
		p.Text, op = p.Text[len(chunk.Text):], enum.AgentOpAppend
	}
}
