// Run with Node's test runner and Playwright on the module path; see README.md.
// Discover ends at its last card (WaiooT on X: under Agents, past the last
// card, a view's height of nothing stood between it and the "Have one in
// mind?" bar). Scrolled to the end, the install bar is as far below the
// last card as it is under All, however the kind came: its tab with the
// glide landed, its tab with the reader wheeling during the glide, the
// Agents page's More in Plugins (asked while fresh, or after the click is
// stale), and a short kind. A long kind leaves nothing below the footer; a
// search for a few ends at its cards. Every language, wide and narrow, both
// engines; the API is faked. MAGPIE_ASSETS selects older assets to see it
// fail; BROWSER, LANGS and WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
// a long All, 34 agents (the last row a card or two at every width) and
// one tool
const subs = Array.from({ length: 40 }, (_, i) => "Sub" + i);
const agents = Array.from({ length: 34 }, (_, i) => "Agent" + i);
const listings = [
  ...subs.map((n) => ({ package: "@x/" + n.toLowerCase(), name: n, providers: [n.toLowerCase()], community: true, summary: { en: n + ", a summary long enough to take two lines of a card at its narrowest width." } })),
  ...agents.map((n) => ({ package: "@x/" + n.toLowerCase(), name: n, kind: "agent", community: true, summary: { en: n + " agent plugin for magpie: pick a model for it on the Agents page." } })),
  { package: "@x/omega-tools", name: "Omega", kind: "tools", community: true, summary: { en: "Omega." } },
];
const npm = Object.fromEntries(listings.map((l, i) => [l.package, { version: "0.1.0", weekly: 10000 - i }]));
const state = { bun: true, bunVersion: "1.3.0", plugins: [] };

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json(state);
    if (url.pathname === "/api/plugins/listings") return json({ listings });
    if (url.pathname === "/api/plugins/market") return json({ listings, state });
    if (url.pathname === "/api/plugins/counts") return json({ plugins: {}, liked: [] });
    if (url.pathname === "/api/plugins/npm") {
      const out = {};
      for (const n of (url.searchParams.get("names") || "").split(",")) if (npm[n]) out[n] = npm[n];
      return json({ npm: url.searchParams.get("names") ? out : npm });
    }
    if (url.pathname === "/api/plugins/github") return json({ repos: [], topic: "magpie-plugin" });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.hostname !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1655, 1180, 420];
const hows = ["tab", "tab, wheeled", "more in plugins", "more in plugins, stale", "short", "search"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Discover ends at its last card, the install bar under it", { timeout: 1500000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of widths) {
      await t.test(`${lang} ${width}`, async (t) => {
        const ctx = await browser.newContext({ viewport: { width, height: 980 } });
        t.after(() => ctx.close());
        for (const how of hows) {
          await t.test(how, async () => {
            const page = await ctx.newPage();
            page.setDefaultTimeout(8000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", server(lang));
            await page.goto("http://magpie.test/?view=plugins");
            const view = page.locator("#view-plugins");
            await view.locator(".pm-kinds .opt[data-seg=ag]").waitFor();
            await view.locator(".pm-sec[data-kind] .pm-card").first().waitFor();
            await view.locator(".pm-manual").waitFor();
            await page.waitForTimeout(200);
            await view.hover();
            const frames = (n) => page.evaluate((n) => new Promise((r) => { const f = () => (--n ? requestAnimationFrame(f) : r()); requestAnimationFrame(f); }), n);
            // wheeled down as a reader does, to where the page ends
            const toEnd = async () => {
              for (let i = 0; i < 200; i++) {
                const [top, max] = await view.evaluate((v) => [v.scrollTop, v.scrollHeight - v.clientHeight]);
                if (top >= max - 1) {
                  await frames(3);
                  const [t2, m2] = await view.evaluate((v) => [v.scrollTop, v.scrollHeight - v.clientHeight]);
                  if (t2 >= m2 - 1) break;
                  continue;
                }
                await page.mouse.wheel(0, Math.min(400, max - top + 50));
                for (let k = 0; k < 40 && (await view.evaluate((v) => v.scrollTop)) === top; k++) await page.waitForTimeout(15);
              }
              await frames(3);
            };
            // at the end: the last card's bottom to the install bar's top,
            // and what is left below the footer
            const measure = () => view.evaluate((v) => {
              const cards = [...v.querySelectorAll(".pm-body > .pm-sec .pm-card")];
              const last = cards.reduce((a, c) => (c.getBoundingClientRect().bottom > (a?.getBoundingClientRect().bottom ?? -1e9) ? c : a), null);
              const bar = v.querySelector(".pm-manual"), foot = v.querySelector(".pm-foot");
              const vr = v.getBoundingClientRect(), pad = parseFloat(getComputedStyle(v).paddingBottom) || 0;
              const lastOf = [...v.querySelectorAll(".pm-body > *")].filter((e) => e.getClientRects().length && !e.classList.contains("pm-room")).pop();
              return {
                gap: bar ? bar.getBoundingClientRect().top - last.getBoundingClientRect().bottom : null,
                // the view's foot past the body's last thing drawn (the
                // footer; the search's last section), when the page is
                // taller than the view
                below: v.scrollHeight > v.clientHeight ? vr.bottom - (foot && bar ? foot : lastOf).getBoundingClientRect().bottom - pad : 0,
                cardBottom: vr.bottom - last.getBoundingClientRect().bottom,
                name: cards[cards.length - 1].dataset.pkg,
                max: v.scrollHeight - v.clientHeight, top: v.scrollTop, vh: v.clientHeight,
              };
            });
            // All, at its end: the gap every Discover has
            await toEnd();
            const all = await measure();
            assert.ok(all.gap > 0 && all.gap < 60 && all.below < 60, `All ends with ${all.gap}px over the bar and ${all.below}px below`);
            await view.evaluate((v) => { v.scrollTop = 0; });
            await frames(3);
            // a tab pressed where it is, as a reader does (Playwright's own
            // click scrolls it into view first)
            const press = async (sel) => {
              const b = await view.locator(sel).first().evaluate((e) => {
                e.closest(".pm-kinds")?.scrollTo({ left: Math.max(0, e.offsetLeft - 8) });
                const r = e.getBoundingClientRect();
                return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
              });
              await page.mouse.click(b.x, b.y);
            };
            const landed = () => page.waitForFunction(() => !window.pmGlide?.busy);
            let long = true, kind = "ag";
            if (how === "tab") {
              await press(".pm-kinds .opt[data-seg=ag]");
              await landed();
            } else if (how === "tab, wheeled") {
              // the reader wheels on during the glide, and takes over
              await press(".pm-kinds .opt[data-seg=ag]");
              await page.mouse.wheel(0, 120);
              await landed();
            } else if (how === "more in plugins") {
              // the Agents page's More in Plugins: a click the reader made
              await page.evaluate(() => document.addEventListener("click", (e) => window.pluginAgentsTo(e), { once: true, capture: true }));
              const vr = await view.boundingBox();
              await page.mouse.click(vr.x + 4, vr.y + vr.height - 4);
              await view.locator(".pm-kinds .opt.on[data-seg=ag]").waitFor();
              await frames(4);
            } else if (how === "more in plugins, stale") {
              // ...or one too old to scroll for (the listings were slow)
              await page.evaluate(() => window.pluginAgentsTo(null));
              await view.locator(".pm-kinds .opt.on[data-seg=ag]").waitFor();
              await frames(4);
            } else if (how === "short") {
              long = false; kind = "tl";
              await press(".pm-kinds .opt[data-seg=tl]");
              await landed();
            } else {
              kind = "";
              await view.locator(".pm-find input").fill("agent3");
              await view.locator('.pm-card[data-pkg="@x/agent33"]').waitFor();
              await frames(3);
            }
            await toEnd();
            const end = await measure();
            const what = `${how}: ${JSON.stringify(end)} (All's gap ${all.gap}px)`;
            if (kind) {
              assert.equal(await view.locator(`.pm-kinds .opt.on`).getAttribute("data-seg"), kind);
              assert.equal(end.name, kind === "ag" ? "@x/agent33" : "@x/omega-tools", "the kind's last card is the last: " + what);
              // the install bar as far under the last card as under All
              assert.ok(Math.abs(end.gap - all.gap) <= 2, "the install bar right under the last card, " + what);
            }
            // a long list: nothing past the footer (a search: its cards)
            if (long) assert.ok(end.below <= all.below + 2, `nothing below the end (All: ${all.below}px), ` + what);
            assert.ok(end.cardBottom < end.vh, "the last card in sight at the end, " + what);
            assert.deepEqual(errors, []);
            await page.close();
          });
        }
      });
    }
  });
}
