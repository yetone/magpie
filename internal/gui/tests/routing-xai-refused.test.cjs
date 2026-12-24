// Run with Node's test runner and Playwright on the module path; see README.md.
// xAI's refusals of a Grok account (IAn2018cs on X): the Routing page says
// the account xAI refused time after time rests, and for how long; the one
// it suspended, with magpie's hint in the page's own language and the way
// back; and that one which refused the conversation was left out.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const start = new Date(now.getTime() - 60e3).toISOString();
const hint = "xAI has suspended this account: it isn't asked again until you press Check again on it in magpie, and other accounts and providers are used meanwhile";
const said = "Grok: Your team is suspended. (personal-team-blocked:suspended)";
const acct = (who) => ({ id: "grok#" + who, provider: "grok", name: "Grok", kind: "account", who, model: "grok-4.7" });
const a = acct("ann"), b = acct("bob"), c = { ...acct("cat"), refused: true };
const d = { id: "relay", provider: "relay", name: "Relay", kind: "key", model: "grok-4.7" };
const until = (h) => new Date(now.getTime() + h * 3600e3 - 60e3).toISOString();
const away = { why: "other", by: "turned-away", vendor: "xAI", failures: 3, status: 403, key: "grok@ann", until: until(1) };
const rest = { why: "restricted", by: "disabled", vendor: "xAI", status: 403, key: "grok@bob", until: until(720) };
const routes = [{
  id: 100, seq: 100, time: start, agent: "claude", model: "group/g", provider: "grok",
  order: [a, b, d], left: [c],
  tries: [
    { id: a.id, model: a.model, start, done: true, status: 403, ms: 300, fail: "other", rest: away, error: "Grok: This request is not permitted. (permission-denied)" },
    { id: b.id, model: b.model, start, done: true, status: 403, ms: 400, fail: "restricted", rest, error: said + " — " + hint },
    { id: d.id, model: d.model, start, done: true, status: 200, ms: 1200 },
  ],
  done: true, status: 200, ms: 2100,
}];

function serve(lang, lifted) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/settings.json", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") {
      const d = url.searchParams.get("day");
      return json({ cut: false, days: [{ day, requests: routes.length }], routes: d ? routes : [] });
    }
    if (url.pathname === "/api/gateway/unrest") {
      lifted.push(JSON.parse(route.request().postData() || "{}"));
      return json({ lifted: true });
    }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const want = {
  en: { away: "xAI refused this account's requests 3 times in a row", off: "Disabled by xAI", hint, left: "it refused this conversation earlier" },
  zh: { away: "xAI 连续 3 次拒绝了这个账号的请求：休息", off: "已被 xAI 停用", hint: "xAI 停用了这个账号：在 magpie 中对它点「重新检测」之前，不会再请求它，期间使用其他账号和供应商", left: "暂不参与：它拒答过这段对话" },
  "zh-TW": { away: "xAI 連續 3 次拒絕了這個帳號的請求：休息", off: "xAI", hint: "xAI 停用了這個帳號：在 magpie 中對它點「重新檢測」之前，不會再請求它，期間使用其他帳號和供應商", left: "暫不參與：它拒答過這段對話" },
  ja: { away: "xAI がこのアカウントのリクエストを 3 回続けて拒否しました", off: "xAI", hint: "xAI がこのアカウントを停止しました：magpie でこのアカウントを再確認するまで使わず、その間はほかのアカウントとプロバイダーを使います", left: "この会話を拒否したことがあります" },
  de: { away: "xAI hat die Anfragen dieses Kontos 3-mal in Folge abgelehnt", off: "xAI", hint: "xAI hat dieses Konto gesperrt: Es wird erst wieder gefragt, wenn Sie es in magpie erneut prüfen; bis dahin werden andere Konten und Anbieter genutzt", left: "Dieses Gespräch wurde dort abgelehnt" },
  ko: { away: "xAI에서 이 계정의 요청을 3번 연속 거절했어요", off: "xAI", hint: "xAI에서 이 계정을 정지했어요. magpie에서 이 계정을 다시 확인할 때까지 요청하지 않고, 그동안 다른 계정과 공급자를 써요", left: "이 대화를 거절한 적이 있어요" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(want)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: a Grok account xAI refused again and again, and one it suspended, are told as such`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], lifted = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, lifted));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-xai-refused.png`), fullPage: true });
          }
          await browser.close();
        });
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-days .rt-day").nth(1).click();
        await page.locator(".rt-req").first().waitFor();
        await page.locator(".rt-req").first().click();
        await page.locator(".rt-steps li").first().waitFor();
        await page.waitForTimeout(300);
        const w = want[lang];
        const steps = await page.locator(".rt-steps li").evaluateAll((ls) => ls.map((l) => [l.className, l.textContent]));
        const has = (x) => steps.filter(([, s]) => s.includes(x)).length;
        assert.equal(has(w.away), 1, JSON.stringify(steps));
        assert(has(w.off) >= 1, JSON.stringify(steps));
        assert.equal(has(w.left), 1, JSON.stringify(steps));
        // the vendor's words as they were, and magpie's hint on its own line
        assert(steps.some(([k, s]) => k === "aside said" && s.endsWith(said)), JSON.stringify(steps));
        assert.deepEqual(steps.filter(([, s]) => s === w.hint).map(([k]) => k), ["aside"], JSON.stringify(steps));
        // nothing blames its terms, which xAI doesn't name
        assert.equal(has("for its terms") + has("条款"), 0, JSON.stringify(steps));

        // nothing of it runs past the page's width
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "the page scrolls sideways");
        assert.deepEqual(errors, []);
      });
    }
  }
}
