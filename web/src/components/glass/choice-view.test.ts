import { expect, it } from "vitest";
import { cancelsClick } from "./choice-view";

it.each([
  [null, true, false],
  [null, false, false],
  [0.7, false, false],
  [0.2, true, false],
  [0.7, true, true],
  [0.2, false, true],
])("位置 %s、当前选中 %s 时拖动取消点击为 %s", (position, checked, cancelled) => {
  expect(cancelsClick(position, checked)).toBe(cancelled);
});
