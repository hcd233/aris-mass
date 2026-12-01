package llmproxy_usecase

import (
	"context"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/util"
)

// feedbackResolver 固定候选顺序，并记录调度反馈（429 沉底、额度回写）。
type feedbackResolver struct {
	multiCandidateResolver
	mu          sync.Mutex
	rateLimited []uint
	quotas      map[uint][]vo.QuotaWindow
}

func (r *feedbackResolver) ResolveCandidatesWithAffinity(ctx context.Context, userID uint, alias vo.EndpointAlias, _ service.AffinityHint, matcher func(*aggregate.Endpoint) bool) ([]service.Candidate, enum.AffinityOutcome, error) {
	cands, err := r.ResolveCandidates(ctx, userID, alias, matcher)
	return cands, enum.AffinityOutcomeMiss, err
}

func (r *feedbackResolver) NoteRateLimited(_ context.Context, endpointID uint) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rateLimited = append(r.rateLimited, endpointID)
}

func (r *feedbackResolver) NoteQuota(_ context.Context, endpointID uint, windows []vo.QuotaWindow) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.quotas == nil {
		r.quotas = map[uint][]vo.QuotaWindow{}
	}
	r.quotas[endpointID] = windows
}

type affinityPut struct {
	endpointID uint
	worth      int
	ttl        time.Duration
}

// recordingAffinity 只记录写入，读取恒未命中。
type recordingAffinity struct {
	mu   sync.Mutex
	puts []affinityPut
}

func (a *recordingAffinity) Get(context.Context, uint, string, string) (service.AffinityRecord, bool) {
	return service.AffinityRecord{}, false
}

func (a *recordingAffinity) Put(_ context.Context, _ uint, _, _ string, rec service.AffinityRecord, ttl time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.puts = append(a.puts, affinityPut{endpointID: rec.EndpointID, worth: rec.Worth, ttl: ttl})
}

type staticTokens struct{}

func (staticTokens) GetAccessToken(context.Context, uint) (service.OAuthAccess, error) {
	return service.OAuthAccess{Token: "access", AccountRef: "acc"}, nil
}

func (staticTokens) RefreshIfNeeded(context.Context, uint) error { return nil }

// sequencedMessageProxy 第一次返回带额度头的 429，之后成功并在响应头里带回额度。
type sequencedMessageProxy struct {
	mockAnthropicProxyForAnthropic
	calls       int
	endpointIDs []uint
}

func (p *sequencedMessageProxy) ForwardCreateMessage(ctx context.Context, ep vo.UpstreamEndpoint, _ []byte) (*dto.AnthropicMessage, error) {
	p.calls++
	p.endpointIDs = append(p.endpointIDs, ep.EndpointID)
	if p.calls == 1 {
		return nil, &model.UpstreamError{StatusCode: http.StatusTooManyRequests, Headers: map[string]string{
			"Anthropic-Ratelimit-Unified-5h-Utilization": "0.99",
			"Anthropic-Ratelimit-Unified-5h-Reset":       "1796126400",
		}}
	}
	if headers := util.GetPassthroughResponseHeaders(ctx); headers != nil {
		headers["Anthropic-Ratelimit-Unified-7d-Utilization"] = "0.3"
		headers["Anthropic-Ratelimit-Unified-7d-Reset"] = "1796600000"
	}
	cacheRead, text := 3000, "done"
	return &dto.AnthropicMessage{
		ID:      "ok",
		Role:    enum.RoleAssistant,
		Content: []*dto.AnthropicContentBlock{{Type: enum.AnthropicContentBlockTypeText, Text: &text}},
		Usage:   &dto.AnthropicUsage{InputTokens: 10, OutputTokens: 5, CacheReadInputTokens: &cacheRead},
	}, nil
}

func (p *sequencedMessageProxy) OpenCreateMessageStream(context.Context, vo.UpstreamEndpoint, []byte) (io.ReadCloser, error) {
	return nil, io.EOF
}

// storeCapturingSubmitter 记录消息落库任务。
type storeCapturingSubmitter struct {
	mu     sync.Mutex
	stores []*dto.MessageStoreTask
}

func (s *storeCapturingSubmitter) SubmitModelCallAuditTask(*dto.ModelCallAuditTask) error { return nil }

func (s *storeCapturingSubmitter) SubmitMessageStoreTask(task *dto.MessageStoreTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stores = append(s.stores, task)
	return nil
}

func feedbackCandidates(t *testing.T, auth enum.EndpointAuthType) []service.Candidate {
	t.Helper()
	cands := make([]service.Candidate, 0, 2)
	for _, id := range []uint{1, 2} {
		apiKey := "k"
		if auth.IsOAuth() {
			apiKey = ""
		}
		ep, err := aggregate.CreateEndpoint(id, "ep", "", "https://api.anthropic.com/v1", apiKey, false, false, true, false, auth)
		if err != nil {
			t.Fatalf("CreateEndpoint: %v", err)
		}
		ep.SetOAuthStatus(enum.OAuthCredentialStatusActive)
		m, err := aggregate.CreateModel(id, "claude", "claude-opus-4", id, true, 200000, 64000, []enum.InputModality{enum.InputModalityText})
		if err != nil {
			t.Fatalf("CreateModel: %v", err)
		}
		cands = append(cands, service.Candidate{Endpoint: ep, Model: m})
	}
	return cands
}

func feedbackRequestCtx(t *testing.T) context.Context {
	t.Helper()
	ctx := context.WithValue(t.Context(), constant.CtxKeyUserID, uint(1))
	ctx = context.WithValue(ctx, constant.CtxKeyPassthroughHeaders, map[string]string{
		"X-Claude-Code-Session-Id":      "cc-session",
		"X-Claude-Code-Agent-Id":        "agent-a",
		"X-Claude-Code-Parent-Agent-Id": "root",
	})
	return context.WithValue(ctx, constant.CtxKeyPassthroughResponseHeaders, map[string]string{})
}

func feedbackRequest() *dto.AnthropicCreateMessageRequest {
	stream := false
	return &dto.AnthropicCreateMessageRequest{Body: &dto.AnthropicCreateMessageReq{
		Model:    "claude",
		Messages: []*dto.AnthropicMessageParam{{Role: enum.RoleUser, Content: &dto.AnthropicMessageContent{Text: "hi"}}},
		Stream:   &stream,
	}}
}

// TestSubscriptionFeedbackOnFallback 订阅端点 429：回写沉底与 429 响应头里的额度；
// fallback 成功后亲和指向新端点（价值取缓存读取、5 分钟），额度取成功响应头，会话 metadata 带三个 aris_* 键。
func TestSubscriptionFeedbackOnFallback(t *testing.T) {
	t.Parallel()
	resolver := &feedbackResolver{multiCandidateResolver: multiCandidateResolver{cands: feedbackCandidates(t, enum.EndpointAuthOAuthAnthropic)}}
	affinity := &recordingAffinity{}
	submitter := &storeCapturingSubmitter{}
	proxy := &sequencedMessageProxy{}
	uc := usecase.NewAnthropicUseCase(resolver, &mockAnthropicListModels{}, &mockAnthropicCountTokens{}, proxy, &mockOpenAIProxy{}, submitter, nil, nil, affinity, staticTokens{})

	if _, err := uc.CreateMessage(feedbackRequestCtx(t), feedbackRequest()); err != nil {
		t.Fatalf("CreateMessage: %v", err)
	}
	if len(resolver.rateLimited) != 1 || resolver.rateLimited[0] != 1 {
		t.Fatalf("rateLimited = %v, want [1]", resolver.rateLimited)
	}
	if len(proxy.endpointIDs) != 2 || proxy.endpointIDs[0] != 1 || proxy.endpointIDs[1] != 2 {
		t.Fatalf("upstream endpoint IDs = %v, want [1 2] (transport counts in-flight by it)", proxy.endpointIDs)
	}
	if ws := resolver.quotas[1]; len(ws) != 1 || ws[0].Key != constant.OAuthQuotaWindowFiveHour || ws[0].UsedPercent != 99 {
		t.Fatalf("quota from 429 headers = %+v", ws)
	}
	if ws := resolver.quotas[2]; len(ws) != 1 || ws[0].Key != constant.OAuthQuotaWindowSevenDay {
		t.Fatalf("quota from success headers = %+v", ws)
	}
	if len(affinity.puts) != 1 || affinity.puts[0] != (affinityPut{endpointID: 2, worth: 3000, ttl: constant.AffinityTTL}) {
		t.Fatalf("affinity puts = %+v, want one put to endpoint 2", affinity.puts)
	}
	if len(submitter.stores) != 1 {
		t.Fatalf("stores = %d, want 1", len(submitter.stores))
	}
	md := submitter.stores[0].Metadata
	if md[constant.SessionMetadataClientSessionID] != "cc-session" || md[constant.SessionMetadataAgentID] != "agent-a" || md[constant.SessionMetadataParentAgentID] != "root" {
		t.Fatalf("metadata = %v", md)
	}
}

// TestAPIKey429NotSunk api_key 端点被 429 不写沉底，也不解析额度头。
func TestAPIKey429NotSunk(t *testing.T) {
	t.Parallel()
	resolver := &feedbackResolver{multiCandidateResolver: multiCandidateResolver{cands: feedbackCandidates(t, enum.EndpointAuthAPIKey)}}
	affinity := &recordingAffinity{}
	uc := usecase.NewAnthropicUseCase(resolver, &mockAnthropicListModels{}, &mockAnthropicCountTokens{}, &sequencedMessageProxy{}, &mockOpenAIProxy{}, &storeCapturingSubmitter{}, nil, nil, affinity, nil)

	if _, err := uc.CreateMessage(feedbackRequestCtx(t), feedbackRequest()); err != nil {
		t.Fatalf("CreateMessage: %v", err)
	}
	if len(resolver.rateLimited) != 0 || len(resolver.quotas) != 0 {
		t.Fatalf("rateLimited = %v quotas = %v, want none for api_key", resolver.rateLimited, resolver.quotas)
	}
	if len(affinity.puts) != 1 || affinity.puts[0].endpointID != 2 {
		t.Fatalf("affinity puts = %+v, want endpoint 2", affinity.puts)
	}
}
