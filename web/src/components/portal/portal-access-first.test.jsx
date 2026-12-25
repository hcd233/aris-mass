import { readFileSync } from "node:fs";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { parse } from "next/dist/compiled/node-html-parser";
import postcss from "postcss";
import { describe, expect, it, vi } from "vitest";
import LoginPage from "@/app/login/page";
import { AuthProvider } from "@/lib/auth-context";
import { I18nProvider } from "@/lib/i18n";
import { ThemeProvider } from "@/lib/theme";
import { FEATURE_ART } from "./feature-art";
import { PortalGetStarted } from "./portal-get-started";
import { PortalHeader, PortalHero } from "./portal-hero";
import { Reveal } from "./reveal";

vi.mock("@/components/provider-icon", () => ({ ProviderIcon: () => null }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: () => {}, replace: () => {}, prefetch: () => {} }),
}));

function render(children, theme = "anthropic", tier = "immersive") {
  return parse(
    renderToStaticMarkup(
      <html data-theme={theme} data-motion-tier={tier}>
        <body>
          <I18nProvider>
            <ThemeProvider>
              <AuthProvider>{children}</AuthProvider>
            </ThemeProvider>
          </I18nProvider>
        </body>
      </html>,
    ),
  );
}

function stylesheet(name) {
  return postcss.parse(readFileSync(new URL(`../../styles/${name}.css`, import.meta.url), "utf8"));
}

describe("portal access", () => {
  it("keeps the hero's sign-in link primary and the header link secondary", () => {
    const cta = { href: "/login", labelKey: "portal.cta.login" };
    const page = render(
      <>
        <PortalHeader cta={cta} />
        <PortalHero cta={cta} />
      </>,
    );
    expect(page.querySelector('header a[href="/login"]').getAttribute("data-variant")).not.toBe(
      "default",
    );
    expect(page.querySelector('section a[href="/login"]').getAttribute("data-variant")).toBe(
      "default",
    );
    expect(page.querySelector('.portal-rise a[href="/login"]')).toBeNull();
  });

  it("reports all seven export targets in the feature card", () => {
    const ExportArt = FEATURE_ART.export_cli;
    expect(render(<ExportArt />).text).toContain("Configs written for 7 clients");
  });

  it("opens step one and keeps other step controls legible", () => {
    const page = render(<PortalGetStarted />);
    const buttons = page.querySelectorAll('button[aria-controls~="portal-step-window"]');
    expect(buttons.map((b) => b.getAttribute("aria-expanded"))).toEqual([
      "true",
      "false",
      "false",
      "false",
    ]);
    expect(buttons.slice(1).flatMap((b) => b.getAttribute("class").split(" "))).not.toContainEqual(
      expect.stringMatching(/^opacity-/),
    );
    for (const [i, button] of buttons.entries()) {
      const [id] = button.getAttribute("aria-controls").split(" ");
      const panel = button.parentNode.querySelector(`#${id}`);
      expect(panel.hasAttribute("inert")).toBe(i !== 0);
      expect(button.getAttribute("aria-disabled") === "true").toBe(i === 0);
    }
  });

  it("does not show a countdown for a manual step", () => {
    const page = render(<PortalGetStarted />);
    expect(page.querySelector("ol .portal-step-bar") === null).toBe(true);
  });

  it.each([
    ["immersive", "", false],
    ["lite", "pending", true],
    ["immersive", "visible", false],
    ["still", "pending", false],
  ])("tier %s, reveal %s: offscreen hiding is %s", (tier, state, hidden) => {
    const page = render(
      <div className="portal-root">
        <Reveal>
          <h2>Read this</h2>
        </Reveal>
      </div>,
      "anthropic",
      tier,
    );
    const section = page.querySelector("h2").parentNode;
    if (state) section.setAttribute("data-reveal", state);
    const hidingSelectors = [];
    stylesheet("portal").walkDecls("opacity", (decl) => {
      if (decl.value === "0" && decl.parent.selector.includes("data-reveal")) {
        // A server-rendered document has no focused element.
        const initialSelector = decl.parent.selector.replaceAll(":not(:focus-within)", "");
        if (page.querySelectorAll(initialSelector).includes(section))
          hidingSelectors.push(initialSelector);
      }
    });
    expect(hidingSelectors.length > 0).toBe(hidden);
  });
});

describe.each(["anthropic", "moonshot"])("first frame in %s", (theme) => {
  it("keeps sign-in controls, their ancestors and the form heading out of the entrance sequence", () => {
    const page = render(<LoginPage />, theme);
    const controls = page.querySelectorAll("button[aria-busy]");
    expect(controls).toHaveLength(2);
    const visible = new Set();
    for (const target of [...controls, page.querySelector("h2")]) {
      for (let node = target; node; node = node.parentNode) visible.add(node);
    }
    stylesheet("motion-signature").walkDecls("animation", (decl) => {
      const selector = decl.parent.selector;
      if (!selector.includes(".login-stage")) return;
      expect
        .soft(
          page.querySelectorAll(selector).some((node) => visible.has(node)),
          selector,
        )
        .toBe(false);
    });
  });
});
