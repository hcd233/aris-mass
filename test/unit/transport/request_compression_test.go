package transport_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
)

// compressibleBody 生成指定长度的可压缩请求体（重复对话文本，非合法 JSON 尾部不影响编码器测试）。
func compressibleBody(n int) []byte {
	const unit = `{"role":"user","content":"Please review this long conversation segment for correctness."},`
	var b strings.Builder
	b.Grow(n + len(unit))
	for b.Len() < n {
		b.WriteString(unit)
	}
	return []byte(b.String()[:n])
}

func mustCompressor(t *testing.T, gzipURLs, zstdURLs []string, opts ...func(*transport.RequestCompressor)) *transport.RequestCompressor {
	t.Helper()
	c, err := transport.NewRequestCompressor(gzipURLs, zstdURLs, opts...)
	if err != nil {
		t.Fatalf("NewRequestCompressor: %v", err)
	}
	return c
}

// TestRequestCompressionPolicy 覆盖目标匹配：未配置、完全匹配、相似域名、端口、路径、查询串、非法配置与冲突。
func TestRequestCompressionPolicy(t *testing.T) {
	t.Parallel()

	body := compressibleBody(64 << 10)
	candidate := func(target string) transport.RequestCompressionCandidate {
		return transport.RequestCompressionCandidate{
			TargetURL: target,
			Operation: constant.UpstreamPathOpenAIChatCompletions,
			Method:    http.MethodPost,
			Body:      body,
		}
	}

	tests := []struct {
		name         string
		gzipURLs     []string
		zstdURLs     []string
		target       string
		wantEncoding string
		wantSkip     string
	}{
		{
			name:     "unconfigured",
			target:   "https://api.example.com/v1/chat/completions",
			wantSkip: constant.RequestCompressionSkipNotConfigured,
		},
		{
			name:         "exact_gzip",
			gzipURLs:     []string{"https://api.example.com/v1/chat/completions"},
			target:       "https://api.example.com/v1/chat/completions",
			wantEncoding: constant.RequestCompressionEncodingGzip,
		},
		{
			name:         "exact_zstd",
			zstdURLs:     []string{"https://api.example.com/v1/chat/completions"},
			target:       "https://api.example.com/v1/chat/completions",
			wantEncoding: constant.RequestCompressionEncodingZstd,
		},
		{
			name:     "similar_domain",
			gzipURLs: []string{"https://api.example.com/v1/chat/completions"},
			target:   "https://api.example.com.evil.com/v1/chat/completions",
			wantSkip: constant.RequestCompressionSkipNotConfigured,
		},
		{
			name:     "different_port",
			gzipURLs: []string{"https://api.example.com/v1/chat/completions"},
			target:   "https://api.example.com:8443/v1/chat/completions",
			wantSkip: constant.RequestCompressionSkipNotConfigured,
		},
		{
			name:         "default_port_equivalent_config_with_port",
			gzipURLs:     []string{"https://api.example.com:443/v1/chat/completions"},
			target:       "https://api.example.com/v1/chat/completions",
			wantEncoding: constant.RequestCompressionEncodingGzip,
		},
		{
			name:         "default_port_equivalent_target_with_port",
			gzipURLs:     []string{"https://api.example.com/v1/chat/completions"},
			target:       "https://api.example.com:443/v1/chat/completions",
			wantEncoding: constant.RequestCompressionEncodingGzip,
		},
		{
			name:         "uppercase_host_normalized",
			gzipURLs:     []string{"https://API.Example.COM/v1/chat/completions"},
			target:       "https://api.example.com/v1/chat/completions",
			wantEncoding: constant.RequestCompressionEncodingGzip,
		},
		{
			name:     "path_case_sensitive",
			gzipURLs: []string{"https://api.example.com/V1/chat/completions"},
			target:   "https://api.example.com/v1/chat/completions",
			wantSkip: constant.RequestCompressionSkipNotConfigured,
		},
		{
			name:     "path_trailing_slash_strict",
			gzipURLs: []string{"https://api.example.com/v1/chat/completions"},
			target:   "https://api.example.com/v1/chat/completions/",
			wantSkip: constant.RequestCompressionSkipNotConfigured,
		},
		{
			name:     "path_escape_strict",
			gzipURLs: []string{"https://api.example.com/v1/a%2Fb"},
			target:   "https://api.example.com/v1/a/b",
			wantSkip: constant.RequestCompressionSkipNotConfigured,
		},
		{
			name:         "path_escape_match",
			gzipURLs:     []string{"https://api.example.com/v1/a%2Fb"},
			target:       "https://api.example.com/v1/a%2Fb",
			wantEncoding: constant.RequestCompressionEncodingGzip,
		},
		{
			name:         "request_query_does_not_bypass",
			gzipURLs:     []string{"https://api.example.com/v1/chat/completions"},
			target:       "https://api.example.com/v1/chat/completions?beta=1",
			wantEncoding: constant.RequestCompressionEncodingGzip,
		},
		{
			name:     "http_scheme_not_matched",
			gzipURLs: []string{"https://api.example.com/v1/chat/completions"},
			target:   "http://api.example.com/v1/chat/completions",
			wantSkip: constant.RequestCompressionSkipNotConfigured,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := mustCompressor(t, tc.gzipURLs, tc.zstdURLs)
			got := c.Compress(t.Context(), candidate(tc.target))
			if got.Encoding != tc.wantEncoding {
				t.Fatalf("encoding = %q, want %q (skip %q)", got.Encoding, tc.wantEncoding, got.SkipReason)
			}
			if got.SkipReason != tc.wantSkip {
				t.Fatalf("skip = %q, want %q", got.SkipReason, tc.wantSkip)
			}
			if tc.wantEncoding == "" {
				if !bytes.Equal(got.Body, body) {
					t.Fatal("skipped request must keep original body")
				}
				if got.OriginalBytes != len(body) {
					t.Fatalf("originalBytes = %d, want %d", got.OriginalBytes, len(body))
				}
			}
		})
	}
}

// TestRequestCompressionInvalidConfig 验证非法配置拒绝启动，且错误文本不含完整配置值。
func TestRequestCompressionInvalidConfig(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		gzipURLs  []string
		zstdURLs  []string
		sensitive string
	}{
		{
			name:      "not_https",
			gzipURLs:  []string{"http://api.secret-host.example.com/v1"},
			sensitive: "api.secret-host.example.com",
		},
		{
			name:      "relative_url",
			gzipURLs:  []string{"/v1/chat/completions"},
			sensitive: "/v1/chat/completions",
		},
		{
			name:      "wildcard_host",
			gzipURLs:  []string{"https://*.secret-host.example.com/v1"},
			sensitive: "secret-host.example.com",
		},
		{
			name:      "credentials",
			gzipURLs:  []string{"https://user:secret-token@api.example.com/v1"},
			sensitive: "secret-token",
		},
		{
			name:      "query_string",
			gzipURLs:  []string{"https://api.example.com/v1?secret-token=1"},
			sensitive: "secret-token",
		},
		{
			name:      "fragment",
			gzipURLs:  []string{"https://api.example.com/v1#secret-token"},
			sensitive: "secret-token",
		},
		{
			name:      "conflict_between_encodings",
			gzipURLs:  []string{"https://api.example.com/v1/chat/completions"},
			zstdURLs:  []string{"https://API.example.com:443/v1/chat/completions"},
			sensitive: "chat/completions",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := transport.NewRequestCompressor(tc.gzipURLs, tc.zstdURLs)
			if err == nil {
				t.Fatal("expected configuration error")
			}
			if strings.Contains(err.Error(), tc.sensitive) {
				t.Fatalf("error message leaks configuration value %q: %v", tc.sensitive, err)
			}
		})
	}
}

// TestRequestCompressionBounds 覆盖大小上下界、已有编码、不可重放请求、收益与编码错误。
func TestRequestCompressionBounds(t *testing.T) {
	t.Parallel()

	const target = "https://api.example.com/v1/chat/completions"
	base := transport.RequestCompressionCandidate{
		TargetURL: target,
		Operation: constant.UpstreamPathOpenAIChatCompletions,
		Method:    http.MethodPost,
	}

	t.Run("below_min", func(t *testing.T) {
		t.Parallel()
		c := mustCompressor(t, []string{target}, nil)
		cand := base
		cand.Body = compressibleBody(constant.RequestCompressionMinBodyBytes - 1)
		got := c.Compress(t.Context(), cand)
		if got.SkipReason != constant.RequestCompressionSkipTooSmall || got.Encoding != "" {
			t.Fatalf("skip = %q encoding = %q, want body_too_small", got.SkipReason, got.Encoding)
		}
	})

	t.Run("min_boundary", func(t *testing.T) {
		t.Parallel()
		c := mustCompressor(t, []string{target}, nil)
		cand := base
		cand.Body = compressibleBody(constant.RequestCompressionMinBodyBytes)
		got := c.Compress(t.Context(), cand)
		if got.Encoding != constant.RequestCompressionEncodingGzip {
			t.Fatalf("boundary body must compress, skip = %q", got.SkipReason)
		}
	})

	t.Run("max_boundary", func(t *testing.T) {
		t.Parallel()
		c := mustCompressor(t, []string{target}, nil)
		cand := base
		cand.Body = compressibleBody(constant.RequestCompressionMaxBodyBytes)
		got := c.Compress(t.Context(), cand)
		if got.Encoding != constant.RequestCompressionEncodingGzip {
			t.Fatalf("max boundary body must compress, skip = %q", got.SkipReason)
		}
	})

	t.Run("above_max", func(t *testing.T) {
		t.Parallel()
		c := mustCompressor(t, []string{target}, nil)
		cand := base
		cand.Body = compressibleBody(constant.RequestCompressionMaxBodyBytes + 1)
		got := c.Compress(t.Context(), cand)
		if got.SkipReason != constant.RequestCompressionSkipTooLarge || got.Encoding != "" {
			t.Fatalf("skip = %q encoding = %q, want body_too_large", got.SkipReason, got.Encoding)
		}
	})

	t.Run("existing_encoding", func(t *testing.T) {
		t.Parallel()
		c := mustCompressor(t, []string{target}, nil)
		cand := base
		cand.Body = compressibleBody(64 << 10)
		cand.ExistingEncoding = constant.RequestCompressionEncodingGzip
		got := c.Compress(t.Context(), cand)
		if got.SkipReason != constant.RequestCompressionSkipExistingEncoding || got.Encoding != "" {
			t.Fatalf("skip = %q encoding = %q, want existing_content_encoding", got.SkipReason, got.Encoding)
		}
	})

	t.Run("identity_encoding_is_not_existing", func(t *testing.T) {
		t.Parallel()
		c := mustCompressor(t, []string{target}, nil)
		cand := base
		cand.Body = compressibleBody(64 << 10)
		cand.ExistingEncoding = "identity"
		got := c.Compress(t.Context(), cand)
		if got.Encoding != constant.RequestCompressionEncodingGzip {
			t.Fatalf("identity encoding must not block compression, skip = %q", got.SkipReason)
		}
	})

	t.Run("non_post_not_replayable", func(t *testing.T) {
		t.Parallel()
		c := mustCompressor(t, []string{target}, nil)
		cand := base
		cand.Body = compressibleBody(64 << 10)
		cand.Method = http.MethodGet
		got := c.Compress(t.Context(), cand)
		if got.SkipReason != constant.RequestCompressionSkipNotReplayable {
			t.Fatalf("skip = %q, want not_replayable_request", got.SkipReason)
		}
	})

	t.Run("count_tokens_not_replayable", func(t *testing.T) {
		t.Parallel()
		c := mustCompressor(t, []string{target}, nil)
		cand := base
		cand.Body = compressibleBody(64 << 10)
		cand.Operation = constant.UpstreamPathAnthropicCountTokens
		got := c.Compress(t.Context(), cand)
		if got.SkipReason != constant.RequestCompressionSkipNotReplayable {
			t.Fatalf("skip = %q, want not_replayable_request", got.SkipReason)
		}
	})

	t.Run("canceled_before_encoding", func(t *testing.T) {
		t.Parallel()
		c := mustCompressor(t, []string{target}, nil)
		cand := base
		cand.Body = compressibleBody(64 << 10)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		got := c.Compress(ctx, cand)
		if got.SkipReason != constant.RequestCompressionSkipCanceled {
			t.Fatalf("skip = %q, want canceled", got.SkipReason)
		}
	})

	t.Run("insufficient_gain", func(t *testing.T) {
		t.Parallel()
		c := mustCompressor(t, []string{target}, nil, transport.WithRequestEncoder(
			constant.RequestCompressionEncodingGzip,
			func(body []byte) ([]byte, error) { return body[:len(body)*96/100], nil },
		))
		cand := base
		cand.Body = compressibleBody(64 << 10)
		got := c.Compress(t.Context(), cand)
		if got.SkipReason != constant.RequestCompressionSkipInsufficientGain || got.Encoding != "" {
			t.Fatalf("skip = %q encoding = %q, want insufficient_gain", got.SkipReason, got.Encoding)
		}
	})

	t.Run("encode_error", func(t *testing.T) {
		t.Parallel()
		c := mustCompressor(t, []string{target}, nil, transport.WithRequestEncoder(
			constant.RequestCompressionEncodingGzip,
			func([]byte) ([]byte, error) { return nil, io.ErrUnexpectedEOF },
		))
		cand := base
		cand.Body = compressibleBody(64 << 10)
		got := c.Compress(t.Context(), cand)
		if got.SkipReason != constant.RequestCompressionSkipEncodeError || got.Encoding != "" {
			t.Fatalf("skip = %q encoding = %q, want encode_error", got.SkipReason, got.Encoding)
		}
	})
}

// TestRequestCompressionGainThreshold 验证「恰好省 5%」的接受边界。
func TestRequestCompressionGainThreshold(t *testing.T) {
	t.Parallel()

	if !transport.CompressionGainMeetsThreshold(1000, 950) {
		t.Fatal("exactly 5% saving must be accepted")
	}
	if transport.CompressionGainMeetsThreshold(1000, 951) {
		t.Fatal("saving below 5% must be rejected")
	}
	if !transport.CompressionGainMeetsThreshold(1000, 949) {
		t.Fatal("saving above 5% must be accepted")
	}
	if transport.CompressionGainMeetsThreshold(1000, 1200) {
		t.Fatal("expansion must be rejected")
	}
}

// TestRequestCompressionRoundTrip 验证 gzip/zstd 解压后与原文逐字节一致，且原文未被修改。
func TestRequestCompressionRoundTrip(t *testing.T) {
	t.Parallel()

	const target = "https://api.example.com/v1/chat/completions"
	tests := []struct {
		name string
		enc  string
	}{
		{name: "gzip", enc: constant.RequestCompressionEncodingGzip},
		{name: "zstd", enc: constant.RequestCompressionEncodingZstd},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := compressibleBody(64 << 10)
			original := bytes.Clone(body)
			var c *transport.RequestCompressor
			if tc.enc == constant.RequestCompressionEncodingGzip {
				c = mustCompressor(t, []string{target}, nil)
			} else {
				c = mustCompressor(t, nil, []string{target})
			}
			got := c.Compress(t.Context(), transport.RequestCompressionCandidate{
				TargetURL: target,
				Operation: constant.UpstreamPathOpenAIChatCompletions,
				Method:    http.MethodPost,
				Body:      body,
			})
			if got.Encoding != tc.enc {
				t.Fatalf("encoding = %q, skip = %q", got.Encoding, got.SkipReason)
			}
			if !bytes.Equal(body, original) {
				t.Fatal("compressor must not modify the original body")
			}
			if got.OriginalBytes != len(original) || len(got.Body) >= len(original) {
				t.Fatalf("originalBytes = %d sentBytes = %d", got.OriginalBytes, len(got.Body))
			}
			if decoded := decompressBody(t, tc.enc, got.Body); !bytes.Equal(decoded, original) {
				t.Fatal("decompressed body differs from original")
			}
		})
	}
}

func decompressBody(t *testing.T, encoding string, body []byte) []byte {
	t.Helper()
	switch encoding {
	case constant.RequestCompressionEncodingGzip:
		reader, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("gzip reader: %v", err)
		}
		defer func() { _ = reader.Close() }()
		decoded, err := io.ReadAll(reader)
		if err != nil {
			t.Fatalf("gzip read: %v", err)
		}
		return decoded
	case constant.RequestCompressionEncodingZstd:
		decoder, err := zstd.NewReader(nil)
		if err != nil {
			t.Fatalf("zstd reader: %v", err)
		}
		defer decoder.Close()
		decoded, err := decoder.DecodeAll(body, nil)
		if err != nil {
			t.Fatalf("zstd decode: %v", err)
		}
		return decoded
	default:
		t.Fatalf("unknown encoding %q", encoding)
		return nil
	}
}

// TestRequestCompressionSaturationAndRelease 用可控编码器验证并发满载立即跳过，以及编码完成后名额释放。
func TestRequestCompressionSaturationAndRelease(t *testing.T) {
	t.Parallel()

	const target = "https://api.example.com/v1/chat/completions"
	entered := make(chan struct{}, constant.RequestCompressionMaxConcurrent)
	release := make(chan struct{})
	c := mustCompressor(t, []string{target}, nil, transport.WithRequestEncoder(
		constant.RequestCompressionEncodingGzip,
		func(body []byte) ([]byte, error) {
			entered <- struct{}{}
			<-release
			return body[:len(body)/2], nil
		},
	))
	cand := transport.RequestCompressionCandidate{
		TargetURL: target,
		Operation: constant.UpstreamPathOpenAIChatCompletions,
		Method:    http.MethodPost,
		Body:      compressibleBody(64 << 10),
	}

	var wg sync.WaitGroup
	results := make(chan transport.RequestCompressionResult, constant.RequestCompressionMaxConcurrent)
	for range constant.RequestCompressionMaxConcurrent {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- c.Compress(t.Context(), cand)
		}()
	}
	for range constant.RequestCompressionMaxConcurrent {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("encoder did not start in time")
		}
	}

	saturated := c.Compress(t.Context(), cand)
	if saturated.SkipReason != constant.RequestCompressionSkipSaturated {
		t.Fatalf("skip = %q, want encoder_saturated", saturated.SkipReason)
	}

	close(release)
	wg.Wait()
	close(results)
	for result := range results {
		if result.Encoding != constant.RequestCompressionEncodingGzip {
			t.Fatalf("encoded request failed: %q", result.SkipReason)
		}
	}

	after := c.Compress(t.Context(), cand)
	if after.Encoding != constant.RequestCompressionEncodingGzip {
		t.Fatalf("slot not released after completion: %q", after.SkipReason)
	}
}

// TestRequestCompressionErrorReleasesSlot 验证编码错误会释放名额（连续 3 次失败后仍可进入编码）。
func TestRequestCompressionErrorReleasesSlot(t *testing.T) {
	t.Parallel()

	const target = "https://api.example.com/v1/chat/completions"
	var calls int
	var mu sync.Mutex
	c := mustCompressor(t, []string{target}, nil, transport.WithRequestEncoder(
		constant.RequestCompressionEncodingGzip,
		func([]byte) ([]byte, error) {
			mu.Lock()
			calls++
			mu.Unlock()
			return nil, io.ErrUnexpectedEOF
		},
	))
	cand := transport.RequestCompressionCandidate{
		TargetURL: target,
		Operation: constant.UpstreamPathOpenAIChatCompletions,
		Method:    http.MethodPost,
		Body:      compressibleBody(64 << 10),
	}
	for range constant.RequestCompressionMaxConcurrent + 1 {
		if got := c.Compress(t.Context(), cand); got.SkipReason != constant.RequestCompressionSkipEncodeError {
			t.Fatalf("skip = %q, want encode_error (slot leaked?)", got.SkipReason)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != constant.RequestCompressionMaxConcurrent+1 {
		t.Fatalf("encoder calls = %d, want %d", calls, constant.RequestCompressionMaxConcurrent+1)
	}
}
