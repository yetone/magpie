// Run with Node's test runner and Playwright on the module path; see README.md.
// The Routing page's Model flow: a session of a dynamic group as a trace of
// which model answered when and where it changed to another (the owner:
// 查看完成一个任务或者一个 session 的模型流转). First the trace itself, from a
// made-up session (flow-session.cjs), without a browser; then the sheet.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { MODELS, cand, session, beside, serve } = require("./flow-session.cjs");

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const flow = (() => {
  const window = {};
  vm.runInNewContext(fs.readFileSync(path.join(assets, "plugins/routing/flow.js"), "utf8"), { window, Date });
  return window.routeFlow;
})();
// plain copies: what comes out of the other context isn't deepEqual to ours
const plain = (v) => JSON.parse(JSON.stringify(v));
const NOW = Date.UTC(2027, 0, 1, 9);
const seat = (r, tr) => {
  const provider = tr?.id || r.provider, model = tr?.model || r.model;
  const m = Object.values(MODELS).find((v) => v.provider === provider && v.model === model);
  return { provider, model, name: m?.name || provider, icon: m?.icon || "generic" };
};
const built = (rs, now = NOW) => flow.build(rs, now, seat);
const lane = (m, k) => m.lanes.find((l) => l.model === MODELS[k].model);

test("a session is laid out by task, by model and by the way between them", () => {
  const m = built(session(NOW));
  assert.deepEqual(plain(m.turns.map((u) => u.rs.length)), [1, 9, 5, 3, 3], "a task begins at each message of the user's");
  assert.deepEqual(plain(m.lanes.map((l) => l.model)), ["claude-opus-5-6", "gpt-6.3-astra", "claude-sonnet-5-6", "kimi-k3", "gemini-3.5-flash"], "the strongest first");
  assert.deepEqual(plain(m.lanes.map((l) => l.tier)), ["frontier", "frontier", "workhorse", "workhorse", "fast"]);
  // the conversation's own way: subagents and a compaction aren't on it
  assert.equal(m.way.filter((s) => s.side).length, 0);
  assert.deepEqual(plain(m.way.filter((s) => s.moved).map((s) => `${s.from.lane.model} > ${s.lane.model}`)), [
    "gemini-3.5-flash > claude-sonnet-5-6", "claude-sonnet-5-6 > claude-opus-5-6", "claude-opus-5-6 > kimi-k3",
    "kimi-k3 > claude-opus-5-6", "claude-opus-5-6 > gpt-6.3-astra", "gpt-6.3-astra > claude-sonnet-5-6",
  ]);
  // two subagents at once stand under the conversation's row, one each
  const subs = lane(m, "flash").spans.filter((s) => s.r.sub);
  assert.deepEqual(plain(subs.map((s) => s.row)), [1, 2]);
  assert.ok(m.way.every((s) => s.row === 0), "the conversation keeps the first row");
});

test("a request's time is its wait, its thinking and its writing", () => {
  const m = built(session(NOW));
  const opus = m.spans.find((s) => s.r.dynamic.escalateWhy === "loop");
  assert.equal(opus.think - opus.s, 1400, "it thought from its first token");
  assert.equal(opus.say - opus.think, 9800, "and wrote once it had");
  assert.equal(opus.e - opus.s, 21000);
  // the one that failed first is a mark of its own, on the model it asked,
  // and isn't the one that answered
  const two = m.spans.filter((s) => s.r.tries.length === 2);
  assert.deepEqual(plain(two.map((s) => [s.lane.model, s.bad, !!s.end, s.e - s.s])), [["claude-opus-5-6", true, false, 1900], ["gpt-6.3-astra", false, true, 26000]]);
  // one under way reaches to now, and grows with it
  const live = (n) => built(session(NOW), n).spans.find((s) => s.live);
  assert.equal(live(NOW).e, NOW);
  assert.equal(live(NOW + 5000).e, NOW + 5000);
  assert.equal(m.spans.filter((s) => s.live).length, 1);
});

test("a try canceled by the reader isn't a failure, and a reply with no first-token time came whole", () => {
  const rs = session(NOW, { turns: 1, live: false });
  rs[0].canceled = true;
  rs[0].tries[0].fail = "canceled";
  assert.equal(built(rs).spans[0].bad, false);
  const [r] = session(NOW, { turns: 1, live: false });
  r.tries[0].ttft = r.tries[0].firstText = 0;
  const [s] = built([r]).spans;
  assert.ok(s.whole && !s.wait && s.say === s.s, "nothing of it is said to be waiting");
});

test("hours away between tasks are cut short, and every moment still has its place", () => {
  const rs = session(NOW), m = built(rs), { axis } = m;
  // the tasks are minutes; the session took most of an afternoon
  const real = m.spans[m.spans.length - 1].e - m.spans[0].s, busy = axis.parts.filter((p) => !p.fold).reduce((n, p) => n + p.e - p.s, 0);
  assert.ok(real > 3 * 3600e3 && busy < 6 * 60e3, `${real} ${busy}`);
  assert.deepEqual(plain(axis.folds.map((f) => Math.round((f.e - f.s) / 60e3))), [1, 43, 6, 144], "each says its real length");
  const cut = axis.folds.reduce((n, f) => n + f.w - f.v, 0);
  assert.ok(cut <= axis.end * .3, `waits take ${cut} of ${axis.end}`);
  // work isn't: a second of it is as wide wherever it stands
  for (const p of axis.parts) if (!p.fold) assert.equal(p.w - p.v, p.e - p.s);
  for (const s of m.spans) for (const at of [s.s, (s.s + s.e) / 2, s.e]) assert.ok(Math.abs(axis.back(axis.at(at)) - at) < 1, "there and back");
  let was = -1;
  for (const s of m.spans.slice().sort((a, b) => a.s - b.s)) { const v = axis.at(s.s); assert.ok(v >= was, "in order"); was = v; }
  // and nothing at all is no trace, not a crash
  assert.equal(flow.axisOf([]).at(5), 0);
});

test("a task goes on with its tools' results, and one whose first request is elsewhere is still its own", () => {
  const [r] = session(NOW);
  const cut = (...as) => plain(built(as.map((affinity, n) => ({ ...r, id: n + 1, time: new Date(NOW + n * 60e3).toISOString(), affinity }))).turns.map((u) => u.rs.map((r) => r.id)));
  assert.deepEqual(cut({ turn: 1 }, { turn: 1, within: true }, { turn: 2 }, { turn: 2 }), [[1, 2], [3, 4]], "asked again, a message is the same task");
  assert.deepEqual(cut({ turn: 7 }, { turn: 1, within: true }, { turn: 2 }), [[1, 2], [3]], "compacted in the middle of a task");
  assert.deepEqual(cut({ turn: 1 }, { turn: 2, within: true }, { turn: 2, within: true }), [[1], [2, 3]], "the second's first request isn't here");
  assert.deepEqual(cut({ turn: 0 }, { turn: 0, within: true }), [[1, 2]], "no message counted");
});

test("with no turn named, a task begins where the classifier was asked", () => {
  const rs = session(NOW);
  for (const r of rs) delete r.affinity;
  assert.deepEqual(plain(built(rs).turns.map((u) => u.rs.length)), [1, 9, 5, 3, 3]);
});

test("a length of time reads as a clock's", () => {
  const got = [[0], [7400], [750e3], [3723e3], [1234, 500], [1234, 50], [-5]].map((a) => flow.stamp(...a));
  assert.deepEqual(got, ["0:00", "0:07", "12:30", "1:02:03", "0:01.2", "0:01.23", "0:00"]);
});

test("a session of thousands is laid out in a blink", () => {
  const rs = [];
  while (rs.length < 4000) rs.push(...session(NOW - (4000 - rs.length) * 6e5, { live: false, first: rs.length + 1 }));
  built(rs); // warm
  // the least of several: a busy machine makes any one of them long
  let least = Infinity;
  for (let i = 0; i < 7; i++) { const t = performance.now(); built(rs); least = Math.min(least, performance.now() - t); }
  assert.ok(least < 400, `${least}ms`);
});

// ---------- the sheet ----------

const engines = [["Chromium", () => chromium.launch({ channel: "chromium" })], ["WebKit", () => webkit.launch()]]
  .filter(([name]) => !process.env.BROWSER || name.toLowerCase() === process.env.BROWSER.toLowerCase());
const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",");
const WORDS = {
  en: { title: "Model flow", scopes: ["Task", "Session"], sum: "21 requests · 5 models · 6 switches", why: "stuck, moved up" },
  zh: { title: "模型流转", scopes: ["单轮任务", "整个会话"], sum: "21 个请求 · 5 个模型 · 切换 6 次", why: "卡住了，换更强的" },
  "zh-TW": { title: "模型流轉", scopes: ["單輪任務", "整個會話"], sum: "21 個請求 · 5 個模型 · 切換 6 次" },
  ja: { title: "モデルの流れ", scopes: ["タスク", "セッション"], sum: "21 件のリクエスト · 5 件のモデル" },
  de: { title: "Modellverlauf", scopes: ["Aufgabe", "Sitzung"], sum: "21 Anfragen · 5 Modelle" },
  // Korean says Thinking as it is, everywhere in magpie
  ko: { title: "모델 흐름", scopes: ["작업", "세션"], sum: "request 21건 · 모델 5개", kept: ["Thinking"] },
};

// page opens the Routing page with the group's session on it, and the sheet
async function sheet(browser, { width = 1280, lang = "en", still = true, open = true, whole, feed, before } = {}) {
  const now = Date.now(), all = session(now, { first: 100 }), other = session(now - 3600e3, { turns: 1, live: false, id: "s-2", first: 1, title: "What does the queue do on restart?" });
  const context = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: still ? "reduce" : "no-preference" });
  const page = await context.newPage(), errors = [], asked = [];
  page.setDefaultTimeout(20000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve({ lang, now, asked, feed, live: [...other, ...all.slice(-4), beside(now)], whole: { "s-1": all, "s-2": other, ...whole } }));
  await before?.(page);
  await page.goto("http://magpie.test/?view=routing");
  const button = page.locator(".rt-flow-b:visible");
  await button.first().waitFor();
  if (open) { await button.first().click(); await page.locator(".rt-flow-lane").first().waitFor(); }
  return { page, context, errors, asked, all, other, now, button };
}
const state = (page, f, arg) => page.evaluate(([f, arg]) => new Function("s", "arg", `return (${f})(s, arg)`)(window.routeFlow.shown.state, arg), [String(f), arg]);
const until = (page, f, arg) => page.waitForFunction(([f, arg]) => { const s = window.routeFlow?.shown?.state; return s && new Function("s", "arg", `return (${f})(s, arg)`)(s, arg); }, [String(f), arg], { polling: 50 });
// where a request's bar is on the screen: its last try's, or its nth
async function barOf(page, id, n = -1) {
  await until(page, (s, [id, n]) => !s.move && !s.dirty && s.hits.some((h) => h.s.r.id === id && (n < 0 ? h.s.end : h.s.i === n)), [id, n]);
  const box = await page.locator(".rt-flow-lanes").boundingBox();
  const h = await state(page, (s, [id, n]) => { const h = s.hits.find((h) => h.s.r.id === id && (n < 0 ? h.s.end : h.s.i === n)); return { x: (h.a + h.b) / 2 + 4, y: h.y + h.h / 2 }; }, [id, n]);
  return { x: box.x + h.x, y: box.y + h.y };
}
// the card of a request: its words on what it took, and why it went there
async function cardOf(page, id, n) {
  const at = await barOf(page, id, n), tip = page.locator(".rt-flow-tip");
  await page.mouse.move(at.x, at.y);
  await page.waitForFunction((id) => { const s = window.routeFlow.shown.state; return s.hot?.r.id === id; }, id, { polling: 50 });
  await tip.waitFor();
  return { say: await tip.locator(":scope > p").allTextContents(), why: await tip.locator("section p").allTextContents() };
}

const BEST = "Best score, 0.88 to 0.79 for kimi-k3: ahead on cost and response speed.";

for (const [engine, launch] of engines) {
  test(`${engine}: the session is read whole and told in every language, wide and narrow`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of [1280, 380]) await t.test(`${lang} at ${width}px`, async () => {
      const { page, context, errors, asked } = await sheet(browser, { lang, width });
      const w = WORDS[lang];
      // the page holds its last four requests; the rest is the history's
      await until(page, (s) => s.had.size === 21 && !s.loading);
      assert.deepEqual(asked.map((q) => Object.fromEntries(new URLSearchParams(q))), [{ agent: "codex", session: "s-1" }]);
      assert.equal(await page.locator(".rt-flow > .ehead > b").textContent(), w.title);
      assert.deepEqual(await page.locator(".rt-flow-scope .opt").allTextContents(), w.scopes);
      assert.ok((await page.locator(".rt-flow-sum").textContent()).includes(w.sum), await page.locator(".rt-flow-sum").textContent());
      assert.equal(await page.locator(".rt-flow-lane").count(), 5);
      if (lang !== "en") {
        const said = await page.locator(".rt-flow").evaluate((e) => e.innerText + [...e.querySelectorAll("[title], [aria-label]")].map((n) => n.title + " " + n.ariaLabel).join(" "));
        for (const k of ["Model flow", "Waiting", "Output", "Thinking", "Show in Routing", "Done", "requests", "switches", "frontier", "workhorse"].filter((k) => !w.kept?.includes(k))) assert.ok(!said.includes(k), `"${k}" is left in English: ${said}`);
      }
      // all of it is in the sheet, and nothing in it wider than it
      const out = await page.locator(".rt-flow").evaluate((e) => {
        const b = e.getBoundingClientRect();
        const past = [...e.querySelectorAll(".ehead *, .bar *, .rt-flow-main > *, .rt-flow-detail, .rt-flow-it > *:not(.who)")].filter((n) => {
          const r = n.getBoundingClientRect();
          return r.width && n.closest("svg") === null && (r.right > b.right + .5 || r.left < b.left - .5);
        }).map((n) => n.className);
        return { past, side: document.documentElement.scrollWidth - innerWidth, left: b.left, right: innerWidth - b.right, low: innerHeight - b.bottom };
      });
      assert.deepEqual(out.past, []);
      assert.ok(out.side <= 0 && out.left >= -.5 && out.right >= -.5 && out.low >= -.5, JSON.stringify(out));
      // a button's words are whole
      const clipped = await page.locator(".rt-flow .bar button, .rt-flow-scope .opt").evaluateAll((es) => es.filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent));
      assert.deepEqual(clipped, []);
      assert.deepEqual(errors, []);
      await context.close();
    });
  });

  test(`${engine}: a task on its own, and the way from one to the next`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const { page, errors } = await sheet(browser, {});
    await until(page, (s) => s.had.size === 21 && !s.loading);
    const n = page.locator(".rt-flow-steps .n"), sum = page.locator(".rt-flow-sum"), back = page.locator(".rt-flow-step").first(), on = page.locator(".rt-flow-step").last();
    await page.locator(".rt-flow-scope .opt").first().click();
    assert.equal(await n.textContent(), "5 / 5", "the task of the request it was opened from");
    assert.equal(await on.isDisabled(), true);
    for (let i = 0; i < 3; i++) await back.click();
    assert.equal(await n.textContent(), "2 / 5");
    assert.match(await sum.textContent(), /9 requests · 3 models · 1 switch · /);
    // only that task's models have a lane, and all of it is in sight
    assert.deepEqual(await state(page, (s) => [...s.lanes].filter(([, v]) => v.o).map(([k]) => k.split("\n")[1])), ["claude-opus-5-6", "claude-sonnet-5-6", "gemini-3.5-flash"]);
    const fits = await state(page, (s) => { const u = s.m.turns[1]; return [s.a - s.m.axis.at(u.s), s.b - s.m.axis.at(u.e)]; });
    assert.ok(fits.every((v) => Math.abs(v) < 1), String(fits));
    // the whole session again
    await page.locator(".rt-flow-scope .opt").last().click();
    assert.match(await sum.textContent(), /21 requests/);
    assert.equal(await page.locator(".rt-flow-steps .n").count(), 0);
    // a task's band opens it: the longest one's
    const top = await page.locator(".rt-flow-top").boundingBox();
    const mid = await state(page, (s) => { const u = s.m.turns[1]; return ((s.m.axis.at(u.s) + s.m.axis.at(u.e)) / 2 - s.a) / (s.b - s.a); });
    await page.mouse.click(top.x + mid * (top.width - 18), top.y + 30);
    assert.equal(await n.textContent(), "2 / 5");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a request says what it took and why it went where it did`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const { page, all, errors } = await sheet(browser, {});
    await until(page, (s) => s.had.size === 21 && !s.loading);
    const loop = all.find((r) => r.dynamic.escalateWhy === "loop"), tip = page.locator(".rt-flow-tip"), detail = page.locator(".rt-flow-detail");
    const at = await barOf(page, loop.id);
    await page.mouse.move(at.x, at.y);
    await tip.waitFor();
    const said = await tip.innerText();
    for (const w of ["claude-opus-5-6", "Waiting", "Thinking", "Output", "high"]) assert.ok(said.includes(w), said);
    await page.mouse.click(at.x, at.y);
    assert.equal(await page.locator(".rt-flow-it b").textContent(), "claude-opus-5-6");
    assert.match(await page.locator(".rt-flow-why").textContent(), /loop|stuck|frontier|opus/i);
    assert.deepEqual(await detail.locator(".ph").allInnerTexts().then((v) => v.map((s) => s.replace(/\s+/g, " ").trim())), ["Waiting 1.4 s", "Thinking 9.8 s", "Output 9.8 s"]);
    // picking one moves nothing: the sheet is as tall for each
    const tall = () => page.locator(".rt-flow").evaluate((e) => e.offsetHeight), h = await tall();
    // the arrows go from one request to the next, in the order they ran
    await page.locator(".rt-flow-field").focus();
    await page.keyboard.press("ArrowRight");
    assert.equal(await state(page, (s) => s.sel), loop.id + 1);
    await page.keyboard.press("ArrowLeft");
    await page.keyboard.press("ArrowLeft");
    assert.equal(await state(page, (s) => s.sel), loop.id - 1);
    assert.equal(await tall(), h);
    // the one that asked another model first says how that went
    const two = all.find((r) => r.tries.length === 2);
    const b = await barOf(page, two.id);
    await page.mouse.click(b.x, b.y);
    assert.match(await detail.locator(".bad").textContent(), /^claude-opus-5-6: \S/);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the card says why this model was chosen`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const { page, all, errors } = await sheet(browser, {});
    await until(page, (s) => s.had.size === 21 && !s.loading);
    const d = (f) => all.find((r) => f(r.dynamic, r)).id;
    const qa = d((d) => d.task === "qa"), debug = d((d) => d.task === "debug" && d.phase === "main"), two = d((d, r) => r.tries.length === 2);
    const asks = "Debugging, difficulty 1.6: asks for a Workhorse model.", close = "Best score, 0.81 to 0.80 for kimi-k3: ahead on task fit.";
    assert.deepEqual(await cardOf(page, qa), { say: ["Fast"], why: ["Question, difficulty 0.4: asks for a Fast model.", BEST] });
    assert.deepEqual(await cardOf(page, debug), { say: ["Workhorse · medium"], why: [asks, close] });
    // the turn's other requests stay on it, for the same reason
    assert.deepEqual((await cardOf(page, debug + 1)).why, ["Stays for the rest of the turn.", asks, close]);
    assert.deepEqual((await cardOf(page, debug + 2)).why, ["Side work: a fast model is enough."]);
    const loop = d((d) => d.escalateWhy === "loop");
    assert.deepEqual(await cardOf(page, loop), { say: ["Frontier · high"], why: ["The last turn got stuck: asks for a Frontier model."] });
    assert.deepEqual((await cardOf(page, loop + 1)).why, ["Stays for the rest of the turn.", "The last turn got stuck: asks for a Frontier model."]);
    // level on all but the total: nothing is said to be ahead
    assert.equal((await cardOf(page, d((d) => d.task === "coding"))).why[1], "Best score, 0.84 to 0.84 for claude-sonnet-5-6.");
    // a try that failed was the pick; the one after it took over from it
    const first = await cardOf(page, two, 0);
    assert.match(first.say[0], /^Frontier · .*rate limited$/);
    assert.deepEqual(first.why, ["Architecture, difficulty 2.8: asks for a Frontier model.", "Best score, 0.78 to 0.74 for gpt-6.3-astra: ahead on response speed."]);
    assert.deepEqual(await cardOf(page, two), { say: ["Frontier · xhigh"], why: ["Took over from claude-opus-5-6: rate limited."] });
    assert.deepEqual((await cardOf(page, two + 1)).why, ["Stays for the rest of the turn.", "Took over from claude-opus-5-6: rate limited."], "not the reason the one before it was picked for");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the card says what else decided it, and reads the route of one no classifier picked`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    // turns of one request each, ids from 300, each picked for another reason
    const [a] = session(Date.now() - 3600e3, { turns: 1, live: false }), rows = [], full = [];
    const add = (says, o = {}) => {
      const n = rows.length, time = new Date(Date.parse(a.time) + n * 9e3).toISOString();
      rows.push({ ...a, id: 300 + n, time, tries: a.tries.map((tr) => ({ ...tr, start: time })), affinity: { mode: "turn", turn: n + 1, within: false }, dynamic: { ...a.dynamic, ...says }, ...o });
    };
    const warm = [cand("flash", .8, .9, .7, .9, .9, .1), cand("kimi", .75, .95, .7, .9)];
    add({ probe: true });
    add({ cacheKept: true, cacheTokens: 5000, top: warm });
    add({ cacheKept: true, cacheTokens: 5000, top: [{ ...warm[0], total: .9 }, warm[1]] });
    add({ floor: "workhorse", targetTier: "workhorse" });
    add({ phase: "outgrown", escalated: true, escalateWhy: "outgrown" });
    add({}, { dynamic: undefined });
    add({ top: [cand("flash", .7, .9, .7, .9), cand("kimi", .8, .95, .7, .9)] });
    // its pick failed and one of a lower tier, picked by nothing here, took over
    const [tr] = a.tries, at = (n) => new Date(Date.parse(a.time) + 7 * 9e3 + n).toISOString();
    add({ pickedModel: "claude/claude-opus-5-6", pickedTier: "frontier", targetTier: "frontier", top: [cand("opus", .8, .9, .7, .9), cand("kimi", .7, .9, .7, .9)] }, {
      provider: "kimi", order: [a.order[0], ...["claude claude-opus-5-6", "kimi kimi-k3"].map((v) => { const [id, model] = v.split(" "); return { ...a.order[0], id, provider: id, name: id, model }; })],
      tries: [{ ...tr, id: "claude", model: "claude-opus-5-6", start: at(0), ms: 900, status: 402, fail: "credit" }, { ...tr, id: "kimi", model: "kimi-k3", start: at(1000) }],
    });
    const ruled = { ...rows[5], rule: { n: 2, turn: 6, begins: true, use: "google/gemini-3.5-flash", when: [] } };
    const { page, errors } = await sheet(browser, {
      whole: { "s-1": rows },
      before: (page) => page.route("**/api/gateway/route?*", (route) => { full.push(new URL(route.request().url()).searchParams.get("id")); return route.fulfill({ json: ruled }); }),
    });
    await until(page, (s) => s.had.size >= 8 && !s.loading);
    const why = async (n) => (await cardOf(page, 300 + n)).why, q = "Question, difficulty 0.4: asks for a Fast model.";
    assert.deepEqual(await why(0), [q, "Its speed wasn't measured lately, so it takes this turn to be timed."]);
    assert.deepEqual(await why(1), [q, "It has this conversation cached."], "its cache is what put it ahead");
    assert.deepEqual(await why(2), [q, "Best score, 0.90 to 0.75 for kimi-k3."], "ahead without its cache");
    assert.deepEqual(await why(3), ["Question, difficulty 0.4: the group asks for Workhorse or stronger.", BEST]);
    assert.deepEqual(await why(4), ["The conversation outgrew the model before."]);
    assert.deepEqual(await why(6), [q], "another scored higher, so it isn't said to be the best");
    assert.deepEqual(await cardOf(page, 307), { say: ["Workhorse"], why: ["Took over from claude-opus-5-6: out of credit."] }, "its own tier, not the pick's");
    assert.deepEqual(full, [], "a pick of the classifier's needs nothing more read");
    // the card under the still pointer says it once the route has been read
    await why(5);
    await page.waitForFunction(() => /rule 2/i.test(document.querySelector(".rt-flow-tip section")?.textContent || ""));
    await why(4);
    assert.match((await why(5)).join(" "), /rule 2/i);
    assert.deepEqual(full, ["305"], "read once");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: why it was chosen is told in every language, and the card stays in the sheet`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of [1280, 380]) await t.test(`${lang} at ${width}px`, async () => {
      const { page, context, all, errors } = await sheet(browser, { lang, width });
      await until(page, (s) => s.had.size === 21 && !s.loading);
      const two = all.find((r) => r.tries.length === 2).id, loop = all.find((r) => r.dynamic.escalateWhy === "loop").id, debug = all.find((r) => r.dynamic.task === "debug").id;
      for (const [id, n] of [[all[0].id], [debug], [debug + 1], [debug + 2], [loop], [two, 0], [two]]) {
        const { why } = await cardOf(page, id, n);
        assert.ok(why.length && why.every((w) => w && !/[{}]|undefined|NaN/.test(w)), why.join(" | "));
        if (lang !== "en") assert.ok(!/asks for|Best score|ahead on|Took over|Side work|got stuck|Stays for|difficulty|task fit|response speed|stability/.test(why.join(" ")), why.join(" | "));
        if (lang === "zh" && id === all[0].id) assert.deepEqual(why, ["问答，难度 0.4，要用快速模型。", "得分最高：0.88，kimi-k3 是 0.79。赢在费用和速度。"]);
        const out = await page.locator(".rt-flow-tip").evaluate((e) => {
          const b = e.getBoundingClientRect(), m = document.querySelector(".rt-flow").getBoundingClientRect();
          return [m.left - b.left, b.right - m.right, m.top - b.top, b.bottom - innerHeight, e.scrollWidth - e.clientWidth];
        });
        assert.ok(out.every((v) => v <= .5), `${id}: ${out}`);
      }
      assert.deepEqual(errors, []);
      await context.close();
    });
  });

  test(`${engine}: a part of it is looked at closer, and all of it is a key away`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const { page, errors } = await sheet(browser, {});
    await until(page, (s) => s.had.size === 21 && !s.loading);
    const span = () => state(page, (s) => s.b - s.a), all = await span();
    const box = await page.locator(".rt-flow-lanes").boundingBox();
    // zoomed about the pointer: what is under it stays under it
    const under = () => state(page, (s, k) => s.a + k * (s.b - s.a), .5);
    await page.mouse.move(box.x + 4 + (box.width - 22) / 2, box.y + 30);
    const was = await under();
    await page.keyboard.down("Control");
    await page.mouse.wheel(0, -50);
    await page.keyboard.up("Control");
    await until(page, (s, all) => s.b - s.a < all * .7, all);
    assert.ok(Math.abs(await under() - was) < all * .004, `${await under()} ${was}`);
    // dragged along by the hand
    const a = await state(page, (s) => s.a);
    await page.mouse.down();
    await page.mouse.move(box.x + box.width / 2 - 80, box.y + 30, { steps: 4 });
    await page.mouse.up();
    assert.ok(await state(page, (s) => s.a) > a, "to later ones");
    await page.locator(".rt-flow-field").focus();
    await page.keyboard.press("0");
    // its last request is under way, so the whole is longer than it was
    assert.ok(await state(page, (s) => s.fit && s.a === 0 && Math.abs(s.b - s.m.axis.end) < 1), "the whole again");
    // a stretch drawn on the overview is what the lanes show
    const over = await page.locator(".rt-flow-over").boundingBox();
    await page.mouse.move(over.x + over.width * .25, over.y + 20);
    await page.mouse.down();
    await page.mouse.move(over.x + over.width * .5, over.y + 20, { steps: 4 });
    await page.mouse.up();
    const part = await state(page, (s) => [s.a / s.m.axis.end, s.b / s.m.axis.end]);
    assert.ok(Math.abs(part[0] - .25) < .01 && Math.abs(part[1] - .5) < .01, String(part));
    // zoomed in as far as it goes, and never past its ends
    for (let i = 0; i < 40; i++) await page.keyboard.press("+");
    for (let i = 0; i < 60; i++) await page.keyboard.press("d");
    const [lo, hi, end] = await state(page, (s) => [s.a, s.b, s.m.axis.end]);
    assert.ok(lo >= 0 && hi <= end + .5 && hi - lo >= 119, `${lo} ${hi} ${end}`);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the overview's marks are worked out once, and again for a new width or a new request`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    // everything has ended, so nothing but the hand moves it
    const long = session(Date.now() - 3600e3, { first: 100, turns: 60, live: false });
    let give, once = false;
    const fed = new Promise((ok) => { give = ok; });
    const { page, errors } = await sheet(browser, { whole: { "s-1": long }, feed: async () => { if (once) return null; once = true; return fed; } });
    await until(page, (s, n) => s.had.size >= n && !s.loading && !s.move, long.length);
    // the next draw of the overview: its marks and their places, where the
    // last one ends, and how often a moment was looked up for the whole draw
    const drawn = (f) => page.evaluate(async (f) => {
      const g = document.querySelector(".rt-flow-over").getContext("2d"), s = window.routeFlow.shown.state, own = Object.getPrototypeOf(g), { axis } = s.m, at = axis.at;
      const n = { marks: 0, places: 0, right: 0, asked: 0, wide: 0 };
      g.fillRect = function (x, y, w, h) { n.marks++; n.places += n.marks * x; n.right = Math.max(n.right, x + w); return own.fillRect.call(this, x, y, w, h); };
      axis.at = (ms) => { n.asked++; return at(ms); };
      new Function("s", f)(s);
      while (!n.marks) await new Promise(requestAnimationFrame);
      delete g.fillRect; axis.at = at;
      n.wide = g.canvas.clientWidth; n.spans = s.m.spans.length;
      return n;
    }, f);
    // the hand looks at another part, near enough to see one task
    const move = (k) => drawn(`document.querySelector(".rt-flow-field").dispatchEvent(new KeyboardEvent("keydown", { key: "${k}", bubbles: true }));`);
    for (let i = 0; i < 12; i++) await page.locator(".rt-flow-field").press("+");
    const one = await move("d"), two = await move("a");
    assert.ok(one.marks > 60 && one.marks === two.marks && one.places === two.places, JSON.stringify([one, two]));
    // the lanes look up where each request begins and the axis its ticks;
    // the overview, worked out again, would take two for a request on top
    assert.ok(two.asked < 1.5 * two.spans, `${two.asked} moments looked up in a draw of ${two.spans} requests`);
    assert.ok(Math.abs(two.right - (two.wide - 1)) < 1.5, JSON.stringify(two));
    await page.setViewportSize({ width: 1000, height: 860 });
    await page.waitForFunction((w) => document.querySelector(".rt-flow-over").clientWidth < w - 100, two.wide);
    const slim = await move("d");
    assert.ok(slim.wide < two.wide - 100 && Math.abs(slim.right - (slim.wide - 1)) < 1.5, JSON.stringify(slim));
    // one more request, an hour on
    const last = long[long.length - 1], time = new Date(Date.now() - 20e3).toISOString(), n = await state(page, (s) => s.had.size);
    give([{ ...last, id: last.id + 1000, time, tries: [{ ...last.tries[0], start: time }] }]);
    await until(page, (s, n) => s.had.size === n + 1, n);
    const more = await move("a");
    assert.ok(more.spans === slim.spans + 1 && more.places !== slim.places && Math.abs(more.right - (more.wide - 1)) < 1.5, JSON.stringify([slim, more]));
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a request under way grows, and the next one joins it`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    let give;
    const fed = new Promise((ok) => { give = ok; });
    let once = false;
    const { page, all, now, errors } = await sheet(browser, { feed: async () => { if (once) return null; once = true; return fed; } });
    await until(page, (s) => s.had.size === 21 && !s.loading);
    const live = all[all.length - 1], len = () => state(page, (s) => { const x = s.m.spans.find((x) => x.live); return x && x.e - x.s; });
    const first = await len();
    await until(page, (s, first) => { const x = s.m.spans.find((x) => x.live); return x.e - x.s > first + 300; }, first);
    assert.ok(await state(page, (s) => s.fit && Math.abs(s.b - s.m.axis.end) < 1), "all of it stays in sight");
    // it ends, and the loop moves the next to the frontier model
    const ms = Date.now() - Date.parse(live.time), ended = { ...live, done: true, status: 200, ms, out: 400, tries: [{ ...live.tries[0], done: true, status: 200, ms, ttft: 1100, firstText: 1100 }] };
    const next = { ...all.find((r) => r.dynamic.escalateWhy === "loop"), id: live.id + 1, time: new Date(Date.now()).toISOString(), done: false, ms: 0, status: 0, affinity: { ...live.affinity } };
    next.tries = [{ id: "claude", model: "claude-opus-5-6", effort: "high", start: next.time, done: false }];
    // another agent's isn't of this session
    give([ended, next, { ...beside(now), id: 901 }]);
    await until(page, (s) => s.had.size === 22);
    assert.deepEqual(await state(page, (s) => { const w = s.m.way.slice(-2); return [w[0].live, w[0].lane.model, w[1].live, w[1].lane.model, w[1].moved]; }), [false, "claude-sonnet-5-6", true, "claude-opus-5-6", true]);
    await page.waitForFunction(() => /22 requests · 5 models · 7 switches/.test(document.querySelector(".rt-flow-sum").textContent));
    // closed, it draws and listens no more
    await page.keyboard.press("Escape");
    await page.waitForFunction(() => !document.querySelector(".rt-flow") && !window.routeFlow.shown);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a long session with a request under way is drawn as the time shows, not with every beat`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const long = session(Date.now(), { first: 100, turns: 60 });
    const { page, errors } = await sheet(browser, { still: false, whole: { "s-1": long } });
    await until(page, (s, n) => s.had.size === n && !s.loading && !s.move && s.m.spans.some((x) => x.live), long.length);
    // what goes by in ms: draws, the times the session was laid out and the
    // width was asked for, how much longer the request is, how far that is
    // on the screen
    const watch = (ms) => page.evaluate(async (ms) => {
      const lanes = document.querySelector(".rt-flow-lanes"), main = lanes.closest(".rt-flow-main"), n = { draws: 0, built: 0, widths: 0 };
      const own = (o, k) => { while (o && !Object.getOwnPropertyDescriptor(o, k)) o = Object.getPrototypeOf(o); return Object.getOwnPropertyDescriptor(o, k); };
      const g = lanes.getContext("2d"), wide = own(main, "clientWidth"), s = window.routeFlow.shown.state;
      const len = () => s.m.spans[s.m.spans.length - 1].e, said = () => document.querySelector(".rt-flow-parts .ph:last-of-type em").textContent;
      g.clearRect = function (...a) { n.draws++; return Object.getPrototypeOf(g).clearRect.apply(this, a); };
      Object.defineProperty(main, "clientWidth", { configurable: true, get() { n.widths++; return wide.get.call(this); } });
      let m = s.m;
      Object.defineProperty(s, "m", { configurable: true, enumerable: true, get: () => m, set(v) { n.built++; m = v; } });
      const from = len(), word = said(), t0 = performance.now();
      await new Promise((ok) => setTimeout(ok, ms));
      const took = performance.now() - t0;
      delete g.clearRect; delete main.clientWidth;
      Object.defineProperty(s, "m", { configurable: true, enumerable: true, writable: true, value: m });
      return { ...n, grew: len() - from, took, word, now: said(), px: took / (s.b - s.a) * main.clientWidth * devicePixelRatio, beats: took / 80 };
    }, ms);
    const far = await watch(4000);
    // its seconds go on, and nothing is drawn in between that nobody can see
    assert.ok(far.grew > far.took - 2000 && far.word !== far.now, `it stood still: ${JSON.stringify(far)}`);
    assert.ok(far.px < 1 && far.draws <= 3, `${far.draws} draws for ${far.px.toFixed(2)} px, of ${Math.round(far.beats)} beats`);
    // the words alone take no new layout of the whole session
    assert.ok(far.built <= 3, `laid out ${far.built} times for ${far.draws} draws`);
    // its own task fills the sheet, and there it is seen to grow
    await page.locator(".rt-flow-scope .opt").first().click();
    await until(page, (s) => s.scope === "turn" && !s.move);
    const near = await watch(2000);
    assert.ok(near.px > 10 && near.draws >= 4 && near.built >= 4, `${near.draws} draws and ${near.built} layouts for ${near.px.toFixed(1)} px`);
    // a draw places thousands of points by the sheet's width and asks for it once
    assert.ok(near.widths <= near.beats * 4 + near.draws * 8, `the width was asked for ${near.widths} times in ${near.draws} draws`);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: another session of the group, one that can't be read, and one read again`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    let broken = true;
    const { page, asked, errors } = await sheet(browser, {
      before: (page) => page.route("**/api/gateway/session-trace?*s-2*", (r) => broken ? r.fulfill({ status: 500, contentType: "text/plain", body: "the disk is away" }) : r.fallback()),
    });
    await until(page, (s) => s.had.size === 21 && !s.loading);
    const pick = page.locator(".rt-flow-sess");
    await pick.click();
    const items = page.locator(".row-menu .rm-item");
    assert.deepEqual(await items.allTextContents(), ["Fix the flaky upload queue", "What does the queue do on restart?"]);
    await items.nth(1).click();
    // what the page has of it is shown even when the rest can't be read
    await until(page, (s) => s.ask.session === "s-2" && !s.loading);
    assert.equal(await pick.textContent(), "What does the queue do on restart?");
    assert.equal(await page.locator(".rt-flow-lane").count(), 1);
    assert.equal(await page.locator(".rt-flow-scope .opt").count(), 0, "one task has nothing to go between");
    broken = false;
    await pick.click();
    await items.first().click();
    await until(page, (s) => s.ask.session === "s-1" && s.had.size === 21 && !s.loading);
    assert.deepEqual(asked, ["?agent=codex&session=s-1", "?agent=codex&session=s-1"]);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a session none of whose requests can be read says why, and is read again`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    let broken = true;
    const { page, errors } = await sheet(browser, { before: (page) => page.route("**/api/gateway/session-trace?*s-2*", (r) => broken ? r.fulfill({ status: 500, contentType: "text/plain", body: "the disk is away" }) : r.fallback()) });
    // the page's own words for it, taken from its next opening; then a
    // session it has let go of, and one that nothing is kept of
    await page.evaluate(() => { const f = window.routeFlow, was = f.open; f.open = (x, ask) => { window.flowBox = x; was(x, ask); }; });
    await page.keyboard.press("Escape");
    await page.waitForFunction(() => !document.querySelector(".rt-flow"));
    await page.locator(".rt-flow-b:visible").first().click();
    const gone = (session, agent) => page.evaluate(([session, agent]) => {
      window.flowBox.routes = () => [];
      window.routeFlow.open(window.flowBox, { agent, session, conv: "", gid: "auto", seed: [], name: "Gone" });
    }, [session, agent]);
    await gone("s-2", "codex");
    const note = page.locator(".rt-flow-note");
    await note.getByText("the disk is away").waitFor();
    broken = false;
    await note.getByRole("button", { name: "Try again" }).click();
    await until(page, (s) => s.had.size === 1 && !s.loading);
    assert.equal(await note.isVisible(), false);
    assert.equal(await page.locator(".rt-flow-lane").count(), 1);
    await gone("s-3", "codex");
    await note.getByText("No requests of this session are kept.").waitFor();
    assert.equal(await page.locator(".rt-flow-sum").textContent(), "");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: opening it leaves the page where it is, and only a dynamic group has it`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const { page, button, errors } = await sheet(browser, { open: false, still: false });
    assert.equal(await button.count(), 1, "Pi's own route has no trace");
    assert.equal(await button.getAttribute("aria-label"), "Model flow of Autopilot");
    const at = () => page.evaluate(() => [...document.querySelectorAll(".view")].map((v) => v.scrollTop).join());
    const row = page.locator("li.rt-sub:visible").first(), folded = () => row.getAttribute("class"), was = [await at(), await folded()];
    await button.click();
    await page.locator(".rt-flow-lane").first().waitFor();
    assert.deepEqual([await at(), await folded()], was, "neither scrolled nor folded the group");
    // from one scope to the other the lanes glide, and end where they should
    await until(page, (s) => s.had.size === 21 && !s.loading);
    await page.locator(".rt-flow-scope .opt").first().click();
    await until(page, (s) => !s.move && s.scope === "turn" && Math.abs(s.b - s.m.axis.at(s.m.turns[4].e)) < 60);
    // the request told of, back on the page
    await page.getByRole("button", { name: "Show in Routing" }).click();
    await page.waitForFunction(() => !document.querySelector(".rt-flow"));
    assert.deepEqual(errors, []);
  });
}
