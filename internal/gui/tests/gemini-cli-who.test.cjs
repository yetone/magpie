// Run with Node's test runner and Playwright on the module path; see README.md.
// Google no longer answers personal accounts on Gemini CLI's sign-in, and magpie
// said so only after Google had signed them in (River_WLan on X). The sheet now
// says whom it takes, and where a personal account goes, before anything opens:
// nothing is asked of the backend until "Sign in". Someone who has an account
// there already isn't told again. English and Chinese, Chromium and WebKit; the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const KEY = "Google answers only Code Assist Standard and Enterprise accounts here, no longer personal ones. For a personal account, use the Antigravity (agy TUI) plugin.";

function serve(lang, asked, had) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [
      { id: "openai", name: "OpenAI", icon: "openai", preset: "openai", models: [], agents: [], key: { set: true, masked: "sk-…ab12" } },
      ...(had ? [{ id: "gemini", name: "Gemini CLI", icon: "geminicli-color", models: [], agents: [], account: { agent: "gemini", user: "ada@corp.example", logins: [{ user: "ada@corp.example" }] } }] : []),
    ], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/signin") {
      asked.push(route.request().postDataJSON());
      return json({ id: "s1", agent: "gemini", state: "waiting", url: "https://accounts.google.com/o/oauth2/v2/auth" });
    }
    if (url.pathname.startsWith("/api/signin/")) return json({ id: "s1", agent: "gemini", state: "waiting" });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: { title: "Sign in to Gemini CLI", hint: KEY, go: "Sign in" },
  zh: { title: /Gemini CLI/, hint: "Google 在这里只为 Code Assist 标准版和企业版账号提供服务，不再支持个人账号。个人账号请用「Antigravity（agy TUI）」插件。", go: "登录" },
};

// where everything that can scroll stands
const scrolls = (page) => page.evaluate(() => [window.scrollX, window.scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop || e.scrollLeft).map((e) => e.scrollTop + "," + e.scrollLeft)].join("|"));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const open = async (t, lang, had, asked, errors) => {
    if (process.env.ARTIFACT_DIR) await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const page = await (await browser.newContext({ viewport: { width: 900, height: 800 }, reducedMotion: "reduce" })).newPage();
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}${had ? "-had" : ""}-gemini-cli-who.png`) });
      await browser.close();
    });
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve(lang, asked, had));
    await page.goto("http://magpie.test/?view=providers");
    await openAdd(page);
    const tile = page.locator('#addSheet .tile[data-pick="Gemini CLI"]');
    await tile.waitFor();
    return { page, tile };
  };
  const wait = async (page, asked) => { for (let i = 0; i < 100 && !asked.length; i++) await page.waitForTimeout(50); };

  for (const lang of ["en", "zh"]) {
    const w = L[lang];
    test(`${engine} ${lang}: Gemini CLI says whom Google answers before it signs in`, async (t) => {
      const asked = [], errors = [];
      const { page, tile } = await open(t, lang, false, asked, errors);
      const before = await scrolls(page);
      await tile.locator(".n").click();
      const box = page.locator("#addSheet .signing");
      await box.waitFor();
      assert.equal(await scrolls(page), before, "the click moved nothing");
      const title = await box.locator(".n").first().textContent();
      if (w.title instanceof RegExp) assert.match(title, w.title); else assert.equal(title, w.title);
      assert.ok((await box.locator(".s").allTextContents()).includes(w.hint), "it says whom it takes");
      assert.ok(await box.locator(".s", { hasText: w.hint }).isVisible());
      const over = await box.evaluate((b) => b.scrollWidth - b.clientWidth);
      assert.ok(over <= 1, "nothing sticks out of the sheet: " + over);
      assert.equal(asked.length, 0, "nothing asked before it is said");
      if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-says-gemini-cli-who.png`) });

      await box.getByRole("button", { name: w.go, exact: true }).click();
      await wait(page, asked);
      assert.equal(asked.length, 1);
      assert.equal(asked[0].agent, "gemini");
      const missing = await page.evaluate((k) => ["zh", "zh-TW", "ja", "de", "ko"].filter((l) => !I18N[l]?.[k]), KEY);
      assert.deepEqual(missing, [], "every language says it");
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: an account there already, and it isn't said again`, async (t) => {
    const asked = [], errors = [];
    const { page, tile } = await open(t, "en", true, asked, errors);
    await tile.locator(".n").click();
    await wait(page, asked);
    assert.equal(asked.length, 1, "it signs in at once");
    assert.equal(asked[0].agent, "gemini");
    assert.deepEqual(errors, []);
  });
}
