import { expect, it } from "vitest";
import { SWEEP_PALETTE, sweepColorsForTheme } from "./sweep-palette";

it("按主题返回偏好切换同一套 Sweep 调色板", () => {
  expect(SWEEP_PALETTE.anthropic).toEqual(["#8b7355", "#b5543a", "#d97757", "#faf8f5"]);
  expect(SWEEP_PALETTE.moonshot).toEqual(["#595959", "#6e7b8c", "#a8bdd8", "#ffeed9"]);
  expect(sweepColorsForTheme("moonshot")).toEqual(SWEEP_PALETTE.moonshot);
  expect(sweepColorsForTheme("unknown")).toEqual(SWEEP_PALETTE.anthropic);
});
