// Run with Node's test runner and Playwright on the module path; see README.md.
// Plugins › Discover's strip of kinds (All / Subscriptions / Middleware …,
// with Origin and Sort beside it) is held at the top of the view while the
// cards scroll under it (the owner, 12-20: 向上滚动的时候，这一排筛选块是不是
// 应该能吸附在顶端), and Installed's the same. Held, it is on a band from the
// view's top to under it, across the view's padding, that no card shows
// through and that a press doesn't pass; not held (the page at its top) the
// band isn't drawn and nothing above the strip is covered. The band never
// makes the view scroll sideways; a kind picked mid-way still lands the
// strip where it is held; a card reached with Shift+Tab stops under it, not
// behind it. Every language, both engines, at 390, 560, 980 and 1280 wide,
// with the sidebar and with the tabs across the top; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const subs = Array.from({ length: 30 }, (_, i) => ({
  package: "@magpie-community/opencode-p" + i + "-auth", name: "Plan " + i, community: true, providers: ["p" + i],
  summary: { en: "Signs in to plan " + i + " and serves its models" }, npm: { version: "0.1." + i },
}));
const mws = Array.from({ length: 12 }, (_, i) => ({
  package: "@magpie-community/opencode-mw" + i, name: "Middle " + i, community: true, kind: "middleware",
  summary: { en: "Changes each request a little, number " + i }, npm: { version: "0.2." + i },
}));
const listings = [...subs, ...mws];
const installed = [
  ...subs.map((l, i) => ({ spec: l.package, providers: ["p" + i], version: l.npm.version, moved: [] })),
  ...mws.map((l) => ({ spec: l.package, providers: [], version: l.npm.version, moved: [], isMiddleware: true, middlewareOnly: true })),
];

function server(lang, tab) {
  const state = { bun: true, bunVersion: "1.3.0", plugins: tab === "installed" ? installed : [], picker: true };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins") return json(state);
    if (url.pathname === "/api/plugins/listings") return json({ listings });
    if (url.pathname === "/api/plugins/market") return json({ listings, state });
    if (url.pathname === "/api/plugins/github") return json({ repos: [], topic: "magpie-plugin" });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const ALL = { en: "All", zh: "全部", "zh-TW": "全部", ja: "すべて", de: "Alle" };
// [width, height, the nav: side or top]
const SIZES = [[390, 780, "top"], [560, 800, "top"], [980, 820, "top"], [980, 820, "side"], [1280, 800, "side"], [1280, 800, "top"]];

const shot = async (page, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
};

// where the strip is against the view and where it is held, whether its
// band is drawn, and what a press lands on just above and below it, at
// both of the view's sides and in the middle: the strip's band, never a card
function where() {
  const view = document.querySelector("#view-plugins");
  const bar = view.querySelector(".pm-bar");
  const v = view.getBoundingClientRect(), b = bar.getBoundingClientRect();
  const band = getComputedStyle(bar, "::before");
  const at = (x, y) => {
    const e = document.elementFromPoint(x, y);
    return e ? (bar.contains(e) ? "band" : e.closest(".pm-card, .pm-row, .row") ? "card" : "other " + (e.id || e.className || e.tagName)) : "none";
  };
  // in the view's padding at both sides (the sidebar's resize edge takes
  // the view's first 4px), and the middle
  const xs = [v.left + 6, v.left + view.clientWidth / 2, v.left + view.clientWidth - 2];
  const top = b.top - v.top - view.clientTop;
  return {
    // a held box is held under its view's top padding
    top, held: parseFloat(getComputedStyle(bar).top) + parseFloat(getComputedStyle(view).paddingTop), stuck: bar.classList.contains("stuck"),
    opacity: +band.opacity, scrollTop: view.scrollTop, room: view.scrollHeight - view.clientHeight,
    sideways: view.scrollWidth - view.clientWidth,
    above: top > 4 ? xs.map((x) => at(x, b.top - 3)) : [],
    below: xs.map((x) => at(x, b.bottom + 4)),
    over: xs.map((x) => at(x, v.top + 1)),
    all: bar.querySelector(".pm-kinds .opt")?.textContent || "",
  };
}

// the reader's wheel takes the view to a share of its scroll (magpie puts
// back a scroll no reader asked for), and waits for it to stop there
async function scrollTo(page, f) {
  const v = page.locator("#view-plugins");
  const b = await v.boundingBox();
  await page.mouse.move(b.x + b.width / 2, b.y + Math.min(b.height * 0.7, 400));
  const near = ([top, max]) => f >= 1 ? top >= max - 1 : f <= 0 ? top <= 0 : Math.abs(top - max * f) <= 40;
  const read = () => v.evaluate((e) => [e.scrollTop, e.scrollHeight - e.clientHeight]);
  for (let i = 0; i < 100; i++) {
    let at = await read();
    if (near(at)) {
      await page.waitForTimeout(250);
      at = await read();
      if (near(at)) return at;
    }
    await page.mouse.wheel(0, Math.max(-600, Math.min(600, Math.round(at[1] * f) - at[0] + (f >= 1 ? 50 : f <= 0 ? -50 : 0))));
    await page.waitForTimeout(60);
  }
  return read();
}

async function open(browser, lang, tab, [w, h, nav]) {
  const ctx = await browser.newContext({ viewport: { width: w, height: h } });
  await ctx.addInitScript(([nav, tab]) => { try { localStorage.setItem("magpie.navLayout", nav); localStorage.setItem("magpie.pluginTab", tab); } catch {} }, [nav, tab]);
  const page = await ctx.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, tab));
  await page.goto("http://magpie.test/?view=plugins");
  await page.locator("#view-plugins.pm-hold .pm-bar .pm-kinds").waitFor();
  assert.equal(await page.evaluate(() => document.body.classList.contains("side-nav")), nav === "side", "the nav asked for");
  return { ctx, page, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Plugins' strip of kinds is held at the top as the cards scroll", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(ALL)) {
      for (const size of SIZES) {
        const name = `${lang} ${size[0]}x${size[1]} ${size[2]}`;
        await t.test("Discover " + name, async () => {
          const { ctx, page, errors } = await open(browser, lang, "discover", size);
          try {
            const view = page.locator("#view-plugins");
            await page.waitForFunction(() => document.querySelectorAll("#view-plugins .pm-card").length >= 6);
            // at the top: where it sits in the page, no band over what is above it
            let p = await page.evaluate(where);
            assert.equal(p.all.startsWith(ALL[lang]), true, `${name}: the strip in the reader's language (${p.all})`);
            assert.equal(p.scrollTop, 0);
            assert.equal(p.stuck, false, `${name}: not held at the top`);
            assert.equal(p.opacity, 0, `${name}: no band at the top`);
            assert.ok(p.top >= p.held - 0.5, `${name}: in its place at the top (${JSON.stringify(p)})`);

            // a kind shown whole: many cards, scrolled half-way
            await view.locator(".pm-bar .pm-kinds .opt").nth(1).click();
            await page.waitForFunction((n) => document.querySelectorAll("#view-plugins .pm-card").length >= n && !window.pmGlide?.busy, subs.length);
            for (const to of [0.5, 1]) {
              const [top, max] = await scrollTo(page, to);
              assert.ok(max > 300, `${name}: the cards run well past the view (${max})`);
              assert.ok(to < 1 ? Math.abs(top - max * to) <= 40 : top >= max - 1, `${name}: scrolled to ${to} (${top} of ${max})`);
              await page.waitForTimeout(250); // the band's fade
              p = await page.evaluate(where);
              assert.ok(Math.abs(p.top - p.held) <= 0.5, `${name} at ${to}: held at the top (${JSON.stringify(p)})`);
              assert.ok(p.held < 140, `${name}: held near the top (${p.held})`);
              assert.equal(p.stuck, true, `${name} at ${to}: held`);
              assert.equal(p.opacity, 1, `${name} at ${to}: on its band`);
              assert.deepEqual(p.above, p.above.map(() => "band"), `${name} at ${to}: no card shows above the strip (${JSON.stringify(p)})`);
              assert.deepEqual(p.below, ["band", "band", "band"], `${name} at ${to}: no card shows just under the strip (${JSON.stringify(p)})`);
              assert.ok(!p.over.includes("card"), `${name} at ${to}: no card shows at the view's top edge (${JSON.stringify(p)})`);
              assert.ok(p.sideways <= 0, `${name}: the band doesn't scroll the view sideways (${p.sideways})`);
              await shot(page, `plugin-bar-held-${engine}-${lang}-${size.join("-")}-${to}`);
            }

            // its controls still answer while held: All, from the end of
            // the list, and a kind again lands the strip where it is held
            await scrollTo(page, 0.6);
            await view.locator(".pm-bar .pm-kinds .opt").nth(0).click();
            await page.waitForFunction(() => document.querySelector("#view-plugins .pm-kinds .opt.on")?.dataset.seg === "" && !window.pmGlide?.busy);
            await scrollTo(page, 0.5);
            await view.locator(".pm-bar .pm-kinds .opt").nth(2).click();
            await page.waitForFunction(() => document.querySelector("#view-plugins .pm-kinds .opt.on")?.dataset.seg === "mw" && !window.pmGlide?.busy);
            await page.waitForTimeout(150);
            p = await page.evaluate(where);
            assert.ok(Math.abs(p.top - p.held) <= 2, `${name}: a kind picked mid-way lands the strip where it is held (${JSON.stringify(p)})`);
            const first = await page.evaluate(() => {
              const v = document.querySelector("#view-plugins"), bar = v.querySelector(".pm-bar");
              return v.querySelector(".pm-sec[data-kind] .pm-sechead").getBoundingClientRect().top - bar.getBoundingClientRect().bottom;
            });
            assert.ok(first >= 0, `${name}: the kind's head shows under the strip (${first})`);

            // the Sort menu opens from the held strip, over the cards
            await view.locator(".pm-bar .pm-kinds .opt").nth(1).click();
            await page.waitForFunction(() => !window.pmGlide?.busy && document.querySelectorAll("#view-plugins .pm-card").length >= 30);
            await scrollTo(page, 0.5);
            await view.locator(".pm-bar .pm-pop").last().click();
            const menu = page.locator(".proto-menu.pm-sortmenu");
            await menu.waitFor();
            const onTop = await menu.evaluate((m) => {
              const r = m.getBoundingClientRect();
              const e = document.elementFromPoint(r.left + r.width / 2, r.top + Math.min(20, r.height / 2));
              return !!e && m.contains(e);
            });
            assert.equal(onTop, true, `${name}: the Sort menu is over the cards`);
            await page.keyboard.press("Escape");
            await menu.waitFor({ state: "detached" }).catch(() => {});

            // a card reached with Shift+Tab, going up, stops under the strip
            await scrollTo(page, 0.5);
            await page.evaluate(() => {
              const v = document.querySelector("#view-plugins"), bottom = v.getBoundingClientRect().top + v.clientHeight;
              const cards = [...v.querySelectorAll(".pm-card")];
              cards.filter((c) => c.getBoundingClientRect().bottom < bottom - 10).pop().focus();
            });
            for (let k = 0; k < 14; k++) {
              await page.keyboard.press("Shift+Tab");
              await page.waitForTimeout(40);
              const f = await page.evaluate(() => {
                const a = document.activeElement, v = document.querySelector("#view-plugins");
                const card = a.closest(".pm-card");
                if (!card) return null;
                return { top: a.getBoundingClientRect().top, bar: v.querySelector(".pm-bar").getBoundingClientRect().bottom };
              });
              if (f) assert.ok(f.top >= f.bar - 0.5, `${name}: the focused card is under the strip, not behind it (${JSON.stringify(f)})`);
            }
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }

    // Installed's strip, over a long list
    for (const size of [SIZES[1], SIZES[4]]) {
      const name = `Installed ${size.join(" ")}`;
      await t.test(name, async () => {
        const { ctx, page, errors } = await open(browser, "en", "installed", size);
        try {
          await page.waitForFunction((n) => document.querySelectorAll("#view-plugins .pm-list > *").length >= n, installed.length);
          let p = await page.evaluate(where);
          assert.equal(p.stuck, false);
          const [top, max] = await scrollTo(page, 0.5);
          assert.ok(max > 300 && Math.abs(top - max / 2) <= 40, `${name}: scrolled half-way (${top} of ${max})`);
          await page.waitForTimeout(250);
          p = await page.evaluate(where);
          assert.ok(Math.abs(p.top - p.held) <= 0.5 && p.stuck && p.opacity === 1, `${name}: held on its band (${JSON.stringify(p)})`);
          assert.deepEqual(p.below, ["band", "band", "band"], `${name}: no row shows just under the strip (${JSON.stringify(p)})`);
          assert.ok(p.sideways <= 0, `${name}: no sideways scroll (${p.sideways})`);
          await shot(page, `plugin-bar-held-${engine}-installed-${size.join("-")}`);
          // a kind picked there narrows the list, the strip still in sight
          await page.locator("#view-plugins .pm-bar .pm-kinds .opt").nth(2).click();
          await page.waitForFunction(() => document.querySelector("#view-plugins .pm-bar .pm-kinds .opt.on")?.dataset.seg === "mw");
          assert.equal(await page.locator("#view-plugins .pm-list > *").count(), mws.length);
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
