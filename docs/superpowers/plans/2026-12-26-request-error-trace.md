# Web 与 aris CLI 请求级 traceId 实施计划

> **执行要求：** 使用 `superpowers:subagent-driven-development`（逐项独立实施、评审）或 `superpowers:executing-plans`（当前会话执行）逐项勾选。未获用户明确授权不得提交、推送或发布。

**目标：** 让 Web 报错和自有 CLI 错误输出中的编号指向造成该错误的那次服务端请求，Agent 注册失败只在日志里提供编号。

**架构：** 后端沿用现有跟踪中间件，只补跨域可读性。Web 在请求异常或流实例中携带编号，CLI 用可解包的请求错误携带编号。各端在已有展示出口渲染，既不分享可变的“最后一次请求”，也不改线上协议。

**技术栈：** Go 1.25.1、Fiber v3、Sonic、Zap、标准库 testing；Next.js 静态导出、React、TypeScript、Sonner、Vitest。无新依赖。

**设计：** [Web 与 aris CLI：用 traceId 定位失败请求](../specs/2026-12-26-request-error-trace-design.md)

## 全局约束

- 基线 `41937ed7`，工作树 `.worktrees/request-error-trace-2026-12-26`，分支 `feature/request-error-trace-2026-12-26`。下述路径相对工作树根。每项先见预期的失败，再做最小实现；每项完成后检查 `git diff --check` 和本项新文件，不自行提交。
- 代码定位用 CodeGraph，跨文件语义变更用 Serena。按 `docs/agents/workflow.md` 加载实现及测试技能；编辑 Go 前按清单加载并完整运行 `use-modern-go list`。CLI 字面量归包内 `consts.go`，业务错误用 `ierr`，Go 测试只放 `test/unit/`、`test/e2e/`。Web 按 `web/AGENTS.md` 读取本机 Next 文档，不在共享依赖软链上安装包。
- 只接收一个规范小写 UUID v4：长度 36、分段 8-4-4-4-12、版本位 4、变体位 8/9/a/b。只取 `X-Trace-Id`。Web 属性 `traceId`，Go 字段 `TraceID`，日志键 `traceID`。不把任意响应头、异常、正文、凭据或任务/会话 ID 放入提示与日志。
- 测试编号 A=`11111111-1111-4111-8111-111111111111`、B=`22222222-2222-4222-9222-222222222222`、C=`33333333-3333-4333-a333-333333333333`。用假服务、临时 HOME 和假数据；不访问生产、不读真实凭据。
- 命令示例使用仓库的 `rtk` 前缀；无该工具时运行其后的原命令。Web 测试用 `npm --prefix web run test -- <路径或过滤词>`；Go 测试用 `go test -count=1`，防止缓存掩盖回归。

## 评审重点

1. A 被拒绝、B 刷新、C 重放，或并发请求反序结束：只能展示决定最终提示的请求（任务 2、6）。
2. 同名头重复、拼接、带控制符或正文伪装编号：保留安全提示，不显示伪造值，也不丢失合法失败事件（任务 2、6、7）。
3. 已建立流的读取故障与用户取消、原生任务失败、文件落盘失败不同；不能拿成功握手为本机问题背书（任务 4、5）。
4. 登录换号、分享链接切换、列表翻页、Agent 重连后旧响应才返回：旧编号不能污染当前视图或挤掉重试入口（任务 3、4、5）。
5. 新旧日志混排、跟随及轮转、注册失败后立即查日志：可读旧行、过滤危险行，不改启动握手和 `status --json`（任务 6、7）。

## 结构与顺序

任务 1 固定响应头契约，两端可据此分别验收。Web 先做任务 2、3，再由任务 4、5 复用同一个展示组件；CLI 先做任务 6，再由任务 7 消费错误元数据。最后核对两端拿到的编号能否定位各自的服务端事件。

---

### Task 1：浏览器能读取网关生成的响应头

**修改：** `internal/common/constant/string.go:109-112`。**测试：** `test/unit/log_middleware/log_middleware_test.go`。**接口：** 复用 `constant.HTTPHeaderTraceID`、`middleware.TraceMiddleware()` 和 `middleware.CORSMiddleware()`；不改路由或业务 DTO。

- [x] 在现有 `TestRequestLogCorrelatesBusinessFailureWithoutPayload` 旁加 `TestTraceHeaderExposedOnBusinessFailure`。由 Fiber 测试请求携带 `Origin: http://localhost:3000`，返回 `200 + error.code=10006`；按不区分大小写的逗号列表断言暴露集合含 `Content-Length`、`X-Trace-Id` 和 `X-Total-Sessions`，且 `traceLog(t, id, "http.request.finished")` 命中同一编号。非允许来源不能获得跨域授权。
- [x] 运行 `rtk go test -count=1 ./test/unit/log_middleware -run 'TestTraceHeaderExposed|TestRequestLogCorrelates'`，确认仅新增的暴露头断言失败。
- [x] 在 `CORSExposeHeaders` 追加 `HTTPHeaderTraceID`、`HTTPHeaderXTotalSessions`。不改 `AllowHeaders`、来源、提前拒绝顺序或上游头过滤。
- [x] 重跑上一命令，要求两项通过，响应 JSON 仍无新增字段。

### Task 2：Web 逐次请求保留编号

**修改：** `web/src/lib/api/core.ts:28-92,109-194,224-291`、`web/src/lib/api-errors.ts:56-71,132-196`。**测试：** `web/src/lib/api/auth-handshake.test.ts`，新增 `web/src/lib/api/request-trace.test.ts`。

**接口：** `api-errors.ts` 导出 `validTraceId(value: unknown): string | undefined`；`core.ts` 导出 `responseTraceId(res: Response): string | undefined`。`ApiError(status: number, body: string, traceId?: string)`、`SessionUnauthorized(traceId?: string)`、`StructuredError.traceId?: string`。保留 `request<T>`、`publicGet<T>`、`fetchWithAuth` 的入参与返回类型。

- [x] 加用例 `请求编号只来自单值响应头`：`expect(parseError(err).traceId).toBe(A)` 覆盖 200 业务拒绝、纯文本 503、公开请求、流握手拒绝；无头、两个值、错误版本/变体、大小写不规范、仅 body 有 `traceId` 都是 `undefined`。两个请求反序失败时各自仍是 A/B。
- [x] 在鉴权测试模拟 A→B→C：B 失败取 B、B 网络失败无编号、C 失败取 C、C 成功无提示、写入不重放取 A。断言共享刷新只发生一次，原有登录过期通知标记不变。
- [x] 运行 `rtk npm --prefix web run test -- request-trace auth-handshake`，确认带头失败当前缺编号。
- [x] 在读取正文前取编号，覆盖 `resolveResponse`、`refreshSession` 畸形响应、`fetchWithAuth` 和已收到响应头后的正文读取失败。保持主动取消原样。`parseError` 的已解析分支和 HTTP 兜底都保留元数据，HTTP 无安全文案时用现有 `error.unknown`，不回显 `ApiError.message` 中的原始 body。
- [x] `withSessionRetry` 在本次调用内保留初次拒绝的编号，只传给不重放时的 `localizedError`；其余分支抛实际失败的异常。不得给公用刷新 Promise 写入某个调用者的 ID。
- [x] 重跑任务 2 命令，所有断言通过且未增加请求次数。

### Task 3：复用错误提示和复制控件，接通登录与分享

**新增：** `web/src/components/request-trace.tsx`、`web/src/lib/api-error-handler.test.tsx`、`web/src/components/request-trace.test.tsx`。**修改：** `web/src/lib/api-error-handler.ts:48-69`、`web/src/lib/api/core.ts:178-194`、`web/src/lib/auth-context.tsx`、`web/src/components/auth/use-login-completion.ts`、`web/src/components/permission-guard.tsx`、`web/src/app/{login,callback,share}/page.tsx`、`web/src/locales/{zh,en,ja}.json`。**回归：** `web/src/components/permission-guard-recovery.test.tsx`。

**接口：** `RequestTrace({ traceId }: { traceId?: string })` 返回元素或 `null`；`api-error-handler.ts` 导出 `errorDescription(message: string, traceId?: string): ReactNode`。消费任务 2 的 `parseError(err).traceId`。不改 `showErrorToast` 的签名或返回值。

- [x] 测试 `编号独立于翻译和按钮`：有/无标题、覆盖 description、已有 action 都保留安全文案与原操作；`expect(copyValue).toBe(A)`，无编号不占位。已通知的过期错误只有一次提示，保留登录按钮。渲染失败→重试成功和切换会话，旧编号消失；分享页 10003 与 429 分支保留原文案。
- [x] 运行 `rtk npm --prefix web run test -- api-error-handler request-trace permission-guard`，确认缺失复制行或重复提示的失败。
- [x] `RequestTrace` 用现有 `CopyButton`，传入经校验的完整值，标签走三语 `error.copy_trace_id`，文字允许断行。`errorDescription` 在 `.ts` 中用 `createElement` 组合文案和组件，避免引入 JSX 语法。编号放描述区而非 Sonner 的 `action`，不改变无编号时的字符串路径。会话过期的专用 Toast 也使用 `errorDescription`；`notified` 为真时不再弹第二次。
- [x] 登录发起请求失败不再在 `auth-context.tsx` 吞掉异常转为 `null`，交给 `startOAuth` 按原 attempt 守卫关闭小窗并提示。资料读取仍返回布尔值，按当前会话保存可选 `profileTraceId`；回调、Demo 登录与分享页将 `traceId` 存在对应失败状态。重试开始、换号或恢复时清空。无效 OAuth state、弹窗被拦截等本地错误不取号。
- [x] 重跑任务 3 命令并跑 `rtk npm --prefix web run typecheck`，无类型错误；无额外弹窗或登录跳转。

### Task 4：保留现有页面级报错和过期请求保护

**修改：** `web/src/components/session-detail/{session-metadata-load.ts,session-detail-client.tsx,use-session-message-window.ts}`、`web/src/app/(dashboard)/cron/page.tsx`、`web/src/components/dashboard/{use-dashboard-query.ts,panel.tsx,activity-panel.tsx,endpoint-health-panel.tsx,latency-panel.tsx,reliability-panel.tsx,top-ranking-panel.tsx,usage-trend-panel.tsx}`、`web/src/components/monitor/use-runtime-metrics.ts`、`web/src/app/(dashboard)/monitor/page.tsx`。**测试：** `web/src/components/session-detail/session-read-states.test.tsx`、新增 `web/src/components/dashboard/panel-trace.test.tsx`。

**接口：** 失败分支 `MetadataResult.traceId?`、`DashboardQuery<T>.traceId?`、`PanelProps.traceId?` 和监控返回值 `traceId?` 均为 `string`，不替换原布尔标记。组件复用任务 3 的 `RequestTrace`。

- [x] 加 `过期结果不替换当前错误`：同一面板 B 先于 A 返回时只见 B，重试成功不见编号；`error && !empty` 不新增错误面板。会话详情无权限/不存在保留原权限文案，跳转失败只取本次失败，取消无提示。
- [x] 运行 `rtk npm --prefix web run test -- session-read-states panel-trace`，确认现有降为布尔值的错误丢号。
- [x] 错误到布尔值或文案键的转换处同时提取编号，按现有 `seq`、`generation` 和请求有效性检查提交。会话跳转失败回调传递本次异常；Cron 资源锁定使用 `showErrorToast` 的文案覆盖。监控的多个面板共享同次查询，只在已有失败状态就近展示一次；仍有数据时不制造新报错。
- [x] 重跑任务 4 命令，覆盖重试及状态恢复。在已有 `usePaginatedList → showErrorToast` 路径不重复加提示。用 CodeGraph 对照 `showErrorToast`、`parseError` 和各独立错误出口，只迁移仍显示 HTTP 错误却丢弃异常的分支，不改主动静默或本地校验。

### Task 5：区分流读取失败和任务本身失败

**修改：** `web/src/lib/api/{playground,agent,dataset}.ts`、`web/src/lib/dataset-download.ts`、`web/src/app/(dashboard)/dataset/page.tsx`、`web/src/app/(dashboard)/playground/{playground-logic.ts,page.tsx}`、`web/src/components/playground/chat-turn.tsx`、`web/src/components/agent/{use-agent-session.ts,composer.tsx,session-row.tsx}`。**测试：** `web/src/lib/api/{auth-handshake,agent}.test.ts`、`web/src/lib/dataset-download.test.ts`、`web/src/app/(dashboard)/playground/__tests__/playground-session.test.tsx`、`web/src/components/agent/agent-reader.test.tsx`。

**接口：** 每条流用 `responseTraceId(res)`；`PlaygroundTurnMeta.error` 与 `exportDatasetStream` 现有结果增加可选 `traceId`。导出读写函数末尾追加 `traceId?: string`；`DatasetDownloadError(failure: DownloadFailure, traceId?: string)` 将有效编号放入 `structured?: StructuredError`，供已有 `parseError` 读取，页面继续覆盖本地化 description。`AgentSessionView` 分开保留 `catalogTraceId?`、`requestTraceId?`，`RowIssue.traceId?` 仅属于当前行。均为可选字符串，不改变 Agent wire 类型。

- [x] 加 `断流归本轮、重连不沿用`：模拟响应头 A 后读取失败、重连 B 后截断、用户主动停止、合法 `native_error` 事件。只前两项在最终显示对应错误时分别有 A/B。测试导出不完整带 A，本地 `memory_limit`、写文件拒绝无 ID；旧 Playground 会话仍可载入。
- [x] 运行 `rtk npm --prefix web run test -- auth-handshake api/agent.test dataset-download playground-session agent-reader`，确认流开始后缺失编号。
- [x] Playground 在缺 body 或读取失败时抛带本流编号的安全异常，错误卡保存安全文案、状态和编号；不持久化错误响应体，不改变主动停止或原本忽略的 SSE 行。导出仅在 `reader.read()` 出错、服务端错误尾标或响应不完整时传号，不能用外层 catch 给文件写入失败统一贴号。
- [x] Agent 在 `streamAgentTask` 处理缺 body 和 `decodeAgentStream` 抛出的读取/协议错误；保持取消语义和原来的恢复判定，合法任务事件原样交付。只在现有最终失败、目录失败、对应行错误显示编号；状态恢复、切换目标、同一行出现新失败时更新或清空。不要把编号写到 transcript、任务或模型参数里。
- [x] 重跑任务 5 命令，另核对流未二次读取、聊天 POST 不重放、重连过程不多弹 Toast。

### Task 6：CLI 请求错误携带编号，稳定诊断不变

**新增：** `internal/client/api/trace.go`、`test/unit/client/api/trace_test.go`。**修改：** `internal/client/api/{client,agent_transport,agent,consts}.go`、`internal/client/ui/{error,consts}.go`、`internal/client/status/checks.go`。**测试：** `test/unit/client/api/client_test.go`、`test/unit/client/status/{checks,render}_test.go`、`test/unit/client/agent/transport_test.go`。

**接口：** `api.ValidTraceID(id string) bool`、包内 `responseTraceID(h http.Header) string`、`api.TraceID(err error) string` 无编号返回空串。`RequestError` 加私有 `traceID`，保留 `Unwrap()`。`(*AgentClient).post` 返回 `([]byte, string, error)`；`postAgent` 返回 `(O, string, error)`，编号仅传到本次结果校验。评审后 `Event` 在本机返回嵌入原结果的 `api.EventReceipt`，供 `internal/client/agent/outbox.go` 校验超过单次重传前缀的确认；线上 JSON 与其他四个方法签名不变。

- [x] 新增 `TestRequestTraceID`、`TestStatusTraceIsolation`、`TestAgentTraceClassification`。断言健康与鉴权并发失败分别显示 A/B，`status --json` 与无编号时一致。模型列表 `200 + error` 返回失败而非空列表；正常 `204` 不读 JSON。验证 `errors.Is`、`api.IsAgentRetryable` 以及 `api.TraceID(err)`；畸形、重复头及响应体诱饵不出现在输出里。
- [x] 运行 `rtk go test -count=1 ./test/unit/client/api ./test/unit/client/status ./test/unit/client/agent -run 'Trace|Transport|ExposeUpstream|CheckAPIKey'`，确认缺少接口或带号断言失败。
- [x] 用 `Header.Values` 拒绝非单值；沿用已有 UUID 库对规范字符串、版本、变体做严格核对。`get` 在拒绝分支关闭 body 前取值；`ListModels` 在内部 `clientModelsList` 上增加可选顶层 `error` 的数值 `code` 投影，在读取、业务拒绝和解码失败分支保留值，错误摘要只用本地双语模板。`ui.ErrorMessage` 先做原有脱敏再附一次编号，`status/checks.go` 两个展示字段复用它，机读字段继续走 `api.Diagnostic`。
- [x] Agent 从 `post` 到 `postAgent` 再到 Register、Report、Poll、Event、Offline 的语义检查都保留本次编号，返回失败时以 `RequestError` 包住原安全分类，`TraceID` 用 `errors.As` 读取。无有效编号时直接返回原安全错误；有编号时 `diagnostic` 保存原安全错误，`message` 只用本地安全摘要，禁止从原始 HTTP 错误格式化。成功、请求尚未发出或主动取消不附号。不得修改共享哨兵或在 Client 上存编号。
- [x] 重跑任务 6 命令，再跑 `rtk go test -count=1 ./test/unit/client/ui ./test/unit/client/status`，确认原有诊断和重试行为稳定。

### Task 7：Agent 失败事件、白名单回放与启动提示

**修改：** `internal/client/agent/{log,render_log,consts,daemon,report,runner}.go`、`CONTEXT.md` 的本机事件日志段。**沿用：** `internal/client/agent/log_read.go:25-33`、`cmd/client/agent_logs.go:96-107`、`internal/client/agent/render.go:94-105`。**测试：** `test/unit/client/agent/{log_write,log,render,runner,catalog}_test.go`、`test/e2e/clientcmd/{agent,agent_logs}_test.go`。

**接口：** `LogEntry.TraceID string` 对应 `json:"traceID,omitempty"`；`validDetails` 限事件和格式，`fields` 只在非空时输出 Zap 字段。用任务 6 的 `api.TraceID(err)`、`api.ValidTraceID(id)`。不改启动回执、锁、状态文件或日志读写协议之外的行为。

- [x] 新增 `TestAgentTraceLog` 和 `TestAgentTraceReplay`。模拟有编号的注册拒绝、首次断连、同步失败、恢复、HTTP 失败导致的终止，对比文本与 JSONL。断言成功、纯本地失败、无头不带字段，伪造行跳过，旧行仍可读取，跟随轮转无重复。
- [x] 扩展 `TestAgentDaemon` 的注册鉴权失败子场景和 `TestAgentLogsCommand`：启动失败保留查看命令且不显示 A，随后查询 `registration_failed` 可见 A，`reason=auth`；不泄漏假响应正文。窄屏允许短命令，服务模式不打印手动启动面板。
- [x] 先跑 `rtk go test -count=1 ./test/unit/client/agent -run 'Trace|ReadLogs|RenderLog'` 及 `rtk go test -count=1 ./test/e2e/clientcmd -run 'TestAgentDaemon|TestAgentLogsCommand'`，确认缺字段而不是环境导致的失败。
- [x] 仅在 `registration_failed`、`disconnected`、`sync_failed` 和由 HTTP 失败导致的 `stopped`、`task_failed` 赋值。注册失败在 `systemReason` 压缩信息前取号；`runner.go` 只在发送错误决定最终失败时取 `sendErr` 的编号，已有原生原因时不用。保持状态变化才记录的逻辑，不为重试单独刷行。
- [x] 写入与回放共用白名单，网络坏值在 API 层去掉，非法存量行按现有策略报警；同步 `CONTEXT.md` 的字段、旧行及降级限制。重跑任务 7 两条命令，再跑 `rtk go test -race -count=1 ./test/unit/client/agent`，要求通过且无数据竞争。

## 联合验收与交接

- [x] 工作树内执行 `rtk make web-lint`；在 `web/` 下执行 `rtk npx next build --webpack`，避开共享依赖软链限制。确认类型检查、格式、测试和构建成功。若 Go 构建需要 embed 且目录缺失，按仓库流程在工作树生成真实的 `internal/web/dist/index.html` 占位，不提交产物。
- [x] 工作树内执行 `rtk make lint`、`rtk go test -count=1 ./test/unit/log_middleware ./test/unit/client/... ./test/e2e/clientcmd`。复核 `TestRequestLogCorrelatesBusinessFailureWithoutPayload` 与两端假服务的同值断言。完整区分「响应头不可读」和「读取到错误编号」。
- [x] 用本地假服务检查允许跨域与同源的 HTTP 200 业务拒绝、503、已建流中断；Web 在 320px 和桌面检查中英日文、复制值等于响应头、重试按钮仍可用；CLI 双语、非 TTY、`NO_COLOR` 下仅提示文案变化，JSONL 的值与服务器一致。不查生产。
- [x] 对照设计逐项记录实测与未测，按仓库要求做精简和独立评审。无用户明确授权时只交付工作树变更；若获准提交，先沉淀可复用的 Serena 工程经验，再按通过验证的任务范围提交。

## 统一评审后的修正与验证边界

- 换号后拒绝旧请求的全局错误通知；服务端提供的自由文本不进入网页提示。`auth-handshake.test.ts` 与 `request-trace.test.ts` 覆盖旧账号请求、错误尾帧和带诱饵正文。
- `api/agent.ts` 将编号交给当次读取器，`recovery.ts`、`session-reader.ts` 区分目录查证失败与流缺口。分析页、重复分享、问题索引和监控重试使用同一展示规则。`recovery.test.ts` 和 `trace-retry.test.ts` 覆盖手动重连及旧编号清除。
- Agent 的本机回执延迟到完整批次验证后才释放请求编号，`TestAgentAckTrace` 覆盖合法 JSON 但序号越界；服务端未新增错误字段。启动入口仍只提示查看日志。
- 实测使用本机假服务。最终运行 `make test`（209 个包返回 `ok`）、`make lint`（静态检查 0 项）、Agent 竞态测试和 `make web-lint`（109 个文件、1,208 个用例）均通过。Web 静态打包使用 Next 的 `NEXT_FONT_GOOGLE_MOCKED_RESPONSES` 测试入口，原因是 Google Fonts 的 Source Serif 4 下载超时；生产配置未改。浏览器对分享页组合中、英、日文 × 320、1280px × 同源 200 业务拒绝、跨域 503、无头、非法头共 24 项，12 次复制均核对了剪贴板替身的完整值。断流、任务暂停和写入失败由自动化测试覆盖，不宣称实测生产。
