package cron

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/redis/go-redis/v9"
	"github.com/robfig/cron/v3"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	commonmodel "github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	"github.com/hcd233/aris-mass/internal/infrastructure/httpclient"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
	"github.com/hcd233/aris-mass/internal/lock"
	"github.com/hcd233/aris-mass/internal/logger"
)

// ModelHealthProbeCron 对已有「模型不存在」证据的 api_key 端点发起最小请求复验。
type ModelHealthProbeCron struct {
	cron         *cron.Cron
	health       service.ModelHealth
	endpointRepo llmproxy.EndpointRepository
	client       *http.Client
	locker       *lock.RedisLocker
	lockKey      string
}

// NewModelHealthProbeCron 构造模型健康探测任务
func NewModelHealthProbeCron(db *gorm.DB, redisClient *redis.Client) Cron {
	return &ModelHealthProbeCron{
		cron:         cron.New(cron.WithLogger(newCronLoggerAdapter(constant.CronModuleModelHealthProbe))),
		health:       cache.NewModelHealthCache(redisClient),
		endpointRepo: repository.NewEndpointRepository(db),
		client:       httpclient.GetHTTPClient(),
		locker:       lock.NewLocker(redisClient),
	}
}

// Start 启动调度
func (c *ModelHealthProbeCron) Start(spec string) error {
	c.lockKey = fmt.Sprintf(constant.CronLockKeyTemplate, constant.CronModuleModelHealthProbe)
	if _, err := c.cron.AddFunc(spec, wrapCronFunc(constant.CronModuleModelHealthProbe, c.locker, c.lockKey, LockOptions{}, c.sweep, constant.CronTriggerSourceScheduled)); err != nil {
		return err
	}
	c.cron.Start()
	return nil
}

// Trigger 手动触发一次
func (c *ModelHealthProbeCron) Trigger() bool {
	return TriggerWithLock(constant.CronModuleModelHealthProbe, c.locker, c.lockKey, LockOptions{}, c.sweep)
}

// Stop 停止调度并等待运行中任务完成
func (c *ModelHealthProbeCron) Stop() {
	<-c.cron.Stop().Done()
}

// StopGracefully 仅停止调度，不等待运行中任务完成
func (c *ModelHealthProbeCron) StopGracefully() {
	c.cron.Stop()
}

func (c *ModelHealthProbeCron) sweep(ctx context.Context) (*commonmodel.CronCallAuditMetadata, error) {
	stats, err := SweepModelHealthProbe(ctx, c.health, c.endpointRepo, c.client)
	if err != nil {
		logger.WithCtx(ctx).Error("[ModelHealthProbeCron] Sweep failed", zap.Error(err))
		return nil, err
	}
	logger.WithCtx(ctx).Info("[ModelHealthProbeCron] Sweep finished",
		zap.Int("probed", stats.Probed),
		zap.Int("cleared", stats.Cleared),
		zap.Int("refreshed", stats.Refreshed),
		zap.Int("skipped", stats.Skipped),
	)
	return nil, nil
}

// ModelHealthProbeStats 单轮探测统计
type ModelHealthProbeStats struct {
	Probed    int
	Cleared   int
	Refreshed int
	Skipped   int
}

// endpointByIDFinder 探测只需要的端点读取能力，便于测试替换。
type endpointByIDFinder interface {
	FindByID(ctx context.Context, id uint, scopeUserID *uint) (*aggregate.Endpoint, error)
}

// SweepModelHealthProbe 扫描证据并复验：2xx 清除、404 模型不存在刷新、其他保持。
func SweepModelHealthProbe(
	ctx context.Context,
	health service.ModelHealth,
	endpointRepo endpointByIDFinder,
	client *http.Client,
) (ModelHealthProbeStats, error) {
	var stats ModelHealthProbeStats
	entries, err := health.List(ctx, constant.ModelHealthProbeMaxScan)
	if err != nil {
		return stats, err
	}
	for _, entry := range entries {
		if stats.Probed >= constant.ModelHealthProbeMaxRequests {
			break
		}
		ep, err := endpointRepo.FindByID(ctx, entry.EndpointID, nil)
		if err != nil || ep == nil || ep.AuthType().IsOAuth() {
			stats.Skipped++
			continue
		}
		status, body, err := probeEndpointModel(ctx, client, ep, entry.UpstreamModel)
		if err != nil || status == 0 {
			stats.Skipped++
			continue
		}
		stats.Probed++
		switch {
		case status >= constant.ModelHealthHTTPStatusSuccessMin && status < constant.ModelHealthHTTPStatusSuccessMax:
			health.Clear(ctx, entry.EndpointID, entry.UpstreamModel)
			stats.Cleared++
		case service.IsModelNotFound(status, body):
			health.Mark(ctx, entry.EndpointID, entry.UpstreamModel)
			stats.Refreshed++
		default:
			stats.Skipped++
		}
	}
	return stats, nil
}

type modelProbeMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type modelProbeOpenAIBody struct {
	Model     string              `json:"model"`
	Messages  []modelProbeMessage `json:"messages"`
	MaxTokens int                 `json:"max_tokens"`
	Stream    bool                `json:"stream"`
}

type modelProbeAnthropicBody struct {
	Model     string              `json:"model"`
	Messages  []modelProbeMessage `json:"messages"`
	MaxTokens int                 `json:"max_tokens"`
}

func probeEndpointModel(ctx context.Context, client *http.Client, ep *aggregate.Endpoint, model string) (statusCode int, body []byte, err error) {
	switch {
	case ep.SupportOpenAIChatCompletion() && ep.OpenaiBaseURL() != "":
		body, err := sonic.Marshal(modelProbeOpenAIBody{
			Model:     model,
			Messages:  []modelProbeMessage{{Role: enum.RoleUser, Content: constant.ModelHealthProbePrompt}},
			MaxTokens: constant.ModelHealthProbeMaxTokens,
			Stream:    false,
		})
		if err != nil {
			return 0, nil, err
		}
		url := strings.TrimRight(ep.OpenaiBaseURL(), "/") + constant.UpstreamPathOpenAIChatCompletions
		req, err := newProbeRequest(ctx, url, body)
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+ep.APIKey())
		return doProbeRequest(client, req)
	case ep.SupportAnthropicMessage() && ep.AnthropicBaseURL() != "":
		body, err := sonic.Marshal(modelProbeAnthropicBody{
			Model:     model,
			Messages:  []modelProbeMessage{{Role: enum.RoleUser, Content: constant.ModelHealthProbePrompt}},
			MaxTokens: constant.ModelHealthProbeMaxTokens,
		})
		if err != nil {
			return 0, nil, err
		}
		url := strings.TrimRight(ep.AnthropicBaseURL(), "/") + constant.UpstreamPathAnthropicMessages
		req, err := newProbeRequest(ctx, url, body)
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set(constant.HTTPHeaderAPIKey, ep.APIKey())
		req.Header.Set(constant.HTTPHeaderAnthropicVersion, constant.AnthropicAPIVersion)
		return doProbeRequest(client, req)
	default:
		return 0, nil, nil
	}
}

func newProbeRequest(ctx context.Context, url string, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
	return req, nil
}

func doProbeRequest(client *http.Client, req *http.Request) (statusCode int, body []byte, err error) {
	probeCtx, cancel := context.WithTimeout(req.Context(), constant.ModelHealthProbeTimeout)
	defer cancel()
	resp, err := client.Do(req.WithContext(probeCtx))
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // ensure body closed
	body, err = io.ReadAll(io.LimitReader(resp.Body, constant.ModelHealthProbeMaxBodyBytes))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}
