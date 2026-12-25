// Package modelsdev models.dev 公开定价数据源客户端
package modelsdev

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Client models.dev 公开规格查询：拉取公开文档（Redis 缓存原文 24h + 进程内缓存解析结果），
// 按模型 ID 精确匹配。实现 port.ModelSpecProvider。
type Client struct {
	Source string // 数据源地址；空 = constant.ModelsDevAPIURL（测试可注入）
	http   *http.Client
	redis  redis.UniversalClient // nil = 不缓存

	mu       sync.Mutex // 串行化加载：并发未命中只回源一次
	catalog  *Catalog   // 解析后的文档：provider → models
	loadedAt time.Time
}

// NewClient 构造 models.dev 定价客户端
//
//   - hc：通用 HTTP 客户端
//   - rdb：缓存客户端（nil=不缓存）
func NewClient(hc *http.Client, rdb redis.UniversalClient) *Client {
	return &Client{http: hc, redis: rdb}
}

// Describe 返回唯一渠道的规格及可用的标准文本定价。
func (c *Client) Describe(ctx context.Context, modelID string) (port.ModelSpec, bool, error) {
	catalog, err := c.loadCatalog(ctx)
	if err != nil {
		return port.ModelSpec{}, false, err
	}
	return catalog.Describe(ctx, modelID)
}

// loadCatalog 返回解析后的文档：进程内缓存（TTL 内）优先，过期再走 Redis → 回源。
// 文档数 MB，逐请求反序列化在低 CPU 配额下代价可观，故缓存解析结果而非原文。
func (c *Client) loadCatalog(ctx context.Context) (*Catalog, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.catalog != nil && time.Since(c.loadedAt) < constant.PricingModelsDevParsedTTL {
		return c.catalog, nil
	}
	doc, err := c.loadFromSource(ctx)
	if err != nil {
		return nil, err
	}
	c.catalog, c.loadedAt = doc, time.Now()
	return doc, nil
}

// loadFromSource Redis 原文缓存优先（损坏视为未命中）；回源拉取后仅在可完整解析时回填 Redis，
// 防止截断/非 JSON 响应（如代理错误页）被缓存 24h。
func (c *Client) loadFromSource(ctx context.Context) (*Catalog, error) {
	if c.redis != nil {
		if cached, err := c.redis.GetRange(
			ctx,
			constant.ModelsDevDocCacheKey,
			0,
			constant.PricingModelsDevMaxDocBytes,
		).Bytes(); err == nil && len(cached) > 0 && len(cached) <= constant.PricingModelsDevMaxDocBytes {
			if doc, perr := ParseCatalog(cached); perr == nil {
				return doc, nil
			}
		}
	}
	body, err := c.fetch(ctx)
	if err != nil {
		return nil, err
	}
	doc, err := ParseCatalog(body)
	if err != nil {
		return nil, err
	}
	if c.redis != nil {
		//nolint:errcheck // 缓存失败不影响查询
		_ = c.redis.Set(ctx, constant.ModelsDevDocCacheKey, body, constant.PricingModelsDevCacheTTL).Err()
	}
	return doc, nil
}

// fetch 回源拉取原文；超过读取上限视为异常响应直接报错（不截断后继续解析）。
func (c *Client) fetch(ctx context.Context) ([]byte, error) {
	url := c.Source
	if url == "" {
		url = constant.ModelsDevAPIURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrInternal, err, "build models.dev request")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrInternal, err, "fetch models.dev pricing")
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // 关闭失败不影响结果
	if resp.StatusCode != http.StatusOK {
		return nil, ierr.New(ierr.ErrInternal, "fetch models.dev pricing failed: "+resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, constant.PricingModelsDevMaxDocBytes+1))
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrInternal, err, "read models.dev pricing")
	}
	if len(body) > constant.PricingModelsDevMaxDocBytes {
		return nil, ierr.New(ierr.ErrInternal, "models.dev pricing document exceeds size limit")
	}
	return body, nil
}
