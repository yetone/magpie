// Run with Node's test runner and Playwright on the module path; see README.md.
// Anifalak on Discord: a group set to Stays: Strict may refuse a
// conversation whose key or account is gone from it (switched off,
// deleted, taken out, or its member pinned to another account) rather
// than route it anew: the agent is told to start a new conversation.
// "Account gone" sits under the group editor's Advanced, right under
// Stays, shown only while Stays is Strict; Route anew is its default.
// Every save the page makes of the group carries it back (the editor's
// Save, a pick in the card's routing menu); Stays set to anything else
// saves it off. In every language, at a narrow width too, Chromium and
// WebKit; no native select, and a click never scrolls the page.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "office-a/m", name: "m", providerName: "Office A", icon: "generic" },
  { id: "office-b/m", name: "m", providerName: "Office B", icon: "generic" },
];
const members = ["office-a/m", "office-b/m"];
const group = (id, name, extra) => ({ id, name, members, routing: "order", ready: true, memberInfo: members.map((m) => ({ id: m, ready: true })), ...extra });
const groups = () => ({ models, pools: [], groups: [
  group("kept", "Kept", { affinity: "strict", noReroute: true }),
  group("strict", "Strict group", { affinity: "strict" }),
  group("plain", "Plain", { routing: "" }), // nothing under Advanced set, so it is folded
] });
const KEYS = ["Account gone", "Route anew", "Refuse it"];

function serve(lang, posts) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    // the editor's dry plan of where requests would go: a read, not a save
    if (url.pathname === "/api/groups/plan") return json({});
    if (r.request().method() !== "GET" && url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [900, 560]) {
      test(`${engine} ${lang} ${width}px: a strict group refuses a conversation whose account is gone, set under Advanced and saved`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 2000 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=groups");
        await page.locator('.rt-group[data-id="kept"]').waitFor();
        if (lang !== "en") assert.deepEqual(await page.evaluate(([keys, lang]) => keys.filter((k) => !I18N[lang][k]), [KEYS, lang]), [], "translated");
        const w = Object.fromEntries(await page.evaluate((ks) => ks.map((k) => [k, t(k)]), [...KEYS, "Edit", "Save", "Stays", "Strict", "Session"]));
        const last = () => posts.filter((p) => p.path === "/api/groups/save").at(-1)?.body;
        const ed = page.locator(".rt-gedit");
        const label = (s) => ed.locator("details.rt-gadv label", { hasText: new RegExp(`^${s}$`) });
        const field = (s) => label(s).locator("xpath=following-sibling::div[1]");
        const seg = (s, name) => field(s).locator("button.opt", { hasText: new RegExp(`^${name}$`) });
        const open = async (id) => {
          await page.locator(`.rt-group[data-id="${id}"]`).locator("button", { hasText: w.Edit }).click();
          await ed.waitFor();
        };
        const save = async () => {
          await ed.locator("button.primary", { hasText: w.Save }).click();
          await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
          return last();
        };
        const advOpen = () => ed.locator("details.rt-gadv").evaluate((d) => d.open);
        const gone = w["Account gone"];

        // set: Advanced open on Strict, Refuse picked right under Stays
        await open("kept");
        assert.equal(await advOpen(), true, "Advanced is open under Strict");
        assert.equal(await label(gone).isVisible(), true, "shown under Strict");
        assert.equal(await seg(gone, w["Refuse it"]).getAttribute("aria-pressed"), "true");
        assert.equal(await label(w.Stays).evaluate((l, gone) => l.nextElementSibling?.nextElementSibling?.textContent === gone, gone), true, "right under Stays");
        assert.equal(await page.locator("select").count(), 0, "no native select");
        assert.equal(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        const box = await ed.boundingBox();
        for (const b of await field(gone).locator("button.opt").evaluateAll((os) => os.map((o) => { const r = o.getBoundingClientRect(); return { x: r.x, r: r.right }; }))) {
          assert.ok(b.x >= box.x - 1 && b.r <= box.x + box.width + 1, `an option past the editor's edge: ${JSON.stringify(b)} in ${JSON.stringify(box)}`);
        }
        let saved = await save();
        assert.equal(saved.affinity, "strict");
        assert.equal(saved.noReroute, true, "the editor's Save keeps it");

        // Stays set to another: hidden, saved off
        await open("kept");
        await seg(w.Stays, w.Session).click();
        assert.equal(await label(gone).isVisible(), false, "hidden under Session");
        saved = await save();
        assert.equal(saved.affinity, "session");
        assert.equal(saved.noReroute, false, "Session saves it off");

        // Strict without it: Route anew, the default; Refuse picked is saved
        await open("strict");
        assert.equal(await seg(gone, w["Route anew"]).getAttribute("aria-pressed"), "true", "Route anew is the default");
        const refuse = seg(gone, w["Refuse it"]);
        await refuse.scrollIntoViewIfNeeded();
        const y = await page.evaluate(() => document.scrollingElement.scrollTop), sent = posts.length;
        await refuse.click();
        assert.equal(await refuse.getAttribute("aria-pressed"), "true");
        assert.equal(await page.evaluate(() => document.scrollingElement.scrollTop), y, "a click never scrolls the page");
        await page.waitForTimeout(200);
        assert.equal(posts.length, sent, "nothing is sent before the Save");
        assert.equal((await save()).noReroute, true, "picked, saved");

        // Auto: folded, hidden; Strict picked shows it, Route anew saved
        await open("plain");
        assert.equal(await advOpen(), false, "Advanced stays folded without Stays set");
        await ed.locator("details.rt-gadv > summary").click();
        assert.equal(await label(gone).isVisible(), false, "hidden under Auto");
        await seg(w.Stays, w.Strict).click();
        assert.equal(await label(gone).isVisible(), true, "shown once Strict is picked");
        saved = await save();
        assert.equal(saved.affinity, "strict");
        assert.equal(saved.noReroute, false, "Route anew saves it off");

        // a pick in the card's routing menu keeps it
        const n = posts.length;
        await page.locator('.rt-group[data-id="kept"] button.rt-groute').click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        await menu.locator('.pm-item[aria-checked="false"]').first().click();
        for (let i = 0; i < 100 && posts.length === n; i++) await page.waitForTimeout(20); // the post is the state waited for
        assert.notEqual(last().routing, "order", "the menu's pick was saved");
        assert.equal(last().noReroute, true, "a routing pick keeps it");
        assert.deepEqual(errors, []);
      });
    }
  }
}
