import { renderToStaticMarkup } from "react-dom/server";
import { expect, it, vi } from "vitest";
import { RequestTrace } from "./request-trace";

vi.mock("@/lib/i18n", () => ({ useT: () => (key: string) => key }));
vi.mock("@/components/ui/copy-button", () => ({
  CopyButton: ({ value, ariaLabel }: { value: string; ariaLabel: string }) => (
    <button aria-label={ariaLabel} data-copy={value} />
  ),
}));

it("复制内容只有完整 UUID，缺失或污染不占位", () => {
  const id = "11111111-1111-4111-8111-111111111111";
  const render = (traceId?: string) => renderToStaticMarkup(<RequestTrace traceId={traceId} />);
  expect(render(id)).toContain(`data-copy="${id}"`);
  expect(render(id)).toContain("error.copy_trace_id");
  expect(render(id)).toContain(`>${id}<`);
  expect(render()).toBe("");
  expect(render(id + ",secret")).toBe("");
});
