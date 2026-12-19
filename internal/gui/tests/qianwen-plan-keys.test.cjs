// Run with Node's test runner and Playwright on the module path; see README.md.
// A Qwen or Bailian Token Plan provider's keys, each with its own sign-in,
// in the editor's Token Plan allowances field itself (cxzlw on Discord: the
// per-key sign-in was only in each key's Change key › Advanced, and they
// didn't find it). With more than one key the field lists every key under
// the provider's sign-in: a key with its own says whose, with Sign out
// posting qianwen/{id}/signout with its ref; a key without has the sign-in
// link (?ref= its id), which says magpie waits, with Cancel, and once
// approved says whose. With one key the field has no key rows. A Bailian
// plan's hint says it is the Qwen AI platform's plan, a Qwen plan's the
// old hint. In every language, both engines, a wide and a narrow window;
// nothing scrolls sideways. No backend, the API is faked here.
// MAGPIE_ASSETS runs it on other assets (the old ones, to see it fail).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const NONE = "this plan's usage is told only to a sign-in on the Qwen AI platform: sign in in Qwen Token Plan's settings";
const base = "https://token-plan.maas.qianwenaiapi.com";

const qwen = (many, flow, bailian) => ({
  id: "qwen-token-plan", name: "Qwen Token Plan", icon: "qwen-color", preset: "qwen-token-plan", chat: base + "/compatible-mode/v1", responses: "", anthropic: base + "/apps/anthropic", catalog: "",
  models: [{ id: "qwen3.6-plus", name: "Qwen3.6 Plus", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-sp-…one" }, balanceToken: { takes: false, set: false }, proxy: "",
  qianwenPlan: { signedIn: true, account: "a@example.com", ...(bailian ? { bailian: true } : {}) },
  keyList: [
    { id: "aaaaaaaaaa", name: "Main", masked: "sk-sp-…one", on: true, active: true },
    ...(many ? [
      { id: "bbbbbbbbbb", name: "Team", masked: "sk-sp-…two", on: true, ...(flow.done ? { qianwen: { who: "b@example.com" } } : {}) },
      { id: "dddddddddd", name: "Other", masked: "sk-sp-…six", on: true, qianwen: { who: "d@example.com" } },
    ] : []),
  ],
});

function serve(lang, posts, many, flow, bailian) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const list = () => ({ providers: [qwen(many, flow, bailian)], presets: [], excluded: [], gateway: { running: true, window: true } });
  const card = { provider: "qwen-token-plan", name: "Qwen Token Plan", icon: "qwen-color", plan: "Token Plan", user: "Team", key: "bbbbbbbbbb", signInKey: "bbbbbbbbbb", error: NONE, needsAccessKey: true, windows: [] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    // the platform's page, opened in a tab of its own: never the network
    if (url.host !== "magpie.test") {
      posts.push({ path: "TAB " + url.href });
      return route.fulfill({ contentType: "text/html", body: "" });
    }
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(list());
    if (url.pathname === "/api/usage/quotas") return json([card]);
    if (url.pathname === "/api/usage/quotas/refresh") return json([card]);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/qianwen/") || url.pathname.startsWith("/api/keys/")) {
      const method = route.request().method();
      const body = method === "POST" ? JSON.parse(route.request().postData() || "{}") : null;
      posts.push({ path: method + " " + url.pathname + url.search, ...(body && Object.keys(body).length ? { body } : {}) });
      if (url.pathname.endsWith("/signin") && method === "POST") return json({ url: "https://account.qianwenai.com/sso/OIDCAuth?auth_token=t1" });
      if (url.pathname.endsWith("/signin")) {
        // pending until the test approves it
        return json({ state: flow.approved ? (flow.done = true, "done") : "pending" });
      }
      if (url.pathname.endsWith("/signin/cancel")) return route.fulfill({ status: 204, body: "" });
      return json(list());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const words = (page) => page.evaluate(() => ({
  signIn: t("Sign in to the Qwen AI platform ↗"), approve: t("Approve the sign-in in your browser…"), cancel: t("Cancel"), out: t("Sign out"),
  b: t("Signed in as {user}", { user: "b@example.com" }), d: t("Signed in as {user}", { user: "d@example.com" }),
  qwen: t("The plan's usage is told only to a sign-in on the Qwen AI platform. magpie keeps it for this and nothing else."),
  bailian: t("Give the Alibaba Cloud account's AccessKey under Advanced and the plan's usage is read from Bailian's console, as Alibaba's own bl CLI reads it. Or sign in to the Qwen AI platform: in Beijing it is the same service. magpie uses either only to read usage."),
}));
const EN_BAILIAN = "Give the Alibaba Cloud account's AccessKey under Advanced and the plan's usage is read from Bailian's console, as Alibaba's own bl CLI reads it. Or sign in to the Qwen AI platform: in Beijing it is the same service. magpie uses either only to read usage.";
const sideways = (page) => page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1);
const until = async (page, f) => { for (let i = 0; i < 100 && !f(); i++) await page.waitForTimeout(50); };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 420]) {
      const open = async (t, name, many = true, bailian = false) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [], flow = { approved: false, done: false };
        page.on("pageerror", (e) => errors.push(e.message));
        await ctx.route("**/*", serve(lang, posts, many, flow, bailian));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}.png`), fullPage: true });
          }
          await browser.close();
        });
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Qwen Token Plan" }).first().click();
        const plan = page.locator(".editor .stepplan").first();
        await plan.waitFor();
        await plan.scrollIntoViewIfNeeded();
        const w = await words(page);
        if (lang !== "en") assert.notEqual(w.bailian, EN_BAILIAN, "the Bailian hint isn't in the language");
        return { page, errors, posts, flow, plan, w };
      };
      const hint = (plan) => plan.evaluate((e) => e.parentElement.querySelector(":scope > .hint.expl")?.textContent || "");

      test(`${engine} ${lang} ${width}px: each key's own Qwen AI platform sign-in, in the plan's field`, async (t) => {
        const { page, errors, posts, flow, plan, w } = await open(t, "qianwen-plan-keys");
        const rows = plan.locator(".qw-key");
        assert.equal(await rows.count(), 3);
        assert.equal(await hint(plan), w.qwen);
        const team = rows.nth(1), other = rows.nth(2);
        assert.match(await rows.nth(0).textContent(), /Main/);
        assert.equal(await rows.nth(0).getByRole("button", { name: w.signIn }).count(), 1);
        assert.match(await other.textContent(), /Other/);
        assert.ok((await other.textContent()).includes(w.d), "Other's own sign-in isn't said");
        // Team signs in, cancels, signs in again and is approved
        await team.getByRole("button", { name: w.signIn }).click();
        await until(page, () => posts.some((p) => p.path.startsWith("TAB")));
        await page.bringToFront();
        assert.deepEqual(posts.slice(0, 2), [{ path: "POST /api/qianwen/qwen-token-plan/signin?ref=bbbbbbbbbb" }, { path: "TAB https://account.qianwenai.com/sso/OIDCAuth?auth_token=t1" }]);
        await team.locator(".state", { hasText: w.approve }).waitFor();
        await team.getByRole("button", { name: w.cancel, exact: true }).click();
        await team.getByRole("button", { name: w.signIn }).waitFor();
        assert.ok(posts.some((p) => p.path === "POST /api/qianwen/qwen-token-plan/signin/cancel?ref=bbbbbbbbbb"), "Cancel didn't cancel the key's sign-in");
        await team.getByRole("button", { name: w.signIn }).click();
        await team.locator(".state", { hasText: w.approve }).waitFor();
        flow.approved = true;
        // a 1.5s poll, the list read again and the page drawn: on a busy
        // machine more than the default wait (8s seen at load 83 on mote)
        await page.locator(".editor .stepplan .qw-key", { hasText: w.b }).waitFor({ timeout: 30000 });
        assert.ok(!posts.some((p) => p.path.includes("/api/qianwen/") && p.path.includes("signin") && !p.path.includes("ref=bbbbbbbbbb")), "the provider's own sign-in was asked for");
        // Other signs out with its ref
        posts.length = 0;
        await page.locator(".editor .stepplan .qw-key", { hasText: w.d }).getByRole("button", { name: w.out, exact: true }).click();
        await until(page, () => posts.length);
        assert.deepEqual(posts, [{ path: "POST /api/qianwen/qwen-token-plan/signout", body: { ref: "dddddddddd" } }]);
        assert(!(await sideways(page)), "the field scrolls the page sideways");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: one key has no key rows, and a Bailian plan says it is the Qwen AI platform's`, async (t) => {
        const { page, errors, plan, w } = await open(t, "qianwen-plan-one", false, true);
        assert.equal(await plan.locator(".qw-key").count(), 0);
        assert.equal(await hint(plan), w.bailian);
        assert(!(await sideways(page)), "the field scrolls the page sideways");
        assert.deepEqual(errors, []);
      });
    }
  }
}
