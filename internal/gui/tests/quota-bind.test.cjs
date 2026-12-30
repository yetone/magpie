// Run with Node's test runner and Playwright on the module path; see README.md.
// FrankYa25198244 on X: a quota source of its own (a custom provider kept
// for a relay's numbers) bound to the provider it pays for, the two one
// card on Usage → Overview. From the source card's ⋯, Merge into… opens
// the provider picker; picked, the card goes into the provider's, in a box
// of its own that keeps its groups, their resets and its curve, and the
// card adds magpie's cost, calls and tokens for its provider in the
// period. A range picked reads the period's figures again and not the
// allowances, which go by each provider's own cycle. Show … on its own,
// from the card's ⋯, has the source's card back. A provider with no card
// of its own gets one made for it. Every language, Chromium and WebKit,
// wide and at a phone's width; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();

function fixtures() {
  const now = Date.now(), month = now + 9 * 24 * H, day = now + 20 * H;
  const quotas = [
    { provider: "relay", name: "Relay", icon: "generic", windows: [], balance: "$87.50", readAt: iso(now) },
    { provider: "relay-quota", name: "Relay quota", icon: "generic", readAt: iso(now), windows: [
      { name: "Month", used: 12.5, amount: 12.5, limit: 100, unit: "USD", group: true, resetsAt: iso(month) },
      { name: "Overseas", used: 90, amount: 45, limit: 50, unit: "USD", group: true, resetsAt: iso(day) },
    ] },
    { provider: "kimi", name: "Kimi", icon: "kimi-color", windows: [{ name: "Weekly", used: 10, resetsAt: iso(now + 3 * 24 * H) }], readAt: iso(now) },
  ];
  const points = [];
  for (let h = 30; h >= 0; h -= 3) points.push({ at: iso(now - h * H), left: 40 + h, start: iso(day - 24 * H), resetsAt: iso(day) });
  const history = [{ provider: "relay-quota", user: "", lines: [{ name: "Overseas", points }] }];
  const tot = (calls, input, output, cost) => ({ calls, errors: 0, input, output, cache_read: 0, cache_write: 0, reasoning: 0, cost, unpriced: 0 });
  const usage = (calls, cost) => ({
    ...tot(calls, calls * 400, calls * 100, cost), bucket: "day", path: "~/.config/magpie/usage.jsonl",
    series: [{ label: "Mon", input: calls * 400, output: calls * 100, calls, cost }],
    agents: [{ id: "codex", name: "Codex", icon: "generic", ...tot(calls, calls * 400, calls * 100, cost) }],
    models: [{ id: "relay/m", provider: "relay", model: "m", name: "m", sub: "Relay", ...tot(calls, calls * 400, calls * 100, cost) }],
    accounts: [], callerKeys: [],
    providers: [{ id: "relay", provider: "relay", name: "Relay", icon: "generic", ...tot(calls, calls * 400, calls * 100, cost) }],
  });
  // what each period's read says: a range picked draws its own
  const periods = { today: usage(3, 0.5), "7d": usage(41, 6.25) };
  return { quotas, history, periods };
}
const PROVIDERS = [
  { id: "relay", name: "Relay", icon: "generic" },
  { id: "relay-quota", name: "Relay quota", icon: "generic" },
  { id: "kimi", name: "Kimi", icon: "kimi-color" },
  { id: "zen", name: "OpenCode Zen", icon: "generic" },
];

function server(lang, saved, log, data) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (body) => route.fulfill({ json: body });
    const settings = () => ({ lang, theme: "light", currency: "usd", usageBound: saved.bound, usageCardsHidden: saved.hidden });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/usage/arrange") {
      const body = JSON.parse(req.postData() || "{}");
      log.posts.push(body);
      if (body.bound) {
        const next = { ...saved.bound };
        if (body.bound.to) for (const k in next) if (next[k] === body.bound.from) next[k] = body.bound.to;
        if (body.bound.to) next[body.bound.from] = body.bound.to; else delete next[body.bound.from];
        saved.bound = next;
      }
      if (body.cardsHidden) saved.hidden = body.cardsHidden;
      return json(settings());
    }
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/usage/quotas") { log.quotas++; return json(data.quotas); }
    if (url.pathname === "/api/usage/quotas/history/holds") return json([]);
    if (url.pathname === "/api/usage/quotas/history") return json(data.history);
    if (url.pathname === "/api/usage") {
      const p = url.searchParams.get("period");
      log.usage.push(p);
      return json(data.periods[p] || data.periods.today);
    }
    if (url.pathname === "/api/providers") return json({ providers: PROVIDERS, presets: [], excluded: [], models: [], gateway: { running: true } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const say = (page, lang, s) => page.evaluate(([l, s]) => (l === "en" ? s : I18N[l][s]), [lang, s]);
const WORDS = ["Merge into…", "Merge into", "Show {name} on its own", "Show on its own", "Hide from Overview", "Calls through magpie in this period", "7 days"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a quota source merged into its provider's card", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [1200, 420]) {
        await t.test(`${lang} ${width}px`, async () => {
          const errors = [], saved = { bound: undefined, hidden: [] }, log = { posts: [], quotas: 0, usage: [] }, data = fixtures();
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          t.after(() => ctx.close());
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, saved, log, data));
          await page.goto("http://magpie.test/?view=usage");
          const card = (id) => page.locator(`#subscriptionUsage > .subscription-card[data-provider="${id}"]`);
          const cards = () => page.locator("#subscriptionUsage > .subscription-card").evaluateAll((cs) => cs.map((c) => c.dataset.provider));
          // the first load of the whole app, on a busy machine
          await card("relay-quota").waitFor({ timeout: 20000 });
          await page.waitForFunction(() => !!usage);
          const w = {};
          for (const s of WORDS) {
            w[s] = await say(page, lang, s);
            assert.ok(w[s], `${lang} has "${s}"`);
          }
          assert.deepEqual(await cards(), ["relay", "relay-quota", "kimi"]);
          const menuOf = async (id) => {
            const c = card(id);
            await reader.inView(page, c);
            await c.hover();
            await c.locator(".subscription-head .us-more").click();
            await page.locator(".row-menu").waitFor();
            return page.locator(".row-menu .rm-item");
          };
          const pick = async (id) => {
            const pop = page.locator(".pop.pc-pop");
            await pop.waitFor();
            assert.equal(await pop.locator("input.pc-in").count(), 1, "a search over the providers");
            const ids = await pop.locator("li.pc-opt").evaluateAll((ls) => ls.map((l) => l.title));
            assert.deepEqual(ids.sort(), ["kimi", "relay", "zen"], "every provider but itself");
            await pop.locator(`li.pc-opt[title="${id}"]`).click();
          };

          // Merge into…, from the source card's ⋯, through the provider picker
          let items = await menuOf("relay-quota");
          assert.ok((await items.allTextContents()).includes(w["Merge into…"]));
          await items.filter({ hasText: w["Merge into…"] }).click();
          await pick("relay");
          await page.waitForFunction(() => !document.querySelector('#subscriptionUsage > [data-provider="relay-quota"]'));
          assert.deepEqual(log.posts.at(-1), { bound: { from: "relay-quota", to: "relay" } });
          assert.deepEqual(saved.bound, { "relay-quota": "relay" });
          assert.deepEqual(await cards(), ["relay", "kimi"], "one card");

          // the source's box keeps its groups, each with its reset, and its
          // curve; the provider's balance, Month's $87.50 left, is told by
          // Month alone (balanceRepeated)
          const relay = card("relay");
          const box = relay.locator('.subscription-bound[data-bound="relay-quota"]');
          await box.waitFor();
          assert.equal((await box.locator(".subscription-account b").textContent()).trim(), "Relay quota");
          assert.equal(await relay.locator(":scope > .quota-balance:not(.quota-spend), :scope > .balance-curve").count(), 0, "the group's left not told again as the provider's balance");
          assert.deepEqual(await box.locator(".quota-name").allTextContents(), ["Month", "Overseas"]);
          assert.equal(await box.locator(".quota-reset").count(), 2, "each group its reset");
          const nums = (await box.locator(".quota-n").allTextContents()).join(" ");
          for (const s of ["12.5", "100", "45", "50"]) assert.ok(nums.includes(s), nums);
          assert.equal(await box.locator(".quota-curve").count(), 1, "its curve");

          // magpie's cost, calls and tokens for the provider in the period
          const spend = relay.locator(":scope > .quota-spend");
          assert.equal(await spend.count(), 1);
          assert.equal(await spend.getAttribute("title"), w["Calls through magpie in this period"]);
          assert.match(await spend.locator("b").textContent(), /0[.,]50/, "its cost");
          assert.match(await spend.locator(".quota-read").textContent(), /^3\D.*1[.,]5/, "its calls and tokens");

          // laid out apart, within the card and the page, no accent edge
          const layout = await relay.evaluate((c) => {
            const b = c.querySelector(".subscription-bound"), r = b.getBoundingClientRect(), cr = c.getBoundingClientRect();
            const prev = b.previousElementSibling.getBoundingClientRect(), next = b.nextElementSibling?.getBoundingClientRect();
            const st = getComputedStyle(b);
            return {
              gap: r.top - prev.bottom >= 6 && (!next || next.top - r.bottom >= 6),
              inside: r.left >= cr.left - 0.5 && r.right <= cr.right + 0.5,
              page: document.documentElement.scrollWidth <= innerWidth + 1,
              plainEdge: st.borderLeftColor === st.borderTopColor && st.borderLeftWidth === st.borderTopWidth,
            };
          });
          assert.deepEqual(layout, { gap: true, inside: true, page: true, plainEdge: true });
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await relay.scrollIntoViewIfNeeded();
            await relay.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-quota-bind.png`) });
          }

          // a range picked: the period's figures read again, the
          // allowances not
          const quotaReads = log.quotas;
          const strip = page.locator("#period .opt", { hasText: w["7 days"] });
          if (await strip.isVisible()) await reader.click(page, strip);
          else {
            await reader.click(page, page.locator("#usageRangeMenu"));
            await page.locator(".proto-menu .pm-item", { hasText: w["7 days"] }).click();
          }
          await page.waitForFunction(() => /6[.,]25/.test(document.querySelector('#subscriptionUsage > [data-provider="relay"] > .quota-spend')?.textContent || ""));
          assert.equal(log.usage.at(-1), "7d");
          assert.equal(log.quotas, quotaReads, "the allowances aren't read again for a range");
          assert.match(await spend.locator(".quota-read").textContent(), /^41\D.*20[.,]5/, "its calls and tokens in the range");
          assert.equal(await box.locator(".quota-name").count(), 2, "the source's groups as they were");

          // the source's own menu, in its box: on its own again
          await reader.inView(page, box);
          await box.locator(".subscription-account").click({ button: "right" });
          await page.locator(".row-menu").waitFor();
          assert.deepEqual(await page.locator(".row-menu .rm-item").allTextContents(), [w["Show on its own"], w["Hide from Overview"]]);
          await page.keyboard.press("Escape");

          // the card's ⋯: Show … on its own, and the source's card is back
          items = await menuOf("relay");
          const back = (await say(page, lang, "Show {name} on its own")).replace("{name}", "Relay quota");
          assert.ok((await items.allTextContents()).includes(w["Merge into…"]), "a card with one inside can be merged on");
          await items.filter({ hasText: back }).click();
          await card("relay-quota").waitFor();
          assert.deepEqual(log.posts.at(-1), { bound: { from: "relay-quota", to: "" } });
          assert.deepEqual(saved.bound, {});
          assert.deepEqual(await cards(), ["relay", "relay-quota", "kimi"]);
          assert.equal(await page.locator(".subscription-bound").count(), 0);

          // a provider with no card of its own: one is made for it, where
          // the source's was
          items = await menuOf("relay-quota");
          await items.filter({ hasText: w["Merge into…"] }).click();
          await pick("zen");
          await card("zen").waitFor();
          assert.deepEqual(await cards(), ["relay", "zen", "kimi"]);
          assert.equal((await card("zen").locator(".subscription-head b").textContent()).trim(), "OpenCode Zen");
          assert.equal(await card("zen").locator('.subscription-bound[data-bound="relay-quota"] .quota-name').count(), 2);
          assert.ok((await card("zen").locator(":scope > .quota-spend").textContent()).length, "its calls, none in the period");
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}

// 长安 on Discord: a card with only magpie's own count of its calls (no
// balance to read) had no Merge into…, and neither had one that holds
// others. The first goes in with its figures in its box, which the card's
// own count beside it leaves there; the second takes the ones it holds
// along, a level under the new card, and they stay when it goes back.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a spend card, and a card holding another, merged on", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, width] of [["en", 1200], ["de", 420]]) {
      await t.test(`${lang} ${width}px`, async () => {
        const errors = [], saved = { bound: undefined, hidden: [] }, log = { posts: [], quotas: 0, usage: [] }, data = fixtures();
        const zen = { id: "zen", provider: "zen", name: "OpenCode Zen", icon: "generic", calls: 5, errors: 0, input: 2000, output: 500, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0.2, unpriced: 0 };
        for (const p of Object.values(data.periods)) p.providers.push(zen);
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, saved, log, data));
        await page.goto("http://magpie.test/?view=usage");
        const card = (id) => page.locator(`#subscriptionUsage > .subscription-card[data-provider="${id}"]`);
        const cards = () => page.locator("#subscriptionUsage > .subscription-card").evaluateAll((cs) => cs.map((c) => c.dataset.provider));
        const boxes = (id) => card(id).locator(".subscription-bound").evaluateAll((bs) => bs.map((b) => b.dataset.bound).sort());
        const choose = async (id, words) => {
          await reader.inView(page, card(id));
          await card(id).hover();
          await card(id).locator(".subscription-head .us-more").click();
          await page.locator(".row-menu").waitFor();
          const item = page.locator(".row-menu .rm-item").filter({ hasText: words });
          assert.equal(await item.count(), 1, `${id}'s menu has "${words}"`);
          await item.click();
        };
        const into = await say(page, lang, "Merge into…");
        const merge = async (from, to) => {
          await choose(from, into);
          await page.locator(`.pop.pc-pop li.pc-opt[title="${to}"]`).click();
          await card(from).waitFor({ state: "detached" });
          assert.deepEqual(log.posts.at(-1), { bound: { from, to } });
        };
        await card("zen").waitFor({ timeout: 20000 });
        assert.deepEqual(await cards(), ["relay", "relay-quota", "kimi", "zen"]);

        await merge("zen", "kimi");
        const spent = card("kimi").locator('.subscription-bound[data-bound="zen"] .quota-spend');
        assert.match(await spent.locator("b").textContent(), /0[.,]20/, "its cost, in its box");
        assert.match(await spent.locator(".quota-read").textContent(), /^5\D.*2[.,]5/, "its calls and tokens");
        assert.equal(await card("kimi").locator(":scope > .quota-spend").count(), 1, "the card's own count beside it");

        await merge("relay-quota", "relay");
        await merge("relay", "kimi");
        const all = { "relay-quota": "kimi", relay: "kimi", zen: "kimi" };
        assert.deepEqual(saved.bound, all);
        const whole = async () => {
          assert.deepEqual(await cards(), ["kimi"]);
          assert.deepEqual(await boxes("kimi"), ["relay", "relay-quota", "zen"]);
          assert.deepEqual(await card("kimi").locator('.subscription-bound[data-bound="relay-quota"] .quota-name').allTextContents(), ["Month", "Overseas"]);
          assert.match(await spent.locator("b").textContent(), /0[.,]20/);
        };
        await whole();
        // the boxes stand apart, inside the card, and the page doesn't scroll sideways
        const laid = await card("kimi").evaluate((c) => {
          const cr = c.getBoundingClientRect(), bs = [...c.querySelectorAll(".subscription-bound")].map((b) => b.getBoundingClientRect());
          return {
            out: bs.filter((r) => r.left < cr.left - 0.5 || r.right > cr.right + 0.5).length,
            gap: Math.min(...bs.slice(1).map((r, i) => Math.round(r.top - bs[i].bottom))),
            wide: document.documentElement.scrollWidth - innerWidth > 1,
          };
        });
        assert.deepEqual({ ...laid, gap: laid.gap >= 5 }, { out: 0, gap: true, wide: false }, JSON.stringify(laid));
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await card("kimi").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-quota-bind-all.png`) });
        }
        // the same from what was saved
        await page.reload();
        await card("kimi").waitFor({ timeout: 20000 });
        await spent.waitFor();
        await whole();

        const own = (await say(page, lang, "Show {name} on its own")).replace("{name}", "Relay");
        await reader.inView(page, card("kimi"));
        await card("kimi").hover();
        await card("kimi").locator(".subscription-head .us-more").click();
        await page.locator(".row-menu .rm-item").getByText(own, { exact: true }).click();
        await card("relay").waitFor();
        assert.deepEqual(saved.bound, { "relay-quota": "kimi", zen: "kimi" });
        assert.deepEqual(await cards(), ["relay", "kimi"]);
        assert.deepEqual(await boxes("kimi"), ["relay-quota", "zen"]);
        assert.deepEqual(errors, []);
      });
    }
  });
}
