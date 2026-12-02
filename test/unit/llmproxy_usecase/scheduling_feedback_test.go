package llmproxy_usecase

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/port"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/infrastructure/httpclient"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
)

// recordingFeedback 只接收反馈，不承担候选查询。
type recordingFeedback struct {
	rateLimited []uint
	quotas      map[uint][]vo.QuotaWindow
	observedAt  time.Time
}

func (r *recordingFeedback) Mark(_ context.Context, endpointID uint) {
	r.rateLimited = append(r.rateLimited, endpointID)
}
func (r *recordingFeedback) Record(_ context.Context, endpointID uint, windows []vo.QuotaWindow, at time.Time) {
	if r.quotas == nil {
		r.quotas = make(map[uint][]vo.QuotaWindow)
	}
	r.quotas[endpointID] = windows
	r.observedAt = at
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
	// 模拟 transport 在拿到响应头后交付额度，而不是让审计收尾模拟 HTTP 层。
	observer := ctx.Value(constant.CtxKeyAttemptTicket).(interface {
		ObserveQuotaHeaders(context.Context, http.Header, time.Time)
	})
	if p.calls == 1 {
		h := http.Header{}
		h.Set("Anthropic-Ratelimit-Unified-5h-Utilization", "0.99")
		h.Set("Anthropic-Ratelimit-Unified-5h-Reset", "1796126400")
		observer.ObserveQuotaHeaders(ctx, h, time.Unix(1800000000, 0))
		return nil, &model.UpstreamError{StatusCode: http.StatusTooManyRequests}
	}
	h := http.Header{}
	h.Set("Anthropic-Ratelimit-Unified-7d-Utilization", "0.3")
	h.Set("Anthropic-Ratelimit-Unified-7d-Reset", "1796600000")
	observer.ObserveQuotaHeaders(ctx, h, time.Unix(1800000010, 0))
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
	resolver := &multiCandidateResolver{cands: feedbackCandidates(t, enum.EndpointAuthOAuthAnthropic)}
	feedback := &recordingFeedback{}
	affinity := &recordingAffinity{}
	submitter := &storeCapturingSubmitter{}
	proxy := &sequencedMessageProxy{}
	uc := usecase.NewAnthropicUseCase(resolver, &mockAnthropicListModels{}, &mockAnthropicCountTokens{}, proxy, &mockOpenAIProxy{}, submitter, nil, nil, &usecase.SchedulingFeedback{Sink: feedback, Quota: feedback, Affinity: affinity}, staticTokens{})

	if _, err := uc.CreateMessage(feedbackRequestCtx(t), feedbackRequest()); err != nil {
		t.Fatalf("CreateMessage: %v", err)
	}
	if len(feedback.rateLimited) != 1 || feedback.rateLimited[0] != 1 {
		t.Fatalf("rateLimited = %v, want [1]", feedback.rateLimited)
	}
	if len(proxy.endpointIDs) != 2 || proxy.endpointIDs[0] != 1 || proxy.endpointIDs[1] != 2 {
		t.Fatalf("upstream endpoint IDs = %v, want [1 2] (transport counts in-flight by it)", proxy.endpointIDs)
	}
	if ws := feedback.quotas[1]; len(ws) != 1 || ws[0].Key != constant.OAuthQuotaWindowFiveHour || ws[0].UsedPercent != 99 {
		t.Fatalf("quota from 429 headers = %+v", ws)
	}
	if ws := feedback.quotas[2]; len(ws) != 1 || ws[0].Key != constant.OAuthQuotaWindowSevenDay {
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
	resolver := &multiCandidateResolver{cands: feedbackCandidates(t, enum.EndpointAuthAPIKey)}
	feedback := &recordingFeedback{}
	affinity := &recordingAffinity{}
	uc := usecase.NewAnthropicUseCase(resolver, &mockAnthropicListModels{}, &mockAnthropicCountTokens{}, &sequencedMessageProxy{}, &mockOpenAIProxy{}, &storeCapturingSubmitter{}, nil, nil, &usecase.SchedulingFeedback{Sink: feedback, Quota: feedback, Affinity: affinity}, nil)

	if _, err := uc.CreateMessage(feedbackRequestCtx(t), feedbackRequest()); err != nil {
		t.Fatalf("CreateMessage: %v", err)
	}
	if len(feedback.rateLimited) != 0 || len(feedback.quotas) != 0 {
		t.Fatalf("rateLimited = %v quotas = %v, want none for api_key", feedback.rateLimited, feedback.quotas)
	}
	if len(affinity.puts) != 1 || affinity.puts[0].endpointID != 2 {
		t.Fatalf("affinity puts = %+v, want endpoint 2", affinity.puts)
	}
}

func TestResolverDoesNotRequireSchedulingWrites(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeFor[service.EndpointResolver]()
	for _, name := range []string{"NoteQuota", "NoteRateLimited"} {
		if _, ok := typ.MethodByName(name); ok {
			t.Errorf("candidate queries must not require %s", name)
		}
	}
}

// 即使客户端还没打开流，头里的 reset-after 已经被锚定到收头时刻并交付。
func TestCodexQuotaDeliveredBeforeStreamRead(t *testing.T) { //nolint:paralleltest // initializes local HTTP client
	httpclient.InitHTTPClient()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Codex-Primary-Used-Percent", "42")
		w.Header().Set("X-Codex-Primary-Window-Minutes", "300")
		w.Header().Set("X-Codex-Primary-Reset-After-Seconds", "60")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	ep, err := aggregate.CreateEndpoint(1, "codex", srv.URL, "", "", false, true, false, false, enum.EndpointAuthOAuthOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	ep.SetOAuthStatus(enum.OAuthCredentialStatusActive)
	resolver := &multiCandidateResolver{cands: []service.Candidate{{Endpoint: ep, Model: buildTestModel()}}}
	feedback := &recordingFeedback{}
	proxy := transport.NewOpenAIProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
	uc := usecase.NewOpenAIUseCase(resolver, &mockListModels{}, proxy, &mockAnthropicProxyForOpenAI{}, &storeCapturingSubmitter{}, nil, nil, &usecase.SchedulingFeedback{Quota: feedback}, staticTokens{})
	req := chatViaResponseRequest(true)
	before := time.Now()
	result, err := uc.CreateChatCompletion(feedbackRequestCtx(t), req)
	after := time.Now()
	if err != nil {
		t.Fatal(err)
	}
	stream, err := result.(*port.StreamResult).Open()
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	windows := feedback.quotas[1]
	if len(windows) != 1 {
		t.Fatalf("before consuming stream: windows = %v", windows)
	}
	reset := windows[0].ResetsAt
	if !reset.Equal(feedback.observedAt.Add(time.Minute)) || feedback.observedAt.Before(before) || feedback.observedAt.After(after) {
		t.Fatalf("reset=%v, outside header receipt interval", reset)
	}
}
