import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { sweepPage } from "@/components/liquid-glass/glass-sweep";
import { isGlassMotionAllowed } from "./tier-store";
import { changePreference } from "./preference-sweep";

vi.mock("@/components/liquid-glass/glass-sweep", () => ({ sweepPage: vi.fn() }));
vi.mock("./tier-store", () => ({ isGlassMotionAllowed: vi.fn() }));

beforeEach(() => {
  vi.stubGlobal("document", {
    documentElement: { lang: "zh", dataset: { theme: "anthropic" } },
    querySelectorAll: () => [],
  });
  vi.stubGlobal("window", { innerWidth: 800, innerHeight: 600 });
  vi.mocked(isGlassMotionAllowed).mockReturnValue(true);
  vi.mocked(sweepPage).mockReturnValue(true);
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetAllMocks();
});

it("语言和主题从触发点展开，互不覆盖待提交的偏好", () => {
  const locale = vi.fn();
  const theme = vi.fn();
  changePreference("locale", "ja", { x: 80, y: 20 }, locale);
  changePreference("theme", "moonshot", undefined, theme);
  const [[first], [second]] = vi.mocked(sweepPage).mock.calls;
  expect(first).toMatchObject({ from: "center", at: { x: 80, y: 20 } });
  expect(first.bare).toBeUndefined();
  expect(second.at).toEqual({ x: 400, y: 300 });
  expect(locale).not.toHaveBeenCalled();
  second.change();
  first.change();
  expect(locale).toHaveBeenCalledOnce();
  expect(theme).toHaveBeenCalledOnce();
});

it.each(["theme", "locale"] as const)(
  "连续切换 %s 回到原值时，旧回调不能覆盖最后一次操作",
  (key) => {
    const previous = vi.fn();
    const latest = vi.fn();
    changePreference(key, key === "theme" ? "moonshot" : "en", undefined, previous);
    changePreference(key, key === "theme" ? "anthropic" : "zh", undefined, latest);
    expect(sweepPage).toHaveBeenCalledOnce();
    vi.mocked(sweepPage).mock.calls[0][0].change();
    expect(previous).not.toHaveBeenCalled();
    expect(latest).toHaveBeenCalledOnce();
  },
);

it("换肤前给可见的入场动画元素打跳过标记，隐藏节点和已标记节点不动", () => {
  const visible = {
    hasAttribute: vi.fn(() => false),
    setAttribute: vi.fn(),
    getClientRects: () => [{}],
  };
  const marked = {
    hasAttribute: vi.fn(() => true),
    setAttribute: vi.fn(),
    getClientRects: () => [{}],
  };
  const hidden = {
    hasAttribute: vi.fn(() => false),
    setAttribute: vi.fn(),
    getClientRects: () => [],
  };
  vi.stubGlobal("document", {
    documentElement: { lang: "zh", dataset: { theme: "anthropic" } },
    querySelectorAll: () => [visible, marked, hidden],
  });
  const apply = vi.fn();
  changePreference("locale", "en", undefined, apply);
  vi.mocked(sweepPage).mock.calls[0][0].change();
  expect(visible.setAttribute).not.toHaveBeenCalled();
  changePreference("theme", "moonshot", undefined, apply);
  vi.mocked(sweepPage).mock.calls[1][0].change();
  expect(visible.setAttribute).toHaveBeenCalledWith("data-enter-skip", "");
  expect(marked.setAttribute).not.toHaveBeenCalled();
  expect(hidden.setAttribute).not.toHaveBeenCalled();
});

it("系统限制动效或浏览器拒绝播放时直接提交一次", () => {
  const apply = vi.fn();
  vi.mocked(isGlassMotionAllowed).mockReturnValueOnce(false);
  changePreference("locale", "en", undefined, apply);
  expect(sweepPage).not.toHaveBeenCalled();
  expect(apply).toHaveBeenCalledOnce();
  vi.mocked(sweepPage).mockReturnValue(false);
  changePreference("theme", "moonshot", undefined, apply);
  expect(apply).toHaveBeenCalledTimes(2);
});
