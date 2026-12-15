// Run with Node's test runner and Playwright on the module path; see README.md.
// A custom provider's Quota groups under its Balance field (FrankYa25198244
// on X: a month's total and the overseas models' share on one card, the
// month for statistics only). A provider with none opens on none and an
// Add; one saved with them opens on them, each a card apart from the next,
// its name, Statistics only, Used and Limit in view and the rest under its
// own Advanced, picked from app menus, never a <select>. Check balance sends
// the groups as the form has them and puts each group's reading on its
// card; a Save sends them once changed and leaves them out otherwise, which
// the server keeps. Every language, Chromium and WebKit, wide and at a
// phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const models = ["claude-sonnet-4.5", "gpt-5.1", "deepseek-v3.2"];
const relay = {
  icon: "generic", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true, key: { set: true, masked: "sk-…one" },
  id: "relay", name: "Relay", chat: "https://relay.example.com/v1", responses: "", anthropic: "", gemini: "",
  balanceURL: "https://relay.example.com/balance", balancePath: "$data.left",
  models: models.map((id) => ({ id, name: id, on: true })), chosen: models,
};
const savedGroups = [
  { name: "Month", used: "$data.month.used", limit: "data.month.limit", period: "month", statsOnly: true },
  { name: "Overseas", url: "https://relay.example.com/overseas", used: "$used", limit: "50", models: ["claude-sonnet-4.5", "gpt-5.1"], alert: 80 },
];
const reading = {
  ok: true, amount: "$87.50",
  groups: [
    { name: "Month", group: true, aside: true, amount: 12.5, limit: 100, used: 12.5, unit: "USD" },
    { name: "Overseas", group: true, amount: 45, limit: 50, used: 90, unit: "USD", alertAt: 80 },
  ],
};

function serve(lang, provider, posts) {
  const providers = { providers: [provider], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/provider/save") { posts.push(["save", route.request().postDataJSON()]); return json(providers); }
    if (url.pathname === "/api/provider/balance") { posts.push(["balance", route.request().postDataJSON()]); return json(reading); }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// a pill scrolled into view before its click: the scroll's event comes a
// frame later and would shut the menu the click opened, as a reader's own
// scroll does
async function openPick(page, b) {
  // A button at the edge can still sit under the editor bar or window grip.
  await require("./reader.cjs").inEditor(page, b);
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  await b.click();
}
const say = (page, lang, s) => page.evaluate(([l, s]) => (l === "en" ? s : I18N[l][s]), [lang, s]);
const WORDS = ["Quota groups", "Add quota group", "Statistics only", "Used", "Limit", "Advanced", "URL", "Resets at", "Period", "Models", "Alert at", "Every month", "All models", "Remove", "Check balance", "Name", "Request method", "Save"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1200, 420]) {
      for (const saved of [false, true]) {
        test(`${engine} ${lang} ${width}px ${saved ? "saved" : "none"}: a custom provider's quota groups`, async (t) => {
          const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
          t.after(() => browser.close());
          const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], posts = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, saved ? { ...relay, quotaGroups: savedGroups } : relay, posts));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator(".row.provider", { hasText: "Relay" }).first().click();
          const editor = page.locator("#modal:not([hidden]) .editor");
          const w = {};
          for (const s of WORDS) {
            w[s] = await say(page, lang, s);
            assert.ok(w[s], `${lang} has "${s}"`);
          }
          const box = editor.locator(".qgs");
          await box.waitFor({ state: "attached" });
          if (!(await box.isVisible())) {
            await box.locator("xpath=ancestor::details[1]/summary").click();
            await box.waitFor();
          }
          assert.equal(await editor.locator("label", { hasText: w["Quota groups"] }).count() >= 1, true, "named Quota groups");
          const cards = box.locator(".qg");
          const add = box.getByRole("button", { name: w["Add quota group"], exact: true });

          if (!saved) {
            assert.equal(await cards.count(), 0, "none opens on none");
            await add.click();
            await add.click();
          }
          assert.equal(await cards.count(), 2);
          const [one, two] = [cards.nth(0), cards.nth(1)];
          if (saved) {
            assert.equal(await one.getByLabel(w.Name, { exact: true }).inputValue(), "Month");
            assert.equal(await one.getByRole("checkbox", { name: w["Statistics only"] }).isChecked(), true, "the month is statistics only");
            assert.equal(await two.getByRole("checkbox", { name: w["Statistics only"] }).isChecked(), false);
            assert.equal(await two.getByLabel(w.Used, { exact: true }).inputValue(), "$used");
            assert.equal(await two.getByLabel(w.Limit, { exact: true }).inputValue(), "50");
          } else {
            await one.getByLabel(w.Name, { exact: true }).fill("Month");
            await one.getByLabel(w.Used, { exact: true }).fill("$data.month.used");
            await one.getByLabel(w.Limit, { exact: true }).fill("data.month.limit");
            await one.getByRole("checkbox", { name: w["Statistics only"] }).check();
            await two.getByLabel(w.Name, { exact: true }).fill("Overseas");
            await two.getByLabel(w.Used, { exact: true }).fill("$used");
            await two.getByLabel(w.Limit, { exact: true }).fill("50");
          }
          // the rest under the card's own Advanced, shut till opened
          const adv = two.locator("details.qg-adv");
          assert.equal(await adv.evaluate((d) => d.open), false, "Advanced starts shut");
          assert.equal(await two.getByLabel(w["Alert at"], { exact: true }).isVisible(), false);
          await adv.locator(":scope > summary").click();
          const pick = (name) => adv.getByRole("button", { name, exact: true });
          await pick(w.Models).waitFor();
          assert.equal(await pick(w.Models).textContent(), saved ? (await say(page, lang, "{n} models")).replace("{n}", "2") : w["All models"]);
          if (!saved) {
            await adv.getByLabel(w.URL, { exact: true }).fill("https://relay.example.com/overseas");
            await adv.getByLabel(w["Resets at"], { exact: true }).fill("resets_at");
            await openPick(page, pick(w.Period));
            await page.locator(".proto-menu .pm-item", { hasText: w["Every month"] }).click();
            assert.equal(await pick(w.Period).textContent(), w["Every month"]);
            await openPick(page, pick(w.Models));
            const menu = page.locator(".proto-menu");
            for (const id of ["claude-sonnet-4.5", "gpt-5.1"]) await menu.locator(".pm-item", { hasText: id }).click();
            await page.keyboard.press("Escape");
            await adv.getByLabel(w["Alert at"], { exact: true }).fill("80");
          }
          assert.equal(await box.locator("select").count(), 0, "app menus, no <select>");

          const layout = await box.evaluate((b) => {
            const cs = [...b.querySelectorAll(".qg")].map((c) => c.getBoundingClientRect());
            const outer = b.closest(".editor").getBoundingClientRect();
            const st = getComputedStyle(b.querySelector(".qg"));
            return {
              gap: cs[1].top - cs[0].bottom >= 6,
              inside: cs.every((r) => r.left >= outer.left - 1 && r.right <= outer.right + 1),
              page: document.documentElement.scrollWidth <= innerWidth + 1,
              plainEdge: st.borderLeftColor === st.borderTopColor && st.borderLeftWidth === st.borderTopWidth,
              names: [...b.querySelectorAll(".qg-name")].every((i) => i.getBoundingClientRect().width >= 100),
            };
          });
          assert.deepEqual(layout, { gap: true, inside: true, page: true, plainEdge: true, names: true }, "cards apart, within the editor, no accent edge");
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await two.scrollIntoViewIfNeeded();
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${saved ? "saved" : "none"}-quota-groups.png`) });
          }

          // Check balance: the groups as the form has them, each read on its card
          await openPick(page, editor.getByRole("button", { name: w["Check balance"], exact: true }));
          await two.locator(".qg-res.ok").waitFor();
          const asked = posts.find(([k]) => k === "balance")[1];
          if (saved) assert.equal(asked.quotaGroups, undefined, "unchanged: the saved groups are asked");
          else assert.deepEqual(asked.quotaGroups.map((g) => g.name), ["Month", "Overseas"]);
          assert.equal(await two.locator(".qg-res").textContent(), "45 / 50 USD · 90%");
          assert.equal(await one.locator(".qg-res").textContent(), "12.5 / 100 USD · 12.5%");

          if (saved) {
            await editor.locator(".bar button.primary").click();
            for (let i = 0; i < 100 && !posts.some(([k]) => k === "save"); i++) await page.waitForTimeout(20);
            assert.equal(posts.find(([k]) => k === "save")[1].quotaGroups, undefined, "left out, so kept");
            await page.locator(".row.provider", { hasText: "Relay" }).first().click();
            const again = page.locator("#modal:not([hidden]) .editor .qgs");
            await again.waitFor({ state: "attached" });
            if (!(await again.isVisible())) await again.locator("xpath=ancestor::details[1]/summary").click();
            await again.locator(".qg").first().getByRole("button", { name: w.Remove, exact: true }).click();
            assert.equal(await again.locator(".qg").count(), 1);
          }
          await page.locator("#modal:not([hidden]) .editor .bar button.primary").click();
          for (let i = 0; i < 100 && posts.filter(([k]) => k === "save").length < (saved ? 2 : 1); i++) await page.waitForTimeout(20);
          const sent = posts.filter(([k]) => k === "save").at(-1)[1].quotaGroups;
          if (saved) assert.deepEqual(sent.map((g) => g.name), ["Overseas"], "the one removed is gone");
          else {
            assert.equal(sent.length, 2);
            assert.deepEqual([sent[0].name, sent[0].used, sent[0].limit, sent[0].statsOnly], ["Month", "$data.month.used", "data.month.limit", true]);
            const o = sent[1];
            assert.deepEqual([o.name, o.used, o.limit, !!o.statsOnly, o.url, o.reset, o.period, o.models, o.alert], ["Overseas", "$used", "50", false, "https://relay.example.com/overseas", "resets_at", "month", ["claude-sonnet-4.5", "gpt-5.1"], 80]);
          }
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}

// The card: each group's used / limit and share, on the
// Usage page, as /api/usage/quotas gives a custom provider with groups.
const card = {
  provider: "relay", name: "Relay", icon: "generic", balance: "$87.50", readAt: new Date().toISOString(),
  windows: [
    { name: "Month", used: 12.5, amount: 12.5, limit: 100, unit: "USD", group: true, aside: true, resetsAt: new Date(Date.now() + 9 * 864e5).toISOString() },
    { name: "Overseas", used: 90, amount: 45, limit: 50, unit: "USD", group: true, alertAt: 80 },
  ],
};
function serveUsage(lang) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [{ ...relay, quotaGroups: savedGroups }], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json([card]);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    for (const width of [1200, 420]) {
      test(`${engine} ${lang} ${width}px: the card shows each quota group`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serveUsage(lang));
        await page.goto("http://magpie.test/?view=usage");
        const sub = page.locator(".subscription-card", { hasText: "Relay" }).first();
        await sub.waitFor();
        const text = (await sub.textContent()).replace(/\s+/g, " ");
        for (const s of ["Month", "Overseas", "45 / 50", "12.5 / 100"]) assert.ok(text.includes(s), `the card has ${s}: ${text}`);
        // $87.50 is Month's left (100 − 12.5), told by its group, not again
        // as the provider's balance (FrankYa25198244; balance-repeated)
        assert.equal(await sub.locator(":scope > .quota-balance:not(.quota-spend), .balance-curve").count(), 0, `no balance row: ${text}`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), true);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await sub.scrollIntoViewIfNeeded();
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-quota-groups-card.png`) });
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
