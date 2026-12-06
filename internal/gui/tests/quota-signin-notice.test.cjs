// Run with Node's test runner and Playwright on the module path; see README.md.
// A plan whose usage is told only to a web sign-in has it one click from
// its card's notice (@Mon01759765219 on X: the tray panel's 「需要登录千问
// AI 平台」 could not be clicked; only the editor's small link signed in).
// In the tray panel, its cards in full and Minimal, the notice's own words
// are the button, to a click and to the keyboard: a Qwen AI platform
// plan's starts its sign-in there (the platform's page in the browser,
// the notice waiting on the approval, the card read again after), and a
// Baidu Cloud console's or StepFun's, brought by a bookmarklet in the
// editor, opens that provider's editor in the main window. On the Usage
// page those two get Open settings, to the editor itself, not Advanced.
// A notice no web sign-in fixes stays text. In every language, Chromium
// and WebKit. MAGPIE_ASSETS runs it on other assets (the old ones, to see
// it fail).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
// the providers' own words (qianwen_plan.go, qianfan_plan.go, stepfun_plan.go,
// volc_plan.go)
const QWEN = "this plan's usage is told only to a sign-in on the Qwen AI platform: sign in in Qwen Token Plan's settings";
const BAIDU = "signed out of the Baidu Cloud console: sign in again in the provider's settings";
const STEP = "StepFun didn't tell this key its Step Plan: sign in to StepFun in the provider's settings";
const KEY = "this plan's usage is read with the account's access key: give its AccessKey ID and Secret in the provider's settings";
const card = (provider, name, error, more = {}) => ({ provider, name, icon: "generic", plan: "Token Plan", error, windows: [], ...more });
const quotas = [
  card("qwen-token-plan", "Qwen Token Plan", QWEN, { needsAccessKey: true }),
  card("qianfan-plan", "Baidu Qianfan", BAIDU),
  card("stepfun-plan", "StepFun Step Plan", STEP),
  card("volc-plan", "Volcengine Plan", KEY, { needsAccessKey: true }),
];

// each card's provider, as the list has it
const provider = (q) => ({
  id: q.provider, name: q.name, icon: "generic", chat: "https://" + q.provider + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  host: q.provider + ".example.com", models: [], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…1" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
});

function serve(lang, posts, flow, panel) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    // the platform's page, opened in a tab of its own: never the network
    if (url.host !== "magpie.test") {
      posts.push("TAB " + url.href);
      return route.fulfill({ contentType: "text/html", body: "" });
    }
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${!panel}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: quotas.map(provider), presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas/refresh") {
      posts.push("POST " + url.pathname + url.search);
      return json([flow.done ? { ...quotas[0], error: "", needsAccessKey: false, windows: [{ name: "5 hours", used: 12 }] } : quotas[0]]);
    }
    if (url.pathname.startsWith("/api/qianwen/")) {
      const method = route.request().method();
      posts.push(method + " " + url.pathname);
      if (url.pathname.endsWith("/signin") && method === "POST") return json({ url: "https://account.qianwenai.com/sso/OIDCAuth?auth_token=t1" });
      if (url.pathname.endsWith("/signin")) {
        // pending once, then approved
        if (++flow.asked > 1) flow.done = true;
        return json({ state: flow.done ? "done" : "pending" });
      }
      return json({});
    }
    // the panel has magpie open the platform's page in the browser
    if (url.pathname === "/api/open") {
      posts.push("TAB " + route.request().postDataJSON().url);
      return json({});
    }
    if (url.pathname === "/api/window/main") {
      posts.push("POST " + url.pathname + url.search);
      return json({});
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const words = {
  en: { qwen: "This plan's usage needs a sign-in to the Qwen AI platform", approve: "Approve the sign-in in your browser…", open: "Open settings" },
  zh: { qwen: "这个套餐的用量需要登录千问 AI 平台", approve: "请在浏览器里批准登录…", open: "打开设置" },
  "zh-TW": { qwen: "這個方案的用量需要登入千問 AI 平台", approve: "請在瀏覽器裡核准登入…", open: "開啟設定" },
  ja: { qwen: "このプランの利用量には Qwen AI プラットフォームへのサインインが必要です", approve: "ブラウザでサインインを承認してください…", open: "設定を開く" },
  de: { qwen: "Die Nutzung dieses Plans braucht eine Anmeldung bei der Qwen-AI-Plattform", approve: "Bestätige die Anmeldung im Browser …", open: "Einstellungen öffnen" },
};
const waitFor = async (page, posts, what) => {
  for (let i = 0; i < 100 && !posts.includes(what); i++) await page.waitForTimeout(50);
  assert.ok(posts.includes(what), what + " in " + JSON.stringify(posts));
};

async function open(t, engine, lang, url, compact) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const ctx = await browser.newContext({ viewport: { width: url.includes("panel") ? 360 : 900, height: 800 }, reducedMotion: "reduce" });
  if (compact) await ctx.addInitScript(() => localStorage.setItem("magpie.panelCompact", "true"));
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], posts = [], flow = { asked: 0, done: false };
  page.on("pageerror", (e) => errors.push(e.message));
  await ctx.route("**/*", serve(lang, posts, flow, url.includes("panel")));
  await page.goto(url);
  return { page, errors, posts };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const compact of [false, true]) {
      test(`${engine} ${lang} panel${compact ? " Minimal" : ""}: a plan's sign-in notice is its button`, async (t) => {
        const { page, errors, posts } = await open(t, engine, lang, "http://magpie.test/?mode=panel", compact);
        await page.locator('#ptabs [data-ptab="usage"]').click();
        const notice = (id) => page.locator(`.pq-group[data-provider="${id}"] .pq-card .pq-sub.err` + (compact ? "" : " .pq-say"));
        // each made a button once quotafix.js is in
        for (const id of ["qwen-token-plan", "qianfan-plan", "stepfun-plan"]) await page.locator(`.pq-group[data-provider="${id}"] [role="button"].pq-fix`).waitFor();
        // an access key is no web sign-in: its notice stays text
        await notice("volc-plan").waitFor();
        assert.equal(await page.locator('.pq-group[data-provider="volc-plan"] .pq-fix').count(), 0);

        // Baidu's and StepFun's open the provider's editor in the main window
        await notice("qianfan-plan").click();
        await waitFor(page, posts, "POST /api/window/main?view=providers&edit=qianfan-plan");
        await notice("stepfun-plan").focus();
        await page.keyboard.press("Enter");
        await waitFor(page, posts, "POST /api/window/main?view=providers&edit=stepfun-plan");

        // the Qwen AI platform's signs in from here, and waits on the approval
        const qwen = notice("qwen-token-plan");
        assert.equal((await qwen.textContent()).trim(), w.qwen);
        await qwen.click();
        await waitFor(page, posts, "TAB https://account.qianwenai.com/sso/OIDCAuth?auth_token=t1");
        assert.ok(posts.includes("POST /api/qianwen/qwen-token-plan/signin"), JSON.stringify(posts));
        assert.ok(!posts.some((p) => p.includes("edit=qwen-token-plan")), "the Qwen sign-in opens no editor");
        await page.locator('.pq-group[data-provider="qwen-token-plan"] .pq-fix', { hasText: w.approve }).waitFor();
        // approved: the card is read again, and shows its window
        await waitFor(page, posts, "POST /api/usage/quotas/refresh?provider=qwen-token-plan");
        await page.waitForFunction(() => !document.querySelector('.pq-group[data-provider="qwen-token-plan"] .pq-sub.err'), null, { timeout: 15000 });
        assert.deepEqual(errors, []);
      });
    }

    test(`${engine} ${lang} Usage page: Baidu's and StepFun's sign-in notices open the editor`, async (t) => {
      // each in a window of its own: a reload drops fetches in flight, which
      // WebKit reports as errors, and the editor holds the page under it
      for (const id of ["qianfan-plan", "stepfun-plan"]) {
        const { page, errors } = await open(t, engine, lang, "http://magpie.test/?view=usage", false);
        const go = page.locator(`.subscription-card[data-provider="${id}"] .subscription-error .quota-fix`);
        await go.waitFor();
        assert.equal((await go.textContent()).trim(), w.open);
        await go.click();
        await page.waitForFunction((id) => new URLSearchParams(location.search).get("edit") === id && document.querySelector(".editor.roomy"), id);
        assert.equal(new URL(page.url()).searchParams.get("view"), "providers");
        assert.deepEqual(errors, []);
      }
    });
  }
}
