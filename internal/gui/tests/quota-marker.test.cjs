// Run with Node's test runner and Playwright on the module path; see README.md.
// baijiu666 (#9314): a usage window may name a position on its allowance,
// a share used (`marker`, 1,016 of 3,600 credits as 28.2), and its meter
// draws a line there, firmer than the time-gone-by tick and apart from it.
// Beside a share the line stands where that share's fill would end,
// whichever way the meters read; on a window that tells no share (a
// display row) the meter is drawn empty with the line alone, where such a
// row had no meter at all; a window without one is drawn as before. The
// Usage page's cards and table, an account's meters on the Providers page,
// and the tray panel's rings and its Minimal rows. No new words. Every
// language, Chromium and WebKit, at 1100 and 420 wide; no backend, the API
// is faked here. ARTIFACT_DIR keeps screenshots.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const H = 3600e3;
const at = (h) => new Date(Date.now() + h * H).toISOString();

// a share with a marker, a display row with one (the gauge), and a share
// without one, as the Quotas API sends them (QuotaSpan.Marker)
const windows = () => [
  { name: "5 hours", used: 70, remaining: 30, marker: 40, startsAt: at(-2.5), resetsAt: at(2.5) },
  { name: "Credits", used: 0, remaining: 100, text: true, aside: true, display: "1,016 / 3,600", marker: 28.2 },
  { name: "7 days", used: 20, remaining: 80, startsAt: at(-24), resetsAt: at(144) },
];
// each meter's marker, a share used, and whether it has a share
const MARKS = [40, 28.2, null];
const quotas = () => [{ provider: "acme-plugin", name: "Acme", plan: "Pro", user: "dee@example.com", windows: windows() }];
const providers = () => ({
  providers: [{
    id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
    models: [{ id: "gpt-6", name: "", on: true }], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
    account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
  }],
  presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" },
});

function serve(lang, left, compact = false) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: left, currency: "usd", trayUsage: "acme-plugin|dee@example.com", trayUsages: ["acme-plugin|dee@example.com"] };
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

// each meter under row, in order: its marker's place on it (0–1, null with
// none), the fill's width on it (0–1), the time tick's, and whether
// anything clips the marker
function meters(page, row, track) {
  return page.evaluate(([row, track]) => [...document.querySelectorAll(row)].map((q) => {
    const tr = track === ":scope" ? q : q.querySelector(track);
    if (!tr) return null;
    const r = tr.getBoundingClientRect(), mk = tr.querySelector(".q-marker"), m = mk?.getBoundingClientRect();
    const fill = tr.querySelector(":scope > i")?.getBoundingClientRect();
    const tick = tr.querySelector(".q-elapsed")?.getBoundingClientRect();
    return {
      at: m ? (m.left + m.width / 2 - r.left) / r.width : null,
      fill: fill ? fill.width / r.width : null,
      tick: tick ? (tick.left + tick.width / 2 - r.left) / r.width : null,
      wide: m ? m.width : null,
      over: m ? m.top < r.top && m.bottom > r.bottom : null,
      overflow: getComputedStyle(tr).overflow,
      color: mk ? getComputedStyle(mk).backgroundColor : null,
      tickColor: tr.querySelector(".q-elapsed") ? getComputedStyle(tr.querySelector(".q-elapsed")).backgroundColor : null,
    };
  }), [row, track]);
}

// ms: the marks each meter should have, in the meters' order; gauge: the
// index of the display row drawn as an empty meter, -1 where it has none
function checkMeters(got, ms, left, where, gauge) {
  assert.equal(got.length, ms.length, `${where}: ${JSON.stringify(got)}`);
  got.forEach((g, i) => {
    const mark = ms[i];
    if (i === gauge) {
      assert.ok(g, `${where}: the display row with a marker is drawn as a meter`);
      assert.ok(g.fill < 0.01, `${where}: its meter is empty, whichever way they read: ${g.fill}`);
    } else if (gauge === -1 && mark === 28.2) {
      return;
    }
    if (mark == null) {
      assert.ok(g, `${where}: meter ${i} drawn`);
      assert.equal(g.at, null, `${where}: no marker on a window without one`);
      assert.equal(g.overflow, g.tick == null ? "hidden" : "visible", `${where}: a meter without a mark is drawn as before`);
      return;
    }
    const want = (left ? 100 - mark : mark) / 100;
    assert.ok(Math.abs(g.at - want) < 0.03, `${where}: meter ${i}'s marker at ${g.at}, want ${want}`);
    assert.ok(g.over, `${where}: meter ${i}'s marker reaches past the meter's top and bottom`);
    assert.equal(g.overflow, "visible", `${where}: nothing clips the marker`);
    assert.ok(g.wide >= 1.5, `${where}: the marker is wider than the 1px time tick: ${g.wide}`);
    assert.notEqual(g.color, "rgba(0, 0, 0, 0)", `${where}: the marker is drawn`);
    if (g.tickColor) assert.notEqual(g.color, g.tickColor, `${where}: the marker and the time tick are told apart`);
  });
}

async function shot(page, name) {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name.replace(/ /g, "-") + ".png") });
}

const noScroll = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a window's marker on every meter of it", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : LANGS)) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          // the Usage page's cards, used and left: the gauge drawn too
          for (const left of [false, true]) {
            const where = `${lang} ${width}px usage cards ${left ? "left" : "used"}`;
            const { context, page, errors } = await open(browser, lang, width, left, "?view=usage");
            await page.locator(".subscription-card .quota-track .q-marker").nth(1).waitFor();
            checkMeters(await meters(page, ".subscription-card .quota", ".quota-track"), MARKS, left, where, 1);
            // the gauge still says its display
            assert.match(await page.locator(".subscription-card .quota").nth(1).locator(".quota-n").innerText(), /1,016 \/ 3,600/, where);
            await shot(page, engine + " " + where);
            assert.equal(await noScroll(page), 0, `${where}: the page scrolls sideways`);
            assert.deepEqual(errors, [], where);
            await context.close();
          }
          // the Usage page's table: a display row stays its words there
          {
            const where = `${lang} ${width}px usage table`;
            const { context, page, errors } = await open(browser, lang, width, false, "?view=usage", true);
            await page.locator(".qt-win .quota-track .q-marker").first().waitFor();
            const got = (await meters(page, ".qt-win", ".quota-track")).filter(Boolean);
            checkMeters(got, [40, null], false, where, -1);
            await shot(page, engine + " " + where);
            assert.deepEqual(errors, [], where);
            await context.close();
          }
          // an account's meters on the Providers page: the gauge drawn too
          {
            const where = `${lang} ${width}px providers`;
            const { context, page, errors } = await open(browser, lang, width, false, "?view=providers");
            await page.locator(".row.provider", { hasText: "Codex" }).first().click();
            await page.locator(".editor .accts .acc .aq-track .q-marker").nth(1).waitFor();
            checkMeters(await meters(page, ".editor .accts .acc .aq-w", ".aq-track"), MARKS, false, where, 1);
            await shot(page, engine + " " + where);
            assert.equal(await noScroll(page), 0, `${where}: the page scrolls sideways`);
            assert.deepEqual(errors, [], where);
            await context.close();
          }
          // the tray panel's rings, then its Minimal rows
          for (const left of [false, true]) {
            const where = `${lang} ${width}px panel ${left ? "left" : "used"}`;
            const { context, page, errors } = await open(browser, lang, Math.min(width, 380), left, "?mode=panel");
            await page.locator('#ptabs [data-ptab="usage"]').click();
            await page.locator(".pq-dial .q-marker").first().waitFor();
            const rings = await page.evaluate(() => [...document.querySelectorAll(".pq-card .pq-ring")].map((r) => {
              const d = r.querySelector(".pq-dial"), mk = d.querySelector(".q-marker"), b = d.getBoundingClientRect(), m = mk?.getBoundingClientRect();
              return { m: mk ? parseFloat(mk.style.getPropertyValue("--m")) : null, inDial: m ? m.left >= b.left - 2 && m.right <= b.right + 2 && m.top >= b.top - 2 && m.bottom <= b.bottom + 2 : null, size: b.width + "x" + b.height };
            }));
            assert.equal(rings.length, 2, `${where}: ${JSON.stringify(rings)}`);
            assert.ok(Math.abs(rings[0].m - (left ? 60 : 40)) < 0.01, `${where}: ring 0 --m ${rings[0].m}`);
            assert.ok(rings[0].inDial, `${where}: the marker sits on the ring`);
            assert.equal(rings[1].m, null, `${where}: no marker on a ring without one`);
            for (const r of rings) assert.equal(r.size, "34x34", `${where}: the ring keeps its size`);
            await shot(page, engine + " " + where);
            await page.locator("#panelQuota .pq-foot .pq-compact").click();
            await page.locator(".pq-compact-card .pc-track .q-marker").first().waitFor();
            const rows = (await meters(page, ".pq-compact-card .pc-track", ":scope")).filter(Boolean);
            checkMeters(rows, [40, null], left, where + " minimal", -1);
            await shot(page, engine + " " + where + " minimal");
            assert.deepEqual(errors, [], where);
            await context.close();
          }
        });
      }
    }
  });

  test(engine + ": quotaMarker, and none where the window's figure isn't known now", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const { context, page, errors } = await open(browser, "en", 1100, false, "?view=usage");
    await page.locator(".subscription-card .quota-track").first().waitFor();
    const got = await page.evaluate(() => ({
      plain: quotaMarker({ used: 10, marker: 28.2 }),
      zero: quotaMarker({ used: 10, marker: 0 }),
      over: quotaMarker({ used: 10, marker: 130 }),
      none: quotaMarker({ used: 10 }),
      nul: quotaMarker({ used: 10, marker: null }),
      unlimited: quotaMarker({ unlimited: true, marker: 20 }),
      stale: quotaMarker({ used: 10, marker: 20, notReadSince: new Date().toISOString() }),
      missing: quotaMarker({ used: 10, marker: 20, historyMissing: true }),
      gauge: quotaGauge({ text: true, used: 0, marker: 20 }),
      share: quotaGauge({ used: 10, marker: 20 }),
      text: quotaGauge({ text: true, used: 0 }),
    }));
    assert.deepEqual(got, { plain: 28.2, zero: 0, over: 100, none: null, nul: null, unlimited: null, stale: null, missing: null, gauge: true, share: false, text: false });
    assert.deepEqual(errors, []);
    await context.close();
  });
}
