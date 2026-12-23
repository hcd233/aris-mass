package openai_response_dto

import (
	"os"
	"testing"

	"github.com/bytedance/sonic"

	proxyutil "github.com/hcd233/aris-mass/internal/application/llmproxy/util"
	"github.com/hcd233/aris-mass/internal/dto"
)

// TestResponseInputItem_ContentUnionPreservesShape 回归线上 400 invalid_type：
// content 为空数组的 input item（典型为回传的 reasoning item）经 DTO 往返后
// 必须仍是 []，不能退化成字符串 ""。
func TestResponseInputItem_ContentUnionPreservesShape(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  string
	}{
		{
			name: "reasoning empty content array",
			raw:  `{"type":"reasoning","id":"rs_1","summary":[],"content":[],"encrypted_content":"enc"}`,
		},
		{
			name: "message empty content array",
			raw:  `{"type":"message","role":"user","content":[]}`,
		},
		{
			name: "message string content",
			raw:  `{"type":"message","role":"user","content":""}`,
		},
		{
			name: "message content parts",
			raw:  `{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var item dto.ResponseInputItem
			if err := sonic.Unmarshal([]byte(tc.raw), &item); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			got, err := sonic.Marshal(&item)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if !jsonEqual(t, got, []byte(tc.raw)) {
				t.Fatalf("round trip mismatch:\n got:  %s\n want: %s", got, tc.raw)
			}
		})
	}
}

// TestResponseInputItem_OutputUnionPreservesShape 回归同类联合类型：
// function_call_output.output 的空数组不能被序列化成空字符串。
func TestResponseInputItem_OutputUnionPreservesShape(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  string
	}{
		{name: "empty output array", raw: `{"type":"function_call_output","call_id":"call_1","output":[]}`},
		{name: "string output", raw: `{"type":"function_call_output","call_id":"call_1","output":"ok"}`},
		{name: "content parts output", raw: `{"type":"function_call_output","call_id":"call_1","output":[{"type":"input_text","text":"ok"}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var item dto.ResponseInputItem
			if err := sonic.Unmarshal([]byte(tc.raw), &item); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			got, err := sonic.Marshal(&item)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if !jsonEqual(t, got, []byte(tc.raw)) {
				t.Fatalf("round trip mismatch:\n got:  %s\n want: %s", got, tc.raw)
			}
		})
	}
}

// TestResponseInput_TopLevelEmptyArrayPreserved 回归 input:[] 不能退化成 input:""。
func TestResponseInput_TopLevelEmptyArrayPreserved(t *testing.T) {
	t.Parallel()
	raw := `{"model":"gpt-5.4","input":[]}`
	var req dto.OpenAICreateResponseReq
	if err := sonic.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	got, err := sonic.Marshal(&req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !jsonEqual(t, got, []byte(raw)) {
		t.Fatalf("round trip mismatch:\n got:  %s\n want: %s", got, raw)
	}
}

// TestMarshalOpenAIResponseBodyForModel_PreservesReasoningEmptyContent 回归真实转发链路：
// 带空 content 数组 reasoning item 与空 output 数组 tool 输出的请求，经上游请求体
// 序列化与再次 DTO 往返后形态不变。
func TestMarshalOpenAIResponseBodyForModel_PreservesReasoningEmptyContent(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("fixtures/response_reasoning_empty_content.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var req dto.OpenAICreateResponseReq
	if err := sonic.Unmarshal(raw, &req); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	body := proxyutil.MarshalOpenAIResponseBodyForModel(&req, "gpt-6.3-astra")
	if !jsonEqual(t, body, raw) {
		t.Fatalf("upstream body mismatch:\n got:  %s\n want: %s", body, raw)
	}
	var again dto.OpenAICreateResponseReq
	if err := sonic.Unmarshal(body, &again); err != nil {
		t.Fatalf("unmarshal upstream body: %v", err)
	}
	bodyAgain := proxyutil.MarshalOpenAIResponseBodyForModel(&again, "gpt-6.3-astra")
	if !jsonEqual(t, bodyAgain, raw) {
		t.Fatalf("second round trip mismatch:\n got:  %s\n want: %s", bodyAgain, raw)
	}
}
