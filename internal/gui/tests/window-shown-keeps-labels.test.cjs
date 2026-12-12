// Run with Node's test runner and Playwright on the module path; see README.md.
// A window shown again lays out only what changed (Fishking Li on Discord:
// on Windows the panel hitched as it opened and the main window, opened
// from minimised, came up wrong and then right). Each show reads the state
// again, and that sets the language again; setting it rewrote every
// label, tooltip and placeholder of the page in the same words, so the
// whole page was laid out anew on every show. Here the window and the
// panel are hidden and shown with nothing changed: the language is set
// again, and no [data-t] label's text, [data-tt] tooltip or [data-tp]
// placeholder is written. A language changed while hidden still reaches
// every label. Chromium and WebKit, every language; the API is faked.
// MAGPIE_ASSETS selects older assets to see it fail; BROWSER and LANGS
// narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const agents = ["codex", "claude", "gemini", "opencode"].map((id) => ({ id, name: id, icon: "generic", installed: true, fields: [] }));

function server(ctl) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${ctl.lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: structuredClone(agents), profiles: [], settings: { lang: ctl.lang, theme: "light" }, gateway: "127.0.0.1:3425" });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// hidden, then shown, as the app tells the page; resolves once the show's
// state read has set the language again, with every label write seen
// meanwhile
function hideAndShow(page) {
  return page.evaluate(async () => {
    // a read still under way takes the show in (loadBack): let it end
    while (window.loadBack?.flight) await window.loadBack.flight.done.catch(() => {});
    const writes = [];
    const seen = (ms) => {
      for (const m of ms) {
        const e = m.type === "characterData" ? m.target.parentElement : m.target;
        if (!e || e.nodeType !== 1) continue;
        // what a label already said, written over; a label drawn new
        // meanwhile is given its words once, as it should be
        const label = e.closest("[data-t]");
        if (m.type === "characterData" || m.type === "childList" && m.removedNodes.length) {
          if (label) writes.push("text of " + label.dataset.en);
        } else if (m.type === "attributes" && m.oldValue !== null) {
          if (m.attributeName === "title" && e.matches("[data-tt]")) writes.push("title of " + e.dataset.enTitle);
          else if (m.attributeName === "placeholder" && e.matches("[data-tp]")) writes.push("placeholder of " + e.dataset.enPlaceholder);
        }
      }
    };
    const mo = new MutationObserver(seen);
    let set = 0;
    const was = window.setLocale;
    const relanged = new Promise((done) => {
      window.setLocale = (...a) => { const r = was(...a); set++; done(); return r; };
    });
    mo.observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true, attributeOldValue: true, attributeFilter: ["title", "placeholder"] });
    try {
      window.magpieWindowVisibility(false);
      window.magpieWindowVisibility(true);
      await Promise.race([relanged, new Promise((_, no) => setTimeout(() => no(new Error("the show never read the state again")), 20e3))]);
      seen(mo.takeRecords());
      return { set, writes: [...new Set(writes)] };
    } finally {
      mo.disconnect();
      window.setLocale = was;
    }
  });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a window shown again writes no label anew", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const q of ["", "?mode=panel"]) {
        await t.test(lang + (q ? " panel" : " window"), async () => {
          const ctl = { lang };
          const context = await browser.newContext({ viewport: q ? { width: 440, height: 520 } : { width: 980, height: 640 } });
          try {
            const page = await context.newPage();
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", server(ctl));
            await page.goto("http://magpie.test/" + q);
            await page.waitForLoadState("networkidle");
            await page.waitForFunction(() => document.querySelectorAll("[data-t]").length > 20);
            const { set, writes } = await hideAndShow(page);
            assert.ok(set >= 1, "the language wasn't set again as the window was shown");
            assert.deepEqual(writes, [], "labels written again in the same words as the window was shown");
            // a language changed while hidden still reaches every label
            const next = lang === "de" ? "ja" : "de";
            ctl.lang = next;
            await hideAndShow(page);
            const after = await page.evaluate(() => ({
              lang: document.documentElement.lang,
              said: [...document.querySelectorAll("[data-t]")].filter((e) => e.dataset.en && t(e.dataset.en) !== e.dataset.en && e.textContent === t(e.dataset.en)).length,
              wrong: [...document.querySelectorAll("[data-t]")].filter((e) => e.dataset.en !== undefined && e.textContent !== t(e.dataset.en)).map((e) => e.dataset.en).slice(0, 5),
            }));
            assert.deepEqual(after.wrong, [], "labels left in the old language");
            assert.ok(after.said > 10, after.said + " labels in the new language");
            assert.equal(after.lang, next === "de" ? "de-DE" : "ja-JP");
            assert.deepEqual(errors, []);
          } finally {
            await context.close();
          }
        });
      }
    }
  });
}
