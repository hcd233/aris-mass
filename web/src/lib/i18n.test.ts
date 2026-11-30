import { afterEach, describe, expect, it, vi } from "vitest";
import { detectBrowserLocale } from "./i18n";

function stubBrowser(stored: string | null, language: string) {
  vi.stubGlobal("window", {});
  vi.stubGlobal("localStorage", { getItem: () => stored });
  vi.stubGlobal("navigator", { language });
}

describe("detectBrowserLocale", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("prefers the stored locale, including ja", () => {
    stubBrowser("ja", "en-US");
    expect(detectBrowserLocale()).toBe("ja");
  });

  it("falls back to the browser language when nothing is stored", () => {
    stubBrowser(null, "ja-JP");
    expect(detectBrowserLocale()).toBe("ja");
    stubBrowser(null, "zh-CN");
    expect(detectBrowserLocale()).toBe("zh");
  });

  it("ignores unsupported stored values", () => {
    stubBrowser("fr", "en-GB");
    expect(detectBrowserLocale()).toBe("en");
  });
});
