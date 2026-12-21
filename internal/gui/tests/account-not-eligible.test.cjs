// Run with Node's test runner and Playwright on the module path; see README.md.
// A ChatGPT API account OpenAI won't let share its plan says so in plain
// words (zyh6036 on X, 12-21: a ChatGPT Pro account signed in fine, and
// every model's test said only "403 · The ChatGPT user is not eligible for
// subscription sharing."). The Providers list names the account; the
// editor's row says "Not eligible for subscription sharing" with no time,
// OpenAI's words and what they mean in the reader's language beside it,
// Check again lifts it by the gateway's key, and Add as ChatGPT starts the
// ChatGPT sign-in, the way that account works. The model test's line says
// the same. The other account says nothing. It fits at 360px. In every
// language, zh's words checked as written.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
// internal/provider's SIWCNotEligibleHint, after OpenAI's words as the
// gateway keeps them (restAfterMarked)
const HINT = "OpenAI doesn't let this ChatGPT account share its plan through OpenAI's API. It's the account, not the sign-in: signing in again won't change it. Add the same account as the ChatGPT subscription instead";
const SAID = "The ChatGPT user is not eligible for subscription sharing.";
const ERROR = SAID + " — " + HINT;
const OK = "one@example.com", NOPE = "two@example.com", KEY = "chatgpt-api@two@example.com";
const fresh = (until) => ({
  id: "chatgpt-api", name: "ChatGPT API", icon: "", chat: "", responses: "https://api.openai.com/v1", anthropic: "", catalog: "",
  models: [{ id: "gpt-6.3-astra", name: "GPT-6.3 Astra", on: true }],
  agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: {
    agent: "chatgpt-api", agentName: "ChatGPT API", user: OK, plan: "pro",
    logins: [{ user: OK, active: true, on: true }, { user: NOPE, on: true }],
  },
  accountRests: {
    [NOPE]: [{ why: "restricted", status: 403, until, key: KEY, by: "ineligible", vendor: "OpenAI", error: ERROR }],
  },
});

function serve(lang, until, lifted, signins) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const providers = { providers: [fresh(until)], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/gateway/unrest") { lifted.push(JSON.parse(route.request().postData() || "{}")); return json({}); }
    if (url.pathname === "/api/signin") { signins.push(JSON.parse(route.request().postData() || "{}")); return json({ id: "s1", state: "waiting" }); }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/login/usage") return json({});
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",");
const ZH_HINT = "这个 ChatGPT 账号不符合 OpenAI 的订阅共享条件，不能通过 OpenAI 的 API 使用。这是账号本身的限制，不是登录失败，重新登录也不会改变。可改用「ChatGPT」订阅添加同一个账号";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: a ChatGPT API account OpenAI won't let share its plan says so, with Check again and Add as ChatGPT`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [900, 360]) {
        const until = new Date(Date.now() + 30 * 86400e3).toISOString(), lifted = [], signins = [];
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, until, lifted, signins));
        await page.goto("http://magpie.test/?view=providers");
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
        const hint = await tr(HINT);
        if (lang !== "en") assert.notEqual(hint, HINT, `${lang} says the hint in its own words`);
        if (lang === "zh") assert.equal(hint, ZH_HINT);

        // the model test's line: OpenAI's words, then what they mean
        assert.equal(await page.evaluate((e) => testSaid({ status: 403, error: e }), ERROR), `403 · ${SAID} — ${hint}`);

        // the list row names the account
        const listed = page.locator(".row.provider", { hasText: "ChatGPT API" }).first();
        const off = listed.locator(".sub .acct-off");
        await off.waitFor();
        assert.equal(await off.textContent(), await tr("{user} not eligible for subscription sharing", { user: NOPE }));
        if (lang === "zh") assert.equal(await off.textContent(), "two@example.com 不符合订阅共享条件");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `no sideways scroll on the list at ${width}px`);

        await listed.click();
        const row = (id) => page.locator(`.editor .accts .acc[data-account-id="${id}"]`);
        await row(NOPE).waitFor();
        const line = row(NOPE).locator(".key-rest-line");
        assert.equal(await line.count(), 1);
        assert.equal(await line.locator(".key-rest").textContent(), await tr("Not eligible for subscription sharing"));
        if (lang === "zh") assert.equal(await line.locator(".key-rest").textContent(), "不符合订阅共享条件");
        assert.ok(await line.locator(".key-rest.off").isVisible());
        assert.equal(await line.locator(".key-rest-why").first().textContent(), await tr("The gateway leaves this account out until you check it again or remove it."));
        assert.equal(await line.locator(".key-rest-said").textContent(), `${SAID} — ${hint}`);
        assert.equal(await line.locator(".key-unrest").textContent(), await tr("Check again"));
        const as = line.locator(".key-as-chatgpt");
        assert.equal(await as.textContent(), await tr("Add as ChatGPT"));
        if (lang === "zh") assert.equal(await as.textContent(), "改用「ChatGPT」添加");
        assert.ok(await as.isVisible());
        // the other account says nothing
        assert.equal(await row(OK).locator(".key-rest-line").count(), 0);
        const box = await row(NOPE).boundingBox(), lb = await line.boundingBox();
        assert.ok(lb.x >= box.x && lb.x + lb.width <= box.x + box.width + 1, `the line fits its row at ${width}px`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `no sideways scroll at ${width}px`);

        if (width === 900) {
          // Check again lifts it by the gateway's key
          await line.locator(".key-unrest").click();
          await page.waitForFunction(() => !document.querySelector(".editor .key-rest-line"));
          assert.deepEqual(lifted, [{ key: KEY }]);
        } else {
          // Add as ChatGPT starts the ChatGPT sign-in
          const asked = page.waitForRequest((r) => new URL(r.url()).pathname === "/api/signin");
          await as.click();
          assert.equal(JSON.parse((await asked).postData() || "{}").agent, "codex");
          assert.deepEqual(signins.map((b) => b.agent), ["codex"]);
          assert.deepEqual(lifted, []);
        }
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
