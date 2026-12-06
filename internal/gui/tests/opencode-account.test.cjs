// Run with Node's test runner and Playwright on the module path; see README.md.
// CorrectRoad on X (v0.1.5592): OpenCode signed in to an account sends
// Zen's free models the account's token, where magpie sent the Go key.
// An OpenCode provider's editor now has the OpenCode account: an ended
// sign-in says so, Sign in opens OpenCode's device page and shows the code
// to confirm there while magpie waits, and the editor then says whose
// account it is, with Sign out. No backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const PAGE = "https://opencode.ai/device?user_code=ABCD-EFGH";

const zen = (account) => ({
  id: "zen", name: "OpenCode Zen", icon: "opencode", preset: "opencode-zen", chat: "https://opencode.ai/zen/v1", responses: "https://opencode.ai/zen/v1", anthropic: "https://opencode.ai/zen", catalog: "opencode",
  models: [{ id: "deepseek-v4.1-flash-free", name: "DeepSeek V4.1 Flash Free", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…ab12" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
  opencodeAccount: account,
});

function serve(lang, posts, flow) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const account = () => (flow.out ? { signedIn: false } : flow.done ? { signedIn: true, email: "a@example.com", org: "Alpha" } : { signedIn: true, email: "a@example.com", org: "Alpha", ended: true });
  const list = () => ({ providers: [zen(account())], presets: [], excluded: [], gateway: { running: true, window: true } });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    // OpenCode's page, opened in a tab of its own: never the network
    if (url.host !== "magpie.test") {
      posts.push({ method: "TAB", path: url.href });
      return route.fulfill({ contentType: "text/html", body: "" });
    }
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(list());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/opencode/")) {
      const method = route.request().method();
      posts.push({ method, path: url.pathname });
      if (url.pathname === "/api/opencode/signin" && method === "POST") return json({ url: PAGE, code: "ABCD-EFGH" });
      if (url.pathname === "/api/opencode/signin") {
        // pending once, then approved
        flow.asked++;
        if (flow.asked > 1) flow.done = true;
        return json({ state: flow.done ? "done" : "pending" });
      }
      if (url.pathname === "/api/opencode/signout") { flow.out = true; return json(list()); }
      return json({});
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const words = {
  en: { label: "OpenCode account", ended: "OpenCode ended the sign-in: sign in again", signIn: "Sign in to OpenCode ↗", confirm: "Confirm code ABCD-EFGH in your browser…", as: "Signed in as a@example.com · Alpha", out: "Sign out" },
  zh: { label: "OpenCode 账号", ended: "OpenCode 已结束这次登录：请重新登录", signIn: "登录 OpenCode ↗", confirm: "请在浏览器里确认代码 ABCD-EFGH…", as: "已登录 a@example.com · Alpha", out: "退出登录" },
  "zh-TW": { label: "OpenCode 帳號", ended: "OpenCode 已結束這次登入：請重新登入", signIn: "登入 OpenCode ↗", confirm: "請在瀏覽器裡確認代碼 ABCD-EFGH…", as: "已登入 a@example.com · Alpha", out: "退出登入" },
  ja: { label: "OpenCode アカウント", ended: "OpenCode がサインインを終了しました：もう一度サインインしてください", signIn: "OpenCode にサインイン ↗", confirm: "ブラウザでコード ABCD-EFGH を確認してください…", as: "a@example.com · Alpha としてサインインしました", out: "サインアウト" },
  de: { label: "OpenCode-Konto", ended: "OpenCode hat die Anmeldung beendet: melde dich erneut an", signIn: "Bei OpenCode anmelden ↗", confirm: "Bestätige den Code ABCD-EFGH im Browser …", as: "Angemeldet als a@example.com · Alpha", out: "Abmelden" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const width of [900, 420]) {
      test(`${engine} ${lang} ${width}px: an OpenCode provider's editor signs in to the OpenCode account`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [];
        const flow = { asked: 0, done: false, out: false };
        await ctx.route("**/*", serve(lang, posts, flow));
        await page.goto("http://magpie.test/?view=providers&edit=zen");

        const box = page.locator(".editor .opencode-account");
        await box.waitFor();
        assert.ok(await page.locator(".editor").getByText(w.label, { exact: true }).count() > 0, "the field is named");
        // the Console ended the sign-in: said, and signed in again
        await box.getByText(w.ended, { exact: true }).waitFor();
        await box.getByRole("button", { name: w.signIn, exact: true }).click();
        // OpenCode's page opens in a tab of its own, and magpie shows the
        // code. The tab hides magpie's and Chromium stops its frames, which
        // Playwright's waits need: back to magpie, as the user comes back
        for (let i = 0; i < 50 && !posts.some((p) => p.method === "TAB"); i++) await page.waitForTimeout(50);
        await page.bringToFront();
        await box.getByText(w.confirm, { exact: true }).waitFor();
        assert.deepEqual(posts.slice(0, 2).map((p) => p.method + " " + p.path), ["POST /api/opencode/signin", "TAB " + PAGE]);
        // approved: whose account it is, and Sign out
        await box.getByText(w.as, { exact: true }).waitFor({ timeout: 15000 });
        const sb = await box.boundingBox();
        assert.ok(sb.x + sb.width <= width, "the sign-in fits the editor");
        assert.equal(await box.getByText(w.ended, { exact: true }).count(), 0);
        await box.getByRole("button", { name: w.out, exact: true }).click();
        await box.getByRole("button", { name: w.signIn, exact: true }).waitFor();
        assert.ok(posts.some((p) => p.method === "POST" && p.path === "/api/opencode/signout"), JSON.stringify(posts));
        assert.deepEqual(errors, []);
      });
    }
  }
}
