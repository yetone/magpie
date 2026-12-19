// Run with Node's test runner and Playwright on the module path; see README.md.
// #10768 (jacpty): OpenCode Go (and every other API-key plan provider whose
// windows magpie reads) shows each key's rolling allowance windows (5h, 7d,
// Month, …) with progress bars, remaining/used share, reset countdown,
// per-window cap picker, and per-key refresh right on its API key row in
// Providers, reusing Usage/Routing's shared quotas list.
// Covers:
// - Multi-key OpenCode Go (per-key matching by fingerprint, distinct values,
//   stale asOf, off key ignored, per-key refresh syncing shared quotas,
//   per-window cap click posting provider/windowcap, Left vs Used mode)
// - Single-key OpenCode Go (unnamed single card, skeleton-to-live arrival,
//   single-key refresh with no user param, error state, balance-only relay
//   untouched, Usage feature disabled sends no request and draws no meters)
// In Chromium and WebKit, all five languages, 1100px and 420px wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const later = (h) => new Date(Date.now() + h * 36e5).toISOString();
const earlier = (h) => new Date(Date.now() - h * 36e5).toISOString();

function makeState(lang, quotaLeft) {
  return { agents: [], profiles: [], settings: { lang, theme: "light", quotaLeft } };
}

function makeProviders() {
  const goMulti = {
    id: "opencode-go", name: "OpenCode Go", icon: "opencode", preset: "opencode-go",
    host: "opencode.ai", chat: "https://opencode.ai/zen/go/v1", responses: "https://opencode.ai/zen/go/v1", anthropic: "https://opencode.ai/zen/go", catalog: "opencode-go",
    models: [{ id: "glm-5.3", name: "GLM-5.3", on: true }], agents: [], fallback: [], headers: {},
    key: { set: true, masked: "sk-…one" },
    accountCaps: { k1: 80 },
    accountWindowCaps: {},
    keyList: [
      { id: "k1", name: "Main", masked: "sk-…one", active: true, on: true, usageCap: true },
      { id: "k2", name: "Team", masked: "sk-…two", on: true, usageCap: true },
      { id: "k3", name: "Spare", masked: "sk-…thr", on: false, usageCap: true },
    ],
    balanceToken: { takes: false, set: false }, proxy: "",
  };
  const goSingle = {
    id: "opencode-go-solo", name: "OpenCode Go Solo", icon: "opencode", preset: "opencode-go",
    host: "opencode.ai", chat: "https://opencode.ai/zen/go/v1", responses: "", anthropic: "", catalog: "opencode-go",
    models: [{ id: "glm-5.3", name: "GLM-5.3", on: true }], agents: [], fallback: [], headers: {},
    key: { set: true, masked: "sk-…sol" },
    accountCaps: {}, accountWindowCaps: {},
    keyList: [{ id: "ks", masked: "sk-…sol", active: true, on: true, usageCap: true }],
    balanceToken: { takes: false, set: false }, proxy: "",
  };
  const goErr = {
    id: "opencode-go-err", name: "OpenCode Go Bad", icon: "opencode", preset: "opencode-go",
    host: "opencode.ai", chat: "https://opencode.ai/zen/go/v1", responses: "", anthropic: "", catalog: "opencode-go",
    models: [{ id: "glm-5.3", name: "GLM-5.3", on: true }], agents: [], fallback: [], headers: {},
    key: { set: true, masked: "sk-…bad" },
    accountCaps: {}, accountWindowCaps: {},
    keyList: [{ id: "kb", masked: "sk-…bad", active: true, on: true, usageCap: true }],
    balanceToken: { takes: false, set: false }, proxy: "",
  };
  const relay = {
    id: "relay", name: "Balance Relay", icon: "generic", host: "relay.example.com",
    chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
    models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
    key: { set: true, masked: "sk-…rel" },
    keyList: [{ id: "kr", name: "Paygo", masked: "sk-…rel", active: true, on: true, usageCap: false }],
    balanceToken: { takes: false, set: false }, proxy: "",
  };
  return { providers: [goMulti, goSingle, goErr, relay], presets: [], excluded: [], gateway: { running: true, window: true } };
}

function makeQuotas() {
  return [
    {
      provider: "opencode-go", name: "OpenCode Go", icon: "opencode", key: "k1", user: "Main",
      windows: [
        { name: "5 hours", used: 37, resetsAt: later(3), startsAt: earlier(2), capped: true, capId: "5 hours" },
        { name: "7 days", used: 24, resetsAt: later(72), startsAt: earlier(96), capped: true, capId: "7 days" },
        { name: "Month", used: 18, resetsAt: later(240), startsAt: earlier(480), capped: true, capId: "month" },
      ],
    },
    {
      provider: "opencode-go", name: "OpenCode Go", icon: "opencode", key: "k2", user: "Team",
      asOf: earlier(1),
      windows: [
        { name: "5 hours", used: 92, resetsAt: later(1), capped: true, capId: "5 hours" },
        { name: "7 days", used: 65, resetsAt: later(48), capped: true, capId: "7 days" },
      ],
    },
    {
      provider: "opencode-go-solo", name: "OpenCode Go Solo", icon: "opencode",
      windows: [
        { name: "5 hours", used: 15, resetsAt: later(4), capped: true, capId: "5 hours" },
        { name: "7 days", used: 40, resetsAt: later(100), capped: true, capId: "7 days" },
        { name: "Month", used: 10, resetsAt: later(300), capped: true, capId: "month" },
      ],
    },
    {
      provider: "opencode-go-err", name: "OpenCode Go Bad", icon: "opencode",
      windows: [], error: "this key has no OpenCode Go subscription",
    },
    {
      provider: "relay", name: "Balance Relay", icon: "generic",
      windows: [], balance: "$12.50",
    },
  ];
}

function serve({ lang, quotaLeft = true, featuresOff = [], holdQuotas = null, log = {} }) {
  const providers = makeProviders();
  let quotas = makeQuotas();
  log.refreshes ||= [];
  log.windowCaps ||= [];
  log.quotaGets ||= [];
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true, featuresOff })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(makeState(lang, quotaLeft));
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/lanes") return json({});
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") {
      log.quotaGets.push(url.search);
      if (holdQuotas) await holdQuotas.promise;
      return json(quotas);
    }
    if (url.pathname === "/api/usage/quotas/refresh" && route.request().method() === "POST") {
      const prov = url.searchParams.get("provider");
      const user = url.searchParams.get("user") || "";
      log.refreshes.push({ provider: prov, user });
      if (prov === "opencode-go" && user === "Main") {
        quotas = quotas.map((q) => q.provider === "opencode-go" && q.key === "k1"
          ? { ...q, windows: q.windows.map((w, i) => i === 0 ? { ...w, used: 55 } : w) } : q);
      } else if (prov === "opencode-go-solo" && user === "") {
        quotas = quotas.map((q) => q.provider === "opencode-go-solo"
          ? { ...q, windows: q.windows.map((w, i) => i === 0 ? { ...w, used: 25 } : w) } : q);
      }
      return json(quotas);
    }
    if (url.pathname === "/api/provider/windowcap" && route.request().method() === "POST") {
      const body = route.request().postDataJSON();
      log.windowCaps.push(body);
      const p = providers.providers.find((x) => x.id === body.id);
      if (p) {
        p.accountWindowCaps[body.account] ||= {};
        if (body.cap) p.accountWindowCaps[body.account][body.window] = body.cap;
        else delete p.accountWindowCaps[body.account][body.window];
      }
      return json(providers);
    }
    if (url.pathname.startsWith("/api/usage/quotas/history")) return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const ENGINES = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];

for (const engine of ENGINES) {
  for (const lang of LANGS) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: OpenCode Go key rows show 5h/7d/Month meters, refresh in sync with quotas, and support per-window caps`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const log = {};
        await page.route("**/*", serve({ lang, quotaLeft: true, log }));
        await page.goto("http://magpie.test/?view=providers");

        await page.locator('#providers .row.provider[data-id="opencode-go"]').click();
        const row = (id) => page.locator(`.editor .accts.keys .acc[data-account-id="${id}"]`);
        await row("k1").locator(".aq .aq-w").nth(2).waitFor();

        // k1 ("Main"): 5h (63% left), 7d (76% left), Month (82% left), each with track, reset text, cap tick at 20% (100-80 in Left mode)
        const k1Meters = row("k1").locator(".aq .aq-w");
        assert.equal(await k1Meters.count(), 3);
        const k1Figs = await k1Meters.locator("b").allTextContents();
        assert(k1Figs[0].includes("63%"), `k1 5h left: ${k1Figs[0]}`);
        assert(k1Figs[1].includes("76%"), `k1 7d left: ${k1Figs[1]}`);
        assert(k1Figs[2].includes("82%"), `k1 Month left: ${k1Figs[2]}`);
        assert.equal(await k1Meters.locator(".aq-track").count(), 3);
        assert.equal(await k1Meters.locator(".aq-r").count(), 3);
        assert.deepEqual(await row("k1").locator(".aq-cap").evaluateAll((ms) => ms.map((m) => m.style.left)), ["20%", "20%", "20%"]);
        assert.equal(await row("k1").locator(":scope > .quota-refresh").count(), 1);

        // k2 ("Team"): distinct values (8% left / full, 35% left) + stale asOf notice
        const k2Meters = row("k2").locator(".aq .aq-w");
        assert.equal(await k2Meters.count(), 2);
        const k2Figs = await k2Meters.locator("b").allTextContents();
        assert(k2Figs[0].includes("8%"), `k2 5h left: ${k2Figs[0]}`);
        assert(k2Figs[1].includes("35%"), `k2 7d left: ${k2Figs[1]}`);
        assert.equal(await row("k2").locator(".aq .aq-asof").count(), 1);
        assert.equal(await row("k2").locator(".aq .aq-w.full").count(), 1);

        // k3 ("Spare", off): no refresh button and no stolen quota card
        assert.equal(await row("k3").locator(".aq").count(), 0);
        assert.equal(await row("k3").locator(":scope > .quota-refresh").count(), 0);

        // Layout: every key row, meter, and page stays within viewport width
        const layout = await page.evaluate(() => {
          const rows = [...document.querySelectorAll(".editor .accts.keys .acc")];
          const overRow = rows.filter((r) => r.getBoundingClientRect().right > innerWidth + 1).length;
          const overMeter = rows.flatMap((r) => {
            const rb = r.getBoundingClientRect();
            return [...r.querySelectorAll(".aq .aq-w")].filter((m) => m.getBoundingClientRect().right > rb.right + 1);
          }).length;
          return { overRow, overMeter, wide: document.scrollingElement.scrollWidth <= innerWidth + 1 };
        });
        assert.deepEqual(layout, { overRow: 0, overMeter: 0, wide: true });

        // Per-key refresh on k1 ("Main") sends provider=opencode-go&user=Main and updates k1 in place + shared quotas
        await row("k1").locator(":scope > .quota-refresh").click();
        await page.waitForFunction(() => document.querySelector('.editor .accts.keys .acc[data-account-id="k1"] .aq .aq-w b')?.textContent.includes("45%"));
        assert.deepEqual(log.refreshes, [{ provider: "opencode-go", user: "Main" }]);
        // k2 stayed unchanged (still 8% left)
        assert((await row("k2").locator(".aq .aq-w b").first().textContent()).includes("8%"));
        // shared global quotas holds the updated 55% used value (Routing & Usage read the same array)
        const sharedUsed = await page.evaluate(() => quotas.find((q) => q.provider === "opencode-go" && q.key === "k1")?.windows?.[0]?.used);
        assert.equal(sharedUsed, 55);

        // Clicking a window meter sets a per-window cap on key k1 via POST /api/provider/windowcap
        await row("k1").locator('.aq .aq-set[role="button"]').first().click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        await menu.locator(".pm-item", { has: page.locator(".pm-name", { hasText: /^60%$/ }) }).click();
        await page.waitForFunction(() => document.querySelectorAll('.editor .accts.keys .acc[data-account-id="k1"] .aq-own').length === 1);
        assert.deepEqual(log.windowCaps, [{ id: "opencode-go", account: "k1", window: "5 hours", cap: 60 }]);

        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: single-key skeleton->live arrival, single-key refresh, error card, balance-only relay, and Usage feature off`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());

    // 1. Skeleton while quotas loads, then swaps to live meters + single-key refresh + error card + balance-only relay
    await t.test("skeleton to live, single-key refresh, error state, balance relay", async () => {
      const page = await (await browser.newContext({ viewport: { width: 960, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      let releaseQuotas;
      const holdQuotas = { promise: new Promise((r) => { releaseQuotas = r; }) };
      const log = {};
      await page.route("**/*", serve({ lang: "en", quotaLeft: false, holdQuotas, log }));
      await page.goto("http://magpie.test/?view=providers");

      await page.locator('#providers .row.provider[data-id="opencode-go-solo"]').click();
      const soloRow = page.locator('.editor .accts.keys .acc[data-account-id="ks"]');
      await soloRow.locator(".aq .skeleton.sk-aq").first().waitFor();

      // Release /api/usage/quotas -> skeleton replaced in place by real Used-mode meters (15% used, 40% used, 10% used)
      releaseQuotas();
      await soloRow.locator(".aq .aq-w").nth(2).waitFor();
      assert.equal(await soloRow.locator(".aq .skeleton").count(), 0);
      const figs = await soloRow.locator(".aq .aq-w b").allTextContents();
      assert(figs[0].includes("15% used") && figs[1].includes("40% used") && figs[2].includes("10% used"), figs.join(" | "));

      // Single-key refresh sends provider=opencode-go-solo with no user param
      await soloRow.locator(":scope > .quota-refresh").click();
      await page.waitForFunction(() => document.querySelector('.editor .accts.keys .acc[data-account-id="ks"] .aq .aq-w b')?.textContent.includes("25% used"));
      assert.deepEqual(log.refreshes, [{ provider: "opencode-go-solo", user: "" }]);

      // Close solo, open error card provider -> shows friendly error & raw tooltip
      await page.locator(".editor .ed-cancel").click();
      await page.locator('#providers .row.provider[data-id="opencode-go-err"]').click();
      const errRow = page.locator('.editor .accts.keys .acc[data-account-id="kb"]');
      await errRow.locator(".aq .aq-none").waitFor();
      assert.equal(await errRow.locator(".aq").getAttribute("title"), "this key has no OpenCode Go subscription");
      assert.match(await errRow.locator(".aq .aq-none").textContent(), /No OpenCode Go on this key/);

      // Close error, open balance-only relay -> no .aq meters and no refresh button
      await page.locator(".editor .ed-cancel").click();
      await page.locator('#providers .row.provider[data-id="relay"]').click();
      const relRow = page.locator('.editor .accts.keys .acc[data-account-id="kr"]');
      await relRow.waitFor();
      await page.waitForTimeout(200);
      assert.equal(await relRow.locator(".aq").count(), 0);
      assert.equal(await relRow.locator(":scope > .quota-refresh").count(), 0);
      assert.deepEqual(errors, []);
    });

    // 2. Usage feature turned off: no /api/usage/quotas fetch, no .aq, no .quota-refresh
    await t.test("Usage feature disabled", async () => {
      const page = await (await browser.newContext({ viewport: { width: 960, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const log = {};
      await page.route("**/*", serve({ lang: "en", featuresOff: ["usage"], log }));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator('#providers .row.provider[data-id="opencode-go"]').click();
      await page.locator('.editor .accts.keys .acc[data-account-id="k1"]').waitFor();
      await page.waitForTimeout(250);
      assert.equal(await page.locator(".editor .accts.keys .aq").count(), 0);
      assert.equal(await page.locator(".editor .accts.keys .quota-refresh").count(), 0);
      assert.deepEqual(log.quotaGets, []);
      assert.deepEqual(errors, []);
    });
  });
}
