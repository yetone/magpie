// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's provider asked while the Bun magpie's plugins run on isn't on
// this computer yet (#11615: ~/.cache cleared, the download slow): the
// Routing page's story says Bun isn't there, that the request never reached
// the vendor and that the provider doesn't rest, in the page's language,
// with somebody left to ask and with nobody.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const vendor = "Bun runtime not ready: downloading Bun 1.5.0 failed: no data came for a while (nothing for 1m0s)";
const buddy = { id: "workbuddy-ai", provider: "workbuddy-ai", name: "WorkBuddy AI", kind: "provider", model: "glm-5.2" };
const relay = { id: "zhipu", provider: "zhipu", name: "Zhipu", kind: "provider", model: "glm-5.2" };
const noBun = { id: buddy.id, model: buddy.model, start: at(0), done: true, status: 503, ms: 10000, fail: "plugin_runtime", error: vendor };
const routes = [{
  id: 100, seq: 100, time: at(0), agent: "codex", model: "group/glm", provider: "zhipu", order: [buddy, relay],
  tries: [noBun, { id: relay.id, model: relay.model, start: at(0), done: true, status: 200, ms: 800 }],
  done: true, status: 200, ms: 10900, fallback: vendor,
}, {
  id: 99, seq: 99, time: at(1), agent: "codex", model: "workbuddy-ai/glm-5.2", provider: "workbuddy-ai", order: [buddy],
  tries: [{ ...noBun, start: at(1) }], done: true, status: 503, ms: 10000, error: vendor,
}];

function serve(lang) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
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
  en: { story: "isn't on this computer yet, so the request never reached the vendor", rest: "so it doesn't rest", next: "moves to a non-plugin candidate", end: "Codex gets the error. magpie downloads it by itself", tag: "503 · Bun not ready" },
  zh: { story: "Bun 还没装到这台电脑上，请求没有到达厂商", rest: "不休息", next: "已转给不用插件的候选", end: "Codex 收到了这个错误。magpie 会自己下载 Bun", tag: "503 · Bun 未就绪" },
  "zh-TW": { story: "Bun 還沒裝到這台電腦上，請求沒有到達廠商", rest: "不休息", next: "已轉給不用外掛的候選", end: "Codex 收到了這個錯誤。magpie 會自己下載 Bun", tag: "503 · Bun 尚未就緒" },
  ja: { story: "Bun がまだこのコンピューターにないため、リクエストはベンダーに届かず", rest: "休止しません", next: "プラグインを使わない候補へ移ります", end: "Codex にエラーが返りました", tag: "503 · Bun が未準備" },
  de: { story: "ist noch nicht auf diesem Computer. Die Anfrage hat den Anbieter nie erreicht", rest: "pausiert er nicht", next: "geht an einen Kandidaten ohne Plugin", end: "Codex bekommt den Fehler", tag: "503 · Bun nicht bereit" },
  ko: { story: "Bun이 아직 이 컴퓨터에 없어 요청이 제공사에 닿지 않았고", rest: "쉬지 않습니다", next: "플러그인을 쓰지 않는 후보로 넘어갑니다", end: "Codex에 오류가 전달됩니다", tag: "503 · Bun 준비 안 됨" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(want)) {
    test(`${engine} ${lang}: a plugin with no Bun yet says so and does not rest`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const context = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-bun-not-ready.png`), fullPage: true });
        }
        await browser.close();
      });
      await page.goto("http://magpie.test/?view=routing");
      await page.locator(".rt-days .rt-day").nth(1).click();
      await page.locator(".rt-req").nth(routes.length - 1).waitFor();

      for (const [i, end] of [[0, want[lang].next], [1, want[lang].end]]) {
        const row = page.locator(".rt-req").nth(i);
        await row.click();
        const step = page.locator(".rt-steps li").filter({ hasText: want[lang].story }).filter({ hasText: end });
        await step.waitFor();
        const story = await step.textContent();
        assert(story.includes(want[lang].rest) && story.includes("WorkBuddy AI"), story);
        assert((await page.locator("body").innerText()).includes(want[lang].tag), "no tag " + want[lang].tag);
      }
      assert.deepEqual(errors, []);
    });
  }
}
