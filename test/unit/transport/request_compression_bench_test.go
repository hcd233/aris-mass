package transport_test

import (
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
)

// benchDialogueBody 生成指定长度的重复长对话 JSON 片段（高可压缩）。
func benchDialogueBody(n int) []byte {
	const unit = `{"role":"user","content":"Please summarize the design decisions in the previous answer and list the open questions."},`
	return repeatToLen(unit, n)
}

// benchCodeBody 生成指定长度的重复代码片段（中高可压缩）。
func benchCodeBody(n int) []byte {
	const unit = "func (p *proxy) send(ctx context.Context, body []byte) (*http.Response, error) {\n\treturn p.client.Do(req.WithContext(ctx))\n}\n"
	return repeatToLen(unit, n)
}

// benchLowCompressibleBody 生成指定长度的低可压缩字节（固定种子保证可重复）。
func benchLowCompressibleBody(n int) []byte {
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // 基准数据生成，无需密码学随机
	body := make([]byte, n)
	for i := range body {
		body[i] = byte(rng.IntN(256)) //nolint:gosec // 0..255 范围安全
	}
	return body
}

func repeatToLen(unit string, n int) []byte {
	var b strings.Builder
	b.Grow(n + len(unit))
	for b.Len() < n {
		b.WriteString(unit)
	}
	return []byte(b.String()[:n])
}

// BenchmarkRequestCompression 对比 8KiB/64KiB/1MiB/8MiB 在重复对话、代码与低可压缩内容上的
// 关闭/直接返回、gzip 与 zstd 的耗时与分配，用于校准体积与收益阈值。
//
//nolint:gocognit // 基准用例矩阵按大小与内容类型展开
func BenchmarkRequestCompression(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{
		{name: "8KiB", size: 8 << 10},
		{name: "64KiB", size: 64 << 10},
		{name: "1MiB", size: 1 << 20},
		{name: "8MiB", size: 8 << 20},
	}
	kinds := []struct {
		name string
		gen  func(int) []byte
	}{
		{name: "dialog", gen: benchDialogueBody},
		{name: "code", gen: benchCodeBody},
		{name: "low_compressible", gen: benchLowCompressibleBody},
	}
	encodings := []string{
		constant.RequestCompressionEncodingGzip,
		constant.RequestCompressionEncodingZstd,
	}

	const target = "https://api.example.com/v1/chat/completions"
	for _, size := range sizes {
		for _, kind := range kinds {
			body := kind.gen(size.size)
			candidate := transport.RequestCompressionCandidate{
				TargetURL: target,
				Operation: constant.UpstreamPathOpenAIChatCompletions,
				Method:    http.MethodPost,
				Body:      body,
			}
			for _, encoding := range encodings {
				name := encoding + "/" + size.name + "/" + kind.name
				var compressor *transport.RequestCompressor
				var err error
				if encoding == constant.RequestCompressionEncodingGzip {
					compressor, err = transport.NewRequestCompressor([]string{target}, nil)
				} else {
					compressor, err = transport.NewRequestCompressor(nil, []string{target})
				}
				if err != nil {
					b.Fatalf("NewRequestCompressor: %v", err)
				}
				b.Run(name, func(b *testing.B) {
					b.SetBytes(int64(len(body)))
					b.ReportAllocs()
					for b.Loop() {
						result := compressor.Compress(b.Context(), candidate)
						if result.OriginalBytes != len(body) {
							b.Fatalf("originalBytes = %d", result.OriginalBytes)
						}
					}
				})
			}
		}
	}
}
