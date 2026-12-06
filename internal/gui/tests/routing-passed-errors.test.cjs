// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider whose Errors is set to Pass through (errors=pass) hands its
// error to the agent as it came, with accounts left in the order: nobody
// else is asked and nobody rests, for the setting. The Routing page's story
// said "an error another account wouldn't fix" (Boss_Xiaoyin on X: a Token
// Harbor key's spent allowance, eight keys left), which blamed the error;
// it now names the setting, in the page's language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const vendor = "Token Harbor: You've used this period's free allowance. Your next rolling 7-day period starts on 8 Dec 2026 at 12:56 UTC.";
const key = (n) => ({ id: "th#" + n, provider: "th", name: "Token Harbor", kind: "provider", model: "deepseek-v4.1-flash:free" });
const order = [key(1), key(2), key(3)];
const routes = [{
  id: 100, seq: 100, time: at(0), agent: "claude", model: "group/flash", provider: "th", order,
  tries: [{ id: order[0].id, model: order[0].model, start: at(0), done: true, status: 429, ms: 40, fail: "rate", error: vendor, passed: true }],
  done: true, status: 429, error: vendor, ms: 60,
}, {
  id: 99, seq: 99, time: at(1), agent: "claude", model: "group/flash", provider: "th", order,
  tries: [{ id: order[0].id, model: order[0].model, start: at(1), done: true, status: 200, ms: 500 }], done: true, status: 200, ms: 500,
}];

function serve(lang) {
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
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const want = {
  en: { story: "Its provider's Errors is set to Pass through, so Claude Code gets the error as it came", old: "wouldn't fix" },
  zh: { story: "其提供商的「错误」设为「原样转发」，错误原样交给 Claude Code：不换账号，也不休息。", old: "换账号也无法解决" },
  "zh-TW": { story: "其提供者的「錯誤」設為「原樣轉發」，錯誤原樣交給 Claude Code：不換帳號，也不休息。", old: "換帳號也無法解決" },
  ja: { story: "プロバイダの「エラー」が「そのまま渡す」に設定されているため", old: "別のアカウントでも解決しない" },
  de: { story: "„Fehler“ steht bei seinem Anbieter auf „Durchreichen“", old: "nicht beheben würde" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(want)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: an error passed through names the provider's Errors setting`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-passed-errors.png`), fullPage: true });
          }
          await browser.close();
        });
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-days .rt-day").nth(1).click();
        await page.locator(".rt-req").nth(routes.length - 1).waitFor();
        await page.locator(".rt-req").nth(0).click();
        await page.waitForTimeout(400);
        const steps = await page.locator(".rt-steps li").allTextContents();
        const story = steps.find((s) => s.includes(want[lang].story));
        assert(story, JSON.stringify(steps));
        assert(story.includes("Token Harbor"), story);
        assert(!steps.some((s) => s.includes(want[lang].old)), JSON.stringify(steps));
        assert.deepEqual(errors, []);
      });
    }
  }
}
