import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type { AuditLogItem } from "@/lib/types";
import { AuditDetails } from "./audit-details";

vi.mock("@/lib/i18n", () => ({
  useT: () => (key: string, fallback?: string) => {
    if (key === "audit.routing.fallback") return "switch {endpoint}";
    if (key === "audit.routing.endpoint") return "endpoint {seq}";
    return fallback ?? key;
  },
}));

function makeLog(overrides: Partial<AuditLogItem> = {}): AuditLogItem {
  return {
    id: 1,
    createdAt: "2026-12-12T00:00:00Z",
    modelId: "gpt-5",
    upstreamProtocol: "openai-response",
    apiProtocol: "openai-response",
    endpoint: "ep-b",
    inputTokens: 3_000,
    outputTokens: 500,
    cacheCreationInputTokens: 0,
    cacheReadInputTokens: 0,
    firstTokenLatencyMs: 120,
    streamDurationMs: 0,
    userAgent: "test",
    upstreamStatusCode: 200,
    errorMessage: "",
    isError: false,
    traceId: "trace-1",
    apiKeyName: "key",
    userName: "user",
    userEmail: "user@example.com",
    pricingCurrency: "USD",
    ...overrides,
  };
}

function render(log: AuditLogItem) {
  return renderToStaticMarkup(<AuditDetails log={log} />);
}

describe("AuditDetails", () => {
  it("展示缓存写入分档并保留时长说明", () => {
    const html = render(
      makeLog({ cacheCreationInputTokens: 7_000, cacheCreation12hInputTokens: 4_000 }),
    );
    expect(html).toContain("audit.cache_30m");
    expect(html).toContain("audit.cache_12h");
    expect(html).toContain("3,000");
    expect(html).toContain("4,000");
  });

  it("管理员视图展示端点名、重试、切换、终局与省略数", () => {
    const html = render(
      makeLog({
        routing: {
          events: [
            {
              endpoint: "ep-a",
              endpointSeq: 1,
              action: "retry",
              reason: "http_error",
              statusCode: 502,
              durationMs: 120,
              backoffMs: 200,
            },
            {
              endpoint: "ep-a",
              endpointSeq: 1,
              nextEndpoint: "ep-b-very-long-endpoint-name-for-overflow",
              nextEndpointSeq: 2,
              action: "fallback",
              reason: "connection_error",
              durationMs: 460,
            },
          ],
          omitted: 3,
        },
      }),
    );
    expect(html).toContain("ep-a");
    expect(html).toContain("ep-b-very-long-endpoint-name-for-overflow");
    expect(html).toContain("audit.routing.retry");
    expect(html).toContain("switch ep-b-very-long-endpoint-name-for-overflow");
    expect(html).toContain("audit.routing.request_time");
    expect(html).toContain("audit.routing.endpoint_time");
    expect(html).toContain("audit.routing.backoff");
    expect(html).toContain("audit.routing.omitted");
    expect(html).toContain("audit.routing.final");
  });

  it("普通用户视图只用稳定序号，旧记录匿名", () => {
    const html = render(
      makeLog({
        routing: {
          events: [
            {
              endpointSeq: 1,
              nextEndpointSeq: 2,
              action: "fallback",
              reason: "http_error",
              statusCode: 503,
              durationMs: 460,
            },
            { action: "retry", reason: "other", durationMs: 10 },
          ],
        },
      }),
    );
    expect(html).toContain("audit.routing.endpoint");
    expect(html).toContain("audit.routing.anonymous");
    expect(html).not.toContain("ep-a");
  });

  it("无路由与缓存明细时不渲染弹窗内容", () => {
    expect(render(makeLog())).toBe("");
  });
});

describe("AuditDetails 缓存费用", () => {
  it("展示净节省与可信度", () => {
    const html = render(
      makeLog({
        inputTokens: 3_000,
        cacheReadInputTokens: 6_000,
        cacheCreationInputTokens: 1_000,
        cost: 0.0097,
        inputCost: 0.006,
        cacheCreationCost: 0.0025,
        cacheReadCost: 0.0012,
        outputCost: 0.1,
        uncachedInputCost: 0.02,
        cacheWriteLongCost: 0,
        cacheCostStatus: "comparable",
      }),
    );
    expect(html).toContain("audit.cache_usage");
    expect(html).toContain("audit.cost_title");
    expect(html).toContain("audit.cost_status.comparable");
    expect(html).toContain("audit.cost.uncached");
    expect(html).toContain("audit.cost.net_savings");
    expect(html).toContain("+$0.0103");
  });

  it("负净节省使用负号与警示色", () => {
    const html = render(
      makeLog({
        cacheCreationInputTokens: 1_000,
        cost: 0.005,
        inputCost: 0,
        cacheCreationCost: 0.005,
        cacheReadCost: 0,
        outputCost: 0,
        uncachedInputCost: 0.002,
        cacheWriteLongCost: 0.005,
        cacheCostStatus: "reference",
      }),
    );
    expect(html).toContain("audit.cost_status.reference");
    expect(html).toContain("text-destructive");
    expect(html).toContain("$-0.003");
  });

  it("仅有缓存读取、无路由也能打开", () => {
    const html = render(makeLog({ cacheReadInputTokens: 800 }));
    expect(html).toContain("audit.cache_usage");
    expect(html).toContain("800");
    expect(html).not.toContain("audit.routing");
  });
});
