# Makefile for aris-mass

APP_NAME   := aris-mass
SERVER_MAIN := ./cmd/server
CLIENT_MAIN := ./cmd/client
CLIENT_OUTPUT_DIR := build/client
OUTPUT     := $(APP_NAME)

# 并行编译：默认使用全部 CPU 核心
GOMAXPROCS ?= $(shell nproc 2>/dev/null || sysctl -n hw.ncpu 2>/dev/null || echo 4)

# 编译优化参数
# -s: 去除符号表  -w: 去除 DWARF 调试信息
LDFLAGS    := -s -w
# 客户端版本号：release 构建传 tag（如 VERSION=v0.2.0 make build-client-all），本地默认 dev
VERSION    ?= dev
# VERSION 字符白名单（字母数字 . _ -）：GITHUB_REF_NAME 等外部输入直拼进 -ldflags 与 recipe
# shell，含引号/分号/$ 即可注入构建命令。校验取 $(value VERSION) 原文（值内 $(...) 不会被
# make 展开）做单引号转义后交 shell 数白名单外字符（命令行 / env / makefile 三种来源全覆盖），
# 出现白名单外字符即报错退出，先于 CLIENT_LDFLAGS 的展开。
version_invalid := $(shell printf '%s' '$(subst ','\'',$(value VERSION))' | tr -d 'A-Za-z0-9._-' | wc -c | tr -d '[:space:]')
ifneq ($(version_invalid),0)
$(error VERSION contains illegal characters; only letters, digits, '.', '_' and '-' are allowed)
endif
CLIENT_LDFLAGS := $(LDFLAGS) -X main.version=$(VERSION)
# -trimpath: 去除编译路径信息（减小体积 + 安全）
BUILD_FLAGS := -trimpath -p $(GOMAXPROCS)

# golangci-lint release tag (https://github.com/golangci/golangci-lint/releases)
GOLANGCI_LINT_VERSION ?= v2.12.2
GOLANGCI_LINT         := $(shell which golangci-lint 2>/dev/null || echo $(HOME)/go/bin/golangci-lint)

.PHONY: build build-server build-client build-client-all build-upx build-dev build-debug clean test test-cover lint lint-conv lint-static web-lint web-format web-format-check fgprof web-build web-clean help

## build: 生产构建（strip 符号，含前端和四平台客户端）
build: build-server build-client-all

## build-server: 生产构建服务端（strip 符号，含前端）
build-server: web-build
	CGO_ENABLED=0 go build \
		$(BUILD_FLAGS) \
		-ldflags="$(LDFLAGS)" \
		-o $(OUTPUT) $(SERVER_MAIN)
	@echo "Built $(OUTPUT) ($$(du -h $(OUTPUT) | cut -f1))"

## build-client: 构建当前平台的客户端
build-client:
	CGO_ENABLED=0 go build \
		$(BUILD_FLAGS) \
		-ldflags="$(CLIENT_LDFLAGS)" \
		-o aris $(CLIENT_MAIN)
	@echo "Built aris ($$(du -h aris | cut -f1))"

## build-client-all: 交叉编译四个平台的客户端
build-client-all:
	@mkdir -p $(CLIENT_OUTPUT_DIR)
	@for pair in \
		darwin-amd64:darwin/amd64 \
		darwin-arm64:darwin/arm64 \
		linux-amd64:linux/amd64 \
		linux-arm64:linux/arm64; do \
		name=$${pair%%:*}; \
		target=$${pair##*:}; \
		os=$${target%%/*}; \
		arch=$${target##*/}; \
		echo "Building aris-$$name..."; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build \
			$(BUILD_FLAGS) \
			-ldflags="$(CLIENT_LDFLAGS)" \
			-o $(CLIENT_OUTPUT_DIR)/aris-$$name $(CLIENT_MAIN) || exit 1; \
	done
	@echo "Built 4 client binaries in $(CLIENT_OUTPUT_DIR)/"

## build-upx: 极致压缩构建（strip + UPX，体积最小，需安装 upx）
build-upx: build
	upx --best --lzma $(OUTPUT)
	@echo "Compressed $(OUTPUT) ($$(du -h $(OUTPUT) | cut -f1))"

## build-dev: 开发构建（保留调试信息，最快编译速度）
build-dev:
	go build -p $(GOMAXPROCS) \
		-o $(OUTPUT) $(SERVER_MAIN)
	@echo "Built $(OUTPUT) ($$(du -h $(OUTPUT) | cut -f1))"

## build-debug: 带完整调试信息的构建（用于 dlv 调试）
build-debug:
	go build -p $(GOMAXPROCS) \
		-gcflags="all=-N -l" \
		-o $(OUTPUT) $(SERVER_MAIN)
	@echo "Built $(OUTPUT) ($$(du -h $(OUTPUT) | cut -f1))"

## warm-cache: 预热编译缓存（CI 首次运行后可加速后续编译）
warm-cache:
	CGO_ENABLED=0 go build $(BUILD_FLAGS) -ldflags="$(LDFLAGS)" -o /dev/null $(SERVER_MAIN)
	@echo "Build cache warmed"

## clean: 清理构建产物
clean:
	rm -f $(OUTPUT) aris
	rm -rf $(CLIENT_OUTPUT_DIR)

## web-lint: 前端门禁（ESLint + Prettier + tsc + vitest，与 CI lint.yml web-lint job 一致）
web-lint:
	cd web && npm run lint && npm run format:check && npm run typecheck && npm test

## web-format: 前端格式化（Prettier 写入）
web-format:
	cd web && npm run format

## web-format-check: 前端格式检查（CI 用）
web-format-check:
	cd web && npm run format:check

## web-build: 构建前端静态文件（gzip 预压缩，服务端 embed 直发压缩内容）
web-build:
	@if [ ! -d web ]; then echo "WARNING: web/ directory not found, skipping frontend build"; exit 0; fi
	cd web && npm ci && npm run build
	rm -rf internal/web/dist
	cp -r web/out internal/web/dist
	find internal/web/dist -type f ! -name '.gitkeep' -exec gzip -9 {} +

## web-clean: 清理前端构建产物
web-clean:
	rm -rf internal/web/dist web/.next web/out

## clean-all: 清理构建产物和编译缓存
clean-all: clean
	go clean -cache

## test: 运行全量测试
GO_PACKAGES := ./cmd/... ./internal/... ./test/...

test:
	sh script/test-go.sh $(GO_PACKAGES)

## test-cover: 统计生产包覆盖率；可用 test-cover-unit / test-cover-e2e 分开生成报告
.PHONY: test-cover-unit test-cover-e2e
test-cover: COVER_TESTS := ./test/unit/... ./test/e2e/...
test-cover-unit: COVER_TESTS := ./test/unit/...
test-cover-e2e: COVER_TESTS := ./test/e2e/...
test-cover test-cover-unit test-cover-e2e: REPORT = $(@:test-cover%=coverage%)
test-cover test-cover-unit test-cover-e2e:
	go test -count=1 -coverpkg=./cmd/...,./internal/... -coverprofile=$(REPORT).out ./cmd/... ./internal/... $(COVER_TESTS)
	go tool cover -html=$(REPORT).out -o $(REPORT).html
	@echo "Coverage report: $(REPORT).html"

## lint: 运行全部 lint（conv + static 并发执行，底层使用 go run ./cmd/lint）
lint: check-go-packages
	@go run ./cmd/lint $(GO_PACKAGES)

.PHONY: check-go-packages
# 新增自有 Go 根目录时显式报错，避免漏检或把 node_modules 纳入扫描。
check-go-packages:
	@outside=$$(git ls-files -- '*.go' $(foreach root,$(patsubst ./%/...,%, $(GO_PACKAGES)),':!$(root)/**')) && \
		test -z "$$outside" || { echo "Go 文件不在 GO_PACKAGES 范围内 $$outside"; exit 1; }

.PHONY: lint-infra
## lint-infra: 检查自有脚本、Docker 和 Kubernetes 配置（不连接集群）
lint-infra:
	@bash script/lint-infra.sh

## lint-conv: 扫描项目自定义编码规范
lint-conv: check-go-packages
	@go run ./cmd/lint conv $(GO_PACKAGES)

## lint-static: run golangci-lint（内置 govet/staticcheck linter，与 CI 覆盖一致）
lint-static: check-go-packages
	@go run ./cmd/lint static $(GO_PACKAGES)

## fgprof: 从远程服务拉取 fgprof profile 并打开 Web 可视化（火焰图+调用图）
fgprof:
	@read -p "Enter fgprof endpoint URL (e.g., http://localhost:8080): " URL; \
	if [ -z "$$URL" ]; then \
		echo "URL is required"; \
		exit 1; \
	fi; \
	echo "Fetching fgprof profile from $$URL/debug/fgprof?seconds=30..."; \
	go tool pprof -http=:8081 "$$URL/debug/fgprof?seconds=30"

## help: 显示帮助
help:
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/## //' | column -t -s ':'
