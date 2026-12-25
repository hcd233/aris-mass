# Agent Connections 会话模型与结构化消息实施计划

> **执行者必读：** 使用 Superpowers `subagent-driven-development`（推荐）或 `executing-plans` 逐项实施，按 `- [ ]` 记录进度。以用户确认的设计及下列接口为准。

**目标：** 在线设备上报 Codex/Pi 模型与推理强度，用户从 Web 选择后在原生会话持续使用；实时、回放和历史按原序展示正文、可见思考和工具输入输出，离线不再取内容。

**架构：** `native.Adapter` 隔离原生差异，`agentwire` 统一协议。复用 Redis 清单、原子任务派发与事件流。Web 只归并公共消息块并在现有连接页展示。

**技术栈：** Go 1.25.1、Sonic、Fiber/Huma、Redis Lua、Next 16.4.4 静态导出、React 19、TypeScript、Base UI/shadcn、Vitest。

**设计：** [已确认设计](../specs/2026-12-25-agent-connections-models-messages-design.md)。

## 全局约束

- 只在 `.worktrees/agent-harness-messages-2026-12-24` 开发。下列路径相对该目录，遵守 `AGENTS.md` 和 `docs/agents/`，加载 Go 专项 skill 并在编辑 Go 前完整运行 `use-modern-go list`。使用 CodeGraph 定位、Serena 工程经验与语义重构。保留用户原工作区；不用额外依赖、Cobra 入口或生产凭据。每项通过后检查局部差异作为提交边界；没有明确授权不提交、推送或合并。
- 每项先按指定断言写测试并实跑红灯，再实现并用同一命令跑绿灯。使用标准库 testing、`test/unit` 与 `test/e2e`，假 HOME、固定输入、真实路由和隔离 Redis；不访问个人对话和付费模型。先通过任务 1，API 侧按 2 → 3 顺序执行；CLI 侧 5、6 消费 4；Web 侧按 7 → 8 顺序执行；9 在三端完成后进行。
- v1 文本任务仍可用；新 CLI 注册 v2，API 先兼容后升级。设备显式离线或 60 秒无心跳时零新增内容读取，设备清单续期 7 天。历史 50 条/128 KiB，单详情 16 KiB，批次 64 条/256 KiB，任务 8 MiB/16384 条、账号 64 MiB；目录 128 页、每页 256 KiB、总计 16 MiB。API 存储时限不是离线读取授权。
- 仅暴露原生可展示字段，禁止透传配置、密钥、原始推理、签名、系统记录和工具内部对象。中英日、明暗主题、320/390/768/1280 宽度、触屏和键盘可用。参考图只决定模型控件位置和交互，不做语音、加速或权限变更。

## 评审关注点

1. 同名模型跨提供方不能选错，排队后模型或强度被撤回不能启动推理（任务 2、5、6）。
2. 用户选择 B，被原生改派到 C 后不能把 C 当作新偏好（任务 2、5、8）。
3. 消息中交错的同名工具倒序结束，断点重放不能错配、重排或复制（任务 4、7、9）。
4. 已开长连接、旧指针、重复 POST、页面重开不能绕过离线保护（任务 3、8、9）。
5. 原生分片边界包含半个敏感值、超大转义字符或隐藏标记时，不应提前上传或卡住翻页（任务 4、5、6）。

---

### Task 1：公共协议与严格校验

**文件：** `internal/common/agentwire/{catalog,task,event,consts}.go`、新增 `model.go`、`internal/common/enum/agent.go`、`internal/common/constant/route.go`、`internal/application/agentconnection/command/{catalog,event,dispatch,consts}.go`；核对 `internal/dto/agent.go` 的嵌入契约。测试 `test/unit/agent_connection/protocol_test.go`。

**接口：** 新增 `ModelOption{Key,Name,Provider string; Efforts []string; DefaultEffort string; IsDefault bool}`（线名 `key/name/provider/efforts/defaultEffort/isDefault`）；`ReportInput`、`CatalogPage` 增 `Models []ModelOption`，用 `ModelSelection bool` 标记目录支持选模。`Session`、`TaskInput` 采用标量 `ModelKey string, Effort string, FollowNative bool`。`Message.Parts []Part`（`parts`），`Part` 字段 `ID,Type,Text,CallID,Name,Phase string`、`Summary,Truncated,Redacted bool`（`summary/truncated/redacted`）、`Input,Output *string`；`Event` 可选 `Part *Part, Op, RoutedModel string`，`StreamEvent` 序列化字段保持一致。`TaskInput.Valid() bool` 和 `ValidateEvent(actor port.Actor, in wire.EventInput) error` 仍为入口。

- [x] 添加 `TestAgentV2Protocol`：断言 `send(modelKey=B,effort=high)` 可往返；`history(modelKey=B)`、`send(effort=high)`、`followNative+modelKey`、`append(tool)`、混合历史 text/parts 和额外键无效。`put(tool,output="")` 能区分空结果与未到达，`history(messages=[])` 仍输出空数组。
- [x] `rtk go test -count=1 ./test/unit/agent_connection`，预期缺字段或接受非法字段而失败。
- [x] 实现注册 v1/v2、可选字段白名单、互斥关系、块大小和角色校验。历史仅 user/assistant；新型 `part` 只允许助手，`op=append|put`；旧帧保持原序列化。客户端协议切换与任务 4 一起启用。
- [x] 同命令重跑，要求 v1、v2 均通过。

### Task 2：Redis 同版本目录、选择验证与成功回写

**文件：** `internal/infrastructure/cache/agent_{catalog,dispatch,event,store}.go`、`agent_{catalog,submit,poll,event,expire}.lua`、`internal/application/agentconnection/command/catalog.go`；测试 `test/e2e/agent_connection/{catalog,dispatch,event}_test.go`。

**接口：** 接收任务 1 的目录与选择，仍由 `AgentStore.Report/Catalog/Submit/Poll/Append` 暴露。`targetError(h,w,s,action,...)` 同时检查模型成员和强度；Go 组装候选清单并按当前选择重建目标页，Redis 比较发布版本。`patchCatalog` 将已确认的设置与 `done` 一起更新。

- [x] 新增 `TestAgentModelCatalog`、`TestAgentModelDispatch`：A 与另一提供方同名 B 分页发布，断言 `len(models)==2`；重复 key、无效默认强度、v1 提交选择被拒。重复 ID 换模型冲突，撤回排队模型后 `poll.task==nil`。新建绑定、B 被改派 C、再重扫后 `session.modelKey==B`；失败不前滚，显式跟随后 `followNative==true`，归档清除。
- [x] `rtk go test -count=1 -v -run 'TestAgentModel' ./test/e2e/agent_connection`，预期目录无模型或错误投递。必须看到实际运行，SKIP 不算通过。
- [x] 模型数组不参与每页公共头一致性，纳入页摘要、大小和成员索引。登记固定 boot 的协议版本，兼容旧登记缺省 1；提交和领取都查当前状态，不复用未校验输入。新块必须在 user 后、终态前；扩展 Lua 批次检查，保留相同序号相同内容的幂等与限额；完整重扫合并选择，原生更新需有可靠依据。
- [x] 复跑并检查真实 Redis 读回、任务摘要和跨用户隔离。

### Task 3：离线不可读取

**文件：** `internal/infrastructure/cache/agent_{catalog,replay,submit}.lua`、`agent_{replay,store}.go`、`internal/application/agentconnection/query/stream.go`；测试 `test/e2e/agent_connection/{replay,faults,http}_test.go`。与任务 2 在相同脚本中顺序修改。

**接口：** 复用 `AgentStore.Machines/Task/Latest/AcquireReader/Read` 和 `Subscription.Write`。`online=false` 时仅设备元信息，内容访问返回业务冲突 10009，流已开始则结束订阅。

- [x] `TestAgentOfflineReadBarrier`：先取得有效任务和目录并建立流，再显式下线或使心跳过期；断言 `catalog/task/latest/subscribe/read/同ID提交` 均不返回内容，读者得到释放，其他机器仍正常。更新原本断言离线可回放的旧用例。
- [x] `rtk go test -count=1 -v -run 'TestAgentOffline|TestAgentReplay' ./test/e2e/agent_connection`，确认旧离线回放导致红灯。
- [x] 权限校验后、返回缓存前检查 Redis 时钟；阻塞读后再验证，禁止上批次清单误开放。读操作不得续期或重发。
- [x] 原命令重跑通过，同时检查 60 秒边界、下线已知 ID 和任务回收。

### Task 4：CLI 共用 Harness、目录和内容清洗

**文件：** `internal/client/agent/{daemon,catalog,report,runner,outbox}.go`、`native/{adapter,target,history,consts}.go`，新增 `native/{models,parts}.go`；`cmd/client/agent.go` 仅更新授权提示；测试 `test/unit/client/agent/{catalog,runner,transport}_test.go`、新增 `parts_test.go`。

**接口：** `native.Adapter.Scan(ctx,cwd) (Snapshot,error)` / `Run(ctx,target,in,emit) error` 不换签名。`native.Model` 以 `Option wire.ModelOption` 和私有本机绑定 `Provider, ID string` 表示；`native.ModelKey(harness,provider,id string) string` 生成稳定 key。`native.Snapshot.Models []Model`、`ModelSelection bool`，`Target` 仅携带校验后的选择。`native.SafeDetail(value string) (text string, redacted, truncated bool)` 在完整值上先清洗再限长。`native.History` 按安全块序列化长度分页。

- [x] `TestAgentModelSnapshot` 验证同名不同提供方 key 不同、多页重组及未选设备不泄露绑定；`TestAgentSafeDetail` 验证嵌套密钥、跨片令牌、UTF-8 边界、首条超长历史、只有工具的消息和游标推进，断言 `len(text)<=16384` 且无合成敏感哨兵。
- [x] `rtk go test -count=1 ./test/unit/client/agent`，确认缺接口或超限导致红灯。
- [x] 注册 v2、统一已有两种适配器的登记和快照发布，`splitCatalog` 支持模型分页。执行前校验 key 和档位。新增公共可见块构造与安全投影，处理终态兜底、截断和序号预算；保持旧默认调用通路。
- [x] 复跑，核实日志和状态没有详情。

### Task 5：Codex 原生模型与可见条目

**文件：** `internal/client/agent/codex/{adapter,rpc,history,turn,consts}.go`，新增 `models.go`、`parts.go`；测试 `test/unit/client/agent/codex_test.go` 与对应 `fixtures/`。

**接口：** `(*rpc).models(ctx context.Context) ([]native.Model,error)`；将原生 item 规范为任务 1 的 `wire.Part`，实时和历史复用，`turn/start` 使用本机映射的 `model/effort`。

- [x] `TestCodexModelsAndParts` 断言默认/隐藏/跨页模型、线程复用、`turn/start` 精确参数、服务改派 `routedModel`、仅思考、命令/MCP/文件/动态工具/搜索/协作/图片查看的安全字段、同一条完成帧去重，原始推理与隐藏项不可见。
- [x] `rtk go test -count=1 -run TestCodex ./test/unit/client/agent`，预期没有 `model/list` 或消息丢失。
- [x] 实现目录解析、启动或恢复后的二次校验以及设计 §5.2 的字段白名单；按 thread/turn/item 过滤，保留原审批拒绝机制。
- [x] 复跑新旧 Codex 全部用例。

### Task 6：Pi 原生模型与分支历史

**文件：** `internal/client/agent/pi/{adapter,rpc,sessions,turn,consts}.go`，新增 `models.go`、`parts.go`；测试 `test/unit/client/agent/pi_test.go` 与对应 `fixtures/`。

**接口：** `(*rpc).models(ctx context.Context) ([]native.Model,error)`；`get_available_models → set_model → get_available_thinking_levels → set_thinking_level → get_state → prompt`，不需要覆盖时省略设置。

- [x] `TestPiModelsAndParts`：`null` 排除档位、`max` 仅有映射时出现；夹具强制钳制档位，断言 prompt 次数为 0；成功链验证 provider/id/level、模型元数据不破坏写后核对、当前分支同名并行工具倒序完成与仅工具轮。隐藏、废弃分支及工具 details 不上报。
- [x] `rtk go test -count=1 -run TestPi ./test/unit/client/agent`，确认旧版只解析文本导致红灯。
- [x] 实现明确版本的能力规则、无全局写入的选择、公开思考和工具的完成快照替换，按 `toolCallId` 配回助手。沿当前 parentId 链分页，保留文件锁和 `agent_settled` 检查。
- [x] 复跑 Pi 单测，核对无重复正文、错误落地或错误分支。

### Task 7：Web 协议、消息归并与阅读

**文件：** `web/src/lib/types.ts`、`web/src/lib/api/{agent,agent-stream}.ts`、`web/src/components/agent/{messages.ts,transcript.ts,agent-reader.tsx}`、`web/src/components/chat/{assistant-message,tool-calls}.tsx`；测试 `web/src/lib/api/agent.test.ts`、`web/src/components/agent/transcript.test.ts`。

**接口：** `AgentModelOption`、`AgentPart`、`AgentTaskInput`、`AgentEvent` 与任务 1 同名线字段；保留 `applyEvent(state: TranscriptState,event: AgentEvent): TranscriptState`、`toMessages(state: TranscriptState): MessageItem[]`。`AgentMessage.parts` 的顺序是唯一依据。

- [x] `agent.test.ts` 验证只发送合法选择和拒绝混合块；`transcript.test.ts` 断言 `text→tool1→reasoning→tool2→text` 在倒序完成、断点重放和历史下结果等价，`put` 不重复追加，断开后未完成工具不标成功。
- [x] 在 `web/` 执行 `rtk npm run test -- src/components/agent/transcript.test.ts src/lib/api/agent.test.ts`，预期丢块或解析失败。
- [x] 实现 v1/v2 解码与严格字段白名单，连接专用有序内容复用 `Reasoning`、`ToolCalls`。若需要，提供局部适配而不改变网关默认渲染。区分未到达、空、已脱敏和截断。
- [x] 复跑并运行 `rtk npm run typecheck` 验证协议分支穷尽。

### Task 8：模型面板、草稿与在线恢复

**文件：** `web/src/components/agent/{catalog,actions,selection,recovery,use-agent-session}.ts`、`composer.tsx`，新增 `model-picker.tsx`、`model-selection.ts`；`web/src/locales/{zh,en,ja}.json`；测试 `catalog.test.ts`、`actions.test.ts`、`recovery.test.ts`、`model-selection.test.ts`（均在 `web/src/components/agent/`）。

**接口：** `AgentModelChoice = {modelKey:string;effort?:string}|{followNative:true}`；`AgentSessionView` 暴露 `modelChoice` 及 `setModelChoice(choice: AgentModelChoice): void`，`AgentModelPicker({view}:{view:AgentSessionView})`。`loadCatalog` 原子合并 models，`buildTask` 仅 create/send 附加设置。

- [x] 写断言覆盖 A 切 B 后下一轮沿用、异设备草稿隔离、重置、强度下架不可发、未确定设置须确认、离线中断已开流并丢弃迟到事件、离线恢复不调内容 API，重连不重发。
- [x] 在 `web/` 执行 `rtk npm run test -- src/components/agent src/lib/api/agent.test.ts`，确认需要的状态不存在或仍读取离线内容。
- [x] 用现有 Popover、键盘可用的离散滑杆、模型搜索和重置实现设计 §3；冻结离线内容，取消该设备的内容请求，恢复先读机器清单。保持无正文持久化和旧设备默认体验。
- [x] 复跑并检查三语、不同主题与触屏宽度。

### Task 9：联合验证与差异审查

**文件：** `test/e2e/agent_connection/{fixtures/native.py,harness_test.go,resume_test.go,browser.cjs,web.cjs,README.md}`，按需新增 `models_test.go`；同步 `CONTEXT.md`、`web/CONTEXT.md`。

**接口：** 复用 `startAgentStack(t,harness)`、`TestAgentResumeAcrossReplicas`、`TestAgentBrowserResume`，不启用生产配置。

- [x] 先扩展假原生脚本和用户场景 `TestAgentModelRoundTrip`，验证实际进程依次收到 A/B/B，跨副本断点、倒序工具结果、离线刷新和恢复；未完成联调时记录第一个失败的边界并修复，不为通过而放松契约。
- [x] 工作树根运行 `rtk go test -count=1 ./test/unit/agent_connection ./test/unit/client/agent ./test/unit/clientcmd ./test/e2e/clientcmd` 以及 `rtk make lint`。Web 运行 `rtk npm run lint`、`rtk npm run format:check`、`rtk npm run typecheck`、`rtk npm test`、`rtk npm run build -- --webpack`。
- [x] 构建后运行 `rtk go test -v -count=1 -timeout=360s ./test/e2e/agent_connection` 和 `rtk node --test test/e2e/agent_connection/web.cjs`。区分实际 PASS、环境阻塞与 SKIP；按 `test/e2e/agent_connection/README.md` 准备隔离 Redis、浏览器和 Playwright，不引入项目依赖。
- [x] 核对 `rtk git diff --check`、新增文件、上下文术语及测试结果；执行 `ponytail-review` 与全分支独立审查，修复关键问题并复跑。验证后按 `script/worktree.py clean` 只清理工作树临时产物，保留未提交改动供用户检查。

## 2026-12-25 最终验收记录

- 工作树 `feature/agent-harness-messages-2026-12-24`，基线 `28a0228e`。按用户确认的范围开发，未提交或部署。Go 代码、测试与 Web 变更完成逐项审查、跨端审查和补丁复审。追加收尾验证了混合数组中的分段敏感内容、未绑定旧任务失败不能覆盖同目录新草稿、详情离线收起且同清单重连时重新读取历史。
- 协议补充：新版设备提供 `protocolVersion`，让 Web 在枚举缺失时保持旧设备兼容；已确认由原生决定强度的 Web 选择通过 `nativeEffort` 与历史未知值区分。旧格式请求在可核实时继承本会话设置，领取时按最新目录复验。具体字段及归并约定见 `CONTEXT.md`、`web/CONTEXT.md` 和 `test/e2e/agent_connection/README.md`。
- `make lint` 规范与静态扫描通过（golangci-lint 2.12.2，隔离缓存）。Go `./cmd/... ./internal/... ./test/unit/... ./test/e2e/clientcmd` 155 个有测试的包通过，跨设备 EXDEV 另行使用指定 overlay 通过。另跑 CI 四个自装配包，4 项依赖外部凭据的实网用例跳过，未运行其他生产联调或压测。曾出现 Pi 阻塞写入并发超时，未放宽条件，单独复跑三次及最终串行回归均通过。
- `make web-lint` 通过，97 个文件、1079 个用例。Next.js 16.4.4 使用 webpack 导出 27 页；Google Fonts 网络访问超时，验收时使用 Next 支持的本地 Source Serif 4 字体响应，未改变项目依赖或生产配置。`make build-client-all` 在 darwin/linux × amd64/arm64 四目标编译通过，非四台实机测试。
- 整套 `test/e2e/agent_connection` 25 个顶层、含子项共 111 项通过、零跳过；`node --test test/e2e/agent_connection/web.cjs` 55 项通过、零跳过。浏览器驱动真实导出页面、CLI 与双 API 实例，使用隔离 Redis 和模拟 Codex/Pi 原生协议进程，实测同会话 A/low → B/high → B/high、同名工具倒序完成、重放和离线拒读。没有使用个人会话、生产服务或付费模型。
- 可见性限制：只展示原生允许的思考和已清洗的工具详情；可疑片段可能整组省略，已送达的内容无法从网络撤回。Pi 独立重扫缺少可靠终止证据时仍保留忙碌写保护。发布顺序为 API 与 Web 在先，CLI 随后；版本不兼容时不可静默切换模型。
