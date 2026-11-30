package openai_response_dto

import (
	"strings"
	"testing"

	"github.com/bytedance/sonic"

	proxyutil "github.com/hcd233/aris-mass/internal/application/llmproxy/util"
	"github.com/hcd233/aris-mass/internal/dto"
)

// stableToolReqBody function tool 参数含多个属性（map），用于暴露 map 迭代顺序随机导致的字节漂移。
const stableToolReqBody = `{"model":"gpt-5-codex","input":"hi","tools":[{"type":"function","name":"shell","parameters":{"type":"object","properties":{"command":{"type":"array","items":{"type":"string"}},"workdir":{"type":"string"},"timeout_ms":{"type":"number"},"justification":{"type":"string"},"with_escalated_permissions":{"type":"boolean"}},"required":["command"]}}]}`

// TestResponseToolMarshalStable 回归：ResponseTool 自定义 MarshalJSON 必须按 key 排序输出，
// 否则上游 prompt cache 在 tools 段即 miss（Codex 链路 cached_tokens 恒为 0）。
func TestResponseToolMarshalStable(t *testing.T) {
	t.Parallel()
	var req dto.OpenAICreateResponseReq
	if err := sonic.Unmarshal([]byte(stableToolReqBody), &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	marshalers := map[string]func() []byte{
		"sonic.Marshal": func() []byte {
			b, err := sonic.Marshal(&req)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			return b
		},
		"MarshalOpenAIResponseBodyForModel": func() []byte {
			return proxyutil.MarshalOpenAIResponseBodyForModel(&req, "gpt-5-codex")
		},
	}
	for name, marshal := range marshalers {
		first := string(marshal())
		if !strings.Contains(first, `"properties":{"command":`) {
			t.Fatalf("%s: properties not sorted by key: %s", name, first)
		}
		for range 50 {
			if got := string(marshal()); got != first {
				t.Fatalf("%s: output drifted\nfirst: %s\ngot:   %s", name, first, got)
			}
		}
	}
}
