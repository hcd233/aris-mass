# 登录链路液态玻璃交互与转场衔接 实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 登录页保持点击登录并在离站时用 Sweep 交接，登录成功后展示“滑入控制台”拖动确认条并以 Sweep 进入控制台，门户 CTA 通过 Sweep 自然进入登录页/控制台。

**Architecture:** 纯逻辑（交接标记、URL 清理、入口状态、点击修饰键）集中在 `web/src/lib/motion/login-flow.ts`；`sweepPage` 的调用统一封装在 `web/src/lib/motion/login-transition.ts`，并由 `route-sweep.ts` + `SweepRouteWatcher` 等待 Next 路由提交；门户 CTA 经 `useSweepLink` 接入；登录完成视图由 `EnterSlide`（Moonshot 用上游 `GlassSlideToConfirm`，Anthropic/降级用普通 CSS 滑块）与 `LoginComplete` 承载；登录页与回调页共用 `useArrivalReveal` 做返回揭幕。

**Tech Stack:** Next.js 16 App Router（静态导出）、React 19、TypeScript、Tailwind v4、vitest、上游 liquid-glass 组件（逐字复制）。

**Spec:** `docs/superpowers/specs/2026-12-15-login-flow-liquid-glass-design.md`

## Global Constraints

- 静态导出：`output: "export"`、`basePath: "/web"`、`trailingSlash: true`；不引入 SSR/Edge 依赖、不新增 npm 依赖。
- `GlassSlideToConfirm` 从上游逐字复制到 `web/src/components/liquid-glass/glass-slide-to-confirm.tsx`，不修改 `components/liquid-glass/` 内任何文件；保留 MIT 与署名；更新 README。
- 不修改后端接口、OAuth 路由、cookie、token 逻辑；不调整 provider 顺序/品牌。
- Sweep 调色板：Anthropic `["#8b7355", "#b5543a", "#d97757", "#faf8f5"]`，Moonshot `["#595959", "#6e7b8c", "#a8bdd8", "#ffeed9"]`；不修改 `glass-sweep.ts`。
- `sweepPage` 返回 `false` 时一律直接执行 `change`/导航，不阻塞；不在长波纹未播完时被页面卸载截断。
- 新文案补齐 en / zh / ja；滑块占满表单列，状态文案切换不引起布局跳动；`@keyframes` 名称全局唯一；遵守移动端 lint 契约。
- Glass 外观只在 Moonshot 且 `useMoonshotGlass()` 可用时使用；Anthropic 与降级环境用普通 CSS 滑块。
- 所有开发在 `.worktrees/` 的 feature 分支进行（`feature/login-liquid-glass-2026-12-15`）；每个任务完成相关单测与类型检查后提交。

## Review Focus

1. `/login` 已有“已登录自动跳转 dashboard”的 effect 会在刚完成登录时抢先跳走 → `shouldAutoRedirectToDashboard` 单测 + 登录页仅在非完成态跳转。
2. 成功后停在完成视图时刷新，或直接访问已登录且无参数的 `/callback/` → `cleanAuthUrl` + `resolveCallbackEntry` 单测 + 回调/登录页接线，不得显示缺少参数错误或重放 code。
3. 门户 CTA 的 ⌘/Ctrl/Shift/Alt、中键、右键点击 → `isModifiedClick` 单测 + `useSweepLink` 放行浏览器默认行为。
4. `sweepPage` 返回 `false`（减少动效 / 无 WebGL / 页面隐藏 / 已有 sweep）→ 三个执行器均只导航一次且不挂起滑块 → `login-transition.test.ts` 覆盖。
5. 离站 Sweep 被中断/永不结束，或交接标记未消费 → 兜底定时器只导航一次 + 标记一次性消费 → `login-flow.test.ts` 与 `login-transition.test.ts` 覆盖。

---

### Task 1: 安装 GlassSlideToConfirm 与共享 Sweep 调色板

**Files:**
- Create: `web/src/components/liquid-glass/glass-slide-to-confirm.tsx`（上游逐字复制）
- Create: `web/src/lib/motion/sweep-palette.ts`
- Create: `web/src/lib/motion/sweep-palette.test.ts`
- Modify: `web/src/lib/motion/preference-sweep.ts`
- Modify: `web/src/components/liquid-glass/README.md`

**Interfaces:**
- Produces: `SWEEP_PALETTE: Record<"anthropic" | "moonshot", readonly [string, string, string, string]>`、`sweepColorsForTheme(theme: string): readonly string[]`（`sweep-palette.ts`）；`GlassSlideToConfirm` 组件（上游签名）。

- [ ] **Step 1: 逐字复制上游组件**

```bash
curl -fsSL https://raw.githubusercontent.com/bilalgursen/liquid-glass/main/src/components/liquid-glass/glass-slide-to-confirm.tsx \
  -o web/src/components/liquid-glass/glass-slide-to-confirm.tsx
```

不要改动文件内容；随后运行 `cd web && npx tsc --noEmit` 验证与现有 `engine.ts` / `glass-layer.ts` 接口兼容（缺接口时把同名上游文件同步到匹配版本，保留 `glass-sweep.ts` 的 `bare`/`replace` 扩展）。

- [ ] **Step 2: 写失败测试**

`web/src/lib/motion/sweep-palette.test.ts`：

```ts
import { expect, it } from "vitest";
import { SWEEP_PALETTE, sweepColorsForTheme } from "./sweep-palette";

it("按主题返回偏好切换同一套 Sweep 调色板", () => {
  expect(SWEEP_PALETTE.anthropic).toEqual(["#8b7355", "#b5543a", "#d97757", "#faf8f5"]);
  expect(SWEEP_PALETTE.moonshot).toEqual(["#595959", "#6e7b8c", "#a8bdd8", "#ffeed9"]);
  expect(sweepColorsForTheme("moonshot")).toEqual(SWEEP_PALETTE.moonshot);
  expect(sweepColorsForTheme("unknown")).toEqual(SWEEP_PALETTE.anthropic);
});
```

- [ ] **Step 3: 运行测试确认失败**

Run: `cd web && npx vitest run src/lib/motion/sweep-palette.test.ts`
Expected: FAIL（模块不存在）。

- [ ] **Step 4: 实现调色板并接入 preference-sweep**

创建 `sweep-palette.ts`，导出 `SWEEP_PALETTE` 与 `sweepColorsForTheme`；`preference-sweep.ts` 删除本地 `colors` 常量，改用 `SWEEP_PALETTE[theme === "moonshot" ? "moonshot" : "anthropic"]`，其余行为不变。

- [ ] **Step 5: 运行测试与类型检查**

Run: `cd web && npx vitest run src/lib/motion/sweep-palette.test.ts src/lib/motion/preference-sweep.test.ts && npx tsc --noEmit`
Expected: PASS。

- [ ] **Step 6: 更新 README 并提交**

`web/src/components/liquid-glass/README.md` 的使用位置表新增一行：`| 登录完成滑入控制台 | GlassSlideToConfirm | 拖动确认后触发 sweepPage 进入控制台；Moonshot 玻璃、Anthropic 纸墨普通滑块 |`，并在顶部来源说明中保留 MIT 署名。

```bash
git add web/src/components/liquid-glass/glass-slide-to-confirm.tsx web/src/components/liquid-glass/README.md web/src/lib/motion/sweep-palette.ts web/src/lib/motion/sweep-palette.test.ts web/src/lib/motion/preference-sweep.ts
git commit -m "feat(web): 引入 GlassSlideToConfirm 并共享 Sweep 调色板"
```

---

### Task 2: 登录链路纯逻辑（交接标记、URL 清理、入口判断、点击修饰键）

**Files:**
- Create: `web/src/lib/motion/login-flow.ts`
- Create: `web/src/lib/motion/login-flow.test.ts`

**Interfaces:**
- Produces:
  - `LOGIN_HANDOFF_KEY = "login.handoff.v1"`
  - `isModifiedClick(event: Pick<MouseEvent, "button" | "metaKey" | "ctrlKey" | "shiftKey" | "altKey">): boolean`
  - `cleanAuthUrl(pathname: string, search: string): string`
  - `hasLoginHandoff(storage?: Pick<Storage, "getItem">): boolean`
  - `markLoginHandoff(storage?: Pick<Storage, "setItem">): void`
  - `consumeLoginHandoff(storage?: Pick<Storage, "getItem" | "removeItem">): boolean`
  - `resolveCallbackEntry(input: { hasParams: boolean; isLoading: boolean; authenticated: boolean }): "params" | "wait" | "redirect" | "error"`
  - `shouldAutoRedirectToDashboard(input: { completed: boolean; accessToken: string | null; user: unknown | null }): boolean`

- [ ] **Step 1: 写失败测试**

`web/src/lib/motion/login-flow.test.ts`：

```ts
import { expect, it } from "vitest";
import {
  cleanAuthUrl,
  consumeLoginHandoff,
  hasLoginHandoff,
  isModifiedClick,
  markLoginHandoff,
  resolveCallbackEntry,
  shouldAutoRedirectToDashboard,
} from "./login-flow";

const click = (over = {}) => ({ button: 0, metaKey: false, ctrlKey: false, shiftKey: false, altKey: false, ...over });

it("普通左键才允许拦截，修饰键与中键放行", () => {
  expect(isModifiedClick(click())).toBe(false);
  expect(isModifiedClick(click({ metaKey: true }))).toBe(true);
  expect(isModifiedClick(click({ ctrlKey: true }))).toBe(true);
  expect(isModifiedClick(click({ button: 1 }))).toBe(true);
});

it("清理 code/state，保留其它查询参数", () => {
  expect(cleanAuthUrl("/web/callback/", "?code=a&state=b")).toBe("/web/callback/");
  expect(cleanAuthUrl("/web/callback/", "?x=1&code=a&state=b&y=2")).toBe("/web/callback/?x=1&y=2");
});

it("交接标记只消费一次，存储异常不抛错", () => {
  const store = new Map<string, string>();
  const storage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) };
  expect(hasLoginHandoff(storage)).toBe(false);
  markLoginHandoff(storage);
  expect(hasLoginHandoff(storage)).toBe(true);
  expect(consumeLoginHandoff(storage)).toBe(true);
  expect(consumeLoginHandoff(storage)).toBe(false);
  const broken = { getItem: () => { throw new Error("x"); }, setItem: () => { throw new Error("x"); }, removeItem: () => { throw new Error("x"); } };
  expect(hasLoginHandoff(broken)).toBe(false);
  expect(consumeLoginHandoff(broken)).toBe(false);
});

it("回调入口在有参数/等待鉴权/已登录重定向/未登录报错间判定", () => {
  expect(resolveCallbackEntry({ hasParams: true, isLoading: true, authenticated: false })).toBe("params");
  expect(resolveCallbackEntry({ hasParams: false, isLoading: true, authenticated: false })).toBe("wait");
  expect(resolveCallbackEntry({ hasParams: false, isLoading: false, authenticated: true })).toBe("redirect");
  expect(resolveCallbackEntry({ hasParams: false, isLoading: false, authenticated: false })).toBe("error");
});

it("完成视图展示期间不触发已登录自动跳转", () => {
  expect(shouldAutoRedirectToDashboard({ completed: true, accessToken: "a", user: {} })).toBe(false);
  expect(shouldAutoRedirectToDashboard({ completed: false, accessToken: "a", user: {} })).toBe(true);
  expect(shouldAutoRedirectToDashboard({ completed: false, accessToken: null, user: {} })).toBe(false);
});
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd web && npx vitest run src/lib/motion/login-flow.test.ts`
Expected: FAIL（模块不存在）。

- [ ] **Step 3: 实现 `login-flow.ts`**

默认 `storage` 参数需兼容 SSR：`typeof sessionStorage === "undefined" ? null : sessionStorage`；所有存储读写包 `try/catch`，失败返回 false/静默。`cleanAuthUrl` 解析 `new URLSearchParams(search)`，删除 `code`、`state` 后重建查询串，空查询时不带 `?`。

- [ ] **Step 4: 运行测试确认通过**

Run: `cd web && npx vitest run src/lib/motion/login-flow.test.ts`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add web/src/lib/motion/login-flow.ts web/src/lib/motion/login-flow.test.ts
git commit -m "feat(web): 增加登录交接与回调入口纯逻辑"
```

---

### Task 3: Sweep 执行器与路由提交等待

**Files:**
- Create: `web/src/lib/motion/route-sweep.ts`
- Create: `web/src/lib/motion/route-sweep.test.ts`
- Create: `web/src/components/motion/sweep-route-watcher.tsx`
- Modify: `web/src/app/layout.tsx`
- Create: `web/src/lib/motion/login-transition.ts`
- Create: `web/src/lib/motion/login-transition.test.ts`

**Interfaces:**
- Produces:
  - `waitForRouteCommit(href: string, timeoutMs?: number): Promise<void>`、`reportRouteCommit(pathname: string): void`（`route-sweep.ts`）
  - `HANDOFF_SWEEP_TUNE`、`HANDOFF_FALLBACK_MS = 900`
  - `playHandoffSweep(input: { control: Element; colors: readonly string[]; onCover: () => void; onStarted?: () => void; navigate: () => void }): void`
  - `playArrivalSweep(input: { colors: readonly string[]; change: () => void }): void`
  - `navigateWithSweep(input: { control: Element | null; href: string; colors: readonly string[]; navigate: () => void }): Promise<void>`
  - `SweepRouteWatcher` 组件（挂载于根布局）。

- [ ] **Step 1: 写失败测试**

`route-sweep.test.ts`：

```ts
import { afterEach, expect, it, vi } from "vitest";
import { reportRouteCommit, waitForRouteCommit } from "./route-sweep";

afterEach(() => vi.useRealTimers());

it("路由提交由 watcher 上报解析，尾斜杠归一", async () => {
  const p = waitForRouteCommit("/login");
  reportRouteCommit("/login/");
  await expect(p).resolves.toBeUndefined();
});

it("超时也释放等待，避免滑块挂死", async () => {
  vi.useFakeTimers();
  const p = waitForRouteCommit("/dashboard/", 1500);
  await vi.advanceTimersByTimeAsync(1500);
  await expect(p).resolves.toBeUndefined();
});
```

`login-transition.test.ts`（mock `@/components/liquid-glass/glass-sweep` 提供 `sweepPage`、`sweepFrom`、`pullPage`；mock `react-dom` 的 `flushSync` 直调；stub `documentElement` 与 `MutationObserver`；fake timers）：

```ts
// 关键断言：
// 1) playArrivalSweep: sweepPage 返回 false -> change 立即调用一次；true -> 透传 colors/from:"top"/work/change。
// 2) playHandoffSweep: sweepPage 返回 false -> navigate 立即调用一次，不调 onStarted；
//    返回 true 且 change 调用 -> onCover 已执行、onStarted 已执行；data-sweep 先出现再移除后 navigate 仅一次；
//    data-sweep 一直不出现/不移除 -> 900ms 后 navigate 仅一次。
// 3) navigateWithSweep: 返回 false -> navigate 仅一次；返回 true -> change 内 navigate 一次，
//    reportRouteCommit(href) 后返回的 Promise resolve；sweepPage 参数含 sweepFrom 结果与 colors。
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd web && npx vitest run src/lib/motion/route-sweep.test.ts src/lib/motion/login-transition.test.ts`
Expected: FAIL（模块不存在）。

- [ ] **Step 3: 实现 route-sweep + watcher**

`route-sweep.ts` 维护归一化路径（去查询/hash、补尾斜杠）到等待者集合；`waitForRouteCommit` 注册等待并设 `timeoutMs`（默认 1500ms）超时 resolve；`reportRouteCommit` 归一并 resolve 匹配等待者。
`sweep-route-watcher.tsx` 用 `usePathname()` 在 effect 调 `reportRouteCommit(pathname)`；在 `app/layout.tsx` 的 `<HtmlLangUpdater />` 旁挂载 `<SweepRouteWatcher />`。

- [ ] **Step 4: 实现 login-transition**

- `HANDOFF_SWEEP_TUNE = { gather: 80, hold: 0.2, strike: 0.8, snap: 260, release: 160, run: 520, letGo: 120 }`（实测可微调，保持离站总时长可控且完整播出）。
- `playHandoffSweep`：`sweepPage({ ...sweepFrom(control, "center"), colors, bare: true, tune: HANDOFF_SWEEP_TUNE, work: Promise.resolve(), change: () => flushSync(onCover) })`；返回 false 直接 `navigate()`；true 时 `onStarted?.()`，用 MutationObserver 等 `document.documentElement` 的 `data-sweep` 出现后再消失（消失后 `finish()`），并设 `HANDOFF_FALLBACK_MS` 兜底定时器；`finish` 保证 `navigate` 只调一次并清理 observer/timer。
- `playArrivalSweep`：`sweepPage({ from: "top", at: { x: window.innerWidth / 2, y: 0 }, colors, work: Promise.resolve(), change: () => flushSync(change) })`；false 时直接 `change()`。
- `navigateWithSweep`：先 `waitForRouteCommit(href)`，`change = () => { navigate(); return commit; }`；`control` 为空或 `sweepPage({ ...sweepFrom(control, "center"), colors, work: Promise.resolve(), change })` 返回 false 时直接 `navigate()`；统一返回 commit Promise。

- [ ] **Step 5: 运行测试与类型检查**

Run: `cd web && npx vitest run src/lib/motion/route-sweep.test.ts src/lib/motion/login-transition.test.ts && npx tsc --noEmit`
Expected: PASS。

- [ ] **Step 6: 提交**

```bash
git add web/src/lib/motion/route-sweep.ts web/src/lib/motion/route-sweep.test.ts web/src/lib/motion/login-transition.ts web/src/lib/motion/login-transition.test.ts web/src/components/motion/sweep-route-watcher.tsx web/src/app/layout.tsx
git commit -m "feat(web): 封装登录链路 Sweep 执行器与路由提交等待"
```

---

### Task 4: 登录交接封面、滑入控件、完成视图与文案

**Files:**
- Create: `web/src/components/auth/login-handoff.tsx`
- Create: `web/src/components/auth/enter-slide.tsx`
- Create: `web/src/components/auth/login-complete.tsx`
- Create: `web/src/components/auth/use-arrival-reveal.ts`
- Create: `web/src/components/auth/enter-slide.test.jsx`
- Modify: `web/src/locales/en.json`、`web/src/locales/zh.json`、`web/src/locales/ja.json`

**Interfaces:**
- Produces:
  - `LoginHandoffCover({ provider?: OAuth2Provider })`（根节点含 `data-login-handoff=""`）
  - `EnterSlide({ instruction: string; pendingLabel: string; errorLabel: string; onConfirm: () => Promise<void> | void })`（外层含 `role="slider"` 语义；Moonshot 且 `useMoonshotGlass()` 可用时渲染上游 `GlassSlideToConfirm`，否则渲染普通 CSS 滑块）
  - `LoginComplete()`（自包含 `page-surface min-h-dvh` 舞台 + `PreferenceControls` + 欢迎语 + `EnterSlide`；根节点含 `data-login-complete=""`）
  - `useArrivalReveal(): { coverVisible: boolean }`（挂载时读取并消费 `login.handoff.v1`，用 `playArrivalSweep` 揭幕）
- Consumes: `sweepColorsForTheme`、`hasLoginHandoff`/`consumeLoginHandoff`、`playArrivalSweep`/`navigateWithSweep`、`pullPage`、`SWEEP_PALETTE`。

- [ ] **Step 1: 新增三语文案**

在 `en.json` / `zh.json` / `ja.json` 的 `login.*` 区域增加：

| key | en | zh | ja |
| --- | --- | --- | --- |
| `login.complete_subtitle` | You're signed in. Slide to open the console. | 完成登录，滑动进入控制台 | ログインしました。スライドしてコンソールを開いてください |
| `login.slide_enter` | Slide to enter console | 滑动进入控制台 | スライドしてコンソールへ |
| `login.slide_pending` | Entering console | 正在进入控制台 | コンソールを開いています |
| `login.slide_error` | Couldn't enter, slide to retry | 未能进入，滑动重试 | 進めませんでした。もう一度スライドしてください |

- [ ] **Step 2: 写失败测试**

`web/src/components/auth/enter-slide.test.jsx`：

```jsx
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import { EnterSlide } from "./enter-slide";

it("SSR/无玻璃时渲染带 slider 语义的普通滑块", () => {
  const html = renderToStaticMarkup(
    <EnterSlide instruction="Slide to enter console" pendingLabel="Entering" errorLabel="Retry" onConfirm={() => {}} />,
  );
  expect(html).toContain('role="slider"');
  expect(html).toContain('aria-label="Slide to enter console"');
  expect(html).toContain("Slide to enter console");
});
```

- [ ] **Step 3: 运行测试确认失败**

Run: `cd web && npx vitest run src/components/auth/enter-slide.test.jsx`
Expected: FAIL（组件不存在）。

- [ ] **Step 4: 实现组件与 hook**

- `login-handoff.tsx`：全屏 `fixed inset-0 z-50 grid place-items-center bg-background`，根节点 `data-login-handoff=""`、`aria-hidden="true"`，展示 Aris 品牌标记（与登录页 `.login-mark` 风格一致），有 `provider` 时在下方展示 `<ProviderIcon protocol={provider} size={20} decorative />`。
- `enter-slide.tsx`：`const glass = useMoonshotGlass();` 有玻璃时渲染 `<GlassSlideToConfirm size="md" className="w-full" fillClassName="bg-foreground text-background" pendingLabel={pendingLabel} errorLabel={errorLabel} onConfirm={onConfirm}>{instruction}</GlassSlideToConfirm>`；否则渲染普通滑块（`role="slider"`、`tabIndex={0}`、`aria-label={instruction}`、`aria-valuemin/max/now`，轨道 `h-12 w-full rounded-full` + 可拖动拇指；支持 pointer 拖动、Arrow/PageUp/PageDown/Home/End、Enter/Space 确认，确认中显示 `pendingLabel`，异常时回位并显示 `errorLabel`）。
- `login-complete.tsx`：`useAuth()` 读 `user`，`useT()` 读文案，`useTheme()` 读主题，`useRouter()`；挂载时 `router.prefetch(DASHBOARD_HOME_PATH)`；用 `rootRef` 找到 `[role="slider"]` 并 `pullPage(control)`（清理时调用返回的停止函数）；`EnterSlide` 的 `onConfirm` 调 `navigateWithSweep({ control, href: DASHBOARD_HOME_PATH, colors: sweepColorsForTheme(theme), navigate: () => router.replace(DASHBOARD_HOME_PATH) })`。布局：居中纵向，Aris 标记 + `t("login.welcome_back")` + 可选 `user.name` + `t("login.complete_subtitle")` + 满宽 `EnterSlide`。
- `use-arrival-reveal.ts`：不要在渲染期读 `sessionStorage`（SSR/hydration 不一致）。用 `phase: "idle" | "cover" | "revealed"` 状态：挂载 effect 中若 `hasLoginHandoff()` 则 `consumeLoginHandoff(); setPhase("cover")`；`phase === "cover"` 的另一个 effect（`startedRef` 防重）中调用 `playArrivalSweep({ colors: sweepColorsForTheme(theme), change: () => setPhase("revealed") })`；返回 `{ coverVisible: phase === "cover" }`。cover 在 `phase="cover"` 渲染后再启动 Sweep，保证揭幕前封面已上屏。

- [ ] **Step 5: 运行测试与类型检查**

Run: `cd web && npx vitest run src/components/auth/enter-slide.test.jsx src/lib/i18n.test.ts && npx tsc --noEmit`
Expected: PASS。

- [ ] **Step 6: 提交**

```bash
git add web/src/components/auth web/src/locales/en.json web/src/locales/zh.json web/src/locales/ja.json
git commit -m "feat(web): 增加登录交接封面、滑入控件与完成视图"
```

---

### Task 5: 登录页接入离站 Sweep 与完成视图

**Files:**
- Modify: `web/src/lib/auth-context.tsx`
- Modify: `web/src/app/login/page.tsx`
- Modify: `web/src/app/(dashboard)/upstream/__tests__/cli-install.test.ts`（如 mock 类型不匹配）
- Test: `web/src/components/portal/portal-access-first.test.jsx`（现有首帧断言回归）

**Interfaces:**
- Produces: `AuthContextValue.login: (provider: OAuth2Provider) => Promise<string | null>`（只发起 `/oauth2/login` 并返回 `redirectURL`，不自行导航；失败 console.error 并返回 null）。
- Consumes: `playHandoffSweep`、`playArrivalSweep`、`markLoginHandoff`、`hasLoginHandoff`/`consumeLoginHandoff`、`cleanAuthUrl`、`shouldAutoRedirectToDashboard`、`useTheme`、`useArrivalReveal`、`LoginHandoffCover`、`LoginComplete`。

- [ ] **Step 1: 修改 `auth-context.tsx` 的 `login`**

把 `login(provider)` 改为 `async` 返回 `string | null`：成功返回 `rsp.redirectURL ?? null`，`catch` 保留日志并返回 `null`；删除其中的 `window.location.href = rsp.redirectURL`。更新接口类型。若 `cli-install.test.ts` 的 mock 因此报类型错误，改成 `async login() { return null; }`。

- [ ] **Step 2: 更新登录页状态与自动跳转防护**

在 `login/page.tsx`：

- 新增 `completed`、`leaving` 状态；`completingRef = useRef(false)`；`const { coverVisible } = useArrivalReveal()`；`const { theme } = useTheme()`。
- 既有“已登录跳转”effect 改为：
  ```ts
  useEffect(() => {
    if (shouldAutoRedirectToDashboard({ completed: completed || completingRef.current, accessToken, user })) {
      window.location.href = DASHBOARD_HOME_URL;
    }
  }, [accessToken, user, completed]);
  ```
- `processCallback` 成功分支：`await handleCallback(...)` 前设 `completingRef.current = true`；之后 `history.replaceState(null, "", cleanAuthUrl(window.location.pathname, window.location.search)); setProcessing(false); setCompleted(true);`，删除 `window.location.href = DASHBOARD_HOME_URL`。
- `demoLogin` 成功分支同样设 `completingRef.current = true`、清 URL（如存在 code/state）、`setCompleted(true)`；失败保留现有错误。
- `startOAuth(provider, control)`：`setPending(provider)`；`const url = await login(provider);`；若 `url`：
  ```ts
  playHandoffSweep({
    control,
    colors: sweepColorsForTheme(theme),
    onCover: () => setLeaving(true),
    onStarted: markLoginHandoff,
    navigate: () => { window.location.href = url; },
  });
  ```
  若 `url` 为空，按现有逻辑 `setTimeout(() => setPending(null), PENDING_RESET_MS)`；不要重复点击发起（`pending` 非空时忽略）。
- 三个 `LoginButton` 的 `onClick` 改为 `(e) => startOAuth("github", e.currentTarget)` 等。
- 渲染优先级：`if (completed) return <LoginComplete />;` → `if (processing) ...` → 原登录舞台；在根节点末尾渲染 `{coverVisible || leaving ? <LoginHandoffCover /> : null}`（`leaving` 用当前 provider 可选）。

- [ ] **Step 3: 运行现有回归与类型检查**

Run: `cd web && npx vitest run src/components/portal/portal-access-first.test.jsx src/lib/motion && npx tsc --noEmit`
Expected: PASS（登录页静态首帧断言 `button[aria-busy]` 仍为 2）。

- [ ] **Step 4: 提交**

```bash
git add web/src/lib/auth-context.tsx web/src/app/login/page.tsx "web/src/app/(dashboard)/upstream/__tests__/cli-install.test.ts"
git commit -m "feat(web): 登录页接入离站 Sweep 与登录完成视图"
```

---

### Task 6: 回调页接入揭幕、URL 清理与完成视图

**Files:**
- Modify: `web/src/app/callback/page.tsx`
- Test: `web/src/lib/motion/login-flow.test.ts`（纯逻辑已覆盖，跑回归）

**Interfaces:**
- Consumes: `useArrivalReveal`、`resolveCallbackEntry`、`cleanAuthUrl`、`LoginComplete`、`LoginHandoffCover`、`DASHBOARD_HOME_PATH`、`useRouter`、`useAuth`（含 `isLoading`、`accessToken`、`user`）。

- [ ] **Step 1: 重构回调页流程**

- `const { handleCallback, isLoading, accessToken, user } = useAuth();`
- `const router = useRouter();`
- `const [completed, setCompleted] = useState(false);`
- `const { coverVisible } = useArrivalReveal();`
- `const hasParams = typeof window !== "undefined" && !!parseOAuthCallbackParams(window.location.search);`
- 保留 `processCallback` 与 `startedRef` 防重；成功分支改为：`await handleCallback(...)` 后 `history.replaceState(null, "", cleanAuthUrl(window.location.pathname, window.location.search)); setCompleted(true);`（删除 `window.location.href = DASHBOARD_HOME_URL`）。
- 新增无参数入口 effect：
  ```ts
  useEffect(() => {
    if (hasParams) return;
    const entry = resolveCallbackEntry({ hasParams, isLoading, authenticated: !!(accessToken && user) });
    if (entry === "error") setError(t("callback.missing_params"));
    if (entry === "redirect") router.replace(DASHBOARD_HOME_PATH);
  }, [hasParams, isLoading, accessToken, user, router, t]);
  ```
- 渲染：`if (completed) return <><LoginComplete />{coverVisible && <LoginHandoffCover />}</>;`；错误卡片与等待态保持现有结构，并在根节点追加 `{coverVisible && <LoginHandoffCover />}`。等待态使用 `resolveCallbackEntry` 等待鉴权加载完成，无参数且已登录时不显示错误卡片。

- [ ] **Step 2: 运行回归与类型检查**

Run: `cd web && npx vitest run src/lib/motion && npx tsc --noEmit`
Expected: PASS。

- [ ] **Step 3: 提交**

```bash
git add web/src/app/callback/page.tsx
git commit -m "feat(web): 回调页返回揭幕、清理 URL 并接入滑入控制台"
```

---

### Task 7: 门户 CTA 接入 Sweep 导航

**Files:**
- Create: `web/src/lib/motion/use-sweep-link.ts`
- Modify: `web/src/components/portal/portal-actions.tsx`
- Modify: `web/src/components/portal/portal-hero.tsx`

**Interfaces:**
- Produces: `useSweepLink(href: string): (event: React.MouseEvent<HTMLAnchorElement>) => void`
  - 修饰键点击（`isModifiedClick`）或 `event.defaultPrevented` 时不拦截；
  - 普通左键：`event.preventDefault()`，以 `event.currentTarget` 为控件调 `navigateWithSweep({ control, href, colors: sweepColorsForTheme(theme), navigate: () => router.push(href) })`；
  - 挂载时 `router.prefetch(href)`。

- [ ] **Step 1: 实现 hook**

创建 `web/src/lib/motion/use-sweep-link.ts`（`"use client"`），按上述签名实现，使用 `useRouter`、`useTheme`、`isModifiedClick`、`navigateWithSweep`、`sweepColorsForTheme`。

- [ ] **Step 2: 接入门户主 CTA**

- `portal-actions.tsx`：`const onCtaClick = useSweepLink(cta.href);`，主按钮 `render={<Link ref={primary} href={cta.href} onClick={onCtaClick} draggable={glass ? false : undefined} />}`；次级 GitHub 外链不动。
- `portal-hero.tsx`：`PortalHeader` 内 `const onCtaClick = useSweepLink(cta.href);`，顶部 CTA `render={<Link href={cta.href} onClick={onCtaClick} />}`，移动端抽屉 CTA `render={<Link href={cta.href} onClick={onCtaClick} />}`；页脚链接、锚点、GitHub 外链不动。
- 若 `Button` 的 `render` 内 Link 的事件被覆盖，确认 Base UI 属性合并或改为把 `onClick` 传给 `Button` 并验证点击触发；不要拦截 `BrandLink`。

- [ ] **Step 3: 运行回归与类型检查**

Run: `cd web && npx vitest run src/components/portal src/lib/motion && npx tsc --noEmit`
Expected: PASS。

- [ ] **Step 4: 提交**

```bash
git add web/src/lib/motion/use-sweep-link.ts web/src/components/portal/portal-actions.tsx web/src/components/portal/portal-hero.tsx
git commit -m "feat(web): 门户主 CTA 接入 Sweep 自然导航"
```

---

### Task 8: 文档、浏览器回归与全量验证

**Files:**
- Modify: `web/CONTEXT.md`
- Modify: `test/e2e/web_glass/README.md`
- Modify: `test/e2e/web_glass/interactions.cjs`

**Interfaces:**
- Consumes: 前序任务全部产物。

- [ ] **Step 1: 更新 `web/CONTEXT.md`**

在 `Motion` 词表补充：
- **Login Handoff（登录交接封面）**: 离开本站去第三方 OAuth 前用短 Sweep 盖住登录页的主题交接封面，返回回调页时用同一标记揭幕；`sessionStorage` 一次性标记，Sweep 不可用时不标记不播放。
- **Enter Slide（滑入控制台）**: 认证完成后的拖动确认条，确认后 `sweepPage` 从滑块末端展开进入控制台；Moonshot 用 `GlassSlideToConfirm`，Anthropic 用普通 CSS 滑块；不自动跳转。

- [ ] **Step 2: 扩展浏览器回归**

在 `test/e2e/web_glass/interactions.cjs` 增加用例并同步 `README.md` 覆盖说明：
1. 门户主 CTA 普通左键 → 路由到 `/web/login/`，转场结束后 `html[data-sweep]` 已清除；带 `metaKey` 的点击不拦截（新标签或默认行为）。
2. 登录页点击 GitHub（mock `/api/web/v1/oauth2/login` 返回可加载的同源 stub URL）→ 先出现 `[data-login-handoff]` 再导航；stub 返回回调页后 `[data-login-handoff]` 揭幕消失。
3. `/web/callback/?code=...&state=...`（mock callback 返回 tokens、user 返回资料）→ 出现 `[data-login-complete]` 与 `[role="slider"]`，地址栏不再含 `code/state`；按 `End` 后出现 Sweep 并最终到 `/web/dashboard/`，`html[data-sweep]` 清除。
4. Anthropic 主题下降级滑块可拖动/键盘确认；模拟 reduce motion 时确认后直接进入 dashboard，无残留遮罩。

- [ ] **Step 3: 全量前端门禁**

Run: `cd web && npm run lint && npm run format:check && npm run typecheck && npm run test`
Expected: 全部通过；再跑 `cd web && npx next build --webpack` 确认静态导出成功；按 `test/e2e/web_glass/README.md` 运行浏览器回归。

- [ ] **Step 4: 提交**

```bash
git add web/CONTEXT.md test/e2e/web_glass/README.md test/e2e/web_glass/interactions.cjs
git commit -m "test(web): 补充登录链路液态玻璃交接与滑入回归"
```
