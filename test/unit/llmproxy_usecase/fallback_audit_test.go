package llmproxy_usecase

import (
	"context"
	"sync"
	"testing"

	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto"
)

// recordingTaskSubmitter 记录提交的审计任务，用于断言 fallback 的审计口径。
type recordingTaskSubmitter struct {
	mu     sync.Mutex
	audits []*dto.ModelCallAuditTask
}

func (s *recordingTaskSubmitter) SubmitModelCallAuditTask(task *dto.ModelCallAuditTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audits = append(s.audits, task)
	return nil
}

func (s *recordingTaskSubmitter) SubmitMessageStoreTask(_ *dto.MessageStoreTask) error { return nil }

var _ usecase.TaskSubmitter = (*recordingTaskSubmitter)(nil)

// multiCandidateResolver 按固定顺序返回多个候选（模拟 priority 已排好序）。
type multiCandidateResolver struct {
	cands []service.Candidate
}

func (r *multiCandidateResolver) ResolveCandidates(_ context.Context, _ uint, _ vo.EndpointAlias, matcher func(*aggregate.Endpoint) bool) ([]service.Candidate, error) {
	candidates := lo.Filter(r.cands, func(candidate service.Candidate, _ int) bool {
		return matcher == nil || matcher(candidate.Endpoint)
	})
	if len(candidates) == 0 {
		return nil, ierr.New(ierr.ErrDataNotExists, "no eligible candidate")
	}
	return candidates, nil
}

func (r *multiCandidateResolver) ResolveCandidatesWithAffinity(ctx context.Context, userID uint, alias vo.EndpointAlias, _ service.AffinityHint, matcher func(*aggregate.Endpoint) bool) ([]service.Candidate, enum.AffinityOutcome, error) {
	cands, err := r.ResolveCandidates(ctx, userID, alias, matcher)
	return cands, enum.AffinityOutcomeNone, err
}

// sequencedDecisionProxy 第 i 次 Decision 转发返回 errs[i]（nil=成功）。
type sequencedDecisionProxy struct {
	mockOpenAIProxy
	errs  []error
	calls int
}

func (p *sequencedDecisionProxy) ForwardCreateDecision(_ context.Context, _ vo.UpstreamEndpoint, _ []byte) ([]byte, error) {
	i := p.calls
	p.calls++
	if i < len(p.errs) && p.errs[i] != nil {
		return nil, p.errs[i]
	}
	return []byte(`{"model":"m","answers":[],"usage":{"input_tokens":1,"output_tokens":1}}`), nil
}

func decisionCandidate(t *testing.T, id uint, name string) service.Candidate {
	t.Helper()
	ep, err := aggregate.CreateEndpoint(id, name, "https://api.openai.com", "", "sk-test", false, false, false, true, enum.EndpointAuthAPIKey)
	if err != nil {
		t.Fatalf("CreateEndpoint: %v", err)
	}
	m, err := aggregate.CreateModel(id, "decision-alias", "upstream-model", id, true, 128000, 64000, []enum.InputModality{enum.InputModalityText})
	if err != nil {
		t.Fatalf("CreateModel: %v", err)
	}
	return service.Candidate{Endpoint: ep, Model: m}
}

// oauthDecisionCandidate 构造订阅端点候选，用于验证 429 直接跨端点。
func oauthDecisionCandidate(t *testing.T, id uint, name string) service.Candidate {
	t.Helper()
	ep, err := aggregate.CreateEndpoint(id, name, "https://api.openai.com", "", "", false, true, false, true, enum.EndpointAuthOAuthOpenAI)
	if err != nil {
		t.Fatalf("CreateEndpoint: %v", err)
	}
	m, err := aggregate.CreateModel(id, "decision-alias", "upstream-model", id, true, 128000, 64000, []enum.InputModality{enum.InputModalityText})
	if err != nil {
		t.Fatalf("CreateModel: %v", err)
	}
	return service.Candidate{Endpoint: ep, Model: m}
}

// staticTokenProvider 为订阅端点提供固定 access token。
type staticTokenProvider struct{}

func (staticTokenProvider) GetAccessToken(context.Context, uint) (service.OAuthAccess, error) {
	return service.OAuthAccess{Token: "oauth-token"}, nil
}

func (staticTokenProvider) RefreshIfNeeded(context.Context, uint) error { return nil }

// TestFallbackAuditsOnlyFinalOutcome 验证成功和终局失败均只提交一行，切换记录跟随终局。
func TestFallbackAuditsOnlyFinalOutcome(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		errs         []error
		oauthFirst   bool
		wantEndpoint string
		wantSuccess  bool
	}{
		{"首端点 502 次端点成功", []error{&model.UpstreamError{StatusCode: 502}}, false, "ep-b", true},
		{"订阅端点 429 直接切换", []error{&model.UpstreamError{StatusCode: 429}}, true, "ep-b", true},
		{"模型不存在切换", []error{&model.UpstreamError{StatusCode: 404, Body: `{"error":{"code":"model_not_found"}}`}}, false, "ep-b", true},
		{"全部 502 只记最后一次", []error{&model.UpstreamError{StatusCode: 502}, &model.UpstreamError{StatusCode: 502}}, false, "ep-b", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			submitter := &recordingTaskSubmitter{}
			proxy := &sequencedDecisionProxy{errs: tc.errs}
			first := decisionCandidate(t, 1, "ep-a")
			if tc.oauthFirst {
				first = oauthDecisionCandidate(t, 1, "ep-a")
			}
			resolver := &multiCandidateResolver{cands: []service.Candidate{first, decisionCandidate(t, 2, "ep-b")}}
			var tokens service.OAuthTokenProvider
			if tc.oauthFirst {
				tokens = staticTokenProvider{}
			}
			uc := usecase.NewOpenAIUseCase(resolver, &mockListModels{}, proxy, &mockAnthropicProxyForOpenAI{}, submitter, nil, nil, nil, tokens)

			_, err := uc.CreateDecision(context.Background(), newDecisionRequest())
			if (err == nil) != tc.wantSuccess {
				t.Fatalf("err = %v, wantSuccess %v", err, tc.wantSuccess)
			}
			if proxy.calls != 2 {
				t.Fatalf("上游调用次数 = %d, want 2（应切换到次端点）", proxy.calls)
			}
			if len(submitter.audits) != 1 {
				t.Fatalf("审计条数 = %d, want 1（中间失败不应入审计）", len(submitter.audits))
			}
			if got := submitter.audits[0].Endpoint; got != tc.wantEndpoint {
				t.Fatalf("审计端点 = %q, want %q", got, tc.wantEndpoint)
			}
			routing := submitter.audits[0].Routing
			if routing == nil || len(routing.Events) != 1 {
				t.Fatalf("应记录一次端点切换，got %+v", routing)
			}
			event := routing.Events[0]
			if event.Action != enum.RoutingActionFallback || event.Endpoint != "ep-a" || event.NextEndpoint != "ep-b" ||
				event.EndpointSeq != 1 || event.NextEndpointSeq != 2 {
				t.Errorf("unexpected routing event: %+v", event)
			}
			if tc.errs[0].(*model.UpstreamError).StatusCode != event.StatusCode {
				t.Errorf("status = %d, want %d", event.StatusCode, tc.errs[0].(*model.UpstreamError).StatusCode)
			}
		})
	}
}

// TestFallbackStopsWhenRequestCanceled 客户端断开/服务 drain 后不再逐个尝试剩余候选。
func TestFallbackStopsWhenRequestCanceled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	submitter := &recordingTaskSubmitter{}
	proxy := &sequencedDecisionProxy{errs: []error{
		&model.UpstreamConnectionError{Cause: ierr.New(ierr.ErrProxyRequest, "context canceled")},
		nil,
	}}
	resolver := &multiCandidateResolver{cands: []service.Candidate{decisionCandidate(t, 1, "ep-a"), decisionCandidate(t, 2, "ep-b")}}
	uc := usecase.NewOpenAIUseCase(resolver, &mockListModels{}, proxy, &mockAnthropicProxyForOpenAI{}, submitter, nil, nil, nil, nil)

	if _, err := uc.CreateDecision(ctx, newDecisionRequest()); err == nil {
		t.Fatal("请求已取消时应返回错误")
	}
	if proxy.calls != 1 {
		t.Fatalf("上游调用次数 = %d, want 1（取消后不应切换端点）", proxy.calls)
	}
	if len(submitter.audits) != 1 {
		t.Fatalf("审计条数 = %d, want 1（终局失败仍需入审计）", len(submitter.audits))
	}
}
