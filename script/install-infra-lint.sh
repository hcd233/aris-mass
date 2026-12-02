#!/usr/bin/env bash
# Ubuntu x86_64 CI：bash script/install-infra-lint.sh "$RUNNER_TEMP/infra-bin"
# 仅安装到指定目录；调用方将其加入 PATH 后运行 script/lint-infra.sh。
set -euo pipefail
bin=${1:?用法: install-infra-lint.sh /absolute/path/to/bin}
if [[ $bin != /* || $(uname -s)/$(uname -m) != Linux/x86_64 ]]; then
    echo '需要 Linux x86_64 和绝对安装路径' >&2
    exit 2
fi
mkdir -p "$bin"
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
cd "$tmp"

download() {
    local url=$1 sha=$2 file=${1##*/}
    curl --fail --silent --show-error --location --retry 3 "https://github.com/$url" --output "$file"
    printf '%s  %s\n' "$sha" "$file" | sha256sum -c -
}

download 'koalaman/shellcheck/releases/download/v0.11.0/shellcheck-v0.11.0.linux.x86_64.tar.xz' \
    8c3be12b05d5c177a04c29e3c78ce89ac86f1595681cab149b65b97c4e227198
tar -xf shellcheck-v0.11.0.linux.x86_64.tar.xz shellcheck-v0.11.0/shellcheck
install -m 0755 shellcheck-v0.11.0/shellcheck "$bin/shellcheck"

download 'astral-sh/ruff/releases/download/0.11.5/ruff-x86_64-unknown-linux-gnu.tar.gz' \
    291972831e6dc576caaa393ed4a8ed0c4d82e0ff4ea08d4e849d6e5ac840a833
tar -xf ruff-x86_64-unknown-linux-gnu.tar.gz ruff-x86_64-unknown-linux-gnu/ruff
install -m 0755 ruff-x86_64-unknown-linux-gnu/ruff "$bin/ruff"

download 'hadolint/hadolint/releases/download/v2.14.0/hadolint-linux-x86_64' \
    6bf226944684f56c84dd014e8b979d27425c0148f61b3bd99bcc6f39e9dc5a47
install -m 0755 hadolint-linux-x86_64 "$bin/hadolint"

download 'docker/compose/releases/download/v2.39.4/docker-compose-linux-x86_64' \
    7af95166a730b87e172d4fc9aefea8725d3c6c7327d59149267b452114ddb7d4
install -m 0755 docker-compose-linux-x86_64 "$bin/docker-compose"

download 'kubernetes-sigs/kustomize/releases/download/kustomize%2Fv5.7.1/kustomize_v5.7.1_linux_amd64.tar.gz' \
    ea375e7372f9aa029129d4b2d16c66b7750b7f1213c4f66f910d981c895818d8
tar -xf kustomize_v5.7.1_linux_amd64.tar.gz kustomize
install -m 0755 kustomize "$bin/kustomize"

download 'yannh/kubeconform/releases/download/v0.7.0/kubeconform-linux-amd64.tar.gz' \
    c31518ddd122663b3f3aa874cfe8178cb0988de944f29c74a0b9260920d115d3
tar -xf kubeconform-linux-amd64.tar.gz kubeconform
install -m 0755 kubeconform "$bin/kubeconform"
