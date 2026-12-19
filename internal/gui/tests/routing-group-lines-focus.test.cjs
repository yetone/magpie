// Run with Node's test runner and Playwright on the module path; see README.md.
// A group card's saving line and Tokens row come in as their readings
// do, also while focus is in the groups: the filter in use, or a button
// the reader clicked, which Chrome keeps focused (chen on Discord, 12-19:
// Savings on group cards On, and no card had its line, on the Docker web
// GUI, where the week's first read is slow). The cards were drawn again
// only with focus out of them, and a reading that landed meanwhile was
// never drawn. Now each line is put in place at once, the field in use
// kept, focused and where it was, and the cards drawn whole once focus
// leaves. A read that failed is asked again by itself. Every language,
// Chromium and WebKit, wide and a phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/cheap", name: "cheap", providerName: "A", icon: "generic" },
  { id: "b/dear", name: "dear", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[0].toUpperCase() }));
const groups = ["mix", "even", "idle", "other"].map((id) => ({ id, name: id[0].toUpperCase() + id.slice(1), members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) }));
const savings = { mix: { cost: 1.95, alone: 8.25, member: "b/dear", calls: 2 } };
const day = (k) => { const d = new Date(); d.setDate(d.getDate() - 13 + k); return d.toISOString().slice(0, 10); };
const tokens = { days: [...Array(14)].map((_, k) => day(k)), groups: { mix: [...Array(14)].map(() => 1_000_000) } };
const lines = {
  en: "$1.95 in 7 days, $6.30 less than on B · dear alone",
  zh: "近 7 天 $1.95，比全用 B · dear 省 $6.30",
  "zh-TW": "近 7 天 $1.95，比全用 B · dear 省 $6.30",
  ja: "直近 7 日で $1.95、B · dear だけより $6.30 安い",
  de: "$1.95 in 7 Tagen, $6.30 weniger als nur mit B · dear",
  ko: "7일간 $1.95, B · dear만 쓸 때보다 $6.30 절감",
};

// o.savings: the answers to /api/groups/savings in turn, the last kept,
// "fail" a 500; o.held: a promise each read waits on; o.asked: the reads
function serve(lang, web, o) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/groups/savings") {
      const n = o.asked.push(Date.now());
      if (o.held) await o.held;
      const answer = o.savings[Math.min(n, o.savings.length) - 1];
      if (answer === "fail") return r.fulfill({ status: 500, contentType: "text/plain", body: "down" });
      return json(answer);
    }
    if (url.pathname === "/api/usage/groups") {
      if (o.held) await o.held;
      return json(tokens);
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

async function open(t, engine, lang, width, web, o) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-routing-group-lines-focus.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  o.asked = [];
  await page.route("**/*", serve(lang, web, o));
  await page.goto("http://magpie.test/?view=groups");
  await page.locator('#view-groups .rt-group[data-id="other"]').waitFor({ timeout: boot });
  return { page, errors };
}
const asked = async (page, o, n = 1) => {
  for (let i = 0; i < 150 && o.asked.length < n; i++) await page.waitForTimeout(100);
  assert(o.asked.length >= n, `asked ${n}×`);
};
const isFocused = (loc) => loc.evaluate((e) => e === document.activeElement);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(lines)) {
    for (const { width, web } of [{ width: 1280, web: false }, { width: 390, web: true }]) {
      test(`${engine} ${lang} ${width}px: the week and the tokens read while the filter is in use are on the cards at once`, async (t) => {
        let release;
        const o = { savings: [savings], held: new Promise((ok) => { release = ok; }) };
        const { page, errors } = await open(t, engine, lang, width, web, o);
        const view = page.locator("#view-groups");
        await asked(page, o);
        const filter = view.locator(".rt-gsec input.rt-gfilter");
        await filter.focus();
        const top = (await filter.boundingBox()).y, scrolled = await view.evaluate((v) => v.scrollTop);
        assert.equal(await view.locator(".rt-gsave").count(), 0, "none before the week is read");
        const answered = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/groups/savings");
        release();
        await answered;
        const line = view.locator('.rt-group[data-id="mix"] .rt-gsave');
        await line.waitFor({ timeout: 5000 });
        await view.locator('.rt-group[data-id="mix"] .rt-gtok').waitFor({ timeout: 5000 });
        assert.equal((await line.textContent()).trim(), lines[lang]);
        assert.equal(await view.locator(".rt-gsave").count(), 4, "a line on each group of two");
        // where groupRow puts them: Tokens, then the saving line, last in
        // the card's lines
        assert.deepEqual(await view.locator('.rt-group[data-id="mix"] > .main').evaluate((m) => [...m.children].map((c) => c.classList.contains("rt-gtok") ? "tok" : c.classList.contains("rt-gsave") ? "save" : "").filter(Boolean)), ["tok", "save"]);
        assert.equal(await line.evaluate((e) => !e.nextElementSibling), true, "the card's last line");
        assert.equal(await isFocused(filter), true, "the filter kept its focus");
        assert(Math.abs((await filter.boundingBox()).y - top) < 1, "the filter stayed where it was");
        assert.equal(await view.evaluate((v) => v.scrollTop), scrolled, "the view didn't scroll");
        // typed into, the filter narrows the cards as ever, the lines kept
        await filter.type("mix");
        await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group[data-id]").length === 1);
        assert.equal(await view.locator('.rt-group[data-id="mix"] .rt-gsave').count(), 1);
        await filter.fill("");
        await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group[data-id]").length === 4);
        // focus gone: the cards drawn whole, each line on it once
        const drawn = await view.locator('.rt-group[data-id="mix"]').elementHandle();
        await filter.evaluate((e) => e.blur());
        await page.waitForFunction((d) => !d.isConnected, drawn);
        assert.equal(await view.locator(".rt-gsave").count(), 4);
        assert.equal(await view.locator('.rt-group[data-id="mix"] .rt-gsave').count(), 1);
        assert.equal(await view.locator('.rt-group[data-id="mix"] .rt-gtok').count(), 1);
        assert.deepEqual(errors, []);
      });
    }
  }
  test(`${engine}: the week read while a card's button keeps focus is on the cards, the button kept`, async (t) => {
    let release;
    const o = { savings: [savings], held: new Promise((ok) => { release = ok; }) };
    const { page, errors } = await open(t, engine, "en", 1280, false, o);
    const view = page.locator("#view-groups");
    await asked(page, o);
    const button = view.locator('.rt-group[data-id="other"] button').first();
    await button.focus();
    const answered = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/groups/savings");
    release();
    await answered;
    await view.locator('.rt-group[data-id="mix"] .rt-gsave').waitFor({ timeout: 5000 });
    assert.equal(await view.locator(".rt-gsave").count(), 4);
    assert.equal(await isFocused(button), true, "the button kept its focus");
    assert.deepEqual(errors, []);
  });
  test(`${engine}: a week whose read failed is asked again, and drawn`, async (t) => {
    const o = { savings: ["fail", savings] };
    const { page, errors } = await open(t, engine, "en", 1280, false, o);
    const view = page.locator("#view-groups");
    await asked(page, o);
    await page.waitForTimeout(300);
    assert.equal(await view.locator(".rt-gsave").count(), 0, "no line while the week is unknown");
    await view.locator('.rt-group[data-id="mix"] .rt-gsave').waitFor({ timeout: 20000 });
    assert.equal(o.asked.length, 2, "asked once more");
    assert(o.asked[1] - o.asked[0] < 15000, `again within 15s, not a minute on (${o.asked[1] - o.asked[0]}ms)`);
    assert.equal(await view.locator(".rt-gsave").count(), 4);
    assert.deepEqual(errors, []);
  });
}
