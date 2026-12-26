import { expect, it } from "vitest";
import type { MessageItem } from "@/lib/types";
import { buildToolResultsByID, lookupToolResult } from "./content-extract";

function tool(id: string, text: string, raw?: string): MessageItem {
  return {
    id: 1,
    modelId: "",
    createdAt: "",
    message: { role: "tool", tool_call_id: id, content: text, raw_content: raw },
  };
}

it("精确 ID 各自关联结果，规范化后有多个候选时不猜测", () => {
  const results = buildToolResultsByID([
    tool("A_b", "first"),
    tool("a-b", "second"),
    tool("c_d", "only"),
  ]);
  expect(lookupToolResult(results, "A_b")?.text).toBe("first");
  expect(lookupToolResult(results, "a-b")?.text).toBe("second");
  expect(lookupToolResult(results, "CD")?.text).toBe("only");
  expect(lookupToolResult(results, "ab")).toBeUndefined();
});

it("调用侧别名冲突时不能把唯一回执串给另一条调用，精确 ID 和无歧义别名仍可读", () => {
  const results = buildToolResultsByID([
    {
      id: 2,
      modelId: "",
      createdAt: "",
      message: {
        role: "assistant",
        tool_calls: ["A_b", "a-b", "c_d"].map((id) => ({ id, name: "read", arguments: "{}" })),
      },
    },
    tool("A_b", "first"),
    tool("CD", "unique"),
  ]);
  expect(lookupToolResult(results, "A_b")?.text).toBe("first");
  expect(lookupToolResult(results, "a-b")).toBeUndefined();
  expect(lookupToolResult(results, "ab")).toBeUndefined();
  expect(lookupToolResult(results, "c_d")?.text).toBe("unique");
});

it("相同 ID 重复的同一结果可读，输出冲突后精确查找和别名都不能错联", () => {
  const results = buildToolResultsByID([
    tool("x-1", "a"),
    tool("x-1", "b"),
    tool("x-1", "a"),
    tool("X1", "other"),
    tool("y-1", "same"),
    tool("y-1", "same"),
    tool("z", "same", "raw1"),
    tool("z", "same", "raw2"),
  ]);
  expect(lookupToolResult(results, "x-1")).toBeUndefined();
  expect(lookupToolResult(results, "x1")).toBeUndefined();
  expect(lookupToolResult(results, "X1")?.text).toBe("other");
  expect(lookupToolResult(results, "y1")?.text).toBe("same");
  expect(lookupToolResult(results, "z")).toBeUndefined();
});

it("查找只认自有 ID，原型名也能作为真实 ID", () => {
  expect(lookupToolResult({}, "constructor")).toBeUndefined();
  const results = buildToolResultsByID([tool("__proto__", "valid")]);
  expect(lookupToolResult(results, "__proto__")?.text).toBe("valid");
  expect(lookupToolResult(results, "text")).toBeUndefined();
});

it("直接传入现有字典时，多次别名和缺失查找至多遍历一次", () => {
  let scans = 0;
  const results = new Proxy(
    { a_b: { text: "match" } },
    {
      ownKeys(target) {
        scans++;
        return Reflect.ownKeys(target);
      },
    },
  );
  expect(lookupToolResult(results, "a_b")?.text).toBe("match");
  expect(scans).toBe(0);
  for (let i = 0; i < 50; i++) expect(lookupToolResult(results, `missing-${i}`)).toBeUndefined();
  expect(lookupToolResult(results, "AB")?.text).toBe("match");
  expect(scans).toBeLessThanOrEqual(1);
});
