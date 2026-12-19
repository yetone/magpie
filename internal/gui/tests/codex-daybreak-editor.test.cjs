// Run with Node's test runner and Playwright on the module path; see README.md.
// OpenAI's Daybreak (IcyLiqu1d on X: an account with it listed its models
// and nothing turned it on or off) is set in the Codex provider's editor,
// right under its models: Automatic, On or Off, the app menu (no native
// select), posted to settings/codex-daybreak on its own, the button saying
// the pick at once. Shown only when the provider says so (its daybreak,
// the choice: an account's list offers Daybreak or a choice is set). In the app and in gateway
// mode, every language, wide and narrow, Chromium and WebKit; no backend,
// the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const codex = (daybreak) => ({
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6.3-astra", name: "GPT-6.3 Astra", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PRO", logins: [{ user: "me@example.com", plan: "PRO", active: true, on: true }] },
  proxy: "", maxConcurrency: null, ...(daybreak ? { daybreak } : {}),
});

function serve(lang, gateway, daybreak, choice, posted) {
  let cur = { theme: "light", lang, version: "0.1.400", titleModels: [], codexDaybreak: choice, ...(gateway ? { web: true, gatewayOn: true } : {}) };
  const providers = { providers: [codex(daybreak)], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${gateway}${gateway ? ",gateway:true" : ""}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/settings/codex-daybreak") {
      const body = req.postDataJSON();
      posted.push(body);
      cur = { ...cur, codexDaybreak: body.daybreak };
      return json(cur);
    }
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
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
const W = {
  en: { auto: "Automatic", on: "On", off: "Off" },
  zh: { auto: "自动", on: "开启", off: "关闭" },
  "zh-TW": { auto: "自動", on: "開啟", off: "關閉" },
  ja: { auto: "自動", on: "オン", off: "オフ" },
  de: { auto: "Automatisch", on: "An", off: "Aus" },
  ko: { auto: "자동", on: "켬", off: "끔" },
};
const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W);
const exact = (s) => new RegExp("^\\s*" + s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "\\s*$");

for (const engine of engines) {
  for (const lang of langs) {
    for (const [gateway, width] of [[false, 900], [true, 900], [false, 380]]) {
      test(`${engine} ${lang}${gateway ? " gateway mode" : ""} ${width}px: the Codex provider's editor turns Daybreak on and off`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const open = async (daybreak, choice, posted) => {
          const page = await (await browser.newContext({ viewport: { width, height: 720 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(10000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, gateway, daybreak, choice, posted));
          await page.goto(`http://magpie.test/?view=providers&edit=codex`);
          await page.locator(".editor details.advanced").waitFor({ timeout: 60000 });
          return { page, errors };
        };

        const posted = [];
        const { page, errors } = await open("auto", "", posted);
        const pick = page.locator('.editor button[aria-label="Daybreak"]');
        await pick.waitFor();
        await pick.scrollIntoViewIfNeeded();
        assert.equal((await pick.textContent()).trim(), w.auto, "Automatic by default");
        // under the models, not folded under Advanced
        assert.equal(await page.locator('.editor details.advanced button[aria-label="Daybreak"]').count(), 0, "Daybreak under Advanced");
        assert.equal(await page.locator("select").count(), 0, "a native select");
        // nothing spills past the editor at this width
        const box = await pick.boundingBox();
        assert.ok(box && box.x >= 0 && box.x + box.width <= width, `the button spills: ${JSON.stringify(box)}`);
        const cancel = page.locator(".editor > .bar .ed-cancel"), clean = await cancel.textContent();
        for (const [to, word] of [["on", w.on], ["off", w.off], ["", w.auto]]) {
          await page.locator('.editor button[aria-label="Daybreak"]').click();
          const menu = page.locator(".proto-menu");
          await menu.waitFor();
          assert.deepEqual((await menu.locator(".pm-item .pm-name").allTextContents()).map((s) => s.trim()), [w.auto, w.on, w.off]);
          await menu.locator(".pm-item").filter({ has: page.locator(".pm-name", { hasText: exact(word) }) }).click();
          await page.locator('.editor button[aria-label="Daybreak"]', { hasText: exact(word) }).waitFor();
          assert.deepEqual(posted.at(-1), { daybreak: to });
        }
        assert.equal(posted.length, 3);
        // applied at once: nothing for the editor's Save to send
        await page.waitForTimeout(100);
        assert.equal(await cancel.textContent(), clean, "the pick left the editor with something to save");
        assert.deepEqual(errors, []);

        // offered by no account's list: no row; a choice set shows as set
        const none = await open("", "", []);
        await none.page.locator(".editor .models, .editor label").first().waitFor();
        await none.page.waitForTimeout(200);
        assert.equal(await none.page.locator('.editor button[aria-label="Daybreak"]').isVisible(), false, "Daybreak offered with no account having it");
        const set = await open("on", "on", []);
        await set.page.locator('.editor button[aria-label="Daybreak"]', { hasText: exact(w.on) }).waitFor();
        assert.deepEqual([...none.errors, ...set.errors], []);
      });
    }
  }
}
