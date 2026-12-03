import { afterEach, expect, it, vi } from "vitest";
import { observeReveal } from "./reveal";

afterEach(() => vi.unstubAllGlobals());

function observerFixture() {
  let report: (entries: Partial<IntersectionObserverEntry>[]) => void;
  let connected = true;
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(callback: typeof report) {
        report = callback;
      }
      observe() {}
      disconnect() {
        connected = false;
      }
    },
  );
  const el = { dataset: { reveal: "" } } as unknown as HTMLElement;
  const cleanup = observeReveal(el);
  const position = (top: number) => {
    if (connected)
      report([
        {
          target: el,
          isIntersecting: top < 800 && top + 120 > 0,
          boundingClientRect: { top, bottom: top + 120 } as DOMRectReadOnly,
          rootBounds: { top: 0, bottom: 800 } as DOMRectReadOnly,
        },
      ]);
  };
  return { el, position, cleanup };
}

it.each([795, -400])("never hides content initially in or above the viewport (top %d)", (top) => {
  const { el, position } = observerFixture();
  position(top);
  position(1200);
  expect(el.dataset.reveal).not.toBe("pending");
});

it("only arms confirmed offscreen content and reveals it once on entry", () => {
  const { el, position } = observerFixture();
  expect(el.dataset.reveal).not.toBe("pending");
  position(1200);
  expect(el.dataset.reveal).toBe("pending");
  position(795);
  position(1200);
  expect(el.dataset.reveal).not.toBe("pending");
});

it("restores readable markup on cleanup or without IntersectionObserver", () => {
  const { el, position, cleanup } = observerFixture();
  position(1200);
  cleanup?.();
  expect(el.dataset.reveal).not.toBe("pending");
  vi.stubGlobal("IntersectionObserver", undefined);
  observeReveal(el);
  expect(el.dataset.reveal).not.toBe("pending");
});
