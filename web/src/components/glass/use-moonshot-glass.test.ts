import { afterEach, expect, it, vi } from "vitest";

const engine = vi.hoisted(() => vi.fn(() => ({})));
vi.mock("./moonshot-glass", () => ({ getGlassEngine: engine }));
vi.mock("@/lib/theme", () => ({ useTheme: () => ({ theme: "moonshot" }) }));
vi.mock("@/lib/motion/tier-store", () => ({ useMotionTier: () => "immersive" }));
vi.mock("react", () => ({
  useEffect: (effect: () => void) => effect(),
  useState: () => [null, vi.fn()],
  useSyncExternalStore: (_: unknown, read: () => boolean) => read(),
}));

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  vi.resetModules();
});

it.each(["(forced-colors: active)", "(prefers-reduced-transparency: reduce)"])(
  "系统开启 %s 时不初始化引擎，恢复后仅为活动控件加载",
  async (preference) => {
    let blocked = true;
    vi.stubGlobal("window", {
      matchMedia: (query: string) => ({
        get matches() {
          return blocked && query.includes(preference);
        },
      }),
    });
    const { useMoonshotGlass } = await import("./use-moonshot-glass");
    useMoonshotGlass();
    await vi.dynamicImportSettled();
    expect(engine).not.toHaveBeenCalled();
    blocked = false;
    useMoonshotGlass(false);
    await vi.dynamicImportSettled();
    expect(engine).not.toHaveBeenCalled();
    useMoonshotGlass();
    await vi.dynamicImportSettled();
    expect(engine).toHaveBeenCalledTimes(1);
  },
);

it("组件加载中切到不透明显示时，不再初始化引擎", async () => {
  const media = { matches: false };
  vi.stubGlobal("window", { matchMedia: () => media });
  const { useMoonshotGlass } = await import("./use-moonshot-glass");
  useMoonshotGlass();
  media.matches = true;
  await vi.dynamicImportSettled();
  expect(engine).not.toHaveBeenCalled();
});
