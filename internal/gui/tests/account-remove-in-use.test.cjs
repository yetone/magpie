// Run with Node's test runner and Playwright on the module path; see README.md.
// The account a subscription uses first has Remove under its ⋯, as every
// other account has, with no switching it off first (canlee886 on X: an
// Antigravity account in use had none, so it took a tick off, the ⋯,
// Remove and the confirmation, while a lone Grok account had Remove at
// once). magpie puts the next one first as it removes it
// (forgetSideLogin). Remove still asks first, then posts login/forget.
// Run on a plugin's subscription with another account on (agy-tui), a
// built-in's with another off (Copilot) and a plugin's only account
// (Grok, moved onto its plugin: it had Remove before too); Claude Code's account with no other it can be signed in to
// still has none, as magpie never signs Claude Code out (SignedInError).
// Every language, 1100 and 420 wide, Chromium and WebKit. MAGPIE_ASSETS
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

const plugin = (id, name) => ({ id, pid: id, name, icon: "generic", spec: "@magpie-community/opencode-" + id + "-auth",
  signedIn: true, models: 1, methods: [{ type: "oauth", label: "Sign in" }] });
const plugins = [plugin("agy-tui", "Antigravity TUI"), plugin("grok", "Grok (SuperGrok)")];

const subs = [
  { id: "agy-tui", name: "Antigravity TUI", chat: "plugin://agy-tui/v1", logins: [{ user: A, active: true, on: true }, { user: B, on: true }], remove: true },
  { id: "copilot", name: "Copilot", chat: "https://api.githubcopilot.com", logins: [{ user: A, active: true, on: true }, { user: B }], remove: true },
  { id: "grok", name: "Grok (SuperGrok)", chat: "plugin://grok/v1", logins: [{ user: A, active: true, on: true }], remove: true },
  { id: "claude", name: "Claude Code", chat: "https://api.anthropic.com", logins: [{ user: A, active: true, on: true }, { user: B, token: true }], remove: false },
];

function server(lang, posts) {
  const providers = () => ({
    providers: subs.map((s) => rowOf(s.id, s.name, s.chat, s.logins)),
    presets: [], excluded: [], gateway: { running: true, window: true }, plugins, onPlugins: ["grok"],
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
  test(`${engine}: the account in use first has Remove under its ⋯`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
      for (const width of [1100, 420]) {
        for (const s of subs) {
          await t.test(`${lang} ${width} ${s.id}`, async () => {
            const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [], posts = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", server(lang, posts));
            await page.goto("http://magpie.test/?view=providers");
            await page.waitForFunction(() => typeof t === "function");
            const remove = await page.evaluate(() => t("Remove"));
            await page.locator(".row.provider", { hasText: s.name }).click();
            const row = page.locator(".accts .acc", { hasText: A });
            await row.waitFor();
            assert.ok(await row.evaluate((r) => r.classList.contains("in-use")), "the row is in use");
            // nothing but the ⋯ of the row: no tick off first
            await row.hover();
            const more = row.locator(".acc-more");
            if (await more.count() && await more.getAttribute("aria-expanded") === "false") await more.click();
            const rm = row.getByRole("button", { name: remove, exact: true });
            if (!s.remove) {
              assert.equal(await rm.count(), 0, "Claude Code's last account it can be signed in to has Remove");
              assert.deepEqual(errors, []);
              return page.context().close();
            }
            assert.equal(await rm.count(), 1, "the account in use has no Remove under its ⋯");
            assert.ok(await row.locator(".acc-tools").getByRole("button", { name: remove, exact: true }).count(), "Remove is under the ⋯");
            if (process.env.ARTIFACT_DIR) await row.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `remove-in-use-${engine}-${lang}-${width}-${s.id}.png`) });
            await rm.click();
            assert.deepEqual(posts, [], "Remove waits for confirmation");
            await page.locator("dialog.action-confirm[open] button").last().click();
            for (let i = 0; i < 50 && !posts.length; i++) await page.waitForTimeout(50);
            assert.deepEqual(posts, [{ path: "/api/login/forget", body: { agent: s.id, user: A } }]);
            assert.deepEqual(errors, []);
            await page.context().close();
          });
        }
      }
    }
  });
}
