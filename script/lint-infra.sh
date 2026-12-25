#!/usr/bin/env bash
# 只校验仓库自有脚本和声明式配置；不执行部署脚本，不需要 Docker daemon 或 kubeconfig。
set -euo pipefail
cd "$(dirname "$0")/.."

# Git 忽略本地生成的 hook；使用 NUL 分隔以支持带空格的路径。
git ls-files -co --exclude-standard -z -- 'script/*.sh' '.githooks/*' | xargs -0 shellcheck
sh script/test-sync-skills-symlinks.sh
sh script/test-image-policy.sh
sh script/test-go-hook.sh
ruff check --no-cache script/
hadolint docker/dockerfile

# 在独立的项目目录解析 Compose，不读取开发机的 .env 或生产环境文件。
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
mkdir -p "$tmp/docker" "$tmp/env" "$tmp/home"
for template in env/*.env.template; do
    name=${template##*/}
    cp "$template" "$tmp/env/${name%.template}"
done
cp "$tmp/env/api.env" "$tmp/env/api-dev.env"
if command -v docker-compose >/dev/null; then
    compose=(docker-compose)
else
    compose=(docker compose)
fi
shopt -s nullglob
files=(docker/*compose*.yml docker/*compose*.yaml)
if (( ${#files[@]} == 0 )); then echo '未发现 Compose 配置' >&2; exit 1; fi
for file in "${files[@]}"; do
    echo "Compose: $file"
    cp "$file" "$tmp/$file"
    env -i PATH="$PATH" HOME="$tmp/home" IMAGE_TAG=lint \
        "${compose[@]}" --env-file /dev/null -p infra-lint -f "$tmp/$file" config --quiet
done

# 直接验证渲染流，不落盘或输出 YAML。image 的 PLACEHOLDER 本身是合法 tag。
# 固定上游 schema 修订；只会下载公开 JSON Schema，不发送资源、不连接集群。
schemas=https://raw.githubusercontent.com/yannh/kubernetes-json-schema/e62c03bd5a52fd34ff6ac28d083e2a300e0ae7c1
kustomize build k8s | kubeconform -strict -summary -kubernetes-version 1.33.0 \
    -schema-location "$schemas/{{.NormalizedKubernetesVersion}}-standalone{{.StrictSuffix}}/{{.ResourceKind}}{{.KindSuffix}}.json"
