// Run with Node's test runner and Playwright. A subscription with 400
// ChatGPT accounts (zaizai on Discord): its editor's Accounts box has a
// search and a plan menu, the app's own (no <select>), narrowing the rows
// to the accounts found; the lists with a line per account (Resets, Warm
// up, Proxy) are folded under their count, opened by a click that leaves
// the editor where it was, and narrowed by the same search. Eight
// accounts have neither; nine are folded, and searched from ten, as
// Select's search shows.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors, inEditor } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const mime = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml" };
const pad = (i) => String(i).padStart(3, "0");
// 200 Plus, 120 Pro, 80 Team; every tenth named (Desk 0 to Desk 39)
const planAt = (i) => (i < 200 ? "plus" : i < 320 ? "pro" : "team");
const all = Array.from({ length: 400 }, (_, i) => ({ user: `u${pad(i)}@example.test`, plan: planAt(i), on: true, active: i === 0 }));
const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];

function serve(lang, n) {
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
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try { await route.fulfill({ body: await fs.readFile(file), contentType: mime[path.extname(file)] }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, t, engine, lang, width, n) {
  const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
  t.after(() => ctx.close());
  const page = await ctx.newPage(), errors = [];
  // 400 accounts take seconds to draw in WebKit, on main too (#10629)
  page.setDefaultTimeout(30000);
  page.setDefaultNavigationTimeout(60000);
  recordNavigationErrors(page, engine, errors);
  await page.route("**/*", serve(lang, n));
  await page.goto("http://magpie.test/?view=providers&edit=codex");
  await page.locator('.editor .accts[data-provider="codex"] .acc[data-account-id]').first().waitFor({ timeout: 60000 });
  const adv = page.locator(".editor details.advanced");
  if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
  await page.locator(".editor .ar-own, .editor .acct-fold").first().waitFor({ state: "attached", timeout: 60000 });
  return { page, errors };
}

// counted in the page: Playwright's own query over 1,200 lines just shown
// took WebKit minutes, where the page lays them out in under a second
const shown = (page, sel) => page.evaluate((sel) => [...document.querySelectorAll(sel)].filter((e) => e.getClientRects().length).length, sel);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: 400 accounts are found, filtered by plan and folded`, async (t) => {
    const browser = engine === "webkit" ? await webkit.launch() : await chromium.launch({ channel: "chromium" });
    t.after(() => browser.close());
    for (const lang of LANGS) {
      // every language narrow; wide in two, as each case draws 400 rows
      // (seconds in WebKit) and the file stays well under a run's timeout
      for (const width of lang === "en" || lang === "zh" ? [420, 1100] : [420]) {
        await t.test(`${lang}, ${width}px`, async (t) => {
          const { page, errors } = await open(browser, t, engine, lang, width, 400);
          const box = page.locator('.editor .accts[data-provider="codex"]');
          const rows = '.editor .accts[data-provider="codex"] .acc[data-account-id]';
          const q = box.locator(".acct-find input[type=search]");
          await q.waitFor();
          assert.equal(await shown(page, rows), 400);
          assert.equal(await page.locator(".editor select").count(), 0, "the plan pick is the app's menu");
          // Select sits in the same bar, at its end
          assert.equal(await box.locator(".acct-find > .login-pick-start").count(), 1);

          // by email, then by a name the account was given
          await q.fill("u017@");
          assert.equal(await shown(page, rows), 1);
          assert.equal(await box.locator(".acc.acct-first").getAttribute("data-account-id"), "u017@example.test");
          await q.fill("desk");
          assert.equal(await shown(page, rows), 40);
          await q.fill("zzz");
          await box.locator(".acct-find-none").waitFor();
          assert.equal(await shown(page, rows), 0);
          // Escape clears the search, the editor stays
          await q.press("Escape");
          assert.equal(await q.inputValue(), "");
          assert.equal(await shown(page, rows), 400);
          assert.equal(await page.locator(".editor").count(), 1);

          // the plan menu: All plans and each plan with its count
          const plan = box.locator(".acct-find .login-pick-filter");
          await plan.click();
          const items = page.locator(".proto-menu .pm-item");
          await items.first().waitFor();
          assert.equal(await items.count(), 4);
          await items.nth(3).click();
          assert.equal(await shown(page, rows), 80);
          assert.match(await plan.textContent(), /Team/);
          await q.fill("u33");
          // u330 to u339, all Team
          assert.equal(await shown(page, rows), 10);

          // the folds: their count narrowed by the search, shut until clicked
          for (const [sel, line] of [['.editor .acct-fold[data-fold="codexReset"] button', ".editor .ar-own"],
            ['.editor .acct-fold[data-fold="codexWarm"] button', ".editor .warm-own"],
            ['.editor .acct-fold[data-fold="proxy"]', ".editor .acct-proxy"]]) {
            const fold = page.locator(sel);
            // the reader's wheel: the app puts a code scroll back
            await inEditor(page, fold);
            assert.equal(await fold.getAttribute("aria-expanded"), "false", sel);
            assert.match(await fold.textContent(), /10\D[\s\S]*400|400\D[\s\S]*10/, sel);
            assert.equal(await shown(page, line), 0, sel);
            const body = page.locator(".editor .ebody");
            const top = await body.evaluate((b) => b.scrollTop);
            await fold.click();
            assert.equal(await fold.getAttribute("aria-expanded"), "true", sel);
            assert.equal(await shown(page, line), 10, sel);
            assert.equal(await body.evaluate((b) => b.scrollTop), top, "a click never moves the editor");
          }
          // widening the search widens the open folds; the search is back
          // in sight first, as a reader scrolls up to it (WebKit's fill
          // waits on a field thousands of pixels above the editor's view)
          await inEditor(page, q);
          await q.fill("");
          assert.equal(await shown(page, ".editor .ar-own"), 80);
          assert.match(await page.locator('.editor .acct-fold[data-fold="codexReset"] button').textContent(), /80\D[\s\S]*400|400\D[\s\S]*80/);
          // shut again before all 400 are let through: 1,200 lines in sight
          // make every frame of WebKit's slow, on main too (#10629)
          for (const sel of ['.editor .acct-fold[data-fold="codexReset"] button', '.editor .acct-fold[data-fold="codexWarm"] button', '.editor .acct-fold[data-fold="proxy"]']) {
            const fold = page.locator(sel);
            await inEditor(page, fold);
            await fold.click();
            assert.equal(await fold.getAttribute("aria-expanded"), "false", sel);
          }
          assert.equal(await shown(page, ".editor .ar-own"), 0);
          // in sight first, by the reader's wheel: a scroll closes a menu
          await inEditor(page, plan);
          await plan.click();
          // the mouse where the item is: WebKit's own scroll-into-view of a
          // menu item hangs over an editor this long (#10629)
          await items.first().waitFor();
          const at = await items.first().boundingBox();
          await page.mouse.click(at.x + at.width / 2, at.y + at.height / 2);
          assert.equal(await shown(page, '.editor .accts[data-provider="codex"] .acc[data-account-id]'), 400);
          assert.equal(await shown(page, ".editor .ar-own"), 0);
          assert.match(await page.locator('.editor .acct-fold[data-fold="codexReset"] button').textContent(), /^\D*400\D*$/);
          // no line runs past the editor at this width
          const over = await page.evaluate(() => [...document.querySelectorAll(".editor .acct-find, .editor .acct-fold")].filter((e) => {
            const r = e.getBoundingClientRect(), ed = e.closest(".ebody").getBoundingClientRect();
            return r.width && (r.left < ed.left - 1 || r.right > ed.right + 1);
          }).length);
          assert.equal(over, 0);
          if (lang === "zh" && process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await box.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `account-find-${engine}-${width}.png`) });
          }
          assert.deepEqual(errors, []);
        });
      }
    }
    await t.test("eight accounts: no search, no folds", async (t) => {
      const { page, errors } = await open(browser, t, engine, "en", 420, 8);
      assert.equal(await page.locator(".editor .acct-find").count(), 0);
      assert.equal(await page.locator(".editor .acct-fold").count(), 0);
      assert.equal(await shown(page, ".editor .ar-own"), 8);
      assert.deepEqual(errors, []);
    });
    await t.test("nine accounts: folds, no search yet", async (t) => {
      const { page, errors } = await open(browser, t, engine, "en", 420, 9);
      assert.equal(await page.locator(".editor .acct-find").count(), 0);
      assert.equal(await page.locator(".editor .acct-fold").count(), 3);
      assert.equal(await shown(page, ".editor .ar-own"), 0);
      assert.deepEqual(errors, []);
    });
  });
}
