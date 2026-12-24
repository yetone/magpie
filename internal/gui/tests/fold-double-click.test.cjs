// Run with Node's test runner and Playwright on the module path; see README.md.
// Routing's providers and groups fold at a click, and a quick second click
// folds them back (chen on Discord): a double-click picked a word of the row
// out instead, and the row stayed open. A drag across the row's words still
// selects them and folds nothing, and a double-click on a key's own row
// still picks its word. In Chromium and WebKit, in English and Chinese.
// MAGPIE_ASSETS selects older assets to see it fail; BROWSER narrows a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = new Date();
const ago = (s) => new Date(now.getTime() - s * 1e3).toISOString();
const M = "deepseek-v4.1-flash";
const key = (p, name, who, more) => ({ id: `${p}#${who}`, provider: p, name, who, kind: "key", model: M, ...more });
// a group in the group: its heading, and Open Design's three keys folded under it
const order = [key("deepseek", "DeepSeek", "solo-key"), ...[1, 2, 3].map((i) => key("open-design", "Open Design", `tr-${i}`, { via: ["inner"] }))];
const group = { id: "pool", name: "pool", routing: "", members: ["deepseek/" + M, "group/inner"],
  subs: [{ id: "inner", name: "Inner group", ref: "group/inner", in: "pool", routing: "", members: ["open-design/" + M] }] };
const first = { id: 1, seq: 1, time: ago(59), agent: "codex", model: group.id, provider: "deepseek", done: true, status: 200, ms: 900, tokens: 1200,
  group, order, tries: [{ id: "deepseek#solo-key", model: M, start: ago(59), done: true, status: 200, ms: 900 }] };

function serve(lang) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      // live updates never come: the stage is the one route read
      if (url.searchParams.get("wait")) return;
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [first] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a double-click on a provider's row opens and folds it, with no word selected`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await browser.newPage({ viewport: { width: 1100, height: 1400 }, reducedMotion: "reduce" });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      recordNavigationErrors(page, engine, errors);
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=routing");
      const fold = page.locator(".rt-accts li.rt-fold", { has: page.locator(".who", { hasText: /^Open Design$/ }) });
      await fold.waitFor();
      const words = () => page.evaluate(() => String(getSelection()).trim());
      const open = () => fold.getAttribute("aria-expanded");
      const twice = async (loc) => {
        const b = await loc.boundingBox();
        await page.mouse.dblclick(b.x + b.width / 2, b.y + b.height / 2, { delay: 20 });
      };
      assert.equal(await open(), "false");

      // twice on the model's name: open, then folded again
      await twice(fold.locator("code.mdl"));
      assert.equal(await words(), "", "a double-click on the provider's row selected a word");
      assert.equal(await open(), "false", "the second click didn't fold the provider back");
      // the group's heading over them, the same: as it was (its name opens
      // the group's editor instead)
      const head = page.locator(".rt-accts li.rt-sub").first();
      const had = await head.getAttribute("aria-expanded");
      await twice(head.locator("code.mdl"));
      assert.equal(await words(), "", "a double-click on the group's heading selected a word");
      assert.equal(await head.getAttribute("aria-expanded"), had, "the second click didn't put the group back");

      // a drag across the row's words selects them, and folds nothing
      const m = await fold.locator("code.mdl").boundingBox(), y = m.y + m.height / 2;
      await page.mouse.move(m.x + 1, y);
      await page.mouse.down();
      await page.mouse.move(m.x + m.width / 2, y, { steps: 4 });
      await page.mouse.move(m.x + m.width - 1, y, { steps: 4 });
      await page.mouse.up();
      assert.match(await words(), /deepseek/, "a drag across the row's words selects them");
      assert.equal(await open(), "false", "a drag across the row's words opened it");

      // a key's own row still picks the word double-clicked
      await twice(page.locator(".rt-accts li", { has: page.locator(".who", { hasText: /^solo-key$/ }) }).locator(".who"));
      assert.notEqual(await words(), "", "a double-click on a key's row picks its word");
      assert.deepEqual(errors, []);
    });
  }
}
