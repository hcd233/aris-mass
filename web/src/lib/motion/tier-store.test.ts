import { afterEach, expect, it, vi } from "vitest";

vi.mock("@/components/liquid-glass/engine", () => ({ getGlassEngine: () => ({}) }));
vi.mock("react", () => ({
  useSyncExternalStore: (subscribe: (listener: () => void) => () => void, read: () => string) => {
    subscribe(() => {});
    return read();
  },
}));
afterEach(() => vi.unstubAllGlobals());

it("主指针与省流量实时更新，其他限制仍在时不能恢复沉浸档", async () => {
  vi.resetModules();
  const reduced = Object.assign(new EventTarget(), { matches: false });
  const coarse = Object.assign(new EventTarget(), { matches: false });
  const solid = Object.assign(new EventTarget(), { matches: false });
  const connection = Object.assign(new EventTarget(), { saveData: false });
  const dataset = { motionTier: "immersive" };
  vi.stubGlobal("document", { documentElement: { dataset } });
  vi.stubGlobal("navigator", { hardwareConcurrency: 8, connection });
  vi.stubGlobal("window", {
    matchMedia: (q: string) =>
      q.includes("reduced-motion") ? reduced : q.includes("pointer") ? coarse : solid,
  });
  const { useMotionTier, useGlassMotion } = await import("./tier-store");
  const bind = vi.spyOn(connection, "addEventListener");
  expect(useMotionTier()).toBe("immersive");
  solid.matches = true;
  solid.dispatchEvent(new Event("change"));
  expect(useGlassMotion()).toBe(false);
  expect(useMotionTier()).toBe("immersive");
  solid.matches = false;
  solid.dispatchEvent(new Event("change"));
  expect(useGlassMotion()).toBe(true);
  useMotionTier();
  coarse.matches = true;
  coarse.dispatchEvent(new Event("change"));
  expect(dataset.motionTier).toBe("lite");
  expect(useGlassMotion()).toBe(true);
  connection.saveData = true;
  connection.dispatchEvent(new Event("change"));
  expect(dataset.motionTier).toBe("lite");
  expect(useGlassMotion()).toBe(false);
  reduced.matches = true;
  reduced.dispatchEvent(new Event("change"));
  expect(useGlassMotion()).toBe(false);
  expect(dataset.motionTier).toBe("still");
  reduced.matches = coarse.matches = false;
  reduced.dispatchEvent(new Event("change"));
  expect(dataset.motionTier).toBe("lite");
  connection.saveData = false;
  connection.dispatchEvent(new Event("change"));
  expect(dataset.motionTier).toBe("immersive");
  expect(bind).toHaveBeenCalledTimes(1);
});

it.each([false, true])("restores the device tier without reloading (coarse=%s)", async (coarse) => {
  vi.resetModules();
  let reduced = true;
  let change: ((event: { matches: boolean }) => void) | undefined;
  const dataset = { motionTier: "still" };
  vi.stubGlobal("document", { documentElement: { dataset } });
  vi.stubGlobal("navigator", { hardwareConcurrency: 8 });
  vi.stubGlobal("window", {
    matchMedia: (q: string) => ({
      get matches() {
        return q.includes("reduced-motion") ? reduced : coarse;
      },
      addEventListener: (_: string, handler: typeof change) => {
        if (q.includes("reduced-motion")) change = handler;
      },
    }),
  });
  const { useMotionTier } = await import("./tier-store");
  expect(useMotionTier()).toBe("still");
  reduced = false;
  change?.({ matches: reduced });
  expect(dataset.motionTier).toBe(coarse ? "lite" : "immersive");
  reduced = true;
  change?.({ matches: reduced });
  expect(dataset.motionTier).toBe("still");
});
