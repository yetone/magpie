// Run with Node's test runner and Playwright on the module path; see README.md.
// Adding a provider highlights the newly added row on the Providers page with
// a rounded border flash once the editor or import dialog closes, revealing it
// (clearing a search filter, unfolding a folded group, or gliding the view when
// out of sight) so the user sees where it landed. Editing or renaming an
// existing provider does not flash. Reduced motion (system or Settings) shows a
// calm static outline with no animation. Chromium and WebKit, en and zh, wide
// and narrow; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const makeProvider = (id, name, extra = {}) => ({
  id, name, icon: extra.icon || "openai", preset: extra.preset ?? "",
  host: extra.host || `api.${id}.example`, chat: extra.chat ?? `https://api.${id}.example/v1`,
  responses: "", anthropic: "", catalog: "",
  models: [{ id: "m1", name: "m1", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  key: { set: true, masked: "sk-…1234" }, ready: true, ...extra,
});

const presets = [
  { id: "deepseek", name: "DeepSeek", icon: "deepseek", kind: "vendor", chat: "https://api.deepseek.example/v1", added: false },
  { id: "openai", name: "OpenAI", icon: "openai", kind: "vendor", chat: "https://api.openai.example/v1", added: true },
];

function serve(stateRef, lang = "en", prefs = {}) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    const body = () => { try { return JSON.parse(req.postData() || "{}"); } catch { return {}; } };
    if (url.pathname === "/boot.js") {
      return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true, ...prefs })};` });
    }
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", ...prefs } });
    if (url.pathname === "/api/settings") return json({ lang, theme: "light", tray: "panel", currency: "usd", ...prefs });
    if (url.pathname === "/api/providers") return json(stateRef.data);
    if (url.pathname === "/api/provider/save") {
      const b = body();
      if (b.new) {
        const id = stateRef.nextID || b.id || "added-provider";
        stateRef.nextID = null;
        stateRef.data = {
          ...stateRef.data,
          providers: [...stateRef.data.providers, makeProvider(id, b.name || id, { preset: b.preset || "", icon: b.preset || "generic" })],
        };
      } else if (b.from) {
        stateRef.data = {
          ...stateRef.data,
          providers: stateRef.data.providers.map((p) => (p.id === b.from ? { ...p, id: b.id || p.id, name: b.name || p.name } : p)),
        };
      }
      return json(stateRef.data);
    }
    if (url.pathname === "/api/providers/groups/fold") {
      const b = body();
      if (b.ungrouped) stateRef.data = { ...stateRef.data, providerUngroupedFolded: !!b.folded };
      else stateRef.data = { ...stateRef.data, providerGroups: (stateRef.data.providerGroups || []).map((g) => (g.id === b.id ? { ...g, folded: !!b.folded } : g)) };
      return json({});
    }
    if (url.pathname === "/api/importapps/discovery") return json([]);
    if (url.pathname === "/api/importapps") {
      if (req.method() === "GET") return json(stateRef.importSources || []);
      const b = body();
      const added = (b.picks || []).map((pk, i) => makeProvider(`imp-${i + 1}`, pk.name || `Imported ${i + 1}`, { icon: "generic" }));
      stateRef.data = { ...stateRef.data, providers: [...stateRef.data.providers, ...added] };
      return json({ added: added.map((p) => p.name), state: stateRef.data });
    }
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const makeList = (n, extra = {}) => ({
  providers: Array.from({ length: n }, (_, i) => makeProvider(`p${i + 1}`, `Provider ${i + 1}`)),
  presets,
  excluded: [],
  gateway: { running: true, window: true },
  ...extra,
});

// Inspect the highlighted row's ::before ring, corners, layout stability, and visibility.
const inspectAdded = (page, id) => page.evaluate((id) => {
  const view = document.querySelector("#view-providers");
  const row = view.querySelector(`.row.provider[data-id="${CSS.escape(id)}"]`);
  if (!row) return null;
  const list = row.closest(".list");
  const before = getComputedStyle(row, "::before");
  const ls = getComputedStyle(list);
  const vr = view.getBoundingClientRect(), rr = row.getBoundingClientRect();
  const head = document.querySelector("#pvHead"), foot = view.querySelector(":scope > .after-list");
  const topEdge = head && !head.hidden && getComputedStyle(head).position === "sticky"
    ? Math.max(vr.top, head.getBoundingClientRect().bottom)
    : vr.top;
  const bottomEdge = foot && !foot.hidden && !foot.classList.contains("away") && getComputedStyle(foot).position === "sticky"
    ? Math.min(vr.bottom, foot.getBoundingClientRect().top)
    : vr.bottom;
  const rect = () => { const b = row.getBoundingClientRect(); return [b.left, b.top, b.width, b.height].map((v) => Math.round(v * 10) / 10).join(); };
  const withCls = rect();
  row.classList.remove("pv-added");
  const withoutCls = rect();
  row.classList.add("pv-added");
  return {
    hasClass: row.classList.contains("pv-added"),
    anim: before.animationName,
    boxShadow: before.boxShadow,
    opacity: before.opacity,
    pointerEvents: before.pointerEvents,
    ringRadius: parseFloat(before.borderTopLeftRadius),
    listInnerRadius: parseFloat(ls.borderTopLeftRadius) - parseFloat(ls.borderTopWidth),
    inView: rr.top >= topEdge - 1 && rr.bottom <= bottomEdge + 1,
    scrollTop: view.scrollTop,
    still: withCls === withoutCls,
    delay: row.style.getPropertyValue("--pv-added-delay"),
    litCount: view.querySelectorAll(".row.provider.pv-added").length,
    anims: row.getAnimations({ subtree: true }).map((a) => a.animationName),
  };
}, id);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: adding a provider reveals and flashes its row border`, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());

    // 1. Long list (wide & narrow, en & zh): scrolls off-screen new provider into view and flashes its border
    for (const [lang, width] of [["en", 1100], ["zh", 420]]) {
      await t.test(`${lang} ${width}px: long list scrolls to new row, flashes border, cleans up, edit does not flash`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 680 }, reducedMotion: "no-preference" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const stateRef = { data: makeList(20) };
          await page.route("**/*", serve(stateRef, lang));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator('#providers .row.provider[data-id="p1"]').waitFor();
          assert.equal(await page.locator("#view-providers").evaluate((v) => v.scrollTop), 0);

          // Add DeepSeek via Add sheet (filter on narrow viewport so the tile is in view without scrolling past subscriptions)
          await page.locator("#addProvider").click();
          if (width < 500) await page.locator("#addSheet .find").fill("deepseek");
          await page.locator("#addSheet .tile", { hasText: "DeepSeek" }).click();
          const ed = page.locator("#modal .editor.new");
          await ed.waitFor();
          await ed.locator("input[type=password]").first().fill("sk-deepseek-test");
          await ed.locator(".bar button.primary").click();

          // Wait for modal to close and new row to light up
          await page.locator("#modal").waitFor({ state: "hidden" });
          const row = page.locator('#providers .row.provider[data-id="deepseek"]');
          await row.waitFor();
          await page.locator('#providers .row.provider[data-id="deepseek"].pv-added').waitFor();

          const info = await inspectAdded(page, "deepseek");
          assert.equal(info.hasClass, true);
          assert.equal(info.anim, "pv-added-ring");
          assert.notEqual(info.boxShadow, "none", "border ring box-shadow drawn");
          assert.equal(info.pointerEvents, "none");
          assert(info.ringRadius >= info.listInnerRadius - 0.5, `rounded corners match list: ${JSON.stringify(info)}`);
          assert.equal(info.inView, true, `scrolled into view: ${JSON.stringify(info)}`);
          assert(info.scrollTop > 0, `long list scrolled down: ${info.scrollTop}`);
          assert.equal(info.still, true, "border flash shifts nothing");
          assert.equal(info.litCount, 1, "only the newly added row flashes");

          // Mid-flight redraw preserves the flash with a negative animation delay
          await page.evaluate(() => renderProviders());
          const afterRedraw = await inspectAdded(page, "deepseek");
          assert.equal(afterRedraw.hasClass, true, "flash survives mid-flight renderProviders");
          assert.match(afterRedraw.delay, /^-\d+ms$/, `continues from elapsed time: ${afterRedraw.delay}`);

          // Flash cleans up automatically when done
          await page.waitForFunction(() => !document.querySelector('#providers .row.provider[data-id="deepseek"].pv-added'), null, { timeout: 3500 });

          // Editing (including renaming) an existing provider does NOT flash
          await row.click();
          await page.locator("#modal .editor").waitFor();
          const nameIn = page.locator("#modal .editor input").first();
          await nameIn.fill("DeepSeek Renamed");
          await page.locator("#modal .editor .bar button.primary").click();
          await page.locator("#modal").waitFor({ state: "hidden" });
          await page.waitForTimeout(250);
          assert.equal(await page.locator("#view-providers .row.provider.pv-added").count(), 0, "editing an existing provider never flashes");
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }

    // 1b. Adding from top of a long list (Duplicate on p1): glides down to reveal the new row at the bottom
    await t.test("duplicating top row in a long list glides down to reveal and flash the new row", async () => {
      const ctx = await browser.newContext({ viewport: { width: 1000, height: 680 }, reducedMotion: "no-preference" });
      try {
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const stateRef = { data: makeList(20) };
        await page.route("**/*", serve(stateRef, "en"));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator('#providers .row.provider[data-id="p1"]').waitFor();
        assert.equal(await page.locator("#view-providers").evaluate((v) => v.scrollTop), 0);

        await page.locator('#providers .row.provider[data-id="p1"]').click();
        await page.locator("#modal .editor").waitFor();
        await page.locator("#modal .editor .bar button", { hasText: "Duplicate" }).click();
        await page.locator("#modal .editor.new").waitFor();
        await page.locator("#modal .editor .bar button.primary").click();

        await page.locator("#modal").waitFor({ state: "hidden" });
        await page.locator('#providers .row.provider[data-id="provider-1-copy"].pv-added').waitFor();
        const info = await inspectAdded(page, "provider-1-copy");
        assert.equal(info.anim, "pv-added-ring");
        assert.equal(info.inView, true, `glided into view: ${JSON.stringify(info)}`);
        assert(info.scrollTop > 0, `scrolled down from top: ${info.scrollTop}`);
        assert.equal(info.litCount, 1);
        assert.deepEqual(errors, []);
      } finally {
        await ctx.close();
      }
    });

    // 2. Short list (already visible, backend freeID): flashes without scrolling
    await t.test("already-visible row flashes without scrolling, even when backend assigns another id", async () => {
      const ctx = await browser.newContext({ viewport: { width: 1000, height: 760 }, reducedMotion: "no-preference" });
      try {
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const stateRef = { data: makeList(2), nextID: "deepseek-2" };
        await page.route("**/*", serve(stateRef, "en"));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator('#providers .row.provider[data-id="p1"]').waitFor();

        await page.locator("#addProvider").click();
        await page.locator("#addSheet .tile", { hasText: "DeepSeek" }).click();
        const ed = page.locator("#modal .editor.new");
        await ed.waitFor();
        await ed.locator("input[type=password]").first().fill("sk-second");
        await ed.locator(".bar button.primary").click();

        await page.locator('#providers .row.provider[data-id="deepseek-2"].pv-added').waitFor();
        const info = await inspectAdded(page, "deepseek-2");
        assert.equal(info.anim, "pv-added-ring");
        assert.equal(info.scrollTop, 0, "already in view: page did not scroll");
        assert.equal(info.litCount, 1);
        assert.deepEqual(errors, []);
      } finally {
        await ctx.close();
      }
    });

    // 3. Active search filter and folded group are revealed when a matching provider is added
    await t.test("clears hiding search query and unfolds a folded group that collects the new provider", async () => {
      const ctx = await browser.newContext({ viewport: { width: 1000, height: 760 }, reducedMotion: "no-preference" });
      try {
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const stateRef = {
          data: makeList(20, {
            providerGroups: [{ id: "g-ds", name: "DeepSeek Group", match: "deepseek", folded: true, members: [] }],
          }),
        };
        await page.route("**/*", serve(stateRef, "en"));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator('#providers .row.provider[data-id="p1"]').waitFor();

        // Filter to something that won't match DeepSeek
        await page.locator("#pvQ").fill("p1");
        assert.equal(await page.locator('#providers .row.provider[data-id="p2"]').isHidden(), true);

        await page.locator("#addProvider").click();
        await page.locator("#addSheet .tile", { hasText: "DeepSeek" }).click();
        const ed = page.locator("#modal .editor.new");
        await ed.waitFor();
        await ed.locator("input[type=password]").first().fill("sk-grouped");
        await ed.locator(".bar button.primary").click();

        const grouped = page.locator('.pv-glist[data-group="g-ds"] .row.provider[data-id="deepseek"].pv-added');
        await grouped.waitFor();
        const info = await inspectAdded(page, "deepseek");
        assert.equal(await page.locator("#pvQ").inputValue(), "", "hiding search filter cleared");
        assert.equal(await page.locator('.pv-glist[data-group="g-ds"]').isVisible(), true, "folded group unfolded");
        assert.equal(await grouped.isVisible(), true);
        assert.equal(info.inView, true, `top group scrolled into view: ${JSON.stringify(info)}`);
        assert.deepEqual(errors, []);
      } finally {
        await ctx.close();
      }
    });

    // 4. Import from other apps flashes every newly imported provider
    await t.test("importing multiple providers from another app flashes all newly added rows", async () => {
      const ctx = await browser.newContext({ viewport: { width: 1000, height: 760 }, reducedMotion: "no-preference" });
      try {
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const stateRef = {
          data: makeList(2),
          importSources: [{
            id: "codex", name: "Codex", path: "~/.codex/config.toml", found: true,
            items: [
              { ref: "r1", status: "new", provider: { name: "Relay One", chat: "https://one.example/v1", key: "sk-…1111" } },
              { ref: "r2", status: "new", provider: { name: "Relay Two", chat: "https://two.example/v1", key: "sk-…2222" } },
            ],
          }],
        };
        await page.route("**/*", serve(stateRef, "en"));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator('#providers .row.provider[data-id="p1"]').waitFor();

        await page.locator("#addProvider").click();
        await page.locator("#addSheet .add-tools button", { hasText: /Import/ }).click();
        const picker = page.locator("#modal .importapps");
        await picker.locator(".approw").first().waitFor();
        await picker.locator(".bar button.primary").click();

        await page.locator('#providers .row.provider[data-id="imp-1"].pv-added').waitFor();
        await page.locator('#providers .row.provider[data-id="imp-2"].pv-added').waitFor();
        assert.equal(await page.locator("#view-providers .row.provider.pv-added").count(), 2);
        assert.deepEqual(errors, []);
      } finally {
        await ctx.close();
      }
    });

    // 5. New subscription via signedIn waits until the editor modal closes, then flashes
    await t.test("new subscription waits for its editor modal to close before flashing", async () => {
      const ctx = await browser.newContext({ viewport: { width: 1000, height: 760 }, reducedMotion: "no-preference" });
      try {
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const stateRef = { data: makeList(2) };
        await page.route("**/*", serve(stateRef, "en"));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator('#providers .row.provider[data-id="p1"]').waitFor();

        // Simulate signedIn completing for a brand new Codex subscription
        stateRef.data = {
          ...stateRef.data,
          providers: [...stateRef.data.providers, makeProvider("codex", "Codex", {
            icon: "codex-color", chat: "",
            account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "Plus", logins: [{ user: "me@example.com", active: true, on: true }] },
          })],
        };
        await page.evaluate(() => signedIn({ agent: "codex", user: "me@example.com", using: true }));
        await page.locator("#modal .editor").waitFor();
        await page.waitForTimeout(200);
        assert.equal(await page.locator('#providers .row.provider[data-id="codex"].pv-added').count(), 0, "does not flash behind the open modal");

        // Closing the modal reveals and flashes the newly added subscription row
        await page.locator("#modal .editor .bar .ed-cancel").click();
        await page.locator("#modal").waitFor({ state: "hidden" });
        await page.locator('#providers .row.provider[data-id="codex"].pv-added').waitFor();
        assert.deepEqual(errors, []);
      } finally {
        await ctx.close();
      }
    });

    // 6. Reduced motion (system and Settings): calm static border, no animation
    for (const [label, ctxOpts, prefs] of [
      ["system reduced motion", { reducedMotion: "reduce" }, {}],
      ["Settings Reduce motion", { reducedMotion: "no-preference" }, { reduceMotion: true }],
    ]) {
      await t.test(`${label}: static outline with no animation`, async () => {
        const ctx = await browser.newContext({ viewport: { width: 1000, height: 680 }, ...ctxOpts });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const stateRef = { data: makeList(20) };
          await page.route("**/*", serve(stateRef, "en", prefs));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator('#providers .row.provider[data-id="p1"]').waitFor();

          // Duplicate top row while at scrollTop=0 to also verify instant reveal under reduced motion
          await page.locator('#providers .row.provider[data-id="p1"]').click();
          await page.locator("#modal .editor").waitFor();
          await page.locator("#modal .editor .bar button", { hasText: "Duplicate" }).click();
          await page.locator("#modal .editor.new").waitFor();
          await page.locator("#modal .editor .bar button.primary").click();

          await page.locator('#providers .row.provider[data-id="provider-1-copy"].pv-added').waitFor();
          const info = await inspectAdded(page, "provider-1-copy");
          assert.equal(info.anim, "none", "no flashing animation under reduced motion");
          assert.equal(info.opacity, "1", "calm steady outline visible");
          assert.deepEqual(info.anims, [], "no running web/CSS animations on the row");
          assert.equal(info.inView, true, "still brought into view");
          assert(info.scrollTop > 0, "scrolled down to reveal off-screen row");
          await page.waitForFunction(() => !document.querySelector('#providers .row.provider[data-id="provider-1-copy"].pv-added'), null, { timeout: 2500 });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
