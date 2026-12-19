import { expect, it } from "vitest";
import { readOAuthCallback } from "@/lib/oauth";
import {
  cleanAuthUrl,
  consumeLoginHandoff,
  isModifiedClick,
  markLoginHandoff,
  resolveCallbackEntry,
} from "./login-flow";

it.each([
  ["?ref=x", "none"],
  ["?error=access_denied&state=provider:github:test&code=old", "denied"],
  ["?code=abc", "incomplete"],
  ["?state=s", "incomplete"],
  ["?state=unknown&code=x", "invalid"],
  ["?code=x&state=provider:google:abc", "exchange"],
])("回调参数 %s 识别为 %s", (query, kind) => {
  expect(readOAuthCallback(query).kind).toBe(kind);
});

const click = (over = {}) => ({
  button: 0,
  metaKey: false,
  ctrlKey: false,
  shiftKey: false,
  altKey: false,
  ...over,
});

it("普通左键才允许拦截，修饰键与中键放行", () => {
  expect(isModifiedClick(click())).toBe(false);
  expect(isModifiedClick(click({ metaKey: true }))).toBe(true);
  expect(isModifiedClick(click({ ctrlKey: true }))).toBe(true);
  expect(isModifiedClick(click({ shiftKey: true }))).toBe(true);
  expect(isModifiedClick(click({ altKey: true }))).toBe(true);
  expect(isModifiedClick(click({ button: 1 }))).toBe(true);
});

it("清理 code/state，保留其它查询参数", () => {
  expect(cleanAuthUrl("/web/callback/", "?code=a&state=b")).toBe("/web/callback/");
  expect(cleanAuthUrl("/web/callback/", "?x=1&code=a&state=b&y=2")).toBe("/web/callback/?x=1&y=2");
  expect(cleanAuthUrl("/web/login/", "")).toBe("/web/login/");
  expect(cleanAuthUrl("/web/login/", "?error=denied&error_description=refused&state=x&ref=1")).toBe(
    "/web/login/?ref=1",
  );
});

it("交接标记只消费一次，存储异常不抛错", () => {
  const store = new Map<string, string>();
  const storage = {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
    removeItem: (k: string) => void store.delete(k),
  };
  markLoginHandoff(storage);
  expect(consumeLoginHandoff(storage)).toBe(true);
  expect(consumeLoginHandoff(storage)).toBe(false);
  const broken = {
    getItem: () => {
      throw new Error("x");
    },
    setItem: () => {
      throw new Error("x");
    },
    removeItem: () => {
      throw new Error("x");
    },
  };
  expect(consumeLoginHandoff(broken)).toBe(false);
});

it("sessionStorage 属性访问被拒绝时仍可登录", () => {
  const before = Object.getOwnPropertyDescriptor(globalThis, "sessionStorage");
  Object.defineProperty(globalThis, "sessionStorage", {
    configurable: true,
    get() {
      throw new DOMException("disabled", "SecurityError");
    },
  });
  try {
    expect(markLoginHandoff).not.toThrow();
    expect(consumeLoginHandoff()).toBe(false);
  } finally {
    if (before) Object.defineProperty(globalThis, "sessionStorage", before);
    else Reflect.deleteProperty(globalThis, "sessionStorage");
  }
});

it("回调入口在有参数/等待鉴权/已登录重定向/未登录报错间判定", () => {
  expect(resolveCallbackEntry({ hasParams: true, isLoading: true, authenticated: false })).toBe(
    "params",
  );
  expect(resolveCallbackEntry({ hasParams: false, isLoading: true, authenticated: false })).toBe(
    "wait",
  );
  expect(resolveCallbackEntry({ hasParams: false, isLoading: false, authenticated: true })).toBe(
    "redirect",
  );
  expect(resolveCallbackEntry({ hasParams: false, isLoading: false, authenticated: false })).toBe(
    "error",
  );
});
