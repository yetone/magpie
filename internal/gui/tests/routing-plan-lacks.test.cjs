// Run with Node's test runner and Playwright on the module path; see README.md.
// FarSignalX on X: MiniMax Code's free accounts were asked every ten minutes
// for a model it serves only on a paid plan. Such an account rests longer
// each time, and the request's story on the Routing page says why: its plan
// doesn't include the model, and what ends it, in every language, at a
// window's width and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const start = new Date(now.getTime() - 60e3).toISOString();
const MODEL = "MiniMax-M3.1-Flash";
const said = "MiniMax Code: model MiniMax-M3.1-Flash is not available to this MiniMax Code account (MiniMax 1008): MiniMax Code serves it with an M Plan (Go, Explore, Build or Scale).";
const a = { id: "minimax-code#ann", provider: "minimax-code", name: "MiniMax Code", kind: "account", who: "ann", model: MODEL };
const d = { id: "relay", provider: "relay", name: "Relay", kind: "key", model: MODEL };
const rest = { why: "other", by: "plan", failures: 2, status: 403, key: "minimax-code@ann", model: MODEL, until: new Date(now.getTime() + 2 * 3600e3 - 60e3).toISOString() };
const routes = [{
  id: 100, seq: 100, time: start, agent: "claude", model: "group/g", provider: "minimax-code",
  order: [a, d],
  tries: [
    { id: a.id, model: a.model, start, done: true, status: 403, ms: 300, fail: "other", rest, error: said },
    { id: d.id, model: d.model, start, done: true, status: 200, ms: 1200 },
  ],
  done: true, status: 200, ms: 1600,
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
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const want = {
  en: "Its plan doesn't include this model: it rests ",
  zh: "它的套餐不含这个模型：休息 ",
  "zh-TW": "它的方案不含這個模型：休息 ",
  ja: "プランにこのモデルが含まれていません：",
  de: "Sein Tarif enthält dieses Modell nicht: Es pausiert ",
  ko: "요금제에 이 모델이 없어요. ",
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(want)) {
    for (const width of [980, 420]) {
      test(`${engine} ${lang} ${width}px: an account whose plan lacks the model says so`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-days .rt-day").nth(1).click();
        await page.locator(".rt-req").first().click();
        await page.waitForFunction((w) => [...document.querySelectorAll(".rt-steps li")].some((l) => l.textContent.includes(w)), want[lang].slice(0, 12), { timeout: 15000 });
        const steps = await page.locator(".rt-steps li").allTextContents();
        assert.equal(steps.filter((s) => s.includes(want[lang])).length, 1, JSON.stringify(steps));
        if (lang === "zh") assert(steps.some((s) => s.includes("，再次被拒会延长；下次读到套餐变更后恢复。请求在回复到达 Claude Code 前转给 Relay。")), JSON.stringify(steps));
        // the vendor's own words as they came
        assert.equal(steps.filter((s) => s.endsWith(said)).length, 1, JSON.stringify(steps));
        if (process.env.SHOTS && lang === "zh") await page.screenshot({ path: path.join(process.env.SHOTS, `plan-lacks-${width}.png`) });
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "the page scrolls sideways");
        assert.deepEqual(errors, []);
      });
    }
  }
}
