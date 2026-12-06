// Run with Node's test runner and Playwright on the module path; see README.md.
// Smart create's and Smart edit's "Try on recent requests": the draft is
// run over the requests the routing history kept (POST groups/replay),
// only when the user asks, and the box says where they would go — each
// member's count, the requests no rule takes and where those go, those
// the classifier decides as they come, those that depend on words magpie
// doesn't keep — and folds out each request. A changed draft is tried
// again by itself; a new Smart create starts untried. Smart edit names
// its group (of). At 420px and 1024px, in every language, Chromium and
// WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const models = [
  { id: "a/big", name: "Big", providerName: "A", icon: "generic" },
  { id: "a/small", name: "Small", providerName: "A", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true }));
const FIRST = {
  group: { id: "mine-2", name: "Long to Big", members: ["a/small", "a/big"], routing: "order", classifier: "a/small", rules: [{ use: "a/big", tokens: 50000 }, { use: "a/big", intent: "Hard work" }] },
  summary: "Long conversations and hard work to Big; the rest to Small.",
  tries: 1,
  model: "a/small",
};
const CHEAPER = {
  group: { id: "mine-2", name: "Long to Big", members: ["a/small", "a/big"], routing: "order", rules: [{ use: "a/big", tokens: 100000 }] },
  summary: "Only very long conversations to Big.",
  tries: 1,
  model: "a/small",
};
const at = (min) => new Date(Date.now() - min * 60000).toISOString();
// what the gateway's Replay answers for each draft
const TRIED = {
  requests: 6, scope: "all", routing: "order", fallback: 2, fallbackTo: "a/small", decided: 1, classifier: "a/small", unsure: 1,
  members: [{ member: "a/big", n: 2 }],
  rows: [
    { time: at(1), agent: "claude", tokens: 80000, effort: "high", rule: 1, use: "a/big" },
    { time: at(2), agent: "claude", tokens: 81000, rule: 1, use: "a/big", held: true },
    { time: at(3), agent: "codex", tokens: 3000, sub: true, held: true }, // held, but the turn's first had no rule
    { time: at(4), agent: "claude", tokens: 2000, images: true, rule: 2, named: "a/big" }, // its rule's member not served
    { time: at(5), agent: "claude", tokens: 4000, unsure: "intent", by: "a/small", intents: ["Hard work"] },
    { time: at(60 * 30), agent: "claude", tokens: 5000, compact: true, unsure: "words", rule: 1 },
  ],
};
const TRIED_CHEAPER = { requests: 6, scope: "all", routing: "order", fallback: 6, fallbackTo: "a/small", members: [], rows: TRIED.rows.map((r) => ({ time: r.time, agent: r.agent, tokens: r.tokens })) };
const TRIED_MINE = { requests: 1, scope: "group", routing: "", fallback: 1, members: [], rows: [{ time: at(1), agent: "claude", tokens: 1000 }] };

function serve(lang, posts) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  const groups = () => ({ models, pools: [], deciders: [], found: true, links: {}, from: {},
    groups: [{ id: "mine", name: "Mine", members: ["a/big"], ready: true, memberInfo: info(["a/big"]) }] });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    const body = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/draft" && r.request().method() === "GET") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/groups/draft") {
      const b = body();
      posts.push(["draft", b]);
      await new Promise((res) => setTimeout(res, 200));
      return json(b.before ? CHEAPER : FIRST);
    }
    if (url.pathname === "/api/groups/replay") {
      const b = body();
      posts.push(["replay", b]);
      await new Promise((res) => setTimeout(res, 150));
      return json(b.of === "mine" ? TRIED_MINE : b.group.rules.some((x) => x.tokens === 100000) ? TRIED_CHEAPER : TRIED);
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, width) {
  const errors = [], posts = [];
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1200 } })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-replay-${engine}-${lang}-${width}.png`) }).catch(() => {});
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
  await page.route("**/*", serve(lang, posts));
  await page.goto("http://magpie.test/?view=groups");
  await page.locator(".rt-groups > .rt-group").first().waitFor();
  const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
  return { page, errors, posts, say };
}

const inside = async (page, width, ...locs) => {
  for (const l of locs) {
    const b = await l.boundingBox();
    assert(b && b.x >= 0 && b.x + b.width <= width + 0.5, `${await l.evaluate((e) => e.className)} is off the window: ${JSON.stringify(b)}`);
  }
};
const settled = (loc) => loc.evaluate((b) => Promise.all(b.getAnimations({ subtree: true }).filter((a) => a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {}))));
const replays = (posts) => posts.filter((p) => p[0] === "replay");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const width of lang === "en" ? [420, 1024] : [420]) {
      test(`${engine} ${lang} ${width}px: a draft is tried on recent requests when asked, and again when it changes`, async (t) => {
        const { page, errors, posts, say } = await open(t, engine, lang, width);
        await page.locator(".rt-gsmartbtn").click();
        const box = page.locator(".rt-gsmart");
        await box.locator(".rt-gsmart-text").waitFor();
        await settled(box);
        // before a draft there is nothing to try
        assert.equal(await box.locator(".rt-gsmart-try").count(), 0);
        await box.locator(".rt-gsmart-text").fill("long ones to big");
        await box.locator("button.primary", { hasText: await say("Draft it") }).click();
        const go = box.locator(".rt-gtry-go");
        await go.waitFor();
        await settled(box);
        assert.equal((await go.textContent()).trim(), await say("Try on recent requests"));
        assert.equal(replays(posts).length, 0, "tried before the user asked");
        await inside(page, width, go);

        await go.click();
        const sum = box.locator(".rt-gtry-sum li");
        await sum.first().waitFor();
        assert.deepEqual(replays(posts).map((p) => p[1]), [{ group: FIRST.group, of: "" }]);
        assert.equal(await box.locator(".rt-gtry-hd").textContent(), await say("Your last {n} requests", { n: "6" }));
        // each member's count, then no rule, the classifier's, the unsure
        assert.deepEqual(await sum.locator(".mn").allTextContents(), [
          "A · Big",
          await say("No rule: {m}", { m: "A · Small" }),
          await say("{m} decides as each request comes", { m: "A · Small" }),
          await say("Depends on words or folders magpie doesn't keep"),
        ]);
        assert.deepEqual(await sum.locator(".n").allTextContents(), ["2", "2", "1", "1"]);
        assert.deepEqual(await sum.locator(".pc").allTextContents(), ["33%", "33%", "17%", "17%"]);
        assert.equal(await box.locator(".rt-gtry-foot .note").textContent(), await say("Limits, rests and the cache can still move a request."));
        await inside(page, width, ...(await sum.all()));

        // the requests fold out, newest first
        const show = box.locator(".rt-gtry-show");
        assert.equal(await show.getAttribute("aria-expanded"), "false");
        assert.equal(await box.locator(".rt-gtry-rows").count(), 0);
        await show.click();
        const rows = box.locator(".rt-gtry-rows > li");
        await rows.first().waitFor();
        assert.equal(await box.locator(".rt-gtry-show").getAttribute("aria-expanded"), "true");
        assert.equal((await box.locator(".rt-gtry-show").textContent()).trim(), await say("Hide requests"));
        assert.equal(await rows.count(), 6);
        const why = await rows.locator(".why").allTextContents();
        assert.deepEqual(why, [
          await say("rule {n}", { n: 1 }),
          await say("held in its turn"),
          await say("no rule"),
          (await say("rule {n}", { n: 2 })) + " · " + (await say("{m} unavailable", { m: "A · Big" })),
          await say("{m} decides", { m: "A · Small" }),
          await say("rule {n} depends on the words", { n: 1 }),
        ]);
        assert.equal(await rows.nth(0).locator(".to .mn").textContent(), "A · Big");
        assert.equal(await rows.nth(0).locator(".what").textContent(), "claude · " + (await page.evaluate(() => fmtN(80000))) + " · high");
        assert.ok((await rows.nth(2).locator(".what").textContent()).endsWith(await say("subagent")));
        assert.ok((await rows.nth(3).locator(".what").textContent()).endsWith(await say("images")));
        // a day before today says its date
        assert.ok((await rows.nth(5).locator(".at").textContent()).length > (await rows.nth(0).locator(".at").textContent()).length);
        await settled(box);
        await inside(page, width, ...(await rows.locator(".to").all()), ...(await rows.locator(".at").all()));
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-replay-rows-${engine}-${lang}-${width}.png`) });

        // a change is tried again by itself, the rows left open
        const more = box.locator(".rt-gsmart-more");
        await more.fill("cheaper");
        await more.press("Enter");
        await box.locator(".rt-gsmart-sum", { hasText: CHEAPER.summary }).waitFor();
        await box.locator(".rt-gtry-sum li.fb .n", { hasText: "6" }).waitFor();
        assert.deepEqual(replays(posts).map((p) => p[1].group), [FIRST.group, CHEAPER.group]);
        assert.equal(await box.locator(".rt-gtry-rows > li").count(), 6);
        assert.deepEqual(await box.locator(".rt-gtry-sum li .mn").allTextContents(), [await say("No rule: {m}", { m: "A · Small" })]);

        // Cancel, and a new Smart create's draft starts untried
        await box.locator(".acts button", { hasText: await say("Cancel") }).click();
        await box.waitFor({ state: "detached" });
        await page.locator(".rt-gsmartbtn").click();
        await page.locator(".rt-gsmart .rt-gsmart-text").fill("again");
        await page.locator(".rt-gsmart button.primary", { hasText: await say("Draft it") }).click();
        await page.locator(".rt-gsmart .rt-gtry-go").waitFor();
        assert.equal(replays(posts).length, 2, "a new Smart create was tried without asking");
        assert.deepEqual(errors, []);
      });
    }
  }
  test(`${engine}: Smart edit tries the group's own requests, and says when no rule goes by its routing`, async (t) => {
    const { page, errors, posts, say } = await open(t, engine, "en", 1024);
    await page.locator('.rt-group[data-id="mine"]').click();
    const ed = page.locator('.rt-gedit[data-gslot="mine"]');
    await settled(ed);
    await ed.locator(".ehead .rt-gsmartedit").click();
    const box = page.locator(".rt-gsmart");
    await box.locator(".rt-gtry-go").waitFor();
    await settled(box);
    await box.locator(".rt-gtry-go").click();
    await box.locator(".rt-gtry-sum li").first().waitFor();
    assert.equal(replays(posts)[0][1].of, "mine");
    assert.equal(replays(posts)[0][1].group.id, "mine");
    assert.equal(await box.locator(".rt-gtry-hd").textContent(), await say("This group's last {n} requests", { n: "1" }));
    // no member named: the group's routing picks as requests come
    const [pre, post] = (await say("No rule: {routing}, as requests come", { routing: "\u0000" })).split("\u0000");
    const fb = await box.locator(".rt-gtry-sum li.fb .mn").textContent();
    assert.ok(fb.startsWith(pre) && fb.endsWith(post) && fb.length > pre.length + post.length, fb);
    assert.equal(await box.locator(".rt-gtry-sum li.fb").locator("svg, img").count(), 0);
    assert.deepEqual(errors, []);
  });
}

test("every word the try block says is in each language", async () => {
  const src = await fs.readFile(path.join(assets, "plugins/routing/i18n.js"), "utf8");
  const strings = {};
  globalThis.magpie = { strings: (o) => Object.assign(strings, o) };
  new Function(src)();
  // the words the core says too are the core's (i18n-keys: a plugin's words are its own)
  const core = new Function((await fs.readFile(path.join(assets, "i18n.js"), "utf8")) + ";return I18N")();
  for (const lang of Object.keys(core)) strings[lang] = { ...core[lang], ...strings[lang] };
  for (const k of ["Try on recent requests", "Trying…", "No recent requests to try it on", "This group's last {n} requests", "Your last {n} requests", "No rule: {m}", "No rule: {routing}, as requests come", "{m} decides as each request comes", "Depends on words or folders magpie doesn't keep", "Every member paused", "Hide requests", "Show requests", "Limits, rests and the cache can still move a request.", "images", "subagent", "every member paused", "{m} decides", "rule {n} depends on the words", "depends on the folder", "held in its turn", "rule {n}", "{m} said then", "{m} unavailable", "no rule"]) {
    for (const lang of ["zh", "zh-TW", "ja", "de"]) assert.ok(strings[lang]?.[k], `${lang} lacks ${k}`);
  }
});
