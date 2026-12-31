// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's provider asked while its plugin isn't loaded (it failed as it
// loaded, #11746), and one asked while a plugin held the host they all run
// in: the Routing page's story says so and that the provider doesn't rest,
// in the page's language, with somebody left to ask and with nobody.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const vendor = "opencode-antigravity-auth isn't loaded, so magpie sends its requests nowhere: Error: Cannot find module 'undici' (see it on Plugins › Installed)";
const plug = { id: "antigravity", provider: "antigravity", name: "Antigravity", kind: "provider", model: "gemini-3.5-pro" };
const relay = { id: "zhipu", provider: "zhipu", name: "Zhipu", kind: "provider", model: "glm-5.2" };
const held = { id: plug.id, model: plug.model, start: at(0), done: true, status: 503, ms: 3, fail: "plugin_not_loaded", error: vendor };
const stuck = { ...held, ms: 61000, fail: "plugin_stuck", error: "a plugin kept the plugin host busy without letting it answer, so magpie started it again" };
const routesOf = (held) => [{
  id: 100, seq: 100, time: at(0), agent: "codex", model: "group/glm", provider: "zhipu", order: [plug, relay],
  tries: [held, { id: relay.id, model: relay.model, start: at(0), done: true, status: 200, ms: 800 }],
  done: true, status: 200, ms: 10900, fallback: held.error,
}, {
  id: 99, seq: 99, time: at(1), agent: "codex", model: "antigravity/gemini-3.5-pro", provider: "antigravity", order: [plug],
  tries: [{ ...held, start: at(1) }], done: true, status: 503, ms: 10000, error: held.error,
}];

function serve(lang, routes) {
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
  en: { story: "its plugin isn't loaded, so magpie didn't send the request", rest: "so it doesn't rest", next: "moves to the next candidate", end: "Codex gets the error. The Plugins page says why", tag: "503 · plugin not loaded" },
  zh: { story: "它的插件没有加载成功，所以 magpie 没有发出请求", rest: "不休息", next: "已转给下一个候选", end: "Codex 收到了这个错误。原因见「插件」页", tag: "503 · 插件未加载" },
  "zh-TW": { story: "它的外掛沒有載入成功，所以 magpie 沒有送出請求", rest: "不休息", next: "已轉給下一個候選", end: "Codex 收到了這個錯誤。原因見「外掛」頁", tag: "503 · 外掛未載入" },
  ja: { story: "プラグインが読み込まれていないため、magpie はリクエストを送らず", rest: "休止しません", next: "次の候補へ移ります", end: "Codex にエラーが返りました", tag: "503 · プラグイン未読み込み" },
  de: { story: "Das Plugin ist nicht geladen. Darum hat magpie die Anfrage nicht gesendet", rest: "pausiert er nicht", next: "geht an den nächsten Kandidaten", end: "Codex bekommt den Fehler", tag: "503 · Plugin nicht geladen" },
  ko: { story: "플러그인이 로드되지 않아 magpie가 요청을 보내지 않았고", rest: "쉬지 않습니다", next: "다음 후보로 넘어갑니다", end: "Codex에 오류가 전달됩니다", tag: "503 · 플러그인 로드 안 됨" },
};

// what the story says of a plugin that held the host
const wantStuck = {
  en: { story: "a plugin kept magpie's plugin host busy", rest: "doesn't rest for it", next: "moves to a non-plugin candidate", end: "Codex gets the error", tag: "503 · plugin host restarted" },
  zh: { story: "有插件一直占着 magpie 的插件宿主", rest: "不会因此休息", next: "转给", end: "Codex 收到了这个错误", tag: "503 · 插件宿主已重启" },
  "zh-TW": { story: "magpie 的外掛宿主", rest: "不會因此休息", next: "轉給", end: "Codex 收到了這個錯誤", tag: "503 · 外掛宿主已重啟" },
  ja: { story: "magpie のプラグインホストを", rest: "休止しません", next: "候補", end: "Codex に", tag: "503 · プラグインホストを再起動" },
  de: { story: "den Plugin-Host von magpie blockiert", rest: "pausiert", next: "Kandidaten", end: "Codex bekommt den Fehler", tag: "503 · Plugin-Host neu gestartet" },
  ko: { story: "magpie의 플러그인 호스트를 계속 붙잡아", rest: "쉬지 않습니다", next: "후보", end: "Codex에", tag: "503 · 플러그인 호스트 재시작됨" },
};
const cases = [
  { name: "a plugin that is not loaded", file: "plugin-not-loaded", routes: routesOf(held), want },
  { name: "a plugin that held the host", file: "plugin-stuck", routes: routesOf(stuck), want: wantStuck },
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const { name, file, routes, want } of cases) for (const lang of Object.keys(want)) {
    test(`${engine} ${lang}: ${name} says so and does not rest`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const context = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, routes));
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${file}.png`), fullPage: true });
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
        assert(story.includes(want[lang].rest) && story.includes("Antigravity"), story);
        assert((await page.locator("body").innerText()).includes(want[lang].tag), "no tag " + want[lang].tag);
      }
      assert.deepEqual(errors, []);
    });
  }
}
