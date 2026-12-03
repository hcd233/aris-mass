# 仓库与 CI

> **使用场景**：涉及仓库管理、CI workflow、K8s 部署、周期性技术债清理时加载。

## CI 与仓库

- `.github/workflows/lint.yml`：PR 到 `master` 不按路径过滤，保留 `go-lint`、`web-lint` 两个 required check。Go 除 golangci-lint 外还运行 `make lint-conv` 全仓项目规范、Go 单测和指定自装配 E2E；基础设施门禁运行 `make lint-infra`，不依赖开发机 hook。Web 运行 ESLint、Prettier、类型检查和 Vitest。
- `.github/workflows/build-and-publish.yml`：构建前复用同一份 lint 工作流，检查未通过不会推镜像、预拉或发布。镜像按 digest 部署；只在 `master` 的 push 或手动触发时部署。生产脚本使用本轮检查过的提交，只跳过已被生产检出版本超越的旧提交，远端只追加文档不会漏发应用版本。PR 不构建镜像。
- 影响构建的 path filter 包含 `internal/**`、`docker/**`、`cmd/**`、`web/**`、`k8s/**`、`script/**`、workflow 自身、`go.mod`、`go.sum`。
- 本地 hook 可通过 `bash .githooks/setup.sh` 安装；除非用户明确要求，不要绕过 hook。
- pre-commit 的 ESLint 检查暂存脚本。部分暂存的文件通过 stdin 读取 Git index 中的内容并保留文件名，应用相同 ESLint 规则。
- `.githooks/pre-commit` 走「按需 + 范围收敛」以把典型提交压到 1s 内：软链同步只在提交涉及 `.agents/skills/**`、`script/sync-*`、`AGENTS.md` 时执行；`go mod tidy` 只在 `go.mod`/`go.sum` 变更时执行；gofmt/prettier 只处理暂存文件；`go run ./cmd/lint` 与 `go test -count=1` 并发，lint 只跑暂存 `.go` 文件所在包，test 额外带上 `test/**` 下依赖这些包的测试包（仓库测试集中在 `test/`，只按变更目录跑会一个用例都不跑）。全量 lint/测试由 CI 兜底。独立 `go vet` 已移除——`golangci-lint` 内置 govet，见 `internal/tool/lintstatic`。
- `AGENTS.md`、`CLAUDE.md`、`CODEBUDDY.md` 是项目级持久规范，修改其中一个时保持同步。
- 编写文档必须使用中文

## K8s 部署

- Deployment：`k8s/deployment.yaml`，副本数 2，`maxUnavailable: 0` 蓝绿更新。
- 优雅关闭：`terminationGracePeriodSeconds: 660`（11 分钟），`preStop: sleep 10` 等待 `/ready` 探针失效；应用内部 8 步关闭（`cmd/server/server.go`），超时后强制退出。
- 存活探针：`GET /health`（15s 初始延迟，20s 间隔，失败 3 次重启）。
- 就绪探针：`GET /ready`（5s 初始延迟，10s 间隔，失败 6 次下线），draining 期间返回 503。

## 周期性技术债清理

- **全仓库过度工程扫描**：使用 `ponytail-audit` 扫描整个代码库，按"能删多少行"排名输出一次性报告。标签：`delete`（死代码）、`stdlib`（标准库已有）、`native`（平台原生已有）、`yagni`（单实现抽象）、`shrink`（同等逻辑更少行）。只列不改。适用于定期清理技术债，非日常开发流程。
- **ponytail 债务台账**：使用 `ponytail-debt` 收集代码库中所有 `// ponytail:` 注释形成债务台账，每条列出简化内容、上限和升级触发条件。标记无升级路径的 shortcut 为 `no-trigger`（容易静默腐烂的项）。适用于定期审查刻意延迟的 shortcut。
