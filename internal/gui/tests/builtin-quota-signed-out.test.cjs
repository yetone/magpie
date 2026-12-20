// Run with Node's test runner and Playwright on the module path; see README.md.
// LhLvc on X: a built-in subscription account (Codex) whose allowance read
// reports "sign-in has expired" while /api/providers has not marked l.lapsed
// showed "Signed out — choose Sign in again on this account under Providers"
// on its allowance line without rendering the Sign in again button. Both
// Codex and Claude built-in rows now show Sign in again (and accessOnly rows
// show Import again) whenever the allowance read matches SIGN_IN_GONE, while
// an unrelated allowance error leaves the normal controls alone.
// Chromium and WebKit, 420 and 1100 wide, every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const EXPIRED = "spare@example.com's sign-in has expired — sign in again";

const codex = (logins) => ({
  id: "codex", name: "Codex", icon: "openai", chat: "", responses: "https://chatgpt.com/backend-api/codex", anthropic: "", catalog: "",
  models: [{ id: "gpt-6.2-sol", name: "GPT-6.2 Sol", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {},
  account: { agent: "codex", agentName: "Codex", agentIcon: "openai", builtin: true, user: logins[0].user, plan: "Plus", logins },
});

const claude = (logins) => ({
  id: "claude", name: "Claude", icon: "claude", chat: "", responses: "", anthropic: "https://api.anthropic.com", catalog: "",
  models: [{ id: "claude-sonnet-5-5", name: "Claude Sonnet 5.5", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {},
  account: { agent: "claude", agentName: "Claude", agentIcon: "claude", builtin: true, user: logins[0].user, plan: "Pro", logins },
});

function serve(lang, list, usageByAgent, posts) {
  const providers = () => ({ providers: list, presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [], onPlugins: [] });
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/login/usage") return json(usageByAgent[url.searchParams.get("agent")] || {});
    if (url.pathname === "/api/update/using") return json({});
    if (route.request().method() === "POST") {
      const body = route.request().postDataJSON();
      posts.push({ path: url.pathname, body });
      if (url.pathname === "/api/signin") return json({ id: "s1", agent: body.agent, state: "waiting", url: "https://auth.example.test/authorize" });
      return json(providers());
    }
    if (url.pathname.startsWith("/api/signin/")) return json({ id: "s1", agent: "codex", state: "waiting", url: "https://auth.example.test/authorize" });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const W = {
  en: { required: "Sign-in required", again: "Sign in again", remove: "Remove", expired: "Access expired", importAgain: "Import again", makeFirst: "Make first", reason: "Signed out — choose Sign in again on this account under Providers" },
  zh: { required: "需要重新登录", again: "重新登录", remove: "移除", expired: "访问令牌已过期", importAgain: "重新导入", makeFirst: "设为首选", reason: "已退出登录 — 请在「供应商」中此账号上选择「重新登录」" },
  "zh-TW": { required: "需要重新登入", again: "重新登入", remove: "移除", expired: "存取權杖已過期", importAgain: "重新匯入", makeFirst: "設為首選", reason: "已登出 — 請在「供應商」中此帳號上選擇「重新登入」" },
  ja: { required: "サインインが必要です", again: "再度サインイン", remove: "削除", expired: "アクセストークン期限切れ", importAgain: "再インポート", makeFirst: "最初にする", reason: "サインアウトされました — 「プロバイダ」でこのアカウントの「再度サインイン」を選んでください" },
  de: { required: "Anmeldung erforderlich", again: "Erneut anmelden", remove: "Entfernen", expired: "Zugriff abgelaufen", importAgain: "Erneut importieren", makeFirst: "An erste Stelle setzen", reason: "Abgemeldet – wählen Sie unter „Anbieter“ bei diesem Konto „Erneut anmelden“" },
};

const overlap = (a, b) => a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": built-in account whose allowance read says expired shows Sign in again", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(W)) {
      const w = W[lang];
      for (const width of [420, 1100]) {
        await t.test(`${lang} ${width}`, async () => {
          const posts = [];
          const list = [
            codex([
              { user: "main@example.com", plan: "Plus", active: true, on: true },
              { user: "spare@example.com", plan: "Plus", on: true },
              { user: "token@example.com", plan: "Plus", on: true, accessOnly: true },
              { user: "neterr@example.com", plan: "Plus", on: true },
            ]),
            claude([
              { user: "main@example.com", plan: "Pro", active: true, on: true },
              { user: "stale@example.com", plan: "Pro", on: true },
            ]),
          ];
          const usage = {
            codex: {
              "spare@example.com": { error: EXPIRED, windows: [], until: "2027-01-04T00:00:00Z" },
              "token@example.com": { error: "token@example.com's sign-in has expired — sign in again", windows: [] },
              "neterr@example.com": { error: "upstream 502 bad gateway", windows: [] },
            },
            claude: {
              "stale@example.com": { error: "stale@example.com's sign-in has expired — sign in again", windows: [] },
            },
          };
          const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, list, usage, posts));
          await page.goto("http://magpie.test/?view=providers");

          // 1. Codex: spare@example.com has Sign in again and Remove without l.lapsed
          await page.locator(".row.provider", { hasText: "Codex" }).click();
          const spare = page.locator(".accts .acc", { hasText: "spare@example.com" });
          await spare.locator(".using", { hasText: w.required }).waitFor();
          const again = spare.getByRole("button", { name: w.again, exact: true });
          const rm = spare.getByRole("button", { name: w.remove, exact: true });
          assert.equal(await again.count(), 1, "Sign in again missing on Codex expired row");
          assert.equal(await rm.count(), 1, "Remove missing on Codex expired row");
          const aq = spare.locator(".aq .aq-none");
          await aq.waitFor();
          assert.equal(await aq.innerText(), w.reason);
          const box = await spare.boundingBox(), line = await aq.boundingBox();
          for (const b of [again, rm]) {
            await b.scrollIntoViewIfNeeded();
            assert.ok(await b.isVisible());
            const r = await b.boundingBox();
            assert.ok(!overlap(r, line), "button overlaps quota reason");
            assert.ok(r.x >= box.x - 1 && r.x + r.width <= box.x + box.width + 1, "button overflows row");
          }

          // 2. Codex accessOnly: shows Access expired + Import again
          const tok = page.locator(".accts .acc", { hasText: "token@example.com" });
          await tok.locator(".using", { hasText: w.expired }).waitFor();
          assert.equal(await tok.getByRole("button", { name: w.importAgain, exact: true }).count(), 1);

          // 3. Codex transient 502 error: NOT treated as signed out
          const net = page.locator(".accts .acc", { hasText: "neterr@example.com" });
          assert.equal(await net.getByRole("button", { name: w.again, exact: true }).count(), 0);
          assert.equal(await net.getByRole("button", { name: w.makeFirst, exact: true }).count(), 1);

          // Clicking Sign in again starts Codex sign-in for spare@example.com
          await again.click();
          // it asks where first, as Add another does (噜噜噜~ on Discord)
          const where = page.locator(".accts .signing button.primary");
          await where.waitFor();
          assert.equal(posts.filter((p) => p.path === "/api/signin").length, 0, "nothing starts before the answer");
          await where.click();
          for (let i = 0; i < 50 && !posts.some((p) => p.path === "/api/signin"); i++) await page.waitForTimeout(50);
          assert.deepEqual(posts.filter((p) => p.path === "/api/signin").map((p) => { const { proxy, ...b } = p.body; return b; }), [{ agent: "codex", user: "spare@example.com" }]);

          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth) <= width, true, "horizontal overflow");
          assert.deepEqual(errors, []);
          await page.context().close();

          // 4. Claude: stale@example.com also shows Sign in again in a clean view
          const page2 = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
          page2.setDefaultTimeout(5000);
          page2.setDefaultNavigationTimeout(60000);
          const errors2 = [];
          page2.on("pageerror", (e) => errors2.push(e.message));
          await page2.route("**/*", serve(lang, list, usage, []));
          await page2.goto("http://magpie.test/?view=providers");
          await page2.locator(".row.provider", { hasText: "Claude" }).click();
          const stale = page2.locator(".accts .acc", { hasText: "stale@example.com" });
          await stale.locator(".using", { hasText: w.required }).waitFor();
          assert.equal(await stale.getByRole("button", { name: w.again, exact: true }).count(), 1);
          assert.deepEqual(errors2, []);
          await page2.context().close();
        });
      }
    }
  });
}
