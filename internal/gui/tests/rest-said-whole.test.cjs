// Run with Node's test runner and Playwright on the module path; see README.md.
// What the vendor said beside a rest or a limit notice is read whole on
// its row (Zhenbao TONG on Discord, 12-02: agy-cli's account row showed
// "Antigravity (local agy CLI): agy bridge: Antigravity quota reached:
// Individual quota rea…", and hovering didn't show the rest). The words
// wrap beside the rest, or under it on a narrow row, with nothing cut:
// a model's quota notice on a subscription account, and a key's rest with
// its Try now. In every language, both engines, at 1100px and 420px.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
// the stored words as the row showed them, with agy's own notice
// (internal/gateway/agy_quota_test.go) after "rea…"
const AGY = "Antigravity (local agy CLI): agy bridge: Antigravity quota reached: Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 26h53m41s.";
const RELAY = "Rate limit reached for gpt-6-astra in organization org-7f3k2m on tokens per min (TPM): Limit 30000, Used 29871, Requested 2048. Please try again in 3m12s. Visit https://platform.example.com/account/rate-limits to learn more.";
const USER = "zb@gmail.com";
const at = new Date(Date.now() - 3 * 3600e3).toISOString();
const until = new Date(Date.now() + 27 * 3600e3).toISOString();
const back = new Date(Date.now() + 3 * 60e3).toISOString();

const agy = () => ({
  id: "agy-cli", name: "Antigravity (local agy CLI)", icon: "generic", chat: "plugin://agy-cli/v1", responses: "", anthropic: "", catalog: "", routing: "smart",
  models: [{ id: "gemini-3.8-flash", name: "Gemini 3.8 Flash", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {}, proxy: "",
  account: { agent: "agy-cli", agentName: "Antigravity (local agy CLI)", user: USER, builtin: "agy-cli", askedUsage: true, agyOn: USER,
    logins: [{ user: USER, active: true, on: true }] },
  accountRests: {
    [USER]: [{ why: "quota", status: 429, until, at, key: `agy-cli@${USER}/gemini-3.8-flash`, model: "gemini-3.8-flash", notice: true, error: AGY }],
  },
});
const relay = () => ({
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6-astra", name: "", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, balanceToken: { takes: false, set: false }, proxy: "",
  keyList: [{ id: "aaaaaaaaaa", name: "One", masked: "sk-…one", on: true, active: true, rest: { why: "rate", status: 429, until: back, at, key: "relay#aaaaaaaaaa", by: "cooldown", error: RELAY } }],
});

function serve(lang) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const providers = { providers: [agy(), relay()], presets: [], excluded: [], gateway: { running: true, window: true },
    plugins: [{ id: "agy-cli", pid: "agy-cli", name: "Antigravity (local agy CLI)", icon: "generic", spec: "@magpie-community/opencode-agy-cli-auth", signedIn: true, models: 1 }] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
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

const LANGS = ["en", "zh", "zh-TW", "ja", "de"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: the vendor's words beside a rest are read whole`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [1100, 420]) {
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        // each said is whole: its text all there, none of it cut or hidden,
        // inside its row, and the page doesn't scroll sideways
        const whole = async (row, line, said) => {
          const s = line.locator(".key-rest-said");
          assert.equal(await s.textContent(), said);
          assert.ok(await s.isVisible());
          const cut = await s.evaluate((e) => ({ over: e.scrollWidth - e.clientWidth, tall: e.scrollHeight - e.clientHeight, style: getComputedStyle(e).textOverflow }));
          assert.ok(cut.over <= 1 && cut.tall <= 1 && cut.style !== "ellipsis", `${width}px: the words are cut (${JSON.stringify(cut)})`);
          const rb = await row.boundingBox(), sb = await s.boundingBox(), lb = await line.boundingBox();
          assert.ok(sb.x >= rb.x - 1 && sb.x + sb.width <= rb.x + rb.width + 1, `${width}px: the words run out of their row`);
          assert.ok(sb.y >= lb.y - 1 && sb.y + sb.height <= lb.y + lb.height + 1, `${width}px: the words overflow their line`);
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `no sideways scroll at ${width}px`);
          // the rest's own words stay on the row with them
          const chip = line.locator(".key-rest"), cb = await chip.boundingBox();
          assert.ok(await chip.isVisible() && cb.width > 0 && cb.x + cb.width <= rb.x + rb.width + 1, `${width}px: the rest went missing`);
          return { chip: cb, said: sb };
        };

        // agy-cli's account, gemini-3.8-flash's quota notice
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Antigravity (local agy CLI)" }).first().click();
        const acc = page.locator(`.editor .accts .acc[data-account-id="${USER}"]`);
        await acc.locator(".key-rest-line").waitFor();
        let line = acc.locator(".key-rest-line");
        assert.equal(await line.count(), 1);
        assert.ok((await line.locator(".key-rest").textContent()).startsWith("gemini-3.8-flash 429 "));
        const boxes = await whole(acc, line, AGY);
        // beside the notice, its first line on the notice's line
        if (boxes.said.y < boxes.chip.y + boxes.chip.height - 2) assert.ok(Math.abs(boxes.said.y - boxes.chip.y) <= 4, `${width}px: the words sit off the notice's line (${boxes.said.y} vs ${boxes.chip.y})`);

        // a key's rest, with its Try now
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Relay" }).first().click();
        const key = page.locator('.acc[data-account-id="aaaaaaaaaa"]');
        await key.locator(".key-rest-line").waitFor();
        line = key.locator(".key-rest-line");
        await whole(key, line, RELAY);
        const go = line.locator(".key-unrest"), gb = await go.boundingBox(), rb = await key.boundingBox();
        assert.ok(await go.isVisible() && gb.x + gb.width <= rb.x + rb.width + 1, `${width}px: Try now went off its row`);
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
