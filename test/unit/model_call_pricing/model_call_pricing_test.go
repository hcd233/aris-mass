// Package model_call_pricing 审计计费粘连的单元测试（PriceModelCall）
package model_call_pricing

import (
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/application/model/query"
	"github.com/hcd233/aris-mass/internal/infrastructure/modelsdev"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto"
)

func pricedPricing(t *testing.T) vo.Pricing {
	t.Helper()
	p, err := vo.NewPricing(enum.CurrencyUSD, []vo.PricingRule{
		{ContextMax: 200_000, InputMicro: 1_000_000, OutputMicro: 2_000_000},
		{InputMicro: 2_000_000, OutputMicro: 4_000_000},
	})
	if err != nil {
		t.Fatalf("NewPricing() error = %v", err)
	}
	return p
}

func TestPriceModelCall_SuccessPriced(t *testing.T) {
	t.Parallel()
	task := &dto.ModelCallAuditTask{
		UpstreamStatusCode:       http.StatusOK,
		InputTokens:              1000,
		OutputTokens:             500,
		CacheCreationInputTokens: 0,
		CacheReadInputTokens:     0,
	}
	usecase.PriceModelCall(task, pricedPricing(t))
	if task.CostMicro == nil {
		t.Fatalf("CostMicro should not be nil for priced success call")
	}
	// 区间命中 ≤200k 档：1000×1/1e6 + 500×2/1e6 = 1000+1000 = 2000 微单位
	if *task.CostMicro != 2000 {
		t.Fatalf("CostMicro = %d, want 2000", *task.CostMicro)
	}
	if task.PricingCurrency != string(enum.CurrencyUSD) {
		t.Fatalf("PricingCurrency = %q", task.PricingCurrency)
	}
	// 四维拆分：输入 1000×1e6/1e6=1000，输出 500×2e6/1e6=1000，缓存两维 0
	if task.InputCostMicro == nil || *task.InputCostMicro != 1000 {
		t.Fatalf("InputCostMicro = %v, want 1000", task.InputCostMicro)
	}
	if task.OutputCostMicro == nil || *task.OutputCostMicro != 1000 {
		t.Fatalf("OutputCostMicro = %v, want 1000", task.OutputCostMicro)
	}
	if task.CacheCreateCostMicro == nil || *task.CacheCreateCostMicro != 0 {
		t.Fatalf("CacheCreateCostMicro = %v, want 0", task.CacheCreateCostMicro)
	}
	if task.CacheReadCostMicro == nil || *task.CacheReadCostMicro != 0 {
		t.Fatalf("CacheReadCostMicro = %v, want 0", task.CacheReadCostMicro)
	}
	if *task.CostMicro != *task.InputCostMicro+*task.OutputCostMicro+*task.CacheCreateCostMicro+*task.CacheReadCostMicro {
		t.Fatalf("CostMicro must equal breakdown sum")
	}
}

func TestPriceModelCall_ContextTierJump(t *testing.T) {
	t.Parallel()
	task := &dto.ModelCallAuditTask{
		UpstreamStatusCode: http.StatusOK,
		InputTokens:        300_000,
	}
	usecase.PriceModelCall(task, pricedPricing(t))
	// 整段跳档：300k > 200k，全部按第二档（2_000_000 微单位/1M）→ 300_000×2_000_000/1e6 = 600_000 微单位
	if task.CostMicro == nil || *task.CostMicro != 600_000 {
		t.Fatalf("CostMicro = %v, want 600000", task.CostMicro)
	}
}

func TestPriceModelCall_FailureOrUnpriced(t *testing.T) {
	t.Parallel()
	// 失败调用不计费
	task := &dto.ModelCallAuditTask{UpstreamStatusCode: http.StatusBadGateway, InputTokens: 1000}
	usecase.PriceModelCall(task, pricedPricing(t))
	if task.CostMicro != nil {
		t.Fatalf("failed call must not be priced, got %v", *task.CostMicro)
	}
	// 未计价模型不计费
	task2 := &dto.ModelCallAuditTask{UpstreamStatusCode: http.StatusOK, InputTokens: 1000}
	usecase.PriceModelCall(task2, vo.Pricing{})
	if task2.CostMicro != nil {
		t.Fatalf("unpriced model must not be priced")
	}
	// 免费模型：计 0 并带币种快照
	free, err := vo.NewPricing(enum.CurrencyUSD, []vo.PricingRule{{}})
	if err != nil {
		t.Fatalf("NewPricing(free) error = %v", err)
	}
	task3 := &dto.ModelCallAuditTask{UpstreamStatusCode: http.StatusOK, InputTokens: 1000}
	usecase.PriceModelCall(task3, free)
	if task3.CostMicro == nil || *task3.CostMicro != 0 {
		t.Fatalf("free model cost = %v, want 0", task3.CostMicro)
	}
	if task3.PricingCurrency != string(enum.CurrencyUSD) {
		t.Fatalf("PricingCurrency = %q", task3.PricingCurrency)
	}
}

// cachedPricing 带缓存读单价的定价：输入 10 微单位/1M、缓存读 1 微单位/1M。
func cachedPricing(t *testing.T) vo.Pricing {
	t.Helper()
	p, err := vo.NewPricing(enum.CurrencyUSD, []vo.PricingRule{
		{InputMicro: 10_000_000, CacheReadMicro: 1_000_000},
	})
	if err != nil {
		t.Fatalf("NewPricing(cached) error = %v", err)
	}
	return p
}

// TestPriceModelCall_OpenAICachedInputNotDoubleCharged 锁定 OpenAI 语义的计费：
// prompt_tokens 含 cached_tokens，归一化后缓存命中部分只按缓存读价计一次，
// 不得再被输入价重复计费。
func TestPriceModelCall_OpenAICachedInputNotDoubleCharged(t *testing.T) {
	t.Parallel()
	task := &dto.ModelCallAuditTask{UpstreamStatusCode: http.StatusOK}
	task.SetTokensFromOpenAIUsage(&dto.OpenAICompletionUsage{
		PromptTokens:        1000,
		PromptTokensDetails: &dto.OpenAIPromptTokensDetails{CachedTokens: lo.ToPtr(800)},
	})
	usecase.PriceModelCall(task, cachedPricing(t))
	// 净输入 200×10 + 缓存读 800×1 = 2800 微单位；重复计费会得到 1000×10 + 800×1 = 10800
	if task.CostMicro == nil || *task.CostMicro != 2800 {
		t.Fatalf("CostMicro = %v, want 2800", task.CostMicro)
	}
	if task.InputCostMicro == nil || *task.InputCostMicro != 2000 {
		t.Fatalf("InputCostMicro = %v, want 2000", task.InputCostMicro)
	}
	if task.CacheReadCostMicro == nil || *task.CacheReadCostMicro != 800 {
		t.Fatalf("CacheReadCostMicro = %v, want 800", task.CacheReadCostMicro)
	}
}

// TestPriceModelCall_PromptTotalDrivesTierWithCachedInput 跳档按四维总量
// （净输入 + 缓存读）：总量 280k 落第二档，净输入按第二档单价计费。
func TestPriceModelCall_PromptTotalDrivesTierWithCachedInput(t *testing.T) {
	t.Parallel()
	task := &dto.ModelCallAuditTask{
		UpstreamStatusCode:   http.StatusOK,
		InputTokens:          30_000,
		CacheReadInputTokens: 250_000,
	}
	usecase.PriceModelCall(task, pricedPricing(t))
	// 总量 280_000 > 200_000 → 第二档 2_000_000 微单位/1M；输入维 30_000×2 = 60_000
	if task.CostMicro == nil || *task.CostMicro != 60_000 {
		t.Fatalf("CostMicro = %v, want 60000", task.CostMicro)
	}
}

func TestPriceModelCall_ResponsesCacheWriteTTLs(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("fixtures/responses_cache_usage.json")
	if err != nil {
		t.Fatal(err)
	}
	var rsp dto.OpenAICreateResponseRsp
	if err := sonic.Unmarshal(body, &rsp); err != nil {
		t.Fatal(err)
	}

	task := &dto.ModelCallAuditTask{
		UpstreamStatusCode: http.StatusOK,
		UpstreamProtocol:   enum.ProtocolOpenAIResponse,
	}
	task.SetTokensFromResponseUsage(&rsp)
	pricing, err := vo.NewPricing(enum.CurrencyUSD, []vo.PricingRule{{
		InputMicro:          10_000_000,
		CacheReadMicro:      1_000_000,
		CacheCreateMicro:    10_000_000,
		CacheCreate30mMicro: lo.ToPtr(int64(12_500_000)),
		CacheCreate12hMicro: lo.ToPtr(int64(25_000_000)),
	}})
	if err != nil {
		t.Fatalf("NewPricing: %v", err)
	}
	usecase.PriceModelCall(task, pricing)

	if task.InputTokens != 1_000 || task.CacheCreationInputTokens != 7_000 || task.CacheReadInputTokens != 4_000 {
		t.Fatalf("input/write/read = %d/%d/%d, want 1000/7000/4000",
			task.InputTokens, task.CacheCreationInputTokens, task.CacheReadInputTokens)
	}
	// 输入 1000×10，30m 写入 3000×12.5，12h 写入 4000×25，缓存读 4000×1。
	if got := lo.FromPtr(task.CacheCreateCostMicro); got != 137_500 {
		t.Errorf("cache write cost = %d, want 137500", got)
	}
	if got := lo.FromPtr(task.CostMicro); got != 151_500 {
		t.Errorf("total cost = %d, want 151500", got)
	}
	if lo.FromPtr(task.CacheWriteLongCostMicro) != 100_000 {
		t.Errorf("long write cost = %v, want 100000", task.CacheWriteLongCostMicro)
	}
	if lo.FromPtr(task.UncachedInputCostMicro) != 120_000 {
		t.Errorf("uncached baseline = %v, want 120000", task.UncachedInputCostMicro)
	}
	if task.CacheCostStatus != string(enum.CacheCostStatusComparable) {
		t.Errorf("status = %q, want comparable", task.CacheCostStatus)
	}
}

// TestCacheCostSnapshot 对齐设计稿对账样例，并覆盖参考价、档位缺失与用量冲突。
func TestCacheCostSnapshot(t *testing.T) {
	t.Parallel()
	pricing, err := vo.NewPricing(enum.CurrencyUSD, []vo.PricingRule{{
		InputMicro:          2_000_000,
		CacheReadMicro:      200_000,
		CacheCreate30mMicro: lo.ToPtr(int64(2_500_000)),
		CacheCreate12hMicro: lo.ToPtr(int64(5_000_000)),
	}})
	if err != nil {
		t.Fatalf("NewPricing: %v", err)
	}
	price := func(task *dto.ModelCallAuditTask) {
		task.UpstreamStatusCode = http.StatusOK
		task.UpstreamProtocol = enum.ProtocolOpenAIResponse
		task.CreatedAt = time.Now()
		usecase.PriceModelCall(task, pricing)
	}

	hit := &dto.ModelCallAuditTask{InputTokens: 3_000, CacheReadInputTokens: 6_000, CacheCreationInputTokens: 1_000}
	price(hit)
	if lo.FromPtr(hit.UncachedInputCostMicro) != 20_000 || lo.FromPtr(hit.CostMicro) != 9_700 {
		t.Fatalf("多轮命中 B/A = %v/%v, want 20000/9700", hit.UncachedInputCostMicro, hit.CostMicro)
	}
	if hit.CacheCostStatus != string(enum.CacheCostStatusComparable) {
		t.Fatalf("status = %q", hit.CacheCostStatus)
	}

	writeOnly := &dto.ModelCallAuditTask{CacheCreationInputTokens: 1_000, CacheCreation12hInputTokens: 1_000}
	price(writeOnly)
	if lo.FromPtr(writeOnly.UncachedInputCostMicro) != 2_000 || lo.FromPtr(writeOnly.CostMicro) != 5_000 {
		t.Fatalf("只写未读 B/A = %v/%v, want 2000/5000", writeOnly.UncachedInputCostMicro, writeOnly.CostMicro)
	}
	if lo.FromPtr(writeOnly.CacheWriteLongCostMicro) != 5_000 {
		t.Fatalf("long write = %v, want 5000", writeOnly.CacheWriteLongCostMicro)
	}

	unknownTTL := &dto.ModelCallAuditTask{CacheCreationInputTokens: 1_000, CacheWriteTTLUnknown: true}
	price(unknownTTL)
	if unknownTTL.CacheCostStatus != string(enum.CacheCostStatusReference) {
		t.Fatalf("时长未知应标记参考, got %q", unknownTTL.CacheCostStatus)
	}
	if unknownTTL.UncachedInputCostMicro != nil {
		t.Fatalf("参考价不写基准, got %v", unknownTTL.UncachedInputCostMicro)
	}

	conflict := &dto.ModelCallAuditTask{CacheCreationInputTokens: 1_000, CacheUsageIncomplete: true}
	price(conflict)
	if conflict.CacheCostStatus != string(enum.CacheCostStatusIncomplete) {
		t.Fatalf("冲突用量应标记不完整, got %q", conflict.CacheCostStatus)
	}
	if conflict.UncachedInputCostMicro != nil {
		t.Fatalf("不完整用量不写基准, got %v", conflict.UncachedInputCostMicro)
	}

	failed := &dto.ModelCallAuditTask{InputTokens: 100, UpstreamStatusCode: http.StatusBadGateway}
	usecase.PriceModelCall(failed, pricing)
	if failed.CostMicro != nil || failed.CacheCostStatus != "" {
		t.Fatalf("失败调用不应计价: %+v", failed)
	}
	usecase.PriceModelCall(&dto.ModelCallAuditTask{UpstreamStatusCode: http.StatusOK}, vo.Pricing{})
	if (&dto.ModelCallAuditTask{}).CostMicro != nil {
		t.Fatal("unexpected")
	}
}

// TestCacheCostMissingTierFallsBackToReference 分档价省略时回落通用写入价并标记参考。
func TestCacheCostMissingTierFallsBackToReference(t *testing.T) {
	t.Parallel()
	pricing, err := vo.NewPricing(enum.CurrencyUSD, []vo.PricingRule{{
		InputMicro: 2_000_000, CacheCreateMicro: 1_000_000, CacheReadMicro: 200_000,
	}})
	if err != nil {
		t.Fatalf("NewPricing: %v", err)
	}
	task := &dto.ModelCallAuditTask{
		UpstreamStatusCode: http.StatusOK, UpstreamProtocol: enum.ProtocolOpenAIResponse,
		InputTokens: 1_000, CacheCreationInputTokens: 2_000, CacheCreation12hInputTokens: 500, CreatedAt: time.Now(),
	}
	usecase.PriceModelCall(task, pricing)
	if task.CacheCostStatus != string(enum.CacheCostStatusReference) {
		t.Fatalf("status = %q, want reference", task.CacheCostStatus)
	}
	if lo.FromPtr(task.CostMicro) != lo.FromPtr(task.InputCostMicro)+lo.FromPtr(task.CacheCreateCostMicro) {
		t.Fatalf("cost = %v", task.CostMicro)
	}
	if lo.FromPtr(task.CacheWriteLongCostMicro) != 500 {
		t.Fatalf("long write = %v, want 500", task.CacheWriteLongCostMicro)
	}
}

func fromV2(t *testing.T, file, id string) vo.Pricing {
	t.Helper()
	body, err := os.ReadFile("../modelsdev/fixtures/" + file + ".json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	c := modelsdev.NewClient(srv.Client(), nil)
	c.Source = srv.URL
	res, err := query.NewPrefillSpecHandler(c).Handle(t.Context(), port.PrefillSpecQuery{UpstreamModel: id})
	if err != nil || len(res.Rules) == 0 {
		t.Fatalf("%+v %v", res, err)
	}
	p, err := port.PricingFromDTO(&dto.PricingDTO{Currency: res.Currency, Rules: res.Rules})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestV2ResponsesCost(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("fixtures/responses_cache_usage.json")
	if err != nil {
		t.Fatal(err)
	}
	var response dto.OpenAICreateResponseRsp
	if err := sonic.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	task := &dto.ModelCallAuditTask{UpstreamStatusCode: http.StatusOK, UpstreamProtocol: enum.ProtocolOpenAIResponse}
	task.SetTokensFromResponseUsage(&response)
	usecase.PriceModelCall(task, fromV2(t, "bands_v2", "gpt-6.3-astra"))
	if lo.FromPtr(task.CacheCreateCostMicro) != 110000 || lo.FromPtr(task.CacheWriteLongCostMicro) != 80000 || lo.FromPtr(task.CostMicro) != 139600 || task.CacheCostStatus != "comparable" {
		t.Fatalf("write=%d long=%d total=%d status=%s", lo.FromPtr(task.CacheCreateCostMicro), lo.FromPtr(task.CacheWriteLongCostMicro), lo.FromPtr(task.CostMicro), task.CacheCostStatus)
	}
}

func TestV2AnthropicCost(t *testing.T) {
	t.Parallel()
	task := &dto.ModelCallAuditTask{UpstreamStatusCode: http.StatusOK, CacheCreationInputTokens: 2000, CacheCreation1hInputTokens: 1000}
	usecase.PriceModelCall(task, fromV2(t, "cache_prices_v2", "claude-sonnet-4-6"))
	if lo.FromPtr(task.CacheCreateCostMicro) != 9750 || task.CacheCostStatus != "comparable" {
		t.Errorf("cost=%d status=%s", lo.FromPtr(task.CacheCreateCostMicro), task.CacheCostStatus)
	}
}
