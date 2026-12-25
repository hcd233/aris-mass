import { describe, expect, it } from "vitest";
import { chooseModel, modelOptions, resolveModel } from "./model-selection";

const a = {
  key: "a",
  name: "Same",
  provider: "North",
  efforts: ["low", "high"],
  defaultEffort: "low",
  isDefault: true,
};
const b = { key: "b", name: "Same", provider: "South", efforts: ["high", "xhigh"] };
const c = { key: "c", name: "Fixed", efforts: [] };
const catalog = { modelSelection: true, models: [a, b, c] };

describe("原生模型草稿", () => {
  it("切换时保留可用显式档，失效时或重置时只用声明的默认档", () => {
    expect(chooseModel(b, "high")).toEqual({ modelKey: "b", effort: "high" });
    expect(chooseModel(a, "xhigh")).toEqual({ modelKey: "a", effort: "low" });
    expect(chooseModel(a)).toEqual({ modelKey: "a", effort: "low" });
    expect(chooseModel(b)).toStrictEqual({ modelKey: "b" });
    expect(chooseModel(c, "high")).toStrictEqual({ modelKey: "c" });
  });

  it("搜索保留提供方，同一提供方的重名也能区分，不拿名字做键", () => {
    const options = modelOptions([a, b, { ...b, key: "d" }], "  south ");
    expect(options.map((o) => o.model.key)).toEqual(["b", "d"]);
    expect(options[0].label).toContain("South");
    expect(options[0].label).not.toBe(options[1].label);
    expect(modelOptions([a, b, c], "SAME")).toHaveLength(2);
  });

  it("首建不冒充默认；仅已有会话且缺少已知值时要求确认", () => {
    expect(resolveModel(catalog, undefined).modelChoice).toBeUndefined();
    expect(resolveModel(catalog, undefined).modelIssue).toBeUndefined();
    expect(resolveModel(catalog, {}).modelIssue).toBe("missing_model");
    expect(resolveModel(catalog, { modelKey: "a" }).modelIssue).toBe("missing_effort");
    expect(resolveModel(catalog, { modelKey: "c" }).modelIssue).toBeUndefined();
    expect(resolveModel(catalog, {}, { modelKey: "b" }).modelIssue).toBeUndefined();
    expect(resolveModel(catalog, { followNative: true }).modelChoice).toEqual({
      followNative: true,
    });
    expect(resolveModel({}, {}).modelIssue).toBeUndefined();
  });

  it("空清单、撤销枚举和失效值均不可静默回退，明确跟随不受旧偏好干扰", () => {
    const old = { modelKey: "a", effort: "xhigh" };
    expect(resolveModel(catalog, old)).toMatchObject({
      modelIssue: "unavailable_effort",
      modelChoice: old,
    });
    expect(resolveModel({}, old).modelIssue).toBe("unavailable_model");
    expect(resolveModel(catalog, old, { modelKey: "gone" }).modelIssue).toBe("unavailable_model");
    expect(resolveModel({}, old, { followNative: true }).modelIssue).toBeUndefined();
    expect(resolveModel({ ...catalog, models: [] }, old, { followNative: true }).modelIssue).toBe(
      "no_models",
    );
  });
});
