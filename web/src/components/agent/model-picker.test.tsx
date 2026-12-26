import { renderToStaticMarkup } from "react-dom/server";
import { expect, it, vi } from "vitest";
import { TooltipProvider } from "@/components/ui/tooltip";
import { I18nProvider } from "@/lib/i18n";
import { ThemeProvider } from "@/lib/theme";
import { AgentComposer } from "./composer";
import { createAgentSession, type AgentSessionView } from "./use-agent-session";

vi.mock("@/components/provider-icon", () => ({ ProviderIcon: () => null }));

// 静态渲染不挂载浮层门户，直接核对真实控件树。
vi.mock("@/components/ui/popover", async (original) => ({
  ...(await original<typeof import("@/components/ui/popover")>()),
  PopoverContent: ({ children }: { children: React.ReactNode }) => children,
}));

function composer(changes: Partial<AgentSessionView>) {
  const view = {
    ...createAgentSession(1).getSnapshot(),
    selection: {
      machineId: "m",
      harness: "pi" as const,
      workspaceId: "w",
      sessionId: "s",
      taskId: null,
    },
    ...changes,
  };
  return renderToStaticMarkup(
    <I18nProvider>
      <ThemeProvider>
        <TooltipProvider>
          <AgentComposer view={view} />
        </TooltipProvider>
      </ThemeProvider>
    </I18nProvider>,
  );
}

it("归档行已消失时核对入口仍显示原任务及其独立的 Trace ID", () => {
  const currentTrace = "11111111-1111-4111-8111-111111111111";
  const archiveTrace = "22222222-2222-4222-8222-222222222222";
  const html = composer({
    status: "error",
    requestTraceId: currentTrace,
    catalogStatus: "ready",
    catalog: { catalogId: "v", workspaces: [], sessions: [] },
    rowIssues: new Map([
      [
        "missing",
        {
          machineId: "m",
          harness: "pi",
          reason: "inspect",
          traceId: archiveTrace,
          archive: {
            workspaceId: "other",
            sessionId: "missing-session",
            taskId: "original-task",
            acknowledge: vi.fn(),
          },
        },
      ],
    ]),
  });
  const notices = html.split('<div role="status"');
  const archive = notices.find((notice) => notice.includes("missing-session"));
  expect(html).toContain(`>${currentTrace}<`);
  expect(archive).toContain("original-task");
  expect(archive).toMatch(/<button[^>]*aria-label="I checked the device[^"<>]*original-task"/);
  expect(archive).toContain(`>${archiveTrace}<`);
  expect(archive).not.toContain(currentTrace);
});

it("已选模型与真实档位在目录和发送键之间；离线保留选择但不可操作", () => {
  const html = composer({
    status: "offline",
    catalog: {
      catalogId: "c",
      sessions: [],
      workspaces: [{ workspaceId: "w", path: "/repo", available: true }],
      modelSelection: true,
      models: [{ key: "a", name: "Requested A", efforts: ["low", "xhigh"] }],
    },
    modelChoice: { modelKey: "a", effort: "xhigh" },
  });
  expect(html).toMatch(
    /\/repo.*<button[^>]*data-level="model"[^>]*>.*Requested A.*xhigh.*aria-label="Send"/s,
  );
  expect(html.match(/<button[^>]*data-level="model"[^>]*>/)?.[0]).toContain("disabled");
});

it("新会话直接列出模型，默认勾选跟随本机；旧会话缺少模型时不代选", () => {
  const catalog = {
    catalogId: "c",
    sessions: [],
    workspaces: [],
    modelSelection: true,
    models: [{ key: "a", name: "Model A", efforts: ["low", "high"] }],
  };
  const html = composer({
    catalog,
    selection: { machineId: "m", harness: "pi", workspaceId: "w", sessionId: null, taskId: null },
  });
  expect(html).toMatch(/aria-current="true"[^>]*>[^<]*<span[^>]*>Follow device<\/span>/);
  expect(html).toContain("Model A");
  expect(html).not.toContain('type="range"');
  expect(composer({ catalog, modelIssue: "missing_model" })).not.toContain('aria-current="true"');
});

it("Pi 非推理模型不显示固定 off 或滑杆，可调模型仍有滑杆", () => {
  const panel = (efforts: string[]) =>
    composer({
      catalog: {
        catalogId: "c",
        sessions: [],
        workspaces: [],
        modelSelection: true,
        models: [{ key: "plain", name: "Plain", efforts }],
      },
      modelChoice: { modelKey: "plain" },
    });
  expect(panel(["low", "high"])).toContain('type="range"');
  expect(panel([])).not.toMatch(/type="range"|· off/);
});

it("旧设备不开放选模", () => {
  expect(composer({ catalog: { catalogId: "c", sessions: [], workspaces: [] } })).not.toContain(
    'data-level="model"',
  );
});
