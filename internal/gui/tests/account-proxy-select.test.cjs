// Run with Node's test runner and Playwright. One proxy for several
// accounts of a subscription at once (zaizai on Discord, 400+ ChatGPT
// accounts): over eight, the per-account proxy lines fold, and Select at
// the fold puts a tick on each line and one line for the ticked, with
// Apply. Select all takes the accounts the search leaves, and Save posts
// each account's own proxy, never the Select line's.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors, inEditor, press } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const mime = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml" };
const pad = (i) => String(i).padStart(3, "0");
const all = Array.from({ length: 12 }, (_, i) => ({ user: `u${pad(i)}@example.test`, plan: i < 8 ? "plus" : "pro", on: true, active: i === 0 }));
const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];

function serve(lang, n, posts) {
  const logins = all.slice(0, n);
  const users = logins.map((l) => l.user);
  const accountNames = Object.fromEntries(logins.filter((_, i) => i % 10 === 7).map((l, i) => [l.user, `Desk ${i}`]));
  const providers = {
    providers: [{
      id: "codex", name: "ChatGPT", icon: "generic", chat: "", responses: "https://example.invalid/v1", anthropic: "", catalog: "",
      models: [], agents: [], fallback: [], headers: {}, keyList: [], key: {}, routing: "", accountNames,
      account: { agent: "codex", agentName: "Codex", agentIcon: "generic", user: users[0], logins },
    }],
    presets: [], excluded: [], plugins: [], onPlugins: [], gateway: { running: true, window: true },
  };
  const settings = { lang, theme: "light", codexUsers: users, codexWarmAt: "06:00", codexWarmAts: ["06:00"] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    switch (url.pathname) {
      case "/boot.js": return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
      case "/wails/runtime.js": return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
      case "/api/state": return json({ agents: [], profiles: [], settings });
      case "/api/settings": return json(settings);
      case "/api/providers": return json(providers);
      case "/api/groups": return json({ groups: [], pools: [] });
      case "/api/plugins": return json({ plugins: [] });
    }
    if (url.pathname.startsWith("/api/provider/") && route.request().method() === "POST") posts.push({ action: url.pathname.slice("/api/provider/".length), body: route.request().postDataJSON() });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try { await route.fulfill({ body: await fs.readFile(file), contentType: mime[path.extname(file)] }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, t, engine, lang, width, n, posts) {
  const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
  t.after(() => ctx.close());
  const page = await ctx.newPage(), errors = [];
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  recordNavigationErrors(page, engine, errors);
  await page.route("**/*", serve(lang, n, posts));
  await page.goto("http://magpie.test/?view=providers&edit=codex");
  await page.locator('.editor .accts[data-provider="codex"] .acc[data-account-id]').first().waitFor({ timeout: 60000 });
  const adv = page.locator(".editor details.advanced");
  if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
  await page.locator(".editor .ar-own, .editor .acct-fold").first().waitFor({ state: "attached", timeout: 60000 });
  return { page, errors };
}

const shown = (page, sel) => page.evaluate((sel) => [...document.querySelectorAll(sel)].filter((e) => e.getClientRects().length).length, sel);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: one proxy given to the accounts ticked`, async (t) => {
    const browser = engine === "webkit" ? await webkit.launch() : await chromium.launch({ channel: "chromium" });
    t.after(() => browser.close());
    for (const [lang, width] of [...LANGS.map((l) => [l, 420]), ["en", 1100]]) {
      await t.test(`${lang}, ${width}px`, async (t) => {
        const posts = [];
        const { page, errors } = await open(browser, t, engine, lang, width, 12, posts);
        const head = page.locator(".editor .acct-proxy-head");
        const fold = head.locator('.acct-fold[data-fold="proxy"]');
        const start = head.locator(".acct-proxy-start");
        await inEditor(page, start);
        assert.equal(await fold.getAttribute("aria-expanded"), "false");
        const body = page.locator(".editor .ebody");
        const top = await body.evaluate((b) => b.scrollTop);
        await start.click();
        // the fold opens with it, a tick on every line
        assert.equal(await fold.getAttribute("aria-expanded"), "true");
        assert.equal(await shown(page, ".editor .acct-proxy-tick"), 12);
        assert.equal(await body.evaluate((b) => b.scrollTop), top, "a click never moves the editor");
        const bulk = page.locator(".editor .acct-proxy-bulk");
        const apply = bulk.locator(".acct-proxy-apply");
        assert(await apply.isDisabled(), "nothing ticked, nothing to apply");
        const tick = (u) => page.locator(`.editor .acct-proxy[data-user="${u}"] .acct-proxy-tick`);
        await tick("u001@example.test").check();
        await tick("u002@example.test").check();
        assert.match(await bulk.locator(".who").textContent(), /2/);
        // Direct, the second choice, for both
        await bulk.locator(".proxy-mode .opt").nth(1).click();
        await press(page, apply);
        const on = (u) => page.locator(`.editor .acct-proxy[data-user="${u}"] .proxy-mode .opt.on`);
        assert.equal(await on("u001@example.test").evaluate((e) => [...e.parentElement.querySelectorAll(".opt")].indexOf(e)), 1);
        assert.equal(await on("u002@example.test").evaluate((e) => [...e.parentElement.querySelectorAll(".opt")].indexOf(e)), 1);
        assert.equal(await on("u003@example.test").evaluate((e) => [...e.parentElement.querySelectorAll(".opt")].indexOf(e)), 0, "one not ticked keeps its own");
        assert(await tick("u001@example.test").isChecked(), "a line drawn again keeps its tick");
        // Select all takes the accounts the search leaves: u010, u011
        const q = page.locator(".editor .acct-find input[type=search]");
        await inEditor(page, q);
        await q.fill("u01");
        await inEditor(page, bulk);
        assert.equal(await shown(page, ".editor .acct-proxy-tick"), 2);
        // u001 and u002 stay ticked out of sight, and are neither counted
        // nor changed
        await bulk.locator(".login-pick-all input").check();
        assert.match(await bulk.locator(".who").textContent(), /2/);
        await bulk.locator(".proxy-mode .opt").nth(2).click();
        await bulk.locator(".proxy-url").fill("socks5://10.0.0.9:1080");
        // Custom grows .acct-proxy-bulk and focuses .proxy-url, so modalPin
        // pins .ebody while Apply sits past its bottom edge over .bar (#11411)
        await press(page, apply);
        assert.equal(await page.locator('.editor .acct-proxy[data-user="u010@example.test"] .proxy-url').inputValue(), "socks5://10.0.0.9:1080");
        // nothing runs past the editor at this width
        const over = await page.evaluate(() => [...document.querySelectorAll(".editor .acct-proxy-head, .editor .acct-proxy-bulk, .editor .acct-proxy-bulk *")].filter((e) => {
          const r = e.getBoundingClientRect(), ed = e.closest(".ebody").getBoundingClientRect();
          return r.width && (r.left < ed.left - 1 || r.right > ed.right + 1);
        }).length);
        assert.equal(over, 0);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator(".editor .acct-proxies").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `account-proxy-select-${engine}-${lang}-${width}.png`) });
        }
        // Done: the ticks go. Save posts the four, the Select line not at all,
        // after Done (the wide case) and with the Select still open (narrow)
        if (width > 600) {
          await bulk.locator(".acct-proxy-bulk-top > button.text").click();
          assert.equal(await page.locator(".editor .acct-proxy-tick").count(), 0);
          assert.equal(await page.locator(".editor .acct-proxy-bulk").count(), 0);
        }
        await page.locator(".editor .bar button.primary").click();
        for (let i = 0; i < 100 && !posts.some((p) => p.action === "save"); i++) await page.waitForTimeout(50);
        const saved = posts.findLast((p) => p.action === "save");
        assert(saved, "saved");
        assert.deepEqual(saved.body.accountProxies, {
          "u001@example.test": "direct", "u002@example.test": "direct",
          "u010@example.test": "socks5://10.0.0.9:1080", "u011@example.test": "socks5://10.0.0.9:1080",
        });
        assert.deepEqual(errors, []);
      });
    }
  });
}
