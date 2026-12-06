// A page's API reads do not bound the local files its hooks or service can read
// The real Installed list discloses both on the same line, before enabling too
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const assets = path.resolve(__dirname, "../assets");
const plugins = { bun: false, plugins: [] };
for (const readers of ["", "hooks", "service", "both"]) {
  for (const reads of [[], ["usage:summary"]]) {
    for (const replaces of ["", "library"]) {
      const name = `${readers || "page"}-${reads.length ? "reads" : "empty"}-${replaces || "sidebar"}`;
      plugins.plugins.push({ spec: `/x/${name}`, providers: [], moved: [], inMagpieOnly: !readers, off: true,
        page: { title: name, reads, replaces, hooks: readers === "hooks" || readers === "both", service: readers === "service" || readers === "both" } });
    }
  }
}
function server(lang, mine, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugin-pages" || url.pathname === "/api/plugin-panels") return json([]);
    if (url.pathname === "/api/plugins/off") {
      const b = req.postDataJSON();
      posts.push(b);
      mine.plugins.find((e) => e.spec === b.spec).off = b.off;
      return json(mine);
    }
    if (url.pathname === "/api/plugins") return json(mine);
    if (url.pathname === "/api/plugins/market") return json({ listings: [], state: mine });
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a page discloses hooks and local services before enabling and after`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [980, 420]) {
        const where = `${engine} ${lang} ${width}`;
        const context = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const mine = structuredClone(plugins), posts = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, mine, posts));
        await page.goto("http://magpie.test/?view=plugins");
        const installed = await page.evaluate(() => t("Installed"));
        await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: installed }).first().click();
        const view = page.locator("#view-plugins");
        const row = (name) => view.locator(".pm-row").filter({ has: page.locator(".name", { hasText: name }) });
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
        for (const e of mine.plugins) {
          const p = e.page, current = row(p.title), line = current.locator(".pm-page");
          await line.waitFor();
          const reads = p.reads.length ? await tr("your usage totals, by model") : "";
          const hosted = p.hooks || p.service;
          const base = p.replaces
            ? reads ? await tr("Takes the place of the {page} page, and can read {reads}", { page: await tr("Library"), reads })
              : hosted ? await tr("Takes the place of the {page} page", { page: await tr("Library") })
                : await tr("Takes the place of the {page} page, and reads nothing of magpie's", { page: await tr("Library") })
            : reads ? await tr("Adds a page to the sidebar, which can read {reads}", { reads })
              : await tr(hosted ? "Adds a page to the sidebar" : "Adds a page to the sidebar, which reads nothing of magpie's");
          const suffix = hosted ? await tr(p.hooks && p.service ? "runs hooks and a local service that can read local files, including your agents' sessions" : p.hooks ? "runs hooks that can read local files, including your agents' sessions" : "runs a local service that can read local files, including your agents' sessions") : "";
          const want = suffix ? await tr("{page}; {access}", { page: base, access: suffix }) : base;
          assert.equal((await line.innerText()).trim(), want, `${where} ${p.title}`);
          assert.equal(await line.getAttribute("title"), want, `${where}: tooltip discloses the same access`);
          if (hosted) assert.ok(await line.evaluate((d) => d.scrollWidth <= d.clientWidth + 1), `${where}: local access disclosure is fully visible`);
          if (lang !== "en" && hosted) assert.ok(!want.includes("local files"), `${where}: disclosure is translated`);
        }
        const target = row("both-empty-sidebar");
        const before = await target.locator(".pm-page").innerText();
        await target.getByRole("button", { name: await tr("Switch on"), exact: true }).click();
        await target.getByRole("button", { name: await tr("Switch off"), exact: true }).waitFor();
        assert.equal(await target.locator(".pm-page").innerText(), before, `${where}: enabling keeps the disclosure`);
        assert.deepEqual(posts, [{ spec: "/x/both-empty-sidebar", off: false }], where);
        assert.ok(await view.evaluate((v) => v.scrollWidth <= v.clientWidth + 1), `${where}: no horizontal overflow`);
        assert.deepEqual(errors, [], where);
        if (process.env.ARTIFACT_DIR && lang === "zh" && width === 420) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await target.scrollIntoViewIfNeeded();
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-zh-page-disclosure.png`) });
        }
        await context.close();
      }
    }
  });
}
