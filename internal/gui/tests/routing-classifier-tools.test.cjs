// Run with Node's test runner and Playwright on the module path; see README.md.
// A classifier shown the agent's latest tool calls and what they gave back
// (priorTools: "fix it" after a failed build is judged with the failure)
// says so in the turn's trace, how many, one and several each in its own
// words; a turn with none says nothing of them. In every language, in both
// engines, and at a phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "a/fast", name: "fast", providerName: "A", icon: "generic", context: 256000, ready: true },
  { id: "b/opus", name: "opus", providerName: "B", icon: "generic", context: 1000000, ready: true },
];
const groups = () => ({
  models,
  groups: [{ id: "main", name: "Main", members: ["a/fast", "b/opus"], routing: "order", ready: true, classifier: "c/cls",
    memberInfo: [{ id: "a/fast", ready: true, context: 256000 }, { id: "b/opus", ready: true, context: 1000000 }],
    rules: [{ use: "b/opus", intent: "complex" }] }],
  pools: [],
});
const now = Date.now();
const routeOf = (tools) => ({
  id: 7, seq: 7, time: new Date(now - 2000).toISOString(), agent: "claude", model: "main", provider: "b", done: true, status: 200, ms: 900, tokens: 9000,
  group: { id: "main", name: "Main", members: ["a/fast", "b/opus"] },
  order: [{ id: "b", provider: "b", name: "B", kind: "key", model: "opus", known: true }],
  tries: [{ id: "b", model: "opus", start: new Date(now - 2000).toISOString(), done: true, ms: 800, status: 200 }],
  rule: { n: 0, turn: 2, use: "b/opus", tokens: 9000, classified: { by: "c/cls", intents: ["complex"], intent: "complex", said: "1", ms: 300, ...(tools ? { tools } : {}) } },
});

const words = {
  en: { one: "It was shown the agent's latest tool call and what it gave back.", many: "It was shown the agent's latest 3 tool calls and what each gave back." },
  zh: { one: "并给它看了 Agent 最近一次工具调用及其结果。", many: "并给它看了 Agent 最近 3 次工具调用及各自的结果。" },
  "zh-TW": { one: "並給它看了 Agent 最近一次工具呼叫及其結果。", many: "並給它看了 Agent 最近 3 次工具呼叫及各自的結果。" },
  ja: { one: "エージェントの直近のツール呼び出しとその結果も見せています。", many: "エージェントの直近 3 回のツール呼び出しとそれぞれの結果も見せています。" },
  de: { one: "Ihm wurden auch der letzte Werkzeugaufruf des Agenten und sein Ergebnis gezeigt.", many: "Ihm wurden auch die letzten 3 Werkzeugaufrufe des Agenten und ihre Ergebnisse gezeigt." },
};

function serve(lang, route) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  let first = true;
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      const routes = first ? [route] : [];
      first = false;
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, width, tools) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, routeOf(tools)));
  await page.goto("http://magpie.test/?view=routing");
  await page.locator("#view-routing .rt-stage").waitFor();
  return { page, errors };
}

const text = (page) => page.evaluate(() => document.documentElement.innerText);
const said = (page, s) => page.waitForFunction((s) => document.documentElement.innerText.includes(s), s).catch(() => {});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    for (const width of [1100, 390]) {
      test(`${engine} ${lang} ${width}px: the trace says the classifier was shown 3 tool calls`, async (t) => {
        const { page, errors } = await open(t, engine, lang, width, 3);
        await said(page, w.many);
        const all = await text(page);
        assert(all.includes(w.many), `told: ${all.slice(0, 3000)}`);
        assert(!all.includes(w.one), "not the singular");
        assert(!/\{n\}/.test(all), "no placeholder left");
        const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(wide <= 0, `no sideways scroll: ${wide}px`);
        assert.deepEqual(errors, []);
      });
    }
    test(`${engine} ${lang}: one tool call has its own words, none says nothing`, async (t) => {
      const one = await open(t, engine, lang, 1100, 1);
      await said(one.page, w.one);
      assert((await text(one.page)).includes(w.one), "the singular");
      assert.deepEqual(one.errors, []);
      const none = await open(t, engine, lang, 1100, 0);
      await none.page.locator("#view-routing .rt-stage").waitFor();
      await none.page.waitForFunction(() => /c\/cls/.test(document.documentElement.innerText)).catch(() => {});
      const all = await text(none.page);
      assert(/c\/cls/.test(all), `the classifier's sentence is there: ${all.slice(0, 2000)}`);
      assert(!all.includes(w.one) && !all.includes(w.many), "nothing of tool calls");
      assert.deepEqual(none.errors, []);
    });
  }
}
