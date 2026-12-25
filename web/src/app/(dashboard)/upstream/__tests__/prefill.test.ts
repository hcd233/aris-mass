import { describe, expect, it } from "vitest";
import { createPrefillGuard } from "../prefill";

describe("预填请求有效期", () => {
  it("同名重开与逆序返回", () => {
    const guard = createPrefillGuard();
    const a = guard.begin();
    guard.invalidate();
    const b = guard.begin();
    expect(guard.current(a)).toBe(false);
    expect(guard.current(b)).toBe(true);
    const c = guard.begin();
    expect(guard.current(b)).toBe(false);
    expect(guard.current(c)).toBe(true);
  });
  it("编辑后撤销也丢弃旧结果，独立弹窗互不干扰", () => {
    const a = createPrefillGuard(),
      b = createPrefillGuard();
    const ticket = a.begin(),
      other = b.begin();
    a.invalidate();
    a.invalidate();
    expect(a.current(ticket)).toBe(false);
    expect(b.current(other)).toBe(true);
  });
});
