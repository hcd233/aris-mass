// 由 TestAgentBrowserResume 启动。只有这个 Node 子进程经标准输入输出控制本机夹具。
const assert = require("node:assert/strict");
const { existsSync, readFileSync, writeFileSync, renameSync, unlinkSync } = require("node:fs");
const { join } = require("node:path");
const { createInterface } = require("node:readline");
const { setTimeout: delay } = require("node:timers/promises");
const { launchBrowser, missingBrowser } = require("./chromium.cjs");

const lines = createInterface({ input: process.stdin });
const replies = lines[Symbol.asyncIterator]();
async function signal(op) {
  if (op) process.stdout.write(op + "\n");
  const { value } = await replies.next();
  return JSON.parse(value);
}

const selectionKey = "aris.agent.selection.v1.1";
const agent = "/api/web/v1/agent/";
const answer = "重连时跳过了离线期间的消息。";
const question = "重连为什么会丢消息？";
const secondQuestion = "断网期间还能接着读吗？";
const viewport = "[data-slot=message-scroller-viewport]";
const errors = [];
let config;

async function openContext(browser) {
  const { origin, owner } = config;
  const localStorage = [
    { name: "access_token", value: owner },
    { name: "locale", value: "zh" },
  ];
  const context = await browser.newContext({
    locale: "zh-CN",
    reducedMotion: "reduce",
    storageState: { cookies: [], origins: [{ origin, localStorage }] },
  });
  context.setDefaultTimeout(12000);
  context.on("response", (response) => {
    if (response.status() >= 400) {
      const path = new URL(response.url()).pathname;
      errors.push(`${response.request().method()} ${path} ${response.status()}`);
    }
  });
  await context.route("**/*", (route) =>
    new URL(route.request().url()).origin === origin ? route.continue() : route.abort(),
  );
  return context;
}

async function open(context) {
  const page = await context.newPage();
  const posts = [];
  const streams = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("request", (req) => {
    const { pathname, searchParams } = new URL(req.url());
    if (pathname === agent + "task" && req.method() === "POST") posts.push(req.postDataJSON());
    if (pathname === agent + "task/stream") streams.push(Object.fromEntries(searchParams));
  });
  const response = await page.goto(config.origin + "/web/agent/connections/");
  assert.equal(response.status(), 200);
  await page.locator("[data-level=device]").waitFor();
  return { page, posts, streams };
}

async function get(path) {
  const response = await fetch(config.origin + agent + path, {
    headers: { Authorization: "Bearer " + config.owner, Connection: "close" },
  });
  assert.equal(response.status, 200);
  return response.json();
}

async function waitFor(check, description) {
  const end = Date.now() + 18000;
  do {
    if (await check()) return;
    await delay(100);
  } while (Date.now() < end);
  assert.fail(description);
}

async function start(codexStatus = "ready") {
  await signal("start");
  await waitFor(async () => {
    const [machine] = (await get("machine/list")).machines;
    const status = (name) => machine.harnesses.find((h) => h.harness === name)?.status;
    return machine.online && status("codex") === codexStatus && status("pi") === "ready";
  }, "未收到预期的工具清单");
}

async function stored(page) {
  const storage = await page.evaluate(() => ({ ...localStorage }));
  const value = JSON.parse(storage[selectionKey]);
  assert.deepEqual(Object.keys(value).sort(), [
    "harness",
    "machineId",
    "sessionId",
    "taskId",
    "workspaceId",
  ]);
  assert.deepEqual(
    Object.keys(storage).filter((k) => k.startsWith("aris.agent.")),
    [selectionKey],
  );
  assert.doesNotMatch(
    JSON.stringify(storage),
    /重连|草稿|原名|新会话|断网|\.codex|\.pi\/|\/project|停机|归档/,
  );
  return value;
}

async function choose(page, level, label) {
  await page.locator("[data-level=" + level + "]").click();
  const choices = page.locator("[data-panel=" + level + "] [data-choice]");
  await (label ? choices.filter({ hasText: label }) : choices).click();
  await page.locator("[data-panel]").waitFor({ state: "hidden" });
}

async function original(page, harness) {
  await choose(page, "device");
  await choose(page, "harness", harness === "codex" ? "Codex" : "Pi");
  await choose(page, "session", "原名");
  await complete(page);
  const body = await page.locator(viewport).innerText();
  assert.match(body, /当前回复/);
  assert.doesNotMatch(body, /私有|不可见摘要|放弃的分支/);
  const saved = await stored(page);
  assert.equal(saved.harness, harness);
  assert.match(saved.sessionId, /^[a-f0-9]{64}$/);
  return saved;
}

async function submit(page, text, action = "send") {
  await page.locator("textarea").fill(text);
  const request = page.waitForRequest(
    (r) =>
      r.url() === config.origin + agent + "task" &&
      r.method() === "POST" &&
      r.postDataJSON().action === action,
  );
  await page.getByRole("button", { name: "发送", exact: true }).click();
  const task = (await request).postDataJSON();
  assert.equal(task.text, text);
  return task.taskId;
}

async function complete(page) {
  await page.getByText("已是最新消息", { exact: true }).waitFor();
}

async function paused(page, text) {
  await signal("hold");
  const id = await submit(page, text);
  await page.locator(viewport).getByText("重连时", { exact: true }).waitFor();
  assert.equal((await stored(page)).taskId, id);
  return id;
}

async function running(id) {
  const { task } = await get("task?id=" + id);
  assert.deepEqual([task.state, task.lastSeq], ["running", 3]);
  assert.match(await signal("status"), /本机 Agent 运行中/);
}

async function finish(id) {
  await signal("release");
  await waitFor(async () => {
    const { task } = await get("task?id=" + id);
    return task.state === "succeeded" && task.lastSeq === 5;
  }, "工具未在读者离开后完成");
}

async function checkAnswer(page, text) {
  const messages = page.locator(viewport + " [data-slot=message-scroller-item]");
  const last = messages.last().getByText(answer, { exact: true });
  await last.waitFor();
  assert.equal(await messages.filter({ hasText: text }).count(), 1);
  assert.equal(await messages.nth(-2).getByText(text, { exact: true }).count(), 1);
}

async function resume(browser, harness) {
  const primary = await openContext(browser);
  const first = await open(primary);
  const seed = await original(first.page, harness);
  const id = await paused(first.page, question);
  await first.page.close();
  await running(id);
  await finish(id);

  const reopened = await open(primary);
  await complete(reopened.page);
  await checkAnswer(reopened.page, question);
  assert.deepEqual(reopened.streams[0], { id, after: "0" });
  assert.deepEqual(await stored(reopened.page), { ...seed, taskId: id });
  await reopened.page.close();
  console.error(harness, "关页后继续生成，重开从 0 恢复");

  const secondary = await openContext(browser);
  const second = await open(secondary);
  await original(second.page, harness);
  const next = await paused(second.page, secondQuestion);
  // 离线模拟会拒绝新请求，另断开已有 HTTP 连接，确保真实流立即中断。
  await secondary.setOffline(true);
  await signal("disconnect");
  await second.page.getByText("连接中断，正在补取回复", { exact: true }).waitFor();
  await running(next);
  await finish(next);
  await secondary.setOffline(false);
  await complete(second.page);
  await checkAnswer(second.page, secondQuestion);
  assert.deepEqual(
    second.streams.filter((s) => s.id === next).map((s) => s.after),
    ["0", "3"],
  );
  assert.equal(second.posts.filter((p) => p.action === "send").length, 1);
  const history = second.posts.at(-1);
  assert.equal(history.action, "history");
  await secondary.close();
  console.error(harness, "断开真实流后从 3 续读");

  await signal("stop");
  const offline = await open(primary);
  await checkAnswer(offline.page, secondQuestion);
  await offline.page.getByText(/设备离线，上次在线时间/).waitFor();
  assert.ok(await offline.page.locator("textarea").isDisabled());
  assert.deepEqual(offline.streams, [{ id: next, after: "0" }]);
  assert.deepEqual(await stored(offline.page), { ...seed, taskId: next });
  assert.deepEqual(offline.posts, []);
  await offline.page.close();
  for (const key of [next, history.taskId]) {
    await signal("expire " + key);
    assert.equal((await get("task?id=" + key)).error.code, 10003);
  }
  const expired = await open(primary);
  await expired.page.getByText("设备离线，暂无可回放的消息。请重新连接设备。").waitFor();
  assert.deepEqual(expired.streams, []);
  assert.deepEqual(expired.posts, []);
  await expired.page.close();
  await start();
  const reader = await open(primary);
  await complete(reader.page);
  await checkAnswer(reader.page, secondQuestion);
  assert.deepEqual(
    reader.posts.map((p) => p.action),
    ["history"],
  );
  assert.notEqual(reader.posts[0].taskId, history.taskId);
  console.error(harness, "离线按最新任务恢复，回放过期后重读本机");
  return { ...reader, seed };
}

function nativeFiles(harness, id) {
  assert.match(id, /^[a-z0-9]+$/);
  const pi = harness === "pi";
  return {
    source: pi
      ? join(config.home, ".pi/sessions", id + ".jsonl")
      : join(config.home, ".codex", id + ".json"),
    archive: pi
      ? join(config.home, ".pi/sessions.aris-archive", id + ".jsonl")
      : join(config.home, ".codex", id + ".archived"),
  };
}

function nativeMessages(harness, raw) {
  if (harness === "codex") {
    const { thread, turns } = JSON.parse(raw);
    return {
      title: thread.name,
      messages: turns
        .reverse()
        .flatMap(({ items: [user, assistant] }) => [user.content[0].text, assistant.text]),
    };
  }
  const entries = raw
    .trim()
    .split("\n")
    .map((line) => JSON.parse(line));
  return {
    title: entries.findLast((e) => e.type === "session_info")?.name,
    messages: entries
      .filter((e) => e.type === "message")
      .map(({ message }) => (message.role === "user" ? message.content : message.content[0].text)),
  };
}

async function menuAction(page, row, name) {
  await row.hover();
  await row.locator("[aria-haspopup=menu]").click();
  await page.getByRole("menuitem", { name, exact: true }).click();
}

async function confirmArchive(page, row, title, confirm) {
  await menuAction(page, row, "删除");
  const dialog = page.getByRole("alertdialog");
  const body = await dialog.innerText();
  assert.ok(body.includes(title) && body.includes("/project") && body.includes("本机归档"));
  await dialog.getByRole("button", { name: confirm ? "确认删除" : "取消" }).click();
  await dialog.waitFor({ state: "hidden" });
}

async function manage({ page, posts, seed }, harness) {
  const title = harness + " 新标题";
  const menu = page.locator("[data-level=session]");
  await menu.click();
  await page.locator('[data-panel=session] button[aria-label*="/project"]').click();
  await page.getByText("发送第一条消息，开始新会话").waitFor();
  const create = await submit(page, "新会话第一问", "create");
  const beforeCreate = Date.now();
  await complete(page);
  console.error("新建耗时", Date.now() - beforeCreate);
  await checkAnswer(page, "新会话第一问");
  const selection = await stored(page);
  assert.equal(selection.taskId, create);
  assert.match(selection.sessionId, /^[0-9a-f]{64}$/);
  assert.notEqual(seed.sessionId, selection.sessionId);
  const follow = await submit(page, "新会话第二问");
  await complete(page);
  await checkAnswer(page, "新会话第二问");
  assert.deepEqual(await stored(page), { ...selection, taskId: follow });

  await menu.click();
  const row = page.locator('[data-session-row="' + selection.sessionId + '"]');
  await menuAction(page, row, "重命名");
  const field = row.getByRole("textbox", { name: "会话名称" });
  await field.fill(title);
  await field.press("Enter");
  await row.getByText(title, { exact: true }).waitFor();
  await page.locator("header h2").getByText(title, { exact: true }).waitFor();
  const { ID } = (await signal("calls")).at(-1);
  const { source, archive } = nativeFiles(harness, ID);
  const raw = readFileSync(source, "utf8");
  assert.deepEqual(nativeMessages(harness, raw), {
    title,
    messages: ["新会话第一问", answer, "新会话第二问", answer],
  });
  const count = posts.length;
  await confirmArchive(page, row, title, false);
  assert.equal(posts.length, count);
  assert.equal(readFileSync(source, "utf8"), raw);
  assert.ok(!existsSync(archive));

  await page.locator('[data-session-row="' + seed.sessionId + '"] [data-choice]').click();
  await complete(page);
  const current = await paused(page, "归档时继续生成");
  const draft = "这条草稿不应改变";
  await page.locator("textarea").fill(draft);
  await menu.click();
  await confirmArchive(page, row, title, true);
  await row.waitFor({ state: "detached" });
  const task = posts.at(-1);
  assert.equal(task.action, "archive");
  assert.equal((await get("task?id=" + task.taskId)).task.state, "succeeded");
  assert.equal((await get("task?id=" + follow)).error.code, 10003);
  assert.ok(!existsSync(source));
  assert.equal(readFileSync(archive, "utf8"), raw);
  await running(current);
  assert.equal(await page.locator("textarea").inputValue(), draft);
  assert.deepEqual(await stored(page), { ...seed, taskId: current });
  await page.keyboard.press("Escape");
  await finish(current);
  await complete(page);
  await checkAnswer(page, "归档时继续生成");
  assert.equal(await page.locator("textarea").inputValue(), draft);
  console.error(harness, "原生新建、续写、改名、取消与归档，当前任务和草稿独立");
  return { source, archive, raw, title };
}

async function interrupt({ page }, harness, { source, archive, raw, title }) {
  const task = await paused(page, "停机后不要重发");
  await running(task);
  await signal("stop");
  await signal("release");
  const summary = (await get("task?id=" + task)).task;
  assert.deepEqual([summary.state, summary.reason], ["interrupted", "interrupted"]);
  await page.reload();
  await page.getByText(/设备离线，上次在线时间/).waitFor();
  await page
    .getByText(/任务已中断，请核对本机结果/)
    .first()
    .waitFor();
  assert.ok(await page.locator("textarea").isDisabled());
  // 只在停机后将夹具按原相对路径恢复。实机 Codex 由原生归档功能管理。
  assert.ok(!existsSync(source));
  renameSync(archive, source);
  assert.equal(readFileSync(source, "utf8"), raw);
  await start();
  await page.reload();
  await page
    .getByText(/任务已中断，请核对本机结果/)
    .first()
    .waitFor();
  await page.locator("textarea:enabled").waitFor();
  await checkAnswer(page, "归档时继续生成");
  const calls = (await signal("calls")).filter(
    (p) => p.Harness === harness && p.Text === "停机后不要重发",
  );
  assert.equal(calls.length, 1);
  await choose(page, "session", title);
  await complete(page);
  await checkAnswer(page, "新会话第二问");
  console.error(harness, "在途任务中断，重启未重发，恢复文件后原生历史可读");
}

async function degraded(browser) {
  await signal("stop");
  const damaged = join(config.home, ".codex", "broken.json");
  writeFileSync(damaged, "{", { flag: "wx" });
  try {
    await start("degraded");
    const context = await openContext(browser);
    const { page, posts } = await open(context);
    await choose(page, "device");
    await choose(page, "harness", "Codex");
    await page.locator("[data-level=session]").click();
    const panel = page.locator("[data-panel=session]");
    await panel.getByText("同步失败，正在显示上次清单").waitFor();
    await panel.locator("[data-choice]").filter({ hasText: "codex 新标题" }).click();
    await page.locator("textarea:disabled").waitFor();
    await page.getByText("仅可查看已保存的回复", { exact: true }).first().waitFor();
    assert.deepEqual(posts, []);
    await choose(page, "harness", "Pi");
    await choose(page, "session", "原名");
    await checkAnswer(page, "归档时继续生成");
    assert.deepEqual(
      posts.map((p) => [p.harness, p.action]),
      [["pi", "history"]],
    );
    await context.close();
    console.error("扫描失败保留清单，另一工具正常");
  } finally {
    await signal("stop");
    unlinkSync(damaged);
    await start();
  }
}

async function switchAccount(browser) {
  const context = await openContext(browser);
  const { page, posts, streams } = await open(context);
  await choose(page, "device");
  await choose(page, "harness", "Pi");
  // 延迟交付已从真实 API 收到的摘要，刻意在退出时越过网络层的取消。
  await page.evaluate(() => {
    const text = Response.prototype.text;
    Response.prototype.text = async function () {
      const body = await text.call(this);
      if (this.url.includes("/agent/task/latest?")) {
        Response.prototype.text = text;
        window.previous = JSON.parse(body).task.taskId;
        await new Promise((resolve) => (window.release = resolve));
      }
      return body;
    };
  });
  await choose(page, "session", "原名");
  await page.waitForFunction(() => window.previous && window.release);
  const logout = await context.newPage();
  await logout.goto(config.origin + "/web/profile/");
  await logout.getByRole("button", { name: "账户菜单" }).click();
  await logout.getByRole("button", { name: "退出登录" }).click();
  await page.waitForFunction(
    (key) => !localStorage.getItem(key) && !localStorage.getItem("access_token"),
    selectionKey,
  );
  await page.evaluate((token) => localStorage.setItem("access_token", token), config.other);
  const admin = await open(context);
  await admin.page.getByText("aris agent stop", { exact: true }).waitFor();
  await page.evaluate(() => window.release());
  const id = await page.evaluate(() => window.previous);
  const rejected = await admin.page.evaluate(
    async (path) => {
      const response = await fetch(path, {
        headers: {
          Authorization: "Bearer " + localStorage.getItem("access_token"),
        },
      });
      return (await response.json()).error.code;
    },
    agent + "task?id=" + id,
  );
  assert.equal(rejected, 10003);
  assert.deepEqual([posts, streams, admin.posts, admin.streams], [[], [], [], []]);
  assert.equal(await page.locator("[data-slot=message-scroller-item]").count(), 0);
  const saved = await admin.page.evaluate(() =>
    Object.keys(localStorage).filter((k) => k.startsWith("aris.agent.")),
  );
  assert.deepEqual(saved, []);
  await context.close();
  console.error("账号切换后忽略迟到的真实摘要，管理员也不能读取原任务");
}

async function main() {
  config = await signal();
  let browser;
  try {
    browser = await launchBrowser();
  } catch (e) {
    if (e.code === "MODULE_NOT_FOUND" && e.message.startsWith("Cannot find module 'playwright'"))
      console.error("缺少 Playwright，请配置 NODE_PATH");
    else if (missingBrowser.test(e.message)) console.error("缺少 Chromium 或 Chrome", e.message);
    else throw e;
    process.exitCode = 77;
    return;
  }
  console.error("浏览器", browser.version());
  try {
    for (const harness of ["codex", "pi"]) {
      const reader = await resume(browser, harness);
      const archive = await manage(reader, harness);
      await interrupt(reader, harness, archive);
      await reader.page.context().close();
    }
    await degraded(browser);
    await switchAccount(browser);
    assert.deepEqual(errors, []);
  } catch (e) {
    for (const context of browser.contexts()) {
      for (const page of context.pages())
        console.error(
          await page
            .locator("body")
            .innerText()
            .catch(() => ""),
        );
    }
    throw e;
  } finally {
    await browser.close();
  }
}

main()
  .catch((e) => {
    console.error(e);
    process.exitCode = 1;
  })
  .finally(() => lines.close());
