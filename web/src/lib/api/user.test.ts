import { describe, expect, it, vi } from "vitest";
import { request } from "./core";
import { userApi } from "./user";

vi.mock("./core", () => ({ API_PREFIX: "/api/web/v1", request: vi.fn() }));

describe("修改昵称", () => {
  const current = {
    id: 7,
    permission: "user" as const,
    name: "Alice",
    email: "alice@example.test",
    avatar: "https://example.test/a.png",
  };

  it("保留邮箱与头像，成功响应为空时用提交的昵称更新展示", async () => {
    vi.mocked(request).mockResolvedValueOnce({});
    const saved = await userApi.updateProfileName(current, "Ada");
    expect(request).toHaveBeenCalledWith("/api/web/v1/user", {
      method: "PATCH",
      body: JSON.stringify({ user: { name: "Ada", email: current.email, avatar: current.avatar } }),
    });
    expect(saved).toEqual({ ...current, name: "Ada" });
    expect(current.name).toBe("Alice");
  });

  it("请求失败时保留错误供按钮重试", async () => {
    const error = new Error("保存失败");
    vi.mocked(request).mockRejectedValueOnce(error);
    await expect(userApi.updateProfileName(current, "Ada")).rejects.toBe(error);
  });
});
