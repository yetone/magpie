// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (Docker web UI, zh): the Routing page's small bars, one
// per account under a request and in the accounts list, should be a
// neutral grey, not a colour. Their fill is the grey of the same
// account's meters on Providers (.acc .aq-track), full ones that meter's
// darker grey, on Usage's track; colour on that page tells what a request
// did. Both engines, every language, light and dark, wide and narrow; no
// backend, the API is faked here. MAGPIE_ASSETS runs it on older assets.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const nowMs = Date.now(), now = new Date(nowMs).toISOString(), iso = (ms) => new Date(ms).toISOString();
const acct = (provider, name, user, used, extra) => ({ provider, name, kind: "subscription", icon: "generic", plan: "Pro", user, readAt: now,
  windows: [{ name: "5h", used, resetsAt: iso(nowMs + 3600e3) }, { name: "Weekly", used: used / 2, resetsAt: iso(nowMs + 3 * 864e5) }], ...extra });
const quotas = [
  acct("codex", "Codex", "a@example.com", 40, { lastServedAt: now, resets: { count: 2 } }),
  acct("codex", "Codex", "b@example.com", 70),
  // brief accounts that check in: the row under one is a check-in row
  acct("trae", "Trae", "t1@example.com", 20, { checkins: true, lastServedAt: now }),
  acct("trae", "Trae", "t2@example.com", 60, { checkins: true }),
  acct("trae", "Trae", "t3@example.com", 30, { checkins: true }),
];
const accts = [
  { id: "acct-1", provider: "codex", name: "Codex", who: "work@example.com", kind: "account", model: "gpt-6", known: true, used: 30, plan: "Plus" },
  { id: "acct-2", provider: "codex", name: "Codex", who: "spare@example.com", kind: "account", model: "gpt-6", known: true, used: 95, plan: "Pro" },
];
const route = { id: 7, seq: 7, time: iso(nowMs - 2000), agent: "codex", model: "gpt-6", provider: "codex", done: true, status: 200, ms: 900, tokens: 1500,
  order: accts, tries: [{ id: "acct-1", model: "gpt-6", start: iso(nowMs - 2000), done: true, ms: 800, status: 200 }] };

function serve(lang, theme) {
  const settings = { theme, lang, tray: "panel", quotaLeft: true, currency: "usd" };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// each bar's track and fill colours, beside the Usage overview's .quota-track
// and a Providers account meter's fill (.acc .aq-track) drawn on the same page
const bars = (page, sel) => page.evaluate((sel) => {
  const probe = document.createElement("div");
  probe.className = "quota-track";
  probe.append(document.createElement("i"));
  document.body.append(probe);
  const usage = { track: getComputedStyle(probe).backgroundColor, fill: getComputedStyle(probe.firstChild).backgroundColor };
  probe.remove();
  const acc = document.createElement("div");
  acc.className = "acc";
  acc.innerHTML = '<span class="aq-w"><span class="aq-track"><i></i></span></span><span class="aq-w full"><span class="aq-track"><i></i></span></span>';
  document.body.append(acc);
  const [grey, full] = [...acc.querySelectorAll("i")].map((i) => getComputedStyle(i).backgroundColor);
  acc.remove();
  const seen = [...document.querySelectorAll(sel)].filter((b) => b.offsetParent).map((b) => ({
    track: getComputedStyle(b).backgroundColor, fill: getComputedStyle(b.querySelector("i")).backgroundColor, full: b.classList.contains("full"),
  }));
  return { usage, grey, full, seen };
}, sel);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: Routing's account bars are neutral grey`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const theme of ["light", "dark"]) for (const width of [1100, 420]) {
        const at = `${theme} ${width}px`;
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", colorScheme: theme });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.setDefaultTimeout(15000); // room for the boot on a loaded machine (#9917)
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, theme));
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-act .bar").first().waitFor();
        await page.locator(".rt-accts li:not(.nobar) > .bar").first().waitFor();
        for (const sel of [".rt-accts li:not(.nobar) > .bar", ".rt-act > .bar", ".rt-accts .wins .quota-track", ".rt-act .wq .quota-track"]) {
          const r = await bars(page, sel);
          if (sel.includes("> .bar")) assert.ok(r.seen.length > 0, `${at}: Routing draws ${sel}`);
          assert.notEqual(r.grey, r.usage.fill, `${at}: the probe tells grey from Usage's fill`);
          for (const b of r.seen) {
            assert.equal(b.track, r.usage.track, `${at}: Routing's ${sel} has Usage's track`);
            assert.equal(b.fill, b.full ? r.full : r.grey, `${at}: Routing's ${sel}${b.full ? " (full)" : ""} is filled grey, as Providers' meters`);
          }
        }
        assert.deepEqual(errors, [], at);
        await ctx.close();
      }
    });
  }
}
