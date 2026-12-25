#!/bin/sh
# 在独立 Git 索引中，只暂存业务代码；检查 package foo 和 foo_test 的测试专属依赖。
set -eu
repo=$PWD
root=$(mktemp -d)
trap 'cd "$repo" && rm -rf "$root"' EXIT
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
ln -s "$repo/script" "$root/script"
cd "$root"
git init -q
mkdir -p cmd/lint internal/leaf internal/parent test/unit/direct test/unit/transitive test/unit/other
printf 'module example.org/hook\n\ngo 1.25.1\n' >go.mod
printf 'package main\nfunc main() {}\n' >cmd/lint/main.go
printf 'package leaf\n\nconst Value = 1\n' >internal/leaf/value.go
printf 'package parent\nimport "example.org/hook/internal/leaf"\nconst Value = leaf.Value\n' >internal/parent/value.go
write_test() {
    cat >"test/unit/$1/value_test.go" <<EOF
package $2
import ("testing"; "example.org/hook/internal/$3")
func TestValue(t *testing.T) { if $3.Value != 1 { t.Fatal("$1 regression") } }
EOF
}
write_test direct direct leaf
write_test transitive transitive_test parent
printf 'package other\nimport "testing"\nfunc TestOther(t *testing.T) { t.Fatal("unrelated test ran") }\n' >test/unit/other/value_test.go
git add internal/leaf/value.go
sh "$repo/.githooks/pre-commit" >hook.log 2>&1 || { cat hook.log >&2; exit 1; }
printf 'package leaf\n\nconst Value = 2\n' >internal/leaf/value.go
git add internal/leaf/value.go
if sh "$repo/.githooks/pre-commit" >hook.log 2>&1 ||
    ! grep -Fq 'direct regression' hook.log || ! grep -Fq 'transitive regression' hook.log ||
    grep -Fq 'unrelated test ran' hook.log; then
    cat hook.log >&2
    echo '提交钩子未准确执行测试文件中的直接或传递依赖' >&2
    exit 1
fi
