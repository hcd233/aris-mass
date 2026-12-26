import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { I18nProvider } from "@/lib/i18n";
import { useInfiniteList } from "@/hooks/use-infinite-list";
import { TooltipProvider } from "@/components/ui/tooltip";
import { SessionHistoryList } from "./session-history-list";
import { ToolsRail } from "./tools-rail";

vi.mock("@/hooks/use-infinite-list");
const traceId = "22222222-2222-4222-9222-222222222222";
const item = {
  id: 1,
  summary: "Loaded",
  updatedAt: "2026-12-26T00:00:00Z",
  messageCount: 1,
  tool: { name: "Loaded" },
};

describe.each(["history", "tools"])("%s 列表", (kind) => {
  function render(items: (typeof item)[], failed: boolean, hasMore: boolean) {
    vi.mocked(useInfiniteList).mockReturnValue({
      items,
      loading: false,
      failed,
      hasMore,
      total: items.length,
      traceId: failed ? traceId : undefined,
      lastPageEmpty: false,
      loadMore: vi.fn(),
      reset: vi.fn(),
    });
    return renderToStaticMarkup(
      <I18nProvider>
        <TooltipProvider>
          {kind === "history" ? (
            <SessionHistoryList activeSessionId={1} onSelect={vi.fn()} />
          ) : (
            <ToolsRail enabled fetchPage={vi.fn()} />
          )}
        </TooltipProvider>
      </I18nProvider>,
    );
  }
  it.each([false, true])("失败有重试和编号，已加载项保留 %s", (loaded) => {
    const html = render(loaded ? [item] : [], true, true);
    expect(html).toContain("Retry");
    expect(html).toContain(traceId);
    expect(html).not.toContain('data-slot="skeleton"');
    expect(html).not.toContain("No history found");
    if (loaded) expect(html).toContain("Loaded");
  });
  it("仅在确认空页后显示空态", () => {
    expect(render([], false, true)).not.toContain("No history found");
    const empty = render([], false, false);
    expect(empty).not.toContain("Retry");
    expect(empty).toContain(kind === "history" ? "No history found" : "No tools");
  });
});
