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
mkdir -p cmd/lint internal/leaf internal/parent test/unit/other
printf 'module example.org/hook\n\ngo 1.25.1\n' >go.mod
printf 'package main\nfunc main() {}\n' >cmd/lint/main.go
printf 'package leaf\n\nconst Value = 1\n' >internal/leaf/value.go
printf 'package parent\nimport "example.org/hook/internal/leaf"\nconst Value = leaf.Value\n' >internal/parent/value.go
write_test() {
    mkdir -p "test/$1"
    cat >"test/$1/value_test.go" <<EOF
package $2
import ("testing"; "example.org/hook/internal/$3")
func TestValue(t *testing.T) { if $3.Value != 1 { t.Fatal("$1 regression") } }
EOF
}
write_test unit/direct direct leaf
write_test unit/transitive transitive_test parent
write_test unit/client/agent agent leaf
write_test e2e/agent_connection agentconnection leaf
printf 'package other\nimport "testing"\nfunc TestOther(t *testing.T) { t.Fatal("unrelated test ran") }\n' >test/unit/other/value_test.go
write_test e2e/read_cache readcache leaf
# 记录调用但始终交给真实 Go，检查性能包和普通测试不会抢占同一个执行窗口。
cat >record-go <<'EOF'
#!/bin/sh
if [ "$1" = test ]; then printf '%s\n' "$*" >>commands; fi
exec go "$@"
EOF
chmod +x record-go
export GO_BIN="$root/record-go"
git add internal/leaf/value.go
sh "$repo/.githooks/pre-commit" >hook.log 2>&1 || { cat hook.log >&2; exit 1; }
if ! awk 'NR == 1 && /test\/unit\/direct/ && /test\/unit\/transitive/ && !/test\/e2e\/read_cache/ { ordinary = 1 }
    NR == 2 && NF == 3 && $NF == "example.org/hook/test/unit/client/agent" { native = 1 }
    NR == 3 && NF == 3 && $NF == "example.org/hook/test/e2e/agent_connection" { browser = 1 }
    NR == 4 && NF == 3 && $NF == "example.org/hook/test/e2e/read_cache" { isolated = 1 }
    END { exit !(NR == 4 && ordinary && native && browser && isolated) }' commands; then
    cat commands >&2
    echo '原生进程、浏览器和读缓存性能包应在普通测试后分别执行' >&2
    exit 1
fi
# 普通批失败不能被随后成功的性能批覆盖；仅选择性能包时也必须传播失败。
if sh script/test-go.sh ./test/unit/other ./test/e2e/read_cache >batch.log 2>&1 ||
    ! grep -Fq 'unrelated test ran' batch.log || ! grep -Eq '^ok[[:space:]]+example.org/hook/test/e2e/read_cache' batch.log; then
    cat batch.log >&2
    exit 1
fi
printf 'package leaf\n\nconst Value = 2\n' >internal/leaf/value.go
if sh script/test-go.sh ./test/e2e/read_cache >batch.log 2>&1 || ! grep -Fq 'cache regression' batch.log; then
    cat batch.log >&2
    exit 1
fi
git add internal/leaf/value.go
if sh "$repo/.githooks/pre-commit" >hook.log 2>&1 ||
    ! grep -Fq 'direct regression' hook.log || ! grep -Fq 'transitive regression' hook.log ||
    ! grep -Fq 'cache regression' hook.log || grep -Fq 'unrelated test ran' hook.log; then
    cat hook.log >&2
    echo '提交钩子未准确执行测试文件中的直接或传递依赖' >&2
    exit 1
fi
