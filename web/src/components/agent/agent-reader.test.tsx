import type { ComponentProps } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { I18nProvider } from "@/lib/i18n";
import { ThemeProvider } from "@/lib/theme";
import type { AgentEvent, AgentPart } from "@/lib/types";
import { AgentReader } from "./agent-reader";
import { applyEvent, createTranscript } from "./transcript";
import { createAgentSession } from "./use-agent-session";

vi.mock("@/components/provider-icon", () => ({ ProviderIcon: () => null }));
// SSR 不操作键盘，保留折叠面板的 DOM 以检查真实输入输出和转义。
vi.mock("@/components/ui/collapsible", async (original) => {
  const ui = await original<typeof import("@/components/ui/collapsible")>();
  return {
    ...ui,
    CollapsibleContent: (props: ComponentProps<typeof ui.CollapsibleContent>) => (
      <ui.CollapsibleContent {...props} keepMounted />
    ),
  };
});

const selection = {
  machineId: "m",
  harness: "pi",
  workspaceId: "w",
  sessionId: "s",
  taskId: "r",
} as const;
const tool = { type: "tool", id: "p", callId: "c", name: "read_file", phase: "finished" } as const;
function reader(parts: AgentPart[], done = true) {
  const { taskId, sessionId } = selection;
  const initial = createTranscript({ ...selection, action: "send", modelKey: "B", text: "Q" });
  const events: AgentEvent[] = [
    { taskId, seq: 1, type: "user", messageId: "u", text: "Q", createdAt: "2026-12-24T00:00:00Z" },
    ...parts.map(
      (part, i) => ({ taskId, seq: i + 2, type: "part", op: "put", part, messageId: "a" }) as const,
    ),
  ];
  if (done)
    events.push({
      taskId,
      seq: events.length + 1,
      type: "done",
      sessionId,
      routedModel: "Actual C",
    });
  const view = {
    ...createAgentSession(1).getSnapshot(),
    selection,
    status: done ? ("idle" as const) : ("following" as const),
    catalog: {
      catalogId: "v",
      workspaces: [],
      sessions: [],
      models: [{ key: "B", name: "Requested B", efforts: [] }],
    },
    transcript: events.reduce(applyEvent, initial),
  };
  return renderToStaticMarkup(
    <I18nProvider>
      <ThemeProvider>
        <AgentReader view={view} />
      </ThemeProvider>
    </I18nProvider>,
  );
}

it("只给当前失败的请求或目录展示编号，不关联原生任务失败", () => {
  const a = "11111111-1111-4111-8111-111111111111";
  const b = "22222222-2222-4222-9222-222222222222";
  const view = {
    ...createAgentSession(1).getSnapshot(),
    selection,
    requestTraceId: a,
    catalogTraceId: b,
  };
  const html = (props: Partial<typeof view>) =>
    renderToStaticMarkup(
      <I18nProvider>
        <ThemeProvider>
          <AgentReader view={{ ...view, ...props }} />
        </ThemeProvider>
      </I18nProvider>,
    );
  expect(html({ status: "error" })).toContain(a);
  expect(html({ status: "idle", catalogStatus: "error" })).toContain(b);
  const native = html({ status: "idle", reason: "native_error" });
  expect(native).not.toContain(a);
  expect(native).not.toContain(b);
});

describe("agent reader", () => {
  it("原序渲染 Markdown、默认折叠的思考摘要和工具，不执行工具 HTML", () => {
    const html = reader([
      { type: "text", id: "1", text: "**intro**" },
      { ...tool, input: "<script>alert(1)</script>", output: "<img src=x onerror=alert(1)>" },
      { type: "reasoning", id: "2", text: "why", summary: true, truncated: true },
      { ...tool, id: "3", callId: "other", phase: "failed", input: '{"a":1}', output: "" },
      { type: "text", id: "4", text: "**tail**" },
    ]);
    expect(html).toMatch(
      /<strong[^>]*>intro<\/strong>.*read_file.*Completed.*Reasoning summary.*Truncated.*read_file.*Failed.*<strong[^>]*>tail<\/strong>/s,
    );
    expect(html.match(/aria-expanded="false"/g)?.length).toBeGreaterThanOrEqual(3);
    expect(html).toContain("&lt;script&gt;alert(1)&lt;/script&gt;");
    expect(html).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(html).not.toMatch(/<script>|<img src=x/);
    expect(html).toContain("&quot;a&quot;: 1");
    expect(html).toContain("Empty output");
    expect(html).toContain("Requested B");
    expect(html).toContain("Actual C");
  });

  it("工具输入输出保留超范围数值、重复键和原始转义", () => {
    const html = reader([
      {
        ...tool,
        input: '{"id":9007199254740993}',
        output: '{"n":1e400,"k":-0,"k":"\\u0041"}',
      },
    ]);
    expect(html).toContain("9007199254740993");
    expect(html).toContain("1e400");
    expect(html).toContain("-0,");
    expect(html).toContain("\\u0041");
  });

  it("纯工具区分未返回、未提供、空、已省略和截断，不伪造工具结果", () => {
    const active = reader([{ ...tool, phase: "started", input: "" }], false);
    expect(active).toContain("Running");
    expect(active).toContain("Empty input");
    expect(active).toContain("Awaiting output");
    const stopped = reader([{ ...tool, phase: "started" }]);
    expect(stopped).toContain("Interrupted");
    expect(stopped).toContain("Not provided");
    expect(stopped).not.toContain("Awaiting output");
    const hidden = reader([{ ...tool, input: "kept", redacted: true, truncated: true }]);
    expect(hidden).toContain("Redacted");
    expect(hidden).toContain("Truncated");
    expect(hidden).toContain("Omitted");
    expect(hidden).not.toContain("Empty output");
  });
});
