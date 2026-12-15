import { expect, it } from "vitest";
import {
  cleanAuthUrl,
  consumeLoginHandoff,
  hasLoginHandoff,
  isModifiedClick,
  markLoginHandoff,
  resolveCallbackEntry,
  shouldAutoRedirectToDashboard,
} from "./login-flow";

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
});

it("交接标记只消费一次，存储异常不抛错", () => {
  const store = new Map<string, string>();
  const storage = {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
    removeItem: (k: string) => void store.delete(k),
  };
  expect(hasLoginHandoff(storage)).toBe(false);
  markLoginHandoff(storage);
  expect(hasLoginHandoff(storage)).toBe(true);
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
  expect(hasLoginHandoff(broken)).toBe(false);
  expect(consumeLoginHandoff(broken)).toBe(false);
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

it("完成视图展示期间不触发已登录自动跳转", () => {
  expect(shouldAutoRedirectToDashboard({ completed: true, accessToken: "a", user: {} })).toBe(
    false,
  );
  expect(shouldAutoRedirectToDashboard({ completed: false, accessToken: "a", user: {} })).toBe(
    true,
  );
  expect(shouldAutoRedirectToDashboard({ completed: false, accessToken: null, user: {} })).toBe(
    false,
  );
});
