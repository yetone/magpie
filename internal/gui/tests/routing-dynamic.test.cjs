// Run with Node's test runner and Playwright on the module path; see README.md.
// Dynamic routing mode on routing groups: live virtual lanes on cards,
// policy controls (Objective / Minimum tier / Auto-escalate / Side-call
// offload), "All models (*)" quick pattern button, auto-filled classifier on
// mode switch, suspended rules notice, and explainable DynamicDecision trace
// details. Tested in Chromium and WebKit, English and Chinese.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { settled } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "a/opus", name: "Opus", providerName: "A", icon: "generic" },
  { id: "b/sonnet", name: "Sonnet", providerName: "B", icon: "generic" },
  { id: "c/mini", name: "Mini", providerName: "C", icon: "generic" },
];
const info = [
  { id: "a/opus", ready: true },
  { id: "b/sonnet", ready: true },
  { id: "c/mini", ready: true },
];

const dynLanes = {
  goal: "balanced",
  floor: "workhorse",
  total: 3,
  frontier: { tier: "frontier", model: "a/opus", provider: "a", name: "A", score: 0.91, ttftMs: 900, tps: 65, health: 0.96, count: 1 },
  workhorse: { tier: "workhorse", model: "b/sonnet", provider: "b", name: "B", score: 0.87, ttftMs: 650, tps: 80, health: 0.97, count: 1 },
  fast: { tier: "fast", model: "c/mini", provider: "c", name: "C", score: 0.89, ttftMs: 320, tps: 120, health: 0.98, count: 1 },
};

const words = {
  en: {
    edit: "Edit", save: "Save", routing: "Routing", dynamic: "Dynamic",
    balanced: "Balanced", saver: "Quota saver", workhorse: "Workhorse", frontier: "Frontier",
    floorTag: "Floor: Workhorse", allBtn: "All models (*)",
    rulesWait: "The rules wait while Dynamic routing is active.",
    policy: "Dynamic policy", off: "Off",
    traceLead: "Dynamic routing (Balanced) classified this debug turn at 2.4/3",
    traceEsc: "Escalated (classifier).",
    traceTop: "Dynamic top candidates:",
  },
  zh: {
    edit: "编辑", save: "保存", routing: "路由", dynamic: "动态路由",
    balanced: "适中", saver: "省额优先", workhorse: "主力", frontier: "旗舰",
    floorTag: "保底：主力", allBtn: "全部模型 (*)",
    rulesWait: "动态路由开启期间，规则暂不生效。",
    policy: "动态策略", off: "关",
    traceLead: "动态路由（适中）判定本轮 debug 难度为 2.4/3",
    traceEsc: "已自动升级（classifier）。",
    traceTop: "动态路由候选评分：",
  },
};

function serve(lang, posts) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  let groupsList = [
    {
      id: "dyn", name: "Autopilot", members: ["a/opus", "b/sonnet", "c/mini"], ready: true, memberInfo: info,
      routing: "dynamic", classifier: "c/mini",
      dynamic: { goal: "balanced", floor: "workhorse", noEscalate: false, noOffload: false },
      dynamicLanes: dynLanes,
      rules: [{ use: "a/opus", tokens: 100000 }],
    },
    {
      id: "plain", name: "Plain", members: ["a/opus", "b/sonnet", "c/mini"], ready: true, memberInfo: info,
      routing: "order",
    },
  ];
  const traceRoute = {
    id: 1, time: new Date().toISOString(), agent: "codex", model: "group/dyn", provider: "a", done: true,
    group: { id: "dyn", name: "Autopilot", routing: "dynamic", members: ["a/opus", "b/sonnet", "c/mini"] },
    order: [
      { id: "a", provider: "a", name: "A", model: "opus", kind: "key", known: false },
      { id: "b", provider: "b", name: "B", model: "sonnet", kind: "key", known: false },
    ],
    tries: [{ id: "a", model: "opus", status: 200, done: true, millis: 920 }],
    dynamic: {
      goal: "balanced", floor: "workhorse", phase: "main", task: "debug", difficulty: 2.4,
      targetTier: "frontier", pickedTier: "frontier", pickedModel: "a/opus", pickedEffort: "high",
      escalated: true, escalateWhy: "classifier", cacheKept: false,
      classifierBy: "c/mini", classifierVia: "chat", classifierMs: 145,
      top: [
        { model: "a/opus", tier: "frontier", total: 0.91, quality: 0.95, speed: 0.85, cost: 0.65, health: 0.96 },
        { model: "b/sonnet", tier: "workhorse", total: 0.72, quality: 0.30, speed: 0.90, cost: 0.82, health: 0.97 },
      ],
    },
  };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [traceRoute] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], decisions: [], suggestedClassifier: "c/mini", groups: groupsList });
    if (url.pathname === "/api/groups/savings" || url.pathname === "/api/groups/saved") return json({});
    if (url.pathname === "/api/groups/plan") return json({ depends: "dynamic", rows: [] });
    if (url.pathname === "/api/groups/save") {
      const body = JSON.parse(r.request().postData() || "{}");
      posts.push(body);
      groupsList = groupsList.map((g) => g.id === body.id ? { ...g, ...body, dynamicLanes: body.routing === "dynamic" ? dynLanes : undefined } : g);
      return json({ models, pools: [], deciders: [], decisions: [], suggestedClassifier: "c/mini", groups: groupsList });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    const w = words[lang];
    test(`${engine} ${lang}: dynamic routing group card, editor policy, and trace explanation`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 800 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
      await page.route("**/*", serve(lang, posts));
      await page.goto("http://magpie.test/?view=groups");

      // 1. Dynamic group card displays live lanes, goal/floor tags, and idle rules tag.
      const card = page.locator(".rt-group[data-id=dyn]");
      await card.waitFor();
      assert.equal(await card.locator(".rt-groute").textContent(), w.dynamic);
      assert.equal(await card.locator(".rt-dyngoal").textContent(), w.balanced);
      assert.equal(await card.locator(".rt-dynfloor").textContent(), w.floorTag);
      assert.equal(await card.locator(".rt-dynlane").count(), 3);
      assert.match(await card.locator(".tag.idle").getAttribute("title"), new RegExp("^" + w.rulesWait.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));

      // 2. Quick-switching Plain group to Dynamic auto-fills suggestedClassifier and saves.
      const plain = page.locator(".rt-group[data-id=plain]");
      await plain.locator(".rt-groute").click();
      await page.locator(".proto-menu .pm-item", { hasText: w.dynamic }).click();
      await page.waitForFunction(() => document.querySelector(".rt-group[data-id=plain] .rt-dyngoal"));
      assert.equal(posts.length, 1);
      assert.equal(posts[0].id, "plain");
      assert.equal(posts[0].routing, "dynamic");
      assert.equal(posts[0].classifier, "c/mini");

      // 3. Editor displays Dynamic policy, All models (*) quick button, Turn classifier, and hides Rules list.
      await card.locator("button", { hasText: w.edit }).click();
      const ed = page.locator(".rt-gedit");
      await ed.waitFor();
      await settled(page);
      assert.ok((await ed.innerText()).includes(w.rulesWait));
      assert.equal(await ed.locator(".rt-rules .fbl").isHidden(), true, "rules list hidden in dynamic mode");
      assert.equal(await ed.locator(".rt-classifier").isVisible(), true, "classifier picker visible in dynamic mode");
      const allBtn = ed.locator(".rt-allbtn");
      assert.equal(await allBtn.isVisible(), true);
      await allBtn.click();
      assert.equal(await allBtn.isHidden(), true, "All models (*) button hides once * is added");

      // Change Objective -> Quota saver, Floor -> Frontier, Auto-escalate -> Off, and save.
      const dynBox = ed.locator(".rt-dynbox");
      await dynBox.locator(".rt-dynrow").nth(0).locator(".opt", { hasText: w.saver }).click();
      await dynBox.locator(".rt-dynrow").nth(1).locator(".opt", { hasText: w.frontier }).click();
      await dynBox.locator(".rt-dynrow").nth(2).locator(".opt", { hasText: w.off }).click();
      await ed.locator("button.primary", { hasText: w.save }).click();
      await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
      const saved = posts.at(-1);
      assert.equal(saved.id, "dyn");
      assert.equal(saved.routing, "dynamic");
      assert.deepEqual(saved.match, ["*"]);
      assert.deepEqual(saved.dynamic, { goal: "saver", floor: "frontier", noEscalate: true, noOffload: false });
      assert.equal(saved.classifier, "c/mini");

      // 4. Trace page renders DynamicDecision lead story and candidate breakdown.
      await page.goto("http://magpie.test/?view=routing");
      await page.waitForFunction((lead) => document.documentElement.innerText.includes(lead), w.traceLead);
      const bodyText = await page.evaluate(() => document.documentElement.innerText);
      assert.ok(bodyText.includes(w.traceEsc), "trace missing escalation note");
      assert.ok(bodyText.includes(w.traceTop), "trace missing top candidate scores");
      assert.deepEqual(errors, []);
    });
  }
}
