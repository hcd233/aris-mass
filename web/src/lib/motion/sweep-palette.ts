export type SweepTheme = "anthropic" | "moonshot";

// 从波尾到波前：深、亮、浅、淡，与偏好切换共用同一套主题调色板。
export const SWEEP_PALETTE: Record<SweepTheme, readonly [string, string, string, string]> = {
  anthropic: ["#8b7355", "#b5543a", "#d97757", "#faf8f5"],
  moonshot: ["#595959", "#6e7b8c", "#a8bdd8", "#ffeed9"],
};

export function sweepColorsForTheme(theme?: string): readonly string[] {
  return theme === "moonshot" ? SWEEP_PALETTE.moonshot : SWEEP_PALETTE.anthropic;
}
