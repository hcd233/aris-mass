import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { clearTokens, getAccessToken, getRefreshToken, saveTokens } from "./token-store";

describe("token-store", () => {
  let data: Map<string, string>;

  beforeEach(() => {
    data = new Map();
    vi.stubGlobal("window", {});
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => data.get(k) ?? null,
      setItem: (k: string, v: string) => data.set(k, v),
      removeItem: (k: string) => data.delete(k),
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("keeps the old refresh token when the new one is empty", () => {
    saveTokens({ accessToken: "a1", refreshToken: "r1" });
    saveTokens({ accessToken: "a2", refreshToken: null });
    expect(getAccessToken()).toBe("a2");
    expect(getRefreshToken()).toBe("r1");
  });

  it("reports whether any token existed before clearing", () => {
    expect(clearTokens()).toBe(false);
    saveTokens({ refreshToken: "r1" });
    expect(clearTokens()).toBe(true);
    expect(getAccessToken()).toBeNull();
    expect(getRefreshToken()).toBeNull();
  });

  it("is inert without window", () => {
    vi.stubGlobal("window", undefined);
    saveTokens({ accessToken: "a1" });
    expect(getAccessToken()).toBeNull();
    expect(clearTokens()).toBe(false);
  });
});
