// Run with Node's test runner and Playwright on the module path; see README.md.
// The Requests' pager goes straight to a page (cxzlw on Discord: a page far
// down took Older, Older, Older…): the requests shown, between Newer and
// Older, open a list of every page with the one shown ticked and in sight; a
// number typed and Enter goes there. The pager stays where it is on the
// screen, the list survives the ledger reading itself again, and a ledger of
// thousands of pages has every one in it. Every language, a narrow window, light
// and dark, no backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { click } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const row = (i) => ({ t: new Date(now - (60 + i * 60) * 1e3).toISOString(), agent: "codex", agentName: "Codex", icon: "codex-color", provider: "relay", providerName: "Relay", host: "team", req: "sol", model: "gpt-6-sol", served: "gpt-6-sol", in: 100, out: 10, status: 200, ms: 900, priced: true, cost: .01 });

function server(lang, theme, total, asked) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme }, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/usage/requests") {
      const offset = +url.searchParams.get("offset") || 0, n = Math.max(0, Math.min(100, total - offset));
      asked.push(offset);
      return json({ period: url.searchParams.get("period"), rows: Array.from({ length: n }, (_, i) => row(offset + i)), offset, total, calls: total, errors: 0, input: total * 100, output: total * 10, cache_read: 0, cache_write: 0, reasoning: 0, cost: total * .01, unpriced: 0, agents: [{ id: "codex", name: "Codex", icon: "codex-color" }], callerKeys: [] });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: total, errors: 0, input: 1, output: 1, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 1, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/gateway/trace") return json({ mine: false, seq: 0, routes: [], totals: { requests: 0, rerouted: 0, errors: 0 }, now: new Date().toISOString() });
    if (url.pathname === "/api/gateway/history") return json({ days: [], routes: [], cut: false });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const L = {
  en: { at: "1–100 of 12,345", at37: "3,601–3,700 of 12,345", page: "Page 37", last: "Page 124", head: "Go to page" },
  zh: { at: "第 1–100 条，共 12,345 条", at37: "第 3,601–3,700 条，共 12,345 条", page: "第 37 页", last: "第 124 页", head: "跳到第几页" },
  "zh-TW": { at: "第 1–100 條，共 12,345 條", at37: "第 3,601–3,700 條，共 12,345 條", page: "第 37 頁", last: "第 124 頁", head: "跳到第幾頁" },
  ja: { at: "12,345 件中 1–100", at37: "12,345 件中 3,601–3,700", page: "37 ページ", last: "124 ページ", head: "ページへ移動" },
  de: { at: "1–100 von 12.345", at37: "3.601–3.700 von 12.345", page: "Seite 37", last: "Seite 124", head: "Zur Seite" },
  ko: { at: "12,345개 중 1–100", at37: "12,345개 중 3,601–3,700", page: "37페이지", last: "124페이지", head: "페이지로 이동" },
};

const pick = (page) => page.locator("#ledPager > *").nth(1);
const menu = (page) => page.locator(".pop.proto-menu");
const until = async (what, ok) => {
  for (let i = 0; i < 400; i++) { if (await ok()) return; await new Promise((r) => setTimeout(r, 25)); }
  assert.fail(what);
};
// the ticked page is inside the list's own box, not under its search field
const ticked = (page) => page.evaluate(() => {
  const box = document.querySelector(".pop.proto-menu"), on = box?.querySelector(".pm-item.on");
  if (!on) return null;
  const b = box.getBoundingClientRect(), r = on.getBoundingClientRect(), top = box.querySelector(".sc-top")?.getBoundingClientRect().bottom ?? b.top;
  return { name: on.querySelector(".pm-name").textContent, seen: r.top >= top - 1 && r.bottom <= b.bottom + 1 };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the Requests' pager goes straight to a page`, async (t) => {
    const browser = await { chromium, webkit }[engine].launch();
    t.after(() => browser.close());
    const open = async (lang, theme, width, total, asked) => {
      const page = await browser.newPage({ viewport: { width, height: 760 }, colorScheme: theme });
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, theme, total, asked));
      await page.goto("http://magpie.test/?view=usage&tab=requests");
      if (!(await page.locator("#ledPager").isVisible())) {
        const tab = page.locator("#usageTab .opt").nth(1);
        if (await tab.isVisible()) await click(page, tab);
      }
      await page.locator(".led tbody tr").first().waitFor();
      await page.mouse.move(width / 2, 400);
      await until("the pager never came into view", async () => {
        const b = await page.locator("#ledPager").boundingBox(), v = await page.locator("#view-usage").boundingBox();
        if (b && b.y + b.height < v.y + v.height - 6) return true;
        await page.mouse.wheel(0, 400);
        return false;
      });
      await page.waitForTimeout(300);
      return { page, errors };
    };

    for (const [lang, w] of Object.entries(L)) for (const width of [1100, 420]) {
      await t.test(`${lang} ${width}: a page picked from the list`, async () => {
        const asked = [], { page, errors } = await open(lang, width === 420 ? "dark" : "light", width, 12345, asked);
        assert.equal(await pick(page).textContent(), w.at);
        const at = () => page.locator("#ledPager").evaluate((p) => p.getBoundingClientRect().top);
        const was = await at();

        await click(page, pick(page));
        assert.equal(await menu(page).count(), 1, "a click on the requests shown opens the list of pages");
        assert.equal(await menu(page).locator(".pm-head").textContent(), w.head);
        assert.equal(await menu(page).locator(".pm-item").count(), 124, "every page is in it");
        assert.equal(await menu(page).locator(".pm-name").last().textContent(), w.last);
        const box = await menu(page).boundingBox();
        assert.ok(box.width <= 200, "the list is as wide as a page needs, not " + box.width);
        assert.ok(box.x >= 0 && box.x + box.width <= width && box.y >= 0 && box.y + box.height <= 760, "the list is inside the window: " + JSON.stringify(box));
        if (process.env.SHOTS) { await page.waitForTimeout(400); await page.screenshot({ path: path.join(process.env.SHOTS, `${engine}-ledger-pages-${lang}-${width}.png`) }); }

        // its number typed, Enter
        await menu(page).locator("input").fill("37");
        await page.keyboard.press("Enter");
        await until("page 37 was never asked for", () => asked.at(-1) === 3600);
        await until("page 37 was never shown", async () => (await pick(page).textContent()) === w.at37);
        assert.equal(await menu(page).count(), 0, "a pick shuts the list");
        await page.waitForTimeout(200);
        assert.ok(Math.abs(await at() - was) <= 1, `the pager moved from ${was} to ${await at()}`);

        // open again: page 37 ticked and in sight; the last page by a click
        await click(page, pick(page));
        assert.deepEqual(await ticked(page), { name: w.page, seen: true });
        await menu(page).locator("input").fill("124");
        await click(page, menu(page).locator(".pm-item:visible").first());
        await until("the last page was never asked for", () => asked.at(-1) === 12300);
        await until("the last page was never shown", async () => (await page.locator(".led tbody tr").count()) === 45);
        await until("Older goes nowhere on the last page", () => page.locator("#ledPager > *").nth(2).isDisabled());
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "the page scrolls sideways");
        assert.deepEqual(errors, []);
        await page.close();
      });
    }

    await t.test("the ledger reading itself again leaves the open list alone, and a second click shuts it", async () => {
      const asked = [], { page, errors } = await open("en", "light", 1100, 1234, asked);
      await click(page, pick(page));
      const n = asked.length;
      await page.evaluate(() => loadLedger());
      await until("the ledger wasn't read again", () => asked.length > n);
      await page.waitForTimeout(200);
      assert.equal(await menu(page).count(), 1, "the list was shut by a read");
      assert.equal(await pick(page).getAttribute("aria-expanded"), "true", "its button lost what it had open");
      await click(page, pick(page));
      assert.equal(await menu(page).count(), 0, "a second click shuts the list");
      assert.equal(await pick(page).getAttribute("aria-expanded"), "false");
      assert.deepEqual(errors, []);
      await page.close();
    });

    await t.test("a ledger of 5,000 pages has them all in its list", async () => {
      const asked = [], { page, errors } = await open("en", "light", 1100, 500000, asked);
      const ms = await page.evaluate(() => {
        const b = document.querySelector("#ledPager").children[1], from = performance.now();
        b.click();
        document.querySelector(".pop.proto-menu")?.getBoundingClientRect();
        return document.querySelectorAll(".pop.proto-menu .pm-item").length === 5000 ? performance.now() - from : -1;
      });
      assert.ok(ms >= 0, "not every page is in the list");
      if (process.env.SAY) console.log(engine, "5,000 pages in", Math.round(ms), "ms");
      assert.deepEqual(errors, []);
      await page.close();
    });
  });
}
