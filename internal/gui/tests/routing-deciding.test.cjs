// Run with Node's test runner and Playwright on the module path; see README.md.
// What a group's classifier costs in time is said where routing is set and
// where a request's time is read:
// - a group's card says its classifier's median and 95th percentile wait
//   over the last 7 days (groupJSON.deciding), the turns in its hover, the
//   one turn in the singular; no line for a group it wasn't asked for;
// - a routed request's "Where the time went" has the classifiers' wait as
//   magpie's part before its first try, its nested group's added, an
//   answer given before (cached) left out;
// - the Usage page's request details split it out of "In magpie" for a
//   group's call, read from its route; no route, or another call, keeps
//   "In magpie" whole. Each route is asked for once: a model's own call
//   asks for its route too, for the model its usage was counted against
//   (usage-quota-model), never for a classifier's wait.
// Every language, Chromium and WebKit, wide and a phone's width for the
// card. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const at = (s) => new Date(now.getTime() - s * 1e3).toISOString();

const models = [
  { id: "a/cheap", name: "cheap", providerName: "A", icon: "generic" },
  { id: "b/dear", name: "dear", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[0].toUpperCase() }));
const rules = [{ when: [{ intent: "hard" }], use: "b/dear" }, { when: [{ intent: "easy" }], use: "a/cheap" }];
const groups = [
  { id: "smart", name: "Smart", members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]), classifier: "a/cheap", rules, deciding: { turns: 12, median: 1400, p95: 4200 } },
  { id: "once", name: "Once", members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]), classifier: "a/cheap", rules, deciding: { turns: 1, median: 650, p95: 650 } },
  { id: "plain", name: "Plain", members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) },
];

// a routed request: its classifier took 1.8 s, the group in it 0.4 s, and
// a third had said it before; masked for 0.3 s
const key = { id: "a", provider: "a", name: "A", kind: "provider", model: "cheap" };
const net = { own: 2.4, asks: 1, send: 0.6, wait: 900, head: 950 };
const route = {
  id: 301, seq: 301, time: at(60), agent: "claude", model: "group/smart", provider: "a", order: [key],
  group: { id: "smart", name: "Smart", routing: "rules" },
  rule: { n: 2, use: "a/cheap", classified: { by: "a/cheap", intents: ["hard", "easy"], intent: "easy", ms: 1800 } },
  nested: [
    { group: { id: "inner", name: "Inner", routing: "rules" }, rule: { n: 1, use: "a/cheap", classified: { by: "a/cheap", intents: ["x"], intent: "x", ms: 400 } } },
    { group: { id: "deep", name: "Deep", routing: "rules" }, rule: { n: 1, use: "a/cheap", classified: { by: "a/cheap", intents: ["y"], intent: "y", ms: 900, cached: true } } },
  ],
  tries: [{ id: key.id, model: "cheap", start: at(57), done: true, status: 200, ms: 3000, ttft: 1200, net }],
  done: true, status: 200, ms: 5600, ttft: 3700, own: 2510, masking: 300, sent: 2520, tokens: 900, served: "cheap",
};

const ledRow = (o) => ({ t: at(60), agent: "claude", agentName: "Claude Code", icon: "claudecode-color", provider: "a", providerName: "A", model: "cheap", served: "cheap", in: 300, out: 40, ms: 5600, ttft_ms: 3700, sent_ms: 2520, own_ms: 2510, masking_ms: 300, status: 200, ep: "/v1/messages", cost: 0.01, priced: true, ...o });
const ROWS = [
  // a group's call whose route is kept: 2.2 s of its 2.21 s was the classifiers'
  ledRow({ req: "group/smart", route_id: "301", rid: "r-group" }),
  // a group's call whose route is gone
  ledRow({ t: at(120), req: "group/smart", route_id: "999", rid: "r-gone" }),
  // a model's own call: no classifier to ask about
  ledRow({ t: at(180), req: "a/cheap", route_id: "302", rid: "r-model" }),
];

const W = {
  en: { line: "Classifier wait 1.4 s, p95 4.2 s", tip: "12 turns", once: "Classifier wait 650 ms, p95 650 ms", onceTip: "the one turn", part: "Classifier", masking: "Masking", own: "In magpie", ms: ["300 ms", "2.2 s", "10 ms"], ownWhole: "2.2 s" },
  zh: { line: "分类器等待中位 1.4 秒，p95 4.2 秒", tip: "12 轮", once: "分类器等待中位 650 毫秒，p95 650 毫秒", onceTip: "只判断过一轮", part: "分类器", masking: "脱敏", own: "magpie 内耗时", ms: ["300 毫秒", "2.2 秒", "10 毫秒"], ownWhole: "2.2 秒" },
  "zh-TW": { line: "分類器等待中位 1.4 秒，p95 4.2 秒", tip: "12 輪", once: "分類器等待中位 650 毫秒，p95 650 毫秒", onceTip: "只判斷過一輪", part: "分類器", masking: "脫敏", own: "magpie 內耗時", ms: ["300 毫秒", "2.2 秒", "10 毫秒"], ownWhole: "2.2 秒" },
  ja: { line: "分類器の待ち 中央値 1.4 秒、p95 4.2 秒", tip: "12 ターン", once: "分類器の待ち 中央値 650 ミリ秒、p95 650 ミリ秒", onceTip: "1 ターンだけ", part: "分類器", masking: "マスク", own: "magpie 内", ms: ["300 ミリ秒", "2.2 秒", "10 ミリ秒"], ownWhole: "2.2 秒" },
  de: { line: "Wartezeit des Klassifizierers: Median 1.4 s, p95 4.2 s", tip: "12 Runden", once: "Wartezeit des Klassifizierers: Median 650 ms, p95 650 ms", onceTip: "einzige Runde", part: "Klassifizierer", masking: "Maskierung", own: "In magpie", ms: ["300 ms", "2.2 s", "10 ms"], ownWhole: "2.2 s" },
};

function serve(lang, web, asked, traced) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: now.toISOString(), seq: 301, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: traced ? [route] : [] });
    }
    if (url.pathname === "/api/gateway/route") {
      asked.push(url.searchParams.get("id") + "@" + url.searchParams.get("day"));
      return url.searchParams.get("id") === "301" ? json(route) : r.fulfill({ status: 404, body: "no such route" });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/usage/requests") return json({ period: url.searchParams.get("period"), rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0, input: 900, output: 120, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0.03, unpriced: 0, agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 3, errors: 0, input: 900, output: 120, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0.03, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

async function open(t, engine, lang, width, web, view, name, traced = false) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], asked = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, web, asked, traced));
  await page.goto("http://magpie.test/" + (view ? "?view=" + view : ""));
  return { page, errors, asked };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(W)) {
    const w = W[lang];
    for (const { width, web } of [{ width: 1280, web: false }, { width: 390, web: true }]) {
      test(`${engine} ${lang} ${width}px: a group's card says how long its classifier kept turns waiting`, async (t) => {
        const { page, errors } = await open(t, engine, lang, width, web, "groups", "routing-deciding");
        const view = page.locator("#view-groups");
        await view.locator('.rt-group[data-id="plain"]').waitFor({ timeout: boot });
        const line = view.locator('.rt-group[data-id="smart"] .rt-gwait');
        await line.waitFor({ timeout: boot });
        assert.equal((await line.textContent()).trim(), w.line);
        const tip = await line.getAttribute("title");
        assert(tip.includes(w.tip), `${w.tip} not in ${tip}`);
        const once = view.locator('.rt-group[data-id="once"] .rt-gwait');
        assert.equal((await once.textContent()).trim(), w.once);
        assert((await once.getAttribute("title")).includes(w.onceTip), await once.getAttribute("title"));
        assert(!/\{[a-z0-9]+\}/.test(tip + (await line.textContent()) + (await once.getAttribute("title"))), "no placeholder left");
        assert.equal(await view.locator('.rt-group[data-id="plain"] .rt-gwait').count(), 0, "no classifier, no line");
        assert.equal(await line.evaluate((e) => e.parentElement.classList.contains("main") && !!e.previousElementSibling), true, "under the card's lines");
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert(over <= 0, `no sideways scroll (${over}px)`);
        const box = await line.boundingBox(), card = await view.locator('.rt-group[data-id="smart"]').boundingBox();
        assert(box.x >= card.x - 0.5 && box.x + box.width <= card.x + card.width + 0.5, "inside its card");
        assert.deepEqual(errors, []);
      });
    }

    test(`${engine} ${lang}: a routed request's time has its classifiers' wait`, async (t) => {
      const { page, errors } = await open(t, engine, lang, 440, true, "routing", "routing-deciding-trace", true);
      const rows = page.locator(".rt-req");
      await rows.first().waitFor({ timeout: boot });
      await rows.first().click();
      const box = page.locator(".rt-steps li.time .rt-time");
      await box.waitFor();
      const parts = await box.evaluate((b) => [...b.querySelectorAll(".rt-time-parts li")].map((li) => [li.className, li.querySelector(".k").textContent, li.querySelector(".v").textContent]));
      // masking first, then the two classifiers asked (1.8 s + 0.4 s), the
      // one that had said it before left out
      assert.deepEqual(parts.slice(0, 2), [["magpie", w.masking, w.ms[0]], ["magpie", w.part, w.ms[1]]]);
      assert.equal(parts.filter((p) => p[1] === w.part).length, 1);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a group call's details split its classifier out of magpie's time`, async (t) => {
      const { page, errors, asked } = await open(t, engine, lang, 1180, false, "", "usage-deciding");
      await page.locator('[data-view="usage"]').first().click();
      await page.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
      const rows = page.locator(".led tbody tr.led-row");
      await rows.first().waitFor({ timeout: boot });
      assert.equal(await rows.count(), 3);
      const pairs = () => page.locator("#ledReqPane .led-dl").evaluate((d) => [...d.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling.textContent]));
      const split = async () => {
        const all = await pairs(), i = all.findIndex(([k]) => k === w.masking);
        return all.slice(i, i + 3);
      };
      const back = async () => {
        await page.locator("#ledReqPane .led-req-back").click();
        await rows.first().waitFor();
      };
      // its route kept: masking 300 ms, the classifiers 2.2 s, magpie 10 ms
      await rows.nth(0).click();
      const dec = page.locator("#ledReqPane dd.led-deciding");
      await dec.waitFor();
      const s = await split();
      assert.equal(s[0][1], w.ms[0]);
      assert.deepEqual(s[1], [w.part, w.ms[1]]);
      assert.equal(s[2][1], w.ms[2], "magpie's own, less the classifiers");
      if (w.own) assert.equal(s[2][0], w.own);
      assert(!/\{[a-z]+\}/.test(await dec.getAttribute("title")) && (await dec.getAttribute("title")).length > 10, "a hover");
      await back();
      // its route gone: "In magpie" stays whole
      await rows.nth(1).click();
      for (let i = 0; i < 50 && asked.length < 2; i++) await page.waitForTimeout(40);
      await page.waitForTimeout(200);
      assert.equal(await page.locator("#ledReqPane dd.led-deciding").count(), 0);
      assert.equal((await split())[1][1], w.ownWhole);
      await back();
      // a model's own call has no classifier's wait
      await rows.nth(2).click();
      await page.locator("#ledReqPane .led-dl").waitFor();
      for (let i = 0; i < 50 && asked.length < 3; i++) await page.waitForTimeout(40);
      await page.waitForTimeout(200);
      assert.equal(await page.locator("#ledReqPane dd.led-deciding").count(), 0);
      assert.equal((await split())[1][1], w.ownWhole);
      // and opened again, its route isn't asked for again
      await back();
      await rows.nth(0).click();
      await dec.waitFor();
      assert.deepEqual(asked.map((a) => a.split("@")[0]), ["301", "999", "302"], "each route once");
      assert(asked.every((a) => /@\d{4}-\d\d-\d\d$/.test(a)), "by day");
      assert.deepEqual(errors, []);
    });
  }
}
