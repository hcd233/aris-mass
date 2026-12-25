package architecture_refactor

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// 校验实际导入，而不是文件名：重命名或拆分文件不改变依赖方向。
func TestPackageBoundaries(t *testing.T) {
	t.Parallel()
	const internal = "github.com/hcd233/aris-mass/internal/"
	const proxy = internal + "application/llmproxy/"
	for dir, forbidden := range map[string][]string{
		"application/llmproxy/usecase":   {internal + "infrastructure/transport"},
		"application/llmproxy/converter": {proxy + "usecase", internal + "infrastructure"},
		"application/llmproxy/util":      {proxy + "converter", proxy + "usecase", internal + "api"},
		"api/response":                   {internal + "handler", internal + "router", proxy + "usecase"},
		"util":                           {internal + "application", internal + "api", internal + "dto", "github.com/danielgtaylor/huma/v2", "github.com/gofiber/fiber/v3"},
	} {
		t.Run(dir, func(t *testing.T) {
			t.Parallel()
			root := filepath.Join("..", "..", "..", "internal", dir)
			files := 0
			err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
					return nil
				}
				files++
				return checkImports(t, path, forbidden)
			})
			if err != nil {
				t.Fatal(err)
			}
			if files == 0 {
				t.Fatalf("no production files under %s", dir)
			}
		})
	}
}

func checkImports(t *testing.T, path string, forbidden []string) error {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		return err
	}
	for _, spec := range file.Imports {
		pkg, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return err
		}
		for _, prefix := range forbidden {
			if pkg == prefix || strings.HasPrefix(pkg, prefix+"/") {
				t.Errorf("%s must not import %s", path, pkg)
			}
		}
	}
	return nil
}
