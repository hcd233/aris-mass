#!/bin/sh
# 在隔离的 Git 索引中运行真实 hook，个人目录里的内容不得被修改或暂存。
set -eu
repo=$PWD
root=$(mktemp -d)
trap 'cd "$repo" && rm -rf "$root"' EXIT
mkdir -p "$root/script" "$root/.githooks"
cp script/sync-skills-symlinks.sh script/check-images.py "$root/script/"
cp .githooks/pre-commit "$root/.githooks/"
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
cd "$root"
git init -q
dir=.qoder/skills
mkdir -p "$dir/local" .agents/skills/external/shared .agents/skills/internal/custom
ln -s ../../.agents/skills/internal/gone "$dir/gone"
touch "$dir/local/notes"
git add "$dir"
git -c user.name=test -c user.email=test@example.org commit -qm initial

echo changed > "$dir/local/notes"
ln -s local "$dir/custom"
ln -s local "$dir/my-link"
ln -s /missing-mount "$dir/offline"
ln -s notes "$dir/local/private"
touch .agents/skills/external/shared/SKILL.md
git add .agents
sh .githooks/pre-commit >/dev/null
[ -L "$dir/offline" ]
[ "$(readlink "$dir/custom")" = local ]
[ ! -L "$dir/gone" ]
[ "$(readlink "$dir/shared")" = ../../.agents/skills/external/shared ]
staged=$(git diff --cached --name-only -- "$dir")
[ "$staged" = "$dir/gone
$dir/shared" ]
# 重跑时保留已经暂存的修改，不收进个人文件。
sh .githooks/pre-commit >/dev/null
[ "$(git diff --cached --name-only -- "$dir")" = "$staged" ]
