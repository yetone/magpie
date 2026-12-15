// Run with Node's test runner and Playwright on the module path; see README.md.
// A reading kept says why it stands in a line after its time, and that
// line is in the reader's language whenever magpie made the words
// (quotaWhy): an agy-tui account's row said 「截至 … · not read yet: magpie
// reads allowances only when you ask (for agy, refresh this account)」 in
// the Chinese GUI (CNYellowMaster on X), as did a reading kept that stands
// in for one still under way (errStillReading) and a signed-out account's.
// In the provider editor's account rows and in asOfText itself, in every
// language, at a narrow width too, in Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const A = "a@gmail.com", B = "b@gmail.com", C = "c@gmail.com";
// what each account's reading kept carries (readError), and the words it shows
const said = {
  // the reporter's: from a magpie before agy-tui's was a deferred read
  [A]: ["not read yet: magpie reads allowances only when you ask (for agy, refresh this account)", "Not read yet — magpie reads allowances only when you ask; refresh this card to read it"],
  [B]: ["still being read: this is the reading kept from before", "Still being read — this is the reading kept from before"],
  [C]: ["agy-tui's sign-in has expired; sign in again", "Signed out — choose Sign in again on this account under Providers"],
};

const row = {
  id: "agy-tui", name: "Antigravity", icon: "generic", chat: "plugin://agy-tui/v1", responses: "", anthropic: "", catalog: "", routing: "smart",
  models: [{ id: "m", name: "M", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {},
  account: { agent: "agy-tui", agentName: "Antigravity", user: A, builtin: "agy-tui",
    logins: [{ user: A, active: true, on: true }, { user: B, on: true }, { user: C, on: true }] },
};
const plugins = [{ id: "agy-tui", pid: "agy-tui", name: "Antigravity", icon: "generic", spec: "@magpie-community/opencode-agy-tui-auth", signedIn: true, models: 1, methods: [{ type: "oauth", label: "Sign in" }] }];

function server(lang, readAt) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json({ providers: [row], presets: [], excluded: [], gateway: { running: true, window: true }, plugins });
    if (url.pathname === "/api/login/usage") {
      const resetsAt = new Date(Date.now() + 72 * 3600e3).toISOString();
      const card = (user) => ({ plan: "Antigravity Pro", asOf: readAt, readError: said[user][0], windows: [{ name: "7 days", used: 40, resetsAt }] });
      return json({ [A]: card(A), [B]: card(B), [C]: card(C) });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: why a reading kept stands is said in the reader's language`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], readAt = new Date(Date.now() - 60e3).toISOString();
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", server(lang, readAt));
        await page.goto("http://magpie.test/?view=providers");
        await page.waitForFunction(() => typeof t === "function");
        const failed = await page.evaluate((at) => t("As of {when} — couldn't be read just now", { when: new Date(at).toLocaleString(intlLang()) }), readAt);

        await page.locator(".row.provider", { hasText: "Antigravity" }).first().click();
        for (const user of [A, B, C]) {
          const [raw, words] = said[user];
          const want = await page.evaluate((s) => t(s), words);
          if (lang !== "en") assert.notEqual(want, words, `${lang} has its own words for ${words}`);
          const line = page.locator(`.accts .acc[data-account-id="${user}"] .aq.stale .aq-asof`);
          await line.waitFor();
          assert.equal((await line.textContent()).trim(), failed + " · " + want, user);
          assert.equal(await page.evaluate(([at, why]) => asOfText({ asOf: at, readError: why }), [readAt, raw]), failed + " · " + want);
          const box = await line.boundingBox();
          assert.ok(box.x >= 0 && box.x + box.width <= width + 1, `${user}'s line fits across ${width}`);
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
