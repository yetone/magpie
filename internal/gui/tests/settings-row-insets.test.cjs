// Run with Node's test runner and Playwright on the module path; see README.md.
// Every row of every Settings tab holds what it shows evenly between its
// top and its bottom: Privacy's Try it box sat 10px plus the row's padding
// under the row's top and only the padding over its bottom, as the row kept
// a gap for its line, which rests out of sight where a pointer can hover
// (Guanran928 on X: "what is this padding"). The space between a row's parts
// goes with each part, so a part out of sight takes its space with it.
// Every tab, with Try it's result shown too; Chromium and WebKit, every
// language, a wide window and a narrow one, the pointer on no row; no
// backend, the API is faked. (On a phone the lines show, and the rows stack
// their parts on purpose; that layout is not what this holds.)
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const TABS = ["general", "models", "network", "privacy", "usage", "sync", "otel", "about"];
const SIZES = [{ width: 1100, web: false }, { width: 640, web: false }];

function serve(lang, web) {
  const settings = { theme: "light", lang, redact: true, redactPersonal: true };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/masking/preview") return json({ text: req.postDataJSON().text, hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// each shown row: how far its first shown part is under its top, and its
// last over its bottom. A part is a box with nothing inside it, or a
// control; a line resting out of sight (clipped to 1px) is not one
const uneven = (p) => p.evaluate(() => {
  const out = [];
  for (const row of document.querySelectorAll("#view-settings .row.pref")) {
    if (!row.getClientRects().length || row.closest("[hidden]")) continue;
    const rb = row.getBoundingClientRect();
    if (rb.height < 5) continue;
    let top = Infinity, bot = -Infinity;
    for (const n of row.querySelectorAll("*")) {
      if (n.children.length && !n.matches("button, input, textarea, .segs, .seg")) continue;
      if (n.closest("svg") && n.tagName !== "svg") continue;
      let gone = false;
      for (let e = n; e && e !== row; e = e.parentElement) {
        const s = getComputedStyle(e);
        if (s.display === "none" || s.visibility === "hidden" || s.opacity === "0" || s.clipPath !== "none") { gone = true; break; }
      }
      if (gone) continue;
      const r = n.getBoundingClientRect();
      if (r.width <= 1.5 || r.height <= 1.5) continue;
      top = Math.min(top, r.top);
      bot = Math.max(bot, r.bottom);
    }
    if (top === Infinity) continue;
    const above = top - rb.top, below = rb.bottom - bot;
    if (Math.abs(above - below) > 3) out.push({ row: row.id || row.className, text: row.innerText.slice(0, 40).replace(/\n/g, " | "), above: +above.toFixed(1), below: +below.toFixed(1) });
  }
  return out;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": every Settings row holds its parts evenly between its top and bottom", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const { width, web } of SIZES) {
        await t.test(`${lang} ${width}${web ? " web" : ""}`, async () => {
          const errors = [];
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", hasTouch: web, isMobile: web && engine === "chromium" });
          const p = await ctx.newPage();
          p.setDefaultTimeout(8000);
          p.setDefaultNavigationTimeout(60000);
          // WebKit reports a fixture's /api read that the next tab's goto cut
          // off as an access-control page error (#1350): let those off, in
          // WebKit only
          p.on("pageerror", (e) => { if (engine === "webkit" && /due to access control checks/.test(`${e.message}\n${e.stack || ""}`)) return; errors.push(e.message); });
          await p.route("**/*", serve(lang, web));
          const bad = [];
          for (const tab of TABS) {
            await p.goto("http://magpie.test/?view=settings&tab=" + tab);
            await p.locator("#view-settings .row.pref:visible").first().waitFor();
            await p.waitForTimeout(300);
            if (!web) await p.mouse.move(1, 1); // the pointer on no row: the lines rest out of sight
            for (const x of await uneven(p)) bad.push({ tab, ...x });
            if (tab !== "privacy") continue;
            // Try it, its box only and then its result under it
            const area = p.locator("#maskTryList .mask-try-in");
            await area.waitFor();
            if (process.env.ARTIFACT_DIR) {
              await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
              await area.scrollIntoViewIfNeeded();
              await p.locator("#maskTryList").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-try-it.png`) });
            }
            await area.fill("Deploy with key sk-proj-x");
            await p.locator("#maskTryList .mask-try-out:not([hidden])").waitFor();
            if (!web) await p.mouse.move(1, 1);
            for (const x of await uneven(p)) if (/mask-try/.test(x.row)) bad.push({ tab: "privacy, Try it's result shown", ...x });
          }
          assert.deepEqual(bad, [], "a row's parts sit farther from one edge than from the other");
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
