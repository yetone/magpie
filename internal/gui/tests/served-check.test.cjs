// Run with Node's test runner and Playwright on the module path; see README.md.
// 蛋仔 on Discord: many ChatGPT accounts, some answering as a weaker model
// under the name asked for. The account rows say, from the calls already
// made (/api/served/stats), which ones the backend said another model
// answered ("Another model") and which write far slower than the others
// ("Slower", a speed, its title saying it proves no model). A model
// chip's right-click has Check each account's model: one request to each
// account that is on (/api/served/check), listing what answered each,
// whether its answer was right and how fast; slow and right is not
// another model. zyh6036 on X (#9435): in the check, an account whose
// reply names another top_p than the other accounts' says so in a line
// of its own, a hint: its dot and the status stay as they were, and its
// row says nothing of it. 噜噜噜~ on Discord: which accounts are asked and at
// what thinking level is picked first, all of them at the model's default
// until then, and the names hidden by Hide accounts have an eye to show
// them, in the pick and in the answers. In every language, at a narrow
// width too, in Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const USERS = ["a@gmail.com", "b@gmail.com", "c@gmail.com", "d@gmail.com", "e@gmail.com"];
const MOVED = "b@gmail.com", SLOW = "c@gmail.com", OFF = "d@gmail.com", TOPP = "e@gmail.com";
const MODEL = "gpt-6.1", NAME = "GPT-6.1";
const row = {
  id: "agy-tui", name: "Antigravity", icon: "generic", chat: "plugin://agy-tui/v1", responses: "", anthropic: "", catalog: "", routing: "smart",
  models: [{ id: MODEL, name: NAME, on: true, efforts: ["high", "low", "medium", "xhigh"] }], agents: [], fallback: [], headers: {}, keyList: [], key: {}, proxy: "",
  account: { agent: "agy-tui", agentName: "Antigravity", user: USERS[0], builtin: "agy-tui", logins: USERS.map((user, i) => ({ user, active: !i, on: user !== OFF })) },
  testPicks: USERS.map((id) => id === OFF ? { id, name: id, note: "Off" } : { id, name: id }),
  servedCheck: true,
};
const plugins = [{ id: "agy-tui", pid: "agy-tui", name: "Antigravity", icon: "generic", spec: "@magpie-community/opencode-agy-tui-auth", signedIn: true, models: 1, methods: [{ type: "oauth", label: "Sign in" }] }];
const stats = {
  provider: "agy-tui", models: [MODEL], accounts: [
    { account: USERS[0], model: MODEL, n: 30, latest: 20, moved: 0, tps: 61, speed_n: 25, others_tps: 40, others_n: 50 },
    { account: MOVED, model: MODEL, n: 30, latest: 20, moved: 17, served: "gpt-5.6-luna", tps: 60, speed_n: 25, others_tps: 40, others_n: 50, verdict: "moved" },
    { account: SLOW, model: MODEL, n: 30, latest: 20, moved: 0, tps: 20, speed_n: 25, others_tps: 60, others_n: 50, verdict: "slower" },
    { account: TOPP, model: MODEL, n: 30, latest: 20, moved: 0, tps: 60, speed_n: 25, others_tps: 40, others_n: 50 },
  ],
};
const check = {
  provider: "agy-tui", model: MODEL, accounts: [
    { account: USERS[0], id: "x0", ok: true, ms: 2400, tps: 58, output: 120, top_p: 1 },
    { account: MOVED, id: "x1", ok: true, ms: 1800, tps: 90, output: 120, moved: true, served: "gpt-5.6-luna", unlike: "faster" },
    { account: SLOW, id: "x2", ok: false, wrong: true, ms: 7100, tps: 18, output: 60, error: "the reply was not the count asked for" },
    { account: TOPP, id: "x4", ok: true, ms: 2300, tps: 57, output: 120, top_p: 0.98, others_top_p: 1 },
  ],
};
const NEW = ["Check each account's model", "All accounts", "Check", "Check again", "Default", "Thinking", "low", "medium", "high", "xhigh", "Show these accounts", "Another model", "Slower", "Faster", "Right", "Wrong answer", "No answer", "Answered by {model}",
  "slower than the others", "faster than the others",
  "The reply's top_p is {mine}, the other accounts' {others}. It may not be the same setup; a hint only.",
  "The backend said {served} answered {moved} of this account's latest {n} {model} requests",
  "{model} wrote {tps} here and {others} on the other accounts, over {n} requests. Speed alone doesn't prove another model.",
  "{model} answered right on each of {n} accounts, and no other model answered",
  "{model} was answered by another model on {moved} of {n} accounts",
  "{model} answered wrong or not at all on {bad} of {n} accounts"];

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
    if (url.pathname === "/api/served/stats") {
      seen.stats.push(route.request().postDataJSON());
      return json(stats);
    }
    if (url.pathname === "/api/served/check") {
      seen.checks.push(route.request().postDataJSON());
      await new Promise((r) => setTimeout(r, 150));
      const { accounts } = seen.checks.at(-1);
      return json(accounts ? { ...check, accounts: check.accounts.filter((a) => accounts.includes(a.account)) } : check);
    }
    if (url.pathname === "/api/provider/test") {
      seen.tests.push(route.request().postDataJSON());
      return json({ results: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 980, 420]) {
      test(`${engine} ${lang} ${width}px: each account says which model answered it`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], seen = { stats: [], checks: [], tests: [] };
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, seen));
        await page.goto("http://magpie.test/?view=providers");
        await page.waitForFunction(() => typeof t === "function");
        const tr = (k, vars = {}) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
        if (lang !== "en") {
          const missing = await page.evaluate(([lang, keys]) => keys.filter((k) => !I18N[lang]?.[k]), [lang, NEW]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        await page.locator(".row.provider", { hasText: "Antigravity" }).first().click();

        // the rows: the backend's word, and a speed told as a speed
        const acc = (u) => page.locator(`.editor .accts .acc[data-account-id="${u}"]`);
        const moved = acc(MOVED).locator(".acc-line > .served-mark.moved");
        await moved.waitFor();
        assert.equal(await moved.locator(".sword").textContent(), await tr("Another model"));
        assert.equal(await moved.getAttribute("title"), await tr("The backend said {served} answered {moved} of this account's latest {n} {model} requests", { served: "gpt-5.6-luna", moved: 17, n: 20, model: MODEL }));
        const slow = acc(SLOW).locator(".acc-line > .served-mark.speed");
        await slow.waitFor();
        assert.equal(await slow.locator(".sword").textContent(), await tr("Slower"));
        const tps = (n) => page.evaluate((n) => t("{n} tok/s", { n }), n);
        const topP = await tr("The reply's top_p is {mine}, the other accounts' {others}. It may not be the same setup; a hint only.", { mine: 0.98, others: 1 });
        assert.equal(await slow.getAttribute("title"), await tr("{model} wrote {tps} here and {others} on the other accounts, over {n} requests. Speed alone doesn't prove another model.", { model: MODEL, tps: await tps(20), others: await tps(60), n: 25 }));
        assert.equal(await acc(USERS[0]).locator(".served-mark").count(), 0);
        assert.equal(await acc(OFF).locator(".served-mark").count(), 0);
        assert.equal(await acc(TOPP).locator(".served-mark").count(), 0);
        assert.deepEqual(seen.stats[0], { provider: "agy-tui" });
        // the marks leave the rows under the accounts as they were
        assert.ok(await page.locator(".editor .accts .acc.add").count() >= 1, "the add row is still drawn");
        for (const m of [moved, slow]) {
          const box = await m.boundingBox();
          assert.ok(box && box.x >= 0 && box.x + box.width <= width, `the mark fits: ${JSON.stringify(box)}`);
        }

        // the check: one request asks every account that is on
        const menu = page.locator(".pop.row-menu");
        const chip = page.locator(".editor .mchips .mchip", { hasText: NAME });
        await chip.waitFor();
        await chip.scrollIntoViewIfNeeded();
        await page.waitForTimeout(200);
        await chip.click({ button: "right" });
        await menu.waitFor();
        await menu.getByRole("menuitem", { name: await tr("Check each account's model"), exact: true }).click();
        // picked first: every account that is on, at the model's own default
        const pick = page.locator(".pop.proto-menu.served-pick");
        const list = page.locator(".pop.proto-menu.served-tests");
        await pick.waitFor();
        const settled = (l) => l.evaluate((b) => Promise.all(b.getAnimations().map((a) => a.finished)));
        const fits = async (l, what) => {
          await settled(l);
          const box = await l.boundingBox();
          assert.ok(box.x >= 0 && box.x + box.width <= width && box.y >= 0 && box.y + box.height <= 900, `${what} fits: ${JSON.stringify(box)}`);
          assert.ok(await l.evaluate((b) => b.scrollWidth <= b.clientWidth), `${what} scrolls sideways`);
        };
        const ASKED = USERS.filter((u) => u !== OFF), ticked = () => pick.locator(".pm-item.on:not(.pm-group) .pm-name").allTextContents();
        const level = () => pick.locator(".segs .opt.on").textContent();
        assert.equal(await pick.locator(".pm-head").evaluate((e) => e.firstChild.textContent), MODEL);
        assert.deepEqual(await pick.locator(".pm-name").allTextContents(), [await tr("All accounts"), ...ASKED, await tr("Check")]);
        assert.deepEqual(await ticked(), ASKED);
        assert.deepEqual(await pick.locator(".segs .opt").allTextContents(), await Promise.all(["Default", "low", "medium", "high", "xhigh"].map((k) => tr(k))), "the levels, lowest first");
        assert.equal(await level(), await tr("Default"));
        assert.equal(await pick.locator(".segs").getAttribute("aria-label"), await tr("Thinking"));
        await fits(pick, "the pick");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `served-pick-${engine}-${lang}-${width}.png`) });
        assert.deepEqual(seen.checks, [], "nothing is sent before Check");
        const go = (l) => l.locator(".pm-item.pm-go").click();
        await go(pick);
        await list.waitFor();
        assert.equal(await list.locator(".pm-head").evaluate((e) => e.firstChild.textContent), await tr("{model} on each account", { model: MODEL }));
        assert.deepEqual(await list.locator(".pm-name").allTextContents(), [...ASKED, await tr("Check again")]);
        await page.waitForFunction(() => document.querySelectorAll(".served-tests .pm-note .tdot.wait").length === 0);
        assert.deepEqual(seen.checks, [{ provider: "agy-tui", model: MODEL }]);
        assert.deepEqual(seen.tests, [], "no other test is sent");
        const took = (ms) => page.evaluate((ms) => ledTook(ms), ms);
        const notes = (await list.locator(".pm-note").allTextContents()).slice(0, -1);
        assert.deepEqual(notes, [
          [await tr("Right"), await took(2400), await tps(58)].join(" · "),
          [await tr("Answered by {model}", { model: "gpt-5.6-luna" }), await took(1800), await tps(90), await tr("faster than the others")].join(" · "),
          [await tr("Wrong answer"), await took(7100)].join(" · "),
          [await tr("Right"), await took(2300), await tps(57)].join(" · "),
        ]);
        assert.deepEqual(await list.locator(".pm-why").allTextContents(), [topP], "the hint is on the one account it is about");
        assert.equal(await list.locator(".pm-item").nth(3).locator(".pm-why").count(), 1);
        // the menu as it stands once it has faded in
        await list.evaluate((b) => Promise.all(b.getAnimations().map((a) => a.finished)));
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `served-check-${engine}-${lang}-${width}.png`) });
        assert.deepEqual(await list.locator(".pm-note .tdot").evaluateAll((ds) => ds.map((d) => d.className)), ["tdot ok", "tdot warn", "tdot bad", "tdot ok"], "a hint is no verdict");
        await fits(list, "the menu");
        const status = await page.locator("#status").textContent();
        assert.equal(status, [await tr("{model} was answered by another model on {moved} of {n} accounts", { model: MODEL, moved: 1, n: 4 }),
          await tr("{model} answered wrong or not at all on {bad} of {n} accounts", { model: MODEL, bad: 1, n: 4 })].join(" · "));

        // again, at one level and on some of the accounts
        await go(list);
        await pick.waitFor();
        assert.deepEqual(await ticked(), ASKED);
        await pick.locator('.segs [data-seg="xhigh"]').click();
        await pick.locator(".pm-item", { hasText: MOVED }).click();
        assert.deepEqual(await ticked(), ASKED.filter((u) => u !== MOVED));
        assert.equal(seen.checks.length, 1, "picking sends nothing");
        await go(pick);
        await list.waitFor();
        const named = MODEL + " · " + await tr("xhigh"), some = ASKED.filter((u) => u !== MOVED);
        assert.equal(await list.locator(".pm-head").evaluate((e) => e.firstChild.textContent), await tr("{model} on each account", { model: named }));
        await page.waitForFunction(() => document.querySelectorAll(".served-tests .pm-note .tdot.wait").length === 0);
        assert.deepEqual(await list.locator(".pm-name").allTextContents(), [...some, await tr("Check again")]);
        assert.deepEqual(seen.checks[1], { provider: "agy-tui", model: MODEL, effort: "xhigh", accounts: some });
        assert.equal(await page.locator("#status").textContent(), await tr("{model} answered wrong or not at all on {bad} of {n} accounts", { model: named, bad: 1, n: 3 }));

        // the pick is kept, and with no account left nothing is sent
        await go(list);
        await pick.waitFor();
        assert.deepEqual(await ticked(), some);
        assert.equal(await level(), await tr("xhigh"));
        await pick.locator(".pm-group").click(); // all of them
        assert.deepEqual(await ticked(), ASKED);
        await pick.locator(".pm-group").click(); // none
        await go(pick);
        await pick.waitFor();
        assert.deepEqual(await ticked(), []);
        assert.equal(await list.count(), 0);
        assert.equal(seen.checks.length, 2);

        // Hide accounts: the eye in the head shows the names, in the answers too
        await page.keyboard.press("Escape");
        await pick.waitFor({ state: "hidden" });
        await page.evaluate(() => { localStorage.setItem("magpie.maskEmails", "1"); });
        await page.reload(); // the editor open comes back by itself
        await chip.waitFor();
        await chip.click({ button: "right" });
        await menu.getByRole("menuitem", { name: await tr("Check each account's model"), exact: true }).click();
        await pick.waitFor();
        const names = (l) => l.locator(".pm-item:not(.pm-group):not(.pm-go) .pm-name").allTextContents();
        await page.waitForFunction(() => document.querySelectorAll(".served-pick .pm-name .pii").length === 4);
        assert.ok(!(await names(pick)).some((n) => ASKED.includes(n)), "hidden at first");
        await go(pick);
        await list.waitFor();
        await page.waitForFunction(() => document.querySelectorAll(".served-tests .pm-note .tdot.wait").length === 0);
        assert.ok(!(await names(list)).some((n) => ASKED.includes(n)), "hidden in the answers");
        const eye = list.locator(".pm-head .acct-eye");
        assert.equal(await eye.getAttribute("title"), await tr("Show these accounts"));
        await eye.click();
        await page.waitForFunction(() => !document.querySelector(".served-tests .pm-name .pii"));
        assert.deepEqual(await names(list), ASKED, "shown by the eye, the answers kept");
        assert.equal(await list.locator(".pm-note .tdot").count(), 4);
        assert.deepEqual(errors, []);
      });
    }
  }
}
