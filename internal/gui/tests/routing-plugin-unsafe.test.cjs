// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's provider asked while the version of the plugin installed has a
// hole a message could run a command through (plugin.Unsafe): the Routing
// page's story says so, that magpie didn't send the request and that the
// provider doesn't rest, in the page's language, with somebody left to ask
// and with nobody.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const vendor = "@magpie-community/opencode-agy-tui-auth 0.1.117 can be made to run commands on this computer by a message sent to it, so magpie sends it nothing until it is 0.1.118 or newer: update it on Plugins › Installed";
const agy = { id: "agy-tui", provider: "agy-tui", name: "Antigravity TUI", kind: "provider", model: "gemini-3.5-pro" };
const relay = { id: "zhipu", provider: "zhipu", name: "Zhipu", kind: "provider", model: "glm-5.2" };
const held = { id: agy.id, model: agy.model, start: at(0), done: true, status: 503, ms: 3, fail: "plugin_unsafe", error: vendor };
const routes = [{
  id: 100, seq: 100, time: at(0), agent: "codex", model: "group/glm", provider: "zhipu", order: [agy, relay],
  tries: [held, { id: relay.id, model: relay.model, start: at(0), done: true, status: 200, ms: 800 }],
  done: true, status: 200, ms: 10900, fallback: vendor,
}, {
  id: 99, seq: 99, time: at(1), agent: "codex", model: "agy-tui/gemini-3.5-pro", provider: "agy-tui", order: [agy],
  tries: [{ ...held, start: at(1) }], done: true, status: 503, ms: 10000, error: vendor,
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
  en: { story: "can run commands on this computer, so magpie didn't send the request", rest: "so it doesn't rest", next: "moves to the next candidate", end: "Codex gets the error. Update the plugin on the Plugins page", tag: "503 · plugin update needed" },
  zh: { story: "能在这台电脑上执行命令，所以 magpie 没有发出请求", rest: "不休息", next: "已转给下一个候选", end: "Codex 收到了这个错误。magpie 还没自动更新的话，请到「插件」页更新它", tag: "503 · 插件待更新" },
  "zh-TW": { story: "能在這台電腦上執行命令，所以 magpie 沒有送出請求", rest: "不休息", next: "已轉給下一個候選", end: "Codex 收到了這個錯誤。magpie 還沒自動更新的話，請到「外掛」頁更新它", tag: "503 · 外掛待更新" },
  ja: { story: "このコンピューターのコマンドを実行できてしまうため、magpie はリクエストを送らず", rest: "休止しません", next: "次の候補へ移ります", end: "Codex にエラーが返りました", tag: "503 · プラグイン要更新" },
  de: { story: "kann Befehle auf diesem Computer ausführen. Darum hat magpie die Anfrage nicht gesendet", rest: "pausiert er nicht", next: "geht an den nächsten Kandidaten", end: "Codex bekommt den Fehler", tag: "503 · Plugin-Update nötig" },
  ko: { story: "이 컴퓨터에서 명령을 실행할 수 있어 magpie가 요청을 보내지 않았고", rest: "쉬지 않습니다", next: "다음 후보로 넘어갑니다", end: "Codex에 오류가 전달됩니다", tag: "503 · 플러그인 업데이트 필요" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(want)) {
    test(`${engine} ${lang}: a plugin held back for its hole says so and does not rest`, async (t) => {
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
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-plugin-unsafe.png`), fullPage: true });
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
        assert(story.includes(want[lang].rest) && story.includes("Antigravity TUI"), story);
        assert((await page.locator("body").innerText()).includes(want[lang].tag), "no tag " + want[lang].tag);
      }
      assert.deepEqual(errors, []);
    });
  }
}
