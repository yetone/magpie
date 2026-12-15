// Run with Node's test runner and Playwright on the module path; see README.md.
// YUZZ on Discord, with Codex on several computers: the account name the
// Codex app shows for magpie's provider ([model_providers.magpie]'s name,
// this computer's user's by default) is set in Codex's settings on its
// opened row, folded under Advanced (codexNameField: agent.Field Own, a
// text setting with config.toml for its file). The box holds the table's
// name as it is, one the user wrote by hand included, and shows the
// default as its placeholder when it has that one; Enter writes the name,
// empty writes the default, and Escape puts back what it had. Chromium and
// WebKit, wide and narrow, in every language; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, openAgentSettings, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const models = [{ value: "gpt-5.5", label: "GPT-5.5", ref: "openai/gpt-5.5" }];

// as /api/state sends Codex (fieldsOf, ownFields, settingOf)
function codex(value) {
  return {
    id: "codex", name: "Codex", icon: "codex-color", path: "/test/.codex/config.toml", wired: true,
    fields: [{ key: "model", label: "model", value: "gpt-5.5", options: models }],
    own: [{
      key: "account_name", label: "account name", value, options: [],
      setting: {
        type: "text", label: "Account name", default: "Ada Lovelace", advanced: true, file: "config.toml", path: "model_providers.magpie.name",
        labels: { zh: "账号名称", "zh-TW": "帳號名稱", ja: "アカウント名", de: "Kontoname" },
      },
    }],
  };
}

const settings = (lang) => ({
  theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd",
  dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
  codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
  trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
  version: "0.1.900", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
  proxyNow: "none", proxySource: "none", login: false,
  visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [], titleModels: [],
  fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
});

// the name a hand edit of config.toml left in the table
function serve(lang, posts) {
  let value = "YUZZ 的电脑";
  const state = () => ({ agents: [codex(value)], profiles: [], settings: { lang, theme: "light" } });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    if (url.pathname === "/api/set") {
      const body = req.postDataJSON();
      posts.push(body);
      // the field reads the default as empty
      value = body.value === "Ada Lovelace" ? "" : body.value;
      return json(state());
    }
    if (url.pathname === "/api/settings") return json(settings(lang));
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try {
      await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] });
    } catch {
      await route.fulfill({ status: 404, body: "" });
    }
  };
}

// the words as i18n.js and the field's labels have them
const words = {
  en: { name: "Account name", advanced: "Advanced", written: "Written in config.toml: model_providers.magpie.name", next: "Takes effect when Codex next starts" },
  zh: { name: "账号名称", advanced: "高级", written: "写入 config.toml：model_providers.magpie.name", next: "Codex 下次启动时生效" },
  "zh-TW": { name: "帳號名稱", advanced: "進階", written: "寫入 config.toml：model_providers.magpie.name", next: "Codex 下次啟動時生效" },
  ja: { name: "アカウント名", advanced: "詳細設定", written: "config.toml に書き込みます：model_providers.magpie.name", next: "Codex の次回起動時に反映されます" },
  de: { name: "Kontoname", advanced: "Erweitert", written: "Wird in config.toml geschrieben: model_providers.magpie.name", next: "Wirkt beim nächsten Start von Codex" },
};

async function posted(posts, n) {
  for (let i = 0; i < 250 && posts.length < n; i++) await new Promise((r) => setTimeout(r, 20));
  assert.equal(posts.length, n, JSON.stringify(posts));
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Codex's account name is an Advanced text field holding config.toml's name`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 390]) {
      for (const lang of Object.keys(words)) {
        await t.test(`${width}px ${lang}`, async () => {
          const w = words[lang];
          const ctx = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [], posts = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang, posts));
            await watchSettingsReads(page);
            await page.goto("http://magpie.test/?view=agents");
            await page.locator('.row.agent[data-id="codex"]').waitFor();
            await openAgentSettings(page, "codex");
            const agent = page.locator('.row.agent[data-id="codex"]');
            // not among the everyday rows: folded under Advanced
            assert.equal(await agent.locator(".ag-prefs > .ag-setting").count(), 0);
            const fold = agent.locator("details.own-fields");
            await fold.waitFor();
            assert.equal(await fold.evaluate((d) => d.open), false, "folded");
            assert.equal((await fold.locator("summary").textContent()).trim(), w.advanced);
            await reach(page, fold.locator("summary"));
            await fold.locator("summary").click();
            const row = fold.locator('.ag-setting[data-key="account_name"]');
            await row.waitFor();
            assert.equal(await row.locator(".name").textContent(), w.name);
            assert.equal(await row.locator(".sub").count(), 0, "no hint under it");
            assert.equal(await row.locator(".who").getAttribute("title"), w.written);
            const box = row.locator("input.words");
            assert.equal(await box.getAttribute("aria-label"), w.name);
            // the name written by hand, as the table has it
            assert.equal(await box.inputValue(), "YUZZ 的电脑");
            assert.equal(await box.getAttribute("placeholder"), "Ada Lovelace");

            // Escape puts back what it had, and writes nothing
            await reach(page, box);
            await box.fill("Oops");
            await box.press("Escape");
            assert.equal(await box.inputValue(), "YUZZ 的电脑");
            assert.deepEqual(posts, []);

            // Enter writes the name, trimmed
            await box.fill("  Studio Mac ");
            await box.press("Enter");
            await posted(posts, 1);
            assert.deepEqual(posts, [{ agent: "codex", field: "account_name", value: "Studio Mac" }]);
            await page.waitForFunction((s) => [...document.querySelectorAll("#status")].some((e) => e.textContent === s), w.next);

            // emptied: the default, shown as the placeholder
            await box.fill("");
            await box.press("Enter");
            await posted(posts, 2);
            assert.deepEqual(posts[1], { agent: "codex", field: "account_name", value: "" });
            assert.equal(await box.inputValue(), "");
            assert.equal(await box.getAttribute("placeholder"), "Ada Lovelace");

            assert.equal(await page.locator("select").count(), 0, "no native select");
            const over = await agent.locator(".ag-setting").evaluateAll((rs) => rs.filter((r) => r.scrollWidth > r.clientWidth + 1).map((r) => r.dataset.key));
            assert.deepEqual(over, []);
            const fits = await row.evaluate((r) => {
              const b = r.getBoundingClientRect(), i = r.querySelector("input").getBoundingClientRect();
              return i.width > 40 && i.left >= b.left - 1 && i.right <= b.right + 1 && document.documentElement.scrollWidth <= innerWidth;
            });
            assert(fits, "the box doesn't fit its row");
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
