// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (2026-12-23): the Gateway page's model list lit its first
// row after a refresh though no model had been clicked, and over a
// background image the lit row was a block of the accent. With none picked
// (or the pick not served now) the snippets show the first model and no row
// is lit; a click lights its row, kept across a reload. Over a wallpaper the
// lit row is frosted glass, under Increase contrast and with no wallpaper
// the accent's soft colour. Both themes, Chromium and WebKit.
// MAGPIE_ASSETS and WALL_FIXTURE point at older ones to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const WALL = require(process.env.WALL_FIXTURE ? path.resolve(process.env.WALL_FIXTURE) : "./fixtures/look-wallpaper.json");
const PIC = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#3a6bc9"/><circle cx="32" cy="32" r="22" fill="#e879b9"/></svg>`;
const providers = {
  providers: [
    { id: "relay", name: "Relay", icon: "generic", agents: [], models: ["m1", "m2", "m3"].map((id) => ({ id, name: id, on: true, efforts: [], context: 128000 })) },
    { id: "cf", name: "Workers AI", icon: "generic", agents: [], decide: "https://api.cloudflare.com/client/v4/accounts/a/ai/run", models: [
      { id: "@cf/typesafe/jev", name: "Jev", on: true },
      { id: "@cf/cloudflare/clef", name: "Clef", on: true },
    ] },
  ],
  gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", models: 6, calls: [],
    groups: [{ id: "group/pool", name: "Pool", icons: ["generic"], providers: ["Relay"], members: ["relay/m2", "relay/m3"] }] },
};

function serve({ theme, css }) {
  const settings = { lang: "en", theme, wallpaper: css ? 1 : 0, wallpaperShow: css ? 32 : 0 };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") {
      return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs=${JSON.stringify({ lang: "en", theme, web: true, look: css ? ",1" : "" })};`
        + (css ? `(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(css)};document.head.appendChild(e)})();` : "") });
    }
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/appearance/css") return json({ css, key: css ? ",1" : "" });
    if (url.pathname === "/api/appearance/wallpaper") return route.fulfill({ contentType: "image/svg+xml", body: PIC });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/agents-off") return json({ off: [], keep: {} });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// a colour's alpha, as either engine writes it
const alpha = (c) => {
  const m = c.match(/^rgba\([^)]*,\s*([\d.]+)\)$/) || c.match(/\/\s*([\d.]+)\s*\)$/);
  return m ? Number(m[1]) : 1;
};
const look = (row) => row.evaluate(async (el) => {
  await Promise.all(el.getAnimations().map((a) => a.finished.catch(() => {})));
  const s = getComputedStyle(el), probe = document.createElement("i");
  probe.style.background = "var(--sel)";
  el.append(probe);
  const sel = getComputedStyle(probe).backgroundColor;
  probe.remove();
  return { bg: s.backgroundColor, blur: s.backdropFilter || s.webkitBackdropFilter || "none", ring: s.boxShadow, sel };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const open = async (t, opts, saved = {}) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1200, height: 900 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    recordNavigationErrors(page, engine, errors);
    // only on the first load: a reload keeps what the page itself saved
    await page.addInitScript((saved) => { try {
      if (localStorage.getItem("seeded")) return;
      localStorage.setItem("seeded", "1");
      for (const [k, v] of Object.entries({ "magpie.gwConnectFolded": "0", "magpie.gwModelsFolded": "0", ...saved })) localStorage.setItem(k, v);
    } catch {} }, saved);
    await page.route("**/*", serve(opts));
    await page.goto("http://magpie.test/?view=gateway&lang=curl");
    await page.locator("#gwModels .row.model").first().waitFor();
    const shows = (id) => page.waitForFunction((id) => document.querySelector("#connectModel code")?.textContent === id
      && document.querySelector("#connect pre.snip")?.textContent.includes(`"model": "${id}"`), id);
    const lit = () => page.locator("#gwModels .row.model.selected .name").allTextContents();
    return { page, errors, shows, lit };
  };

  test(`${engine}: no row is lit until a model is picked`, { timeout: 120000 }, async (t) => {
    const { page, errors, shows, lit } = await open(t, { theme: "dark" });
    await shows("group/pool");
    assert.deepEqual(await lit(), [], "a row lit with nothing picked");
    await page.reload();
    await shows("group/pool");
    await page.locator("#gwModels .row.model").first().waitFor();
    assert.deepEqual(await lit(), [], "a row lit after a reload with nothing picked");

    await page.locator("#gwModels .row.model", { hasText: "relay/m2" }).locator(".sub").click();
    await shows("relay/m2");
    assert.deepEqual(await lit(), ["relay/m2"]);
    await page.reload();
    await shows("relay/m2");
    await page.locator("#gwModels .row.model.selected").waitFor();
    assert.deepEqual(await lit(), ["relay/m2"], "the pick is kept");

    // System One's: its own pick, none yet
    await page.locator("#connect .segs").first().locator(".opt", { hasText: "System One" }).click();
    await shows("cf/@cf/typesafe/jev");
    assert.deepEqual(await lit(), [], "a row lit with no decision model picked");
    // and back: the other APIs' pick is lit again
    await page.locator("#connect .segs").first().locator(".opt", { hasText: "Responses" }).click();
    await shows("relay/m2");
    assert.deepEqual(await lit(), ["relay/m2"], "the pick isn't lit again");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a pick not served now lights nothing and is kept`, { timeout: 120000 }, async (t) => {
    const { page, errors, shows, lit } = await open(t, { theme: "light" }, { "magpie.model": "gone/m9" });
    await shows("group/pool");
    assert.deepEqual(await lit(), []);
    assert.equal(await page.evaluate(() => localStorage.getItem("magpie.model")), "gone/m9");
    assert.deepEqual(errors, []);
  });

  for (const theme of ["dark", "light"]) {
    for (const [name, css] of [["wallpaper", WALL[32]], ["contrast", WALL.more], ["plain", ""]]) {
      test(`${engine} ${theme} ${name}: the picked model's row`, { timeout: 120000 }, async (t) => {
        const { page, errors } = await open(t, { theme, css }, { "magpie.model": "relay/m2" });
        const row = page.locator("#gwModels .row.model.selected");
        await row.waitFor();
        // the list is drawn again as the page's reads land; a row taken out
        // of the page has no style to read
        await page.waitForLoadState("networkidle");
        const got = await look(row), said = JSON.stringify(got);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await row.scrollIntoViewIfNeeded();
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${theme}-${name}-gateway-picked.png`) });
        }
        if (name === "wallpaper") {
          assert.notEqual(got.bg, got.sel, "the accent's block over the picture: " + said);
          assert.ok(alpha(got.bg) > 0.2 && alpha(got.bg) < 0.9, "not glass: " + said);
          assert.match(got.blur, /blur\(/, said);
          assert.match(got.ring, /inset/, said);
        } else {
          assert.equal(got.bg, got.sel, said);
          assert.equal(got.blur, "none", said);
          assert.equal(got.ring, "none", said);
        }
        // a row not picked has no ground of its own
        const other = await look(page.locator("#gwModels .row.model:not(.selected)").first());
        assert.equal(alpha(other.bg), 0, JSON.stringify(other));
        assert.deepEqual(errors, []);
      });
    }
  }
}
