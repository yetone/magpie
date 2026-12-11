// Run with Node's test runner and Playwright on the module path; see README.md.
// visamzh on X: in ChatGPT's provider editor, Resets and Warm up kept
// listing accounts removed long ago, with nothing there to clear them. The
// rows were every signed-in account and every account a switch or an own
// time was ever saved for. Now they are the accounts there are
// (codexUsers): one whose switch and time are still saved from before is
// not listed, and an account removed from the editor leaves both lists at
// once (the app reads the settings again; the backend drops what was set
// for it). Five languages, 1100 and 420 wide, both engines; the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, openProvPrefs, recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const me = "me@example.com", work = "work@example.com", gone = "gone@example.com";

function serve(lang, posts) {
  let logins = [{ user: me, plan: "PLUS", active: true, on: true }, { user: work, plan: "PRO", on: true }];
  const providers = () => ({
    providers: [{
      id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "smart",
      models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
      account: { agent: "codex", agentName: "Codex", agentIcon: "codex-color", user: me, plan: "PLUS", logins },
    }],
    presets: [], excluded: [], gateway: { running: true, window: true },
  });
  // gone@ was removed before its switch and time went with it: still saved
  let settings = {
    theme: "light", lang, currency: "usd", version: "0.1.900", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    codexWarmup: "", codexWarmAt: "06:00", codexUsers: [me, work],
    codexAutoReset: [me, work, gone], codexAutoResetOnly: { [gone]: "week" },
    codexWarmAtOf: { [me]: "07:00", [work]: "11:00", [gone]: "09:00" },
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: settings.fx });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/login/forget") {
      const { user } = req.postDataJSON();
      posts.push(user);
      // as provider.ForgetLogin now does: what was set for it goes too
      const u = user.toLowerCase(), of = { ...settings.codexWarmAtOf };
      delete of[u];
      logins = logins.filter((l) => l.user !== user);
      settings = { ...settings, codexUsers: settings.codexUsers.filter((x) => x !== u), codexAutoReset: settings.codexAutoReset.filter((x) => x !== u), codexWarmAtOf: of };
      return json(providers());
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// who each list has a row for
const listed = (page) => page.evaluate(() => ({
  resets: [...document.querySelectorAll(".editor .prov-prefs .ar-own")].map((r) => r.dataset.user),
  warm: [...document.querySelectorAll(".editor .prov-prefs .warm-own")].map((r) => r.dataset.user),
}));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: Codex's Resets and Warm up list the accounts there are, and a removed one leaves them`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-codex-removed-account-rows.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", serve(lang, posts));
        await watchSettingsReads(page);
        await openProvPrefs(page, "codex");
        await settingsDrawn(page);
        await page.locator(`.editor .prov-prefs .ar-own[data-user="${work}"]`).waitFor();

        assert.deepEqual(await listed(page), { resets: [me, work], warm: [me, work] }, "the accounts there are, not the one saved from before");
        assert.equal(await page.locator(".editor .prov-prefs").filter({ hasText: gone }).count(), 0, "the removed account is nowhere in the editor's settings");

        // work@ removed from the editor's accounts
        const remove = await page.evaluate(() => t("Remove"));
        const row = page.locator(".editor .acc", { hasText: work });
        await row.hover();
        if (await row.locator(".acc-more").count()) await row.locator(".acc-more").click();
        await row.getByRole("button", { name: remove, exact: true }).click();
        await page.locator("dialog.action-confirm[open]").getByRole("button", { name: remove, exact: true }).click();
        await page.waitForFunction((work) => !document.querySelector(`.editor .prov-prefs .ar-own[data-user="${work}"]`), work);
        assert.deepEqual(posts, [work]);
        await settingsDrawn(page);
        // me@ keeps its own time, so its Warm up row stays alone
        assert.deepEqual(await listed(page), { resets: [me], warm: [me] }, "the removed account left both lists");
        assert.equal(await page.locator(".editor .prov-prefs").filter({ hasText: work }).count(), 0, "nothing of it is left in the editor's settings");
        assert.deepEqual(errors, []);
      });
    }
  }
}
