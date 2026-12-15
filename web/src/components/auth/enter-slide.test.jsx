import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import { ThemeProvider } from "@/lib/theme";
import { EnterSlide } from "./enter-slide";

function render(child) {
  return renderToStaticMarkup(
    <html data-theme="anthropic" data-motion-tier="immersive">
      <body>
        <ThemeProvider>{child}</ThemeProvider>
      </body>
    </html>,
  );
}

it("SSR/无玻璃时渲染带 slider 语义的普通滑块", () => {
  const html = render(
    <EnterSlide
      instruction="Slide to enter console"
      pendingLabel="Entering"
      errorLabel="Retry"
      onConfirm={() => {}}
    />,
  );
  expect(html).toContain('role="slider"');
  expect(html).toContain('aria-label="Slide to enter console"');
  expect(html).toContain("Slide to enter console");
});
