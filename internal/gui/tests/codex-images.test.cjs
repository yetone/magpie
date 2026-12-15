// Run with Node's test runner and Playwright on the module path; see README.md.
// Codex's "Codex image generation" (kaitalinq on Discord: Codex's image
// tool spent the ChatGPT account's image allowance while the turns went to
// a relay), under the Codex sheet's Advanced: by default the ChatGPT
// accounts, as before; the app's menu (no
// native select) offers the session's provider and the image models
// Settings › Models › Images offers, not the chat models; a pick posts
// settings/codex-images on its own, a refusal is said and the row keeps what
// it had, and no click scrolls the Agents page. Every language, Chromium and
// WebKit, narrow and wide; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, agentRow, openAgentSettings } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function settingsPayload(over) {
  return {
    theme: "light", lang: "en", tray: "panel", quotaLeft: false, currency: "usd",
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], workbuddyCheckins: [], lanURLs: [],
    imageGenModels: [
      { id: "relay/gpt-image-2.6-sunburst", name: "GPT Image 2.6 Sunburst", provider: "relay", providerName: "Relay", icon: "openai" },
      { id: "group/draw", name: "draw", provider: "", providerName: "Routing groups" },
    ],
    titleModels: [{ id: "deepseek/deepseek-v4-flash", name: "DeepSeek V4 Flash", provider: "deepseek", providerName: "DeepSeek", icon: "deepseek" }],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...over,
  };
}

function server(lang, posted, over) {
  let cur = settingsPayload({ lang, ...over });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [agentRow("codex", "Codex"), agentRow("claude", "Claude Code"), agentRow("pi", "Pi")], profiles: [], settings: { lang, theme: "light" }, fx: cur.fx });
    if (url.pathname === "/api/settings/codex-images") {
      const body = req.postDataJSON();
      posted.push(["codex-images", body]);
      if (body.model === "group/draw") return route.fulfill({ status: 400, json: { error: "no image model group/draw for Codex's image generation" } });
      cur = { ...cur, codexImages: body.model };
      return json(cur);
    }
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") posted.push(["settings", req.postDataJSON()]);
      return json(cur);
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try {
      await route.fulfill({ body: await fs.readFile(file), contentType });
    } catch {
      await route.fulfill({ status: 404, body: "" });
    }
  };
}

// the words as i18n.js has them
const want = {
  en: { name: "Codex image generation", own: "ChatGPT accounts", session: "Same as the session" },
  zh: { name: "Codex 生图", own: "ChatGPT 账号", session: "跟随当前会话" },
  "zh-TW": { name: "Codex 生圖", own: "ChatGPT 帳號", session: "跟隨目前工作階段" },
  ja: { name: "Codex の画像生成", own: "ChatGPT アカウント", session: "セッションと同じ" },
  de: { name: "Codex-Bildgenerierung", own: "ChatGPT-Konten", session: "Wie die Sitzung" },
};
const view = (page) => page.locator("#view-agents").evaluate((v) => v.scrollTop);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [400, 1000]) {
    for (const lang of Object.keys(want)) {
      test(`${engine} ${width}px ${lang}: Codex's image tool draws where Codex's settings say`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 520 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posted = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posted));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-codex-images.png`) });
          }
          await browser.close();
        });
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=agents");
        await openAgentSettings(page);
        const row = page.locator("#codexImagesRow");
        const pick = page.locator("#codexImagesPick button");
        // seldom changed: folded under the sheet's Advanced, shut while unset
        const fold = page.locator('.row.agent[data-id="codex"] .own-fields');
        await fold.waitFor();
        assert.equal(await fold.evaluate((d) => d.open), false, "Advanced shut while nothing is set");
        assert.equal(await fold.locator("#codexImagesRow").count(), 1, "the row is under Advanced");
        assert.equal(await row.isVisible(), false, "folded away by default");
        await fold.locator("summary").click();
        await pick.waitFor();
        assert.equal(await row.locator("select").count(), 0, "no native select");
        assert.equal((await row.locator(".name").textContent()).trim(), want[lang].name);
        assert.equal((await pick.textContent()).trim(), want[lang].own, "the ChatGPT accounts by default, as before");
        assert.equal(await row.locator(".sub").count(), 0, "the row says its name alone");
        // the row and its button inside the sheet, not cut at a narrow width
        const box = await row.boundingBox(), b = await pick.boundingBox();
        assert(b.x >= box.x && b.x + b.width <= box.x + box.width + 1, `the button fits its row at ${width}px`);
        // scrolled by a wheel till the row is up the view, so a click that
        // moved the page would show
        const vb = await page.locator("#view-agents").boundingBox();
        await page.mouse.move(vb.x + vb.width / 2, vb.y + vb.height / 2);
        const top = () => pick.evaluate((e) => e.getBoundingClientRect().top);
        for (let i = 0; i < 60 && (await top()) > 200; i++) { await page.mouse.wheel(0, 100); await page.waitForTimeout(30); }
        const before = await view(page);
        assert(before > 0, "the agents list must scroll to the row");

        const choose = async (text) => {
          await pick.click();
          await page.locator("#pop:not([hidden]) #list li").first().waitFor();
          await page.locator("#list li:not(.group)").filter({ hasText: text }).first().click();
        };
        // the menu: the ChatGPT accounts, the session's, and image models only
        await pick.click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        const items = (await page.locator("#list li:not(.group)").allTextContents()).join("|");
        for (const s of [want[lang].own, want[lang].session, "GPT Image 2.6 Sunburst", "draw"]) assert(items.includes(s), `${s} in ${items}`);
        assert(!items.includes("DeepSeek V4 Flash"), "a chat model isn't offered to draw");
        await page.locator("#list li:not(.group)").filter({ hasText: "GPT Image 2.6 Sunburst" }).first().click();
        await page.locator("#codexImagesPick button", { hasText: "GPT Image 2.6 Sunburst" }).waitFor();
        assert.deepEqual(posted, [["codex-images", { model: "relay/gpt-image-2.6-sunburst" }]]);

        // refused: the row keeps the model it had
        await choose("draw");
        await page.waitForTimeout(300);
        assert.deepEqual(posted.at(-1), ["codex-images", { model: "group/draw" }]);
        assert.match(await pick.textContent(), /GPT Image 2\.6 Sunburst/, "a refused pick changed the row");

        // the conversation's provider
        await choose(want[lang].session);
        await page.locator("#codexImagesPick button", { hasText: want[lang].session }).waitFor();
        assert.deepEqual(posted.at(-1), ["codex-images", { model: "session" }]);

        // and back to the ChatGPT accounts
        await choose(want[lang].own);
        await page.locator("#codexImagesPick button", { hasText: want[lang].own }).waitFor();
        assert.deepEqual(posted.at(-1), ["codex-images", { model: "" }]);
        await page.waitForTimeout(300);
        assert.equal(await view(page), before, "the picks scrolled the page");
        assert(!posted.some(([k]) => k === "settings"), "set on its own, not with the other preferences");
        assert.deepEqual(errors, []);
      });
    }
  }
}

// set away from the ChatGPT accounts: Advanced opens on it, so what is set
// shows
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Advanced is open while Codex's images go elsewhere`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 1000, height: 520 }, reducedMotion: "reduce" });
    page.setDefaultTimeout(5000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", server("en", [], { codexImages: "session" }));
    await watchSettingsReads(page);
    await page.goto("http://magpie.test/?view=agents");
    await openAgentSettings(page);
    const fold = page.locator('.row.agent[data-id="codex"] .own-fields');
    await fold.waitFor();
    assert.equal(await fold.evaluate((d) => d.open), true);
    await page.locator("#codexImagesPick button", { hasText: "Same as the session" }).waitFor();
    assert.deepEqual(errors, []);
  });
}
