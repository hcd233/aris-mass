# 登录链路液态玻璃交互与转场衔接

> 日期：2026-12-15　状态：待评审

## 背景与意图

登录链路（门户 → 登录页 → 第三方 OAuth → 回调页 → 控制台）目前交互扁平：登录只有点击按钮这一种动作，页面之间是硬切或整页刷新，回调页只是一个无人值守的等待页，然后 `window.location.href` 直接刷新进控制台。

本次借用项目已引入的 Liquid Glass 组件库（`web/src/components/liquid-glass/`）重塑这条链路：

1. 登录页保持点击登录，不增加前置步骤。
2. 登录成功后，在进入控制台前插入一个“滑入控制台”的拖动确认条，确认后由 `sweepPage` 波纹扫过整页过渡到控制台。
3. 整条链路的页面切换都有自然的转场衔接：门户 CTA → 登录页/控制台、登录页 → 第三方授权、回调页 → 控制台。

## 目标

- **登录页保持点击**：GitHub / Google / Demo 三个入口仍是一次点击发起，维持现有主次与文案；不新增提供商选择步骤，也不把拖动条放到登录页。
- **完成后的参与式动作**：OAuth 回调兑换成功（含 `/login` 上处理 `code/state` 的分支）或 Demo 登录成功后，不自动跳转，展示“登录成功，滑入控制台”视图，用 `GlassSlideToConfirm` 同款的拖动确认触发 `sweepPage`，波纹后进入 `/dashboard/`。
- **三处转场自然衔接**：
  - 门户 CTA → 登录页（已登录时为控制台）：点击后从头像/按钮位置展开 Sweep，目标页在波纹后出现。
  - 登录页 → 第三方 OAuth：按钮 pending 后先切到与主题一致的交接封面并扫过，封面盖满后才离开本站；从 provider 返回回调页时用同一套视觉揭开，形成跨站往返的连续感。
  - 回调完成 → 控制台：拖动确认后 Sweep 波纹从滑块末端展开，控制台在波纹后出现。
- **两套主题都生效**：Moonshot 用液态玻璃外观；Anthropic 用普通 CSS 外观但走纸墨色，交互语义一致。
- **可访问与可降级**：滑块内建键盘操作（方向键、Home/End、长按 Space/Enter）；`sweepPage` 无法播放时（减少动效、无 WebGL、无 View Transition、页面隐藏、已有 transition 在播）直接导航，不阻塞登录。

## 非目标

- 不改变 OAuth 后端接口、路由、cookie、token 兑换与刷新逻辑。
- 不新增或调整 OAuth 提供商、顺序、品牌展示。
- 不改登录页的既有布局、主题/语言切换入口、安全提示。
- 不改控制台内部页面结构与数据加载；只处理进入控制台时的衔接。
- 不改现有偏好切换 Sweep（语言/主题）的行为与参数。
- 不新增 npm 依赖，不修改 `components/liquid-glass/` 下已锁定的上游逐字文件。

## 反对目标（视为失败）

- 让登录页的点击登录变慢或变多步；把拖动条放到登录页替代点击。
- 在 token 未兑换成功、用户信息未拿到前展示滑块或自动跳转。
- 减少动效 / 键盘用户 / 触屏用户被卡住，或动画失败导致无法进入控制台。
- 跨站返回出现白屏、主题闪烁、返回键回到回调页重放兑换。
- 三套主题/三语/多动效档位下行为或布局不一致。

## 约束

- 静态导出（`output: "export"`、`basePath: "/web"`、`trailingSlash: true`），无 SSR/Edge 依赖；站内路由一律通过 `next/link` / `next/navigation`，绕过路由器时统一用 `withBasePath`。
- `GlassSlideToConfirm` 按上游逐字复制到 `web/src/components/liquid-glass/`，保留 MIT 与署名，不改该目录内文件；安装时核对与现有 `engine.ts` 的接口一致（`SPRINGS.drag`、`light(view, { on, press, brief })`、`part` 折射、`GlassStyles` 等）。更新 `web/src/components/liquid-glass/README.md` 的接入表。
- 不新增依赖；上游 `GlassSlideToConfirm` 本身无 npm 依赖。
- 复用现有主题 Sweep 调色板（当前在 `web/src/lib/motion/preference-sweep.ts`）：Anthropic `#8b7355 / #b5543a / #d97757 / #faf8f5`，Moonshot `#595959 / #6e7b8c / #a8bdd8 / #ffeed9`。
- 新增文案补齐 en / zh / ja 三语；遵守 `web/CONTEXT.md` 与 `docs/agents/web-frontend.md` 的 Layout-Stable、动效档位（`data-motion-tier`）、移动端 lint 契约；`@keyframes` 名称全局唯一。
- 只有 Moonshot 且允许绘制玻璃时使用玻璃组件（`useMoonshotGlass()` 判定）；Anthropic 与 lite/still/降级环境使用无 WebGL 的普通外观，避免破坏纸墨 Motion World。
- 所有新增状态与 flag 不记录敏感信息；跨站标记使用一次性 `sessionStorage` 并在消费后清除。

## 交互与转场设计

### 1. 登录页（`/login`）：保持点击 + 离站交接

- 三个入口保持现有 `LoginButton` 点击登录；请求期间沿用现有 pending 反馈（Anthropic 下划线 / Moonshot 光晕）并防重。
- `api.oauth2Login(provider)` 成功返回 `redirectURL` 后：
  1. 写入一次性 `sessionStorage` 交接标记（记录刚离开以便返回时接续，不存 token）。
  2. 以被点击按钮为源用 `sweepPage` 播放离站 Sweep，将登录页转为一张主题匹配的全屏交接封面（主题底色 + Aris 标识，可按需带 provider 图标）；**等 Sweep 完整播完后**再执行 `window.location.href = redirectURL`。
     - 为了让离站既完整又不拖慢登录：使用项目已有扩展 `bare: true` 轻量波（只画波色/边缘/粒子，不拍整页快照、不做透镜/模糊），并配缩短的 `tune`；`change` 里同步切到交接封面（`flushSync`）。
     - `sweepPage` 没有完成回调：观察 `html[data-sweep]` 被清除（或等 `tune` 总时长到点）后再导航，并设一个短兜底定时器（约 ≤800ms）保证即使转场被跳过也一定会跳转；页面卸载前不截断正在播放的波纹。
     - 不修改 `components/liquid-glass/` 文件，也不依赖 View Transition 跨文档存活。
     - Sweep 不可用或失败时不等待动画，直接跳转。
- `api.oauth2Login` 失败时保持现有错误处理，不写标记、不播 Sweep。
- Demo 登录不离开本站：成功后不写交接标记，直接在登录页就地进入“登录完成”视图（见 §3）。

### 2. 回调页（`/callback` 及 `/login` 的 `code/state` 分支）：返回衔接

- 挂载时若检测到一次性交接标记：首帧先渲染同一张交接封面（避免跨站返回白屏/硬切），清除标记，再用 `sweepPage` 从与离站呼应的方位 / 颜色揭开真实内容（等待态 / 错误态 / 完成态）。
- 无标记（直接访问、刷新、失败重试回来）按正常入场，不播放揭幕。
- token 兑换期间保留现有轻量等待态；错误路径保持现有错误卡片与“返回登录”入口，不出现滑块。
- 兑换成功并完成 `handleCallback`（token 已存储、用户信息已拉取）后进入“登录完成”视图。
- **URL 清理与刷新**：兑换成功后立刻用 `history.replaceState` 去掉 URL 上的 `code` / `state` 查询串，避免刷新/重开时用已消费的 code 再次兑换。此时若用户刷新页面，本地凭据已就绪，直接按已登录进入 `/dashboard/`（跳过拖动仪式）；直接访问 `/callback/` 且无参数但已登录时同样直接进入控制台，不显示“缺少参数”错误。未登录访问无参数 `/callback/` 仍保持现有错误卡片。

### 3. 登录完成视图：滑入控制台

- **内容**：Aris 标记、登录成功 / 欢迎回来文案（有昵称时展示昵称确认身份）、以及一条占满表单列的拖动确认条。
- **拖动确认条**：
  - 尺寸取 48px（与登录按钮高度一致），宽度撑满表单列；instruction 三语文案（如“滑动进入控制台” / “Slide to enter console”）。
  - Moonshot（玻璃可绘制）：直接使用上游 `GlassSlideToConfirm`，`fillClassName` 取 Moonshot 主题 token。
  - Anthropic 及 lite/still/无 WebGL 等不绘制玻璃的环境：使用同语义的普通 CSS 滑块外观（纸墨风格，无折射与回弹），保留 `role="slider"`、相同键盘与拖动语义。实现放业务层，不修改 `components/liquid-glass/` 文件。
  - 键盘：方向键、PageUp/PageDown、Home/End、长按 Space/Enter（组件内置）；焦点环可见；确认过程防重。
  - 拖动中可用 `pullPage(slider)` 让页面随拉力略微前倾（由实现按复杂度决定是否接入；两主题一致）。
- **确认后的动作**：
  - 滑块进入 pending（“正在进入…”），触发 `sweepPage({ ...sweepFrom(slider), colors: 当前主题调色板, work, change })`。波纹从滑块末端展开，控制台在波纹后出现。
  - `change` 用 Next 客户端路由 `router.replace('/dashboard/')`（避免后退回到回调页再次兑换 code）。
  - 完成视图空闲时预取 `/dashboard/`；若目标页提交超出 `sweepPage` 的等待窗口，走其 late 分支（页面在波纹后出现），不阻塞。
  - `sweepPage` 返回 `false` 时直接导航，不等待动画。
  - 不额外用超时判定“导航失败”：`router.replace` 无 Promise/失败回调，提交慢时由 `sweepPage` 的 late 分支兜住。仅当确认过程中抛出未预期异常时，滑块回到起点并显示 `errorLabel` 提示重试。
- **状态**：不自动跳转；语言/动效档位切换保持在完成视图；滑块仅在同一视图内 idle → pending（异常时 error）。刷新页面视为已登录直接进入控制台（见 §2）。

### 4. 门户 CTA → 登录页 / 控制台

- 门户所有主 CTA（Hero、收尾 CTA、顶部导航、移动端抽屉）指向登录页或控制台时统一走自然转场：
  - 普通左键点击：`sweepPage` 以被点击 CTA 为源展开，`change` 交给 Next 客户端路由推入目标页；不可播放时直接正常导航。
  - ⌘/Ctrl/Shift/Alt + 点击、中键、右键等保留浏览器默认行为（新标签页打开），不拦截。
  - 已登录时 CTA 仍指向 `/dashboard/`，使用同样转场；`portalPrimaryCta` 逻辑不变。
  - 页脚链接、锚点导航链接、次级 GitHub 外链保持原有行为，不拦截。
- 若 Next App Router 的提交时序无法在 View Transition 内可靠完成，退化为两段式接力：先播放 Sweep 到主题色/品牌交接封面，再导航并在到达页揭幕；与 §2 的返回衔接共用实现。

### 5. 主题与外观边界

- Moonshot：液态玻璃（`GlassSlideToConfirm` + Sweep wave），与既有月光世界一致。
- Anthropic：纸墨色普通滑块（无折射/无弹性回弹）+ 同一套 Sweep 调色板；不出现玻璃折射。
- Sweep 调色板与偏好切换共用，保持全局 Sweep 语言一致；建议抽取共享常量供偏好切换与登录链路使用，但不改变偏好切换现有参数与行为。
- 新增文案三语补齐；滑块占满表单列宽度，状态文案切换不引起布局跳动。

## 边界与降级

- **降级**：`sweepPage` 返回 `false`（reduced motion / `still` / 无 WebGL2 / 无 View Transition / 页面隐藏 / 已有 sweep 在播）→ 直接执行 `change` 或导航。
- **无障碍**：滑块可键盘操作且有可见焦点环；触控轨道高度 48px；不强制手势；不自动跳转；主题/语言/动效档位切换不丢状态。
- **安全与数据**：交接标记不含凭据，仅用于提示“从 OAuth 返回并播放揭幕”；一次性消费并清除。
- **已登录访问 `/login`**：保持现有自动跳转逻辑不变（不引入滑动确认）。
- **Demo 登录失败**：保持现有错误提示，不进入完成视图。
- **OAuth 取消/错误返回**：不出现滑块，保留现有错误与返回登录路径。

## 留给实现者的决定

- 完成视图的具体排版、欢迎语/昵称展示、三语文案与 `fillClassName` 具体 token。
- 登录页离站交接封面的具体视觉（背景、品牌标记、是否显示 provider 图标）与返回揭幕的方位、颜色选取，仅使用现有 Sweep 能力，不写新 shader。
- 离站 Sweep 的完成判定（观察 `html[data-sweep]` 清除、`bare` 轻量波参数、缩短后的 `tune` 时长与兜底定时器的上限）实测调优，确保波纹完整且离站总延迟可控。
- Next App Router 客户端路由在 `sweepPage` View Transition 中的提交时序验证（预取、提交等待/超时）及不可达时的两段式接力实现。
- Anthropic 普通滑块的实现形态与是否复用同一外层组件承载 Moonshot 参数。
- 测试落点与新增用例（纯函数单测、`test/e2e/web_glass` 扩展、三语 × 两主题 × 三档位 / 键盘 / 无 WebGL 的浏览器回归）。

## 验收

三语 × 两主题 × 桌面/触屏下验证：

1. 门户普通点击主 CTA → 登录页/控制台有连贯 Sweep、无白闪；修饰键与中键仍按浏览器默认打开新标签。
2. 登录页点击任一 provider：请求中 pending 且防重；成功后完整播放离站 Sweep 到交接封面后再跳转（不被卸载截断、总延迟受限）；返回回调页时从该封面揭幕，进入等待 →（失败则错误卡片）；Demo 成功直接进入完成视图。
3. 完成视图只在 token 与用户信息就绪后出现，不自动跳转；键盘、拖动、快滑均可确认；确认后波纹从滑块末端展开、控制台在波纹后出现、后退不回到回调页。
4. 减少动效、无 WebGL、页面隐藏时 `sweepPage` 不播放但仍能正常进入控制台；Anthropic 下无玻璃绘制且交互一致；Moonshot 下仅一套滑块状态提示。
5. `npm run lint && npm run format:check && npm run typecheck && npm run test` 与 `next build --webpack` 通过；`test/e2e/web_glass` 通过并新增登录交接与滑入用例。
