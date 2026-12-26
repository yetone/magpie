const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

// A conversation that goes on from a plain-text summary stays on its
// ChatGPT account where routing would have moved it (stayCompacted, why
// "compacted"), and the Routing page says so; one that carries another
// conversation's summary (forked) is said to go where that one is. One
// whose agent compacted it and that routing puts elsewhere since (why
// "compaction") is said to be routed afresh, and to whom.
const words = {
  en: [["compacted into a plain-text summary", "another ChatGPT account"], ["the conversation this one came from", "the same ChatGPT account"], ["compacted it since", "routing decides afresh"]],
  zh: [["已压缩成纯文字摘要", "另一个 ChatGPT 账号"], ["来源会话在该账号上", "同一个 ChatGPT 账号"], ["Agent 压缩了会话", "重新选择后交给"]],
  "zh-TW": [["已壓縮成純文字摘要", "另一個 ChatGPT 帳號"], ["來源會話在該帳號上", "同一個 ChatGPT 帳號"], ["Agent 壓縮了會話", "重新選擇後交給"]],
  ja: [["プレーンテキストの要約", "別の ChatGPT アカウント"], ["元の会話", "同じ ChatGPT アカウント"], ["エージェントが会話を圧縮し", "改めてルーティング"]],
  de: [["Klartext-Zusammenfassung", "anderes ChatGPT-Konto"], ["aus der diese stammt", "demselben ChatGPT-Konto"], ["ihr Agent hat sie seitdem komprimiert", "das Routing entscheidet neu"]],
  ko: [["일반 텍스트 요약", "다른 ChatGPT 계정"], ["원래 대화", "같은 ChatGPT 계정"], ["그 뒤 에이전트가 대화를 압축해서", "라우팅을 새로 정해"]],
};

function routes(now, said) {
  const forked = said === 1, afresh = said === 2;
  const time = new Date(now.getTime() - 5000).toISOString();
  const at = new Date(now.getTime() - 65000).toISOString();
  const a = { id: "codex@a", provider: "codex", name: "Codex", kind: "account", who: "a@example.com", model: "gpt-5.5" };
  const b = { id: "codex@b", provider: "codex", name: "Codex", kind: "account", who: "b@example.com", model: "gpt-5.5" };
  return [{ id: 1, seq: 1, time, agent: "codex", model: "codex/gpt-5.5", provider: "codex", order: afresh ? [a, b] : [b, a], done: true, status: 200, ms: 20,
    affinity: { mode: "", turn: 3, last: "codex@b", lastTurn: 2, at, cacheRead: 0, cacheWrite: 70, kept: !afresh, why: afresh ? "compaction" : "compacted", ...(forked ? { forked: true } : {}) },
    tries: [{ id: (afresh ? a : b).id, model: "gpt-5.5", start: time, done: true, status: 200, ms: 20 }] }];
}

function serve(lang, getRoutes, now) {
  const assets = path.resolve(__dirname, "../assets");
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.has("wait")) return;
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: getRoutes() });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

for (const engine of process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"]) {
  for (const width of [1100, 420]) {
    for (const lang of Object.keys(words)) {
      test(`${engine} ${width} ${lang}: affinity says a compacted conversation stays on its account`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const said of [0, 1, 2]) {
          const page = await browser.newPage({ viewport: { width, height: 900 } });
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const now = new Date();
          await page.route("**/*", serve(lang, () => routes(now, said), now));
          await page.goto("http://magpie.test/?view=routing");
          await page.waitForFunction(() => /\d/.test(document.body.innerText) && document.querySelector(".rt-cap")?.textContent);
          const text = await page.evaluate(() => document.body.innerText + "\n" + document.querySelector(".rt-cap").textContent);
          for (const w of words[lang][said]) assert.ok(text.includes(w), `${w} not in\n${text}`);
          assert.ok(text.includes("b@example.com"), text);
          if (said === 2) assert.ok(text.includes("a@example.com"), text);
          assert.doesNotMatch(text, /\{(who|first)\}/);
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no sideways scroll");
          assert.deepEqual(errors, []);
          await page.close();
        }
      });
    }
  }
}
