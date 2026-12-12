// Package config 验证上游请求体压缩 URL 清单的环境变量解析与默认值。
package config

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/hcd233/aris-mass/internal/config"
)

// runConfigSubprocess 在干净子进程里重新加载配置，避免污染父进程全局与并行测试。
func runConfigSubprocess(t *testing.T, extraEnv map[string]string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestUpstreamRequestCompressionURLs$")
	cmd.Env = filteredEnv()
	for key, value := range extraEnv {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	cmd.Env = append(cmd.Env, "_UPSTREAM_REQUEST_COMPRESSION_CHECK=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("subprocess failed: %v\n%s", err, out)
	}
}

// filteredEnv 删除可能影响本用例的外部压缩 URL 配置。
func filteredEnv() []string {
	excluded := map[string]struct{}{
		"UPSTREAM_GZIP_REQUEST_URLS": {},
		"UPSTREAM_ZSTD_REQUEST_URLS": {},
	}
	out := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if _, skip := excluded[name]; skip {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// TestUpstreamRequestCompressionURLs 验证逗号分隔解析、去空白、默认关闭与重复项去重。
func TestUpstreamRequestCompressionURLs(t *testing.T) {
	t.Parallel()
	if os.Getenv("_UPSTREAM_REQUEST_COMPRESSION_CHECK") != "1" {
		t.Run("comma_separated", func(t *testing.T) {
			t.Parallel()
			runConfigSubprocess(t, map[string]string{
				"UPSTREAM_GZIP_REQUEST_URLS": "https://api.example.com/v1/chat/completions, https://b.example.com/responses",
				"UPSTREAM_ZSTD_REQUEST_URLS": "https://c.example.com/messages",
			})
		})
		t.Run("default_empty", func(t *testing.T) {
			t.Parallel()
			runConfigSubprocess(t, nil)
		})
		return
	}

	config.InitEnvironment()
	switch expected := os.Getenv("UPSTREAM_GZIP_REQUEST_URLS"); expected {
	case "":
		if len(config.UpstreamGzipRequestURLs) != 0 || len(config.UpstreamZstdRequestURLs) != 0 {
			t.Fatalf("default urls = %v/%v, want empty", config.UpstreamGzipRequestURLs, config.UpstreamZstdRequestURLs)
		}
	default:
		wantGzip := []string{"https://api.example.com/v1/chat/completions", "https://b.example.com/responses"}
		if !slices.Equal(config.UpstreamGzipRequestURLs, wantGzip) {
			t.Fatalf("gzip urls = %v, want %v", config.UpstreamGzipRequestURLs, wantGzip)
		}
		wantZstd := []string{"https://c.example.com/messages"}
		if !slices.Equal(config.UpstreamZstdRequestURLs, wantZstd) {
			t.Fatalf("zstd urls = %v, want %v", config.UpstreamZstdRequestURLs, wantZstd)
		}
	}
}
