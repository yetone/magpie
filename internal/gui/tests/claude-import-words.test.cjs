// Run with Node's test runner and Playwright on the module path; see README.md.
// liukaybee on X: the Claude import sheet said "…认证文件（JSON）或 Claude
// Code's .credentials.json or claude-swap's export。", its {own} passed in
// English. Both lines are in the reader's language in every language, and
// the sheet says a setup-token can be pasted too.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function serve(lang, posted) {
  const providers = { providers: posted ? [{ id: "claude", name: "Claude", models: [], agents: [], fallback: [], headers: {}, keyList: [],
    account: { agent: "claude", agentName: "Claude Code", user: "old@example.com", logins: [{ user: "old@example.com", active: true, on: true }] } }] : [],
    presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/signin/import" && posted) {
      posted.push(route.request().postDataJSON());
      return json({ providers, results: [{ user: "new@example.com", status: "added" }] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

// #4789: the warning tells a renewable sign-in (the tool it came from is
// signed out) from a setup-token (never renewed, that tool keeps working)
const warning = {
  en: "A refresh token is renewed on first use, so the tool it came from must sign in again. A setup-token is never renewed: that tool keeps working.",
  zh: "带 refresh token 的登录在第一次使用时会续期，之后原工具需要重新登录。setup-token 从不续期，原工具仍可继续使用。",
  "zh-TW": "帶 refresh token 的登入在第一次使用時會續期，之後原工具需要重新登入。setup-token 從不續期，原工具仍可繼續使用。",
  ja: "refresh token のあるサインインは最初に使うときに更新され、その後は元のツールでもう一度サインインが必要です。setup-token は更新されないため、元のツールはそのまま使えます。",
  de: "Eine Anmeldung mit Refresh-Token wird beim ersten Gebrauch erneuert; danach muss sich das Tool, aus dem sie stammt, erneut anmelden. Ein setup-token wird nie erneuert: Das Ursprungs-Tool funktioniert weiter.",
};
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(warning)) for (const width of lang === "en" ? [380, 900] : [380]) {
    test(`${engine} ${lang} ${width}px: Claude import distinguishes setup-token reuse from refresh-token sign-out`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await browser.newPage({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const posted = [], errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posted));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Claude" }).click();
      const label = await page.evaluate(() => t("Import accounts from a file…"));
      await page.locator(".editor .accts .acc.add").filter({ hasText: label }).click();
      const box = page.locator(".signing.import"), note = box.locator(".tt > .s").nth(1);
      assert.equal(await note.innerText(), warning[lang], "the warning must distinguish a setup-token from a renewable sign-in");
      assert.equal(await box.locator(".import-access-only").count(), 0, "Claude does not offer Codex's access-only option");
      const setup = "sk-ant-oat01-fixture-setup-only";
      await box.locator("textarea").fill(setup);
      assert.equal(await note.innerText(), warning[lang]);
      await box.locator("button.primary").click();
      await box.locator(".results").waitFor();
      assert.deepEqual(posted, [{ agent: "claude", files: [setup] }]);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
      assert.deepEqual(errors, []);
    });
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the Claude import sheet's words are the reader's own`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      const page = await browser.newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=providers");
      await page.waitForFunction(() => typeof importSay === "function");
      // the sheet's words load with it (acctimport.js)
      const say = await page.evaluate(async () => { await import("./acctimport.js"); const s = importSheetSay("claude"); return { from: s.from, intro: s.intro }; });
      if (lang === "en") {
        assert.match(say.from, /Claude Code's \.credentials\.json or claude-swap's export/);
        assert.match(say.intro, /setup-token/);
      } else {
        for (const s of [say.from, say.intro]) assert.doesNotMatch(s, /Claude Code's|claude-swap's|'s export/, `${lang}: ${s}`);
        assert.match(say.intro, /claude setup-token/, lang);
      }
      assert.deepEqual(errors, [], lang);
      await page.close();
    }
  });
}
