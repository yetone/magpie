// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (Docker web UI, zh): the Routing page's short bars, one
// per window on a row's line of windows and in the accounts list, should
// be a neutral grey, not a colour; a row's long bar, under its name (a
// fold's too), stays Usage's blue ("长的进度条不变，蓝色；下面短的进度条：
// 灰色"). The short ones' fill is the light grey of the Groups page's plan
// bars (.rt-gplan .rt-pbar: --fg-2 at half opacity; chen again: --fg-2
// alone read nearly black), full ones --fg at that opacity; every bar is
// on Usage's track. Both engines, every language, light and dark,
// wide and narrow; no backend, the API is faked here. MAGPIE_ASSETS runs
// it on older assets.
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
  // three Claude seats, folded into one row on the stage
  ...[1, 2, 3].map((n) => acct("claude", "Claude", `c${n}@example.com`, 20 * n)),
];
const accts = [
  // the one that answered is a@example.com's seat, so its row has a line of
  // windows with their short bars; spare@ has no card, only its long bar
  { id: "acct-1", provider: "codex", name: "Codex", who: "a@example.com", kind: "account", model: "gpt-6", known: true, used: 30, plan: "Plus" },
  { id: "acct-2", provider: "codex", name: "Codex", who: "spare@example.com", kind: "account", model: "gpt-6", known: true, used: 95, plan: "Pro" },
  // three seats of one plan fold into one row, which has its long bar too
  ...[1, 2, 3].map((n) => ({ id: `claude-${n}`, provider: "claude", name: "Claude", who: `c${n}@example.com`, kind: "account", model: "claude-opus-5", known: true, used: 20 * n, plan: "Max" })),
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

// each bar's track, and its fill as colour @ opacity, beside the Usage
// overview's .quota-track and the Groups page's plan bar (.rt-gplan
// .rt-pbar) drawn on the same page; a full short bar is --fg at that bar's
// opacity
const bars = (page, sel) => page.evaluate((sel) => {
  const fillOf = (i) => { const s = getComputedStyle(i); return `${s.backgroundColor} @ ${s.opacity}`; };
  const probe = document.createElement("div");
  probe.className = "quota-track";
  probe.append(document.createElement("i"));
  document.body.append(probe);
  const usage = { track: getComputedStyle(probe).backgroundColor, fill: fillOf(probe.firstChild) };
  probe.remove();
  const plan = document.createElement("div");
  plan.className = "rt-gplan";
  plan.innerHTML = '<span class="rt-pbar"><i></i></span><span class="rt-pbar"><i style="background: var(--fg)"></i></span>';
  document.body.append(plan);
  const [grey, full] = [...plan.querySelectorAll("i")].map(fillOf);
  plan.remove();
  const seen = [...document.querySelectorAll(sel)].filter((b) => b.offsetParent).map((b) => ({
    track: getComputedStyle(b).backgroundColor, fill: fillOf(b.querySelector("i")), full: b.classList.contains("full"),
  }));
  return { usage, grey, full, seen };
}, sel);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: Routing's long bars are Usage's blue, its short bars neutral grey`, async (t) => {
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
        await page.locator(".rt-accts .wins .quota-track").first().waitFor();
        // long: a row's bar under its name, a fold's, the accounts list's;
        // short: each window's own bar beside its figures. The three Claude
        // seats' fold starts open (each seat a row), then is shut (one row)
        const long = [".rt-accts li:not(.nobar) > .bar", ".rt-accts li.rt-fold:not(.nobar) > .bar", ".rt-act > .bar"];
        const short = [".rt-accts .wins .quota-track", ".rt-act .wq .quota-track"];
        for (const shut of [false, true]) {
          if (shut) {
            await page.locator(".rt-accts > li.rt-fold.open").click();
            await page.locator(".rt-accts > li.rt-fold:not(.open):not(.nobar) > .bar").waitFor();
          }
          for (const sel of [...long, ...short]) {
            const r = await bars(page, sel), isLong = long.includes(sel), state = `${at}${shut ? ", the fold shut" : ""}`;
            if (sel !== ".rt-act .wq .quota-track" && (shut || !sel.includes("rt-fold"))) assert.ok(r.seen.length > 0, `${state}: Routing draws ${sel}`);
            assert.notEqual(r.grey, r.usage.fill, `${state}: the probe tells grey from Usage's fill`);
            for (const b of r.seen) {
              assert.equal(b.track, r.usage.track, `${state}: Routing's ${sel} has Usage's track`);
              if (isLong) assert.equal(b.fill, r.usage.fill, `${state}: Routing's long ${sel} is filled Usage's blue`);
              else assert.equal(b.fill, b.full ? r.full : r.grey, `${state}: Routing's short ${sel}${b.full ? " (full)" : ""} is filled the Groups page's plan-bar grey`);
            }
          }
        }
        assert.deepEqual(errors, [], at);
        await ctx.close();
      }
    });
  }
}
