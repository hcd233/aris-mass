import { afterEach, describe, expect, it, vi } from "vitest";
import { revealRadius, startThemeTransition } from "./theme-transition";

describe("revealRadius", () => {
  it("reaches the farthest corner from a bottom-left switch", () => {
    expect(revealRadius(24, 776, 1280, 800)).toBeCloseTo(Math.hypot(1256, 776), 6);
  });

  it("is half the diagonal from the center", () => {
    expect(revealRadius(640, 400, 1280, 800)).toBeCloseTo(Math.hypot(640, 400), 6);
  });
});

// 浏览器跳过转场后，仍会执行该次已排队的 update callback。
describe("interrupted theme switches", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("only applies the latest intent, including returning to the current skin", async () => {
    const root = {
      dataset: { theme: "anthropic", motionTier: "immersive" },
      style: { setProperty: vi.fn(), removeProperty: vi.fn() },
    };
    const nodes = new Set<object>();
    const updates: (() => void)[] = [];
    const finish: (() => void)[] = [];
    vi.stubGlobal("window", { innerWidth: 800, innerHeight: 600 });
    vi.stubGlobal("document", {
      documentElement: root,
      startViewTransition: (update: () => void) => {
        updates.push(update);
        return {
          ready: Promise.resolve(),
          finished: new Promise<void>((resolve) => finish.push(resolve)),
          skipTransition: vi.fn(),
        };
      },
      createElement: () => {
        const node = { setAttribute: vi.fn(), remove: () => nodes.delete(node) };
        return node;
      },
      body: { appendChild: (node: object) => nodes.add(node) },
    });
    const first = vi.fn();
    const second = vi.fn();
    const last = vi.fn();
    expect(startThemeTransition("moonshot", undefined, first)).toBe(true);
    // 在首个 update 之前再次选当前皮肤：调用方直接应用，不需要动画。
    expect(startThemeTransition("anthropic", undefined, second)).toBe(false);
    second();
    expect(startThemeTransition("moonshot", undefined, last)).toBe(true);
    updates.forEach((update) => update());
    expect(first).not.toHaveBeenCalled();
    expect(last).toHaveBeenCalledTimes(1);
    expect(nodes.size).toBe(1);
    finish.forEach((resolve) => resolve());
    await Promise.resolve();
    expect(nodes.size).toBe(0);
    expect(root.dataset).not.toHaveProperty("vt");
  });
});
