import { expect, it, vi } from "vitest";
import { useMoonshotGlass } from "./use-moonshot-glass";
import * as glass from "./moonshot-glass";

const preferences = vi.hoisted(() => ({ theme: "moonshot", motion: true }));
vi.mock("@/lib/theme", () => ({ useTheme: () => preferences }));
vi.mock("@/lib/motion/tier-store", () => ({
  useGlassMotion: (active: boolean) => active && preferences.motion,
}));

it("符合条件时同步返回同一套组件，未激活或关闭动效时不挂载", () => {
  expect(useMoonshotGlass()).toBe(glass);
  expect(useMoonshotGlass(false)).toBeNull();
  preferences.motion = false;
  expect(useMoonshotGlass()).toBeNull();
  preferences.motion = true;
  preferences.theme = "anthropic";
  expect(useMoonshotGlass()).toBeNull();
  preferences.theme = "moonshot";
  expect(useMoonshotGlass()).toBe(glass);
});
