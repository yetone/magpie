// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Network's Proxies with none saved was one row: Add proxy at its
// right and nothing at its left (Guanran928 on X). The row now says "None
// yet" at its left, as an empty Versions row does; with proxies saved, the
// Add row under them is the list's end and stays as it was. In all five
// languages, Chromium and WebKit, 1100px and 420px wide, with the API faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
function server(lang, proxies) {
  const cur = {
    theme: "light", lang, tray: "panel", currency: "usd", textSize: 100,
    proxy: "", proxyNow: "", proxySource: "off", pluginProxy: "",
    trayUsageEvery: 3, version: "test", dir: "/test", lanURLs: [],
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], proxies,
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: cur.fx });
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { none: "None yet", add: "Add proxy" },
  zh: { none: "暂无", add: "添加代理" },
  "zh-TW": { none: "尚無", add: "新增代理" },
  ja: { none: "まだありません", add: "プロキシを追加" },
  de: { none: "Noch keine", add: "Proxy hinzufügen" },
};

// where a row's drawn text begins, from its own left edge
const textStart = (row) => row.evaluate((r) => {
  const range = document.createRange();
  range.selectNodeContents(r);
  const rs = [...range.getClientRects()].filter((x) => x.width > 0);
  return Math.min(...rs.map((x) => x.left)) - r.getBoundingClientRect().left;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
  for (const lang of langs) for (const width of [1100, 420]) {
    const w = words[lang];
    test(`${engine} ${lang} ${width}px: Proxies with none saved says so at its left`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const proxies of [[], [{ id: "px1", name: "Office", url: "http://10.0.0.1:8080" }]]) {
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, proxies));
        await page.goto("http://magpie.test/?view=settings&tab=network");
        const list = page.locator("#proxiesList");
        const add = list.getByRole("button", { name: w.add, exact: true });
        await add.waitFor();
        const rows = list.locator(":scope > .row");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await list.scrollIntoViewIfNeeded();
          await list.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-${proxies.length}-proxies-none.png`) });
        }
        if (!proxies.length) {
          assert.equal(await rows.count(), 1);
          assert.equal((await rows.first().locator(".who").innerText()).trim(), w.none);
          // the text starts at the row's left, not only at its button, and
          // is drawn there: a Settings line held for the pointer as a hint
          // is in the page but out of sight
          const start = await textStart(rows.first());
          assert.ok(start < 40, `the row's text starts ${start}px in`);
          const box = await rows.first().locator(".who > *").first().evaluate((e) => {
            const b = e.getBoundingClientRect(), cs = getComputedStyle(e);
            return { w: b.width, h: b.height, clip: cs.clipPath, vis: e.checkVisibility({ opacityProperty: true, visibilityProperty: true }) };
          });
          assert.ok(box.vis && box.w > 20 && box.h > 8 && (box.clip === "none" || !box.clip), "None yet is drawn: " + JSON.stringify(box));
        } else {
          assert.equal(await rows.count(), 2);
          assert.ok(!(await list.innerText()).includes(w.none), "None yet only with none saved");
        }
        assert.deepEqual(errors, []);
        await context.close();
      }
    });
  }
}
