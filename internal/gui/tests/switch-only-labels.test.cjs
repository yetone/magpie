// Run with Node's test runner and Playwright on the module path; see README.md.
// With Only switch Claude Code's sign-in ticked, no request goes through
// magpie, so there is no order for an account to be first in: the owner
// (12-22) asked that the other accounts' Make first (设为首选) read Switch
// to this account (切换到此账号), and the one Claude Code is on read Using
// this account (正在使用此账号) rather than First (首选). Pressing it still
// signs Claude Code in to that account (login/switch), and its message says
// only that, not that routing is now In order. Unticked, the rows read
// Make first and First as before. In every language, Chromium and WebKit,
// at 1100 and 420 wide. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const W = "work@example.com", S = "spare@example.com";
const claude = (switchOnly) => ({
  id: "claude", name: "Claude", icon: "claude-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "", switchOnly,
  models: [{ id: "claude-sonnet-5", name: "Claude Sonnet 5", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: {
    agent: "claude", agentName: "Claude Code", user: W, plan: "MAX",
    logins: [{ user: W, plan: "MAX", active: true, on: true }, { user: S, plan: "MAX", on: true }],
  },
});

function serve(lang, switchOnly, posts) {
  const providers = () => ({ providers: [claude(switchOnly)], presets: [], excluded: [], gateway: { running: true, window: true } });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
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

const keys = ["Using this account", "Switch to this account", "Using this account for now", "Switched back once it has room", "First", "Make first"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Only switch reads Switch to this account and Using this account`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"])) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} ${width}`, async () => {
          const open = async (switchOnly, posts) => {
            const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang, switchOnly, posts));
            await page.goto("http://magpie.test/?view=providers");
            await page.waitForFunction(() => typeof t === "function");
            const row = page.locator(".row.provider", { hasText: "Claude" }).first();
            await row.waitFor({ timeout: 60000 });
            await row.click();
            await page.locator(`.editor .acc[data-account-id="${S}"]`).waitFor();
            return { page, errors };
          };
          const posts = [];
          const { page, errors } = await open(true, posts);
          const w = {};
          for (const k of keys) w[k] = await page.evaluate((s) => t(s), k);
          if (lang === "en") {
            const missing = await page.evaluate((ks) => ["zh", "zh-TW", "ja", "de", "ko"].flatMap((l) => ks.filter((k) => !I18N[l]?.[k]).map((k) => `${l}: ${k}`)), keys.slice(0, 4));
            assert.deepEqual(missing, [], "every string has its translations");
          }
          if (lang === "zh") assert.deepEqual([w["Using this account"], w["Switch to this account"]], ["正在使用此账号", "切换到此账号"]);

          const work = page.locator(`.editor .acc[data-account-id="${W}"]`), spare = page.locator(`.editor .acc[data-account-id="${S}"]`);
          assert.equal(await work.locator(".acc-line > .using").innerText(), w["Using this account"]);
          assert.equal(await spare.getByRole("button", { name: w["Make first"], exact: true }).count(), 0, "no Make first under Only switch");
          const sw = spare.getByRole("button", { name: w["Switch to this account"], exact: true });
          assert.equal(await sw.count(), 1);
          const box = await sw.boundingBox();
          assert.ok(box && box.x >= 0 && box.x + box.width <= width, `the button fits across ${width}`);
          if (process.env.ARTIFACT_DIR) await page.locator(".editor .accts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `switch-only-labels-${engine}-${lang}-${width}.png`) });
          await sw.click();
          await page.waitForFunction((u) => document.querySelector("#status")?.textContent.includes(u), S);
          assert.deepEqual(posts.filter((x) => x.path.startsWith("/api/login/")), [{ path: "/api/login/switch", body: { agent: "claude", user: S, first: true } }]);
          const said = await page.locator("#status").textContent();
          const inOrder = await page.evaluate((u) => t("Routing is now In order: requests go to {user} first", { user: u }), S);
          assert.ok(!said.includes(inOrder), `the message says nothing of routing: ${said}`);
          assert.deepEqual(errors, []);
          await page.context().close();

          // unticked, the order is the gateway's: First and Make first
          const plain = await open(false, []);
          assert.equal(await plain.page.locator(`.editor .acc[data-account-id="${W}"] .acc-line > .using`).innerText(), w.First);
          assert.equal(await plain.page.locator(`.editor .acc[data-account-id="${S}"]`).getByRole("button", { name: w["Make first"], exact: true }).count(), 1);
          assert.deepEqual(plain.errors, []);
          await plain.page.context().close();
        });
      }
    }
  });
}
