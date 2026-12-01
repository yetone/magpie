// Run with Node's test runner and Playwright on the module path; see README.md.
// maoye_eth on X: a usage cap on a Claude account keeps the room past it
// for Claude Code's auto mode check, which the cap doesn't hold. When the
// check is served on an account past its cap, the Routing page says why
// that account was tried; another account in the same request, with no
// cap passed, says nothing of it. English, Chinese (both), Japanese and
// German, Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = new Date(now.getTime() - 60e3).toISOString();
const acct = (who, extra = {}) => ({ id: `claude@${who}`, provider: "claude", name: "Claude", kind: "account", who, model: "claude-sonnet-5", plan: "Max", ...extra });
const me = acct("me@example.com", { known: true, used: 75, pastCap: true });
const spare = acct("spare@example.com", { known: true, used: 20 });
const routes = [{ id: 3, seq: 3, time: at, agent: "claude", model: "claude-sonnet-5", provider: "claude", order: [me, spare], left: [],
  tries: [{ id: me.id, model: "claude-sonnet-5", start: at, done: true, status: 200, ms: 300 }], done: true, status: 200, ms: 300 }];

function serve(lang) {
  const settings = () => ({ theme: "light", lang });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") {
      const d = url.searchParams.get("day");
      return json({ cut: false, days: [{ day, requests: routes.length }], routes: d ? routes : [] });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const key = "{who} is past the usage cap set on it, but a cap doesn't hold Claude Code's auto mode check: the check uses the room the cap keeps.";
const words = {
  en: "is past the usage cap set on it, but a cap doesn't hold Claude Code's auto mode check",
  zh: "已超过为它设置的用量上限，但上限不限制 Claude Code 的自动模式检查",
  "zh-TW": "已超過為它設定的用量上限，但上限不限制 Claude Code 的自動模式檢查",
  ja: "は設定された使用量の上限を超えていますが、上限は Claude Code の自動モードの確認を止めません",
  de: "ist über der dafür gesetzten Nutzungsgrenze, aber eine Grenze hält die Auto-Modus-Prüfung von Claude Code nicht auf",
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    test(`${engine} ${lang}: the auto mode check on an account past its cap says why it was tried`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      let page;
      t.after(async () => {
        if (process.env.ARTIFACT_DIR && page) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-routing-past-cap.png`) });
        }
        await browser.close();
      });
      page = await (await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=routing");
      await page.locator(".rt-days .rt-day").nth(1).click();
      await page.locator(".rt-req").first().click();
      await page.waitForTimeout(300);
      const steps = await page.locator(".rt-steps li").evaluateAll((ls) => ls.map((l) => l.textContent));
      const told = steps.filter((s) => s.includes(words[lang]));
      assert.equal(told.length, 1, JSON.stringify(steps));
      assert.ok(told[0].includes("me@example.com"), told[0]);
      assert.ok(!steps.some((s) => s.includes("spare@example.com") && s.includes(words[lang])), "the spare, under no cap, told past one");
      if (lang !== "en") assert.ok(await page.evaluate(([k, lang]) => !!I18N[lang][k], [key, lang]), `the line has its ${lang}`);
      assert.deepEqual(errors, []);
    });
  }
}
