package llmproxy_usecase

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestLLMProxyApplicationImportBoundaries 校验传输和指标基础设施不泄漏到用例或端口。
//
// 通过源码扫描而非编译器错误信息判定，确保后续迁移过程中能够即时暴露越界依赖。
// 路径基于测试文件本身定位（runtime.Caller），不依赖 go test 的 CWD。
func TestLLMProxyApplicationImportBoundaries(t *testing.T) {
	t.Parallel()

	_, testFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed to locate test file")
	}
	// testFile: .../test/unit/llmproxy_usecase/architecture_test.go
	moduleRoot := filepath.Join(filepath.Dir(testFile), "..", "..", "..")

	forbidden := []string{
		"github.com/danielgtaylor/huma/v2",
		"github.com/gofiber/fiber/v3",
		"internal/api/response",
		"internal/infrastructure/metrics",
	}

	roots := []string{
		filepath.Join(moduleRoot, "internal", "application", "llmproxy", "usecase"),
		filepath.Join(moduleRoot, "internal", "application", "llmproxy", "port"),
	}

	var failures []string
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			content, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			for _, bad := range forbidden {
				if strings.Contains(string(content), bad) {
					rel, _ := filepath.Rel(moduleRoot, path)
					failures = append(failures, rel+": contains forbidden dependency "+bad)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}

	if len(failures) > 0 {
		t.Fatalf("forbidden dependencies found in application layer:\n%s",
			strings.Join(failures, "\n"))
	}
}
