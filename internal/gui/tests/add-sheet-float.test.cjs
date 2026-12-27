// Run with Node's test runner and Playwright on the module path; see README.md.
// The add sheet's head (Back to added, the single search, Custom provider and
// Import…) stays pinned at the top of #view-providers on every width (wide and
// narrow) while browsing the catalog so Back to added and search never scroll
// away. Scrolling down turns on .stuck (its frosted backdrop), typing filters
// the catalog in place without moving the scroll, scrolling back up clears
// .stuck while keeping focus and words, and clicking Back to added while
// scrolled down closes the sheet. Only one search box is ever visible on the
// Providers page. Every language, both engines, wide and narrow; no backend.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const preset = (id, name, kind) => ({ id, name, icon: "openai", kind, chat: `https://api.${id}.example.com/v1`, added: false });
// enough rows that the sheet runs far past the window
const presets = [
  ...Array.from({ length: 90 }, (_, i) => preset("vendor-" + i, "Vendor " + i, "vendor")),
  ...Array.from({ length: 30 }, (_, i) => preset("relay-" + i, "Relay " + i, "relay")),
];
const providers = [{ id: "openai", name: "OpenAI", icon: "openai", preset: "", models: [], agents: [], key: { set: true, masked: "sk-…ab12" } }];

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
  await page.mouse.move(v.x + v.width / 2, v.y + v.height / 2);
  await page.mouse.wheel(0, dy);
  return page.waitForFunction((was) => document.getElementById("view-providers").scrollTop !== was, was, { timeout: 5000 }).then(() => true, () => false);
}

const where = (page) => page.evaluate(() => {
  const r = (e) => e.getBoundingClientRect();
  const head = document.querySelector("#addSheet > .row-head"), find = document.querySelector("#addSheet .find");
  const back = document.querySelector("#pvBack"), view = document.getElementById("view-providers");
  const f = find && r(find), hit = f && document.elementFromPoint(f.left + f.width / 2, f.top + f.height / 2);
  const b = back && r(back), bHit = b && document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2);
  return {
    stuck: !!head?.classList.contains("stuck"),
    visibleSearches: [...document.querySelectorAll("#view-providers input[type=search], #view-providers .find")].filter((e) => e.getClientRects().length).length,
    find: f, back: b, head: head && r(head), view: r(view),
    clear: !!hit && (hit === find || find.contains(hit)),
    backClear: !!bHit && (bHit === back || back.contains(bHit)),
    scroll: view.scrollTop,
    focused: document.activeElement === find,
    value: find?.value,
  };
});

// the head's stuck state settled, plus two frames for any scroll a change sets off
const settled = async (page, stuck) => {
  await page.waitForFunction((stuck) => !!document.querySelector("#addSheet > .row-head.stuck") === stuck, stuck, { timeout: 15000 });
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
};

const shown = (page) => page.locator("#addSheet .tile .n").evaluateAll((ns) => ns.filter((n) => n.getClientRects().length).map((n) => n.textContent));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the add sheet's head stays pinned with Back to added and one search", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} ${width}px`, async () => {
          const context = await browser.newContext({ viewport: { width, height: 700 } });
          const page = await context.newPage();
          page.setDefaultTimeout(15000); // room for the boot on a loaded machine (#9917)
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang));
          await page.goto("http://magpie.test/?view=providers");
          await openAdd(page);
          const sheet = page.locator("#addSheet");
          await sheet.locator(".tile").first().waitFor();
          await sheet.evaluate((el) => Promise.all(el.getAnimations({ subtree: true }).map((a) => a.finished.catch(() => {}))));

          // at top: not stuck yet, Back to added + single search in the sheet's head
          await settled(page, false);
          let w = await where(page);
          assert.equal(w.stuck, false, "not stuck at scrollTop 0");
          assert.equal(w.visibleSearches, 1, "one search box on the page");
          assert(w.find.top >= w.head.top - 1 && w.find.bottom <= w.head.bottom + 1, "search in the sheet's head");
          assert(w.back && w.back.top >= w.head.top - 1 && w.back.bottom <= w.head.bottom + 1, "Back to added in the sheet's head");

          // scroll down far into the catalog: head stays pinned at the view's top with .stuck
          for (let i = 0; i < 8 && (await page.evaluate(() => { const v = document.getElementById("view-providers"); return v.scrollTop < 360 && v.scrollTop < v.scrollHeight - v.clientHeight - 2; })); i++) if (!(await wheel(page, 180))) break;
          await settled(page, true);
          w = await where(page);
          assert(w.scroll > 200, "scrolled down: " + w.scroll);
          assert.equal(w.stuck, true, "head marks .stuck once scrolled");
          assert.equal(w.visibleSearches, 1, "still one search box while scrolled");
          assert(Math.abs(w.head.top - w.view.top) <= 4, "head pinned at view top: " + JSON.stringify([w.head, w.view]));
          assert(w.clear, "search box is clear to press");
          assert(w.backClear, "Back to added is clear to press while scrolled");

          // clicking the search moves nothing, and typing filters the catalog in place
          const before = w.scroll;
          await sheet.locator(".find").click();
          await page.waitForFunction(() => document.activeElement === document.querySelector("#addSheet .find"), null, { timeout: 15000 });
          await settled(page, true);
          w = await where(page);
          assert.equal(w.scroll, before, "nothing scrolled on search click");
          assert(w.focused, "search keeps focus");
          await page.keyboard.type("Relay 2");
          await page.waitForFunction(() => {
            const ns = [...document.querySelectorAll("#addSheet .tile .n")].filter((n) => n.getClientRects().length);
            return ns.length > 0 && ns.every((n) => n.textContent.includes("Relay 2"));
          }, null, { timeout: 15000 }).catch(() => {});
          const names = await shown(page);
          assert(names.length > 0 && names.every((n) => n.includes("Relay 2")), "filtered: " + names.join(", "));
          w = await where(page);
          assert.equal(w.visibleSearches, 1, "still one search after filtering");
          assert(w.focused && w.value === "Relay 2", "focus and query kept");

          // scroll back to top: .stuck clears, focus and words kept
          for (let i = 0; i < 80 && (await page.evaluate(() => document.getElementById("view-providers").scrollTop)) > 0; i++) {
            if (!(await wheel(page, -200))) break;
          }
          await settled(page, false);
          w = await where(page);
          assert.equal(w.stuck, false, ".stuck clears back at top");
          assert(w.focused && w.value === "Relay 2", "focus and query kept scrolling back");

          // down again with the full catalog back: Back to added closes the sheet from the pinned head
          await sheet.locator(".find").fill("");
          await page.waitForFunction(() => document.querySelectorAll("#addSheet .tile").length >= 60, null, { timeout: 15000 });
          for (let i = 0; i < 8 && (await page.evaluate(() => { const v = document.getElementById("view-providers"); return v.scrollTop < 360 && v.scrollTop < v.scrollHeight - v.clientHeight - 2; })); i++) if (!(await wheel(page, 180))) break;
          await settled(page, true);
          await page.locator("#addSheet [data-back]").click({ timeout: 15000 });
          await page.waitForFunction(() => document.getElementById("addSheet").hidden, null, { timeout: 15000 });
          assert.deepEqual(errors, []);
          await context.close();
        });
      }
    }
  });
}
