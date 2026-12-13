// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (with a video): the last of the reader's own groups, with
// the groups magpie found under it, opened upward and off the top of the
// page when it was scrolled to the top; and a group taller than the page
// showed its Cancel and Save about a second late, fading in below the fold.
// Opening, the group's editor stays where its row was and grows down (the
// click holds it, the routing client's heldOpens), and an editor taller than the page has
// its bar at the page's foot, in full, from its first frames (client.js
// slotMorph). Cancel folds it back to its row in the same place. The found
// groups folded and open, both engines, two languages, wide and narrow.
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const pv = ["relay", "moon", "sun", "star", "sky"];
const models = pv.flatMap((p) => Array.from({ length: 8 }, (_, i) => ({ id: `${p}/m${i}`, name: `m${i}`, provider: p, providerName: p[0].toUpperCase() + p.slice(1), icon: "generic" })));
const grp = (id, name, ms, auto) => ({ id, name, routing: "order", ready: true, auto: !!auto, members: ms.map((m) => m.id),
  memberInfo: ms.map((m) => ({ id: m.id, provider: m.provider, name: m.providerName, model: m.name, ready: true })) });
// two short groups of the reader's, then Gamma, 40 members, the last of
// them; six groups magpie found under it
const groups = { models, pools: [], groups: [
  grp("a", "Alpha", models.slice(0, 3)), grp("b", "Beta", models.slice(3, 6)), grp("c", "Gamma", models),
  ...[0, 1, 2, 3, 4, 5].map((i) => grp("auto-m" + i, "m" + i, models.filter((m) => m.name === "m" + i), true)),
] };
const prov = (id) => ({ id, name: id, icon: "generic", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [], agents: [], fallback: [], headers: {}, routing: "", key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "" });

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url()), json = (x) => route.fulfill({ json: x });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/groups") return json(groups);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.has("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: {}, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/providers") return json({ providers: pv.map(prov), presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

// each frame: Gamma's top in the page, its height, and its bar's bottom and
// opacity; the page's own height
const record = () => {
  const v = document.querySelector("#view-groups"), rec = window.__rec = [];
  const tick = () => {
    if (window.__rec !== rec) return;
    const vb = v.getBoundingClientRect(), s = document.querySelector('.rt-gedit[data-gslot="c"]') || document.querySelector('.rt-group[data-id="c"]');
    const bar = s && s.querySelector(":scope > .bar");
    let o = 1;
    for (let n = bar; n && n !== v; n = n.parentElement) o *= +getComputedStyle(n).opacity;
    rec.push({ at: performance.now(), top: s ? s.getBoundingClientRect().top - vb.top : null, h: s ? s.getBoundingClientRect().height : 0,
      bar: bar ? bar.getBoundingClientRect().bottom - vb.top : null, o: bar ? o : null, vh: v.clientHeight });
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
};
const stop = (page) => page.evaluate(() => { const r = window.__rec; window.__rec = null; return r; });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const found of [false, true]) {
    for (const [lang, width] of [["en", 1000], ["zh", 1000], ["zh", 560]]) {
      test(`${engine} ${lang} ${width}px, found groups ${found ? "open" : "folded"}: the last group opens down, its bar in sight`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        const context = await browser.newContext({ viewport: { width, height: 700 } });
        await context.addInitScript((f) => localStorage.setItem("magpie.routingFoundOpen", f ? "1" : "0"), found);
        const page = await context.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=groups");
        const row = page.locator('.rt-group[data-id="c"]');
        await row.waitFor();
        await page.waitForTimeout(600); // the page's own first moves done
        // scrolled to the top, as in chen's video
        await page.evaluate(() => { document.querySelector("#view-groups").scrollTop = 0; });
        await page.waitForTimeout(200);
        const was = await row.evaluate((r) => r.getBoundingClientRect().top - document.querySelector("#view-groups").getBoundingClientRect().top);
        await page.evaluate(record);
        await row.locator(".mn").first().click();
        await page.locator('.rt-gedit[data-gslot="c"]').waitFor();
        await page.waitForTimeout(900); // the open, 570ms, and some
        let rec = await stop(page);
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `opens-down-${engine}-${lang}-${width}-${found ? "found" : "folded"}.png`) });
        const opening = rec.filter((r) => r.bar != null);
        assert.ok(opening.length > 5, "the editor never showed");
        // it grew down from where its row was, every frame
        const off = opening.filter((r) => Math.abs(r.top - was) > 2).map((r) => Math.round(r.top));
        assert.deepEqual(off, [], `Gamma's top left ${Math.round(was)}px while opening`);
        const end = opening[opening.length - 1];
        assert.ok(end.h > end.vh, "the editor is not taller than the page");
        // taller than the page: its bar at the page's foot, whole, from the
        // first frames (two frames' leeway for the editor to be laid out)
        const late = opening.slice(2).filter((r) => r.bar > r.vh + 1 || r.o < .99).map((r) => `${Math.round(r.bar)}/${r.vh} ${r.o.toFixed(2)}`);
        assert.deepEqual(late, [], "the bar was below the fold or faded while opening");

        // Cancel: back to its row, in the same place
        await page.evaluate(record);
        await page.locator('.rt-gedit[data-gslot="c"] > .bar').getByRole("button", { name: await page.evaluate(() => t("Cancel")), exact: true }).click();
        await page.locator('.rt-gedit[data-gslot="c"]').waitFor({ state: "detached" });
        await page.waitForTimeout(600);
        rec = await stop(page);
        const back = await row.evaluate((r) => r.getBoundingClientRect().top - document.querySelector("#view-groups").getBoundingClientRect().top);
        assert.ok(Math.abs(back - was) <= 2, `Gamma's row came back at ${Math.round(back)}px, not ${Math.round(was)}px`);
        const moved = rec.filter((r) => r.top != null && Math.abs(r.top - was) > 2).map((r) => Math.round(r.top));
        assert.deepEqual(moved, [], "Gamma moved while folding");
        assert.deepEqual(errors, []);
      });
    }
  }
}
