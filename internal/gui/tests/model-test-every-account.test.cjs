// Run with Node's test runner and Playwright on the module path; see README.md.
// CNYellowMaster on X: an Antigravity account can be refused while its
// allowance still reads fine, and finding which meant Test on account… once
// for each. A model chip's right-click now has Test on every account: one
// small request to each account (testPicks), three at a time and no more,
// each one's answer listed in the app's menu as it comes, the status line
// naming each account that didn't answer, and the chip's title each
// account's answer. An account's own model chips (its picker, acctmodels.js)
// take the same right-click: Test this model asks that account alone, and
// its chip gets the dot. Each account's chip shows how it answered. In
// every language, at a narrow width too, in Chromium and WebKit. The
// answers are taller than "Testing…": a menu with just the room to wait
// ran past the window's foot as they came, and is placed again then.
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const USERS = ["a@gmail.com", "b@gmail.com", "c@gmail.com", "d@gmail.com"];
const BAD = "b@gmail.com", REFUSED = "RESOURCE_EXHAUSTED: this account has used its quota";
const MODEL = "gemini-4-hydrogen", NAME = "Gemini 4 Hydrogen";
const row = {
  id: "agy-tui", name: "Antigravity", icon: "generic", chat: "plugin://agy-tui/v1", responses: "", anthropic: "", catalog: "", routing: "smart",
  models: [{ id: MODEL, name: NAME, on: true }, { id: "gemini-4-flash", name: "Gemini 4 Flash", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {}, proxy: "",
  account: { agent: "agy-tui", agentName: "Antigravity", user: USERS[0], builtin: "agy-tui", logins: USERS.map((user, i) => ({ user, active: !i, on: true })) },
  testPicks: USERS.map((id) => ({ id, name: id })),
};
const plugins = [{ id: "agy-tui", pid: "agy-tui", name: "Antigravity", icon: "generic", spec: "@magpie-community/opencode-agy-tui-auth", signedIn: true, models: 2, methods: [{ type: "oauth", label: "Sign in" }] }];
const NEW = ["Test on every account", "One small request to each account, three at a time, to find the ones that don't answer", "{model} on each account",
  "{model} answered on each of {n} accounts", "{model} answered on {ok} of {n} accounts"];

function serve(lang, seen) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [row], presets: [], excluded: [], gateway: { running: true, window: true }, plugins });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/provider/test") {
      const body = route.request().postDataJSON();
      seen.tests.push(body);
      seen.now++;
      seen.most = Math.max(seen.most, seen.now);
      await (seen.held || new Promise((r) => setTimeout(r, 150)));
      seen.now--;
      const bad = seen.held || body.account === BAD;
      return json({ results: body.test.map((model) => bad ? { ok: false, model, status: 429, error: REFUSED, account: body.account } : { ok: true, ms: 321, model, account: body.account }) });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: a model is tested on every account at once`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], seen = { tests: [], now: 0, most: 0 };
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, seen));
        await page.goto("http://magpie.test/?view=providers");
        await page.waitForFunction(() => typeof t === "function");
        const tr = (k, vars = {}) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
        if (lang !== "en") {
          const missing = await page.evaluate(([lang, keys]) => keys.filter((k) => !I18N[lang]?.[k]), [lang, NEW]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        const menu = page.locator(".pop.row-menu");
        const rightClick = async (c) => {
          await c.scrollIntoViewIfNeeded();
          await page.waitForTimeout(200);
          await c.click({ button: "right" });
          await menu.waitFor();
        };
        const item = async (name) => menu.getByRole("menuitem", { name: await tr(name), exact: true });

        await page.locator(".row.provider", { hasText: "Antigravity" }).first().click();
        const chip = page.locator(".editor .mchips .mchip", { hasText: NAME });
        await chip.waitFor();
        await rightClick(chip);
        const every = await item("Test on every account");
        assert.equal(await every.getAttribute("title"), await tr("One small request to each account, three at a time, to find the ones that don't answer"));
        await every.click();

        // the app's menu lists each account and its answer as it comes
        const list = page.locator(".pop.proto-menu.acct-tests");
        await list.waitFor();
        assert.equal(await list.locator(".pm-head").evaluate((e) => e.firstChild.textContent), await tr("{model} on each account", { model: MODEL }));
        assert.deepEqual(await list.locator(".pm-name").allTextContents(), USERS);
        await page.waitForFunction(() => document.querySelectorAll(".acct-tests .pm-note .tdot.wait").length === 0 && document.querySelectorAll(".acct-tests .pm-note .tdot").length === 4);
        assert.deepEqual(seen.tests.map((b) => b.account).sort(), USERS, "one request to each account");
        assert.ok(seen.tests.every((b) => b.id === "agy-tui" && b.test.length === 1 && b.test[0] === MODEL), JSON.stringify(seen.tests));
        assert.ok(seen.most >= 2 && seen.most <= 3, `asked ${seen.most} at a time`);
        const answered = await tr("Answered in {took}", { took: await page.evaluate(() => ledTook(321)) });
        const notes = await list.locator(".pm-note").allTextContents();
        assert.deepEqual(notes.map((n, i) => USERS[i] === BAD ? n.includes(REFUSED) : n === answered), [true, true, true, true], notes.join(" | "));
        assert.deepEqual(await list.locator(".pm-note .tdot").evaluateAll((ds) => ds.map((d) => d.className)), USERS.map((u) => u === BAD ? "tdot bad" : "tdot ok"));
        const box = await list.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width, `the menu fits: ${JSON.stringify(box)}`);
        // the status line names the account that didn't answer
        const status = await page.locator("#status").textContent();
        assert.ok(status.startsWith(await tr("{model} answered on {ok} of {n} accounts", { model: MODEL, ok: 3, n: 4 })), status);
        assert.ok(status.includes(BAD + ": ") && status.includes(REFUSED), status);
        await page.keyboard.press("Escape");
        await list.waitFor({ state: "detached" });
        // and the chip's title each account's answer
        const title = await page.locator(".editor .mchips .mchip", { hasText: NAME }).getAttribute("title");
        for (const u of USERS) assert.ok(title.includes(u + ": " + (u === BAD ? "" : answered)), title);

        // an account's own chips take the same right-click
        const acc = (u) => page.locator(`.editor .accts .acc[data-account-id="${u}"]`);
        const open = async (u) => {
          const pill = acc(u).locator(".amodels");
          if (!await pill.isVisible()) { await acc(u).hover(); await acc(u).locator(".acc-more").click(); }
          await pill.click();
          await acc(u).locator(".acct-models .mchip").first().waitFor();
        };
        await open(BAD);
        // b's chip says it was refused
        const bad = acc(BAD).locator(".acct-models .mchip", { hasText: NAME });
        await bad.locator(".tdot.bad").waitFor();
        assert.ok((await bad.getAttribute("title")).includes(REFUSED));
        const flash = acc(BAD).locator(".acct-models .mchip", { hasText: "Gemini 4 Flash" });
        await rightClick(flash);
        assert.equal(await (await item("Test on every account")).count(), 1);
        const n = seen.tests.length;
        await (await item("Test this model")).click();
        await flash.locator(".tdot.bad").waitFor();
        assert.deepEqual(seen.tests.slice(n).map((b) => [b.account, b.test]), [[BAD, ["gemini-4-flash"]]], "asked on that account alone");
        assert.ok((await page.locator("#status").textContent()).endsWith(" · " + BAD));
        assert.equal(await acc(BAD).locator(".acct-models select").count(), 0);
        assert.deepEqual(errors, []);
      });
    }
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the menu stays in the window as the answers come`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const [lang, width] of [["en", 420], ["zh", 420], ["en", 1100]]) await t.test(`${lang} ${width}px`, async () => {
      const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      try {
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], seen = { tests: [], now: 0, most: 0 };
        let answer;
        seen.held = new Promise((r) => { answer = r; });
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, seen));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Antigravity" }).first().click();
        const chip = page.locator(".editor .mchips .mchip", { hasText: NAME });
        const list = page.locator(".pop.proto-menu.acct-tests");
        const at = () => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => {
          const b = document.querySelector(".pop.acct-tests");
          r(b && { top: b.offsetTop, foot: innerHeight - 8 - b.offsetTop - b.offsetHeight, up: b.classList.contains("up"), h: b.offsetHeight, win: innerHeight });
        }))));
        // a resize closes the menu: it is opened again in each window
        const open = async () => {
          await chip.scrollIntoViewIfNeeded();
          await page.waitForTimeout(200);
          await chip.click({ button: "right" });
          await page.locator(".pop.row-menu").getByRole("menuitem", { name: await page.evaluate(() => t("Test on every account")), exact: true }).click();
          await list.waitFor();
          return at();
        };
        // a window with just the room for the menu under its chip
        let got = await open();
        for (let i = 0; i < 12 && !(got.foot >= 0 && got.foot < 12 && !got.up); i++) {
          await page.setViewportSize({ width, height: got.up ? got.win + 60 : got.win - Math.max(1, Math.floor(got.foot) - 4) });
          await list.waitFor({ state: "detached" });
          got = await open();
        }
        assert.ok(!got.up && got.foot >= 0 && got.foot < 12, `the menu waits right above the foot: ${JSON.stringify(got)}`);
        answer();
        await page.waitForFunction(() => document.querySelectorAll(".acct-tests .pm-note .tdot.bad").length === 4);
        const end = await at();
        assert.ok(end.h > got.h + 12 || end.up, `the answers are taller: ${got.h} to ${end.h}`);
        assert.ok(end.foot >= 0 && end.top >= 0, `the menu is in the window: ${JSON.stringify(end)}`);
        assert.deepEqual(errors, []);
      } finally { await ctx.close(); }
    });
  });
}
