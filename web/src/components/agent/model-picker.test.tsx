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
