// Run with Node's test runner and Playwright on the module path; see README.md.
// A Settings row's name of one line sits on the row's middle, level with
// its control (selenoskia on X, 11-30, on 0.1.5168 in Chinese: 「设置中选项
// 文本有的垂直居中，有的是歪的」). The rule that puts an icon and its words
// at a row's top (04d0ecdbe, 11-28) took every row whose name has a line
// under it, icon or not. In Settings that line rests out of sight
// (settingshints.js), so the name is one line beside a taller control, and
// at the top it sat 4.4px over the row's middle: Allowances' Menu bar cost,
// Allowance display, Currency and Number units were high, while Totals in
// and Day starts at, with no line, were level. Tracing's rows, held at the
// top by a rule of their own (made while their lines were in sight), sat
// 4.4px high the same way.
//
// Every tab Settings shows, in Chromium and WebKit, all five languages, at
// 1100px and 420px, with the pointer away: each row with no icon (an
// icon's rows are icon-text-top.test.cjs's), whose name is one line and
// whose parts stand side by side, has its name's middle within 1px of the
// middle of the row's box inside its padding. Each offender is named with
// its tab and offset. MAGPIE_ASSETS runs it at older assets.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, openPart } = require("./reader.cjs");

const assets = path.resolve(__dirname, process.env.MAGPIE_ASSETS || "../assets");

function settings(lang) {
  return {
    theme: "light", lang, tray: "panel", textSize: 100, version: "0.1.5168", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    // the reporter's Allowances: each provider's own currency, totals in
    // yuan, Chinese number units
    currency: "provider", totalCurrency: "cny", chineseUnits: true,
    proxy: "", proxyNow: "none", proxySource: "none", redact: true, redactPersonal: true, redactWords: [],
    lanURLs: [], searchVendors: [], searchAPIs: [], fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
}

function serve(lang) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings(lang) });
    if (url.pathname === "/api/settings") return json(settings(lang));
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/plugins/builtin") return json([]);
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: [], picker: false, movable: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? r.fulfill({ body, contentType }) : r.fulfill({ status: 404, body: "" }));
  };
}

// every row of the tab shown that the rule is about: its name's offset
// from the row's middle, and whether its line under the name rests out
// of sight
function rows(part) {
  const out = [];
  for (const r of document.querySelectorAll(`#setPage-${part} .row.pref`)) {
    const name = r.querySelector(":scope > .who > .name"), who = name?.parentElement;
    if (!name || !r.getClientRects().length || !name.getClientRects().length) continue;
    if (r.querySelector(":scope > :is(.ic, .pm-logo, .ag-handle)")) continue; // icon-text-top.test.cjs
    const cs = getComputedStyle(r);
    if (cs.display !== "flex") continue;
    const nb = name.getBoundingClientRect(), wb = who.getBoundingClientRect(), rb = r.getBoundingClientRect();
    const lh = parseFloat(getComputedStyle(name).lineHeight) || parseFloat(getComputedStyle(name).fontSize) * 1.4;
    // the name one line, and nothing in sight under it
    if (nb.height > lh * 1.5 || wb.height > nb.height + 1) continue;
    // its parts side by side: each beside the name, none wrapped under it
    const parts = [...r.children].filter((c) => c !== who && c.getClientRects().length && !/absolute|fixed/.test(getComputedStyle(c).position));
    if (parts.some((c) => { const b = c.getBoundingClientRect(); return b.top >= wb.bottom || b.bottom <= wb.top; })) continue;
    const top = rb.top + parseFloat(cs.borderTopWidth) + parseFloat(cs.paddingTop), bottom = rb.bottom - parseFloat(cs.borderBottomWidth) - parseFloat(cs.paddingBottom);
    const resting = [...who.querySelectorAll(":scope > .sub")].some((s) => s.textContent.trim() && s.getBoundingClientRect().height <= 4);
    out.push({ row: r.id || name.textContent.trim(), off: Math.round(((nb.top + nb.bottom) / 2 - (top + bottom) / 2) * 100) / 100, resting });
  }
  return out;
}

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
for (const engine of engines) {
  test(`${engine}: a Settings row's name of one line sits on the row's middle`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["zh", "en", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.addInitScript(() => Object.defineProperty(navigator, "platform", { get: () => "MacIntel" }));
        await page.route("**/*", serve(lang));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=settings&tab=usage");
        await settingsDrawn(page);
        await page.mouse.move(1, 1);
        const bad = [];
        let checked = 0, resting = 0;
        // every tab Settings shows (Plugins and Tracing only when they hold something)
        const parts = await page.evaluate(() => [...document.querySelectorAll("[id^=setTab-]")].filter((b) => !b.hidden).map((b) => b.dataset.set));
        assert.ok(parts.length >= 7, `Settings shows ${parts.join(", ")}`);
        for (const part of parts) {
          await openPart(page, part);
          await page.waitForFunction((p) => document.getElementById("setPage-" + p)?.hidden === false, part);
          const got = await page.evaluate(rows, part);
          checked += got.length;
          resting += got.filter((g) => g.resting).length;
          for (const g of got) if (Math.abs(g.off) > 1) bad.push(`${part} › ${g.row}: ${g.off > 0 ? "+" : ""}${g.off}px`);
          if (part === "usage") {
            // the reporter's rows are all checked: a line at rest and none
            const ids = got.map((g) => g.row);
            for (const id of ["trayCostRow", "quotaLeftRow", "totalCurrencyRow", ...(lang.startsWith("zh") ? ["unitsRow"] : [])]) assert.ok(ids.includes(id), `Allowances' ${id} wasn't measured: ${ids.join(", ")}`);
          }
        }
        assert.ok(resting >= 10, `only ${resting} rows with a line at rest were measured`);
        assert.deepEqual(bad, [], `names off the row's middle (${bad.length} of ${checked}):\n${bad.join("\n")}`);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
