package transport

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/klauspost/compress/zstd"
	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/config"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/hcd233/aris-mass/internal/util"
)

// 本文件承载上游 JSON 请求体的可选传输压缩：按完整 HTTPS 目标地址精确匹配 gzip/zstd，
// 在 OAuth 改写后的最终字节上编码，失败/收益不足/并发满载时一律回退原文。
//
// 设计要点（见 docs/superpowers/specs/2026-12-12-gateway-audit-cache-compression-design.md §4）：
//   - 只在可重放 JSON POST（Chat/Responses/Messages）上启用，计数、探活、文件与非 JSON 跳过；
//   - 每进程最多 2 个并行编码任务，满载立即跳过而不是排队；
//   - 压缩后必须 ≤ 原文 95% 才采用，避免小体积请求承担额外 CPU；
//   - 决策结果只在当前端点重试循环内复用，切换端点重新匹配（禁止跨端点复用编码体）。

const (
	// defaultHTTPSPort 规范化时等价的默认 HTTPS 端口
	defaultHTTPSPort = "443"
	// identityContentEncoding 显式声明「未编码」的 Content-Encoding，不阻止压缩
	identityContentEncoding = "identity"
)

// RequestCompressionCandidate 描述一次上游发送请求的压缩决策输入。
type RequestCompressionCandidate struct {
	// TargetURL 最终目标地址（OAuth 改写完成、实际发送的 URL）
	TargetURL string
	// Operation 上游操作路径后缀（如 /chat/completions），用于可重放请求白名单
	Operation string
	// Method HTTP 方法
	Method string
	// ExistingEncoding 当前请求已带的 Content-Encoding（空表示未编码）
	ExistingEncoding string
	// Body 原始 JSON 字节（压缩器不得修改）
	Body []byte
}

// RequestCompressionResult 压缩决策结果：Body 为实际发送字节（原文或压缩后）。
type RequestCompressionResult struct {
	Body           []byte
	Encoding       string
	OriginalBytes  int
	EncodeDuration time.Duration
	SkipReason     string
}

// RequestCompressor 按目标 URL 精确匹配的请求体压缩器。
// 目标清单为空时等价于关闭；Compress 可在 nil 接收者上调用（视为未配置）。
type RequestCompressor struct {
	gzipTargets map[string]struct{}
	zstdTargets map[string]struct{}
	encoders    map[string]func(body []byte) ([]byte, error)
	sem         chan struct{}
}

// WithRequestEncoder 覆盖指定编码的实现（测试注入可控编码结果；生产不调用）。
func WithRequestEncoder(encoding string, encoder func(body []byte) ([]byte, error)) func(*RequestCompressor) {
	return func(c *RequestCompressor) {
		c.encoders[encoding] = encoder
	}
}

// activeRequestCompressor 进程级压缩策略；未显式安装时为 nil（等价关闭）。
var activeRequestCompressor atomic.Pointer[RequestCompressor]

// upstreamRequestPlan 端点作用域内的重试发送数据：OAuth 改写后的最终 JSON 与压缩结果。
// 每个端点重新构造；同端点每次重试据此重建独立的 http.Request 与 Body/GetBody。
type upstreamRequestPlan struct {
	Operation   string
	URL         string
	JSONBody    []byte
	SendBody    []byte
	Compression upstreamCompressionSummary
}

// upstreamCompressionSummary 单次上游尝试的压缩日志摘要（只含编码、字节数与耗时，不含正文）。
type upstreamCompressionSummary struct {
	Encoding       string
	OriginalBytes  int
	SentBytes      int
	EncodeDuration time.Duration
	SkipReason     string
}

// zapFields 返回压缩白名单日志字段。字节量按 HTTP 尝试记录，编码 CPU 耗时只在首次尝试记录，
// 避免同一次编码在重试日志里被重复计入。
func (s upstreamCompressionSummary) zapFields(attempt int) []zap.Field {
	fields := []zap.Field{
		zap.String("requestEncoding", s.Encoding),
		zap.Int("requestOriginalBytes", s.OriginalBytes),
		zap.Int("requestSentBytes", s.SentBytes),
		zap.String("requestCompressionSkip", s.SkipReason),
	}
	if attempt <= 1 {
		fields = append(fields, zap.Int64("requestEncodeMicros", s.EncodeDuration.Microseconds()))
	}
	return fields
}

// InitRequestCompression 从配置读取 gzip/zstd 目标清单并安装进程级压缩策略。
// 配置非法或同一 URL 出现在两个清单时返回错误，由启动装配中止进程。
//
//   - 返回 error：配置错误（错误文本不含完整配置值）
func InitRequestCompression() error {
	compressor, err := NewRequestCompressor(config.UpstreamGzipRequestURLs, config.UpstreamZstdRequestURLs)
	if err != nil {
		return err
	}
	activeRequestCompressor.Store(compressor)
	if len(compressor.gzipTargets) > 0 || len(compressor.zstdTargets) > 0 {
		logger.Logger().Info("[RequestCompression] Upstream request compression configured",
			zap.Int("gzipTargets", len(compressor.gzipTargets)),
			zap.Int("zstdTargets", len(compressor.zstdTargets)),
		)
	}
	return nil
}

// NewRequestCompressor 解析目标清单并构造压缩器。
//
// 配置只接受完整 HTTPS URL：拒绝通配、凭据、查询串与片段；主机名转小写，
// 默认端口 443 等价，路径按转义形式严格匹配（区分大小写与尾斜杠）。
// 同一规范化 URL 同时出现在 gzip 与 zstd 清单时返回错误。
func NewRequestCompressor(gzipURLs, zstdURLs []string, opts ...func(*RequestCompressor)) (*RequestCompressor, error) {
	gzipTargets, err := compileCompressionTargets(constant.RequestCompressionEncodingGzip, gzipURLs)
	if err != nil {
		return nil, err
	}
	zstdTargets, err := compileCompressionTargets(constant.RequestCompressionEncodingZstd, zstdURLs)
	if err != nil {
		return nil, err
	}
	for target := range gzipTargets {
		if _, duplicated := zstdTargets[target]; duplicated {
			// 不输出 URL 值：配置可能包含内部域名等敏感信息。
			return nil, ierr.New(ierr.ErrProxyRequest, "upstream request compression target is configured for both gzip and zstd")
		}
	}

	compressor := &RequestCompressor{
		gzipTargets: gzipTargets,
		zstdTargets: zstdTargets,
		encoders: map[string]func(body []byte) ([]byte, error){
			constant.RequestCompressionEncodingGzip: encodeGzipBody,
		},
		sem: make(chan struct{}, constant.RequestCompressionMaxConcurrent),
	}
	// 默认关闭时不为 zstd 预分配编码器内存。
	if len(zstdTargets) > 0 {
		zstdEncoder, zerr := zstd.NewWriter(nil,
			zstd.WithEncoderConcurrency(1),
			zstd.WithEncoderLevel(zstd.SpeedFastest),
		)
		if zerr != nil {
			return nil, ierr.Wrap(ierr.ErrProxyRequest, zerr, "init zstd encoder")
		}
		//nolint:unparam // zstd EncodeAll 不返回错误，保持与 gzip 统一的编码器签名
		compressor.encoders[constant.RequestCompressionEncodingZstd] = func(body []byte) ([]byte, error) {
			// EncodeAll 可并发调用；编码器进程级复用，内部并发限制为 1。
			return zstdEncoder.EncodeAll(body, make([]byte, 0, len(body)/2)), nil
		}
	}
	for _, opt := range opts {
		opt(compressor)
	}
	return compressor, nil
}

// Compress 决策并执行一次请求体压缩；ctx 取消后不再发起编码。
// 任何跳过分支都返回原文与明确的 SkipReason。
func (c *RequestCompressor) Compress(ctx context.Context, candidate RequestCompressionCandidate) RequestCompressionResult {
	result := RequestCompressionResult{Body: candidate.Body, OriginalBytes: len(candidate.Body)}

	encoding, matched := c.encodingFor(candidate.TargetURL)
	if !matched {
		result.SkipReason = constant.RequestCompressionSkipNotConfigured
		return result
	}
	if candidate.Method != http.MethodPost || !isReplayableJSONOperation(candidate.Operation) {
		result.SkipReason = constant.RequestCompressionSkipNotReplayable
		return result
	}
	if existing := strings.TrimSpace(candidate.ExistingEncoding); existing != "" && !strings.EqualFold(existing, identityContentEncoding) {
		result.SkipReason = constant.RequestCompressionSkipExistingEncoding
		return result
	}
	switch {
	case len(candidate.Body) < constant.RequestCompressionMinBodyBytes:
		result.SkipReason = constant.RequestCompressionSkipTooSmall
		return result
	case len(candidate.Body) > constant.RequestCompressionMaxBodyBytes:
		result.SkipReason = constant.RequestCompressionSkipTooLarge
		return result
	}
	if ctx.Err() != nil {
		result.SkipReason = constant.RequestCompressionSkipCanceled
		return result
	}

	select {
	case c.sem <- struct{}{}:
		// 编码结束后释放名额：错误、取消与正常返回都走同一条 defer 路径。
		defer func() { <-c.sem }()
	default:
		result.SkipReason = constant.RequestCompressionSkipSaturated
		return result
	}
	if ctx.Err() != nil {
		result.SkipReason = constant.RequestCompressionSkipCanceled
		return result
	}

	encoder := c.encoders[encoding]
	if encoder == nil {
		result.SkipReason = constant.RequestCompressionSkipEncodeError
		return result
	}
	started := time.Now()
	encoded, err := encoder(candidate.Body)
	result.EncodeDuration = time.Since(started)
	if err != nil || len(encoded) == 0 {
		result.SkipReason = constant.RequestCompressionSkipEncodeError
		return result
	}
	if !CompressionGainMeetsThreshold(len(candidate.Body), len(encoded)) {
		result.SkipReason = constant.RequestCompressionSkipInsufficientGain
		return result
	}

	result.Body = encoded
	result.Encoding = encoding
	return result
}

// CompressionGainMeetsThreshold 判断压缩收益是否达标：压缩后 ≤ 原文的 95%。
func CompressionGainMeetsThreshold(originalBytes, compressedBytes int) bool {
	if originalBytes <= 0 {
		return false
	}
	return compressedBytes*constant.RequestCompressionPercentBase <= originalBytes*constant.RequestCompressionGainPercent
}

// prepareRequestCompression 以进程级策略执行压缩决策；未安装策略时按未配置跳过。
func prepareRequestCompression(ctx context.Context, candidate RequestCompressionCandidate) RequestCompressionResult {
	return activeRequestCompressor.Load().Compress(ctx, candidate)
}

// encodingFor 查找目标 URL 的编码；nil 接收者或无目标时视为未配置。
func (c *RequestCompressor) encodingFor(targetURL string) (string, bool) {
	if c == nil || (len(c.gzipTargets) == 0 && len(c.zstdTargets) == 0) {
		return "", false
	}
	key, ok := requestTargetKey(targetURL)
	if !ok {
		return "", false
	}
	if _, ok := c.gzipTargets[key]; ok {
		return constant.RequestCompressionEncodingGzip, true
	}
	if _, ok := c.zstdTargets[key]; ok {
		return constant.RequestCompressionEncodingZstd, true
	}
	return "", false
}

// passthroughContentEncoding 读取客户端透传到上游的 Content-Encoding（无则空）。
func passthroughContentEncoding(ctx context.Context) string {
	for name, value := range util.GetPassthroughHeaders(ctx) {
		if strings.EqualFold(name, constant.HTTPHeaderContentEncoding) {
			return value
		}
	}
	return ""
}

// withoutRedirects 返回禁止跟随重定向的客户端副本（仅压缩请求使用），不修改共享 client。
func withoutRedirects(base *http.Client) *http.Client {
	copied := *base
	copied.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &copied
}

// isReplayableJSONOperation 判断上游操作是否属于可安全重试的 JSON POST（Chat/Responses/Messages）。
func isReplayableJSONOperation(operation string) bool {
	switch operation {
	case constant.UpstreamPathOpenAIChatCompletions,
		constant.UpstreamPathOpenAIResponses,
		constant.UpstreamPathAnthropicMessages:
		return true
	default:
		return false
	}
}

// compileCompressionTargets 校验并规范化配置清单；错误文本只含序号与原因，不含配置值。
func compileCompressionTargets(encoding string, rawURLs []string) (map[string]struct{}, error) {
	if len(rawURLs) == 0 {
		return nil, nil
	}
	targets := make(map[string]struct{}, len(rawURLs))
	for i, raw := range rawURLs {
		key, reason := validateCompressionTarget(raw)
		if reason != "" {
			return nil, ierr.Newf(ierr.ErrProxyRequest, "upstream %s request url #%d is invalid: %s", encoding, i+1, reason)
		}
		targets[key] = struct{}{}
	}
	return targets, nil
}

// validateCompressionTarget 严格校验单个配置地址，返回规范化 key 或失败原因。
func validateCompressionTarget(raw string) (key, reason string) {
	parsed, err := url.Parse(raw)
	if err != nil || !parsed.IsAbs() || parsed.Opaque != "" {
		return "", constant.RequestCompressionInvalidAbsoluteURL
	}
	if parsed.Scheme != constant.HTTPSchemeHTTPS {
		return "", constant.RequestCompressionInvalidScheme
	}
	if parsed.Host == "" {
		return "", constant.RequestCompressionInvalidHost
	}
	if parsed.User != nil {
		return "", constant.RequestCompressionInvalidCredentials
	}
	if strings.Contains(parsed.Host, "*") {
		return "", constant.RequestCompressionInvalidWildcard
	}
	if parsed.RawQuery != "" || parsed.ForceQuery {
		return "", constant.RequestCompressionInvalidQuery
	}
	if parsed.Fragment != "" || parsed.RawFragment != "" {
		return "", constant.RequestCompressionInvalidFragment
	}
	return canonicalCompressionTarget(parsed), ""
}

// requestTargetKey 规范化实际请求地址用于匹配；非 HTTPS/带凭据的地址不参与匹配，查询串被忽略。
func requestTargetKey(raw string) (string, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != constant.HTTPSchemeHTTPS || parsed.Host == "" || parsed.User != nil {
		return "", false
	}
	return canonicalCompressionTarget(parsed), true
}

// canonicalCompressionTarget 生成匹配 key：https://小写主机[非443端口]转义路径。
// 路径使用 EscapedPath 保留转义差异，尾斜杠与大小写严格保留。
func canonicalCompressionTarget(parsed *url.URL) string {
	host := strings.ToLower(parsed.Host)
	if parsed.Port() == defaultHTTPSPort {
		host = strings.TrimSuffix(host, ":"+defaultHTTPSPort)
	}
	path := parsed.EscapedPath()
	if path == "" {
		path = "/"
	}
	return constant.HTTPSchemeHTTPS + "://" + host + path
}

// encodeGzipBody 标准库 gzip 快速档编码（不修改原文）。
func encodeGzipBody(body []byte) ([]byte, error) {
	var buf bytes.Buffer
	buf.Grow(len(body) / 2)
	writer, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := writer.Write(body); err != nil {
		_ = writer.Close() //nolint:errcheck // 写入失败的清理
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
