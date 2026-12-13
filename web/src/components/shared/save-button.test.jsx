import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api-client";
import { showErrorToast } from "@/lib/api-error-handler";
import { I18nProvider } from "@/lib/i18n";
import { SaveButton } from "./save-button";

vi.mock("@/components/glass/use-moonshot-glass", () => ({ useMoonshotGlass: () => null }));
vi.mock("@/components/ui/button", () => ({ Button: vi.fn(() => null) }));
vi.mock("@/lib/api-error-handler", () => ({ showErrorToast: vi.fn() }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

// 取同一次渲染的回调，复现 disabled 写入 DOM 之前的重复点击。
function renderSave(onSave) {
  renderToStaticMarkup(
    <I18nProvider>
      <SaveButton
        label="保存"
        value="Ada"
        onSave={onSave}
        successMessage="资料已更新"
        errorTitle="更新资料失败"
      />
    </I18nProvider>,
  );
  return Button.mock.lastCall[0].onClick;
}

describe("保存请求", () => {
  beforeEach(() => vi.clearAllMocks());

  it("同步连点只提交一次，失败只提示一次，随后可以重试", async () => {
    const error = new Error("请求失败");
    const onSave = vi.fn().mockRejectedValueOnce(error).mockResolvedValueOnce("Ada");
    const save = renderSave(onSave);
    await Promise.all([save(), save()]);
    expect(onSave).toHaveBeenCalledTimes(1);
    expect(showErrorToast).toHaveBeenCalledExactlyOnceWith(error, { title: "更新资料失败" });
    expect(toast.success).not.toHaveBeenCalled();
    await save();
    expect(onSave).toHaveBeenCalledTimes(2);
    expect(toast.success).toHaveBeenCalledExactlyOnceWith("资料已更新");
  });

  it("会话过期只提示一次，已续期的写操作仍提示手动重试", async () => {
    const expired = Object.assign(new ApiError(401, ""), { notified: true });
    const retry = new ApiError(401, "");
    const save = renderSave(vi.fn().mockRejectedValueOnce(expired).mockRejectedValueOnce(retry));
    await save();
    expect(showErrorToast).not.toHaveBeenCalled();
    await save();
    expect(showErrorToast).toHaveBeenCalledExactlyOnceWith(retry, { title: "更新资料失败" });
  });

  it("没有确认值时不显示成功", async () => {
    await renderSave(async () => undefined)();
    expect(toast.success).not.toHaveBeenCalled();
    expect(toast.error).toHaveBeenCalledExactlyOnceWith("更新资料失败");
  });
});
