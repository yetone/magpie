// Run with Node's test runner and Playwright on the module path; see README.md.
// ALL on Discord: the Codex Orca runs names itself orca_desktop to OpenAI,
// where Codex's own TUI says codex-tui. Orca's Settings have a switch for
// it, "Send Codex requests as Codex TUI", folded under Advanced and off
// until the user turns it on (orcaCodexAsTUIField; agent.Field Own and
// Live, so its setting has no file). Its row says no file it is written in,
// and a pick says Saved rather than that Orca has to start again, as the
// gateway reads it on the next request. Chromium and WebKit, wide and
// narrow, in every language; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, openAgentSettings, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

// as /api/state sends Orca (fieldsOf, ownFields, settingOf)
function orca(value) {
  return {
    id: "orca", name: "Orca", icon: "orca", path: "/test/Orca", wired: true, runs: ["Codex"],
    fields: [{ key: "provider", label: "provider", value: "magpie", options: [{ value: "magpie", label: "magpie", icon: "magpie" }] }],
    own: [{
      key: "codex_as_tui", label: "send Codex requests as Codex TUI", value, options: [{ value: "true", label: "on" }, { value: "false", label: "off" }],
      setting: {
        type: "toggle", label: "Send Codex requests as Codex TUI", default: "false", advanced: true, file: "", path: "",
        labels: { zh: "以 Codex TUI 身份发送 Codex 请求", "zh-TW": "以 Codex TUI 身分傳送 Codex 請求", ja: "Codex のリクエストを Codex TUI として送信", de: "Codex-Anfragen als Codex TUI senden" },
      },
    }],
  };
}

function serve(lang, posts) {
  let value = "";
  const state = () => ({ agents: [orca(value)], profiles: [], settings: { lang, theme: "light" } });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    if (url.pathname === "/api/set") {
      const body = req.postDataJSON();
      posts.push(body);
      value = body.value === "true" ? "true" : "";
      return json(state());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/settings") return json({ theme: "light", lang, tray: "panel", currency: "usd", version: "0.1.900", gateway: "http://127.0.0.1:3425", compactAt: 400000 });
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

const words = {
  en: { name: "Send Codex requests as Codex TUI", off: "Off", on: "On", advanced: "Advanced", saved: "Saved" },
  zh: { name: "以 Codex TUI 身份发送 Codex 请求", off: "关闭", on: "开启", advanced: "高级", saved: "已保存" },
  "zh-TW": { name: "以 Codex TUI 身分傳送 Codex 請求", off: "關閉", on: "開啟", advanced: "進階", saved: "已儲存" },
  ja: { name: "Codex のリクエストを Codex TUI として送信", off: "オフ", on: "オン", advanced: "詳細設定", saved: "保存しました" },
  de: { name: "Codex-Anfragen als Codex TUI senden", off: "Aus", on: "An", advanced: "Erweitert", saved: "Gespeichert" },
};

async function posted(posts, n) {
  for (let i = 0; i < 250 && posts.length < n; i++) await new Promise((r) => setTimeout(r, 20));
  assert.equal(posts.length, n, JSON.stringify(posts));
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Orca's Codex as Codex TUI is an Advanced switch, off`, async (t) => {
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
            await page.locator('.row.agent[data-id="orca"]').waitFor();
            await openAgentSettings(page, "orca");
            const agent = page.locator('.row.agent[data-id="orca"]');
            // not among the everyday rows: folded under Advanced
            assert.equal(await agent.locator(".ag-prefs > .ag-setting").count(), 0);
            const fold = agent.locator("details.own-fields");
            await fold.waitFor();
            assert.equal(await fold.evaluate((d) => d.open), false, "folded");
            assert.equal((await fold.locator("summary").textContent()).trim(), w.advanced);
            await reach(page, fold.locator("summary"));
            await fold.locator("summary").click();
            const row = fold.locator('.ag-setting[data-key="codex_as_tui"]');
            await row.waitFor();
            assert.equal(await row.locator(".name").textContent(), w.name);
            assert.equal(await row.locator(".sub").count(), 0, "no hint under it");
            assert.equal(await row.locator(".who").getAttribute("title"), null, "no file to name");
            assert.deepEqual(await row.locator(".segs > .opt").allTextContents(), [w.off, w.on]);
            assert.equal(await row.locator(".segs > .opt.on").textContent(), w.off, "off by default");
            // off again is nothing to write
            await row.locator(".opt", { hasText: w.off }).click();
            assert.deepEqual(posts, []);
            await reach(page, row.locator(".opt", { hasText: w.on }));
            await row.locator(".opt", { hasText: w.on }).click();
            await posted(posts, 1);
            assert.deepEqual(posts, [{ agent: "orca", field: "codex_as_tui", value: "true" }]);
            await page.waitForFunction((s) => [...document.querySelectorAll("#status")].some((e) => e.textContent === s), w.saved);
            assert.equal(await row.locator(".segs > .opt.on").textContent(), w.on);
            assert.equal(await page.locator("select").count(), 0, "no native select");
            const over = await agent.locator(".ag-setting").evaluateAll((rs) => rs.filter((r) => r.scrollWidth > r.clientWidth + 1).map((r) => r.dataset.key));
            assert.deepEqual(over, []);
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
