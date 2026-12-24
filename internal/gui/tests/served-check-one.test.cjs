// Run with Node's test runner and Playwright on the module path; see README.md.
// zyh6036 on X (#9435): can one ChatGPT account be checked for a model
// swapped behind its name? There is no other account to set its speed or
// top_p beside, so a model chip's right-click has Check which model answers,
// one small request, and its result is what the backend said and no more:
// the model it named, another one marked so, or that it named none, which is
// told as not known and never as all right. The account's row says Another
// model from the calls already made. Nothing is sent but on the user's click.
// In every language, down to a phone's width, in Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const USER = "a@gmail.com", OFF = "b@gmail.com", MODEL = "gpt-6.1", OTHER = "gpt-5.6-luna", NAME = "GPT-6.1";
const row = (off) => ({
  id: "codex", name: "ChatGPT", icon: "openai", chat: "", responses: "https://chatgpt.com/backend-api/codex", anthropic: "", catalog: "", routing: "smart",
  models: [{ id: MODEL, name: NAME, on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {}, proxy: "",
  account: { agent: "codex", agentName: "Codex", user: USER, builtin: "codex", logins: [{ user: USER, active: true, on: true }, ...(off ? [{ user: OFF, active: false, on: false }] : [])] },
  ...(off ? { testPicks: [{ id: USER, name: USER }, { id: OFF, name: OFF, note: "Off" }] } : {}),
  servedCheck: 1,
});
// the account's calls: most answered by another model, and one model far
// slower than calls the account now off once made
const stats = { provider: "codex", models: [MODEL], accounts: [
  { account: USER, model: MODEL, n: 30, latest: 20, moved: 17, served: OTHER, tps: 60, speed_n: 25, verdict: "moved" },
  { account: USER, model: "gpt-5.5", n: 30, latest: 20, moved: 0, tps: 20, speed_n: 25, others_tps: 60, others_n: 50, verdict: "slower" },
] };
const answers = {
  asked: { ok: true, named: MODEL },
  moved: { ok: true, named: OTHER, served: OTHER, moved: true },
  none: { ok: true },
  wrong: { ok: false, wrong: true, named: MODEL, error: "the reply was not the count asked for" },
  wrongNone: { ok: false, wrong: true, error: "the reply was not the count asked for" },
  refused: { ok: false, error: "The usage limit has been reached" },
};
const SAID = "The backend said {model} answered", NONE = "The backend didn't say which model answered, so there is no telling whether it was another model.";
const NEW = ["Check which model answers", SAID, NONE];

function serve(lang, seen, now) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [row(now.off)], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/served/stats") return json({ ...stats, accounts: stats.accounts.filter((a) => !now.slow || a.verdict === "slower") });
    if (url.pathname === "/api/served/check") {
      seen.push(route.request().postDataJSON());
      await new Promise((r) => { now.go = r; });
      return json({ provider: "codex", model: MODEL, lone: true, accounts: [{ account: USER, id: "x0", ms: 2400, tps: 58, output: 120, top_p: 0.98, ...answers[now.answer] }] });
    }
    if (url.pathname === "/api/provider/test") { seen.push("test"); return json({ results: [] }); }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [980, 420, 390]) {
      test(`${engine} ${lang} ${width}px: one account is told what the backend said, and no more`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        // 390px has the only one on beside one that is off
        const errors = [], seen = [], now = { off: width === 390, answer: "asked", go: null };
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, seen, now));
        await page.goto("http://magpie.test/?view=providers");
        await page.waitForFunction(() => typeof t === "function");
        const tr = (k, vars = {}) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
        if (lang !== "en") {
          assert.deepEqual(await page.evaluate(([lang, keys]) => keys.filter((k) => !I18N[lang]?.[k]), [lang, NEW]), [], `every string has its ${lang}`);
        }
        await page.locator(".row.provider", { hasText: "ChatGPT" }).first().click();

        // the row: the backend's word from the calls already made, no speed
        const mark = page.locator(`.editor .accts .acc[data-account-id="${USER}"] .acc-line > .served-mark`);
        await mark.waitFor();
        assert.equal(await mark.count(), 1);
        assert.equal(await mark.locator(".sword").textContent(), await tr("Another model"));
        assert.equal(await mark.getAttribute("title"), await tr("The backend said {served} answered {moved} of this account's latest {n} {model} requests", { served: OTHER, moved: 17, n: 20, model: MODEL }));
        const mb = await mark.boundingBox();
        assert.ok(mb.x >= 0 && mb.x + mb.width <= width, `the mark fits: ${JSON.stringify(mb)}`);
        assert.deepEqual(seen, [], "opening the page asks nothing");

        const menu = page.locator(".pop.row-menu"), list = page.locator(".pop.proto-menu.served-tests");
        const chip = page.locator(".editor .mchips .mchip", { hasText: NAME });
        const shot = async (name) => { if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `one-${name}-${engine}-${lang}-${width}.png`) }); };
        const settled = (l) => l.evaluate((b) => Promise.all(b.getAnimations().map((a) => a.finished)));
        const ask = async (answer) => {
          now.answer = answer;
          now.go = null;
          await chip.click({ button: "right" });
          await menu.waitFor();
          const items = await menu.getByRole("menuitem").allTextContents();
          assert.ok(!items.some((x) => x.includes("Check each account's model")) && !items.includes(await tr("Check each account's model")), items.join(" | "));
          await settled(menu);
          if (answer === "moved") await shot("menu");
          await menu.getByRole("menuitem", { name: await tr("Check which model answers"), exact: true }).click();
          await list.waitFor();
          assert.equal(await list.locator(".pm-head").textContent(), MODEL);
          assert.deepEqual(await list.locator(".pm-name").allTextContents(), [USER, await tr("Check again")]);
          assert.equal(await list.locator(".pm-note").first().textContent(), await tr("Testing…"));
          for (const end = Date.now() + 8000; !now.go && Date.now() < end;) await page.waitForTimeout(20);
        };
        await chip.waitFor();
        await chip.scrollIntoViewIfNeeded();

        const another = await tr("Another model");
        for (const [answer, says, dot, why] of [
          ["asked", await tr(SAID, { model: MODEL }), "tdot", []],
          ["moved", another + " · " + await tr(SAID, { model: OTHER }), "tdot warn", []],
          ["none", await tr(NONE), "tdot", []],
          // a wrong count is a fact, in no warning's colour
          ["wrong", await tr(SAID, { model: MODEL }), "tdot", [await tr("Wrong answer")]],
          ["wrongNone", await tr(NONE), "tdot", [await tr("Wrong answer")]],
          ["refused", answers.refused.error, "tdot bad", []],
        ]) {
          await ask(answer);
          now.go();
          await list.locator(".pm-note .tdot:not(.wait)").waitFor();
          assert.equal(await list.locator(".pm-note").first().textContent(), says, answer);
          assert.equal((await list.locator(".pm-note .tdot").getAttribute("class")).trim(), dot, answer + "'s dot");
          assert.deepEqual(await list.locator(".pm-why").allTextContents(), why, answer);
          // no all-clear, no speed, no time, no top_p
          const all = await list.textContent() + await page.locator("#status").textContent();
          for (const no of [await tr("Right"), await tr("slower than the others"), "tok/s", "top_p", "0.98"]) assert.ok(!all.includes(no), `${answer}: ${all}`);
          await settled(list);
          const box = await list.boundingBox();
          assert.ok(box.x >= 0 && box.x + box.width <= width && box.y >= 0 && box.y + box.height <= 760, `${answer}: the menu fits: ${JSON.stringify(box)}`);
          assert.deepEqual(await list.locator(".pm-note, .pm-why, .pm-head").evaluateAll((es) => es.filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent)), [], "nothing is cut off");
          await shot(answer);
          await page.keyboard.press("Escape");
          await list.waitFor({ state: "hidden" });
        }
        assert.deepEqual(seen, Array(6).fill({ provider: "codex", model: MODEL }), "one request a click");

        // closed before the answer came: the footer says it
        for (const [answer, says] of [["none", await tr(NONE)], ["wrongNone", await tr("Wrong answer") + " · " + await tr(NONE)]]) {
          await ask(answer);
          await page.keyboard.press("Escape");
          await list.waitFor({ state: "hidden" });
          now.go();
          await page.waitForFunction((s) => document.querySelector("#status").textContent === s, MODEL + ": " + says);
          assert.equal((await page.locator("#status").getAttribute("class")).includes("ok"), false, "not said to be all right");
        }
        assert.equal(seen.length, 8);

        // calls slower than those of an account now off mark nothing
        now.slow = true;
        const read = page.waitForResponse("**/api/served/stats");
        await page.reload(); // the editor open comes back by itself
        await read;
        await page.waitForFunction(() => window.servedMarks && document.querySelector(".editor .accts .acc[data-account-id]"));
        await page.evaluate(() => servedMarks(document.querySelector(".editor .accts"), { id: "codex", servedCheck: 1 }));
        assert.equal(await page.locator(".editor .accts .acc .served-mark").count(), 0, "no speed is said of a lone account");
        assert.equal(seen.length, 8);
        assert.deepEqual(errors, []);
      });
    }
  }
}
