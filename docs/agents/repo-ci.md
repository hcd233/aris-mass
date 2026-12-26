# 仓库与 CI

> **使用场景**：涉及仓库管理、CI workflow、K8s 部署、周期性技术债清理时加载。

## CI 与仓库

- `.github/workflows/lint.yml`：PR 到 `master` 不按路径过滤，保留 `go-lint`、`web-lint` 两个 required check。Go 除 golangci-lint 外还运行 `make lint-conv` 全仓项目规范、Go 单测和指定自装配 E2E；Harness 聚合使用独立的 PostgreSQL 18 服务和事务临时表，缓存成本聚合使用 SQLite，两个测试必须实际执行并通过；基础设施门禁运行 `make lint-infra`，不依赖开发机 hook。Web 运行 ESLint、Prettier、类型检查和 Vitest。
- `.github/workflows/build-and-publish.yml`：构建前复用同一份 lint 工作流，检查未通过不会推镜像、预拉或发布。镜像按 digest 部署；只在 `master` 的 push 或手动触发时部署。生产脚本使用本轮检查过的提交，只跳过已被生产检出版本超越的旧提交，远端只追加文档不会漏发应用版本。PR 不构建镜像。
- 影响构建的 path filter 包含 `internal/**`、`docker/**`、`cmd/**`、`web/**`、`k8s/**`、`script/**`、workflow 自身、`go.mod`、`go.sum`。
- 本地 hook 可通过 `bash .githooks/setup.sh` 安装；除非用户明确要求，不要绕过 hook。
- pre-commit 的 ESLint 检查暂存脚本。部分暂存的文件通过 stdin 读取 Git index 中的内容并保留文件名，应用相同 ESLint 规则。
- `.githooks/pre-commit` 走「按需 + 范围收敛」以把典型提交压到 1s 内：软链同步只在提交涉及 `.agents/skills/**`、`script/sync-*`、`AGENTS.md` 时执行；`go mod tidy` 只在 `go.mod`/`go.sum` 变更时执行；gofmt/prettier 只处理暂存文件；`go run ./cmd/lint` 与 `go test -count=1` 并发，lint 只跑暂存 `.go` 文件所在包，test 额外带上 `test/**` 下依赖这些包的测试包（仓库测试集中在 `test/`，只按变更目录跑会一个用例都不跑）。全量 lint/测试由 CI 兜底。独立 `go vet` 已移除——`golangci-lint` 内置 govet，见 `internal/tool/lintstatic`。
- `AGENTS.md`、`CLAUDE.md`、`CODEBUDDY.md` 是项目级持久规范，修改其中一个时保持同步。
- 编写文档必须使用中文

## 图片规则

- 仅 README（如 `README.md`、`README.zh-CN.md`）可引用已有图片或外部图片。其他文档不得嵌入或链接图片，包括截图、动图、远程图片、内联 SVG 和 Base64 图片。请用文字、表格或指向说明章节的链接代替。
- 禁止向 Git 新增、修改或重命名图片文件，包括 README 使用的图片和 Git LFS 管理的图片。可以删除已有图片，删除时同步清理引用。验证截图只保留在本地，不要强制添加到暂存区。
- 本地 pre-commit 用 `python3 script/check-images.py` 检查暂存内容；PR 的 `go-lint` 按目标分支检查整个合并差异。回归用例：`sh script/test-image-policy.sh`。

## K8s 部署

- Deployment：`k8s/deployment.yaml`，副本数 2，`maxUnavailable: 0` 蓝绿更新。
- 下线预算：Pod 总宽限期 `terminationGracePeriodSeconds: 480`。删除 Pod 后先执行 10s preStop，为 Service 端点摘除传播留时间；应用在之后收到 SIGTERM 才标记 draining，不是 preStop 改变了 readiness。
- Fx `StopTimeout` 为 450s（`internal/bootstrap/container.go`）。下线顺序与 `internal/bootstrap/lifecycle.go` 一致：拒流 → cron 30s → 在途请求 300s + 30s → HTTP 30s → 池 45s，剩余 15s 给其余清理；Pod 另留 20s 供进程退出。各阶段取自己的上限和 Fx 剩余时间的较小者，父期限到期不再等待。
- 存活探针：`GET /health`（15s 初始延迟，20s 间隔，失败 3 次重启）。
- 就绪探针：`GET /ready`（无初始延迟，2s 间隔，失败 30 次判为未就绪）。应用开始 draining 即返回 503，不依赖探针先观察到状态变化。

## 周期性技术债清理

- **全仓库过度工程扫描**：使用 `ponytail-audit` 扫描整个代码库，按"能删多少行"排名输出一次性报告。标签：`delete`（死代码）、`stdlib`（标准库已有）、`native`（平台原生已有）、`yagni`（单实现抽象）、`shrink`（同等逻辑更少行）。只列不改。适用于定期清理技术债，非日常开发流程。
- **ponytail 债务台账**：使用 `ponytail-debt` 收集代码库中所有 `// ponytail:` 注释形成债务台账，每条列出简化内容、上限和升级触发条件。标记无升级路径的 shortcut 为 `no-trigger`（容易静默腐烂的项）。适用于定期审查刻意延迟的 shortcut。
