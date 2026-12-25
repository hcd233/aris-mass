package agentwire

import (
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

type EventInput struct {
	BootID string  `json:"bootId"`
	TaskID string  `json:"taskId"`
	Events []Event `json:"events"`
}

type EventResult struct {
	AckSeq int64  `json:"ackSeq"`
	State  string `json:"state"`
}

type Event struct {
	Seq         int64      `json:"seq"`
	Type        string     `json:"type"`
	SessionID   string     `json:"sessionId,omitempty"`
	Title       string     `json:"title,omitempty"`
	Messages    []Message  `json:"messages,omitempty"`
	Before      *string    `json:"before,omitempty"`
	MessageID   string     `json:"messageId,omitempty"`
	Text        string     `json:"text,omitempty"`
	CreatedAt   *time.Time `json:"createdAt,omitempty"`
	ToolID      string     `json:"toolId,omitempty"`
	Name        string     `json:"name,omitempty"`
	Phase       string     `json:"phase,omitempty"`
	Reason      string     `json:"reason,omitempty"`
	Part        *Part      `json:"part,omitempty"`
	Op          string     `json:"op,omitempty"`
	RoutedModel string     `json:"routedModel,omitempty"`
}

type Message struct {
	MessageID string    `json:"messageId"`
	Role      string    `json:"role"`
	Text      string    `json:"text,omitempty"`
	Parts     []Part    `json:"parts,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// Part 是有序的可见消息块。工具的空输入或空结果与原生端未提供该字段不同。
type Part struct {
	ID        string  `json:"id"`
	Type      string  `json:"type"`
	Text      string  `json:"text,omitempty"`
	Summary   bool    `json:"summary,omitempty"`
	CallID    string  `json:"callId,omitempty"`
	Name      string  `json:"name,omitempty"`
	Phase     string  `json:"phase,omitempty"`
	Input     *string `json:"input,omitempty"`
	Output    *string `json:"output,omitempty"`
	Truncated bool    `json:"truncated,omitempty"`
	Redacted  bool    `json:"redacted,omitempty"`
}

type StreamEvent struct {
	TaskID string `json:"taskId"`
	Event
}

func (r *EventInput) UnmarshalJSON(data []byte) error {
	type body EventInput
	return decodeStrict(data, (*body)(r))
}

func (m *Message) UnmarshalJSON(data []byte) error {
	type body Message
	var v body
	fields, err := decodeFields(data, &v)
	if err != nil || hasEmpty(fields["text"], fields["parts"]) || fields["text"] != nil && fields["parts"] != nil {
		return ierr.ErrBadRequest
	}
	*m = Message(v)
	return nil
}

func (p *Part) UnmarshalJSON(data []byte) error {
	type body Part
	var v body
	fields, err := decodeFields(data, &v)
	if err != nil || hasEmpty(fields["text"], fields["callId"], fields["name"], fields["phase"]) ||
		hasEmpty(fields["summary"], fields["truncated"], fields["redacted"]) {
		return ierr.ErrBadRequest
	}
	if fields["input"] != nil && v.Input == nil || fields["output"] != nil && v.Output == nil {
		return ierr.ErrBadRequest
	}
	if fields["summary"] != nil && v.Type != enum.AgentPartReasoning ||
		fields["redacted"] != nil && v.Type != enum.AgentPartTool ||
		fields["truncated"] != nil && v.Type == enum.AgentPartText {
		return ierr.ErrBadRequest
	}
	*p = Part(v)
	return nil
}

func (e *Event) UnmarshalJSON(data []byte) error {
	type body Event
	var v body
	fields, err := decodeFields(data, &v)
	if err != nil {
		return err
	}
	for key, raw := range fields {
		if key == fieldBefore && v.Type == enum.AgentEventHistory {
			continue // v1 与 v2 的末页游标均为 null。
		}
		if hasEmpty(raw) {
			return ierr.ErrBadRequest
		}
	}
	*e = Event(v)
	return nil
}

// 避免嵌入的 Event 接管整个流帧的解码，丢失 taskId。
func (e *StreamEvent) UnmarshalJSON(data []byte) error {
	type eventFields Event
	type record struct {
		TaskID string `json:"taskId"`
		eventFields
	}
	var v record
	if err := decodeStrict(data, &v); err != nil {
		return err
	}
	*e = StreamEvent{TaskID: v.TaskID, Event: Event(v.eventFields)}
	return nil
}

func (e Event) MarshalJSON() ([]byte, error) {
	record := StreamEvent{Event: e}
	return record.MarshalJSON()
}

// MarshalJSON 保留 history 的空消息数组和空游标，其他事件不带这两个字段。
func (e StreamEvent) MarshalJSON() ([]byte, error) {
	type eventFields Event
	type record struct {
		TaskID string `json:"taskId,omitempty"`
		eventFields
	}
	value := record{e.TaskID, eventFields(e.Event)}
	if e.Type != enum.AgentEventHistory {
		return sonic.Marshal(value)
	}
	type history struct {
		record
		Messages []Message `json:"messages"`
		Before   *string   `json:"before"`
	}
	return sonic.Marshal(history{value, e.Messages, e.Before})
}
