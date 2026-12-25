// Package client_models_cost 客户端模型分发接口下发基础档单价的单元测试
package client_models_cost

import (
	"context"
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/application/model/query"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/infrastructure/modelsdev"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

// detailsRepo 只实现 ListEnabledModelDetails，其余方法经嵌入接口满足方法集（不会被调用）
type detailsRepo struct {
	llmproxy.EndpointReadRepository
	details []*llmproxy.ModelDetailProjection
}

func (r *detailsRepo) ListEnabledModelDetails(context.Context, uint) ([]*llmproxy.ModelDetailProjection, error) {
	return r.details, nil
}

func TestListClientModelsCost(t *testing.T) {
	t.Parallel()
	priced, err := vo.NewPricing(enum.CurrencyUSD, []vo.PricingRule{
		{TimeWindows: []vo.TimeWindow{{Start: "00:00", End: "08:00"}}, InputMicro: 1},
		{ContextMin: 200_000, InputMicro: 9_000_000},
		{ContextMax: 200_000, InputMicro: 1_250_000, OutputMicro: 10_000_000, CacheReadMicro: 125_000, CacheCreateMicro: 1_500_000},
	})
	if err != nil {
		t.Fatalf("NewPricing: %v", err)
	}
	repo := &detailsRepo{details: []*llmproxy.ModelDetailProjection{
		{Alias: "priced", Pricing: priced},
		{Alias: "free"},
	}}
	ctx := context.WithValue(t.Context(), constant.CtxKeyUserID, uint(1))
	rsp, err := usecase.NewListClientModels(repo).Handle(ctx)
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	// 基础档 = 起点 0 的无时段区间（跳过时段规则与高档位）
	c := rsp.Models[0].Cost
	if c == nil || c.Input != 1.25 || c.Output != 10 || c.CacheRead != 0.125 || c.CacheWrite != 1.5 {
		t.Fatalf("priced cost = %+v", c)
	}
	if rsp.Models[1].Cost != nil {
		t.Fatalf("unpriced model must omit cost, got %+v", rsp.Models[1].Cost)
	}
}

func TestV2ClientBasePrice(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("../modelsdev/fixtures/bands_v2.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	c := modelsdev.NewClient(srv.Client(), nil)
	c.Source = srv.URL
	res, err := query.NewPrefillSpecHandler(c).Handle(t.Context(), port.PrefillSpecQuery{UpstreamModel: "gpt-6.3-astra"})
	if err != nil {
		t.Fatal(err)
	}
	price, err := port.PricingFromDTO(&dto.PricingDTO{Currency: res.Currency, Rules: res.Rules})
	if err != nil {
		t.Fatal(err)
	}
	repo := &detailsRepo{details: []*llmproxy.ModelDetailProjection{{Alias: "astra", Pricing: price}}}
	ctx := context.WithValue(t.Context(), constant.CtxKeyUserID, uint(1))
	rsp, err := usecase.NewListClientModels(repo).Handle(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := rsp.Models[0].Cost; got == nil || got.CacheWrite != 10 || got.Input != 8 {
		t.Fatalf("base price: %+v", got)
	}
}
