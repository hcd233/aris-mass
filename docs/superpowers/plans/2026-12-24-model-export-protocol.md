# aris model export 协议选择与行内向导实施计划

> **执行者**：按任务使用 `subagent-driven-development` 或 `executing-plans`。`- [x]` 仅在对应检查通过后勾选。

**目标**：导出时按连接选择协议，重导出默认保留，切换或删除前确认；用键盘可回退的行内向导替换连续表单。

**架构**：`internal/client/model` 先只读识别配置，按目标生成差异，确认后才进入 `ui.RunCommit`。同一份连接事实驱动预览和写入，不从显示文案反推协议。Bubble Tea 管理键盘与视口，Lip Gloss 复用现有语义色，配置写入器不读终端。

**技术栈**：Go 1.25.1，Bubble Tea v1.3.10、Lip Gloss v1.1.0、Sonic、现有 YAML 与原子文件工具。只在测试中用 Python 标准库 `pty` 驱动真实 CLI，运行时不增加依赖。

**设计**：[已确认的产品规则与工程边界](../specs/2026-12-24-model-export-protocol-design.md)。

## 全局约束

- 在 `.worktrees/model-export-protocol-2026-12-24` 内按仓库工作流开发。编辑 Go 前加载规定的 Go 技能并完整执行 `use-modern-go list`。跨文件符号调整用 Serena。未获授权不提交、推送或部署。
- 不新增命令、参数、网关 API、持久化偏好或逐模型协议选择。保留 `Targets()` 顺序、`ConfigPaths`、`Target.Write` 调用兼容、原模型元数据和各自合并约定。
- 单测只放 `test/unit/client/`，E2E 在 `test/e2e/clientcmd/`，样例进入对应 `fixtures/`。使用标准库 testing，不靠 sleep。任何验证均不读写真实用户配置，不回显凭据或整份文件。

## 审查重点

1. 旧版键、缺省字段与未知显式协议不等价；后者拒写而非回退 Chat（任务 1）。
2. 相同地址下有多个 provider，或两份 Qoder 配置协议不同，默认不能替另一条连接做决定（任务 2）。
3. DSH 移除未选项、备份已有内容和预检后文件改变，不能导致未确认的覆盖（任务 3）。
4. 搜索过滤、无结果、缩小窗口、长中英文别名和终端控制字符不使焦点错位或改变选中集合（任务 4）。
5. 确认页直接回车、返回或 Ctrl+C 均不得留下文件；真实按键路径不能被直接调用写入器的测试替代（任务 5）。

### Task 1: 只读识别与连接差异

**文件**：新增 `internal/client/model/protocol.go`、`test/unit/client/model/protocol_test.go`；修改 `internal/client/model/{target,consts}.go`。

**接口**：`InspectTarget(target Target, home, host string) ([]Connection, error)`，按路径返回脱敏视图：路径、连接 ID、当前协议、可选协议、原模型别名及必要的冲突说明。内部保留文件存在性与内容指纹，不公开密钥。每条连接的 `Changes(selected []api.ClientModel, requested string)` 返回实际协议、受影响和删除清单、是否需要确认；空请求表示各自沿用或新建默认。

- [x] 写 `TestInspectTarget`、`TestProtocolChanges`：新建 Chat、既有 Responses、两种固定协议、旧键迁移、未知值、手写模型级 api/baseUrl 及同协议零变更。断言不创建文件或 `.bak`。
- [x] 运行 `go test -count=1 -run 'TestInspectTarget|TestProtocolChanges' ./test/unit/client/model`，确认缺少实现导致失败。
- [x] 建立协议值与最终请求路径映射，复用 `constant.OpenAIProxyPrefix` 和 Anthropic 分区常量。仅对当前目标只读解析；未知、冲突及不安全配置给出可恢复错误。按别名去重、稳定排序；DSH 未选项只列入移除，不重复计入受影响模型。
- [x] 重跑上述测试到通过。校对所有七个目标的默认值与选择范围。

### Task 2: 协议与写入器一致

**文件**：修改 `internal/client/model/{provider_targets,dsh_target,qoder_target,minimax_code_target,protocol,consts}.go`；扩展 `test/unit/client/model/{targets,dsh,qoder,minimax_code,reasoning_effort}_test.go` 与 `fixtures/`。

**接口**：各可选目标提供内部 `prepare`：输入已解析连接、已选模型、实际协议、网关及凭据，返回待写文件集合 `[]pendingFile`（路径与私有内容），不修改磁盘。沿用原 `Write` 作为无显式协议的兼容入口。固定协议目标仍用原设置语义。

- [x] 补 `TestProtocolRoundTrip`：对每个已证实目标×协议做新建、重新解析、追加模型及切换，按真实字段断言适配器、认证方式、最终请求路径、只有一个原连接、其他模型与手写字段不变。另测 Qoder 同址多候选/双路径差异和 MiniMax 非 Aris Responses 隔离。
- [x] 运行 `go test -count=1 -run 'ProtocolRoundTrip|Qoder|MiniMaxCode|DSH|OpenCode|PiWrite' ./test/unit/client/model`，确认新例在旧映射下失败。
- [x] 实现 Pi、DSH、MiniMax Code 的三协议映射。Messages 按客户端追加 `/v1/messages` 的规则使用 `/api/anthropic`；OpenAI 两协议共用 `/api/openai/v1`。保留 YAML 安全校验、手写名称、推理档位和 DSH 引用凭据。MiniMax 仅原本可管理的唯一匹配可默认沿用；手工 ID 切换后无法安全自动识别时要求用户显式点选该连接，不修改无关 provider。
- [x] OpenCode 按现有代际解析 `npm` 或 `package`，分别用脱敏样例核实 SDK 默认调用路径和鉴权；新文件保持与当前导出格式兼容。不因换协议误留旧鉴权头。Qoder 以已有 Chat 契约作对照，验证 Responses、Messages 的实际保存样例后再纳入选项，不用 UI 名称推导枚举。缺少可信格式时保留明确缺口，不能将此项标记完成。
- [x] Qoder 以路径、ID 和网关联合定位，全部路径先检查。协议不同时默认 `Keep each connection`；显式统一才逐文件列出差异。重新执行上述测试并运行 `go test -count=1 ./test/unit/client/model`。

### Task 3: 提交及备份边界

**文件**：修改 `internal/client/model/{target,export,dsh_target,text_targets}.go`，新增 `internal/client/model/commit.go`、`test/unit/client/model/commit_test.go`。

**接口**：`commitFiles(files []pendingFile) error` 消费任务 2 的结果；只在确认后调用，沿用 `atomicfile.Write`。固定协议目标同样不得在预检阶段写盘。

- [x] 补 `TestExportPreflight`、`TestBackupFailure`：第二路径无效时第一份不改、DSH 补丁损坏时不更新凭据、预览后内容变化时停止、失败保留原备份，成功只有既有文件产生 `.bak`。断言字节、文件存在性和 `0600` 权限。
- [x] 运行 `go test -count=1 -run 'ExportPreflight|BackupFailure' ./test/unit/client/model` 确认失败。
- [x] 在所有文件准备完成后复核文件快照，变更则拒写。逐个原子替换，对单文件失败恢复旧备份并明确失败路径；若前序已成功，在错误中列出已写路径，不虚报批量原子性。成功摘要使用真实备份列表。
- [x] 重跑聚焦测试并回归 `go test -count=1 ./test/unit/client/...`。

### Task 4: 键盘状态与行内布局

**文件**：新增 `internal/client/model/{wizard,view}.go`、`test/unit/client/model/wizard_test.go`；按需修改 `internal/client/ui/{components,theme}.go` 和 `internal/client/model/consts.go`，不改变其他命令的外观。

**接口**：`NewWizard(home, host string, models []api.ClientModel) *Wizard`，实现 `tea.Model`；只保存无凭据的选择状态。按键驱动 `Models → Harness → [连接消歧] → [Protocol] → [Review]`。终态区分取消与获准写入。

- [x] `TestWizardKeys`、`TestWizardView` 用 `tea.KeyMsg` 和 `tea.WindowSizeMsg` 验证未选不可继续、搜索真实名、过滤保留勾选、Esc、固定协议跳步、当前标记不随光标变化、Enter 默认拒绝、单键 y/Y 批准、粘贴不能确认。覆盖窄屏、长别名、无色与无结果。
- [x] 执行 `go test -count=1 -run TestWizard ./test/unit/client/model` 确认失败。
- [x] 实现状态转移和滚动窗口。复用语义色和终端显示宽度，焦点详情仅一行，底部按键提示始终可见。风险页列出差异和其他模型，返回后保留选择。空结果与已选数独立处理，且以服务端原顺序输出选择。
- [x] 重跑 `TestWizard`；用 `NO_COLOR=1` 再跑一遍，断言状态仍可辨认。

### Task 5: 真正接入命令并验收

**文件**：修改 `internal/client/model/export.go`、`CONTEXT.md` 的 `ClientConfigExport`；新增 `test/e2e/clientcmd/model_export_test.go` 与 `test/e2e/clientcmd/fixtures/export_pty.py`。

**接口**：保持 `RunExport(ctx context.Context, opts ExportOptions) error`；读取凭据、拉取模型、执行行内向导，只有明确完成才经 `ui.RunCommit` 提交。

- [x] 补 `TestInteractiveModelExport`：复用 `buildClient` 和本地 `httptest`，独立 HOME、`MINIMAX_DATA_DIR`、`MAVIS_DATA_DIR`，设置 `ARIS_NO_UPDATE_CHECK=1`。用伪终端按提示同步输入，超时有界，断言搜索、沿用、切换、拒绝、取消、摘要及无敏感回显。
- [x] 运行 `go test -count=1 -run TestInteractiveModelExport ./test/e2e/clientcmd`，确认旧命令不满足交互测试。
- [x] 接入向导，去掉旧表单的重复输出，保留终端解析、拉取错误与不可取消的提交边界。同步词汇表中协议与风险语义。
- [x] 运行上述 E2E、`go test -count=1 ./test/unit/client/... ./test/e2e/clientcmd`、`go build -o /dev/null ./cmd/client`、`make lint`、`git diff --check`。按仓库要求处理 Go embed 占位，只在工作树内操作。区分基线、文件契约测试、实际客户端加载三种证据；明确报告任何未验证项。
- [x] 对最终差异执行仓库要求的评审。每项都在工作树内保留可审查改动；提交、发布和合并由用户另行授权。

## 执行记录

独立审查后补充了 `test/unit/client/model/export_review_test.go`、`test/unit/client/model/protocol_write_test.go` 和 `test/e2e/clientcmd/fixtures/export_models.json`。复现后修正了适配器代际混用、未知协议、模型级覆盖、备份被并发修改、目录不可写、返回时错选连接、短终端裁剪、Qoder 新 ID 与快速输词过滤。实际点击第三方客户端和真实模型调用不在自动化用例内。
