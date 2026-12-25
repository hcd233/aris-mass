#!/bin/sh
# 跨包并行会干扰原生子进程、浏览器的固定时限及缓存延迟对照。三者分别运行，
# 不改变包内并发度、采样数、断言或超时。任一批失败均使整个入口失败。
set -eu
go_bin=${GO_BIN:-go}
packages=$("$go_bin" list "$@")
[ -n "$packages" ] || { echo '没有匹配的 Go 包' >&2; exit 1; }
native=''
browser=''
cache=''
set --
while IFS= read -r pkg; do
    case "$pkg" in
        */test/unit/client/agent) native=$pkg ;;
        */test/e2e/agent_connection) browser=$pkg ;;
        */test/e2e/read_cache) cache=$pkg ;;
        *) set -- "$@" "$pkg" ;;
    esac
done <<EOF
$packages
EOF

status=0
if [ "$#" -gt 0 ]; then
    "$go_bin" test -count=1 "$@" || status=$?
fi
for pkg in "$native" "$browser" "$cache"; do
    [ -n "$pkg" ] || continue
    "$go_bin" test -count=1 "$pkg" || status=$?
done
exit "$status"
