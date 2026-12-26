// 在静态导出上检查真实指针、WebGL 像素与 Base UI 生命周期。所有请求都在本地拦截。
const assert = require("node:assert/strict");
const path = require("node:path");
const { readFileSync } = require("node:fs");
const { gzipSync } = require("node:zlib");
const { test } = require("node:test");
const { chromium } = require("playwright");

const root = path.resolve(__dirname, "../../../web/out");
const origin = "http://localhost:3012";
const user = {
  id: 1,
  name: "Luna",
  email: "local@example.org",
  permission: "admin",
};
const now = "2026-12-11T12:34:00+08:00";
const emptyStats = {
  requests: 0,
  success: 0,
  failures: [],
  tokens: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
  cost: 0,
  pricedSuccess: 0,
  latency: {},
};
const pageInfo = { page: 1, pageSize: 20, total: 3, totalPages: 1 };
const session = {
  id: 44,
  title: "测试会话",
  sessionId: 44,
  createdAt: now,
  updatedAt: now,
  firstMessageAt: now,
  lastMessageAt: now,
};
const mock = {
  "user/current": { user },
  "user/list": {
    pageInfo,
    items: ["admin", "user", "pending"].map((permission, i) => ({
      ...user,
      id: i + 1,
      permission,
      createdAt: now,
    })),
  },
  "cron/list": {
    pageInfo,
    jobs: ["core", "functional", "functional"].map((type, i) => ({
      name: ["main", "testing", "backup"][i],
      type,
      enabled: i !== 1,
      spec: "0 8 * * *",
      updatedAt: now,
    })),
  },
  "session/list": { pageInfo, items: [session] },
  "session/metadata": { ...session, session, metadata: session },
  "session/message/list": { pageInfo, messages: [], items: [] },
  "session/question/list": { questions: [] },
  "dataset/preview": {
    totalSessions: 0,
    modelFacets: Object.fromEntries(
      Array.from({ length: 10 }, (_, i) => ["Model-" + i, 10 - i]),
    ),
  },
  "demo/login": { accessToken: "mock-demo", refreshToken: "demo-refresh" },
  "demo/config": { config: { loginEnabled: true, modules: [] } },
  "oauth2/login": {
    redirectURL: "/web/callback/?code=test-code&state=provider:github:test",
  },
  "oauth2/callback": {
    accessToken: "mock-access",
    refreshToken: "mock-refresh",
  },
  "audit/stats/dashboard/overview": {
    data: {
      currency: "USD",
      current: { summary: emptyStats, series: [] },
      previous: { summary: emptyStats, series: [] },
      uptime: [],
    },
  },
  "audit/stats/dashboard/model/series": { data: [] },
  "audit/stats/dashboard/endpoint/list": { data: [] },
  "audit/stats/dashboard/error/list": { data: [] },
  "audit/stats/dashboard/top/list": { data: { items: [], otherRequests: 0 } },
  "audit/stats/dashboard/heatmap": { data: [] },
};
async function open(
  t,
  browser,
  view,
  {
    touch = false,
    theme = "moonshot",
    reducedMotion,
    forcedColors,
    setup,
    authenticated = view !== "" && !/^(login|callback)\//.test(view),
    respond,
    waitUntil = "networkidle",
  } = {},
) {
  const page = await browser.newPage({
    locale: "zh-CN",
    viewport: touch
      ? { width: 375, height: 812 }
      : { width: 1360, height: 900 },
    isMobile: touch,
    hasTouch: touch,
    reducedMotion,
    forcedColors,
  });
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  t.after(async () => {
    await page.close();
    assert.deepEqual(errors, []);
  });
  page.setDefaultTimeout(8500);
  const writes = [];
  await page.context().route("**/*", async (route) => {
    const req = route.request(),
      url = new URL(req.url());
    if (url.origin !== origin) return route.abort();
    if (url.pathname.startsWith("/api/")) {
      const key = url.pathname.split("/v1/").pop();
      const response = await respond?.(key, req);
      if (response) return route.fulfill(response);
      if (req.method() !== "GET") {
        writes.push(key);
        await new Promise((resolve) => setTimeout(resolve, 500));
        if (key === "cron" || (key === "session/share" && writes.length === 1))
          return route.fulfill({
            status: 500,
            json: { code: 500, message: "模拟失败" },
          });
        if (key === "session/share")
          return route.fulfill({ json: { shareId: "test-share" } });
      }
      return route.fulfill({
        json: mock[key] ?? {
          items: [],
          data: [],
          config: { loginEnabled: true, modules: [] },
        },
      });
    }
    if (!url.pathname.startsWith("/web/")) return route.abort();
    const file =
      url.pathname.slice(5) + (url.pathname.endsWith("/") ? "index.html" : "");
    await route.fulfill({ path: path.join(root, file) });
  });
  await page.addInitScript(
    ({ theme, auth }) => {
      localStorage.setItem("theme", theme);
      if (auth) localStorage.setItem("access_token", "mock-local");
    },
    { theme, auth: authenticated },
  );
  if (setup) await page.addInitScript(setup);
  await page.goto(origin + "/web/" + view, { waitUntil });
  return { page, writes };
}

async function center(locator) {
  const box = await locator.boundingBox();
  return [box.x + box.width / 2, box.y + box.height / 2];
}
async function popup(page, trigger) {
  await trigger.click();
  const panel = page.locator("[data-glass-popup]");
  await panel.waitFor();
  await page.waitForFunction(() => {
    const list = document.querySelector("[data-glass-popup] [data-glass-list]");
    return (
      list &&
      getComputedStyle(list).opacity === "1" &&
      list.parentElement.querySelector("canvas").width > 0
    );
  });
  return panel;
}

// 相同 Webpack 静态导出下，HTML 引用的脚本逐文件去重压缩。给常规业务改动保留余量。
test("静态入口不再打包整套玻璃渲染器", () => {
  const limits = {
    "": 430,
    login: 410,
    callback: 400,
    dashboard: 585,
    sessions: 510,
    share: 555,
  };
  for (const [view, limit] of Object.entries(limits)) {
    const html = readFileSync(path.join(root, view, "index.html"), "utf8");
    const scripts = new Set(
      Array.from(
        html.matchAll(/<script[^>]*?src="\/web\/([^"]+?\.js)"/g),
        (m) => m[1],
      ),
    );
    assert.ok(scripts.size > 0, view + " 未找到入口脚本");
    let bytes = 0;
    for (const file of scripts)
      bytes += gzipSync(readFileSync(path.join(root, file))).length;
    assert.ok(
      bytes <= limit * 1024,
      "/" +
        view +
        " 入口 JS " +
        (bytes / 1024).toFixed(1) +
        " KiB 超过 " +
        limit +
        " KiB",
    );
  }
});

const callbackQuery = "?code=test-code&state=provider:github:test";
const callbackView = "callback/" + callbackQuery;

test("登录身份与恢复", async (t) => {
  const browser = await chromium.launch({
    channel: process.env.CHROME_CHANNEL || "chrome",
    ignoreDefaultArgs: ["--disable-back-forward-cache"],
    args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader"],
  });
  t.after(() => browser.close());

  for (const status of [200, 503]) {
    await t.test("旧会话资料晚到不覆盖新身份 " + status, async (t) => {
      const old = Promise.withResolvers();
      const { page: p } = await open(t, browser, callbackView, {
        authenticated: true,
        reducedMotion: "reduce",
        waitUntil: "load",
        async respond(key, req) {
          if (key !== "user/current") return;
          if (req.headers().authorization === "Bearer mock-local") {
            await old.promise;
            return { status, json: { user: { ...user, name: "旧管理员" } } };
          }
          return {
            json: {
              user: { ...user, id: 2, name: "新账号", permission: "user" },
            },
          };
        },
      });
      const panel = p.locator("[data-login-complete]");
      await panel.getByText("新账号").waitFor();
      const late = p.waitForResponse((r) => r.url().endsWith("/user/current"));
      old.resolve();
      await (await late).finished();
      await panel.getByRole("slider").press("End");
      await p.waitForURL("**/web/dashboard/");
      await p.locator("[data-slot=sidebar-footer]").waitFor({ timeout: 3000 });
      const footer = await p.locator("[data-slot=sidebar-footer]").innerText();
      assert.match(footer, /新账号/);
      assert.doesNotMatch(footer, /管理员/);
      assert.equal(
        await p.evaluate(() => localStorage.getItem("access_token")),
        "mock-access",
      );
    });
  }

  async function rotate(page, token) {
    await page.evaluate((token) => {
      localStorage.setItem("access_token", token);
      window.dispatchEvent(new StorageEvent("storage", { key: "access_token" }));
    }, token);
  }

  await t.test("换号复核暂停控制台和明文 Key 弹窗，确认新账号后销毁旧弹窗", async (t) => {
    const next = Promise.withResolvers();
    const { page } = await open(t, browser, "apikeys/", {
      theme: "anthropic",
      reducedMotion: "reduce",
      async respond(key, req) {
        if (key === "user/current" && req.headers().authorization === "Bearer second")
          return next.promise;
        if (key === "apikey/list")
          return { json: { keys: [], pageInfo: { ...pageInfo, total: 0 } } };
        if (key === "apikey" && req.method() === "POST")
          return { json: { key: { id: 1, name: "first", key: "local-first-secret" } } };
      },
    });
    await page.getByRole("button", { name: "创建密钥", exact: true }).first().click();
    await page.locator("#key-name").fill("first");
    await page.locator("#key-name").press("Enter");
    const secret = page.getByText("local-first-secret", { exact: true });
    await secret.waitFor();
    await rotate(page, "second");
    assert.equal(await secret.isVisible(), false);
    assert.equal(await page.locator("[data-slot=sidebar-wrapper]").isVisible(), false);
    next.resolve({ json: { user: { ...user, id: 2, name: "第二个账号" } } });
    await page.getByText("第二个账号", { exact: true }).first().waitFor();
    await secret.waitFor({ state: "detached" });
  });

  await t.test("跨标签续期遇到临时故障，原地重试保留未保存的资料", async (t) => {
    let attempts = 0;
    const { page } = await open(t, browser, "profile/", {
      reducedMotion: "reduce",
      async respond(key, req) {
        if (key === "user/current" && req.headers().authorization === "Bearer renewed") {
          if (++attempts === 1) return { status: 503, json: {} };
          return { json: { user } };
        }
      },
    });
    const name = page.locator("#profile-name");
    await name.fill("未保存的名字");
    await rotate(page, "renewed");
    const retry = page.getByRole("button", { name: "重试" });
    await retry.waitFor();
    assert.equal(await name.isVisible(), false);
    await retry.click();
    await name.waitFor();
    assert.equal(await name.inputValue(), "未保存的名字");
    assert.equal(attempts, 2);
  });

  await t.test("直接访问回调页仅在已有身份时跳转", async (t) => {
    const { page: guest } = await open(t, browser, "callback/", {
      reducedMotion: "reduce",
    });
    await guest.getByText("缺少授权码或状态参数").waitFor();
    const { page: member } = await open(t, browser, "callback/", {
      authenticated: true,
      reducedMotion: "reduce",
    });
    await member.waitForURL("**/web/dashboard/");
  });

  await t.test("sessionStorage 被禁用时仍可完成登录", async (t) => {
    const { page: p } = await open(t, browser, "login/", {
      setup: () =>
        Object.defineProperty(window, "sessionStorage", {
          get() {
            throw new DOMException("denied", "SecurityError");
          },
        }),
    });
    await p.getByRole("button", { name: /GitHub/ }).click();
    await p.locator("[data-login-complete]").waitFor();
    assert.equal(await p.locator("[data-login-handoff]").count(), 0);
  });

  for (const page of ["callback/", "login/"]) {
    for (const query of [
      "?error=access_denied&state=test",
      "?code=incomplete",
    ]) {
      await t.test(
        page + " 拒绝或残缺回调不得进入旧账号 " + query,
        async (t) => {
          const { page: p, writes } = await open(t, browser, page + query, {
            authenticated: true,
            reducedMotion: "reduce",
          });
          assert.equal(new URL(p.url()).pathname, "/web/" + page);
          assert.equal(await p.locator("[data-login-complete]").count(), 0);
          assert.ok(
            (await p
              .locator(page === "login/" ? "[role=alert]" : "h1")
              .count()) > 0,
          );
          assert.deepEqual(writes, []);
        },
      );
    }
  }
  for (const view of [callbackView, "login/" + callbackQuery, "login/"]) {
    await t.test("资料失败只重试当前身份 " + view, async (t) => {
      let attempts = 0;
      const { page: p, writes } = await open(t, browser, view, {
        reducedMotion: "reduce",
        respond(key) {
          if (key === "demo/status")
            return { json: { loginEnabled: true, demoUserExists: true } };
          if (key === "user/current" && ++attempts === 1)
            return view === "login/" + callbackQuery
              ? { json: { user: null } }
              : { status: 503, json: { message: "unavailable" } };
        },
      });
      if (view === "login/")
        await p.getByRole("button", { name: /Demo/ }).click();
      const retry = p.getByRole("button", { name: "重试" });
      await retry.waitFor({ timeout: 3000 });
      assert.ok(await p.getByText("未能加载账号资料，请重试。").isVisible());
      assert.equal(await p.locator("[data-login-complete]").count(), 0);
      assert.equal(new URL(p.url()).search, "");
      await retry.click();
      await p.locator("[data-login-complete]").getByText("Luna").waitFor();
      assert.equal(attempts, 2);
      assert.deepEqual(writes, [
        view === "login/" ? "demo/login" : "oauth2/callback",
      ]);
    });
  }

  await t.test("离站等待期间禁止更换方式或启动 Demo", async (t) => {
    const delayed = Promise.withResolvers();
    const { page: p, writes } = await open(t, browser, "login/", {
      reducedMotion: "reduce",
      respond(key) {
        if (key === "demo/status")
          return { json: { loginEnabled: true, demoUserExists: true } };
        if (key === "oauth2/login") return delayed.promise;
      },
    });
    await p.getByRole("button", { name: /GitHub/ }).click();
    try {
      // 弹窗打开时，背景按钮既从可访问树中移除，也必须保持禁用。
      await p.getByRole("dialog").waitFor();
      for (const label of ["Demo", "Google"]) {
        assert.equal(await p.getByRole("button", { name: new RegExp(label) }).count(), 0);
        assert.ok(await p.locator("button").filter({ hasText: label }).isDisabled());
      }
      assert.deepEqual(writes, []);
    } finally {
      delayed.resolve({ json: {} });
    }
    await p.waitForFunction(
      () => !document.querySelector("button[aria-busy=true]"),
    );
  });

  for (const reducedMotion of ["reduce", "no-preference"]) {
    await t.test("后退恢复后可以重新登录 " + reducedMotion, async (t) => {
      let calls = 0;
      const { page: p } = await open(t, browser, "login/", {
        reducedMotion,
        theme: "anthropic",
        setup: () => {
          window.open = () => null;
          window.restored = false;
          addEventListener("pageshow", (e) => {
            window.restored = e.persisted;
          });
        },
        respond(key) {
          if (key === "oauth2/login")
            return {
              json: { redirectURL: ++calls === 1 ? "/web/mock-provider" : "" },
            };
        },
      });
      await p.route("**/web/mock-provider", (route) =>
        route.fulfill({ contentType: "text/html", body: "<p>Mock OAuth</p>" }),
      );
      await p.getByRole("button", { name: /GitHub/ }).click();
      await p.waitForURL("**/mock-provider");
      await p.goBack({ waitUntil: "commit" });
      await p.waitForFunction(() => location.pathname === "/web/login/");
      assert.ok(await p.evaluate(() => window.restored));
      await p
        .locator("[data-login-handoff]")
        .waitFor({ state: "detached", timeout: 2000 });
      await p.getByRole("button", { name: /Google/ }).click({ timeout: 2000 });
      await p.waitForFunction(
        () => !document.querySelector("button[aria-busy=true]"),
      );
      assert.equal(calls, 2);
    });
  }
  await t.test("登录页带回调参数时优先兑换，即使已有会话", async (t) => {
    const { page: p } = await open(t, browser, "login/" + callbackQuery, {
      authenticated: true,
      reducedMotion: "reduce",
    });
    assert.equal(new URL(p.url()).pathname, "/web/login/");
    await p.locator("[data-login-complete]").waitFor();
    assert.equal(new URL(p.url()).search, "");
  });
});

test("登录面板与进度交接", async (t) => {
  const browser = await chromium.launch({
    channel: process.env.CHROME_CHANNEL || "chrome",
    args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader"],
  });
  t.after(() => browser.close());

  async function openAuthorization(t, provider, callback = callbackView, isolated = false) {
    const state = "provider:" + provider + ":test";
    const { page, writes } = await open(t, browser, "login/", {
      theme: provider === "github" ? "anthropic" : "moonshot",
      respond(key) {
        if (key === "oauth2/login") {
          return { json: { redirectURL: "https://provider.test/?state=" + state } };
        }
      },
    });
    await page.context().route("https://provider.test/**", (route) =>
      route.fulfill({
        headers: isolated ? { "Cross-Origin-Opener-Policy": "same-origin" } : {},
        contentType: "text/html",
        body: '<a href="' + origin + "/web/" + callback + '">Authorize</a>',
      }),
    );
    const button = page.getByRole("button", { name: new RegExp(provider, "i") });
    await button.waitFor();
    const popup = page.context().waitForEvent("page", { timeout: 2500 });
    await button.click();
    const child = await popup;
    await child.waitForURL("https://provider.test/**");
    assert.ok(await child.evaluate(() => !window.opener));
    return { page, child, writes };
  }

  await t.test("小窗仅兑换一次，进度线原地展开滑块", async (t) => {
    const { page, child, writes } = await openAuthorization(t, "github");
    await page
      .getByRole("dialog")
      .getByText(/GitHub/)
      .first()
      .waitFor();
    // 在点击前就记录交接帧。跨进程轮询可能直接错过短暂的 inert 状态。
    const transition = await page.evaluateHandle(() => {
      const state = { mark: null };
      const observer = new MutationObserver(() => {
        if (!document.querySelector(".login-stage[inert][data-login-exit]")) return;
        state.mark = document.querySelector("[data-login-progress] [data-login-mark]");
        if (state.mark) observer.disconnect();
      });
      observer.observe(document.body, { subtree: true, childList: true, attributes: true });
      return state;
    });
    await child.getByRole("link").click({ noWaitAfter: true });
    await page.getByRole("slider").waitFor();
    assert.equal(await page.locator(".login-stage").count(), 0);
    assert.ok(child.isClosed());
    assert.ok(await transition.evaluate(({ mark }) => mark?.isConnected), "交接阶段未复用进度标记");
    await transition.dispose();
    assert.equal(new URL(page.url()).pathname, "/web/login/");
    assert.deepEqual(writes, ["oauth2/callback"]);
    await page.getByRole("slider").press("End");
    await page.waitForURL("**/web/dashboard/");
  });

  await t.test("隔离窗口返回后深色滑轨可见", async (t) => {
    const { page, child, writes } = await openAuthorization(
      t,
      "google",
      "login/?code=test-code&state=provider:google:test",
      true,
    );
    await page.bringToFront();
    await page.waitForTimeout(750); // 让原页观察到隔离后失效的窗口引用
    await child.getByRole("link").click({ noWaitAfter: true });
    await page.getByRole("slider").waitFor({ timeout: 3500 });
    assert.deepEqual(writes, ["oauth2/callback"]);
    const bed = page.locator('[data-glass-slide="bed"]');
    assert.ok(
      await bed.evaluate((el) => {
        const ctx = document.createElement("canvas").getContext("2d");
        ctx.fillStyle = getComputedStyle(el).backgroundColor;
        ctx.fillRect(0, 0, 1, 1);
        const [r, , , a] = ctx.getImageData(0, 0, 1, 1).data;
        return (r * a) / 255 > 15;
      }),
    );
  });

  await t.test("关闭 Google 小窗恢复登录选择", async (t) => {
    const { page, child, writes } = await openAuthorization(t, "google");
    await child.close();
    await page.getByRole("dialog").waitFor({ state: "detached" });
    await page.locator("button:focus").filter({ hasText: "Google" }).waitFor();
    assert.ok(await page.getByRole("button", { name: /GitHub/ }).isEnabled());
    assert.deepEqual(writes, []);
  });

  for (const [query, message] of [
    ["error=access_denied", "登录失败"],
    ["code=test&state=provider:github:other", "无效的授权状态参数"],
  ]) {
    await t.test("小窗不兑换并提示" + message, async (t) => {
      const { page, child, writes } = await openAuthorization(t, "github", "callback/?" + query);
      await child.getByRole("link").click({ noWaitAfter: true });
      await page.getByRole("alert").filter({ hasText: message }).waitFor();
      await page.getByRole("dialog").waitFor({ state: "detached" });
      assert.ok(await page.getByRole("button", { name: /GitHub/ }).isEnabled());
      assert.deepEqual(writes, []);
    });
  }

  await t.test("Demo 快速完成时仍有连续入场和滑轨展开，移动端不溢出", async (t) => {
    const { page } = await open(t, browser, "login/", {
      touch: true,
      respond(key) {
        if (key === "demo/status") return { json: { loginEnabled: true, demoUserExists: true } };
        if (key === "demo/login") return { json: mock[key] };
      },
    });
    await page.evaluate(() => {
      window.stages = [];
      document.addEventListener("animationstart", ({ target }) => {
        if (target.matches("[data-login-progress], [data-login-track]"))
          window.stages.push(target.hasAttribute("data-login-track") ? "track" : "progress");
      });
    });
    await page.getByRole("button", { name: /Demo/ }).click();
    await page.getByRole("slider").waitFor();
    await page.waitForFunction(() => window.stages.includes("track"), null, { timeout: 1500 });
    assert.deepEqual(await page.evaluate(() => window.stages), ["progress", "track"]);
    await page
      .locator("[data-login-track]")
      .evaluate((el) =>
        Promise.allSettled(el.getAnimations().map((animation) => animation.finished)),
      );
    assert.equal(
      await page.evaluate(() => document.documentElement.scrollWidth),
      page.viewportSize().width,
    );
  });
});

test("登录转场与滑块", async (t) => {
  const browser = await chromium.launch({
    channel: process.env.CHROME_CHANNEL || "chrome",
    args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader"],
  });
  t.after(() => browser.close());
  for (const touch of [false, true]) {
    await t.test(
      "普通滑块拖到可见圆心 " + (touch ? "触屏" : "鼠标"),
      async (t) => {
        const { page: p } = await open(t, browser, callbackView, {
          touch,
          theme: "anthropic",
          reducedMotion: "reduce",
        });
        const slider = p.getByRole("slider");
        const box = await slider.boundingBox();
        const y = box.y + box.height / 2;
        const start = box.x + 24,
          travel = box.width - 48;
        const drag = async (fraction, cancel = false) => {
          const end = start + travel * fraction;
          if (touch) {
            const cdp = await p.context().newCDPSession(p);
            const send = (type, x) =>
              cdp.send("Input.dispatchTouchEvent", {
                type,
                touchPoints: x ? [{ x, y }] : [],
              });
            await send("touchStart", start);
            await send("touchMove", start + travel / 2);
            await send("touchMove", end);
            await send(cancel ? "touchCancel" : "touchEnd");
            await cdp.detach();
          } else {
            await p.mouse.move(start, y);
            await p.mouse.down();
            await p.mouse.move(end, y, { steps: 5 });
            await p.mouse.up();
          }
        };
        if (touch) {
          await drag(0.55, true);
          await p.locator('[role=slider][aria-valuenow="0"]').waitFor();
        }
        await drag(0.87);
        await p.locator('[role=slider][aria-valuenow="0"]').waitFor();
        await drag(1);
        await p.waitForURL("**/web/dashboard/", { timeout: 3000 });
      },
    );
  }
  await t.test("普通滑块失焦释放拖动画布，切换主题后重新绑定", async (t) => {
    const { page: p } = await open(t, browser, callbackView, {
      theme: "anthropic",
    });
    const slider = p.getByRole("slider");
    for (let i = 0; i < 2; i++) {
      await slider.press("PageUp");
      await p.locator("[data-glass-gather]").waitFor({ timeout: 2000 });
      await p.keyboard.press("Tab");
      await p
        .locator("[data-glass-gather]")
        .waitFor({ state: "detached", timeout: 2000 });
      assert.equal(await slider.getAttribute("aria-valuenow"), "0");
      if (i === 0)
        for (const theme of ["Moonshot", "Anthropic"]) {
          await p.getByRole("button", { name: "切换为 " + theme }).click();
          await p
            .locator('html[data-theme="' + theme.toLowerCase() + '"]')
            .waitFor();
          await p.locator("[data-sweep-band]").waitFor({ state: "detached" });
        }
    }
  });
  await t.test("确认后立刻换肤仍完成导航", async (t) => {
    const { page: p } = await open(t, browser, callbackView, {
      theme: "anthropic",
    });
    const slider = p.getByRole("slider");
    await slider.press("PageUp");
    await p.locator("[data-glass-gather]").waitFor();
    const toggle = p.getByRole("button", { name: /切换为 Moonshot/ });
    await p.mouse.move(...(await center(toggle)));
    await p.keyboard.press("End");
    await p.mouse.down();
    await p.mouse.up();
    await p.waitForURL("**/web/dashboard/", { timeout: 4000 });
    assert.equal(
      await p.evaluate(() => localStorage.getItem("theme")),
      "moonshot",
    );
  });
  for (const [name, options] of [
    ["强制颜色", { forcedColors: "active" }],
    ["减少动态效果", { reducedMotion: "reduce" }],
    [
      "低配置",
      {
        setup: () =>
          Object.defineProperty(navigator, "hardwareConcurrency", { value: 2 }),
      },
    ],
    [
      "省流量",
      {
        setup: () =>
          Object.defineProperty(navigator.connection, "saveData", {
            value: true,
          }),
      },
    ],
    [
      "减少透明度",
      {
        setup: () => {
          const match = window.matchMedia.bind(window);
          window.matchMedia = (query) =>
            query.includes("prefers-reduced-transparency")
              ? match("all")
              : match(query);
        },
      },
    ],
  ])
    await t.test(name + "禁用拖动和页面转场", async (t) => {
      const { page: p } = await open(t, browser, callbackView, options);
      await p.evaluate(() => {
        window.canvasCount = 0;
        new MutationObserver((records) => {
          for (const r of records)
            for (const n of r.addedNodes)
              if (n.matches?.("[data-glass-gather],[data-sweep-band]"))
                window.canvasCount++;
        }).observe(document.body, { childList: true, subtree: true });
      });
      await p.getByRole("slider").press("PageUp");
      await p.keyboard.press("End");
      await p.waitForURL("**/web/dashboard/");
      assert.equal(await p.evaluate(() => window.canvasCount), 0);
    });
  await t.test("按需脚本加载失败时仍可换肤并使用登录按钮", async (t) => {
    const { page: p } = await open(t, browser, "login/", {
      theme: "anthropic",
    });
    let aborted = 0;
    await p.route("**/_next/static/chunks/**.js", (route) => {
      aborted++;
      return route.abort();
    });
    await p.getByRole("button", { name: /切换为 Moonshot/ }).click();
    await p.locator('html[data-theme="moonshot"]').waitFor();
    assert.ok(aborted > 0);
    assert.ok(await p.getByRole("button", { name: /GitHub/ }).isEnabled());
    assert.equal(await p.locator("[data-glass-host]").count(), 0);
  });
  await t.test("主题在首次提交前连按两次回到原值", async (t) => {
    const { page: p } = await open(t, browser, "login/", {
      theme: "anthropic",
    });
    const toggle = p.getByRole("button", { name: /切换为 Moonshot/ });
    await toggle.hover();
    const choices = await toggle.evaluate((el) => {
      el.click();
      const first = localStorage.getItem("theme");
      el.click();
      return [first, localStorage.getItem("theme")];
    });
    assert.deepEqual(choices, ["moonshot", "anthropic"]);
    // 分块未加载时画布可能尚未挂载，先等第二次选择提交到页面。
    await p.locator('html[data-theme="anthropic"]').waitFor();
    await p.locator("[data-sweep-band]").waitFor({ state: "detached" });
    assert.equal(
      await p.locator("html").getAttribute("data-theme"),
      "anthropic",
    );
    assert.equal(
      await p.evaluate(() => localStorage.getItem("theme")),
      "anthropic",
    );
  });
});

test("Harness 与审计页签", async (t) => {
  const browser = await chromium.launch({
    channel: process.env.CHROME_CHANNEL || "chrome",
  });
  t.after(() => browser.close());
  const harness = "audit/stats/dashboard/harness/list";
  const cache = "audit/stats/dashboard/cache/list";

  await t.test("管理员默认管理匹配规则，打开分析才查询工具指标", async (t) => {
    const queries = [];
    const { page } = await open(t, browser, "harness/", {
      touch: true,
      reducedMotion: "reduce",
      respond(key, req) {
        if (key === "harness/rule/list")
          return {
            json: {
              rules: [{ id: 1, pattern: "claude-cli/", name: "Claude Code" }],
            },
          };
        if (key === harness) {
          queries.push(new URL(req.url()).searchParams);
          return { json: { data: { items: [] } } };
        }
      },
    });
    await page.getByRole("heading", { name: "Harness", exact: true }).waitFor();
    const rules = page.getByRole("tab", { name: "匹配规则" });
    assert.equal(await rules.getAttribute("aria-selected"), "true");
    assert.equal(queries.length, 0);
    assert.equal(await page.getByRole("radio").count(), 0);
    await page.setViewportSize({ width: 320, height: 812 });
    const remove = page.getByRole("button", { name: "删除规则" });
    await remove.waitFor();
    const box = await remove.boundingBox();
    const table = await page.getByRole("table").boundingBox();
    assert.ok(
      box &&
        table &&
        box.x + box.width <= table.x + table.width &&
        table.x + table.width <= 320,
    );
    const ua = page.getByLabel("UA 预览");
    await ua.fill("claude-cli/2.1");
    await page.getByRole("tab", { name: "Harness 分析" }).tap();
    await page.getByText("所选时间内没有可评测的会话").waitFor();
    assert.equal(
      await page.getByRole("button", { name: "新增规则" }).count(),
      0,
    );
    assert.equal(queries.length, 1);
    assert.deepEqual([...queries[0].keys()].sort(), ["endTime", "startTime"]);
    const changed = page.waitForResponse((r) => r.url().includes(harness));
    await page.getByRole("radio", { name: "最近 1 小时" }).tap();
    await changed;
    assert.equal(
      Date.parse(queries[1].get("endTime")) -
        Date.parse(queries[1].get("startTime")),
      3600000,
    );
    await rules.tap();
    await page.getByRole("button", { name: "新增规则" }).waitFor();
    assert.equal(await ua.inputValue(), "claude-cli/2.1");
    assert.equal(queries.length, 2);
  });

  await t.test("普通用户直达分析，不请求规则列表", async (t) => {
    const calls = [];
    const { page } = await open(t, browser, "harness/", {
      respond(key) {
        if (key === "user/current")
          return { json: { user: { ...user, permission: "user" } } };
        calls.push(key);
        if (key === harness) return { json: { data: { items: [] } } };
      },
    });
    await page.getByText("所选时间内没有可评测的会话").waitFor();
    await page.getByRole("link", { name: "Harness", exact: true }).waitFor();
    assert.equal(await page.getByRole("tab").count(), 0);
    assert.equal(
      await page.getByRole("button", { name: "新增规则" }).count(),
      0,
    );
    assert.equal(
      calls.some((key) => key.startsWith("harness/rule")),
      false,
    );
  });

  await t.test("缓存费用按模型或端点查询，切换分组不改变区间", async (t) => {
    const queries = [];
    const { page } = await open(t, browser, "audit/model/", {
      theme: "anthropic",
      respond(key, req) {
        if (key !== cache) return;
        const params = new URL(req.url()).searchParams;
        queries.push(params);
        if (queries.length === 1)
          return { status: 500, json: { message: "test" } };
        const row = {
          success: 2,
          comparable: 1,
          coverage: 0.5,
          inputCost: 3,
          cacheReadCost: 1,
          cacheWriteCost: 2,
          uncachedInputCost: 5,
          netSavings: -1,
          savingsRate: -0.2,
        };
        const name =
          params.get("groupBy") === "model" ? "model-A" : "endpoint-B";
        return {
          json: {
            data: [
              {
                currency: "USD",
                total: row,
                groups: [
                  { ...row, key: name, name, success: 1, coverage: 1 },
                  {
                    key: "legacy",
                    name: "legacy",
                    success: 1,
                    comparable: 0,
                    coverage: 0,
                  },
                ],
              },
            ],
          },
        };
      },
    });
    assert.equal(queries.length, 0);
    const search = page.getByLabel("按 TraceID 或模型搜索...");
    const filtered = () =>
      page.waitForResponse(
        (r) => new URL(r.url()).searchParams.get("query") === "test-model",
      );
    const searched = filtered();
    await search.fill("test-model");
    await search.press("Enter");
    await searched;
    await search.press("Escape");
    await page.getByRole("tab", { name: "调用记录" }).focus();
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("Enter");
    await page.getByRole("button", { name: "重试" }).click();
    await page.getByRole("cell", { name: "model-A" }).waitFor();
    const legacy = page.getByRole("cell", { name: "legacy" });
    assert.equal(await legacy.count(), 0);
    await page.getByRole("radio", { name: "按端点" }).click();
    await page.getByRole("cell", { name: "endpoint-B" }).waitFor();
    assert.equal(await legacy.count(), 0);
    assert.deepEqual(
      queries.map((q) => q.get("groupBy")),
      ["model", "model", "endpoint"],
    );
    for (const key of ["startTime", "endTime"])
      assert.equal(new Set(queries.map((q) => q.get(key))).size, 1);
    assert.ok(queries.every((q) => !q.has("query")));
    await page.getByRole("radio", { name: "最近 1 小时" }).click();
    await page.getByRole("cell", { name: "endpoint-B" }).waitFor();
    const returning = filtered();
    await page.getByRole("tab", { name: "调用记录" }).click();
    const applied = new URL((await returning).url()).searchParams;
    assert.equal(
      Date.parse(applied.get("endTime")) - Date.parse(applied.get("startTime")),
      3600000,
    );
    assert.equal(
      await page.getByRole("cell", { name: "endpoint-B" }).count(),
      0,
    );
  });

  await t.test("演示账号不能直接打开 Harness", async (t) => {
    const calls = [];
    const { page } = await open(t, browser, "harness/", {
      respond(key) {
        if (key === "user/current")
          return { json: { user: { ...user, permission: "demo" } } };
        if (key === harness || key.startsWith("harness/rule")) calls.push(key);
      },
    });
    await page.getByText("该模块未对演示账户开放", { exact: false }).waitFor();
    assert.equal(await page.getByRole("tab").count(), 0);
    assert.deepEqual(calls, []);
  });
});

test("窄屏排版和键盘操作", async (t) => {
  const browser = await chromium.launch({
    channel: process.env.CHROME_CHANNEL || "chrome",
  });
  t.after(() => browser.close());
  const phone = { touch: true, reducedMotion: "reduce" };
  const rows = [session, { ...session, id: 45 }].map((row) => ({
    ...row,
    summary: "会话摘要".repeat(12),
    messageCount: 128,
    agentHarness: "Claude Code",
    score: 4,
  }));
  const respond = (key) => {
    if (key === "session/list")
      return { json: { sessions: rows, items: rows, pageInfo } };
  };

  await t.test("手机顶栏与快捷键控制同一侧栏抽屉，选中页面后收起", async (t) => {
    const { page } = await open(t, browser, "sessions/", { ...phone, respond });
    const drawer = page.getByRole("dialog", { name: "Sidebar" });
    assert.equal(await drawer.count(), 0);
    await page.getByRole("button", { name: "切换侧边栏" }).tap();
    await drawer.getByRole("link", { name: "会话记录" }).waitFor();
    await page.keyboard.press("Escape");
    await drawer.waitFor({ state: "detached" });
    await page.keyboard.press("Control+b");
    await drawer.getByRole("link", { name: "仪表盘" }).tap();
    await page.waitForURL("**/web/dashboard/");
    await drawer.waitFor({ state: "detached" });
  });

  await t.test("侧栏行从下方入场后，高亮与当前行仍对齐", async (t) => {
    const { page } = await open(t, browser, "sessions/", {
      theme: "anthropic",
      respond,
      setup: () => {
        // 在首次测量前固定入场首帧，避免依赖浏览器绘帧与自动化脚本的相对时序。
        const sheet = new CSSStyleSheet();
        sheet.replaceSync(
          '[data-theme="anthropic"] .nav-items > * { animation: none !important; transform: translateY(8px) !important; }',
        );
        document.adoptedStyleSheets.push(sheet);
      },
    });
    await page.locator("nav .nav-indicator:not([data-hidden])").waitFor();
    const [shift, top, height] = await page
      .locator("nav [data-nav-item][data-active]")
      .evaluate((active) => {
        const initial = active.getBoundingClientRect().top;
        active.closest(".nav-items > *").style.setProperty("transform", "none", "important");
        const row = active.getBoundingClientRect();
        const marker = active.closest("nav").querySelector(".nav-indicator").getBoundingClientRect();
        return [initial - row.top, marker.top - row.top, marker.height - row.height];
      });
    assert.ok(Math.abs(shift - 8) < 1, `未复现 8px 入场位移：${shift}px`);
    assert.ok(Math.abs(top) < 1 && Math.abs(height) < 1, `高亮偏差：${top}px / ${height}px`);
  });

  await t.test("会话操作在卡片内，长标题不会挤走分享或删除", async (t) => {
    const { page } = await open(t, browser, "sessions/", { ...phone, respond });
    const row = page
      .locator('[data-slot="item-group"] [role="listitem"]')
      .first();
    await row.waitFor();
    for (const width of [375, 320]) {
      await page.setViewportSize({ width, height: 812 });
      for (const name of ["分享会话", "删除会话"]) {
        const button = row.getByRole("button", { name });
        assert.ok(await button.isVisible(), `${width}: ${name}`);
        const rect = await button.boundingBox();
        const box = await row.boundingBox();
        assert.ok(rect.x >= box.x && rect.x + rect.width <= box.x + box.width, name);
      }
    }
  });

  await t.test("平板侧栏展开时模型页操作区不撑出主栏", async (t) => {
    const { page } = await open(t, browser, "upstream/", {
      reducedMotion: "reduce",
    });
    await page.setViewportSize({ width: 768, height: 1024 });
    const create = page.getByRole("button", { name: "新建端点" }).first();
    assert.ok(await create.isVisible());
    const rect = await create.boundingBox();
    assert.ok(rect.x + rect.width <= 768);
  });

  await t.test("平板会话摘要与操作保持可见", async (t) => {
    const { page } = await open(t, browser, "sessions/", {
      respond,
      reducedMotion: "reduce",
    });
    await page.setViewportSize({ width: 768, height: 1024 });
    await page.waitForFunction(() => {
      const link = document.querySelector('tbody a[href*="/sessions/detail/"]');
      return link?.clientWidth >= 120;
    });
    const table = page.locator('[data-slot="table-container"]').first();
    assert.ok(
      await table.evaluate((node) => node.scrollWidth <= node.clientWidth + 1),
    );
  });

  await t.test("窄屏分页有可访问名称，页码和前后翻页不被裁切", async (t) => {
    const { page } = await open(t, browser, "sessions/", {
      ...phone,
      respond,
      setup: () => localStorage.setItem("locale", "ja"),
    });
    await page.setViewportSize({ width: 320, height: 812 });
    const pager = page.locator('[data-slot="pagination"]');
    await pager.waitFor();
    assert.ok(
      await pager.evaluate(
        (nav) => nav.scrollWidth <= nav.parentElement.clientWidth + 1,
      ),
    );
    assert.equal(await pager.getByRole("button", { name: /.+/ }).count(), 2);
    assert.equal(
      await pager.getByRole("spinbutton", { name: /.+/ }).count(),
      1,
    );
  });

  await t.test("键盘可切换时间排序，部分勾选与全选可区分", async (t) => {
    const { page } = await open(t, browser, "sessions/", {
      respond,
      reducedMotion: "reduce",
    });
    const head = page.locator("th[aria-sort]");
    assert.equal(await head.count(), 1);
    assert.equal(await head.getAttribute("aria-sort"), "descending");
    await head.getByRole("button").press("Enter");
    await page.locator('th[aria-sort="ascending"]').waitFor();
    const all = page.locator('thead [role="checkbox"]');
    const first = page.locator('tbody [role="checkbox"]').first();
    const before = await first.boundingBox();
    await first.click();
    assert.equal((await first.boundingBox()).y, before.y, "勾选后列表不应下移");
    assert.equal(await all.getAttribute("aria-checked"), "mixed");
    await all.press("Space");
    assert.equal(await all.getAttribute("aria-checked"), "true");
  });

  await t.test("日文门户标题不裁词，页尾入口不超出面板", async (t) => {
    const { page } = await open(t, browser, "", {
      ...phone,
      setup: () => localStorage.setItem("locale", "ja"),
    });
    await page.setViewportSize({ width: 320, height: 812 });
    assert.ok(await page.locator("h1 .split-word").first().isVisible());
    assert.equal(await page.locator(".portal-cta-surface a:visible").count(), 2);
    const clipped = await page
      .locator("h1 .split-word, .portal-cta-surface a")
      .evaluateAll((nodes) =>
        nodes
          .filter((node) => {
            const box = node.getBoundingClientRect();
            const panel = node
              .closest("section, .portal-cta-surface")
              .getBoundingClientRect();
            return box.left < panel.left || box.right > panel.right;
          })
          .map((node) => node.innerText),
      );
    assert.deepEqual(clipped, []);
  });

  await t.test("首次绘制时金额刻度不越过图表左边缘", async (t) => {
    const series = [3, 7, 11].map((cost, index) => ({
      ...emptyStats,
      time: new Date(Date.parse(now) + index * 3600000).toISOString(),
      requests: 2,
      success: 2,
      cost,
    }));
    const { page } = await open(t, browser, "dashboard/", {
      reducedMotion: "reduce",
      respond(key) {
        if (key === "audit/stats/dashboard/overview") {
          const { data } = mock[key];
          return {
            json: {
              data: { ...data, current: { summary: series[0], series } },
            },
          };
        }
        if (key === "audit/stats/dashboard/model/series") {
          return {
            json: {
              data: series.map((point) => ({ ...point, modelId: "demo" })),
            },
          };
        }
      },
    });
    const ticks = page
      .locator('.recharts-cartesian-axis-tick-value[text-anchor="end"]')
      .filter({ hasText: "$" });
    await ticks.first().waitFor();
    const clipped = await ticks.evaluateAll((labels) =>
      labels
        .filter(
          (label) =>
            label.getBoundingClientRect().left <
            label.closest("svg").getBoundingClientRect().left - 1,
        )
        .map((label) => label.textContent),
    );
    assert.deepEqual(clipped, []);
  });

  await t.test("仪表盘时间范围和指标在窄屏可完整阅读", async (t) => {
    const { page } = await open(t, browser, "dashboard/", {
      ...phone,
      setup: () => localStorage.setItem("locale", "ja"),
    });
    await page.setViewportSize({ width: 320, height: 812 });
    const client = page.getByRole("radio", { name: "クライアント", exact: true });
    await client.tap();
    assert.equal(await client.getAttribute("aria-checked"), "true");
    const ranking = page.locator('[data-slot="card"]').filter({ has: client });
    assert.equal(await ranking.count(), 1);
    assert.equal(await ranking.locator('[aria-haspopup="dialog"]').count(), 0);
    assert.equal(await page.locator("dl button").count(), 0);
    const range = page.locator('header [role="radiogroup"]').first();
    assert.ok(
      await range.evaluate(
        (group) =>
          group.parentElement.scrollWidth <=
          group.parentElement.clientWidth + 1,
      ),
    );
    const label = page
      .getByRole("term")
      .filter({ hasText: "キャッシュヒット率" });
    assert.ok(
      await label.evaluate((term) => term.scrollWidth <= term.clientWidth + 1),
    );
  });
});

test("Moonshot 局部交互", async (t) => {
  const browser = await chromium.launch({
    channel: process.env.CHROME_CHANNEL || "chrome",
    args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader"],
  });
  t.after(() => browser.close());
  await t.test("语言和主题各播放一次 Sweep，结束后无覆盖层", async (t) => {
    const { page: p } = await open(t, browser, "login/", {
      theme: "anthropic",
    });
    await p.getByRole("button", { name: /切换为 Moonshot/ }).click();
    await p.locator('html[data-sweep][data-theme="moonshot"]').waitFor();
    await p.locator("[data-sweep-band]").waitFor({ state: "detached" });
    await p.getByRole("button", { name: "中文" }).click();
    await p.getByRole("menuitemradio", { name: "English" }).click();
    await p.locator('html[data-sweep][lang="en"]').waitFor();
    await p.locator("[data-sweep-band]").waitFor({ state: "detached" });
    await p.getByRole("menu").waitFor({ state: "detached" });
    assert.equal(
      await p
        .getByRole("button", { name: "English" })
        .getAttribute("aria-expanded"),
      "false",
    );
    assert.equal(await p.evaluate(() => localStorage.getItem("locale")), "en");
    assert.equal(
      await p.evaluate(() => localStorage.getItem("theme")),
      "moonshot",
    );
    assert.equal(await p.locator("html[data-sweep]").count(), 0);
  });

  await t.test("连续切换主题时每次都会打断上一段并重新播放 Sweep", async (t) => {
    const { page: p } = await open(t, browser, "login/", {
      theme: "anthropic",
    });
    await p.evaluate(() => {
      window.__sweep = { added: 0, removed: 0, waves: 0 };
      const html = document.documentElement;
      new MutationObserver(() => {
        if (html.hasAttribute("data-sweep")) window.__sweep.added++;
        else window.__sweep.removed++;
      }).observe(html, { attributes: true, attributeFilter: ["data-sweep"] });
      new MutationObserver((records) => {
        for (const record of records)
          for (const node of record.addedNodes)
            if (
              node instanceof HTMLCanvasElement &&
              node.hasAttribute("data-sweep-band")
            )
              window.__sweep.waves++;
      }).observe(document.body, { childList: true });
    });
    const toggle = p.getByRole("button", {
      name: /切换为 (Moonshot|Anthropic)/,
    });
    for (const [index, theme] of ["moonshot", "anthropic", "moonshot"].entries()) {
      await toggle.click();
      await p.waitForFunction(
        ({ theme, count }) => {
          const html = document.documentElement;
          return (
            window.__sweep.waves >= count &&
            html.hasAttribute("data-sweep") &&
            html.dataset.theme === theme
          );
        },
        { theme, count: index + 1 },
      );
    }
    assert.equal(await p.locator("[data-sweep-band]").count(), 1);
    await p.locator("[data-sweep-band]").waitFor({ state: "detached" });
    await p.locator("html[data-sweep]").waitFor({ state: "detached" });
    assert.equal(await p.evaluate(() => localStorage.getItem("theme")), "moonshot");
    const sweep = await p.evaluate(() => window.__sweep);
    assert.ok(sweep.waves >= 3, `expected 3 waves, got ${sweep.waves}`);
    assert.ok(sweep.removed >= 1);
    assert.equal(await p.locator("html[data-sweep]").count(), 0);
    assert.equal(await p.locator("[data-sweep-band]").count(), 0);
  });

  await t.test(
    "聚焦输入框展开维度选择，选完维度后的值建议下拉为液态玻璃，继续键盘选值和清空",
    async (t) => {
      const { page: p } = await open(t, browser, "users/");
      const input = p.getByRole("combobox", { name: "搜索昵称或邮箱" });
      const boxLook = () =>
        input.evaluate((el) => {
          const box = el.parentElement;
          const s = getComputedStyle(box);
          return {
            host: box.hasAttribute("data-glass-host"),
            ready: box.hasAttribute("data-glass-ready"),
            bg: s.backgroundColor,
            borderWidth: s.borderTopWidth,
          };
        });
      await input.click();
      const option = p.getByRole("option").first();
      await option.waitFor();
      assert.equal(await p.locator("[data-glass-popup]").count(), 0);
      assert.equal(
        await p.locator('[data-slot="combobox-content"] canvas').count(),
        0,
      );
      const beforeGlass = await boxLook();
      assert.deepEqual([beforeGlass.host, beforeGlass.ready], [false, false]);
      await option.click();
      await p.waitForFunction(
        () => document.activeElement?.value === "permission:",
      );
      const panel = p.locator("[data-glass-popup]");
      await panel.waitFor();
      await p.waitForFunction(() => {
        const list = document.querySelector("[data-glass-popup] [role=listbox]");
        return (
          list &&
          getComputedStyle(list).opacity === "1" &&
          document.querySelector("[data-glass-popup] canvas")?.width > 0
        );
      });
      const afterGlass = await boxLook();
      assert.deepEqual([afterGlass.host, afterGlass.ready], [false, false]);
      assert.equal(afterGlass.bg, beforeGlass.bg);
      assert.notEqual(afterGlass.bg, "rgba(0, 0, 0, 0)");
      assert.equal(afterGlass.borderWidth, beforeGlass.borderWidth);
      assert.notEqual(afterGlass.borderWidth, "0px");
      await p.keyboard.press("ArrowDown");
      await p.keyboard.press("Enter");
      await p.getByRole("button", { name: "移除此条件" }).waitFor();
      assert.equal(await panel.count(), 0);
      assert.equal(await input.inputValue(), "");
      await p.getByRole("option").first().waitFor();
      await p.keyboard.press("Escape");
      await p
        .locator('[data-slot="combobox-content"]')
        .waitFor({ state: "detached" });
      await p.getByRole("button", { name: "清除全部" }).click();
      assert.equal(
        await p.getByRole("button", { name: "移除此条件" }).count(),
        0,
      );
      await input.focus();
      await p.getByRole("option").first().waitFor();
      assert.equal(await p.locator("[data-glass-popup]").count(), 0);
      await p.keyboard.press("Escape");
      await p
        .locator('[data-slot="combobox-content"]')
        .waitFor({ state: "detached" });
      assert.ok(await input.evaluate((el) => document.activeElement === el));
    },
  );

  await t.test("值建议液态玻璃回收时列表外标题随玻璃淡出", async (t) => {
    const { page: p } = await open(t, browser, "users/");
    const input = p.getByRole("combobox", { name: "搜索昵称或邮箱" });
    await input.click();
    await p.getByRole("option").first().click();
    await p.waitForFunction(() => document.activeElement?.value === "permission:");
    await p.waitForFunction(() => {
      const heading = document.querySelector("[data-glass-popup] [data-glass-fade]");
      const list = document.querySelector("[data-glass-popup] [role=listbox]");
      return (
        heading &&
        list &&
        getComputedStyle(heading).opacity === "1" &&
        getComputedStyle(list).opacity === "1"
      );
    });
    await p.evaluate(() => {
      window.__glassFadeMin = 1;
      const sample = () => {
        const popup = document.querySelector("[data-glass-popup]");
        if (!popup) return;
        if (popup.hasAttribute("data-ending-style")) {
          const fade = popup.querySelector("[data-glass-fade]");
          if (fade) {
            window.__glassFadeMin = Math.min(
              window.__glassFadeMin,
              parseFloat(getComputedStyle(fade).opacity),
            );
          }
        }
        requestAnimationFrame(sample);
      };
      requestAnimationFrame(sample);
    });
    await p.mouse.click(1200, 700);
    await p
      .locator('[data-slot="combobox-content"]')
      .waitFor({ state: "detached" });
    assert.ok((await p.evaluate(() => window.__glassFadeMin)) < 0.5);
  });

  await t.test(
    "平板与手机上输入框保留空间，减弱动态时可选值",
    async (t) => {
      const query = "示例123456789012345678901234567890";
      const model = `${query}-v2`;
      const { page: p } = await open(t, browser, "sessions/", {
        touch: true,
        theme: "anthropic",
        reducedMotion: "reduce",
        respond(key) {
          if (key === "session/option/list")
            return { json: { items: ["其他模型", model] } };
        },
      });
      const input = p.locator('main input[role="combobox"]');
      for (const width of [768, 375, 320]) {
        await p.setViewportSize({ width, height: width === 768 ? 480 : 812 });
        assert.ok((await input.boundingBox()).width >= 128);
        assert.ok(
          await p.evaluate(() => document.body.scrollWidth <= innerWidth),
        );
      }
      await input.tap();
      const options = p.waitForRequest(/\/session\/option\/list\?/);
      await p.getByRole("option", { name: "模型" }).tap();
      assert.equal(new URL((await options).url()).searchParams.get("field"), "model");
      await p.waitForFunction(() => document.activeElement?.value === "model:");
      const other = p.getByRole("option", { name: "其他模型", exact: true });
      await other.waitFor();
      await input.press("End");
      await p.keyboard.insertText(query);
      assert.equal(await input.inputValue(), `model:${query}`);
      const option = p.getByRole("option", { name: model, exact: true });
      await other.waitFor({ state: "hidden" });
      await option.waitFor();
      assert.equal(await p.getByRole("option").count(), 1);
      assert.equal(await p.locator("[data-glass-popup]").count(), 0);
      const filtered = p.waitForRequest(/\/session\/list\?/);
      await option.tap();
      const params = new URL((await filtered).url()).searchParams;
      assert.deepEqual(params.getAll("filter"), [`model:${model}`]);
      assert.equal(params.has("keyword"), false);
      const remove = p.getByRole("button", { name: "移除此条件" });
      await remove.waitFor();
      assert.ok(
        await input.evaluate((el) => {
          const box = el.parentElement;
          return box.scrollWidth <= box.clientWidth;
        }),
      );
      const cleared = p.waitForRequest(/\/session\/list\?/);
      await remove.tap();
      assert.equal(new URL((await cleared).url()).searchParams.has("filter"), false);
      assert.equal(await remove.count(), 0);
    },
  );

  await t.test("筛选隐藏旧用户名选项，远程搜索按用户 ID 提交", async (t) => {
    const { page: p } = await open(t, browser, "upstream/", {
      theme: "anthropic",
    });
    const input = p.getByRole("combobox", { name: "搜索端点或模型..." });
    await input.click();
    const field = p.getByRole("option");
    await field.first().waitFor();
    assert.equal(await field.count(), 1);
    await field.click();
    await p.waitForFunction(
      () => document.activeElement?.value === "ownerUserID:",
    );
    await p.locator("[data-glass-popup]").waitFor();
    await p.waitForFunction(() => {
      const list = document.querySelector("[data-glass-popup] [role=listbox]");
      return list && getComputedStyle(list).opacity === "1";
    });
    const search = p.waitForRequest(/user\/list\?.*query=Luna/);
    await p.keyboard.type("Luna");
    await search;
    const query = p.waitForRequest(/upstream\/list\?.*ownerUserID=2/);
    await p.getByRole("option", { name: "Luna (#2)" }).click();
    await query;
    await p.getByRole("button", { name: "移除此条件" }).waitFor();
  });

  await t.test("切换系统偏好时清除锚点上的残留位移和缩放", async (t) => {
    const { page: p } = await open(t, browser, "login/");
    const trigger = p.locator("button[aria-haspopup=menu]").first();
    await p.locator("[data-glass-anchor][data-glass-ready]").waitFor();
    await p.keyboard.press("Tab");
    await trigger.focus();
    assert.ok(
      await trigger.evaluate(
        (el) => getComputedStyle(el).outlineStyle === "solid",
      ),
    );
    await trigger.hover();
    await p.waitForFunction(
      () => !!document.querySelector("[data-glass-anchor]").style.scale,
    );
    await p.emulateMedia({ reducedMotion: "reduce" });
    await p.locator("[data-glass-host]").first().waitFor({ state: "detached" });
    assert.deepEqual(
      await trigger.evaluate((el) => [el.style.scale, el.style.translate]),
      ["", ""],
    );
    await trigger.click();
    await p.getByRole("menu").waitFor();
    await p.keyboard.press("Escape");
    await p.emulateMedia({ reducedMotion: "no-preference" });
    await p.locator("[data-glass-anchor][data-glass-ready]").waitFor();
    assert.equal(await trigger.locator("canvas").count(), 1);
  });

  for (const [view, selector] of [
    ["login/", "button[aria-busy]"],
    ["", "section a"],
  ]) {
    await t.test(
      view ? "登录拖动回弹" : "门户链接拖动与步骤展开",
      async (t) => {
        const { page: p } = await open(t, browser, view);
        const link = p.locator(selector + "[data-glass-ready]").first();
        await link.waitFor();
        await p.waitForTimeout(650);
        const [x, y] = await center(link);
        if (!view) assert.equal(await link.getAttribute("draggable"), "false");
        await p.mouse.move(x, y);
        await p.mouse.down();
        await p.mouse.move(x + 12, y + 120, { steps: 8 });
        await p.waitForTimeout(260);
        assert.ok((await center(link))[1] - y > 2);
        await p.mouse.up();
        await p.waitForTimeout(1050);
        assert.ok(Math.abs((await center(link))[1] - y) < 1);
        if (!view) {
          const steps = p.locator("ol li[data-glass-host]");
          assert.equal(await steps.count(), 4);
          const next = steps.nth(1);
          const canvas = await next.locator("canvas").elementHandle();
          await next.locator("button").click();
          await p.waitForTimeout(420);
          assert.equal(
            await next.locator("button").getAttribute("aria-expanded"),
            "true",
          );
          assert.ok(await canvas.evaluate((el) => el.isConnected));
        }
      },
    );
  }

  await t.test("鼠标完整退场，Esc 恢复焦点，行菜单按需绘制", async (t) => {
    const { page: p } = await open(t, browser, "users/");
    const table = p.locator("main table");
    const action = table.locator("[aria-haspopup=menu]").first();
    await action.waitFor();
    assert.equal(await table.locator("canvas").count(), 0);
    const panel = await popup(p, action);
    assert.equal(await table.locator("canvas").count(), 1);
    await p.mouse.click(650, 80);
    await p
      .locator("[data-glass-popup][data-ending-style] [data-glass-hold]")
      .waitFor({ state: "attached" });
    await panel.waitFor({ state: "detached" });
    await table.locator("canvas").waitFor({ state: "detached" });
    const size = p
      .locator("main button[data-glass-anchor][aria-haspopup=menu]")
      .first();
    await popup(p, size);
    assert.ok(
      (await panel.locator("[role=menuitemradio][data-glass-item]").count()) >
        1,
    );
    await p.keyboard.press("Escape");
    await panel.waitFor({ state: "detached" });
    assert.ok(await size.evaluate((el) => document.activeElement === el));
  });

  await t.test("昵称组合输入、清除、保存防重与成功反馈", async (t) => {
    const { page: p, writes } = await open(t, browser, "profile/");
    const nick = p.locator("#profile-name");
    const clear = p.locator("button[data-glass-drop]");
    await clear.waitFor();
    await nick.fill("小月");
    await nick.dispatchEvent("compositionstart");
    await p
      .locator("button[data-glass-drop][aria-hidden=true]")
      .waitFor({ state: "attached" });
    await nick.dispatchEvent("compositionend");
    await clear.click();
    assert.equal(await nick.inputValue(), "");
    assert.ok(await nick.evaluate((el) => document.activeElement === el));
    await nick.fill("小月");
    const save = p.locator("button[data-glass-host][aria-busy]");
    await save.evaluate((el) => {
      el.click();
      el.click();
    });
    await save.locator("[data-glass-in]").waitFor();
    assert.ok(await save.isDisabled());
    await p.locator("button[aria-busy=false][aria-disabled=true]").waitFor();
    assert.equal(await save.innerText(), "已保存");
    assert.deepEqual(writes, ["user"]);
  });

  for (const collapsed of [false, true]) {
    const state = collapsed ? "折叠" : "展开";
    await t.test(`侧栏${state}时账户弹层保留入口且不挤压主体`, async (t) => {
      const { page: p } = await open(t, browser, "users/", {
        setup: collapsed
          ? () => localStorage.setItem("sidebar-collapsed", "true")
          : undefined,
      });
      const account = p.locator(
        "[data-slot=sidebar-footer] [data-slot=popover-trigger]",
      );
      const layout = () =>
        account.evaluate((el) => {
          const avatar = el.querySelector("[data-slot=avatar]");
          return {
            avatarVisible:
              avatar.checkVisibility({ opacityProperty: true }) &&
              !getComputedStyle(avatar).filter.includes("opacity(0)"),
            mainWidth: document.querySelector("main").clientWidth,
            pageHeight: document.documentElement.scrollHeight,
          };
        });
      const before = await layout();
      assert.ok(before.avatarVisible);
      const panel = await popup(p, account);
      assert.deepEqual(await layout(), before);
      assert.equal(await panel.locator("[role=radiogroup]").count(), 2);
      await p.keyboard.press("Escape");
      await panel.waitFor({ state: "detached" });
      assert.deepEqual(await layout(), before);
      assert.ok(await account.evaluate((el) => document.activeElement === el));
    });
  }
  for (const collapsed of [false, true]) {
    const state = collapsed ? "折叠" : "展开";
    await t.test(`侧栏${state}时账户弹层两套主题尺寸与间距一致`, async (t) => {
      const measure = async (theme) => {
        const { page: p } = await open(t, browser, "users/", {
          theme,
          setup: collapsed
            ? () => localStorage.setItem("sidebar-collapsed", "true")
            : undefined,
        });
        const account = p.locator(
          "[data-slot=sidebar-footer] [data-slot=popover-trigger]",
        );
        await account.click();
        const panel = p.locator("[data-slot=popover-content]");
        await panel.waitFor();
        await p.waitForFunction(() => {
          const panel = document.querySelector("[data-slot=popover-content]");
          if (!panel) return false;
          const list = panel.querySelector("[data-glass-list]");
          return (
            !list ||
            (getComputedStyle(list).opacity === "1" &&
              panel.querySelector("canvas")?.width > 0)
          );
        });
        const geometry = await account.evaluate((trigger, collapsed) => {
          const panel = document.querySelector("[data-slot=popover-content]");
          const t = trigger.getBoundingClientRect();
          const b = panel.getBoundingClientRect();
          return {
            width: +b.width.toFixed(2),
            height: +b.height.toFixed(2),
            gap: +(collapsed ? b.left - t.right : t.top - b.bottom).toFixed(2),
            radius: getComputedStyle(panel).borderRadius,
          };
        }, collapsed);
        await p.keyboard.press("Escape");
        await panel.waitFor({ state: "detached" });
        await p.close();
        return geometry;
      };
      const anthropic = await measure("anthropic");
      const moonshot = await measure("moonshot");
      assert.deepEqual(anthropic, moonshot);
      assert.equal(anthropic.gap, 12);
      assert.equal(anthropic.radius, "16px");
    });
  }
  await t.test("计划任务拖动、锁定和失败回滚", async (t) => {
    const { page: p, writes } = await open(t, browser, "cron/");
    const controls = p.locator("main [role=switch]");
    const toggle = controls.nth(1);
    await toggle.locator("[data-painted]").waitFor();
    assert.ok(await controls.first().isDisabled());
    const [x, y] = await center(toggle);
    await p.mouse.move(x - 13, y);
    await p.mouse.down();
    await p.mouse.move(x + 13, y, { steps: 5 });
    await p.mouse.up();
    await p
      .locator(
        "[role=switch][aria-label=testing][aria-checked=true][data-disabled]",
      )
      .waitFor();
    await p
      .locator(
        "[role=switch][aria-label=testing][aria-checked=false]:not([data-disabled])",
      )
      .waitFor();
    assert.deepEqual(writes, ["cron"]);
  });

  await t.test("Demo 多选键盘操作与画布更新", async (t) => {
    const { page: p, writes } = await open(t, browser, "demo/");
    const first = p.locator("main [role=checkbox]").first();
    const canvas = first.locator("[data-painted]");
    await canvas.waitFor();
    const before = await canvas.evaluate((el) => el.toDataURL());
    await first.focus();
    await p.keyboard.press("Space");
    assert.equal(await first.getAttribute("aria-checked"), "true");
    await p.waitForTimeout(450);
    assert.ok(
      await canvas.evaluate((el, before) => el.toDataURL() !== before, before),
    );
    assert.deepEqual(writes, []);
  });

  await t.test("375px 触控仅增强局部，关闭日历保持选择", async (t) => {
    const { page: p } = await open(t, browser, "sessions/", { touch: true });
    assert.equal(
      await p.locator("html").getAttribute("data-motion-tier"),
      "lite",
    );
    const group = p.locator("main [role=radiogroup][data-glass-host]").first();
    const first = group.locator("[role=radio]").first();
    await first.tap();
    await group.locator("[role=radio][aria-checked=true]").first().waitFor();
    const date = p
      .locator("main button[aria-pressed][aria-haspopup=dialog]")
      .first();
    await date.tap();
    const calendar = p.locator("[data-slot=popover-content]");
    await calendar.waitFor();
    await p.waitForTimeout(400);
    assert.ok(
      await calendar.evaluate(
        (el) =>
          el.scrollWidth <= el.clientWidth &&
          document.body.scrollWidth <= innerWidth,
      ),
    );
    await p.keyboard.press("Escape");
    await calendar.waitFor({ state: "detached" });
    assert.equal(await first.getAttribute("aria-checked"), "true");
    await date.tap();
    const days = calendar.locator("button[data-day]");
    await days.nth(10).tap();
    await days.nth(14).tap();
    assert.equal(await date.getAttribute("aria-pressed"), "false");
    await calendar.getByRole("button", { name: "应用" }).tap();
    await calendar.waitFor({ state: "detached" });
    assert.equal(await date.getAttribute("aria-pressed"), "true");
    assert.equal(await group.locator('[aria-checked="true"]').count(), 0);
  });

  await t.test("分享日期、失败重试与链接结果", async (t) => {
    const { page: p, writes } = await open(
      t,
      browser,
      "sessions/detail/?id=44",
    );
    const trigger = p.getByRole("button", { name: "分享会话" });
    await trigger.click();
    const dialog = p.locator("[data-slot=dialog-content]");
    await dialog.locator("[data-glass-ready]").first().waitFor();
    await dialog.getByRole("radio").last().click();
    await dialog.locator("button[aria-haspopup=dialog]").click();
    await p.locator("[data-slot=popover-content]").waitFor();
    await p.keyboard.press("Escape");
    await dialog.getByRole("radio").first().click();
    const create = dialog.locator("button[aria-busy]");
    await create.evaluate((el) => {
      el.click();
      el.click();
    });
    await dialog.getByRole("button", { name: "重试" }).waitFor();
    assert.deepEqual(writes, ["session/share"]);
    await create.click();
    assert.equal(
      await dialog.locator("input[readonly]").inputValue(),
      origin + "/web/share/?id=test-share",
    );
    assert.deepEqual(writes, ["session/share", "session/share"]);
    await p.keyboard.press("Escape");
    await dialog.waitFor({ state: "detached" });
  });

  await t.test("模型过滤可清空", async (t) => {
    const { page: p } = await open(t, browser, "dataset/");
    const input = p
      .locator("[data-glass-host] input[data-slot=input-group-control]")
      .first();
    await input.fill("Model-8");
    assert.equal(await p.locator("main [role=checkbox]").count(), 1);
    await p.locator("button[data-glass-drop]").click();
    assert.equal(await p.locator("main [role=checkbox]").count(), 10);
    assert.ok(await input.evaluate((el) => document.activeElement === el));
  });

  await t.test("门户主 CTA 用 Sweep 进入登录页，修饰键不拦截", async (t) => {
    const { page: p } = await open(t, browser, "", { theme: "moonshot" });
    const cta = p.locator('main a[href*="/login"]').first();
    await cta.waitFor();
    const modifiedPrevented = await cta.evaluate((el) => {
      const event = new MouseEvent("click", {
        bubbles: true,
        cancelable: true,
        metaKey: true,
      });
      el.dispatchEvent(event);
      return event.defaultPrevented;
    });
    assert.equal(modifiedPrevented, false);
    await p.waitForTimeout(150);
    assert.equal(new URL(p.url()).pathname, "/web/");
    await cta.click();
    await p.waitForURL("**/web/login/");
    await p.locator("h2", { hasText: "欢迎回来" }).waitFor();
    await p.waitForFunction(() => !document.documentElement.hasAttribute("data-sweep"));
    assert.equal(await p.locator("html[data-sweep]").count(), 0);
  });

  await t.test("小窗被拦截时用 Sweep 交接离站，回调返回后可滑入控制台", async (t) => {
    const { page: p } = await open(t, browser, "login/", {
      theme: "moonshot",
      setup: () => { window.open = () => null; },
    });
    await p
      .locator("button")
      .filter({ hasText: "GitHub" })
      .first()
      .click();
    await p.locator("[data-login-handoff]").waitFor();
    await p.waitForURL("**/web/callback/**");
    await p.locator("[data-login-complete]").waitFor();
    assert.equal(await p.locator("[data-login-handoff]").count(), 0);
    assert.notEqual(new URL(p.url()).search, "?code=test-code&state=provider:github:test");
    assert.ok(!new URL(p.url()).search.includes("code="));
    const slider = p.locator('[data-login-complete] [role="slider"]');
    await slider.waitFor();
    await slider.focus();
    await p.keyboard.press("End");
    await p.waitForURL("**/web/dashboard/");
    await p.waitForFunction(() => !document.documentElement.hasAttribute("data-sweep"));
  });

  for (const [name, options] of [
    ["Anthropic 普通滑块", { theme: "anthropic" }],
    ["减少动态效果", { theme: "moonshot", reducedMotion: "reduce" }],
  ]) {
    await t.test(name + "下降级滑块可键盘滑入控制台", async (t) => {
      const { page: p } = await open(
        t,
        browser,
        "callback/?code=test-code&state=provider:github:test",
        options,
      );
      await p.locator("[data-login-complete]").waitFor();
      const slider = p.locator('[data-login-complete] [role="slider"]');
      await slider.focus();
      await p.keyboard.press("End");
      await p.waitForURL("**/web/dashboard/");
      await p.waitForFunction(() => !document.documentElement.hasAttribute("data-sweep"));
      assert.equal(await p.locator("html[data-sweep]").count(), 0);
    });
  }

  for (const [name, options] of [
    ["日间主题", { theme: "anthropic" }],
    ["减少动态效果", { reducedMotion: "reduce" }],
    ["强制颜色", { forcedColors: "active" }],
    [
      "禁用 WebGL",
      {
        setup: () => {
          const get = HTMLCanvasElement.prototype.getContext;
          HTMLCanvasElement.prototype.getContext = function (type, ...args) {
            return type === "webgl2" ? null : get.call(this, type, ...args);
          };
        },
      },
    ],
  ])
    await t.test(name + "下保留普通控件", async (t) => {
      const { page: p } = await open(t, browser, "profile/", options);
      const input = p.locator("#profile-name");
      await input.fill("普通昵称");
      await p.waitForTimeout(300);
      assert.equal(await input.inputValue(), "普通昵称");
      assert.equal(
        await p.locator("[data-glass-host],[data-glass-control]").count(),
        0,
      );
      assert.ok(await p.locator("button[aria-busy]").first().isEnabled());
    });
});
