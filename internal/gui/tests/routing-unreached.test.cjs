// Run with Node's test runner and Playwright on the module path; see README.md.
// A ChatGPT account whose request got no reply, its connection to
// chatgpt.com broken (Conan on Discord: EOF on six accounts, each rested in
// turn), is asked again and doesn't rest: the Routing page's story says the
// connection broke and that nothing is wrong with the account, in the
// page's language, rather than "an error another account wouldn't fix".
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const chatgpt = { id: "codex", provider: "codex", name: "ChatGPT", kind: "provider", model: "gpt-6-sol" };
const err = `ChatGPT: Post "https://chatgpt.com/backend-api/codex/responses": EOF`;
const routes = [{
  id: 100, seq: 100, time: at(0), agent: "codex", model: "gpt-6-sol", provider: "codex", order: [chatgpt],
  tries: [
    { id: chatgpt.id, model: chatgpt.model, start: at(0), done: true, status: 502, ms: 3, fail: "unreached", error: err },
    { id: chatgpt.id, model: chatgpt.model, start: at(0), done: true, status: 502, ms: 3, fail: "unreached", error: err },
  ],
  done: true, status: 502, ms: 10, error: err,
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

// what the first member's story, the last's, and the tag say in each language
const want = {
  en: { next: "the connection to its host broke or couldn't be made, so the request is asked again", last: "nobody left goes another way", tag: "502 · no reply from its host" },
  zh: { next: "到它主机的连接断开或没能建立，请求再问一次", last: "也没有走别的路线的可试", tag: "502 · 主机无回应" },
  "zh-TW": { next: "到它主機的連線中斷或沒能建立，請求再問一次", last: "也沒有走別的路線的可試", tag: "502 · 主機無回應" },
  ja: { next: "ホストへの接続が切れたか確立できなかったため、リクエストをもう一度送ります", last: "別の経路で試せる相手も残っていない", tag: "502 · ホストから応答なし" },
  de: { next: "Die Verbindung zu seinem Host brach ab oder kam nicht zustande, daher wird die Anfrage erneut gestellt", last: "niemand übrig geht einen anderen Weg", tag: "502 · keine Antwort vom Host" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(want)) {
    test(`${engine} ${lang}: an account whose host gave no reply doesn't rest`, async (t) => {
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
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-unreached.png`), fullPage: true });
        }
        await browser.close();
      });
      await page.goto("http://magpie.test/?view=routing");
      await page.locator(".rt-days .rt-day").nth(1).click();
      await page.locator(".rt-req").first().waitFor();
      await page.locator(".rt-req").first().click();
      await page.locator(".rt-steps li").first().waitFor();
      const steps = await page.locator(".rt-steps li").allTextContents();
      const first = steps.find((s) => s.includes(want[lang].next) && s.includes("ChatGPT"));
      assert(first, JSON.stringify(steps));
      const last = steps.find((s) => s.includes(want[lang].last) && s.includes("ChatGPT"));
      assert(last, JSON.stringify(steps));
      assert(!steps.some((s) => s.includes("wouldn't fix") || s.includes("换账号也无法解决")), JSON.stringify(steps));
      const text = await page.locator("body").innerText();
      assert(text.includes(want[lang].tag), "no tag " + want[lang].tag);
      assert.deepEqual(errors, []);
    });
  }
}
