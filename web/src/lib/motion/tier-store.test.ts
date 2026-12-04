import { afterEach, expect, it, vi } from "vitest";

vi.mock("react", () => ({
  useSyncExternalStore: (subscribe: (listener: () => void) => () => void, read: () => string) => {
    subscribe(() => {});
    return read();
  },
}));
afterEach(() => vi.unstubAllGlobals());

it.each([false, true])("restores the device tier without reloading (coarse=%s)", async (coarse) => {
  vi.resetModules();
  let reduced = true;
  let change: ((event: { matches: boolean }) => void) | undefined;
  const dataset = { motionTier: "still" };
  vi.stubGlobal("document", { documentElement: { dataset } });
  vi.stubGlobal("navigator", { hardwareConcurrency: 8 });
  vi.stubGlobal("window", {
    matchMedia: (q: string) => ({
      matches: q.includes("reduced-motion") ? reduced : coarse,
      addEventListener: (_: string, handler: typeof change) => {
        change = handler;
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
