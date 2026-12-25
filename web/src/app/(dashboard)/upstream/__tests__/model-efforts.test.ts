import { describe, expect, it } from "vitest";
import { initialModelForm, type ModelForm } from "../model-form";
import { applyModelSpec, reasoningEffortsPatch } from "../model-efforts";

const form: ModelForm = {
  ...initialModelForm(),
  upstreamModel: "sample",
  reasoningEfforts: ["high"],
};

describe("模型推理档位", () => {
  it.each([{}, { reasoningEfforts: [] }])("导入命中但无档位时清空旧值", (spec) => {
    const imported = applyModelSpec(form, "sample", {
      error: null,
      found: true,
      sourceProvider: "openai",
      ...spec,
    });
    expect(imported.reasoningEfforts).toEqual([]);
    expect(
      reasoningEffortsPatch(imported.reasoningEffortsDirty, imported.reasoningEfforts),
    ).toEqual({ reasoningEfforts: [] });
  });

  it("规格不可信时保留原值", () => {
    const updated = applyModelSpec(form, "sample", {
      error: null,
      found: true,
      sourceProvider: "a",
      specIssues: ["contextLength", "reasoningEfforts"],
      contextLength: 2,
      maxOutputTokens: 77,
      capabilities: ["image"],
    });
    expect(updated.reasoningEfforts).toEqual(["high"]);
    expect(updated.reasoningEffortsDirty).toBe(form.reasoningEffortsDirty);
    expect(updated.contextLength).toBe(form.contextLength);
    expect(updated.maxOutputTokens).toBe(77);
    expect(updated.capabilities).toEqual(["text", "image"]);
  });
  it("不应用缺少来源的旧响应", () => {
    expect(applyModelSpec(form, "sample", { error: null, found: true })).toBe(form);
  });
  it("未命中或返回时模型已改变，保留用户表单", () => {
    expect(applyModelSpec(form, "sample", { error: null, found: false })).toBe(form);
    expect(applyModelSpec(form, "other", { error: null, found: true })).toBe(form);
  });

  it("未编辑档位时省略字段，不论列表回填的是空值还是已有档位", () => {
    expect(reasoningEffortsPatch(false, [])).toEqual({});
    expect(reasoningEffortsPatch(false, ["high", "low"])).toEqual({});
  });

  it("主动清除全部档位发空数组；修改后按档位顺序提交", () => {
    expect(reasoningEffortsPatch(true, [])).toEqual({ reasoningEfforts: [] });
    expect(reasoningEffortsPatch(true, ["high", "low"])).toEqual({
      reasoningEfforts: ["low", "high"],
    });
  });
});
