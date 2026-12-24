import { createElement, type ContextType } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, it, vi } from "vitest";
import { AuthContext } from "@/lib/auth-context";
import { I18nProvider } from "@/lib/i18n";
import { ThemeProvider } from "@/lib/theme";
import UpstreamPage from "../page";

vi.mock("next/navigation", () => ({ useRouter: () => ({ replace: vi.fn() }) }));
vi.mock("@/components/provider-icon", () => ({ ProviderIcon: () => null }));

it("offers Aris CLI installation on the upstream page", () => {
  const auth: ContextType<typeof AuthContext> = {
    user: { id: 1, permission: "user" },
    accessToken: "test-access-token",
    sessionVersion: 1,
    isLoading: false,
    async login() {
      return null;
    },
    async handleCallback() {
      return true;
    },
    async retryUser() {
      return true;
    },
    logout() {},
    applyProfileName() {},
    isAdmin: () => false,
    isUser: () => true,
    isDemo: () => false,
    demoModules: null,
    isModuleOpen: () => false,
  };
  const html = renderToStaticMarkup(
    createElement(
      I18nProvider,
      null,
      createElement(
        ThemeProvider,
        null,
        createElement(AuthContext.Provider, { value: auth }, createElement(UpstreamPage)),
      ),
    ),
  );
  const buttons = html.match(/<button\b[^>]*>[\s\S]*?<\/button>/g) ?? [];
  expect(buttons.some((button) => button.includes(">Install Aris CLI<"))).toBe(true);
});
