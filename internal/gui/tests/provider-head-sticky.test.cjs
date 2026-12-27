// Run with Node's test runner and Playwright on the module path; see README.md.
// The Providers list's head (#pvHead: the search, Select, Hide accounts and
// + Add provider) stays pinned at the top of #view-providers as a long list
// scrolls (chen on Discord: scrolled down, adding a provider meant scrolling
// back up first). At the top it is in its place over the first row, not
// stuck; scrolled down it is held at the view's top, frosted (.stuck), with
// Add provider, the search and Select clear to press; a click in it moves
// nothing; Add provider opens the add sheet from there and Back to added
// comes back to the same place; the Select bar holds under the head, never
// under it; back at the top .stuck clears. Every language, both engines,
// wide and narrow (the head's two rows); no backend.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];

// enough rows that the list runs far past the window
const providers = Array.from({ length: 40 }, (_, i) => ({
  id: "relay-" + i, name: "Relay " + i, icon: "openai", preset: "", host: `api.relay-${i}.example.com`,
  models: [], agents: [], key: { set: true, masked: "sk-…" + String(1000 + i) },
}));
const presets = Array.from({ length: 30 }, (_, i) => ({ id: "vendor-" + i, name: "Vendor " + i, icon: "openai", kind: "vendor", chat: `https://api.vendor-${i}.example.com/v1`, added: false }));

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers, presets, excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// a wheel step over the view, landed before the next look; a loaded WebKit
// can take seconds to land one, so a step is given 5s before it counts as
// the end (#10643)
async function wheel(page, dy) {
  const was = await page.evaluate(() => document.getElementById("view-providers").scrollTop);
  const v = await page.locator("#view-providers").boundingBox();
  await page.mouse.move(v.x + v.width / 2, v.y + v.height * 0.7);
  await page.mouse.wheel(0, dy);
  return page.waitForFunction((was) => document.getElementById("view-providers").scrollTop !== was, was, { timeout: 5000 }).then(() => true, () => false);
}
const scrollDown = async (page, to) => {
  for (let i = 0; i < 12 && (await page.evaluate((to) => { const v = document.getElementById("view-providers"); return v.scrollTop < to && v.scrollTop < v.scrollHeight - v.clientHeight - 2; }, to)); i++) if (!(await wheel(page, 200))) break;
};

const where = (page) => page.evaluate(() => {
  const r = (e) => e.getBoundingClientRect();
  const view = document.getElementById("view-providers"), head = document.getElementById("pvHead");
  // what a press at an element's middle lands on
  const clear = (e) => {
    if (!e || !e.getClientRects().length) return false;
    const b = r(e), hit = document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2);
    return !!hit && (hit === e || e.contains(hit));
  };
  const rows = [...view.querySelectorAll("#providers > .row.provider")].filter((x) => x.getClientRects().length);
  const sel = document.getElementById("pvSel");
  return {
    stuck: head.classList.contains("stuck"), sticky: getComputedStyle(head).position,
    head: r(head), view: r(view), scroll: view.scrollTop,
    add: clear(document.getElementById("addProvider")), find: clear(document.getElementById("pvQ")),
    select: clear(document.getElementById("pvSelect")), mask: clear(document.getElementById("pvMask")),
    firstRow: rows[0] && r(rows[0]),
    sel: !sel.hidden && r(sel), selDone: clear(sel.querySelector(".pv-done")),
  };
});

// the head's stuck state settled, plus two frames for any scroll a change sets off
const settled = async (page, stuck) => {
  await page.waitForFunction((stuck) => document.getElementById("pvHead").classList.contains("stuck") === stuck, stuck, { timeout: 15000 });
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Providers list's head stays at the top with Add provider", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const width of WIDTHS) {
        await t.test(`${lang} ${width}px`, async () => {
          const context = await browser.newContext({ viewport: { width, height: 700 } });
          const page = await context.newPage();
          page.setDefaultTimeout(15000); // room for the boot on a loaded machine (#9917)
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator("#providers > .row.provider").nth(39).waitFor({ state: "attached" });
          await page.locator("#pvHead").waitFor();

          // at the top: in its place, not stuck, the first row under it
          await settled(page, false);
          let w = await where(page);
          assert.equal(w.sticky, "sticky", "the head is held as the list scrolls");
          assert(w.firstRow.top >= w.head.bottom, "first row under the head, not behind it: " + JSON.stringify([w.head, w.firstRow]));
          assert(w.add && w.find, "Add provider and the search clear at the top");
          if (width <= 600) assert(w.head.height > 40, "narrow: the head's two rows: " + w.head.height);

          // scrolled down: held at the view's top, frosted, its tools clear to press
          await scrollDown(page, 600);
          await settled(page, true);
          w = await where(page);
          assert(w.scroll > 300, "scrolled down: " + w.scroll);
          assert(Math.abs(w.head.top - w.view.top) <= 4, "head held at the view's top: " + JSON.stringify([w.head, w.view]));
          assert(w.add, "Add provider clear to press while scrolled");
          assert(w.find, "the search clear to press while scrolled");
          assert(w.select, "Select clear to press while scrolled");
          assert(w.mask, "Hide accounts clear to press while scrolled");

          // a click in the held head moves nothing
          const before = w.scroll;
          await page.locator("#pvQ").click();
          await page.waitForFunction(() => document.activeElement === document.getElementById("pvQ"));
          await settled(page, true);
          assert.equal((await where(page)).scroll, before, "nothing scrolled on a click in the search");

          // Add provider from there opens the add sheet; Back to added returns to the same place
          await openAdd(page);
          await page.waitForFunction(() => !document.getElementById("addSheet").hidden && document.getElementById("pvHead").hidden);
          await page.locator("#addSheet .tile").first().waitFor();
          await page.locator("#pvBack").click();
          await page.waitForFunction(() => document.getElementById("addSheet").hidden && !document.getElementById("pvHead").hidden);
          await settled(page, true);
          w = await where(page);
          assert(Math.abs(w.scroll - before) <= 2, `back at the list's place: ${w.scroll} vs ${before}`);
          assert(w.add, "Add provider still held and clear after coming back");

          // Select: its bar holds under the head, never behind it
          await page.locator("#pvSelect").click();
          await page.locator("#pvSel .pv-done").waitFor();
          await scrollDown(page, w.scroll + 300);
          await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
          w = await where(page);
          assert(w.sel && w.sel.top >= w.head.bottom, "Select bar under the head: " + JSON.stringify([w.head, w.sel]));
          assert(w.sel.top - w.view.top < w.head.height + 30, "Select bar held near the top: " + JSON.stringify([w.view, w.head, w.sel]));
          assert(w.selDone, "Select's Done clear to press");
          await page.locator("#pvSel .pv-done").click();
          await page.waitForFunction(() => document.getElementById("pvSel").hidden);

          // back at the top: .stuck clears
          for (let i = 0; i < 40 && (await page.evaluate(() => document.getElementById("view-providers").scrollTop)) > 0; i++) if (!(await wheel(page, -400))) break;
          await settled(page, false);
          w = await where(page);
          assert.equal(w.scroll, 0, "back at the top");
          assert(w.firstRow.top >= w.head.bottom, "first row under the head again");
          assert.deepEqual(errors, []);
          await context.close();
        });
      }
    }
  });
}
