// Run with Node's test runner and Playwright on the module path; see README.md.
// 噜噜噜~ on Discord: 用量用完的账号 被reset后 刷新用量，这个429提示不会直接消除。
// An account's "429 quota used up · resets …" comes with the providers, and
// its refresh read only its usage: the meters said 0% beside a 429 that the
// gateway had ended with that reading, until the page was opened again. The
// refresh reads what the gateway says of the account too. One it still
// says stays, as another account's does, and a row with none asks for
// nothing more than its usage.
// In every language, wide and in a phone's browser, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_GUI_ASSETS || path.resolve(__dirname, "../assets"));
const until = new Date(Date.now() + 48 * 3600e3).toISOString(), at = new Date(Date.now() - 3600e3).toISOString();
const SPENT = "Spent@example.com", STILL = "still@example.com", FINE = "fine@example.com";
const rest = (user) => ({ why: "quota", status: 429, until, at, key: "codex@" + user.toLowerCase() });
const codex = (ctl) => ({
  id: "codex", name: "ChatGPT", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "",
  models: [{ id: "gpt-6-luna", name: "GPT-6 Luna", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: {
    agent: "codex", agentName: "Codex", user: FINE, plan: "pro",
    logins: [FINE, SPENT, STILL].map((user) => ({ user, plan: "pro", active: user === FINE, on: true })),
  },
  accountRests: Object.fromEntries([SPENT, STILL].filter((u) => !ctl.ended.has(u)).map((u) => [u.toLowerCase(), [rest(u)]])),
});
const serve = (lang, web, ctl) => async (route) => {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${web}};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
  if (url.pathname === "/api/providers") { ctl.providers++; return json({ providers: [codex(ctl)], presets: [], excluded: [], gateway: { running: true, window: true } }); }
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname === "/api/login/usage") return json(Object.fromEntries([FINE, SPENT, STILL].map((u) => [u, { windows: [{ name: "7d", used: ctl.used[u], limit: 100 }] }])));
  if (url.pathname === "/api/usage/quotas/refresh") {
    const user = url.searchParams.get("user");
    // the spent account's week was started again; the other's was not
    if (user === SPENT) { ctl.used[user] = 0; ctl.ended.add(user); }
    return json([{ provider: "codex", user, windows: [{ name: "7d", used: ctl.used[user], limit: 100 }] }]);
  }
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
};

for (const [engine, browserType] of [["chromium", chromium], ["webkit", webkit]]) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) test(`${engine} ${lang}: an account's refresh takes a 429 the reading ended off its row`, async (t) => {
    const browser = await browserType.launch();
    t.after(() => browser.close());
    for (const [web, width] of [[false, 1100], [true, 420]]) {
      const where = `${lang} ${width}`;
      const ctl = { used: { [FINE]: 12, [SPENT]: 100, [STILL]: 100 }, ended: new Set(), providers: 0 };
      const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, web, ctl));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "ChatGPT" }).first().click();
      const row = (u) => page.locator(`.editor .accts .acc[data-account-id="${u}"]`);
      const read = async (u) => {
        await row(u).locator(".quota-refresh").click();
        await page.waitForFunction(() => !document.querySelector(".editor .quota-refresh.busy"));
      };
      await row(SPENT).locator(".aq-w").waitFor();
      assert.match(await row(SPENT).locator(".key-rest").innerText(), /429/, `${where}: the spent account doesn't say its 429`);
      assert.equal(await row(STILL).locator(".key-rest").count(), 1);

      // the reading that ended it takes it off
      await read(SPENT);
      assert.match(await row(SPENT).locator(".aq-w b").innerText(), /\b(0|100)\s?%/, where);
      assert.equal(await row(SPENT).locator(".key-rest-line").count(), 0, `${where}: refreshed, the account still says its 429`);
      assert.equal(await row(STILL).locator(".key-rest").count(), 1, `${where}: another account's 429 went with it`);

      // one the gateway still says stays
      await read(STILL);
      assert.equal(await row(STILL).locator(".key-rest").count(), 1, `${where}: a 429 that stands went`);

      // a row that says none asks for its usage alone
      const asked = ctl.providers;
      await read(FINE);
      assert.equal(ctl.providers, asked, `${where}: a row with no 429 read the providers again`);
      assert.deepEqual(errors, []);
      await page.close();
    }
  });
}
