import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { defaultStyle, duration, type WaveStyle } from "@/components/liquid-glass/glass-wave-model";
import { sweepPage } from "@/components/liquid-glass/glass-sweep";
import {
  HANDOFF_FALLBACK_MS,
  HANDOFF_SWEEP_TUNE,
  navigateWithSweep,
  playArrivalSweep,
  playHandoffSweep,
} from "./login-transition";
import { isGlassMotionAllowed } from "./tier-store";
import { loadSweep } from "./sweep-loader";
import { reportRouteCommit } from "./route-sweep";

vi.mock("@/components/liquid-glass/glass-sweep", () => ({
  sweepPage: vi.fn(),
  sweepFrom: vi.fn(() => ({
    at: { x: 10, y: 20 },
    keep: undefined,
    under: undefined,
    from: "center",
  })),
}));
vi.mock("./tier-store", () => ({ isGlassMotionAllowed: vi.fn(() => true) }));
vi.mock("react-dom", () => ({ flushSync: (fn: () => void) => fn() }));

type ObserverCallback = () => void;

function stubHandoffDom() {
  const attrs = new Set<string>();
  let callback: ObserverCallback | null = null;
  const disconnect = vi.fn();
  vi.stubGlobal(
    "MutationObserver",
    class {
      constructor(cb: ObserverCallback) {
        callback = cb;
      }
      observe() {}
      disconnect() {
        disconnect();
      }
    },
  );
  vi.stubGlobal("document", {
    documentElement: {
      hasAttribute: (name: string) => attrs.has(name),
    },
  });
  return {
    attrs,
    fire: () => callback?.(),
    disconnect,
  };
}

beforeEach(async () => {
  vi.mocked(isGlassMotionAllowed).mockReturnValue(true);
  await loadSweep();
  vi.mocked(sweepPage).mockReset();
  vi.stubGlobal("window", { innerWidth: 800, innerHeight: 600 });
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it("离站与揭幕的 wave 时长短于兜底定时器", () => {
  const waveTune = ((HANDOFF_SWEEP_TUNE as { wave?: Partial<WaveStyle> }).wave ??
    {}) as Partial<WaveStyle>;
  expect(duration({ ...defaultStyle("center"), ...waveTune })).toBeLessThan(
    HANDOFF_FALLBACK_MS / 1000,
  );
  expect(duration({ ...defaultStyle("vertical"), ...waveTune })).toBeLessThan(
    HANDOFF_FALLBACK_MS / 1000,
  );
});

it("揭幕在 Sweep 不可用时直接切换，可用时传入主题色与从顶部展开", () => {
  vi.mocked(sweepPage).mockReturnValueOnce(false);
  const change = vi.fn();
  playArrivalSweep({ colors: ["#a"], change });
  expect(change).toHaveBeenCalledOnce();

  vi.mocked(sweepPage).mockReturnValueOnce(true);
  const change2 = vi.fn();
  playArrivalSweep({ colors: ["#a"], change: change2 });
  const arg = vi.mocked(sweepPage).mock.calls[1][0];
  expect(arg).toMatchObject({
    from: "top",
    at: { x: 400, y: 0 },
    colors: ["#a"],
    bare: true,
    replace: false,
    tune: HANDOFF_SWEEP_TUNE,
  });
  expect(arg.work).toBeInstanceOf(Promise);
  expect(change2).not.toHaveBeenCalled();
  (arg.change as () => void)();
  expect(change2).toHaveBeenCalledOnce();
});

it("离站 Sweep 不可用时直接导航，不写标记也不切封面", () => {
  vi.mocked(sweepPage).mockReturnValue(false);
  const onCover = vi.fn();
  const onStarted = vi.fn();
  const navigate = vi.fn();
  playHandoffSweep({
    control: {} as Element,
    colors: ["#a"],
    onCover,
    onStarted,
    navigate,
  });
  expect(navigate).toHaveBeenCalledOnce();
  expect(onCover).not.toHaveBeenCalled();
  expect(onStarted).not.toHaveBeenCalled();
});

it("离站 Sweep 完整播完 data-sweep 出现再清除后才导航", () => {
  const dom = stubHandoffDom();
  vi.mocked(sweepPage).mockReturnValue(true);
  const onCover = vi.fn();
  const onStarted = vi.fn();
  const navigate = vi.fn();
  playHandoffSweep({
    control: {} as Element,
    colors: ["#a"],
    onCover,
    onStarted,
    navigate,
  });
  const arg = vi.mocked(sweepPage).mock.calls[0][0];
  expect(arg).toMatchObject({
    colors: ["#a"],
    bare: true,
    replace: false,
    tune: HANDOFF_SWEEP_TUNE,
  });
  expect((arg.change as () => void)()).toBeUndefined();
  expect(onCover).toHaveBeenCalledOnce();
  expect(onStarted).toHaveBeenCalledOnce();
  expect(navigate).not.toHaveBeenCalled();

  dom.attrs.add("data-sweep");
  dom.fire();
  expect(navigate).not.toHaveBeenCalled();
  dom.attrs.delete("data-sweep");
  dom.fire();
  expect(navigate).toHaveBeenCalledOnce();
  expect(dom.disconnect).toHaveBeenCalled();
});

it("离站 Sweep 永不结束时由兜底定时器导航一次", () => {
  vi.useFakeTimers();
  stubHandoffDom();
  vi.mocked(sweepPage).mockReturnValue(true);
  const navigate = vi.fn();
  playHandoffSweep({
    control: {} as Element,
    colors: ["#a"],
    onCover: vi.fn(),
    navigate,
  });
  expect(navigate).not.toHaveBeenCalled();
  vi.advanceTimersByTime(HANDOFF_FALLBACK_MS);
  expect(navigate).toHaveBeenCalledOnce();
});

it("路由导航在 Sweep 不可用时直接导航并等待提交", async () => {
  vi.mocked(sweepPage).mockReturnValue(false);
  const navigate = vi.fn();
  const p = navigateWithSweep({
    control: {} as Element,
    href: "/login/",
    colors: ["#a"],
    navigate,
  });
  expect(navigate).toHaveBeenCalledOnce();
  reportRouteCommit("/login/");
  await expect(p).resolves.toBeUndefined();
});

it("路由导航在 Sweep 可用时在 change 内导航并等待路由提交", async () => {
  vi.mocked(sweepPage).mockReturnValue(true);
  const navigate = vi.fn();
  const p = navigateWithSweep({
    control: {} as Element,
    href: "/dashboard/",
    colors: ["#a"],
    navigate,
  });
  expect(navigate).not.toHaveBeenCalled();
  const arg = vi.mocked(sweepPage).mock.calls[0][0];
  expect(arg).toMatchObject({
    colors: ["#a"],
    at: { x: 10, y: 20 },
    bare: true,
    replace: false,
    tune: HANDOFF_SWEEP_TUNE,
  });
  const ret = arg.change as () => Promise<void>;
  const changeResult = ret();
  expect(navigate).toHaveBeenCalledOnce();
  reportRouteCommit("/dashboard/");
  await changeResult;
  await expect(p).resolves.toBeUndefined();
});

it("滑入控制台从滑块终点展开，松手后不再二次蓄力", async () => {
  vi.mocked(sweepPage).mockReturnValueOnce(true);
  const done = navigateWithSweep({
    control: {} as Element,
    slide: true,
    href: "/dashboard/",
    colors: [],
    navigate: () => reportRouteCommit("/dashboard/"),
  });
  const turn = vi.mocked(sweepPage).mock.calls[0][0];
  expect(turn.under).toBeNull();
  expect(turn.tune?.wave?.anticipation).toBe(0);
  await turn.change();
  await done;
});

it("仅缺少 WebGL 时滑块用浏览器原生淡入淡出完成路由交接", async () => {
  vi.mocked(sweepPage).mockReturnValueOnce(false);
  const startViewTransition = vi.fn((change: () => Promise<void>) => change());
  vi.stubGlobal("document", {
    documentElement: { hasAttribute: () => false },
    startViewTransition,
  });
  const navigate = vi.fn(() => reportRouteCommit("/dashboard/"));
  await navigateWithSweep({
    control: {} as Element,
    slide: true,
    href: "/dashboard/",
    colors: [],
    navigate,
  });
  expect(startViewTransition).toHaveBeenCalledOnce();
  expect(navigate).toHaveBeenCalledOnce();
});

it("路由提交等待在 change 内才开始计时，不被前置动画耗尽", async () => {
  vi.useFakeTimers();
  vi.mocked(sweepPage).mockReturnValue(true);
  const navigate = vi.fn();
  const done = vi.fn();
  const p = navigateWithSweep({
    control: {} as Element,
    href: "/dashboard/",
    colors: ["#a"],
    navigate,
  }).then(done);
  const arg = vi.mocked(sweepPage).mock.calls[0][0];
  await vi.advanceTimersByTimeAsync(2000);
  expect(navigate).not.toHaveBeenCalled();
  expect(done).not.toHaveBeenCalled();
  const changed = (arg.change as () => Promise<void>)();
  expect(navigate).toHaveBeenCalledOnce();
  reportRouteCommit("/dashboard/");
  await changed;
  await p;
  expect(done).toHaveBeenCalledOnce();
});

it("禁用动效时离站、揭幕和站内导航均不调用渲染器", async () => {
  vi.mocked(isGlassMotionAllowed).mockReturnValue(false);
  const navigate = vi.fn(),
    onCover = vi.fn(),
    change = vi.fn();
  const opts = { control: {} as Element, colors: ["#a"], navigate };
  playHandoffSweep({ ...opts, onCover });
  playArrivalSweep({ ...opts, change });
  const route = navigateWithSweep({ ...opts, href: "/login/" });
  reportRouteCommit("/login/");
  await route;
  expect(sweepPage).not.toHaveBeenCalled();
  expect(navigate).toHaveBeenCalledTimes(2);
  expect(onCover).not.toHaveBeenCalled();
  expect(change).toHaveBeenCalledOnce();
});

it.each([true, false])("路由异常传给滑块并且只触发一次导航，Sweep %s", async (started) => {
  vi.mocked(sweepPage).mockReturnValue(started);
  const navigate = vi.fn(() => {
    throw new Error("navigation failed");
  });
  const result = navigateWithSweep({
    control: {} as Element,
    href: "/login/",
    colors: [],
    navigate,
  });
  if (started) vi.mocked(sweepPage).mock.calls[0][0].change();
  await expect(result).rejects.toThrow("navigation failed");
  expect(navigate).toHaveBeenCalledOnce();
  reportRouteCommit("/login/");
});
