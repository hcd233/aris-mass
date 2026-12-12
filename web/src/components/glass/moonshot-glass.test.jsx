import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { parse } from "next/dist/compiled/node-html-parser";
import { describe, expect, it, vi } from "vitest";
import { I18nProvider } from "@/lib/i18n";
import { ThemeProvider } from "@/lib/theme";
import { GITHUB_REPO_URL, portalPrimaryCta } from "@/lib/portal";
import { PortalHeader, PortalHero } from "@/components/portal/portal-hero";
import { PortalCta } from "@/components/portal/portal-closing";
import { CapsuleSwitch } from "@/components/capsule-switch";
import { TooltipProvider } from "@/components/ui/tooltip";

vi.mock("@/components/provider-icon", () => ({ ProviderIcon: () => null }));
const useGlass = vi.hoisted(() => vi.fn());
vi.mock("./use-moonshot-glass", () => ({ useMoonshotGlass: useGlass }));

const glass = {
  GlassLens: ({ value }) => <canvas data-lens={value} />,
  GlassLayer: ({ material, swell = true }) => (
    <canvas data-material={material} data-swell={String(swell)} />
  ),
};

function render(content) {
  return parse(
    renderToStaticMarkup(
      <I18nProvider>
        <ThemeProvider>{content}</ThemeProvider>
      </I18nProvider>,
    ),
  );
}

describe("门户玻璃增强", () => {
  it.each([false, true])("仅增强悬浮导航和两处主链接，登录态 %s", (hasUser) => {
    useGlass.mockReturnValue(glass);
    const cta = portalPrimaryCta({ isLoading: false, hasUser });
    const page = render(
      <>
        <PortalHeader cta={cta} />
        <PortalHero cta={cta} />
        <PortalCta cta={cta} />
      </>,
    );
    expect(page.querySelectorAll("[data-glass-host]")).toHaveLength(3);
    expect(
      page.querySelector(
        'header nav[data-glass-host] > canvas[data-material="clear"][data-swell="false"]',
      ),
    ).toBeTruthy();
    const links = page.querySelectorAll("section a[data-glass-host]");
    expect(links).toHaveLength(2);
    for (const link of links) {
      expect(link.getAttribute("href")).toBe(cta.href.slice(0, -1));
      expect(link.getAttribute("data-variant")).toBe("default");
      expect(link.childNodes[0].getAttribute("data-material")).toBe("tinted");
      expect(link.querySelector('[data-slot="locale-stable"]')).toBeTruthy();
    }
    expect(
      page.querySelectorAll(`section a[href="${GITHUB_REPO_URL}"][rel="noopener noreferrer"]`),
    ).toHaveLength(2);
  });

  it("初次加载或降级时直接输出原有链接", () => {
    useGlass.mockReturnValue(null);
    const cta = portalPrimaryCta({ isLoading: true, hasUser: false });
    const page = render(
      <>
        <PortalHeader cta={cta} />
        <PortalHero cta={cta} />
        <PortalCta cta={cta} />
      </>,
    );
    expect(page.querySelector("[data-glass-host],canvas")).toBeNull();
    expect(page.querySelectorAll(`section a[href="${cta.href.slice(0, -1)}"]`)).toHaveLength(2);
  });
});

describe("账户偏好单选组", () => {
  it.each([true, false])("透镜可用 %s 时只有一个滑块且保留焦点顺序", (enabled) => {
    useGlass.mockReturnValue(enabled ? glass : null);
    const options = ["en", "zh", "ja"].map((value) => ({ value, label: value, content: value }));
    const page = render(
      <TooltipProvider>
        <CapsuleSwitch label="语言" value="zh" options={options} onChange={() => {}} />
      </TooltipProvider>,
    );
    const group = page.querySelector('[role="radiogroup"][aria-label="语言"]');
    const radios = group.querySelectorAll('[role="radio"]');
    expect(radios.map((el) => el.getAttribute("tabindex"))).toEqual(["-1", "0", "-1"]);
    expect(radios.map((el) => el.getAttribute("aria-checked"))).toEqual(["false", "true", "false"]);
    expect(group.querySelectorAll(".capsule-thumb")).toHaveLength(enabled ? 0 : 1);
    expect(group.querySelectorAll("[data-glass-highlight]")).toHaveLength(enabled ? 1 : 0);
    if (enabled) {
      expect(group.querySelector('canvas[data-lens="zh"]')).toBeTruthy();
      expect(radios[1].querySelector("[data-glass-highlight]")).toBeTruthy();
    }
  });
});
