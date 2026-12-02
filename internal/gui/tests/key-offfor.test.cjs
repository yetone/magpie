// Run with Node's test runner and Playwright on the module path; see README.md.
// infiniter on Discord: a provider with nine API keys, each turned off by
// hand when its allowance is spent and on again by memory. A key's tick
// and its Switch off now ask how long, from the same app menu as an
// account's (offfor.test.cjs): until turned on again, 1 hour, 1 day,
// 7 days or 30 days, posted as hours. Stopped for a while, its row says
// when it is back, and its tick and Switch on turn it on at once. Both
// engines, every language, wide and narrow; the click moves nothing.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const back = new Date(Date.now() + 864e5).toISOString();
const key = (id, name, on, more) => ({ id, name, masked: "sk-…" + id.slice(0, 3), on, ...more });
const relay = () => ({
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "big", name: "", on: true }], agents: [], fallback: [], headers: {}, routing: "",
  key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "",
  keyList: [key("aaaaaaaaaa", "first", true, { active: true }), key("bbbbbbbbbb", "spare", true), key("cccccccccc", "spent", false, { offUntil: back })],
});

function serve(lang, posts) {
  const providers = { providers: [relay()], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/update/using") return json({});
    if (url.pathname.startsWith("/api/") && route.request().method() === "POST") {
      posts.push({ action: url.pathname.slice("/api/".length), body: route.request().postDataJSON() });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

const choices = [["Until turned on again", 0], ["For 1 hour", 1], ["For 1 day", 24], ["For 7 days", 168], ["For 30 days", 720]];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [900, 420]) {
      const open = async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [];
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Relay" }).first().click();
        await page.locator(".editor .accts.keys .acc[data-account-id]").first().waitFor();
        return { page, errors, posts };
      };
      const row = (page, id) => page.locator(`.editor .accts.keys .acc[data-account-id="${id}"]`);
      const tr = (page, k) => page.evaluate(([l, k]) => (l === "en" ? k : I18N[l][k]), [lang, k]);
      const posted = async (page, posts, n) => {
        for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
        return posts.at(-1);
      };
      const scrolls = (page) => page.evaluate(() => [scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop)].join());

      for (const [control, pick] of [[".tick", 2], ["button.key-switch", 1]]) {
        test(`${engine} ${lang} ${width}: a key's ${control} asks how long`, async (t) => {
          const { page, errors, posts } = await open(t);
          const spare = row(page, "bbbbbbbbbb");
          await spare.scrollIntoViewIfNeeded();
          await spare.hover({ position: { x: 4, y: 4 } });
          const before = await scrolls(page);
          const n = posts.length;
          await spare.locator(control).click();
          const menu = page.locator(".proto-menu.off-for");
          await menu.waitFor();
          assert.equal(await menu.locator(".pm-head").textContent(), await tr(page, "Stop using this key"));
          const want = [];
          for (const [k] of choices) want.push(await tr(page, k));
          for (const w of want) assert(w, "translated");
          assert.deepEqual(await menu.locator(".pm-name").allTextContents(), want);
          const box = await menu.boundingBox();
          assert(box.x >= 0 && box.x + box.width <= width && box.y >= 0 && box.y + box.height <= 760, JSON.stringify(box));
          assert.equal(await scrolls(page), before, "the click moved the page");
          assert.equal(posts.length, n, "posted before a pick");
          // pressed again while open, it closes and posts nothing
          await spare.locator(control).click();
          await page.locator(".proto-menu").waitFor({ state: "detached" });
          assert.equal(posts.length, n, "posted on a close");
          await spare.locator(control).click();
          await menu.locator(".pm-item").nth(pick).click();
          const p = await posted(page, posts, n);
          assert.equal(p?.action, "keys/off");
          assert.deepEqual(p.body, { id: "relay", ref: "bbbbbbbbbb", hours: choices[pick][1] });
          assert.equal(await page.locator(".proto-menu").count(), 0, "closed on a pick");
          assert.equal(posts.length, n + 1);
          assert.deepEqual(errors, []);
        });
      }

      test(`${engine} ${lang} ${width}: a key stopped for a while says when it is back`, async (t) => {
        const { page, errors, posts } = await open(t);
        const spent = row(page, "cccccccccc");
        const time = await page.evaluate((at) => restBack(at), back);
        const said = await tr(page, "Back at {time}");
        assert(said, "translated");
        assert.equal(await spent.locator(".using").first().textContent(), said.replace("{time}", time));
        assert.equal(await row(page, "bbbbbbbbbb").locator(".using").count(), 0, "said of a key on");
        const b = await spent.locator(".using").first().boundingBox();
        assert(b && b.x >= 0 && b.x + b.width <= width, `past the window: ${JSON.stringify(b)}`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page scrolls sideways");
        // its tick turns it on at once, asking nothing
        const n = posts.length;
        await spent.locator(".tick").click();
        const p = await posted(page, posts, n);
        assert.equal(p?.action, "keys/on");
        assert.deepEqual(p.body, { id: "relay", ref: "cccccccccc" });
        assert.equal(await page.locator(".proto-menu").count(), 0, "turning on asks nothing");
        assert.deepEqual(errors, []);
      });
    }
  }
}
