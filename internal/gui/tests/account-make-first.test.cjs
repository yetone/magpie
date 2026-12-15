// Run with Node's test runner and Playwright on the module path; see README.md.
// An account switched off has two ways back on: its tick, which uses it
// beside the first, and the button at its right end, which puts it first
// (putFirst, login/switch). That button read Use (使用) and the first one
// In use (使用中), while with both on the same two read Make first and
// First (设为首选, 首选): two names for one thing (canlee886 on X, an
// Antigravity provider). The button now reads Make first whether the
// account is on or off, and the first reads First whenever there is
// another account, on or off; an account alone still reads In use. Run on
// a plugin's subscription (agy-tui) and a built-in's (Copilot), in every
// language, at 1100 and 420 wide, in Chromium and WebKit. MAGPIE_ASSETS
// selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const A = "ada@gmail.com", B = "bob@gmail.com";

function rowOf(id, name, chat, logins) {
  return {
    id, name, icon: "generic", chat, responses: "", anthropic: "", catalog: "", routing: "",
    models: [{ id: "m", name: "M", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {},
    account: { agent: id, agentName: name, user: A, logins },
  };
}

const plugins = [{ id: "agy-tui", pid: "agy-tui", name: "Antigravity TUI", icon: "generic", spec: "@magpie-community/opencode-agy-tui-auth",
  signedIn: true, models: 1, methods: [{ type: "oauth", label: "Sign in" }] }];

function server(lang, posts) {
  const providers = () => ({
    providers: [
      rowOf("agy-tui", "Antigravity TUI", "plugin://agy-tui/v1", [{ user: A, active: true, on: true }, { user: B }]),
      rowOf("copilot", "Copilot", "https://api.githubcopilot.com", [{ user: A, active: true, on: true }]),
    ],
    presets: [], excluded: [], gateway: { running: true, window: true }, plugins,
  });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/login/usage") return json({});
    // the window in use (update/using) is not what is pressed
    if (url.pathname === "/api/update/using") return json({});
    if (route.request().method() === "POST") {
      posts.push({ path: url.pathname, body: route.request().postDataJSON() });
      return json(providers());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: an account off reads Make first, and the first one First`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} ${width}`, async () => {
          const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], posts = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, posts));
          await page.goto("http://magpie.test/?view=providers");
          await page.waitForFunction(() => typeof t === "function");
          const w = {};
          for (const k of ["Make first", "First", "Use", "In use"]) w[k] = await page.evaluate((s) => t(s), k);
          if (lang === "zh") assert.deepEqual([w["Make first"], w.First], ["设为首选", "首选"]);

          await page.locator(".row.provider", { hasText: "Antigravity TUI" }).click();
          const first = page.locator(".accts .acc", { hasText: A }), off = page.locator(".accts .acc", { hasText: B });
          await off.waitFor();
          assert.equal(await first.locator(".acc-line > .using").innerText(), w.First, "the first one beside an account off");
          assert.equal(await off.getByRole("button", { name: w.Use, exact: true }).count(), 0, "an account off has Use");
          const make = off.getByRole("button", { name: w["Make first"], exact: true });
          assert.equal(await make.count(), 1, "an account off has Make first");
          assert.ok(await make.isVisible());
          await make.click();
          for (let i = 0; i < 50 && !posts.length; i++) await page.waitForTimeout(50);
          assert.deepEqual(posts, [{ path: "/api/login/switch", body: { agent: "agy-tui", user: B, first: true } }]);
          if (process.env.ARTIFACT_DIR) await page.locator(".accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `make-first-${engine}-${lang}-${width}.png`) });

          assert.deepEqual(errors, []);
          await page.context().close();

          // alone, it is In use: there is nothing for it to be first of (a
          // page of its own: WebKit reports a fetch a navigation cuts off)
          const alone = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
          alone.setDefaultTimeout(5000);
          alone.setDefaultNavigationTimeout(60000);
          alone.on("pageerror", (e) => errors.push(e.message));
          await alone.route("**/*", server(lang, []));
          await alone.goto("http://magpie.test/?view=providers");
          await alone.locator(".row.provider", { hasText: "Copilot" }).click();
          const lone = alone.locator(".accts .acc", { hasText: A });
          await lone.waitFor();
          assert.equal(await lone.locator(".acc-line > .using").innerText(), w["In use"]);
          assert.deepEqual(errors, []);
          await alone.context().close();
        });
      }
    }
  });
}
