#!/bin/sh
set -eu

SCRIPT_DIR=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH='' cd -- "$SCRIPT_DIR/.." && pwd)
cd "$REPO_ROOT"
SOURCE_DIR=.agents/skills
TARGET_DIRS=".claude/skills .codebuddy/skills .workbuddy/skills .zcode/skills .dsh/skills .qoder/skills"
stage=false
if [ "${1:-}" = --stage ]; then stage=true; fi
set --
RELATIVE_SOURCE_PREFIX="../../.agents/skills"

INFO="\033[34m[INFO]\033[0m"
WARN="\033[33m[WARN]\033[0m"
PASS="\033[32m[PASS]\033[0m"

if [ ! -d "$SOURCE_DIR" ]; then
    printf "%b .agents/skills not found — skipping skills symlink sync\n" "$INFO"
    exit 0
fi

synced=0
skipped=0
warned=0
cleaned=0

for target_dir in $TARGET_DIRS; do
    # 个人目录可能指向仓库外，不跟随目录软链。
    if [ -L "${target_dir%/*}" ] || [ -L "$target_dir" ]; then
        printf "%b skipping symlinked directory %s\n" "$WARN" "$target_dir"
        continue
    fi
    mkdir -p "$target_dir"

    # 只清理本脚本生成的同名失效链接。个人链接（包括挂载点暂不可用的）保持原样。
    for link_path in "$target_dir"/*; do
        [ -L "$link_path" ] && [ ! -e "$link_path" ] || continue
        name=${link_path##*/}
        case $(readlink "$link_path") in
            "$RELATIVE_SOURCE_PREFIX/internal/$name"|"$RELATIVE_SOURCE_PREFIX/external/$name") ;;
            *) continue ;;
        esac
        if "$stage" && git --literal-pathspecs ls-files --error-unmatch -- "$link_path" >/dev/null 2>&1; then
            git --literal-pathspecs diff --quiet -- "$link_path" || continue
            set -- "$@" "$link_path"
        fi
        rm "$link_path"
        printf "%b removed dangling symlink %s\n" "$INFO" "$link_path"
        cleaned=$((cleaned + 1))
    done

    for category in internal external; do
        for skill_path in "$SOURCE_DIR/$category"/*; do
            [ -d "$skill_path" ] || continue
            skill_name=${skill_path##*/}
            wanted_target="$RELATIVE_SOURCE_PREFIX/$category/$skill_name"
            link_path="$target_dir/$skill_name"
            if [ -L "$link_path" ] && [ "$(readlink "$link_path")" = "$wanted_target" ]; then
                skipped=$((skipped + 1))
                continue
            fi
            if [ -L "$link_path" ] || [ -e "$link_path" ]; then
                printf "%b %s already exists — keeping it unchanged\n" "$WARN" "$link_path"
                warned=$((warned + 1))
                continue
            fi
            ln -s "$wanted_target" "$link_path"
            if "$stage"; then set -- "$@" "$link_path"; fi
            printf "%b linked %s -> %s\n" "$INFO" "$link_path" "$wanted_target"
            synced=$((synced + 1))
        done
    done
done

# 按实际变更的路径一次性暂存，避免扫入个人文件或嵌套软链。
if [ "$#" -gt 0 ]; then git --literal-pathspecs add -- "$@"; fi

printf "%b skills symlink sync complete: linked=%s skipped=%s warnings=%s cleaned=%s\n" "$PASS" "$synced" "$skipped" "$warned" "$cleaned"
