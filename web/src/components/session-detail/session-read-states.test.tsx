import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "@/lib/api-client";
import { I18nProvider } from "@/lib/i18n";
import type { MessageItem } from "@/lib/types";
import { MessageScrollerProvider } from "@/components/ui/message-scroller";
import { SessionTranscript } from "./session-transcript";
import { classifyMetadataFailure } from "./session-metadata-load";
import { SessionMetadataFailure } from "./session-detail-client";

vi.mock("@/components/provider-icon", () => ({ ProviderIcon: () => null }));

const previous: MessageItem = {
  id: 1,
  createdAt: "",
  modelId: "",
  message: { role: "user", content: "Already loaded message" },
};

function transcript(
  messages: MessageItem[],
  hasMore: boolean,
  { failed = false, lastPageEmpty = false, loading = false } = {},
) {
  return renderToStaticMarkup(
    <I18nProvider>
      <MessageScrollerProvider>
        <SessionTranscript
          messages={messages}
          hasMore={hasMore}
          failed={failed}
          lastPageEmpty={lastPageEmpty}
          loading={loading}
          onLoadMore={() => {}}
          sentinelRef={null}
          emptyText="Empty conversation"
          endText="Conversation complete"
        />
      </MessageScrollerProvider>
    </I18nProvider>,
  );
}

describe("transcript loading and recovery", () => {
  it("does not announce an empty conversation before the first page resolves", () => {
    const html = transcript([], true);
    expect(html).not.toContain("Empty conversation");
    expect(html).toContain('role="status"');
    expect(html).toContain('data-slot="skeleton"');
    expect(transcript([], false, { lastPageEmpty: true })).toContain("Empty conversation");
  });

  it.each([{ items: [] }, { items: [previous] }])(
    "offers one manual next page after an empty page with more IDs",
    ({ items }) => {
      const html = transcript(items, true, { lastPageEmpty: true });
      expect(html).toContain("Show more");
      expect(html).toContain("<button");
      expect(html).not.toContain('data-slot="skeleton"');
      expect(html).not.toContain("Empty conversation");
      if (items.length) expect(html).toContain("Already loaded message");
      expect(transcript(items, true, { lastPageEmpty: true, loading: true })).toMatch(
        /<button[^>]+ disabled/,
      );
    },
  );

  it.each([{ items: [] }, { items: [previous] }])(
    "offers retry without replacing previously loaded messages",
    ({ items }) => {
      const html = transcript(items, true, { failed: true });
      expect(html).toContain('role="alert"');
      expect(html).toContain("Retry");
      expect(html).not.toContain("Empty conversation");
      expect(html).not.toContain("Conversation complete");
      if (items.length) expect(html).toContain("Already loaded message");
    },
  );

  it("keeps the caller's end marker for completed non-empty conversations", () => {
    expect(transcript([previous], false)).toContain("Conversation complete");
  });
});

const apiFailure = (status: number, code: number) =>
  new ApiError(status, JSON.stringify({ error: { code, message: "server message" } }));

describe("metadata failures", () => {
  it.each([
    [new ApiError(404, "Not Found"), "Session not found", false],
    [apiFailure(200, 10003), "Session not found", false],
    [apiFailure(200, 10002), "No Permission", false],
    [new ApiError(403, "Forbidden"), "No Permission", false],
    [apiFailure(404, 10002), "No Permission", false],
    [apiFailure(200, 10000), "Internal Error", true],
    [new TypeError("Failed to fetch"), "Network error", true],
  ] as const)(
    "renders the API failure without mislabeling or offering a futile retry: %s",
    (error, text, retry) => {
      const html = renderToStaticMarkup(
        <I18nProvider>
          <SessionMetadataFailure
            result={classifyMetadataFailure(error, true)}
            onRetry={() => {}}
            onBack={() => {}}
          />
        </I18nProvider>,
      );
      expect(html).toContain(text);
      expect(html.includes("Retry")).toBe(retry);
    },
  );
});
