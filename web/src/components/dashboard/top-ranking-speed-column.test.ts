import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

/**
 * 源码契约：Top 排行的 tok/s 列与缓存命中率列共用同一套展示逻辑。
 * 面板按容器宽度渐进显示列，两列阈值一旦分叉，就会出现「命中率可见、速度不可见」的错位。
 */
const LINES = readFileSync(
  fileURLToPath(new URL("./top-ranking-panel.tsx", import.meta.url)),
  "utf8",
).split("\n");

/** 表头：文案行向上最近的 `<TableHead`，返回其行号与渐进显示阈值 */
function headOf(key: string): { index: number; visibility: string } {
  const labelIndex = LINES.findIndex((line) => line.includes(`t("${key}")`));
  if (labelIndex === -1) throw new Error(`missing header ${key}`);
  for (let i = labelIndex; i >= 0; i -= 1) {
    if (!LINES[i].includes("<TableHead")) continue;
    return { index: i, visibility: LINES[i].match(/SHOW_FROM_\d+/)?.[0] ?? "" };
  }
  throw new Error(`missing <TableHead for ${key}`);
}

describe("Top 排行 tok/s 列", () => {
  it("紧跟缓存命中率列，并与之共用同一可见性阈值", () => {
    const cache = headOf("dashboard.col.cache");
    const speed = headOf("dashboard.col.speed");
    expect(cache.visibility).toMatch(/^SHOW_FROM_\d+$/);
    expect(speed.visibility).toBe(cache.visibility);
    const between = LINES.slice(cache.index + 1, speed.index);
    expect(between.some((line) => line.includes("<TableHead"))).toBe(false);
  });

  it("单元格按整数展示 outputTokensPerSecond", () => {
    expect(
      LINES.some((line) => line.includes("formatDecimal(item.outputTokensPerSecond, 0)")),
    ).toBe(true);
  });
});
