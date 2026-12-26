import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";
import { PermissionGuard } from "./permission-guard";

vi.mock("next/navigation", () => ({ useRouter: () => ({ replace: vi.fn() }) }));
vi.mock("@/lib/i18n", () => ({ useT: () => (key: string) => key }));
vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({
    user: null,
    isLoading: false,
    profileTraceId: "11111111-1111-4111-8111-111111111111",
  }),
}));
const tokens = vi.hoisted(() => ({
  access: null as string | null,
  refresh: null as string | null,
}));
vi.mock("@/lib/token-store", () => ({
  getAccessToken: () => tokens.access,
  getRefreshToken: () => tokens.refresh,
}));
afterEach(() => {
  tokens.access = null;
  tokens.refresh = null;
});
it.each(["access", "refresh"] as const)(
  "offers retry without rendering protected content when %s credentials survive a temporary failure",
  (field) => {
    tokens[field] = "local-test-token";
    const html = renderToStaticMarkup(<PermissionGuard>private content</PermissionGuard>);
    expect(html).toContain("common.retry");
    expect(html).toContain("11111111-1111-4111-8111-111111111111");
    expect(html).not.toContain("private content");
  },
);
it("has no retry screen after definitive expiry", () => {
  expect(renderToStaticMarkup(<PermissionGuard>private content</PermissionGuard>)).toBe("");
});
