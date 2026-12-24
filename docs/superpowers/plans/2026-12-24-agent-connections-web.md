# Agent 连接 · Web 控制台实施计划

> **实施记录**　W1–W6 已接入[控制台连接页](../../../web/src/app/(dashboard)/agent/connections/page.tsx)，[布局回归](../../../test/e2e/agent_connection/web.cjs)覆盖两套主题、三种语言和六种宽度。下文保留实施前的分工、接口草案与测试步骤。实际协议见[接口与状态机](../specs/2026-12-24-agent-connections-flows.md)，可复现的验证步骤和实测范围见[三端联调](../../../test/e2e/agent_connection/README.md)。

**目标**　用控制台现有页头与会话详情组件提供设备、Harness、会话三级选择、原生对话管理和断点恢复。

**架构**　API 客户端处理鉴权与字节流，纯函数维护有序消息。页面区分目标、任务和订阅，选择栏只改变阅读目标。会话任务由服务端与守护进程持有。

**技术栈**　Next.js 16.4.4 静态导出、React 19、TypeScript、Tailwind v4、现有 shadcn / Base UI、Vitest、浏览器回归。

**设计依据**　[对应设计](../specs/2026-12-23-agent-connections-web-design.md) · [实施顺序与联合验收](2026-12-24-agent-connections.md) · [字段与事件协议](../specs/2026-12-23-agent-connections-api-design.md)

**跨端索引**　[11 个新增接口](../specs/2026-12-24-agent-connections-flows.md#1-接口总表) · [5 条调用链路](../specs/2026-12-24-agent-connections-flows.md#2-机器接入) · [6 张状态图](../specs/2026-12-24-agent-connections-flows.md#6-状态机) · [异常与重试](../specs/2026-12-24-agent-connections-flows.md#7-失败与重试)

Web 使用 6 个端点。按[打开会话](../specs/2026-12-24-agent-connections-flows.md#3-打开会话)、[提交任务](../specs/2026-12-24-agent-connections-flows.md#4-生成与变更)、[断线恢复](../specs/2026-12-24-agent-connections-flows.md#5-断网与重新进入)分别检查预期调用。

## 全局约束

- 采用 [第七版草图](../specs/2026-12-23-agent-connections-desktop.png) 与 [手机长名样例](../specs/2026-12-23-agent-connections-mobile-long.png)。沿用 DashboardLayout、PAGE_TITLE_CLASS 和会话详情阅读列。生产页面不得出现预览样本、强制身份、计时模拟回复或伪造计费信息。
- `/agent/connections/` 位于 dashboard 路由组。Next 自动处理 `/web`。侧栏与命令面板同源，user 和 admin 只能看本人，demo、pending 不发 Agent 请求。
- 三个菜单分别手动打开，无常驻第二侧栏。离线置灰，菜单行尾无展开箭头和勾选列。只有会话行提供常显「…」。页头不放重复新建、工具徽标、改名或删除。
- 中、英、日三语，明暗主题，包含 reduced motion、键盘、触屏和中文输入法。沿用现有设计令牌、图标和组件，无新产品依赖。
- 只在浏览器保存按用户隔离的定位 ID。正文、草稿、设备密钥、目录和快照不写入持久存储。禁止页面卸载时取消机器任务。

## 评审重点

1. W1　中文字符跨块和 HTTP 200 业务错误都不能显示为正常完成。
2. W2、W3　切换账号、其他浏览器生成更新的回答、操作回执丢失时不能加载旧结果或重复发送。
3. W4　设备和目录同名时按完整 ID 选择，方向键与搜索回车也不能选离线行。
4. W5　编辑非当前行时不切走正在生成的会话，输入法回车不能误发送或误保存。
5. W6　长名、空会话、导航出现与消失、侧栏展开时，消息区和输入框保持同一宽度。

---

## 依赖与测试

按 [API 计划](2026-12-24-agent-connections-api.md) A1 固定类型。前端可用 API 设计的样例独立开发。Vitest 按仓库现状验证纯函数和请求，交互由真实浏览器补测。`AgentTarget` 是 machineId、harness、workspaceId、sessionId 四元组。`AgentSelection` 包括尚未选完、目录新建以及有 taskId 尚未绑定的状态。`AgentEvent` 使用 type 判别，`AgentTaskInput` 使用 action 判别。标记为可空的字段不能转为空字符串。 W6 运行前按 [浏览器回归说明](../../../test/e2e/web_glass/README.md) 在同一个 shell 准备独立的 `browser_deps`，测试脚本以 web/out 提供页面，使用受控 HTTP 响应。

## 文件与职责

| 任务 | 创建 | 修改 | 测试 |
| --- | --- | --- | --- |
| W1 类型、请求和增量解码 | `web/src/lib/api/agent.ts`<br>`web/src/lib/api/agent-stream.ts` | `web/src/lib/api-client.ts`<br>`web/src/lib/types.ts` | `web/src/lib/api/agent.test.ts` |
| W2 连续事件与消息窗口 | `web/src/components/agent/transcript.ts`<br>`web/src/components/agent/messages.ts` | — | `web/src/components/agent/transcript.test.ts` |
| W3 选择记忆与跨页面恢复 | `web/src/components/agent/selection.ts`<br>`web/src/components/agent/recovery.ts`<br>`web/src/components/agent/use-agent-session.ts` | — | `web/src/components/agent/recovery.test.ts` |
| W4 三级选择与权限边界 | `web/src/components/agent/catalog.ts`<br>`web/src/components/agent/destination-bar.tsx`<br>`web/src/components/agent/connect-help.tsx` | `web/src/locales/zh.json`<br>`web/src/locales/en.json`<br>`web/src/locales/ja.json` | `web/src/components/agent/catalog.test.ts` |
| W5 行内管理与发送 | `web/src/components/agent/session-row.tsx`<br>`web/src/components/agent/composer.tsx`<br>`web/src/components/agent/actions.ts` | `web/src/components/agent/destination-bar.tsx`<br>`web/src/components/agent/use-agent-session.ts`<br>`web/src/locales/zh.json`<br>`web/src/locales/en.json`<br>`web/src/locales/ja.json` | `web/src/components/agent/actions.test.ts` |
| W6 接入控制台、阅读区与宽度回归 | `web/src/app/(dashboard)/agent/connections/page.tsx`<br>`web/src/components/agent/agent-reader.tsx` | `web/src/lib/nav.ts`<br>`web/src/components/session-detail/session-transcript.tsx`<br>`web/src/components/chat/chat-message.tsx`<br>`web/src/components/chat/assistant-message.tsx`<br>`web/src/locales/zh.json`<br>`web/src/locales/en.json`<br>`web/src/locales/ja.json` | `test/e2e/agent_connection/web.cjs`<br>`web/src/lib/nav.test.ts` |

路径均相对工作树根目录。下文用断言伪代码给出测试输入和期望，命令在根目录执行。每项最后核对本行文件与 `rtk git status --short`、`rtk git diff --check`，含新增文件。提交信息仅划分改动范围，获得用户提交授权后才可提交。

### W1　类型、请求和增量解码

**文件**　上表 W1 行。types.ts 声明协议结构，agent.ts 定义六个请求，agent-stream.ts 仅解码事件。api-client.ts 合并 agentApi。

**接口**　使用 `API_BASE`、`API_PREFIX`、`request`、`fetchWithAuth` 和 API 设计第 3 节。提供 `listAgentMachines(signal): Promise<AgentMachine[]>`、`getAgentCatalog(query, signal): Promise<AgentCatalogPage>`、`submitAgentTask(input, signal): Promise<AgentTaskSummary>`、`getAgentTask(id, signal): Promise<AgentTaskSummary>`、`getLatestAgentTask(target, signal): Promise<AgentTaskSummary | null>`、`streamAgentTask(id, after, signal): AsyncIterable<AgentEvent>`。signal 为 AbortSignal，id 为字符串，after 为数字，query 为 AgentCatalogQuery。

- 在本行测试文件编写 `agent transport`。

```text
assert decode(splitAtEveryByte("重连时"), blankLine, twoEvents).seq == [3,4]
assert partialLineAtEOF.applied == 0 && badType.rejected && badTaskId.rejected
assert http200({error:{code:10009}}).error.code == 10009
assert latest({task:null}) == null && streamQuery("r01",3).after == "3"
assert expiredJWT.refreshes == 1 && abort.toasts == 0
```

- 运行 `rtk npm --prefix web run test -- src/lib/api/agent.test.ts`，预期agentApi 和流解码器缺失。
- 按字段表添加类型与枚举联合。普通请求统一从 `API_PREFIX` 派生，查询串用 URLSearchParams，POST 只含动作白名单字段。识别顶层 error，显式解出 machines、task。
- 流使用 fetchWithAuth 和 application/x-ndjson。按 UTF-8 增量解码，缓存未完行，忽略空行，逐行验证类型、ID 和序号。非法或残缺数据停止当前流并释放 reader。
- 重跑 `rtk npm --prefix web run test -- src/lib/api/agent.test.ts`，预期通过，断包、取消和认证刷新不丢事件。
- 核对变更范围。建议提交信息为 `feat(web): 接入 Agent 请求和流解析`。

### W2　连续事件与消息窗口

**文件**　上表 W2 行。transcript.ts 合并事件，messages.ts 映射 MessageItem。

**接口**　使用 W1 的 AgentEvent 和现有 `MessageItem`。提供 `applyEvent(state: TranscriptState, event: AgentEvent): TranscriptState`、`toMessages(state: TranscriptState): MessageItem[]`，TranscriptState 包含 taskId、lastAppliedSeq、history、实时消息、tool、before 和终态。

- 在本行测试文件编写 `agent transcript`。

```text
assert apply([1,2,3,3,4,5]) == apply([1,2,3,4,5])
assert apply([1,2,4]).lastAppliedSeq == 2 && apply([1,2,4]).gap
assert userCount("重连为什么会丢消息？") == 1 && answer == "重连时跳过了离线期间的消息。"
assert apply([user,bound]).target == apply([bound,user]).target
assert history([h1,h2],[h2,h3]).ids == [h1,h2,h3] && sameTextDifferentIDs.count == 2
assert done.disablesFollow && error.preservesPartialText && EOF.terminal == false
```

- 运行 `rtk npm --prefix web run test -- src/components/agent/transcript.test.ts`，预期事件合并函数未定义。
- 按任务隔离状态。忽略重复，遇缺口立即停，应用成功再推进序号。合并 user 临时消息，按 taskId 和 messageId 拼接 delta，tool 只保留名称和阶段。bound 只绑定一次，done 或 error 结束。
- 按原生 messageId 合并历史，切换窗口无法对齐时重建。生成结束后用原生历史整页替换本轮，禁止按文本猜重。数字下标只在渲染层稳定分配，未知时间留空。
- 重跑 `rtk npm --prefix web run test -- src/components/agent/transcript.test.ts`，预期通过，完整回放和带重复序号的回放一致。
- 核对变更范围。建议提交信息为 `feat(web): 归并可回放的原生消息`。

### W3　选择记忆与跨页面恢复

**文件**　上表 W3 行。selection.ts 限定可持久字段，recovery.ts 选择任务和续传位置，Hook 管理请求与清理。

**接口**　使用 W1 的六个请求及 W2 的 applyEvent。提供 `resolveReplay(input: RecoveryInput): ReplayDecision` 和 `useAgentSession(userId: number): AgentSessionView`。ReplayDecision 区分按 ID 查证、订阅、在线历史、离线只读与等待。AgentSessionView 暴露 `selection`、`machines`、`catalog`、`transcript`、`status`、`select(target: AgentSelection): void`、`submit(input: AgentTaskInput): Promise<void>`、`reconnect(): void`。

- 在本行测试文件编写 `agent recovery`。

```text
assert recover(memory=3).after == 3 && recover(reload=true).after == 0
assert recover(local=r01, latest=r02, offline=true).taskId == r02
assert recover(local=r01, latest=null, offline=true).replay == none
assert lostSubmitResponse.postCount == 1 && nextRequest == GET(taskId)
assert lateResult(afterLogout | changedTarget).applied == 0 && oldStorage.cleared
assert reopen(unboundCreate).taskId == original && manualReconnect.posts == 0
```

- 运行 `rtk npm --prefix web run test -- src/components/agent/recovery.test.ts`，预期无按账号恢复及请求生命周期逻辑。
- 只在用户确认后读 `aris.agent.selection.v1.<userId>`。发送前保存目标和待核实 taskId，重复点击合并。同一账号按完整目标在内存保存草稿。退出清除账号数据，切换视图时递增版本并取消读者。
- 进入、恢复前台及可见期间每 15 秒刷新摘要。先按 ID 查未决提交，再查活动生成、完整目标 latest、在线 history。latest=null 不回退旧任务。未绑定 create 按任务呈现。完成的回放在机器在线且无新任务时重读原生历史。
- 只订阅当前目标，切换和卸载中止本页读取。内存有连续消息才用非零 after。遇 EOF、缺口或轮转先查摘要，按 1、2、4、8、15 秒上限加抖动重连。持续无进展时停止并提供只读重连。
- 重跑 `rtk npm --prefix web run test -- src/components/agent/recovery.test.ts`，预期通过，断流和重新打开均未产生第二次写请求。
- 核对变更范围。建议提交信息为 `feat(web): 恢复同一任务并隔离账号状态`。

### W4　三级选择与权限边界

**文件**　上表 W4 行。catalog.ts 负责可选性和分组，destination-bar.tsx 组合三个 Popover，connect-help.tsx 提供接入与权限说明。

**接口**　使用 W3 的 AgentSessionView、Popover、TruncatedText、ProviderIcon。提供 `DestinationBar({view}: {view: AgentSessionView}): ReactElement`、`canSubmit(view: AgentSessionView, input: AgentTaskInput): boolean`。

- 在本行测试文件编写 `agent catalog`。

```text
assert choose(offline, click | touch | enter).changed == false
assert choose(newMachine).next == [machine,null,null] && openMenus == 0
assert choose(currentHarness).draft == original && choose(otherHarness).session == null
assert filterByPath("a/repo").selectedId != filterByPath("b/repo").selectedId
assert loadCatalog(c07Part0,c08Part1).published == false && retry.part == 0
assert canSubmit(missingCapability | busy | missingCwd | offline, send) == false
```

- 运行 `rtk npm --prefix web run test -- src/components/agent/catalog.test.ts`，预期无清单与选择规则。
- 按当前设备和工具获取同一 catalogId 的所有页，完整后替换。10009 重读摘要并从第 0 页重取。失败保留上次结果和异常状态。目录按最近活动排序，会话按更新时间倒序，平局用 ID。
- 依次显示设备、Harness、会话，菜单只开一个，关闭、重选和 Esc 保留草稿。设备按类型显示图标，重名补短 ID。会话按工作目录分组，重名补父路径。搜索完整名称与目录，保留搜索词和滚动位置。
- 使用 aria-current 表示选中，键盘跳过禁用行，触屏不自动聚焦搜索框。能力取交集。目录不可写时仅开放安全 history，已选设备掉线保留只读回放。无设备时显示安装、初始化、启动、状态与停止说明。
- 重跑 `rtk npm --prefix web run test -- src/components/agent/catalog.test.ts`，预期通过，同名目标不串选，选中后没有自动弹出的下一层。
- 核对变更范围。建议提交信息为 `feat(web): 实现设备工具与目录会话选择`。

### W5　行内管理与发送

**文件**　上表 W5 行。session-row.tsx 负责独立行操作，composer.tsx 组织底部选择与输入，actions.ts 生成合法请求。

**接口**　使用 W4 的 canSubmit 和 DestinationBar、W3 的 submit、DeleteConfirmDialog、InputGroup。提供 `AgentComposer({view}: {view: AgentSessionView}): ReactElement`、`buildTask(target: AgentSelection, intent: ActionIntent, taskId: string): AgentTaskInput`。ActionIntent 按五种动作携带正文、标题或游标。

- 在本行测试文件编写 `agent actions`。

```text
assert newInFolder().postCount == 0 && firstPrompt.action == create
assert send(IME | shiftEnter | whitespace | 65537bytes | busy).postCount == 0
assert rename(unchanged | trimmedEmpty | 121runes | escape).postCount == 0
assert rename(otherRow).target == otherRow && active.draft == original && failedRename.keepsInput
assert delete(cancel).postCount == 0 && delete(confirm).action == archive
assert archiveOther.done.current == previous && archiveCurrent.done.selection.session == null
```

- 运行 `rtk npm --prefix web run test -- src/components/agent/actions.test.ts`，预期没有任务构造与行内管理逻辑。
- 「＋ 新建」仅在目录旁，首条消息才 create。发送使用 UUID v4，保留正文换行，按 UTF-8 64 KiB 校验。Enter 发送、Shift+Enter 换行、组合输入不提交。生成期间只编辑下一条草稿。
- 「…」独立于行选择。重命名选中原文，Enter 或保存提交，Esc 或取消还原，阻止输入框键盘冒泡。标题修剪后 1–120 字符，拒绝控制字符和未变化值。
- DeleteConfirmDialog 显示名称、设备、工具、完整工作目录和本机归档影响。Codex 补充可能连带子线程。点「确认删除」才提交 archive，等 done 后再移除目标。
- 非当前行的写任务通过摘要查完成状态，不占用当前订阅。失败保留原值与编辑内容。归档当前行清除回放、定位和草稿，不自动选择其他会话。按 Web 设计第 5 节翻译失败与恢复文案。
- 重跑 `rtk npm --prefix web run test -- src/components/agent/actions.test.ts`，预期通过，管理其他行不会影响正在阅读的会话。
- 核对变更范围。建议提交信息为 `feat(web): 支持新建发送与会话行操作`。

### W6　接入控制台、阅读区与宽度回归

**文件**　上表 W6 行。page.tsx 放 PermissionGuard 和页面，agent-reader.tsx 组合现有阅读布局、问题导航和输入区。共享组件只透传可选展示参数。

**接口**　使用 W3–W5、DashboardLayout、ReadingLayout、SessionTranscript、QuestionRail / QuestionMenu、`PAGE_TITLE_CLASS`。提供 `/web/agent/connections/` 页面，`AgentReader({view}: {view: AgentSessionView}): ReactElement` 及仅连接页传入的 `assistantHarness?: "codex" | "pi"`。

- 在本行测试文件编写 `agent connections layout`。

```text
assert nav(user | admin).connections && requests(demo | pending) == 0
assert header.title == "连接" && header.actions == [] && header.badges == []
for width in [320,390,768,1024,1280,1440]:
  assert maxDelta(short,long3,empty,switched, property=[left,width,height]) <= 1px
  assert document.scrollWidth <= viewport.width && clippedLabels.count(long3) == 3
assert composerWidth(768,sidebarOpen,fine) == 416 && composerWidth(1440,fine) == 720
assert menus(chooseDevice).count == 0 && menu(touch).longLabelVisible
assert enterEdit(other).doesNotSelect && pressEscape(deleteDialog).archiveCalls == 0
assert scrollUp().anchorStable && loadOlder().anchorStable && defaultShare.avatarUnchanged
assert IMEEnter.sends == 0 && cancelConfirmation.archiveCalls == 0
assert themeCount == 2 && locales == [zh,en,ja] && reducedMotion.noForcedScroll
```

- 运行 `rtk env -u NEXT_PUBLIC_API_BASE_URL npm --prefix web run build -- --webpack && rtk env NODE_PATH="$browser_deps/node_modules" node --test test/e2e/agent_connection/web.cjs`，预期导出页不存在，浏览器无法进入连接页。
- 为三个入口分别注入超长显示文本，保持底层设备 ID、工具枚举、会话 ID 不变。切换有提问、无提问、空选择三种状态，逐一记录输入框边界和页面滚动宽度。
- 在 NAV_GROUPS 的 data 之后新增 agent 组、连接项、Cable 图标与三语键。不设置 demoModule。页面默认 PermissionGuard，鉴权通过后挂载 Hook。用 `rtk npm --prefix web run test -- src/lib/nav.test.ts` 检查侧栏与命令面板。
- 用 PAGE_TITLE_CLASS 左对齐显示「连接」，字号 24 / 30 px，左边距 16 / 32 / 40 px。旁边次级会话标题单行截断。消息区独立滚动，桌面精细指针始终留 40 px 给问题导航。
- 阅读区与底部共用 768 px 上限，内边距默认 16 px、sm 起 24 px。三列允许收缩，上限分别为 `min(13rem, 34%)`、`min(9rem, 24%)`、`min(19rem, 40%)`。图标不缩，TruncatedText 单行省略，桌面悬浮看全文，触屏在菜单内换行。目录单独截断。
- 沿 SessionTranscript、ChatMessage、AssistantMessage 透传可选图标。只在连接页按 messagesScrollRootRef 管理贴底和载入更早消息的锚点，保留原会话详情、分享页的默认头像和滚动行为。
- 重跑 `rtk env -u NEXT_PUBLIC_API_BASE_URL npm --prefix web run build -- --webpack && rtk env NODE_PATH="$browser_deps/node_modules" node --test test/e2e/agent_connection/web.cjs`，预期通过，六个视口、三语与明暗主题均无横向溢出，长名不改变输入框尺寸。
- 核对变更范围。建议提交信息为 `feat(web): 将连接页接入控制台并锁定阅读列宽度`。

## 出口检查

- `rtk make web-lint` 的 lint、格式、类型和全套 Vitest 全绿。共享依赖软链下使用 W6 的 Webpack 构建，避免间接触发 npm ci。
- 检查 `web/out/agent/connections/index.html` 生成，直接刷新可达。浏览器复查两种主题、三语、触屏与键盘及已有 Session 和分享页。静态页面的模拟请求通过后进入联合验收。
