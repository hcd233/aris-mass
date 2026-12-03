---
name: visit-prod-web
description: 通过原生 browser-use（连接的真实 Chrome/Edge 浏览器）只读访问生产 Web 控制台 https://api.lvlvko.top/web/，检查登录状态、引导 OAuth2 登录（GitHub/Google）、浏览 Dashboard 及各管理页面（Sessions、API Keys、Models、Audit、Cron 等）。当用户说"打开/看一下线上 Web 后台/管理页面/dashboard/控制台"、"浏览器打开生产页面"、"看看线上页面长什么样"、"检查一下我登录了没有"时使用本 skill，即使没有提到"skill"或"浏览器"字样。
---

# visit-prod-web

用原生 browser-use 操控用户的真实浏览器查看 aris-mass 生产 Web 控制台，定位是**只读浏览**：访问页面、切换页面、查看内容。

## 浏览器工具选择（按优先级）

1. **首选：原生 browser-use** —— 先加载 `browser-use` skill 读取完整使用说明（API 以其为准），通过持久 `node_repl` MCP（`mcp__node-repl__node_repl`）执行 `@qoder-space/browser-use` 的 `createBrowserAgent`，操控外部 Chrome/Edge。本 skill 只记录本项目的具体用法。
2. **降级：chrome-devtools MCP** —— 若原生 browser-use 不可用（skill 不存在、加载失败、浏览器连接器无法建立连接且无法恢复），用 `mcp_list` 查找 chrome-devtools 类 MCP（如 `chrome-devtools` / `chrome-devtools-mcp`），按其快照/导航/点击工具完成同样的只读浏览流程。
3. **兜底：停止** —— 两者都没有时停止操作，明确提醒用户当前缺少浏览器能力，需要安装/启用 browser-use 所需的浏览器连接组件，或配置 chrome-devtools MCP。不要改用 Playwright，不要自己 launch Chrome。

## 适用边界

- 本 skill 只负责"看"：不点击会修改数据的按钮（创建、删除、保存、编辑、Logout），除非用户明确要求并确认影响。
- 涉及生产数据查询、日志排障、traceId 追踪走 `query-prod-log`；HTTP/API 调用走 `call-api`；K8s 服务状态走 `operate-prod-service`。

## 前置

1. 浏览器脚本一律通过 `node_repl` MCP 执行，不要用 Bash heredoc 跑 node 脚本。
2. browser-use 操控的是用户真实浏览器（外部 Chrome/Edge），登录态保存在浏览器 profile 中，天然跨轮次、跨会话保留；不要假设全新 profile。
3. 每个 Turn 初始化一次 Agent；`node_repl_reset`、空闲回收、宿主应用重启、连接器重连、浏览器重启后都必须重新 `createBrowserAgent`，不要跨 Turn 复用 Agent。

## 核心工作流

### 1. 初始化并选择浏览器

```js
var { createBrowserAgent } = await import('@qoder-space/browser-use');
var agent = await createBrowserAgent();
var browserChoices = await agent.browsers.list();
nodeRepl.write(browserChoices);
var browser = await agent.browsers.get(browserChoices[0].id);
```

- 只有一个 ready 浏览器时直接用它的 id；多个时按 family、profile 和用户指代选择；仍有歧义就停下问用户。不要猜 id，不要在 Chrome 和 Edge 之间自行降级。
- 连接器报错（`BROWSER_CONNECTOR_*`、`TURN_CONTEXT_REQUIRED` 等）先按 `browser-use` skill 的排障说明处理；无法恢复则走降级链。

### 2. 打开生产 Web 控制台

先找用户已有页签，优先复用（登录态通常已在）：

```js
var userTabs = await browser.user.openTabs();
nodeRepl.write(userTabs);
```

- 存在 `api.lvlvko.top` 页签时，按 title/URL 精确匹配后 `var tab = await browser.user.claimTab(match);`，不要盲目取第一个。
- 没有匹配页签则新开：

```js
var tab = await browser.tabs.new();
await tab.goto('https://api.lvlvko.top/web/');
await tab.ax.write('state', { disableDiffing: true });
```

### 3. 判断登录状态

用最新 AX 快照：

```js
var state = await tab.ax.get('state', { disableDiffing: true });
nodeRepl.write(state);
```

- **已登录**：URL 是 `/web/` 或 `/web/<页面>`；快照里有左侧 `navigation`（Dashboard、Sessions、API Keys、Models、Cron Audit 等链接）和顶部用户信息（头像、用户名、角色、Logout 按钮）。
- **未登录**：URL 被重定向到 `/web/login/`；快照里只有 "Aris MaaS" 品牌区 + 两个登录按钮（GitHub / Google），没有侧边栏。

### 4. 未登录 → 引导用户登录

1. 从最新快照确认登录按钮，用 Playwright 语义定位点击（按钮若是链接则用 `link` role）：
   ```js
   await tab.playwright.getByRole('button', { name: 'GitHub', exact: true }).click();
   ```
2. 浏览器跳到 GitHub/Google 的 OAuth2 授权页。**这一步必须由真人完成**——授权页要用户输账号或选账号，AI 代替不了，也绝不能读取或代填凭据。
3. 调用 `await tab.requestManualHandoff();` 把真实浏览器窗口交给用户，**明确提示用户**在浏览器中完成 GitHub/Google 授权，然后本轮停止等待用户确认。
4. 用户确认后（下一轮）：重新初始化 Agent，按第 2 步重新匹配/接管页签，用 AX 快照确认已进入 Dashboard（出现侧边栏）。
5. 登录态保存在用户真实浏览器 profile 中，之后轮次直接访问即可，不需要反复登录。

### 5. 已登录 → 浏览

- 切页面：从**最新 AX 快照**取语义定位 → `await tab.playwright.getByRole('link', { name: 'Sessions', exact: true }).click();` → 再取快照看结果。
- 等页面就绪：`await tab.playwright.waitForURL('**/web/sessions/**')`，或对目标 locator 显式等待。
- 视觉确认：需要看渲染效果时截图并回显：
  ```js
  var imageBytes = await tab.screenshot({ format: 'png' });
  await nodeRepl.emitImage(`data:image/png;base64,${Buffer.from(imageBytes).toString('base64')}`);
  ```
  仅看内容时优先 AX 快照（文本 a11y 树，token 开销远小于截图）。

### 6. 跨轮与清理

- agent 新建的页签默认在 Turn 结束或中断时自动关闭；纯只读浏览不需要额外处理。
- 需要下一轮继续同一页签时：`await tab.markHandoff();`（下一轮恢复并清除旧标记，再按需重新标记）。
- 把真实窗口交给用户用 `requestManualHandoff()`；不要把登录页或敏感中间页 `markDeliverable()`。
- 超时或浏览器断连时结果可能未知：重建 Agent 并先观察当前页面，确认不会重复副作用后再重试。

## 关键机制（为什么这么做）

- **AX 索引只属于最新快照**：导航、点击、弹窗、frame 变化后必须重新观察，不要复用旧索引。
- **观察优先级**：AX 快照 → Playwright role/label/test-id 定位 → 截图（token 开销从低到高）。
- **浏览器动作必须顺序 await**：不要用 `Promise.all` 并发执行浏览器交互；到决策点停下看结果。
- **登录必须真人操作**：OAuth2 授权涉及账号密码/账号选择，agent 无法代替；"`requestManualHandoff()` + 提示用户 + 停止等待" 是流程的一部分，不是可跳过步骤。
- **凭据红线**：绝不要求用户把密码、验证码、token、cookie 输入聊天或 REPL；页面需要输入时一律交给用户在真实浏览器完成。

## 常见页面（侧边栏导航，2026-08 实测）

| 链接 | URL | 内容 |
|------|-----|------|
| Dashboard | /web/ | 资源概览（API Keys / Sessions / Endpoints / Models 计数）+ 调用趋势、成功率、Token 吞吐等图表 |
| Sessions | /web/sessions/ | 会话列表 |
| Shares | /web/shares/ | 分享 |
| API Keys | /web/apikeys/ | API Key 管理 |
| Endpoints | /web/endpoints/ | 端点管理 |
| Models | /web/models/ | 模型列表 |
| Blocked Words | /web/blocked/ | 拦截词 |
| Model Call Audit | /web/audit/model/ | 模型调用审计 |
| Cron Jobs | /web/cron/ | 定时任务 |
| Cron Audit | /web/audit/cron/ | 定时任务执行审计（traceId、状态、耗时） |
| Monitor | /web/monitor/ | 监控 |
| Training Data | /web/dataset/ | 训练数据 |
| Agent Traces | /web/trace/ | Agent 追踪 |
| Profile | /web/profile/ | 个人资料 |

## 边界与安全

- 不在回复中粘贴 JWT/cookie 等敏感值。
- 页面数据异常或用户想深挖线上问题，建议转 `query-prod-log` 按 traceId 排查。
- 原生 browser-use 与 chrome-devtools MCP 都不可用时，停下来提醒用户安装/启用对应能力，不要临时改用 Playwright 或自行启动浏览器。
