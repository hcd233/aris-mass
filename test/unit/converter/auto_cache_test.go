package converter

import (
	"strings"
	"testing"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/converter"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/dto"
)

func TestApplyAutoCacheControlSetsTopLevelEphemeral(t *testing.T) {
	t.Parallel()

	req := longAnthropicRequest()

	if applied := converter.ApplyAutoCacheControl(req); !applied {
		t.Fatal("expected auto cache control to be applied")
	}
	if req.CacheControl == nil {
		t.Fatal("expected top-level cache_control")
	}
	if req.CacheControl.Type != enum.AnthropicCacheControlTypeEphemeral {
		t.Fatalf("unexpected cache control type %q", req.CacheControl.Type)
	}
}

func TestApplyAutoCacheControlSkipsShortPrefix(t *testing.T) {
	t.Parallel()

	req := &dto.AnthropicCreateMessageReq{
		System:   &dto.AnthropicMessageContent{Text: "short system"},
		Messages: []*dto.AnthropicMessageParam{{Role: enum.RoleUser, Content: &dto.AnthropicMessageContent{Text: "hi"}}},
	}

	if applied := converter.ApplyAutoCacheControl(req); applied {
		t.Fatal("expected short prompt to be skipped")
	}
	if req.CacheControl != nil {
		t.Fatal("expected no cache_control on short prompt")
	}
}

func TestApplyAutoCacheControlSkipsClientCacheControl(t *testing.T) {
	t.Parallel()

	req := longAnthropicRequest()
	req.CacheControl = &dto.CacheControl{Type: "custom"}

	if applied := converter.ApplyAutoCacheControl(req); applied {
		t.Fatal("expected existing top-level cache_control to be preserved")
	}
	if req.CacheControl.Type != "custom" {
		t.Fatalf("client cache_control was overwritten: %q", req.CacheControl.Type)
	}
}

func TestApplyAutoCacheControlSkipsToolCacheControl(t *testing.T) {
	t.Parallel()

	req := longAnthropicRequest()
	desc := "tool"
	req.Tools = []*dto.AnthropicTool{{
		Name:         &desc,
		Description:  &desc,
		CacheControl: &dto.CacheControl{Type: enum.AnthropicCacheControlTypeEphemeral},
	}}

	if applied := converter.ApplyAutoCacheControl(req); applied {
		t.Fatal("expected existing tool cache_control to be respected")
	}
	if req.CacheControl != nil {
		t.Fatal("expected no top-level cache_control when tools already set one")
	}
}

func longAnthropicRequest() *dto.AnthropicCreateMessageReq {
	return &dto.AnthropicCreateMessageReq{
		Model:  "claude",
		System: &dto.AnthropicMessageContent{Text: strings.Repeat("system prompt ", 500)},
		Messages: []*dto.AnthropicMessageParam{{
			Role:    enum.RoleUser,
			Content: &dto.AnthropicMessageContent{Text: strings.Repeat("user prompt ", 500)},
		}},
	}
}
