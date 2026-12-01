// Run with Node's test runner and Playwright on the module path; see README.md.
// fysly on X: show how much of a usage window's time has gone by, as
// tools.simonwillison.net/week-progress does for the week, to read against
// how much of it is used. Each meter whose window's start is known (its
// reset less its length, provider.WithWindowStarts) has a faint tick where
// its time has got to, and its tooltip says "14% of the window gone by":
// the Usage page's cards and table, the tray panel's rings, and an
// account's meters on the Providers page. A window of no known length
// (Credits) has none and says none. The tick sits over the meter, which
// keeps its size; with Left shown it stands where an even pace would have
// left the window. quotaElapsed itself, every case it says nothing for.
// Every language, Chromium and WebKit, at 1100 and 420 wide; no backend,
// the API is faked here. ARTIFACT_DIR keeps screenshots.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const tr = (lang, s) => (lang === "en" ? s : I18N[lang]?.[s] ?? s);
const gone = (lang, n) => tr(lang, "{n} of the window gone by").replace("{n}", n + "%");
const goneAny = (lang) => new RegExp(tr(lang, "{n} of the window gone by").replace(/[.*+?^$()|[\]\\]/g, "\\$&").replace("{n}", "\\d+%"));
const H = 3600e3;
const at = (h) => new Date(Date.now() + h * H).toISOString();

// half of the five hours gone by, a day of the week (14.3%), and credits
// whose length isn't known: no start is sent for them
const windows = () => [
  { name: "5 hours", used: 70, startsAt: at(-2.5), resetsAt: at(2.5), capped: true },
  { name: "7 days", used: 20, startsAt: at(-24), resetsAt: at(144), capped: true },
  { name: "Credits", used: 40, resetsAt: at(10), capped: true },
];
const FRACTIONS = [50, 100 / 7, null];
const quotas = () => [{ provider: "claude", name: "Claude Code", icon: "claude-color", plan: "max", user: "dee@example.com", windows: windows() }];
const providers = () => ({
  providers: [{
    id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
    models: [{ id: "gpt-6", name: "", on: true }], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
    account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
    // a cap too, so its own mark and the time's are told apart
    accountCaps: { "me@example.com": 80 },
  }],
  presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" },
});

function serve(lang, left) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: left, currency: "usd", trayUsage: "claude|dee@example.com", trayUsages: ["claude|dee@example.com"] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/login/usage") return json(url.searchParams.get("agent") === "codex" ? { "me@example.com": { provider: "codex", windows: windows() } } : {});
    if (url.pathname === "/api/usage/quotas") return json(quotas());
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cost: 0, agents: [], accounts: [], models: [], series: [], days: [] });
    if (url.pathname === "/api/gateway/trace") return url.searchParams.get("wait") ? new Promise(() => {}) : json({ mine: true, now: new Date().toISOString(), seq: 0, totals: {}, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, lang, width, left, where, table = false) {
  const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
  if (table) await context.addInitScript(() => localStorage.setItem("magpie.quotaView", JSON.stringify("table")));
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, left));
  await page.goto("http://magpie.test/" + where);
  return { context, page, errors };
}

// each meter in order: its tick's place on it (0–1, null with none), the
// meter's box, whether anything clips the tick, and the tooltip it is under
function meters(page, track, tip) {
  return page.evaluate(([track, tip]) => [...document.querySelectorAll(track)].map((tr) => {
    const r = tr.getBoundingClientRect(), mk = tr.querySelector(".q-elapsed");
    const m = mk?.getBoundingClientRect();
    return {
      at: m ? (m.left + m.width / 2 - r.left) / r.width : null,
      height: r.height, top: r.top,
      over: m ? m.top < r.top && m.bottom > r.bottom : null,
      overflow: getComputedStyle(tr).overflow,
      color: mk ? getComputedStyle(mk).backgroundColor : null,
      title: tr.closest(tip)?.title || "",
    };
  }), [track, tip]);
}

function checkMeters(got, lang, left, where) {
  assert.equal(got.length, 3, `${where}: three meters`);
  got.forEach((g, i) => {
    const f = FRACTIONS[i];
    if (f == null) {
      assert.equal(g.at, null, `${where}: no tick on a window whose length isn't known`);
      assert.doesNotMatch(g.title, goneAny(lang), `${where}: says no time gone by`);
      return;
    }
    const want = (left ? 100 - f : f) / 100;
    assert.ok(Math.abs(g.at - want) < 0.03, `${where}: window ${i}'s tick at ${g.at}, want ${want}`);
    assert.ok(g.over, `${where}: the tick reaches past the meter top and bottom`);
    assert.equal(g.overflow, "visible", `${where}: nothing clips the tick`);
    assert.notEqual(g.color, "rgba(0, 0, 0, 0)", `${where}: the tick is drawn`);
    assert.ok(g.title.includes(gone(lang, Math.round(f))), `${where}: the tooltip says ${gone(lang, Math.round(f))}: ${g.title}`);
  });
  // the meters keep their size and line, tick or none
  assert.ok(got.every((g) => Math.abs(g.height - got[2].height) < 0.5), `${where}: meter heights ${got.map((g) => g.height)}`);
}

// ARTIFACT_DIR keeps each view's screenshot, to see the tick
async function shot(page, name) {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name.replace(/ /g, "-") + ".png") });
}

const noScroll = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": quotaElapsed, and none where the window's time isn't known", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const { context, page, errors } = await open(browser, "en", 1100, false, "?view=usage");
    await page.locator(".subscription-card .quota-track").first().waitFor();
    const got = await page.evaluate(() => {
      const now = Date.UTC(2026, 11, 1, 12), h = 3600e3, iso = (ms) => new Date(ms).toISOString();
      const week = { name: "Weekly", used: 20, startsAt: iso(now - 24 * h), resetsAt: iso(now + 144 * h) };
      return {
        week: quotaElapsed(week, now),
        start: quotaElapsed({ ...week, startsAt: iso(now) }, now),
        unknown: quotaElapsed({ name: "Credits", used: 20, resetsAt: week.resetsAt }, now),
        noReset: quotaElapsed({ ...week, resetsAt: undefined }, now),
        notBegun: quotaElapsed({ ...week, startsAt: iso(now + h) }, now),
        over: quotaElapsed({ ...week, resetsAt: iso(now) }, now),
        backwards: quotaElapsed({ ...week, startsAt: iso(now + 200 * h) }, now),
        bad: quotaElapsed({ ...week, startsAt: "soon" }, now),
        unlimited: quotaElapsed({ ...week, unlimited: true }, now),
        text: quotaElapsed({ ...week, text: true }, now),
        missing: quotaElapsed({ ...week, historyMissing: true }, now),
        // Pace is read against the same share gone by: 20 used less 14.3
        pace: quotaPace(week, now).n,
      };
    });
    assert.ok(Math.abs(got.week - 100 / 7) < 1e-9, `a day of a week is 14.29%: ${got.week}`);
    assert.equal(got.start, 0);
    for (const k of ["unknown", "noReset", "notBegun", "over", "backwards", "bad", "unlimited", "text", "missing"]) assert.equal(got[k], null, k);
    assert.equal(got.pace, 6);
    assert.deepEqual(errors, []);
    await context.close();
  });

  test(engine + ": the time gone by on every meter of a window", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          // the Usage page's cards, used and left
          for (const left of [false, true]) {
            const where = `${lang} ${width}px usage cards ${left ? "left" : "used"}`;
            const { context, page, errors } = await open(browser, lang, width, left, "?view=usage");
            await page.locator(".subscription-card .quota-track .q-elapsed").nth(1).waitFor();
            checkMeters(await meters(page, ".subscription-card .quota-track", ".quota"), lang, left, where);
            await shot(page, engine + " " + where);
            assert.equal(await noScroll(page), 0, `${where}: the page scrolls sideways`);
            assert.deepEqual(errors, [], where);
            await context.close();
          }
          // the Usage page's table
          {
            const where = `${lang} ${width}px usage table`;
            const { context, page, errors } = await open(browser, lang, width, false, "?view=usage", true);
            await page.locator(".qt-win .quota-track .q-elapsed").nth(1).waitFor();
            checkMeters(await meters(page, ".qt-win .quota-track", ".qt-win"), lang, false, where);
            await shot(page, engine + " " + where);
            assert.deepEqual(errors, [], where);
            await context.close();
          }
          // an account's meters on the Providers page, beside its cap's mark
          {
            const where = `${lang} ${width}px providers`;
            const { context, page, errors } = await open(browser, lang, width, false, "?view=providers");
            await page.locator(".row.provider", { hasText: "Codex" }).first().click();
            await page.locator(".editor .accts .acc .aq-track .q-elapsed").nth(1).waitFor();
            checkMeters(await meters(page, ".editor .accts .acc .aq-track", ".aq-w"), lang, false, where);
            await shot(page, engine + " " + where);
            assert.equal(await page.locator(".editor .accts .acc .aq-track .aq-cap").count(), 3, `${where}: the cap's marks stay`);
            assert.equal(await noScroll(page), 0, `${where}: the page scrolls sideways`);
            assert.deepEqual(errors, [], where);
            await context.close();
          }
          // the tray panel's rings: a tick across the ring at its share of a turn
          for (const left of [false, true]) {
            const where = `${lang} ${width}px panel ${left ? "left" : "used"}`;
            const { context, page, errors } = await open(browser, lang, Math.min(width, 380), left, "?mode=panel");
            await page.locator('#ptabs [data-ptab="usage"]').click();
            await page.locator(".pq-dial .q-elapsed").nth(1).waitFor();
            const rings = await page.evaluate(() => [...document.querySelectorAll(".pq-card .pq-ring")].map((r) => {
              const d = r.querySelector(".pq-dial"), mk = d.querySelector(".q-elapsed"), b = d.getBoundingClientRect(), m = mk?.getBoundingClientRect();
              return { e: mk ? parseFloat(mk.style.getPropertyValue("--e")) : null, inDial: m ? m.left >= b.left - 2 && m.right <= b.right + 2 && m.top >= b.top - 2 && m.bottom <= b.bottom + 2 : null, size: b.width + "x" + b.height, title: r.title };
            }));
            assert.equal(rings.length, 3, where);
            await shot(page, engine + " " + where);
            rings.forEach((r, i) => {
              const f = FRACTIONS[i];
              assert.equal(r.size, "34x34", `${where}: the ring keeps its size`);
              if (f == null) { assert.equal(r.e, null, `${where}: no tick on credits`); return; }
              assert.ok(Math.abs(r.e - (left ? 100 - f : f)) < 1, `${where}: ring ${i} --e ${r.e}`);
              assert.ok(r.inDial, `${where}: ring ${i}'s tick sits on the ring`);
              assert.ok(r.title.includes(gone(lang, Math.round(f))), `${where}: ${r.title}`);
            });
            assert.doesNotMatch(rings[2].title, goneAny(lang), where);
            assert.deepEqual(errors, [], where);
            await context.close();
          }
        });
      }
    }
  });
}
