#!/bin/sh
# 使用隔离的 Git 索引运行真实 hook，避免读到未暂存的文档内容。
set -eu
repo=$PWD
root=$(mktemp -d)
trap 'cd "$repo" && rm -rf "$root"' EXIT
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
ln -s "$repo/script" "$root/script"
cd "$root"
git init -q
mkdir docs

check() {
    sh "$repo/.githooks/pre-commit" >hook.log 2>&1
}

reject() {
    if check || ! grep -Fq -- "$1" hook.log; then
        cat hook.log >&2
        echo "未按预期拦截 $1" >&2
        exit 1
    fi
    git rm -qf --cached -- "$1"
}

printf '%s\n' '![架构](old.gif)' >README.md
printf '%s\n' '<img src="https://example.org/arch">' >README.zh-CN.md
cat >docs/api.md <<'EXAMPLE'
```html
<img src="demo.png">
```
使用 `<img>` 标签。
EXAMPLE
git add README.md README.zh-CN.md docs/api.md
check

# 改后缀或伪装成 README 不能把图片二进制写入仓库。
printf 'GIF89a\001\000\001\000' >docs/README.md
git add docs/README.md
reject docs/README.md

# 即使工作区已删掉图片引用，也必须拦截暂存的版本。
for image in '![预览](https://example.org/preview)' '![图][ref]' '[预览](screen.png)' \
    'https://example.org/screen.webp?v=2' '<IMG src="screen.png">' '<svg></svg>' 'data:image/png;base64,AA=='; do
    printf '%s\n' "$image" >docs/plan.md
    git add docs/plan.md
    : >docs/plan.md
    reject docs/plan.md
done

for file in 'docs/示例 A.PnG' 'README.webp' 'assets.svg' 'preview.gif'; do
    : >"$file"
    git add -f -- "$file"
    reject "$file"
done
check
