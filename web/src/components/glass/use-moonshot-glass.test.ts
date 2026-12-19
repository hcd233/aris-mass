import { expect, it, vi } from "vitest";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { useMoonshotGlass } from "./use-moonshot-glass";

const preferences = vi.hoisted(() => ({ theme: "moonshot", motion: true }));
vi.mock("@/lib/theme", () => ({ useTheme: () => preferences }));
vi.mock("@/lib/motion/tier-store", () => ({
  useGlassMotion: () => preferences.motion,
}));
const load = vi.hoisted(() => vi.fn(() => ({})));
vi.mock("./moonshot-glass", load);

it.each([true, false])("静态首屏保留可交互控件，不预加载图形引擎，动效允许 %s", (motion) => {
  preferences.motion = motion;
  function Control() {
    const kit = useMoonshotGlass();
    return createElement("button", null, kit ? "glass" : "plain");
  }
  expect(renderToStaticMarkup(createElement(Control))).toBe("<button>plain</button>");
  expect(load).not.toHaveBeenCalled();
});
