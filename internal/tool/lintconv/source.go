package lintconv

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/enum"
)

type SourceFile struct {
	Path string
	File *ast.File
	Set  *token.FileSet
}

func loadSourceFiles(args []string) ([]SourceFile, []Diagnostic) {
	if len(args) == 0 {
		args = []string{convCheckCurrentDir}
	}
	var files []SourceFile
	var diagnostics []Diagnostic
	for _, arg := range args {
		paths, err := expandGoFiles(arg)
		if err != nil {
			diagnostics = append(diagnostics, Diagnostic{Rule: convCheckRuleSourceLoad, Severity: enum.SeverityError, Path: slashPath(arg), Line: 1, Message: err.Error()})
			continue
		}
		for _, path := range paths {
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, path.abs, nil, parser.ParseComments)
			if err != nil {
				diagnostics = append(diagnostics, Diagnostic{Rule: convCheckRuleSourceParse, Severity: enum.SeverityError, Path: path.rel, Line: 1, Message: err.Error()})
				continue
			}
			files = append(files, SourceFile{Path: path.rel, File: file, Set: set})
		}
	}
	return files, diagnostics
}

type goFilePath struct {
	abs string
	rel string
}

func expandGoFiles(arg string) ([]goFilePath, error) {
	clean := filepath.Clean(strings.TrimSuffix(arg, convCheckRecursiveSuffix))
	if clean == convCheckRecursiveOnly {
		clean = convCheckCurrentDir
	}
	info, err := os.Stat(clean)
	if err != nil {
		return nil, err
	}
	rootAbs, err := filepath.Abs(clean)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if !strings.HasSuffix(clean, convCheckGoExt) {
			return nil, nil
		}
		rel := clientOrTestPath(moduleRoot(filepath.Dir(rootAbs)), rootAbs, clean)
		return []goFilePath{{abs: clean, rel: slashPath(rel)}}, nil
	}
	base := pathBase(rootAbs)
	module := moduleRoot(rootAbs)
	var paths []goFilePath
	err = filepath.WalkDir(rootAbs, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == convCheckSkipGitDir || name == convCheckSkipWorktrees || name == convCheckSkipVendor ||
				name == convCheckSkipNodeModules || name == convCheckSkipNextBuild {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(entry.Name(), convCheckGoExt) {
			rel, err := filepath.Rel(base, path)
			if err != nil {
				return err
			}
			if module != base {
				rel = clientOrTestPath(module, path, rel)
			}
			paths = append(paths, goFilePath{abs: path, rel: slashPath(rel)})
		}
		return nil
	})
	return paths, err
}

// clientOrTestPath 仅对客户端和测试文件按模块根定位，避免绝对路径或子目录入口丢失目录前缀。
func clientOrTestPath(module, path, fallback string) string {
	if module == convCheckEmptyString {
		return fallback
	}
	rel, err := filepath.Rel(module, path)
	if err != nil {
		return fallback
	}
	if isClientPath(rel) || strings.HasSuffix(rel, convCheckSuffixTestGo) {
		return rel
	}
	return fallback
}

// moduleRoot 对每个入口参数查找一次，不在目录遍历中逐文件探测。
func moduleRoot(dir string) string {
	for {
		if info, err := os.Stat(filepath.Join(dir, convCheckGoMod)); err == nil && !info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return convCheckEmptyString
		}
		dir = parent
	}
}

// pathBase 返回诊断路径的基准目录。
// 所有规则都按仓库根前缀（internal/、cmd/ …）判断，因此传入子目录时（如 ./internal/dto）
// 必须以工作目录为基准，否则文件会被归一成 dto/xxx.go，前缀规则集体失效。
// 目标目录不在工作目录内（如单元测试的临时模块）时回退到目标目录本身。
func pathBase(rootAbs string) string {
	workDir, err := os.Getwd()
	if err != nil {
		return rootAbs
	}
	rel, err := filepath.Rel(workDir, rootAbs)
	if err != nil {
		return rootAbs
	}
	rel = slashPath(rel)
	if rel == convCheckParentDir || strings.HasPrefix(rel, convCheckParentDirPrefix) {
		return rootAbs
	}
	return workDir
}

func slashPath(path string) string {
	return filepath.ToSlash(filepath.Clean(path))
}

func (file SourceFile) line(pos token.Pos) int {
	if !pos.IsValid() {
		return 1
	}
	return file.Set.Position(pos).Line
}
