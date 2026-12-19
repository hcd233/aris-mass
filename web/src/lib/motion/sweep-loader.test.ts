import { afterEach, expect, it, vi } from "vitest";

const signals = vi.hoisted(() => ({ allowed: true }));
vi.mock("./tier-store", () => ({ isGlassMotionAllowed: () => signals.allowed }));
afterEach(() => {
  signals.allowed = true;
  vi.useRealTimers();
  vi.doUnmock("@/components/liquid-glass/glass-sweep");
  vi.resetModules();
});

it("关闭动效不加载分块，加载中途关闭也不播放", async () => {
  const loadRenderer = vi.fn(() => ({}));
  vi.doMock("@/components/liquid-glass/glass-sweep", loadRenderer);
  const { withSweep } = await import("./sweep-loader");
  const run = vi.fn();
  signals.allowed = false;
  withSweep(run);
  expect(run).toHaveBeenCalledExactlyOnceWith(null);
  expect(loadRenderer).not.toHaveBeenCalled();

  signals.allowed = true;
  run.mockClear();
  withSweep(run);
  signals.allowed = false;
  await vi.dynamicImportSettled();
  expect(loadRenderer).toHaveBeenCalledOnce();
  expect(run).toHaveBeenCalledExactlyOnceWith(null);
});

it("渲染分块失败时仍执行一次业务动作", async () => {
  vi.doMock("@/components/liquid-glass/glass-sweep", () => {
    throw new Error("offline");
  });
  const { withSweep } = await import("./sweep-loader");
  const run = vi.fn();
  withSweep(run);
  await vi.dynamicImportSettled();
  expect(run).toHaveBeenCalledExactlyOnceWith(null);
});

it("冷启动超时后直接执行，迟到分块不能二次提交", async () => {
  vi.useFakeTimers();
  const chunk = Promise.withResolvers<Record<string, unknown>>();
  vi.doMock("@/components/liquid-glass/glass-sweep", () => chunk.promise);
  const { withSweep, loadSweep } = await import("./sweep-loader");
  const run = vi.fn();
  withSweep(run);
  await vi.advanceTimersByTimeAsync(500);
  expect(run).toHaveBeenCalledExactlyOnceWith(null);
  chunk.resolve({});
  await loadSweep();
  expect(run).toHaveBeenCalledOnce();
});
