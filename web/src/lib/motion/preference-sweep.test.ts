import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { sweepPage } from "@/components/liquid-glass/glass-sweep";
import { isGlassMotionAllowed } from "./tier-store";
import { loadSweep } from "./sweep-loader";
import { sweepColorsForTheme } from "./sweep-palette";
import { changePreference, nextToggleTheme } from "./preference-sweep";

vi.mock("@/components/liquid-glass/glass-sweep", () => ({ sweepPage: vi.fn() }));
vi.mock("./tier-store", () => ({ isGlassMotionAllowed: vi.fn() }));

beforeEach(async () => {
  vi.stubGlobal("document", {
    documentElement: { lang: "zh", dataset: { theme: "anthropic" } },
    querySelectorAll: () => [],
  });
  vi.stubGlobal("window", { innerWidth: 800, innerHeight: 600 });
  vi.mocked(isGlassMotionAllowed).mockReturnValue(true);
  vi.mocked(sweepPage).mockReturnValue(true);
  await loadSweep();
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
  expect(first).toMatchObject({ from: "center", at: { x: 80, y: 20 }, replace: true });
  expect(first.bare).toBeUndefined();
  expect(second.at).toEqual({ x: 400, y: 300 });
  // 新切换开始前排空上一段尚未提交的偏好
  expect(locale).toHaveBeenCalledOnce();
  expect(theme).not.toHaveBeenCalled();
  second.change();
  first.change();
  expect(locale).toHaveBeenCalledOnce();
  expect(theme).toHaveBeenCalledOnce();
});

it("连续切换时每一段都请求 replace 播放，旧回调不会重复提交或覆盖最后一次操作", () => {
  const first = vi.fn(() => {
    document.documentElement.dataset.theme = "moonshot";
  });
  const second = vi.fn(() => {
    document.documentElement.dataset.theme = "anthropic";
  });
  changePreference("theme", "moonshot", undefined, first);
  expect(first).not.toHaveBeenCalled();
  changePreference("theme", "anthropic", undefined, second);
  expect(sweepPage).toHaveBeenCalledTimes(2);
  for (const call of vi.mocked(sweepPage).mock.calls) {
    expect(call[0]).toMatchObject({ replace: true });
  }
  // 第一段尚未提交时被第二段打断：先落盘旧值，第二段再动画提交最终值
  expect(first).toHaveBeenCalledOnce();
  vi.mocked(sweepPage).mock.calls[0][0].change();
  vi.mocked(sweepPage).mock.calls[1][0].change();
  expect(first).toHaveBeenCalledOnce();
  expect(second).toHaveBeenCalledOnce();
  expect(document.documentElement.dataset.theme).toBe("anthropic");
});

it.each(["theme", "locale"] as const)(
  "连续切换 %s 回到原值时，旧回调不能覆盖最后一次操作",
  (key) => {
    const previous = vi.fn(() => {
      if (key === "theme") document.documentElement.dataset.theme = "moonshot";
      else document.documentElement.lang = "en";
    });
    const latest = vi.fn(() => {
      if (key === "theme") document.documentElement.dataset.theme = "anthropic";
      else document.documentElement.lang = "zh";
    });
    changePreference(key, key === "theme" ? "moonshot" : "en", undefined, previous);
    changePreference(key, key === "theme" ? "anthropic" : "zh", undefined, latest);
    // 上一段尚未提交的旧值先落盘，第二次切换再请求一段新的 Wave
    expect(previous).toHaveBeenCalledOnce();
    expect(sweepPage).toHaveBeenCalledTimes(2);
    vi.mocked(sweepPage).mock.calls[0][0].change();
    expect(latest).not.toHaveBeenCalled();
    vi.mocked(sweepPage).mock.calls[1][0].change();
    expect(latest).toHaveBeenCalledOnce();
    expect(
      key === "theme" ? document.documentElement.dataset.theme : document.documentElement.lang,
    ).toBe(key === "theme" ? "anthropic" : "zh");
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

it("第一次换肤提交前，下一次以待提交的主题为准", () => {
  expect(nextToggleTheme()).toBe("moonshot");
  changePreference("theme", "moonshot", undefined, vi.fn());
  expect(nextToggleTheme()).toBe("anthropic");
  vi.mocked(sweepPage).mock.calls[0][0].change();
});

it.each(["moonshot", "anthropic", "unknown", undefined])(
  "语言切换复用主题 %s 的调色板",
  (theme) => {
    document.documentElement.dataset.theme = theme;
    changePreference("locale", "en", undefined, vi.fn());
    const options = vi.mocked(sweepPage).mock.calls[0][0];
    expect(options.colors).toBe(sweepColorsForTheme(theme));
    options.change();
  },
);
