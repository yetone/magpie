// Run with Node's test runner and Playwright on the module path; see README.md.
// #10281: while scrolling Model settings, inline .mapi segmented controls
// (.segs > .opt with z-index: 1) painted over the sticky .mnhead header
// (z-index: 1) and intercepted clicks meant for the search box.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { sheetIn } = require("./model-sheet.cjs");

const assets = path.resolve(__dirname, "../assets");
const words = {
  en: { names: "Model settings" },
  zh: { names: "模型设置" },
};

function serve(lang) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const models = Array.from({ length: 24 }, (_, i) => ({
    id: `sol-${i}-preview`,
    name: `Sol ${i}`,
    on: true,
    efforts: [],
    images: false,
  }));
  const provider = {
    id: "relay",
    name: "Relay",
    icon: "generic",
    chat: "https://relay.example/v1",
    responses: "https://relay.example/v1/responses",
    anthropic: "https://relay.example/v1/messages",
    gemini: "https://relay.example/v1beta",
    models,
    agents: [],
    key: { set: true, masked: "sk-…1234" },
    ready: true,
  };
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json({ lang, theme: "light" });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], pools: [], groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [provider], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: sticky Model settings header stays above scrolled inline protocol controls`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 900, height: 640 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=providers");

      await page.locator('.row.provider[data-id="relay"]').click();
      await page.locator(".mfoot button", { hasText: words[lang].names }).click();
      await sheetIn(page);

      const list = page.locator(".mnames:not([hidden])");
      const head = list.locator(".mnhead");
      const find = head.locator("input.mfind");
      await find.waitFor();
      assert.ok((await list.locator(".mname .mapi .opt").count()) > 0, "multi-API provider renders inline .mapi options");

      // Scroll through positions where a row's .mapi segmented control passes
      // directly behind the sticky header and verify nothing outside .mnhead
      // intercepts pointer hit-testing over the header or search box.
      const hitLeaks = await page.evaluate(() => {
        const scroller = document.querySelector(".msheet > .mnames");
        const header = scroller.querySelector(".mnhead");
        const input = header.querySelector("input.mfind");
        const leaks = [];
        const maxScroll = Math.min(scroller.scrollHeight - scroller.clientHeight, 480);
        for (let y = 0; y <= maxScroll; y += 8) {
          scroller.scrollTop = y;
          const hr = header.getBoundingClientRect();
          const ir = input.getBoundingClientRect();
          const probes = [
            [ir.left + ir.width * 0.2, ir.top + ir.height * 0.5],
            [ir.left + ir.width * 0.5, ir.top + ir.height * 0.5],
            [ir.left + ir.width * 0.8, ir.top + ir.height * 0.5],
            [hr.left + 20, hr.top + hr.height * 0.5],
            [hr.right - 20, hr.top + hr.height * 0.5],
          ];
          for (const [px, py] of probes) {
            const el = document.elementFromPoint(px, py);
            if (!el || !header.contains(el)) {
              leaks.push({ scrollTop: y, px: Math.round(px), py: Math.round(py), tag: el?.tagName, cls: el?.className, text: el?.textContent?.trim() });
              if (leaks.length >= 5) return leaks;
            }
          }
        }
        return leaks;
      });
      assert.deepEqual(hitLeaks, [], `scrolled row controls overlapped .mnhead: ${JSON.stringify(hitLeaks)}`);

      // Align a scrolled row's .mapi control directly behind .mfind, click the
      // search box, and verify focus lands on .mfind without toggling .mapi.
      const align = await page.evaluate(() => {
        const scroller = document.querySelector(".msheet > .mnames");
        const input = scroller.querySelector(".mnhead input.mfind");
        const ir = input.getBoundingClientRect();
        const midY = ir.top + ir.height / 2;
        for (let y = 20; y <= scroller.scrollHeight - scroller.clientHeight; y += 4) {
          scroller.scrollTop = y;
          const opts = [...scroller.querySelectorAll(".mname .mapi .opt:not(.on)")];
          const under = opts.find((o) => {
            const r = o.getBoundingClientRect();
            return r.top <= midY && r.bottom >= midY && r.left < ir.right && r.right > ir.left;
          });
          if (under) {
            const r = under.getBoundingClientRect();
            return {
              x: Math.max(ir.left + 4, Math.min(ir.right - 4, (Math.max(ir.left, r.left) + Math.min(ir.right, r.right)) / 2)),
              y: midY,
              rowIdx: [...scroller.querySelectorAll(".mname")].indexOf(under.closest(".mname")),
            };
          }
        }
        return null;
      });
      assert.ok(align, "expected a scrolled row's .mapi option to align behind .mfind");
      await page.mouse.click(align.x, align.y);
      assert.ok(await find.evaluate((el) => document.activeElement === el), "clicking .mfind focuses the search box");
      const activeApi = await list.locator(".mname").nth(align.rowIdx).locator(".mapi .opt.on").getAttribute("data-seg");
      assert.equal(activeApi, "", "clicking .mfind must not toggle the scrolled row's protocol");
      assert.deepEqual(errors, []);
    });
  }
}
