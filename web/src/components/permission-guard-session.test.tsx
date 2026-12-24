import { act, useLayoutEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { AuthProvider, useAuth } from "@/lib/auth-context";
import { stubLocalStorage } from "../../test/render-hook";
import { PermissionGuard } from "./permission-guard";

const replace = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ replace }) }));
vi.mock("@/lib/i18n", () => ({
  useT: () => (key: string) => key,
  translate: (key: string) => key,
  detectBrowserLocale: () => "zh",
}));
vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

let retry: (() => void) | undefined;
vi.mock("@/components/ui/button", () => ({
  Button: ({ onClick }: { onClick: () => void }) => {
    retry = onClick;
    return null;
  },
}));

// 只让 React 挂载守卫与状态探针；弹窗实际可见性由 web_glass 在浏览器里验证。
const fetchMock = vi.fn<typeof fetch>();
const profile = (id: number) => Response.json({ user: { id, permission: "user" } });
let visible: string | null;
let edit: (draft: string) => void;
function Draft() {
  const { user } = useAuth();
  const [draft, setDraft] = useState("");
  useLayoutEffect(() => {
    edit = setDraft;
    visible = `${user?.id}:${draft}`;
    return () => {
      visible = null;
    };
  }, [user?.id, draft]);
  return null;
}

let root: ReturnType<typeof createRoot>;
beforeEach(async () => {
  vi.useFakeTimers();
  replace.mockClear();
  retry = undefined;
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal(
    "window",
    Object.assign(new EventTarget(), {
      HTMLIFrameElement: class {},
      setTimeout,
      clearTimeout,
      location: { reload: vi.fn() },
    }),
  );
  const doc = Object.assign(new EventTarget(), { nodeType: 9, defaultView: window });
  function element(tag: string) {
    return Object.assign(new EventTarget(), {
      tagName: tag.toUpperCase(),
      nodeType: 1,
      ownerDocument: doc,
      setAttribute() {},
      removeAttribute() {},
      appendChild() {},
      removeChild() {},
      classList: { add() {}, remove() {} },
    });
  }
  vi.stubGlobal("document", Object.assign(doc, { body: element("body"), createElement: element }));
  stubLocalStorage().set("access_token", "first");
  vi.stubGlobal("fetch", fetchMock.mockReset().mockResolvedValueOnce(profile(1)));
  root = createRoot(element("div") as unknown as Element);
  await act(() =>
    root.render(
      <AuthProvider>
        <PermissionGuard allowDemo>
          <Draft />
        </PermissionGuard>
      </AuthProvider>,
    ),
  );
  await act(() => edit("unsaved"));
  expect(visible).toBe("1:unsaved");
});
afterEach(async () => {
  await act(() => root.unmount());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function rotate(token: string) {
  await act(async () => {
    localStorage.setItem("access_token", token);
    window.dispatchEvent(Object.assign(new Event("storage"), { key: "access_token" }));
    await vi.runOnlyPendingTimersAsync();
  });
}

it("仅有 refresh 凭据的冷启暂时失败后，重试采用另一标签刚写入的凭据版本", async () => {
  localStorage.removeItem("access_token");
  localStorage.setItem("refresh_token", "cold");
  fetchMock.mockRejectedValueOnce(new TypeError("offline"));
  await act(() =>
    root.render(
      <AuthProvider key="cold">
        <PermissionGuard allowDemo>
          <Draft />
        </PermissionGuard>
      </AuthProvider>,
    ),
  );
  expect(retry).toBeDefined();
  localStorage.setItem("access_token", "renewed");
  localStorage.setItem("refresh_token", "new-refresh");
  fetchMock.mockResolvedValueOnce(profile(2));
  await act(async () => retry!());
  expect(visible).toBe("2:");
});

it("复核期间暂停普通页面，换号后新用户不继承旧用户的表单", async () => {
  const pending = Promise.withResolvers<Response>();
  fetchMock.mockReturnValueOnce(pending.promise);
  await rotate("second");
  expect(visible).toBeNull();
  await act(async () => pending.resolve(profile(2)));
  expect(visible).toBe("2:");
});

it("连续换号，迟到的复核不能恢复前一个账号", async () => {
  const stale = Promise.withResolvers<Response>();
  fetchMock.mockReturnValueOnce(stale.promise).mockResolvedValueOnce(profile(3));
  await rotate("second");
  await rotate("third");
  expect(visible).toBe("3:");
  await act(async () => stale.resolve(profile(2)));
  expect(visible).toBe("3:");
});

it("同账号续期复核暂时失败，原地重试后恢复草稿", async () => {
  fetchMock.mockResolvedValueOnce(new Response(null, { status: 503 }));
  await rotate("renewed");
  expect(visible).toBeNull();
  expect(replace).not.toHaveBeenCalled();
  expect(retry).toBeDefined();
  fetchMock.mockResolvedValueOnce(profile(1));
  await act(async () => retry!());
  expect(visible).toBe("1:unsaved");
});

it("待审期间复核暂时失败也可重试，不会停留在错误的旧权限", async () => {
  fetchMock.mockResolvedValueOnce(Response.json({ user: { id: 1, permission: "pending" } }));
  await rotate("pending");
  expect(visible).toBeNull();
  fetchMock.mockRejectedValueOnce(new TypeError("offline"));
  await rotate("promoted");
  expect(retry).toBeDefined();
  fetchMock.mockResolvedValueOnce(profile(1));
  await act(async () => retry!());
  expect(visible).toBe("1:");
});

it("复核被明确拒绝时丢弃身份并返回登录，不提供重试", async () => {
  fetchMock.mockResolvedValueOnce(new Response(null, { status: 401 }));
  await rotate("expired");
  expect(visible).toBeNull();
  expect(localStorage.getItem("access_token")).toBeNull();
  expect(replace).toHaveBeenCalledWith("/login/");
  expect(retry).toBeUndefined();
});
