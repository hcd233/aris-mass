package agentwire

import (
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/common/enum"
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
	Seq       int64      `json:"seq"`
	Type      string     `json:"type"`
	SessionID string     `json:"sessionId,omitempty"`
	Title     string     `json:"title,omitempty"`
	Messages  []Message  `json:"messages,omitempty"`
	Before    *string    `json:"before,omitempty"`
	MessageID string     `json:"messageId,omitempty"`
	Text      string     `json:"text,omitempty"`
	CreatedAt *time.Time `json:"createdAt,omitempty"`
	ToolID    string     `json:"toolId,omitempty"`
	Name      string     `json:"name,omitempty"`
	Phase     string     `json:"phase,omitempty"`
	Reason    string     `json:"reason,omitempty"`
}

type Message struct {
	MessageID string    `json:"messageId"`
	Role      string    `json:"role"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

type StreamEvent struct {
	TaskID string `json:"taskId"`
	Event
}

func (r *EventInput) UnmarshalJSON(data []byte) error {
	type body EventInput
	return decodeStrict(data, (*body)(r))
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
