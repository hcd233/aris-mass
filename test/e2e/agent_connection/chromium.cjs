const missingBrowser =
  /^browserType\.launch: (?:Executable doesn't exist at |Chromium distribution 'chrome' is not found\b)/;

async function launchBrowser() {
  const { chromium } = require("playwright");
  // --only-shell 安装的无头程序和 executablePath() 指向的完整浏览器路径不同。
  try {
    return await chromium.launch({ headless: true });
  } catch (error) {
    if (!missingBrowser.test(error.message)) throw error;
    return chromium.launch({ headless: true, channel: "chrome" });
  }
}

async function background(page, hidden) {
  await page.evaluate((hidden) => {
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      value: hidden ? "hidden" : "visible",
    });
    document.dispatchEvent(new Event("visibilitychange"));
  }, hidden);
}

async function refresh(page) {
  await background(page, true);
  await background(page, false);
}

module.exports = { background, refresh, launchBrowser, missingBrowser };
