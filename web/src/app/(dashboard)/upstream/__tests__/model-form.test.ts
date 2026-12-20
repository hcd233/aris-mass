import { describe, expect, it } from "vitest";
import { canSyncHistory, initialModelForm, modelPayload } from "../model-form";
import { model } from "./model-fixture";

describe("模型编辑", () => {
  it("从分组改名并勾选同步后，再打开缺少端点的平铺模型只认本次选择", () => {
    const first = initialModelForm(model);
    first.modelId = " new ";
    first.syncHistory = true;
    expect(modelPayload(first)).toMatchObject({ modelId: "new", syncHistory: true });

    const next = initialModelForm({ ...model, id: 8, modelId: "second" });
    expect(next.syncHistory).toBe(false);
    expect(next.modelIdTouched).toBe(true);
    expect(canSyncHistory(next)).toBe(false);
    next.modelId = "old";
    expect(canSyncHistory(next)).toBe(true);
    expect(modelPayload(next)).toEqual({
      alias: "chat",
      modelId: "old",
      upstreamModel: "provider-chat",
      contextLength: 8192,
      maxOutputTokens: 1024,
      capabilities: ["text", "image"],
      priority: -1,
      weight: 3,
    });
  });

  it.each(["old", " old ", "  "])("已勾选但 ID 未变或为空时不提交同步（%s）", (modelId) => {
    const form = { ...initialModelForm(model), modelId, syncHistory: true };
    expect(canSyncHistory(form)).toBe(false);
    const body = modelPayload(form);
    expect(body).not.toHaveProperty("syncHistory");
    expect(body.modelId).toBe(modelId.trim() ? "old" : undefined);
  });

  it("新建时 ID 跟随别名，不发同步标记，未改推理档位也提交默认值", () => {
    const form = initialModelForm();
    expect(form.modelIdTouched).toBe(false);
    const body = modelPayload({ ...form, modelId: "new", syncHistory: true });
    expect(body).not.toHaveProperty("syncHistory");
    expect(body.reasoningEfforts).toEqual([]);
  });

  it("缺规格时回填默认值，档位只有显式修改后才更新", () => {
    const form = initialModelForm({
      ...model,
      contextLength: 0,
      maxOutputTokens: 0,
      capabilities: [],
    });
    expect(form).toMatchObject({
      contextLength: 256000,
      maxOutputTokens: 65536,
      capabilities: ["text"],
    });
    expect(modelPayload(form)).not.toHaveProperty("reasoningEfforts");
    form.reasoningEffortsDirty = true;
    form.reasoningEfforts = [];
    expect(modelPayload(form).reasoningEfforts).toEqual([]);
  });
});
