// Run with Node's test runner and Playwright on the module path; see README.md.
// ErEbus on Discord: Pi's own ChatGPT login can be signed in to one of
// magpie's saved ChatGPT accounts, as Codex is switched between them. Where
// Pi is found, a saved account Codex isn't on offers "Use in Pi" under ⋯
// and posts login/pi; the one Pi uses shows it ticked on its line, with
// no Make first (Codex isn't switched to it) and no Access token only, and
// unticking posts login/pi-off. Where Pi isn't found, nothing offers it.
// In every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const account = (extra = {}) => ({
  id: "codex", name: "ChatGPT", icon: "openai", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  ...extra,
  account: {
    agent: "codex", agentName: "Codex", user: "live@example.com", plan: "plus", logins: [
      { user: "live@example.com", plan: "plus", active: true, on: true },
      { user: "spare@example.com", plan: "plus", on: true },
      { user: "pis@example.com", plan: "plus", on: true, pi: true },
    ],
  },
});

function serve(lang, posted, pi, extra = {}) {
  const providers = { providers: [account(extra)], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: pi ? [{ id: "pi", name: "Pi", path: "/test/pi", fields: [] }] : [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (route.request().method() === "POST" && (url.pathname.startsWith("/api/login/") || url.pathname.startsWith("/api/provider/"))) {
      const body = route.request().postDataJSON();
      posted.push([url.pathname, body]);
      if (url.pathname === "/api/provider/piautoswitch") providers.providers[0].piAutoSwitch = !!body.piAutoSwitch;
      if (url.pathname === "/api/provider/pipool") providers.providers[0].piPool = body.piPool || [];
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const f = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(f)];
    await route.fulfill({ body: await fs.readFile(f), contentType });
  };
}

const strings = [
  "Use in Pi",
  "Pi signs in to this account and renews it itself; Codex isn't switched to it meanwhile",
  "When Pi's ChatGPT account runs low, magpie signs Pi in to the next eligible account with room (skipping the one Codex holds). Takes effect on Pi's next turn.",
  "Pi candidate pool",
  "All available",
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"])) {
    const open = async (t, posted, pi = true, extra = {}) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 900, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posted, pi, extra));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "ChatGPT" }).click();
      await page.locator(".editor .acc").first().waitFor();
      const T = (s) => page.evaluate((s) => t(s), s);
      const row = (u) => page.locator(".editor .acc", { hasText: u });
      return { page, errors, T, row };
    };

    test(`${engine} ${lang}: a saved ChatGPT account is picked for Pi from its row`, async (t) => {
      const posted = [];
      const { page, errors, T, row } = await open(t, posted);
      const missing = await page.evaluate((ks) => ks.flatMap((k) => ["zh", "zh-TW", "ja", "de", "ko"].filter((l) => !I18N[l][k]).map((l) => l + ": " + k)), strings);
      assert.deepEqual(missing, [], "every string in every language");

      // the one Codex is on doesn't offer it; a spare does, under ⋯
      assert.equal(await row("live@example.com").locator(".acc-pi").count(), 0);
      const spare = row("spare@example.com");
      assert.equal(await spare.locator(".acc-line .acc-pi").count(), 0, "off, it waits under ⋯");
      await spare.locator(".acc-more").click();
      const tick = spare.locator(".acc-tools .acc-pi");
      assert.equal(await tick.locator("span").textContent(), await T("Use in Pi"));
      assert.equal(await tick.getAttribute("title"), await T(strings[1]));
      assert.equal(await tick.locator("input").isChecked(), false);
      // clicked, not check(): the fake's answer draws it unticked again
      await tick.locator("input").click();
      for (let i = 0; i < 100 && !posted.length; i++) await page.waitForTimeout(20);
      assert.deepEqual(posted[0], ["/api/login/pi", { agent: "codex", user: "spare@example.com" }]);

      // the one Pi uses: ticked on its line, no Make first, no Access token only
      const pis = row("pis@example.com");
      const on = pis.locator(".acc-line .acc-pi input");
      assert.equal(await on.isChecked(), true);
      assert.equal(await pis.getByRole("button", { name: await T("Make first") }).count(), 0, "no Make first");
      assert.equal(await pis.locator(".acc-access-only").count(), 0, "no Access token only");
      await on.click();
      for (let i = 0; i < 100 && posted.length < 2; i++) await page.waitForTimeout(20);
      assert.deepEqual(posted[1], ["/api/login/pi-off", { agent: "codex", user: "pis@example.com" }]);

      // Pi automatic rotation toggle + candidate pool chips
      const piBox = page.locator(".editor .pi-auto-switch");
      await piBox.waitFor();
      assert.equal(await piBox.locator(".pi-pool").count(), 0, "pool hidden while auto-switch is off");
      await piBox.locator(".lib-switch").click();
      await piBox.locator(".pi-pool").waitFor();
      assert.deepEqual(posted[2], ["/api/provider/piautoswitch", { id: "codex", piAutoSwitch: true }]);
      assert.equal(await piBox.locator(".pi-pool .chip").first().textContent(), await T("All available"));
      assert.equal(await piBox.locator(".pi-pool .chip").first().getAttribute("aria-pressed"), "true");
      await piBox.locator('.pi-pool .chip[data-user="spare@example.com"]').click();
      for (let i = 0; i < 100 && posted.length < 4; i++) await page.waitForTimeout(20);
      assert.deepEqual(posted[3], ["/api/provider/pipool", { id: "codex", piPool: ["spare@example.com"] }]);
      await piBox.locator(".pi-pool .chip").first().click();
      for (let i = 0; i < 100 && posted.length < 5; i++) await page.waitForTimeout(20);
      assert.deepEqual(posted[4], ["/api/provider/pipool", { id: "codex", piPool: [] }]);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: with no Pi found, nothing offers it`, async (t) => {
      const posted = [];
      const { page, errors, row } = await open(t, posted, false);
      const spare = row("spare@example.com");
      await spare.locator(".acc-more").click();
      await spare.locator(".acc-tools").first().waitFor();
      assert.equal(await spare.locator(".acc-pi").count(), 0);
      assert.equal(await page.locator(".editor .pi-auto-switch").count(), 0);
      assert.deepEqual(errors, []);
    });
  }
}
