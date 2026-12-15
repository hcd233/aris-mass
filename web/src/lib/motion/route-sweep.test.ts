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

it("不相关的路径不会提前解析等待", async () => {
  vi.useFakeTimers();
  let settled = false;
  const p = waitForRouteCommit("/login/", 500).then(() => {
    settled = true;
  });
  reportRouteCommit("/dashboard/");
  await Promise.resolve();
  expect(settled).toBe(false);
  await vi.advanceTimersByTimeAsync(500);
  await p;
  expect(settled).toBe(true);
});
