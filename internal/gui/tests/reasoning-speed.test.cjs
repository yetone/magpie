// Run with Node's test runner and Playwright on the module path; see README.md.
// A reply that reasoned is timed by its answer (tony on Discord: gpt-6.1-sol
// read 163 tok/s with a 14 s first token). A Codex turn of 2000 reasoning
// tokens, written before its first content at 14 s, and a 200-token answer
// over the 1.5 s after counted 2200 tokens in 1.5 s, 1,467 tok/s; it is 200
// in 1.5 s, 133. An older route without its own reasoning count takes its
// served try's; a reply that reasoned and wrote only tool calls tells no
// speed of its own, and both the Routing page's row and the Usage page's
// tell the least its answer wrote at (zzzkl3994 on Discord); one that didn't reason is timed as before. The Routing page's rows,
// a session's average and the Usage page's rows and their tooltip all say
// it, in English, Chinese, Japanese and German; no backend, the API is faked.
// The Usage row's tooltip says beside its speed the whole request's, its
// output over its duration, the first token's wait counted (renguangqian
// on Discord).
// A reply whose stream showed when it began to reason counts all its output,
// reasoning and tool calls included, from its first output (Archivemylife on
// X): a Codex turn's preamble, reasoning and shell call, 1,239 tokens over
// the 18.4 s from its first token, is 67 tok/s, not its 630-token call in
// the 1.6 s after its last reasoning, 386.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const seat = { id: "codex", provider: "codex", name: "Codex", who: "test@example.com", kind: "account", model: "gpt-6.1-sol" };
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
// newest first: [out, reasoning (top level), reasoning (usage only), ms, ttft, firstText]
const timing = [
  [2200, 2000, 0, 15500, 14000, 14000], // the turn: 200 in 1.5 s, 133 tok/s
  [1300, 0, 1000, 9000, 6000, 6000],    // an older route: 300 in 3 s, 100 tok/s
  [1500, 1400, 0, 9000, 8000, 0],       // reasoning, then tool calls only: none measured, ≥100 on both pages
  [500, 0, 0, 7000, 2000, 2000],         // no reasoning: 500 in 5 s, 100 tok/s
  [1500, 1400, 0, 15000, 1000, 0],      // paced visible reasoning: 107 tok/s
  [1500, 1400, 0, 9000, 8000, 0],       // a late summary stays untimed, ≥100 on both pages
  [120, 0, 0, 9000, 1000, 0],           // mixed redacted thinking without a reasoning count
  [1239, 609, 0, 21114, 2720, 19484],   // preamble, reasoning seen at 3.2 s, a shell call: 1239 in 18.4 s, 67 tok/s
];
const routes = timing.map(([out, reasoning, usageReasoning, ms, ttft, firstText], i) => ({
  ...(i === 4 ? { firstReasoning: 1000, flow: 12000 } : {}),
  ...(i === 6 ? { reasoningHidden: true, flow: 7000 } : {}),
  ...(i === 7 ? { firstReasoning: 3166, reasoningHidden: true } : {}),
  id: 100 - i, seq: 100 - i, time: at(i), agent: "codex", session: "think-chat", model: "codex/gpt-6.1-sol", provider: "codex",
  order: [seat], tries: [{ id: seat.id, model: seat.model, start: at(i), done: true, status: 200, ms, ttft, firstText }],
  done: true, status: 200, ms, ttft, firstText, tokens: out + 9000, out, ...(reasoning ? { reasoning } : {}),
  usage: [{ provider: "codex", model: seat.model, in: 9000, out, ...(reasoning || usageReasoning ? { reasoning: reasoning || usageReasoning } : {}) }],
}));
const rows = timing.map(([out, reasoning, usageReasoning, ms, ttft, firstText], i) => ({
  ...(i === 4 ? { first_reasoning_ms: 1000, flow_ms: 12000 } : {}),
 ...(i === 6 ? { reasoning_hidden: true, flow_ms: 7000 } : {}),
  ...(i === 7 ? { first_reasoning_ms: 3166, reasoning_hidden: true } : {}),
  route_id: 100 - i, t: at(i), agent: "codex", agentName: "Codex", icon: "codex-color", provider: "codex", providerName: "Codex",
  host: "test@example.com", req: "codex/gpt-6.1-sol", model: "gpt-6.1-sol", served: "gpt-6.1-sol", in: 9000, out,
  ...(reasoning || usageReasoning ? { reasoning: reasoning || usageReasoning } : {}), ms, ttft_ms: ttft, ...(firstText ? { first_text_ms: firstText } : {}),
  status: 200, ep: "/backend-api/codex/responses", cost: 0.01, priced: true,
}));
// what the server sums: 1000 answer tokens plus 1500 visible output tokens in
// 23.5 s, and the Codex turn's 1239 in 18.394 s
const M = { id: "gpt-6.1-sol", calls: 8, input: 72000, output: 9859, cache_read: 0, cache_write: 0, cost: 0.05, timed: 5, ttft_ms: 32720, decode_ms: 41894, decode_out: 3739 };

function serve(lang) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/t/c.toml", icon: "codex-color", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [{ day, requests: routes.length }], routes: url.searchParams.get("day") ? routes : [] });
    if (url.pathname === "/api/usage/requests") {
      return json({ period: url.searchParams.get("period"), rows, offset: 0, total: rows.length, ...M, unpriced: 0, errors: 0, by: { model: [M] }, bucket: "hour", series: [], agents: [{ id: "codex", name: "Codex", icon: "codex-color" }] });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, errors: 0, input: 0, output: 0, reasoning: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], path: "" });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const L = {
  "zh-TW": { s: (n) => `${n} token/秒`, whole: (n) => `算上等首字的時間 ${n} token/秒`, speed: "速度", note: /首個正文後/, rule: /推理和工具呼叫/ },
  en: { s: (n) => `${n} tok/s`, whole: (n) => `${n} tok/s counting the wait for the first token`, speed: "Speed", note: /200 answer tokens in 1\.5 s after the first text, the 2,000 reasoning tokens before it left out/, rule: /[Rr]easoning and tool calls/ },
  zh: { s: (n) => `${n} token/秒`, whole: (n) => `算上等首字的时间 ${n} token/秒`, speed: "速度", note: /首个正文后 1\.5 秒 输出 200 个正文 token，之前的 2,000 个推理 token 不计/, rule: /推理和工具调用/ },
  ja: { s: (n) => `${n} トークン/秒`, whole: (n) => `最初のトークンを待つ時間を含めると ${n} トークン/秒`, speed: "速度", note: /回答 200 トークン（その前の推論 2,000 トークンは含めず）/, rule: /推論とツール呼び出し/ },
  de: { s: (n) => `${n} Token/s`, whole: (n) => `${n} Token/s mit der Wartezeit auf das erste Token`, speed: "Tempo", note: /200 Antwort-Token in .* nach dem ersten Text, ohne die 2\.000 Reasoning-Token davor/, rule: /Reasoning und Tool-Aufrufe/ },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(L)) {
    test(`${engine} ${lang}: a reply that reasoned is timed by its answer`, async (t) => {
      const w = L[lang];
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await browser.newPage({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      recordNavigationErrors(page, engine, errors); // a goto in WebKit can cut off a fetch (#1350)
      await page.route("**/*", serve(lang));

      // the Routing page: each row, and the session's average
      await page.goto("http://magpie.test/?view=routing");
      await page.locator(".rt-days .rt-day").nth(1).click();
      const reqs = page.locator(".rt-req");
      await reqs.nth(timing.length - 1).waitFor();
      const speedOf = async (i) => (await reqs.nth(i).locator(".speed").count()) ? (await reqs.nth(i).locator(".speed .v").textContent()).trim() : "";
      assert.equal(await speedOf(0), w.s(133), "the turn's answer, not 1,467");
      assert.equal(await speedOf(1), w.s(100), "an older route's reasoning is its try's");
      assert.equal(await speedOf(2), "≥" + w.s(100), "tool calls after reasoning tell the least, as the Usage row");
      assert.equal(await speedOf(3), w.s(100), "no reasoning: as before");
      assert.equal(await speedOf(4), w.s(107), "visible reasoning timed from its first delta");
      assert.equal(await speedOf(5), "≥" + w.s(100), "a late hidden summary tells the least, as the Usage row");
 assert.equal(await speedOf(6), "", "redacted reasoning stays untimed without a count");
      assert.equal(await speedOf(7), w.s(67), "all the Codex turn's output from its first token, not its call's 386");
      assert.match(await reqs.nth(0).locator(".speed").getAttribute("title"), w.rule);
      await reqs.nth(0).click();
      await page.waitForTimeout(200);
      const story = await page.locator(".rt-steps").textContent();
      assert(story.includes(w.s(133)) && !/1[,.]?467/.test(story), "the story's speed: " + story);
      await page.locator(".rt-group-by button").nth(1).click();
      const group = page.locator("button.rt-session").first();
      await group.waitFor();
      // Hidden reasoning is excluded; visible reasoning adds its own decode window,
      // and so does the Codex turn: 3739 tokens in 41.894 s
      assert.equal((await group.locator(".speed .v").textContent()).trim(), w.s(89));
      assert.match(await group.locator(".speed").getAttribute("title"), w.rule);

      // the Usage page's requests: each row, its tooltip, and the period's
      await page.goto("http://magpie.test/");
      await page.locator('[data-view="usage"]').first().click();
      await page.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
      await page.locator("#ledWrap .led tbody tr").first().waitFor();
      await page.waitForTimeout(300);
      const heads = await page.locator(".led thead th").evaluateAll((ths) => ths.filter((th) => th.offsetParent).map((th) => th.textContent));
      const col = heads.indexOf(w.speed);
      assert(col > 0, "a Speed column: " + heads.join(", "));
      const cell = (i) => page.locator(".led tbody tr.led-row").nth(i).locator("td").filter({ visible: true }).nth(col);
      assert.equal((await cell(0).textContent()).trim(), w.s(133));
      assert.match(await cell(0).getAttribute("title"), w.note);
      // beside it, the whole request's (renguangqian on Discord): its 2,200
      // output tokens over 15.5 s, the 14 s wait counted, 142; a row that
      // tells only the least it wrote at, the wait counted already, has none
      const whole = new RegExp(w.whole("N").replace(/[.*+?^${}()|[\]\\/]/g, "\\$&").replace("N", "[\\d,.]+"));
      assert(String(await cell(0).getAttribute("title")).includes(w.whole(142)), "the whole request's speed: " + await cell(0).getAttribute("title"));
      assert(String(await cell(3).getAttribute("title")).includes(w.whole(71)));
      assert.doesNotMatch(String(await cell(2).getAttribute("title")), whole, "a least speed has no second one");
      assert.equal((await cell(1).textContent()).trim(), w.s(100));
      // no speed of its own, but its 100 answer tokens all came in the 1 s
      // after its first token: at least 100 tok/s (夜松云 on Discord)
      assert.equal((await cell(2).textContent()).trim(), "≥" + w.s(100));
      assert.equal((await cell(3).textContent()).trim(), w.s(100));
      assert.equal((await cell(4).textContent()).trim(), w.s(107));
      assert.equal((await cell(5).textContent()).trim(), "≥" + w.s(100));
 assert.equal((await cell(6).textContent()).trim(), "—");
      assert.equal((await cell(7).textContent()).trim(), w.s(67));
      const kpi = page.locator("#ledKpi .blk").nth(4);
      assert.equal((await kpi.locator(".v").textContent()).trim(), w.s(89));
      assert.match(await kpi.getAttribute("title") || await kpi.locator("[title]").first().getAttribute("title"), w.rule);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "no sideways scroll");
      assert.deepEqual(errors, []);
    });
  }
}
