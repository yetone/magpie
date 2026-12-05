// Run with Node's test runner and Playwright on the module path; see README.md.
// An account its vendor disabled for its terms says so on the Providers
// list and on its own row (canlee886 on X, 12-05: Google banned one of two
// agy accounts, the agent got "Google has disabled this account's access
// to Antigravity for violating the Terms of Service", and no row said
// which). The list row names the account and the vendor; the editor's row
// says "Disabled by Google" with no time, the vendor's words beside it,
// and Check again lifts it by the gateway's key. The other account says
// nothing. It fits at 360px. In every language, zh's words checked as
// written.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const SAID = "agy bridge: Google has disabled this account's access to Antigravity for violating the Terms of Service (HTTP 403: \"This service has been disabled in this account for violation of Terms of Service\"). Submit an appeal with Google before using this account again.";
const OK = "one@example.com", BANNED = "two@example.com", KEY = "agy-cli@two@example.com";
const fresh = (until) => ({
  id: "agy-cli", name: "Antigravity CLI", icon: "", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gemini-3.8-flash", name: "Gemini 3.8 Flash", on: true }],
  agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: {
    agent: "agy-cli", agentName: "Antigravity CLI", user: OK, plan: "",
    logins: [{ user: OK, active: true, on: true }, { user: BANNED, on: true }],
  },
  accountRests: {
    [BANNED]: [{ why: "restricted", status: 403, until, key: KEY, by: "disabled", vendor: "Google", error: SAID }],
  },
});

function serve(lang, until, lifted) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const providers = { providers: [fresh(until)], presets: [], excluded: [], gateway: { running: true, window: true },
    plugins: [{ id: "agy-cli", pid: "agy-cli", name: "Antigravity CLI", icon: "antigravity-color", spec: "@magpie-community/opencode-agy-cli" }] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/gateway/unrest") { lifted.push(JSON.parse(route.request().postData() || "{}")); return json({}); }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/login/usage") return json({});
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: an account its vendor disabled is named on the list and its row, with Check again`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [900, 360]) {
        const until = new Date(Date.now() + 30 * 86400e3).toISOString(), lifted = [];
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, until, lifted));
        await page.goto("http://magpie.test/?view=providers");
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);

        // the list row names the disabled account
        const listed = page.locator(".row.provider", { hasText: "Antigravity CLI" }).first();
        const off = listed.locator(".sub .acct-off");
        await off.waitFor();
        assert.equal(await off.textContent(), await tr("{user} disabled by {vendor}", { user: BANNED, vendor: "Google" }));
        if (lang === "zh") assert.equal(await off.textContent(), "two@example.com 已被 Google 停用");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `no sideways scroll on the list at ${width}px`);

        await listed.click();
        const row = (id) => page.locator(`.editor .accts .acc[data-account-id="${id}"]`);
        await row(BANNED).waitFor();
        const line = row(BANNED).locator(".key-rest-line");
        assert.equal(await line.count(), 1);
        assert.equal(await line.locator(".key-rest").textContent(), await tr("Disabled by {vendor}", { vendor: "Google" }));
        if (lang === "zh") assert.equal(await line.locator(".key-rest").textContent(), "已被 Google 停用");
        assert.ok(await line.locator(".key-rest.off").isVisible());
        assert.equal(await line.locator(".key-unrest").textContent(), await tr("Check again"));
        assert.equal(await line.locator(".key-rest-why").first().textContent(), await tr("The gateway leaves this account out until you check it again or remove it. Appeal with {vendor} first.", { vendor: "Google" }));
        assert.equal(await line.locator(".key-rest-said").textContent(), SAID);
        assert.ok(await line.locator(".key-unrest").isVisible());
        // the other account says nothing
        assert.equal(await row(OK).locator(".key-rest-line").count(), 0);
        const box = await row(BANNED).boundingBox(), lb = await line.boundingBox();
        assert.ok(lb.x >= box.x && lb.x + lb.width <= box.x + box.width + 1, `the line fits its row at ${width}px`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `no sideways scroll at ${width}px`);

        // Check again lifts it by the gateway's key
        await line.locator(".key-unrest").click();
        await page.waitForFunction(() => !document.querySelector(".editor .key-rest-line"));
        assert.deepEqual(lifted, [{ key: KEY }]);
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
