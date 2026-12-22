// Run with Node's test runner and Playwright on the module path; see README.md.
// A switch between the sidebar's pages (My models' Providers, Routing,
// Routing groups and Gateway, and the groups above and below it) restyles
// the page it opens once, not twice (jimlee0824v2 on X: switching inside
// 我的模型 stuttered, the other groups less, the Library's sub-rows not). The title bar's room (app.js tools) was written on <html>, and
// each page's own title width changed it on every switch: a value there is
// every element's, so the whole open page was styled again on the next
// frame, Routing's ~12ms a time unthrottled. It is written on the title and
// the heads that read it, and a head up in the title bar still sits in it.
// Counted, not timed. In every language, Chromium and WebKit, at 1100px
// and 420px (the sidebar opened by its button); LANGS, WIDTHS and BROWSER
// narrow a run, and MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
// the sidebar's groups, top to bottom: My data, My models, Insights
const PAGES = ["sessions", "library", "artifacts", "providers", "routing", "groups", "gateway", "usage", "masking"];

const models = (p) => Array.from({ length: 6 }, (_, i) => ({ id: `${p}-model-${i}`, name: `${p} Model ${i}`, on: true, efforts: [], images: false }));
const providers = Array.from({ length: 4 }, (_, i) => ({
  id: "relay-" + i, name: "Relay " + i, icon: "openai", preset: "", host: `api.relay-${i}.example.com`, chat: `https://api.relay-${i}.example.com/v1`,
  models: models("relay-" + i), agents: [], key: { set: true, masked: "sk-…" + String(1000 + i) }, ready: true,
}));
const gmodels = providers.flatMap((p) => p.models.slice(0, 3).map((m) => ({ id: `${p.id}/${m.id}`, name: m.name, providerName: p.name, icon: "openai" })));
const groups = Array.from({ length: 3 }, (_, i) => ({ id: "g" + i, name: "Group " + i, members: gmodels.slice(i * 2, i * 2 + 3).map((m) => m.id), ready: true }));

function serve(lang) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: gmodels, pools: [], deciders: [], found: true, groups, links: {}, from: {} });
    if (url.pathname === "/api/providers") return json({ providers, presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" }, plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/progress") return json({ indexing: false });
    if (url.pathname === "/api/sessions/stats") return json({ days: [], agents: {} });
    if (url.pathname === "/api/masking/records") return json({ records: [], more: false });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname)) return r.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

const frames = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(r)))));

// open a page from the sidebar, as the reader does: the sidebar opened by
// its button first where the window is too narrow to keep it
async function open(page, v) {
  const b = page.locator(`#nav button[data-view="${v}"]`);
  if (!(await page.evaluate(() => document.body.classList.contains("side-nav")) && (await b.isVisible()))) await page.locator("#sideToggle").click();
  await b.click();
  await page.waitForFunction((v) => document.querySelector(`#nav button[data-view="${v}"]`)?.classList.contains("on") && !document.getElementById("view-" + v).hidden, v);
  await frames(page);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a switch between the sidebar's pages writes nothing on <html>", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(`${lang} ${width}px`, async (st) => {
        const context = await browser.newContext({ viewport: { width, height: 760 } });
        const page = await context.newPage();
        st.after(() => context.close());
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.waitForSelector('#nav button[data-view="providers"].on', { state: "attached", timeout: 15000 });
        await open(page, "providers");
        assert.equal(await page.evaluate(() => document.body.classList.contains("side-nav")), true, "beside the sidebar");
        // each page once, so whatever a first visit builds is built
        for (const v of PAGES) await open(page, v);

        await page.evaluate(() => {
          window.__rootStyle = [];
          new MutationObserver((rs) => { for (const r of rs) window.__rootStyle.push(`${r.oldValue || ""} → ${document.documentElement.getAttribute("style") || ""}`); })
            .observe(document.documentElement, { attributes: true, attributeFilter: ["style"], attributeOldValue: true });
        });
        const seen = [];
        for (const v of [...PAGES, ...PAGES]) {
          await open(page, v);
          for (const w of await page.evaluate(() => window.__rootStyle.splice(0))) seen.push(`${v}: ${w}`);
        }
        assert.deepEqual(seen, [], "a switch wrote <html>'s style, which restyles the whole open page again");

        // the title bar's room still reaches what reads it: Settings' tabs
        // up in the bar start where the room does, after the title
        await page.locator("#prefs").click();
        await page.waitForFunction(() => !document.getElementById("view-settings").hidden);
        await frames(page);
        const r = await page.evaluate(() => {
          const crumb = document.getElementById("crumb"), head = document.querySelector("#view-settings .set-head");
          let right = 0;
          for (const e of crumb.children) if (e.getClientRects().length) right = Math.max(right, e.getBoundingClientRect().right);
          return { room: parseFloat(getComputedStyle(crumb).getPropertyValue("--tools-l")), left: head.getBoundingClientRect().left, right, fixed: getComputedStyle(head).position };
        });
        assert.equal(r.fixed, "fixed", "Settings' tabs aren't up in the title bar");
        assert(Number.isFinite(r.room), "the title has no room measured");
        assert(Math.abs(r.left - r.room) <= 1, `Settings' tabs start at ${r.left}, the room at ${r.room}`);
        assert(r.left >= r.right, `Settings' tabs lie over the title: ${r.left} < ${r.right}`);
        assert.deepEqual(errors, []);
      });
    }
  });

  // the open page's shape (app.js navTopGo) goes to the row picked as one
  // animation the compositor plays, as the sub-rows' shape is a transition:
  // written each frame, it moved only as often as the page coming in let
  // the main thread, and each frame read the sidebar's layout
  test(engine + ": the sidebar's shape goes to the page picked as one animation, not a write a frame", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(`${lang} ${width}px`, async (st) => {
        const context = await browser.newContext({ viewport: { width, height: 760 } });
        const page = await context.newPage();
        st.after(() => context.close());
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.waitForSelector('#nav button[data-view="providers"].on', { state: "attached", timeout: 15000 });
        await open(page, "providers");
        for (const v of PAGES) await open(page, v);
        const seen = [];
        let moved = 0;
        for (const v of ["sessions", "gateway", "masking", "library", "routing"]) {
          if (!(await page.evaluate(() => document.body.classList.contains("side-nav")) && (await page.locator(`#nav button[data-view="${v}"]`).isVisible()))) await page.locator("#sideToggle").click();
          // the shape at rest first, then counted from the press to the rest
          await page.waitForFunction(() => !window.navTop?.raf);
          await page.evaluate(() => {
            const hl = document.querySelector("#nav > .nav-top-hl");
            window.__hl = { writes: 0, ran: false, from: hl.getBoundingClientRect().top };
            window.__hlWatch?.disconnect();
            window.__hlWatch = new MutationObserver((rs) => { window.__hl.writes += rs.length; });
            window.__hlWatch.observe(hl, { attributes: true, attributeFilter: ["style"] });
            const look = () => { if (hl.getAnimations().some((a) => a.playState === "running" && a.effect?.getKeyframes().some((k) => k.transform))) window.__hl.ran = true; if (window.navTop?.raf) requestAnimationFrame(look); };
            addEventListener("pointerdown", () => requestAnimationFrame(look), { once: true, capture: true });
          });
          await page.locator(`#nav button[data-view="${v}"]`).click();
          await page.waitForFunction((v) => !window.navTop?.raf && document.querySelector(`#nav button[data-view="${v}"]`)?.classList.contains("on"), v, { timeout: 8000 });
          const r = await page.evaluate((v) => {
            const hl = document.querySelector("#nav > .nav-top-hl"), row = document.querySelector(`#nav button[data-view="${v}"]`);
            return { ...window.__hl, at: hl.getBoundingClientRect().top, row: row.getBoundingClientRect().top };
          }, v);
          seen.push(`${v}: ${r.writes} writes, animated ${r.ran}`);
          assert(Math.abs(r.at - r.row) <= 1, `${v}: the shape rests at ${r.at}, its row at ${r.row}`);
          if (Math.abs(r.row - r.from) < 2) continue; // it had nowhere to go
          moved++;
          assert(r.ran, `${v}: the shape didn't move by an animation (${seen.join("; ")})`);
          assert(r.writes <= 4, `${v}: the shape's style was written ${r.writes} times on its way (${seen.join("; ")})`);
        }
        assert(moved >= 3, `the shape moved on ${moved} of five switches (${seen.join("; ")})`);
      });
    }
  });

  // pluginpages.js tells a plugin's page the theme on each change to
  // <html>; with no page there to hear it, it reads no computed style,
  // which laid the open page out again at once on each such write
  test(engine + ": a write on <html> with no plugin page reads no style", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(`${lang} ${width}px`, async (st) => {
        const context = await browser.newContext({ viewport: { width, height: 760 } });
        const page = await context.newPage();
        st.after(() => context.close());
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        await page.addInitScript(() => {
          const gcs = window.getComputedStyle;
          window.__rootReads = 0;
          window.getComputedStyle = function (e, ...rest) { if (e === document.documentElement) window.__rootReads++; return gcs.call(this, e, ...rest); };
        });
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=routing");
        await page.waitForSelector('#nav button[data-view="routing"].on', { state: "attached", timeout: 15000 });
        await frames(page);
        assert.equal(await page.locator("#view-plugins iframe, .view iframe").count(), 0, "a plugin page is open");
        const reads = await page.evaluate(async () => {
          const st = document.documentElement.style, out = [];
          for (const v of ["1px", "2px", "3px"]) {
            window.__rootReads = 0;
            st.setProperty("--probe", v);
            await new Promise((r) => setTimeout(r));
            out.push(window.__rootReads);
          }
          return out;
        });
        assert.deepEqual(reads, [0, 0, 0], "a write on <html> read its computed style with nobody to tell");
      });
    }
  });
}
