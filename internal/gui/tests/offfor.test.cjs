// Run with Node's test runner and Playwright on the module path; see README.md.
// infiniter on Discord: an account whose month's free allowance is spent
// was turned off by hand, and on again by memory. Its tick now asks how
// long, from the app menu: until turned on again (as before), 1 hour,
// 1 day, 7 days or 30 days; posted as hours. Stopped for a while, its row
// says when it is back, and its tick turns it on at once. Both engines,
// every language, wide and narrow; the click moves nothing on the page.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const back = new Date(Date.now() + 7 * 864e5).toISOString();
const copilot = () => ({
  id: "copilot", name: "Copilot", icon: "githubcopilot", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: {
    agent: "copilot", agentName: "Copilot", user: "first", plan: "PRO",
    logins: [
      { user: "first", plan: "PRO", active: true, on: true },
      { user: "spare", plan: "PRO", on: true },
      { user: "spent", plan: "PRO", on: false, offUntil: back },
    ],
  },
});

function serve(lang, list, posts) {
  const providers = { providers: list, presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    // the window in use (update/using, 10c4dc109) is not what is pressed
    if (url.pathname === "/api/update/using") return json({});
    if (url.pathname.startsWith("/api/") && route.request().method() === "POST") {
      posts.push({ action: url.pathname.slice("/api/".length), body: route.request().postDataJSON() });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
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
        await page.route("**/*", serve(lang, [copilot()], posts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Copilot" }).first().click();
        await page.locator(".editor .acc").first().waitFor();
        return { page, errors, posts };
      };
      const tr = (page, k) => page.evaluate(([l, k]) => (l === "en" ? k : I18N[l][k]), [lang, k]);
      const posted = async (page, posts, n) => {
        for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
        return posts.at(-1);
      };
      const scrolls = (page) => page.evaluate(() => [scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop)].join());

      test(`${engine} ${lang} ${width}: an account's tick asks how long`, async (t) => {
        const { page, errors, posts } = await open(t);
        const spare = page.locator(".editor .acc", { hasText: "spare" }).first();
        const before = await scrolls(page);
        const n = posts.length;
        await spare.locator(".tick").click();
        const menu = page.locator(".proto-menu.off-for");
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-head").textContent(), await tr(page, "Stop using this account"));
        const names = await menu.locator(".pm-name").allTextContents();
        const want = [];
        for (const [k] of choices) want.push(await tr(page, k));
        assert.deepEqual(names, want);
        for (const w of want) assert(w, "translated");
        // whole on the screen, narrow too
        const box = await menu.boundingBox();
        assert(box.x >= 0 && box.x + box.width <= width && box.y >= 0 && box.y + box.height <= 760, JSON.stringify(box));
        assert.equal(await scrolls(page), before, "the click moved the page");
        assert.equal(posts.length, n, "posted before a pick");
        // pressed again while open, it closes and posts nothing
        await spare.locator(".tick").click();
        // the tick's menu comes through import(), a task later in Chromium
        await page.locator(".proto-menu").waitFor({ state: "detached" });
        assert.equal(posts.length, n, "posted on a close");
        await spare.locator(".tick").click();
        await menu.locator(".pm-item").nth(3).click();
        const p = await posted(page, posts, n);
        assert.equal(p?.action, "login/off");
        assert.deepEqual(p.body, { agent: "copilot", user: "spare", hours: 168 });
        assert.equal(await page.locator(".proto-menu").count(), 0, "closed on a pick");
        assert.equal(posts.length, n + 1);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: stopped for a while, it says when it is back`, async (t) => {
        const { page, errors, posts } = await open(t);
        const spent = page.locator(".editor .acc", { hasText: "spent" }).first();
        const time = await page.evaluate((at) => restBack(at), back);
        const said = await tr(page, "Back at {time}");
        assert(said, "translated");
        assert.equal(await spent.locator(".using").first().textContent(), said.replace("{time}", time));
        assert.equal(await page.locator(".editor .acc", { hasText: "spare" }).locator(".using").count(), 0, "said of an account on");
        // the line stays one line, narrow too
        const line = await spent.locator(".acc-line").boundingBox();
        assert(line.height < 60, `line ${line.height}px`);
        assert(line.x + line.width <= width, "past the window");
        const n = posts.length;
        await spent.locator(".tick").click();
        const p = await posted(page, posts, n);
        assert.equal(p?.action, "login/on");
        assert.deepEqual(p.body, { agent: "copilot", user: "spent" });
        assert.equal(await page.locator(".proto-menu").count(), 0, "turning on asks nothing");
        assert.deepEqual(errors, []);
      });
    }
  }
}
