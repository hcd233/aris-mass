import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";
import { toast } from "sonner";
import { ApiError } from "./api/core";
import { showErrorToast } from "./api-error-handler";

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));
vi.mock("@/lib/i18n", () => ({
  useT: () => (key: string) => key,
  translate: (key: string) => key,
}));
const id = "11111111-1111-4111-8111-111111111111";
afterEach(() => vi.clearAllMocks());

it.each(["保存失败", undefined])("编号独立于翻译和按钮：%s", (title) => {
  const action = { label: "重试", onClick: vi.fn() };
  showErrorToast(new ApiError(503, "private-body", id), { title, action, description: "稍后再试" });
  const [text, opts] = vi.mocked(toast.error).mock.calls[0];
  expect(text).toBe(title ?? "稍后再试");
  expect(opts?.action).toBe(action);
  const html = renderToStaticMarkup(<>{opts?.description}</>);
  expect(html).toContain(id);
  expect(html).not.toContain("private-body");
  if (title) expect(html).toContain("稍后再试");
});

it("重复分享的专用文案与原请求号同时保留", () => {
  const err = new ApiError(
    200,
    JSON.stringify({ error: { code: 10004, message: "private-message" } }),
    id,
  );
  showErrorToast(err, { description: "already shared" });
  const [text, opts] = vi.mocked(toast.error).mock.calls[0];
  expect(text).toBe("already shared");
  expect(renderToStaticMarkup(<>{opts?.description}</>)).toContain(id);
});

it("会话失效已提示登录，不弹第二条", () => {
  const err = new ApiError(401, "", id);
  err.notified = true;
  showErrorToast(err);
  expect(toast.error).not.toHaveBeenCalled();
});
