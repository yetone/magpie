// Run with Node's test runner and Playwright on the module path; see README.md.
// Smart routing ("dynamic") on routing groups: live virtual lanes on cards,
// policy controls (Objective / Minimum tier / Auto-escalate / Side-call
// offload), "All models (*)" quick pattern button, auto-filled classifier on
// mode switch, suspended rules notice, and explainable DynamicDecision trace
// details. The Routing page's stage names the group Dynamic: MODES had no
// entry for it, so the chip read "dynamic" and the line under the name said no
// plugin serves this routing and requests go in their listed order. Tested in
// Chromium and WebKit, English and Chinese; the stage's words in every language.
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

// every routing a group can have is named, and told in one line, on the stage
test("no group routing is without its name and line on the Routing page", async () => {
  const src = await fs.readFile(path.join(assets, "plugins/routing/client.js"), "utf8");
  const of = (name, close) => { const at = src.indexOf(`  const ${name} = `); assert.ok(at > 0, name); return src.slice(at, src.indexOf(close, at) + close.length); };
  const { opts, modes, says } = new Function([of("ROUTE_OPTS", "];\n"), of("GROUP_ROUTE_OPTS", "];\n"), of("MODES", "\n  };\n"), of("MODE_SAYS", "\n  };\n"),
    "return { opts: GROUP_ROUTE_OPTS, modes: MODES, says: MODE_SAYS };"].join("\n"))();
  assert.ok(opts.length > 10, `${opts.length} routings`);
  for (const [id, name] of opts) {
    assert.equal(modes[id]?.[0], name, `MODES has no ${id || "default"} as the group's picker names it`);
    assert.ok(says[id], `MODE_SAYS has no ${id || "default"}`);
  }
});

const words = {
  en: {
    edit: "Edit", save: "Save", add: "Add", routing: "Routing", dynamic: "Smart routing",
    newGroup: "New group", dynMenuItem: "Smart routing group", dynMenuWhy: "Smartly and automatically picks the best model for each turn.", stdMenuItem: "Standard routing group",
    newDynHead: "New smart routing group", allModels: "All models", selectedModels: "Selected models",
    allThree: "All 3 chat models included", exclSummary: "1 of 3 chat models included · 2 excluded",
    blocklist: "Model blocklist", exclPat: "Exclude pattern", exclTag: "2 excluded",
    balanced: "Balanced", saver: "Quota saver", workhorse: "Workhorse", frontier: "Frontier",
    floorTag: "Floor: Workhorse", allBtn: "All models (*)",
    rulesWait: "The rules wait while Smart routing is active.",
    policy: "Smart routing policy", off: "Off",
    traceLead: "Smart routing (Balanced) classified this debug turn at 2.4/3",
    traceEsc: "Escalated (classifier).",
    traceTop: "Smart routing top candidates:",
    traceProbe: "Its speed wasn't measured lately, so it takes this turn to be timed.",
    stage: "Each turn goes to the model that suits it best.",
  },
  zh: {
    edit: "编辑", save: "保存", add: "添加", routing: "路由", dynamic: "智能路由",
    newGroup: "新建组", dynMenuItem: "智能路由组", dynMenuWhy: "每轮自动智能地选择最合适的模型。", stdMenuItem: "普通路由组",
    newDynHead: "新建智能路由组", allModels: "全部模型", selectedModels: "指定模型",
    allThree: "已纳入全部 3 个对话模型", exclSummary: "已纳入 1/3 个对话模型 · 已排除 2 个",
    blocklist: "模型黑名单", exclPat: "添加排除模式", exclTag: "排除 2 项",
    balanced: "适中", saver: "省额优先", workhorse: "主力", frontier: "旗舰",
    floorTag: "保底：主力", allBtn: "全部模型 (*)",
    rulesWait: "智能路由开启期间，规则暂不生效。",
    policy: "智能路由策略", off: "关",
    traceLead: "智能路由（适中）判定本轮 debug 难度为 2.4/3",
    traceEsc: "已自动升级（classifier）。",
    traceTop: "智能路由候选评分：",
    traceProbe: "最近没有测过它的速度，这一轮用它来测。",
    stage: "每轮对话交给最合适的模型。",
  },
};

function serve(lang, posts, seen) {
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
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [{ ...traceRoute, dynamic: { ...traceRoute.dynamic, ...seen } }] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], decisions: [], suggestedClassifier: "c/mini", groups: groupsList });
    if (url.pathname === "/api/groups/savings" || url.pathname === "/api/groups/saved") return json({});
    if (url.pathname === "/api/groups/plan") return json({ depends: "dynamic", rows: [] });
    if (url.pathname === "/api/groups/save") {
      const body = JSON.parse(r.request().postData() || "{}");
      posts.push(body);
      const exists = groupsList.some((g) => g.id === body.id);
      if (exists) {
        groupsList = groupsList.map((g) => g.id === body.id ? { ...g, ...body, dynamicLanes: body.routing === "dynamic" ? dynLanes : undefined } : g);
      } else {
        groupsList = [...groupsList, { ...body, ready: true, memberInfo: info, dynamicLanes: body.routing === "dynamic" ? dynLanes : undefined }];
      }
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
      const errors = [], posts = [], seen = {};
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
      await page.route("**/*", serve(lang, posts, seen));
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

      // 3. New group dropdown offers Smart vs Standard routing group; Smart defaults to All models with optional blocklist.
      await page.locator("#view-groups .rt-gnew").click();
      const newMenu = page.locator(".row-menu");
      await newMenu.waitFor();
      assert.equal(await newMenu.locator(".rm-item", { hasText: w.dynMenuItem }).isVisible(), true);
      assert.equal(await newMenu.locator(".rm-item", { hasText: w.stdMenuItem }).isVisible(), true);
      // what it does comes first (the owner, 01-02: it was the tail of the line)
      assert.ok((await newMenu.locator(".rm-item", { hasText: w.dynMenuItem }).textContent()).includes(w.dynMenuItem + w.dynMenuWhy), "the menu says first what Smart routing does");
      await newMenu.locator(".rm-item", { hasText: w.dynMenuItem }).click();
      const newEd = page.locator(".rt-gedit");
      await newEd.waitFor();
      await settled(page);
      assert.ok((await newEd.locator(".ehead b").textContent()).includes(w.newDynHead));
      assert.equal(await newEd.locator(".rt-dynall-say").textContent(), w.allThree);
      assert.equal(await newEd.locator(".rt-excl").isVisible(), true, "Model blocklist visible at top level");
      assert.equal(await newEd.locator(".rt-dynbox").isVisible(), true, "Smart routing policy visible without opening Advanced");
      assert.equal(await newEd.locator(".rt-classifier").isVisible(), true, "classifier auto-filled and visible");
      await newEd.locator("input").first().fill("Zero Pick");
      // Exclude a provider wildcard (a/*) and an exact model (b/sonnet) via blocklist.
      await newEd.locator(".rt-exclpat").fill("a/*");
      await newEd.locator(".rt-exclpatadd").click();
      await newEd.locator(".rt-exclpat").fill("b/sonnet");
      await newEd.locator(".rt-exclpatadd").click();
      assert.equal(await newEd.locator(".rt-dynall-say").textContent(), w.exclSummary);
      await newEd.locator("button.primary", { hasText: w.add }).click();
      await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
      const created = posts.at(-1);
      assert.equal(created.routing, "dynamic");
      assert.deepEqual(created.match, ["*"]);
      assert.deepEqual(created.exclude, ["a/*", "b/sonnet"]);
      assert.equal(created.classifier, "c/mini");
      assert.equal(await page.locator(".rt-group[data-id=zero-pick] .rt-excltag").textContent(), w.exclTag);

      // 4. Editing an existing Dynamic group switches Selected models -> All models and updates Smart routing policy.
      await card.locator("button", { hasText: w.edit }).click();
      const ed = page.locator(".rt-gedit");
      await ed.waitFor();
      await settled(page);
      assert.ok((await ed.innerText()).includes(w.rulesWait));
      assert.equal(await ed.locator(".rt-rules .fbl").isHidden(), true, "rules list hidden in dynamic mode");
      assert.equal(await ed.locator(".rt-classifier").isVisible(), true, "classifier picker visible in dynamic mode");
      await ed.locator(".rt-dynpool .opt", { hasText: w.allModels }).click();
      assert.equal(await ed.locator(".rt-dynall").isVisible(), true, "All models pool summary shown");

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

      // 5. Trace page renders DynamicDecision lead story and candidate breakdown.
      await page.goto("http://magpie.test/?view=routing");
      await page.waitForFunction((lead) => document.documentElement.innerText.includes(lead), w.traceLead);
      const bodyText = await page.evaluate(() => document.documentElement.innerText);
      assert.ok(bodyText.includes(w.traceEsc), "trace missing escalation note");
      assert.ok(bodyText.includes(w.traceTop), "trace missing top candidate scores");
      assert.ok(!bodyText.includes(w.traceProbe), "trace says a model picked on its merits is being timed");
      assert.equal(await page.locator(".rt-hub i").textContent(), w.dynamic);
      assert.equal(await page.locator(".rt-mode").textContent(), w.stage);
      Object.assign(seen, { escalated: false, probe: true });
      await page.reload();
      await page.waitForFunction((lead) => document.documentElement.innerText.includes(lead), w.traceLead);
      assert.ok((await page.evaluate(() => document.documentElement.innerText)).includes(w.traceProbe), "trace doesn't say the model is being timed");
      assert.deepEqual(errors, []);
    });
  }

  // the stage in the other languages, and narrow: the line stays within it
  for (const [lang, chip, stage] of [
    ["zh-TW", "智慧路由", "每輪對話交給最合適的模型。"],
    ["ja", "スマートルーティング", "ターンごとに最も合うモデルへ送ります。"],
    ["de", "Smartes Routing", "Jeder Zug geht an das Modell, das am besten passt."],
    ["ko", "스마트 라우팅", "턴마다 가장 알맞은 모델로 보냅니다."],
  ]) test(`${engine} ${lang}: the Routing page's stage names a dynamic group's routing`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 420, height: 800 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(15000);
    page.setDefaultNavigationTimeout(60000);
    await page.route("**/*", serve(lang, [], {}));
    await page.goto("http://magpie.test/?view=routing");
    await page.locator(".rt-hub i").filter({ hasText: chip }).waitFor();
    assert.equal(await page.locator(".rt-mode").textContent(), stage);
    const box = await page.locator(".rt-mode").boundingBox();
    assert.ok(box.x >= 0 && box.x + box.width <= 420, JSON.stringify(box));
  });
}
