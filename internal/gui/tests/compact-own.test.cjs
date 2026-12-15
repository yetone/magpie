// Run with Node's test runner and Playwright on the module path; see README.md.
// Every agent's Long conversations names each agent with one of its own,
// which doesn't follow it (zjy040525 on X: magpie in Docker, a gateway with
// no Agents page, and Claude Code's config kept 272000 whatever Settings ›
// General › Long conversations said, from a Claude Code Long conversations
// of its own nothing showed). Under the row a line says the agent has its
// own and what it is, and Follow this one takes it away, so every agent's
// reaches it again. No line for an agent without one. In an agent's sheet,
// Codex's own row doesn't take Claude Code's line. Five languages, wide and
// narrow, Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, agentRow, openAgentSettings } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function server(lang, { gateway = false, posts = [] } = {}) {
  let settings = {
    theme: "light", lang, tray: "panel", currency: "usd", version: "0.1.900", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], titleModels: [], workbuddyCheckins: [], lanURLs: [], redactWords: [], trayUsageEvery: 3,
    fullContext: true, agentCompacts: { claude: {}, grok: { at: 500000 } },
    ...(gateway ? { web: true, gatewayMode: "", gatewayOn: true } : {}),
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${gateway}${gateway ? ",gateway:true" : ""}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: gateway ? [] : [agentRow("codex", "Codex"), agentRow("claude", "Claude Code")], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/settings/agent-compact") {
      const body = req.postDataJSON();
      posts.push(body);
      const own = { ...(settings.agentCompacts || {}) };
      if (body.own) own[body.agent] = { at: body.at, full: body.full };
      else delete own[body.agent];
      settings = { ...settings, agentCompacts: own };
      return json(settings);
    }
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try {
      await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] });
    } catch {
      await route.fulfill({ status: 404, body: "" });
    }
  };
}

const words = {
  en: { claude: "Claude Code has its own: Compact at 272K", grok: "Grok Build CLI has its own: Compact at 500K", follow: "Follow this one" },
  zh: { claude: "Claude Code 有自己的设置：272K 时压缩", grok: "Grok Build CLI 有自己的设置：500K 时压缩", follow: "改为跟随这里" },
  "zh-TW": { claude: "Claude Code 有自己的設定：272K 時壓縮", grok: "Grok Build CLI 有自己的設定：500K 時壓縮", follow: "改為跟隨這裡" },
  ja: { claude: "Claude Code は独自の設定です：272K で圧縮", grok: "Grok Build CLI は独自の設定です：500K で圧縮", follow: "こちらに従う" },
  de: { claude: "Claude Code hat eine eigene: Bei 272K komprimieren", grok: "Grok Build CLI hat eine eigene: Bei 500K komprimieren", follow: "Dieser folgen" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const open = async (t, lang, opts, width) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", server(lang, opts));
    await watchSettingsReads(page);
    return { page, errors };
  };

  for (const lang of Object.keys(words)) {
    const w = words[lang];
    for (const width of [1100, 360]) {
      test(`${engine} ${lang} ${width}: a gateway's Long conversations names Claude Code's own, and Follow this one takes it away`, async (t) => {
        const posts = [];
        const { page, errors } = await open(t, lang, { gateway: true, posts }, width);
        await page.goto("http://magpie.test/?view=settings&tab=general");
        const row = page.locator("#setPage-general #fullContextRow");
        await row.waitFor();
        const claude = row.locator('.compact-own[data-agent="claude"]');
        await claude.waitFor();
        assert.equal((await claude.textContent()).replace(w.follow, "").trim(), w.claude);
        assert.equal((await row.locator('.compact-own[data-agent="grok"]').textContent()).replace(w.follow, "").trim(), w.grok);
        assert.equal(await row.locator('.compact-own[data-agent="codex"]').count(), 0, "no line for Codex, which has none");
        await claude.scrollIntoViewIfNeeded();
        const top = await page.evaluate(() => document.scrollingElement.scrollTop);
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "no sideways scroll");
        await claude.getByRole("button", { name: w.follow }).click();
        await claude.waitFor({ state: "detached" });
        assert.deepEqual(posts, [{ agent: "claude", own: false }]);
        assert.equal(await row.locator('.compact-own[data-agent="grok"]').count(), 1, "Grok Build's own stays");
        assert.equal(await page.evaluate(() => document.scrollingElement.scrollTop), top, "the click scrolled the page");
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: Codex's own row doesn't take Claude Code's line`, async (t) => {
    const { page, errors } = await open(t, "en", {}, 1100);
    await page.goto("http://magpie.test/?view=agents");
    await openAgentSettings(page, "codex");
    const own = page.locator('.agent-compact[data-agent="codex"]');
    await own.waitFor();
    assert.equal(await own.locator(".compact-own").count(), 0);
    assert.equal(await page.locator(".compact-own").filter({ visible: true }).count(), 0, "no line shows in Codex's sheet");
    assert.deepEqual(errors, []);
  });
}
