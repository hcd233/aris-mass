import { existsSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

/**
 * 守护首屏体积：`@lobehub/icons` 包入口的命名导出是复合组件（Mono + Avatar /
 * Combine / Text），会把 antd-style 等整套变体打进门户、登录、会话等页面。
 * ProviderIcon 只允许按品牌深路径引入 Mono 组件。
 */
const source = readFileSync(new URL("./provider-icon.tsx", import.meta.url), "utf8");
const iconsRoot = fileURLToPath(new URL("../../node_modules/@lobehub/icons/es/", import.meta.url));

describe("ProviderIcon imports", () => {
  it("never imports the @lobehub/icons barrel", () => {
    expect(source).not.toMatch(/from\s+["']@lobehub\/icons["']/);
  });

  it("imports only per-brand Mono components that exist", () => {
    const paths = [...source.matchAll(/from\s+["']@lobehub\/icons\/([^"']+)["']/g)].map(
      (m) => m[1],
    );
    expect(paths.length).toBeGreaterThan(0);
    for (const p of paths) {
      expect(p).toMatch(/^es\/[A-Za-z0-9]+\/components\/Mono$/);
      expect(existsSync(`${iconsRoot}${p.slice("es/".length)}.js`)).toBe(true);
    }
  });
});
