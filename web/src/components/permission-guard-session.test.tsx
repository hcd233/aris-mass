import { act, useLayoutEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { AuthProvider, useAuth } from "@/lib/auth-context";
import { stubLocalStorage } from "../../test/render-hook";
import { useModelPrefill } from "@/app/(dashboard)/upstream/use-model-prefill";
import { LoginProgress } from "./auth/login-progress";
import { useLoginCompletion } from "./auth/use-login-completion";
import { PermissionGuard } from "./permission-guard";

const replace = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ replace, prefetch: vi.fn() }) }));
vi.mock("@/lib/theme", () => ({ useTheme: () => ({ theme: "anthropic" }) }));
vi.mock("@/components/preference-controls", () => ({ PreferenceControls: () => null }));
let confirm: (() => void) | undefined;
let navigate: () => void;
vi.mock("@/lib/motion/login-transition", () => ({
  navigateWithSweep: (options: { navigate: () => void }) => {
    navigate = options.navigate;
  },
}));
vi.mock("./auth/enter-slide", () => ({
  EnterSlide: ({ onConfirm }: { onConfirm: () => void }) => {
    useLayoutEffect(() => {
      confirm = onConfirm;
      return () => {
        confirm = undefined;
      };
    }, [onConfirm]);
    return null;
  },
}));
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
      querySelector: () => null,
      appendChild() {},
      removeChild() {},
      classList: { add() {}, remove() {} },
    });
  }
  vi.stubGlobal(
    "document",
    Object.assign(doc, {
      body: element("body"),
      createElement: element,
      createElementNS: (_: string, name: string) => element(name),
      createTextNode: (text: string) => ({ nodeType: 3, nodeValue: text }),
    }),
  );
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

it.each(["同号", "换号", "失败"])(
  "登录确认中跨标签复核（%s），暂停滑块，旧转场不能跳转",
  async (outcome) => {
    vi.stubGlobal("history", { replaceState() {} });
    let login!: ReturnType<typeof useLoginCompletion>;
    function Login() {
      const state = useLoginCompletion();
      useLayoutEffect(() => {
        login = state;
      });
      return <LoginProgress completed={state.completed} />;
    }
    await act(async () =>
      root.render(
        <AuthProvider>
          <Login />
        </AuthProvider>,
      ),
    );
    fetchMock
      .mockResolvedValueOnce(Response.json({ accessToken: "demo", refreshToken: "refresh" }))
      .mockResolvedValueOnce(profile(1));
    await act(async () => login.demoLogin());
    expect(login.completed).toBe(true);
    const previous = confirm!;
    previous();
    const pending = Promise.withResolvers<Response>();
    fetchMock.mockReturnValueOnce(pending.promise);
    await rotate("renewed");
    expect(login.processing).toBe(true);
    expect(login.error).toBeNull();
    expect(confirm).toBeUndefined();
    await act(async () =>
      pending.resolve(
        outcome === "失败"
          ? new Response(null, { status: 503 })
          : profile(outcome === "换号" ? 2 : 1),
      ),
    );
    navigate();
    previous();
    navigate();
    expect(replace).not.toHaveBeenCalled();
    if (outcome === "失败") {
      expect(login.error).toBe("login.profile_failed");
      expect(login.retry).toBeTypeOf("function");
      expect(confirm).toBeUndefined();
    } else {
      expect(confirm).not.toBe(previous);
      confirm!();
      navigate();
      expect(replace).toHaveBeenCalledOnce();
    }
  },
);

it("同账号复核恢复后可重新预填，旧请求和手动编辑前的请求都不能覆盖表单", async () => {
  let prefill!: ReturnType<typeof useModelPrefill>;
  function Form() {
    const state = useModelPrefill();
    useLayoutEffect(() => {
      prefill = state;
    });
    return null;
  }
  await act(() =>
    root.render(
      <AuthProvider>
        <PermissionGuard allowDemo>
          <Form />
        </PermissionGuard>
      </AuthProvider>,
    ),
  );
  const old = Promise.withResolvers<Response>();
  const retry = Promise.withResolvers<Response>();
  const result = () => Response.json({ found: true, sourceProvider: "test", contextLength: 20 });
  fetchMock
    .mockReturnValueOnce(old.promise)
    .mockResolvedValueOnce(profile(1))
    .mockReturnValueOnce(retry.promise);
  let value = 1;
  const run = () =>
    prefill.run("model", (rsp) => {
      value = rsp.contextLength!;
      return "filled";
    });
  await act(async () => {
    void run();
  });
  expect(prefill.busy).toBe(true);
  await rotate("renewed");
  expect(prefill.busy).toBe(false);
  await act(async () => {
    void run();
  });
  await act(async () => old.resolve(result()));
  expect(prefill.busy).toBe(true);
  expect(value).toBe(1);
  await act(() => prefill.invalidate());
  value = 8;
  await act(async () => retry.resolve(result()));
  expect(value).toBe(8);
  expect(prefill.message).toBe("");
  fetchMock.mockResolvedValueOnce(result());
  await act(run);
  expect(value).toBe(20);
});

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
