// Run with Node's test runner and Playwright on the module path; see README.md.
// What can get a vendor's account suspended is marked where it is listed
// (MichaelRyanWX on X: 哪些功能可能被封号，醒目标注): a subscription whose
// first sign-in warns of it (SUBS' risk) carries "Account risk" on its Add
// sheet tile and its Providers row, its own warning on hover; one magpie
// only switches Claude Code's sign-in for (keptTo) and a subscription with
// no warning carry none. The mark is a grey word with a dot, no coloured
// stripe down a side. English, Chinese, Traditional Chinese, Japanese and
// German, 900 and 420 wide; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const claudeSub = (kept) => ({ id: "claude", name: "Claude", icon: "claude-color", preset: "claude", models: [], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  ...(kept ? { keptTo: "Claude Code", switchOnly: true } : {}),
  account: { agent: "claude", agentName: "Claude Code", user: "me@example.com", plan: "Claude Max", logins: [{ user: "me@example.com", plan: "Claude Max", active: true, on: true }] } });
const codexSub = { id: "codex", name: "ChatGPT", icon: "openai", preset: "codex", models: [], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "Plus", logins: [{ user: "me@example.com", plan: "Plus", active: true, on: true }] } };

function server(lang, kept) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [claudeSub(kept), codexSub], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: { mark: "Account risk", claude: /^Anthropic may suspend or ban a Claude account/, agy: /^Google may suspend an Antigravity account/ },
  zh: { mark: "账号风险", claude: /^Anthropic 可能封禁/, agy: /Antigravity/ },
  "zh-TW": { mark: "帳號風險", claude: /Anthropic/, agy: /Antigravity/ },
  ja: { mark: "アカウントのリスク", claude: /Anthropic/, agy: /Antigravity/ },
  de: { mark: "Kontorisiko", claude: /Anthropic/, agy: /Antigravity/ },
};

// no coloured stripe down the left: the mark is a word with a dot
const noStripe = (loc) => loc.evaluate((b) => { const s = getComputedStyle(b); return s.borderLeftWidth === "0px" || s.borderLeftColor === s.borderRightColor; });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": what can get an account suspended is marked where it is listed", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) for (const width of [900, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const w = L[lang];
        const ctx = await browser.newContext({ viewport: { width, height: 800 } });
        const page = await ctx.newPage();
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, false));
        await page.goto("http://magpie.test/?view=providers");

        // the Providers list: Claude's row is marked, ChatGPT's isn't
        const claudeRow = page.locator('.row.provider[data-id="claude"]');
        const mark = claudeRow.locator(".name .badge.risk");
        await mark.waitFor();
        assert.equal(await mark.textContent(), w.mark);
        assert.match(await mark.getAttribute("title"), w.claude);
        assert.ok(await noStripe(mark), "no left-border accent");
        assert.equal(await page.locator('.row.provider[data-id="codex"] .badge.risk').count(), 0, "ChatGPT has no warning, so no mark");
        const fit = await mark.evaluate((e) => { const r = e.getBoundingClientRect(); return r.width > 0 && r.right <= innerWidth + 1; });
        assert.ok(fit, "the mark is in view at " + width);

        // the Add sheet: every subscription that warns first is marked,
        // the rest aren't
        await page.locator("#addProvider").click();
        const sheet = page.locator("#addSheet");
        const tile = sheet.locator('.tile[data-pick="Claude"]');
        await tile.waitFor();
        assert.equal(await tile.locator(".badge.risk").textContent(), w.mark);
        assert.match(await tile.locator(".badge.risk").getAttribute("title"), w.claude);
        // Antigravity's says Google's warning, not Claude's
        const agy = sheet.locator('.tile[data-pick="Antigravity"] .badge.risk');
        assert.equal(await agy.textContent(), w.mark);
        assert.match(await agy.getAttribute("title"), w.agy);
        assert.equal(await sheet.locator('.tile[data-pick="ChatGPT"] .badge.risk').count(), 0, "ChatGPT's tile unmarked");
        const marked = await sheet.locator(".tile .badge.risk").count();
        const warned = await page.evaluate(() => [...document.querySelectorAll("#addSheet .tile[data-pick]")].filter((b) => {
          const s = SUBS.concat(pluginSubs()).find((x) => [x.name, shortName(x.name)].includes(b.dataset.pick));
          return s?.risk;
        }).length);
        assert.equal(marked, warned, "each warned subscription's tile marked, no other");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }

    // a Claude kept to Claude Code's own sign-in sends nothing through
    // magpie, so its row isn't marked
    await t.test("kept to Claude Code", async () => {
      const ctx = await browser.newContext({ viewport: { width: 900, height: 800 } });
      const page = await ctx.newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server("en", true));
      await page.goto("http://magpie.test/?view=providers");
      const row = page.locator('.row.provider[data-id="claude"]');
      await row.waitFor();
      await page.locator('.row.provider[data-id="codex"]').waitFor();
      assert.equal(await row.locator(".badge.risk").count(), 0);
      assert.deepEqual(errors, []);
      await ctx.close();
    });
  });
}
