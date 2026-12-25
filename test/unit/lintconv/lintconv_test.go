package lintconv_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/tool/lintconv"
)

type fixtureCase struct {
	Name    string            `json:"name"`
	Files   []fixtureFile     `json:"files"`
	Want    []fixtureExpected `json:"want"`
	NotWant []fixtureExpected `json:"notWant"`
}

type fixtureFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type fixtureExpected struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
}

// TestRunKeepsPathsRelativeToWorkingDirectory 锁定「按子目录传参时诊断路径仍以工作目录为基准」。
// 回归：hook 传 ./internal/dto 时，旧实现把路径归一成 dto/xxx.go，导致 internal/dto 前缀跳过规则失效。
func TestRunKeepsPathsRelativeToWorkingDirectory(t *testing.T) { //nolint:paralleltest // t.Chdir 修改进程工作目录，不能并行
	root := t.TempDir()
	writeModule(t, root)
	writeFixtureFile(t, root, fixtureFile{
		Path:    "internal/dto/thing.go",
		Content: "package dto\n\ntype ThingReq struct {\n\tName string\n}\n",
	})
	t.Chdir(root)

	result := lintconv.Run([]string{"internal/dto"})
	if hasDiagnostic(result.Diagnostics, constant.RuleDTONaming, enum.SeverityError) {
		t.Fatalf("internal/dto must not report %s when linting a subdirectory: %#v", constant.RuleDTONaming, result.Diagnostics)
	}
}

func TestClientLiterals(t *testing.T) { //nolint:paralleltest // t.Chdir 修改进程工作目录，不能并行
	root := t.TempDir()
	writeModule(t, root)
	const cmd = "cmd/client/main.go"
	const pkg = "internal/client/config/read_linux.go"
	const source = `package client
import log "log/slog"
import "time"
import "github.com/hcd233/aris-mass/internal/common/ierr"
const label = "a" + "b"
type item struct { Name string ` + "`json:\"name\"`" + ` }
var empty = ""
var raw = ` + "`raw`" + `
var values [32]int
func run(s string) {
	const size = 1 << 3
	_ = 'x'
	_ = ierr.New(ierr.ErrInternal, "failed")
	log.Info("[Client] Ready")
	_ = s + "x" + "tail"
	_ = values[0]
	_ = values[1:]
	_ = -2
	_ = 0o600
	_ = 1.5
	_ = 2i
	_ = 3 * time.Second
	_ = "legacy"
}`
	want := map[string][]int{}
	for _, path := range []string{cmd, pkg} {
		writeFixtureFile(t, root, fixtureFile{Path: path, Content: source})
		want[path+":magic.string"] = []int{7, 8, 13, 14, 15, 15, 23}
		want[path+":magic.number"] = []int{9, 16, 17, 18, 19, 20, 21, 22}
		want[path+":magic.duration"] = []int{22}
	}
	for _, path := range []string{
		"cmd/clientx/x.go", "internal/clientx/x.go", "test/unit/cmd/client/x.go", "cmd/client/x_test.go",
	} {
		writeFixtureFile(t, root, fixtureFile{Path: path, Content: "package client\nvar x = 1.5\n"})
	}

	check := func(args ...string) {
		t.Helper()
		got := map[string][]int{}
		for _, d := range lintconv.Run(args).Diagnostics {
			switch d.Rule {
			case "magic.string", "magic.number", "magic.duration":
				if d.Severity != enum.SeverityError {
					t.Errorf("expected error: %+v", d)
				}
				key := d.Path + ":" + d.Rule
				got[key] = append(got[key], d.Line)
			case "source.load", "source.parse":
				t.Fatal(d)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Run(%v) = %v, want %v", args, got, want)
		}
	}
	check(root)
	check(filepath.Join(root, filepath.Dir(cmd)), filepath.Join(root, pkg))
	check(filepath.Join(root, "cmd"), filepath.Join(root, "internal"))
	t.Chdir(root)
	check("./...")
	check("./"+cmd, "./internal/client/...")
	check(filepath.Join(root, cmd), filepath.Join(root, filepath.Dir(pkg)))
}

func TestNonClientMagicPaths(t *testing.T) { //nolint:paralleltest // t.Chdir 修改进程工作目录，不能并行
	root := t.TempDir()
	writeModule(t, root)
	const path = "internal/clientx/x.go"
	writeFixtureFile(t, root, fixtureFile{
		Path:    path,
		Content: "package clientx\nfunc f() string { return \"legacy\" }\n",
	})
	check := func(arg string, want bool) {
		t.Helper()
		result := lintconv.Run([]string{arg})
		if hasDiagnostic(result.Diagnostics, "magic.string", enum.SeverityError) != want {
			t.Errorf("Run(%q): unexpected diagnostics: %+v", arg, result.Diagnostics)
		}
	}
	abs := filepath.Join(root, path)
	check(root, true)
	check(abs, false)
	check(filepath.Dir(abs), false)
	check(filepath.Join(root, "internal"), false)
	t.Chdir(root)
	check(path, true)
	check(abs, false)
	check(filepath.Dir(abs), true)
}

func TestRunTestFileLocations(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ path, rule string }{
		{path: "demo_test.go", rule: "testing.location"},
		{path: "cmd/demo/demo_test.go", rule: "testing.location"},
		{path: "internal/demo/demo_test.go", rule: "testing.internal_file"},
		{path: "test/demo_test.go", rule: "testing.root_file"},
		{path: "test/unit/demo_test.go", rule: "testing.root_file"},
		{path: "test/e2e/demo_test.go", rule: "testing.root_file"},
		{path: "test/integration/demo/demo_test.go", rule: "testing.location"},
		{path: "test/unitx/demo/demo_test.go", rule: "testing.location"},
		{path: "test/unit/demo/demo_test.go"},
		{path: "test/e2e/demo/demo_test.go"},
		{path: "test/unit/demo/nested/demo_test.go"},
		{path: "test/e2e/demo/nested/demo_test.go"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeModule(t, root)
			writeFixtureFile(t, root, fixtureFile{Path: tc.path, Content: "package demo\n"})
			file := filepath.Join(root, tc.path)
			for _, arg := range []string{root, filepath.Dir(file), file} {
				got := lintconv.Run([]string{arg}).Diagnostics
				if tc.rule == "" && len(got) == 0 {
					continue
				}
				if len(got) != 1 || got[0].Rule != tc.rule || got[0].Path != tc.path || got[0].Severity != enum.SeverityError {
					t.Errorf("Run(%q) = %+v, want %q", arg, got, tc.rule)
				}
			}
		})
	}
}

func TestRunReportsExpectedDiagnostics(t *testing.T) {
	t.Parallel()
	cases := loadFixtureCases(t)
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeModule(t, root)
			for _, file := range tc.Files {
				writeFixtureFile(t, root, file)
			}

			result := lintconv.Run([]string{root})
			for _, d := range result.Diagnostics {
				if d.Rule == "source.load" || d.Rule == "source.parse" {
					t.Fatal(d)
				}
			}
			for _, want := range tc.Want {
				if !hasDiagnostic(result.Diagnostics, want.Rule, enum.Severity(want.Severity)) {
					t.Fatalf("missing diagnostic rule=%s severity=%s in %#v", want.Rule, want.Severity, result.Diagnostics)
				}
			}
			for _, nw := range tc.NotWant {
				if hasDiagnostic(result.Diagnostics, nw.Rule, enum.Severity(nw.Severity)) {
					t.Fatalf("unexpected diagnostic rule=%s severity=%s in %#v", nw.Rule, nw.Severity, result.Diagnostics)
				}
			}
		})
	}
}

func TestResultCountsBySeverity(t *testing.T) {
	t.Parallel()
	result := lintconv.Result{Diagnostics: []lintconv.Diagnostic{
		{Rule: "a", Severity: enum.SeverityError},
		{Rule: "b", Severity: enum.SeverityWarning},
		{Rule: "c", Severity: enum.SeverityWarning},
	}}
	if result.ErrorCount() != 1 {
		t.Fatalf("ErrorCount() = %d, want 1", result.ErrorCount())
	}
	if result.WarningCount() != 2 {
		t.Fatalf("WarningCount() = %d, want 2", result.WarningCount())
	}
}

func loadFixtureCases(t *testing.T) []fixtureCase {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("fixtures", "cases.json"))
	if err != nil {
		t.Fatalf("read cases fixture: %v", err)
	}
	var cases []fixtureCase
	if err := sonic.Unmarshal(data, &cases); err != nil {
		t.Fatalf("unmarshal cases fixture: %v", err)
	}
	return cases
}

func writeModule(t *testing.T, root string) {
	t.Helper()
	content := "module github.com/hcd233/aris-mass\n\ngo 1.25.1\n\nrequire go.uber.org/zap v1.27.0\n"
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(content), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
}

func writeFixtureFile(t *testing.T, root string, file fixtureFile) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(file.Path))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir fixture dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(file.Content), 0o600); err != nil {
		t.Fatalf("write fixture file: %v", err)
	}
}

func hasDiagnostic(diagnostics []lintconv.Diagnostic, rule string, severity enum.Severity) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Rule == rule && diagnostic.Severity == severity {
			return true
		}
	}
	return false
}
