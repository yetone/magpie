// Run with Node's test runner and Playwright on the module path; see README.md.
// The Custom menu's spans as tabs (iXerol on X: why are This month and Last
// month only presets under Custom?). The pin at the end of the menu's spans
// opens the app's menu (never a native <select>) of the spans to show as
// tabs; a tab then sits before All, is kept on this device, and asks for
// the month it is when the page reads it, not the one it was pinned in: a
// refresh past midnight on the month's last day asks for the new month, and
// so does the page opened again days later. The default strip is as it was
// with none pinned, and unticking a span takes its tab away again. In all
// five languages at 1100px and 390px on Chromium and WebKit; the API is
// faked, and MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));

function serve(lang, asked) {
  const settings = { theme: "light", lang, quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage") {
      const p = url.searchParams.get("period");
      asked.push(p);
      return json({ period: p, calls: 0, errors: 0, input: 0, output: 0, reasoning: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], path: "" });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const words = {
  en: { pins: "Show as tabs", month: "This month", last: "Last month", custom: "Custom", all: "All", strip: ["Today", "24 hours", "7 days", "30 days", "All", "Custom"] },
  zh: { pins: "固定为标签页", month: "本月", last: "上个月", custom: "自定义", all: "全部" },
  "zh-TW": { pins: "固定為分頁", month: "本月", last: "上個月", custom: "自定義", all: "全部" },
  ja: { pins: "タブとして表示", month: "今月", last: "先月", custom: "カスタム", all: "すべて" },
  de: { pins: "Als Tabs anzeigen", month: "Dieser Monat", last: "Letzter Monat", custom: "Benutzerdefiniert", all: "Alle" },
};
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 390];
// the month's last day, then past midnight into the next, then days later
const nov30 = new Date(2026, 10, 30, 23, 50);
const dec1 = new Date(2026, 11, 1, 0, 20);
const dec3 = new Date(2026, 11, 3, 9, 0);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const width of WIDTHS) {
      const w = words[lang];
      test(`${engine} ${lang} ${width}px: the Custom menu's spans as tabs`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-usage-range-pins.png`) });
          }
          await browser.close();
        });
        // the page's days in the zone this test's dates are made in (WebKit
        // doesn't take TZ from the environment)
        page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce", timezoneId: Intl.DateTimeFormat().resolvedOptions().timeZone })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        await page.clock.install({ time: nov30 });
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const asked = [];
        await page.route("**/*", serve(lang, asked));
        await page.goto("http://magpie.test/?view=usage");
        const phone = width < 600;
        const headMenu = page.locator("#usageRangeMenu");
        const ready = () => page.waitForFunction(() => document.querySelector("#period .opt") && !document.querySelector("#period .opt:disabled"));
        await ready();
        assert.equal(await page.locator("#period").isVisible(), !phone);
        // the strip's names, as the page shows them: the strip, or a phone's menu of it
        const names = () => page.$$eval("#period > .opt", (os) => os.map((o) => o.textContent.trim()));
        const onName = () => page.$eval("#period > .opt.on", (o) => o.textContent.trim());
        const opt = async (name) => {
          if (!phone) return page.locator("#period > .opt", { hasText: name }).first().click();
          await headMenu.click();
          const item = page.locator(".proto-menu .pm-item", { hasText: name });
          await item.first().click();
        };
        const openDays = async () => {
          if (phone) {
            await headMenu.click();
            const items = page.locator(".proto-menu .pm-item");
            await items.first().waitFor();
            await items.last().click();
          } else await page.locator("#period .range-opt").click();
          await page.locator(".range-menu").waitFor();
        };
        // the menu of spans: ticks, then Escape to close it, which applies them
        const togglePins = async (open, ...spans) => {
          await open();
          const menu = page.locator(".proto-menu:not(.range-menu)");
          await menu.waitFor();
          assert.equal((await menu.locator(".pm-head").textContent()).trim(), w.pins);
          assert.equal(await menu.locator(".pm-item[role=menuitemcheckbox]").count(), 4);
          assert.equal(await page.locator("select").count(), 0, "a native select");
          const box = await menu.boundingBox();
          assert.ok(box.x >= 0 && box.x + box.width <= width && box.y >= 0 && box.y + box.height <= 760, `the menu runs off the window: ${JSON.stringify(box)}`);
          for (const s of spans) await menu.locator(".pm-item", { hasText: s }).first().click();
          await page.keyboard.press("Escape");
          await menu.waitFor({ state: "detached" });
        };
        const viaPin = async () => {
          await openDays();
          const pin = page.locator(".range-menu .rm-pin");
          assert.equal(await pin.getAttribute("aria-label"), w.pins);
          // the pin sits on the spans' row, inside the menu
          const [p, m] = await Promise.all([pin.boundingBox(), page.locator(".range-menu").boundingBox()]);
          assert.ok(p.x >= m.x && p.x + p.width <= m.x + m.width, "the pin is outside its menu");
          await pin.click();
        };

        const before = await names();
        if (w.strip) assert.deepEqual(before, w.strip, "the default strip changed");
        assert.equal(before.length, 6);

        // This month and Last month shown as tabs, before All
        await togglePins(viaPin, w.month, w.last);
        await ready();
        const after = await names();
        assert.deepEqual(after, [...before.slice(0, 4), w.month, w.last, ...before.slice(4)]);
        assert.deepEqual(await page.evaluate(() => JSON.parse(localStorage.getItem("magpie.usagePins"))), ["month", "lastmonth"]);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page scrolls sideways");
        if (phone) {
          await headMenu.click();
          const items = await page.$$eval(".proto-menu .pm-item", (is) => is.map((i) => i.textContent.trim()));
          assert.deepEqual(items, after, "a phone's menu lists the tabs");
          await page.keyboard.press("Escape");
        }

        // This month: November, while it is
        asked.length = 0;
        await opt(w.month);
        await page.waitForFunction(() => document.querySelector("#period > .opt.on"));
        await ready();
        assert.ok(asked.includes("2026-11-01..2026-11-30"), "asked " + JSON.stringify(asked));
        assert.equal(await onName(), w.month);
        assert.equal((await page.locator("#period .range-opt").textContent()).trim(), w.custom, "Custom names no days");
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.usagePeriod")), "month");
        // the Custom menu shows its days, and its span is on there too
        await openDays();
        assert.equal(await page.locator(".range-menu .rm-span.on").textContent(), w.month);
        await page.keyboard.press("Escape");
        await page.locator(".range-menu").waitFor({ state: "detached" });

        // past midnight: the refresh asks for December
        await page.clock.setSystemTime(dec1);
        asked.length = 0;
        await page.locator("#usageReload").click();
        for (let i = 0; i < 50 && !asked.includes("2026-12-01..2026-12-01"); i++) await page.waitForTimeout(50);
        assert.ok(asked.includes("2026-12-01..2026-12-01"), "the refresh asked " + JSON.stringify(asked));
        assert.equal(await onName(), w.month);

        // opened again days later: This month, December's days so far
        await page.clock.setSystemTime(dec3);
        asked.length = 0;
        await page.reload();
        await ready();
        assert.equal(await onName(), w.month);
        assert.ok(asked.includes("2026-12-01..2026-12-03"), "opened again asked " + JSON.stringify(asked));
        assert.ok(!asked.some((p) => p.startsWith("2026-11")), "a frozen November: " + JSON.stringify(asked));
        // Last month: November, now
        asked.length = 0;
        await opt(w.last);
        for (let i = 0; i < 50 && !asked.includes("2026-11-01..2026-11-30"); i++) await page.waitForTimeout(50);
        assert.ok(asked.includes("2026-11-01..2026-11-30"), "Last month asked " + JSON.stringify(asked));
        await ready();
        assert.equal(await onName(), w.last);

        // This month unticked: its tab goes, Last month stays on; on a
        // desktop from a right-click on the strip itself
        await togglePins(phone ? viaPin : () => page.locator("#period > .opt", { hasText: w.last }).click({ button: "right" }), w.month);
        await ready();
        assert.deepEqual(await names(), [...before.slice(0, 4), w.last, ...before.slice(4)]);
        assert.equal(await onName(), w.last);
        // and Last month too: the strip as it was, its days under Custom
        await togglePins(viaPin, w.last);
        await ready();
        assert.equal((await names()).length, 6);
        assert.deepEqual((await names()).slice(0, 5), before.slice(0, 5));
        assert.match((await page.locator("#period .range-opt").textContent()).trim(), /–/, "Custom names the days");
        assert.deepEqual(await page.evaluate(() => JSON.parse(localStorage.getItem("magpie.usagePins"))), []);
        assert.deepEqual(errors, []);
      });
    }
  }
}
