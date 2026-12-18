// Run with Node's test runner and Playwright on the module path; see README.md.
// A key's own Qwen AI platform sign-in (cxzlw on Discord: Qwen and Bailian
// Token Plan keys of two accounts in one provider, its one sign-in showing
// one account's usage). In a Qwen Token Plan provider with more than one
// key, a key's Change key box has an Advanced fold, shut until the key has
// its own: a link that starts the sign-in for that key (?ref= its id),
// approved in the browser, the fold saying magpie waits, with Cancel;
// approved, the fold says whose sign-in it is. A key with its own says so
// and Remove posts qianwen/{id}/signout with its ref. A click on the fold
// leaves the key's box open. A provider with one key has no fold. A card
// read with a key's own sign-in (signInKey) signs that key in from its
// notice. In every language, at a wide and a narrow window; nothing
// scrolls sideways. No backend, the API is faked here. MAGPIE_ASSETS runs
// it on other assets (the old ones, to see it fail).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const NONE = "this plan's usage is told only to a sign-in on the Qwen AI platform: sign in in Qwen Token Plan's settings";
const base = "https://token-plan.maas.qianwenaiapi.com";

const qwen = (many, flow) => ({
  id: "qwen-token-plan", name: "Qwen Token Plan", icon: "qwen-color", preset: "qwen-token-plan", chat: base + "/compatible-mode/v1", responses: "", anthropic: base + "/apps/anthropic", catalog: "",
  models: [{ id: "qwen3.6-plus", name: "Qwen3.6 Plus", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-sp-…one" }, balanceToken: { takes: false, set: false }, proxy: "",
  qianwenPlan: { signedIn: true, account: "a@example.com" },
  keyList: [
    { id: "aaaaaaaaaa", name: "Main", masked: "sk-sp-…one", on: true, active: true },
    ...(many ? [
      { id: "bbbbbbbbbb", name: "Team", masked: "sk-sp-…two", on: true, ...(flow.done ? { qianwen: { who: "b@example.com" } } : {}) },
      { id: "dddddddddd", name: "Other", masked: "sk-sp-…six", on: true, qianwen: { who: "d@example.com" } },
    ] : []),
  ],
});

function serve(lang, posts, many, flow) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const list = () => ({ providers: [qwen(many, flow)], presets: [], excluded: [], gateway: { running: true, window: true } });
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

// the words, in the page's language (i18n-keys holds every language to
// having them; a language here only checks they aren't English)
const words = (page) => page.evaluate(() => ({
  edit: t("Change key"), adv: t("Advanced"), signIn: t("Sign in to the Qwen AI platform ↗"), approve: t("Approve the sign-in in your browser…"),
  cancel: t("Cancel"), remove: t("Remove"), why: t("Sign in as the account this key belongs to: this key's plan usage is read with it"),
  b: t("Signed in as {user}", { user: "b@example.com" }), d: t("Signed in as {user}", { user: "d@example.com" }),
  cleared: t("{key}'s plan is read with the provider's sign-in", { key: "Other" }), done: t("Signed in to the Qwen AI platform"),
}));
const EN_WHY = "Sign in as the account this key belongs to: this key's plan usage is read with it";
const EN_CLEARED = "Other's plan is read with the provider's sign-in";

const sideways = (page) => page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1);
async function reach(page, row) {
  await page.mouse.move(200, 300);
  for (let i = 0; i < 30 && !(await row.evaluate((e) => e.getBoundingClientRect().bottom < innerHeight - 160)); i++) await page.mouse.wheel(0, 200);
  await page.waitForTimeout(200);
  await row.hover();
}
const until = async (page, f) => { for (let i = 0; i < 100 && !f(); i++) await page.waitForTimeout(50); };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 420]) {
      const launch = async (t, name, many = true) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [], flow = { approved: false, done: false };
        page.on("pageerror", (e) => errors.push(e.message));
        await ctx.route("**/*", serve(lang, posts, many, flow));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}.png`), fullPage: true });
          }
          await browser.close();
        });
        return { page, errors, posts, flow };
      };
      const open = async (t, name, id, many = true) => {
        const s = await launch(t, name, many);
        const { page } = s;
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Qwen Token Plan" }).first().click();
        const row = page.locator(`.acc[data-account-id="${id}"]`);
        await row.waitFor();
        await reach(page, row);
        const w = await words(page);
        if (lang !== "en") {
          assert.notEqual(w.why, EN_WHY, "the link's why isn't in the language");
          assert.notEqual(w.cleared, EN_CLEARED, "Remove's word isn't in the language");
        }
        await row.getByRole("button", { name: w.edit, exact: true }).click();
        await row.locator("input.key-value-in").waitFor();
        return { ...s, row, w };
      };

      test(`${engine} ${lang} ${width}px: a key's own Qwen AI platform sign-in, under Advanced`, async (t) => {
        const { page, errors, posts, flow, row, w } = await open(t, "qianwen-key", "bbbbbbbbbb");
        const fold = row.locator("details.key-qianwen");
        assert.equal((await fold.locator("summary").textContent()).trim(), w.adv);
        assert.equal(await fold.evaluate((d) => d.open), false, "the fold is open on a key with none");
        await fold.locator("summary").click();
        await page.waitForFunction(() => document.querySelector("details.key-qianwen")?.open);
        assert.equal(await row.locator("input.key-value-in").count(), 1, "the key's box closed on a click on Advanced");
        const go = fold.getByRole("button", { name: w.signIn, exact: true });
        assert.equal(await go.getAttribute("title"), w.why);
        assert(!(await sideways(page)), "the fold scrolls the page sideways");

        // the key's own sign-in: started with its ref, the platform's page
        // in the browser, the fold waiting with Cancel, the key's box open
        await go.click();
        await until(page, () => posts.some((p) => p.path.startsWith("TAB")));
        await page.bringToFront();
        assert.deepEqual(posts.slice(0, 2), [{ path: "POST /api/qianwen/qwen-token-plan/signin?ref=bbbbbbbbbb" }, { path: "TAB https://account.qianwenai.com/sso/OIDCAuth?auth_token=t1" }]);
        await fold.getByText(w.approve, { exact: true }).waitFor();
        assert.equal(await row.locator("input.key-value-in").count(), 1, "the key's box closed as the sign-in started");
        await fold.getByRole("button", { name: w.cancel, exact: true }).click();
        await until(page, () => posts.some((p) => p.path.includes("/cancel")));
        assert.ok(posts.some((p) => p.path === "POST /api/qianwen/qwen-token-plan/signin/cancel?ref=bbbbbbbbbb"), JSON.stringify(posts));
        await go.waitFor();

        // again, and approved: the fold says whose it is
        posts.length = 0;
        await go.click();
        await until(page, () => posts.some((p) => p.path.startsWith("TAB")));
        await page.bringToFront();
        flow.approved = true;
        await page.waitForFunction((n) => document.querySelector("#status")?.textContent.trim() === n, w.done, { timeout: 15000 });
        assert.ok(posts.some((p) => p.path === "GET /api/qianwen/qwen-token-plan/signin?ref=bbbbbbbbbb"), JSON.stringify(posts));
        assert.ok(!posts.some((p) => p.path.includes("/api/qianwen/") && !p.path.includes("ref=bbbbbbbbbb")), "the provider's own sign-in was asked: " + JSON.stringify(posts));
        const again = page.locator('.acc[data-account-id="bbbbbbbbbb"]');
        if (!(await again.locator("input.key-value-in").count())) {
          await reach(page, again);
          await again.getByRole("button", { name: w.edit, exact: true }).click();
        }
        const signed = again.locator("details.key-qianwen");
        await signed.locator(".state", { hasText: w.b }).waitFor();
        assert.equal(await signed.evaluate((d) => d.open), true);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a key signed in to the Qwen AI platform says whose, and Remove signs it out`, async (t) => {
        const { page, errors, posts, row, w } = await open(t, "qianwen-key-signed", "dddddddddd");
        const fold = row.locator("details.key-qianwen");
        assert.equal(await fold.evaluate((d) => d.open), true, "the fold is shut on a key with its own");
        assert.equal((await fold.locator(".state").textContent()).trim(), w.d);
        assert(!(await sideways(page)), "the fold scrolls the page sideways");
        await fold.getByRole("button", { name: w.remove, exact: true }).click();
        await until(page, () => posts.length);
        assert.deepEqual(posts, [{ path: "POST /api/qianwen/qwen-token-plan/signout", body: { ref: "dddddddddd" } }]);
        await page.waitForFunction((n) => document.querySelector("#status")?.textContent.trim() === n, w.cleared);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a Qwen Token Plan provider with one key has no sign-in fold`, async (t) => {
        const { page, errors, posts, row } = await open(t, "qianwen-key-one", "aaaaaaaaaa", false);
        assert.equal(await row.locator("details.key-qianwen").count(), 0);
        const field = row.locator("input.key-value-in");
        await field.fill("sk-sp-new");
        await field.press("Enter");
        await until(page, () => posts.length);
        assert.deepEqual(posts, [{ path: "POST /api/keys/replace", body: { id: "qwen-token-plan", ref: "aaaaaaaaaa", key: "sk-sp-new" } }]);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a card read with a key's own sign-in signs that key in`, async (t) => {
        const { page, errors, posts } = await launch(t, "qianwen-key-card");
        await page.goto("http://magpie.test/?view=usage");
        const go = page.locator('.subscription-card[data-provider="qwen-token-plan"] .subscription-error .quota-fix');
        await go.waitFor();
        const w = await words(page);
        await go.click();
        await until(page, () => posts.some((p) => p.path.startsWith("TAB")));
        await page.bringToFront();
        assert.deepEqual(posts.slice(0, 2), [{ path: "POST /api/qianwen/qwen-token-plan/signin?ref=bbbbbbbbbb" }, { path: "TAB https://account.qianwenai.com/sso/OIDCAuth?auth_token=t1" }]);
        await page.locator(".subscription-error .quota-fix", { hasText: w.approve }).waitFor();
        assert(!(await sideways(page)), "the card scrolls the page sideways");
        assert.deepEqual(errors, []);
      });
    }
  }
}
