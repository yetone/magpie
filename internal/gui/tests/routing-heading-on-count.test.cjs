// Run with Node's test runner and Playwright on the module path; see README.md.
// skingstyle48487 on X (#11825): two routing groups on the stage, and Free
// read "26 on" in the page's head and "43 on" on its own heading: the
// heading counted its rows, which are keys and accounts, the head the
// group's models. Both count models now, and the line under the heading
// says how many of those can take a request, however many keys each has.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const now = new Date();
const ago = (s) => new Date(now.getTime() - s * 1e3).toISOString();
const until = new Date(now.getTime() + 3600e3).toISOString();
const M = "glm-5";
const key = (p, i, extra = {}) => ({ id: `${p}#k${i}`, provider: p, name: p, who: `${p}-${i}`, kind: "key", model: M, ...extra });
const rest = { until, reason: "rate limited", status: 429 };

const base = (id, agent, group, order) => ({ id, seq: id, time: ago(1), agent, model: "group/" + group.id, provider: order[0].provider, done: false, order,
  tries: [{ id: order[0].id, model: M, start: ago(0.5), done: false }], group: { routing: "speed", ...group } });
// Free: three models on three relays, six keys; Gemini: one model, two keys
const gemini = () => base(2, "codex", { id: "gemini", name: "Gemini", members: ["g/" + M], via: [""] }, [key("g", 1), key("g", 2)]);
const scenes = {
  free: () => [base(1, "claude", { id: "free", name: "Free", members: ["a/" + M, "b/" + M, "c/" + M], via: ["", "", ""] },
    [key("a", 1), key("a", 2), key("a", 3), key("b", 1), key("b", 2), key("c", 1)]), gemini()],
  // b's two keys both rest: that model can't take a request. The first of
  // a's three rests: a can.
  resting: () => [base(1, "claude", { id: "free", name: "Free", members: ["a/" + M, "b/" + M, "c/" + M], via: ["", "", ""] },
    [key("a", 1, { rest }), key("a", 2), key("a", 3), key("b", 1, { rest }), key("b", 2, { rest }), key("c", 1)]), gemini()],
  // two of a's accounts are members of their own: each is counted
  accounts: () => [base(1, "claude", { id: "free", name: "Free", members: ["a/" + M + "#k1", "a/" + M + "#k2", "b/" + M], via: ["", "", ""] },
    [key("a", 1), key("a", 2), key("b", 1), key("b", 2)]), gemini()],
  // a group in the group: its heading counts its own models
  nested: () => [base(1, "claude", { id: "free", name: "Free", members: ["a/" + M, "b/" + M, "c/" + M], via: ["", "inner", "inner"],
    subs: [{ id: "inner", name: "Inner", ref: "group/inner", routing: "order", in: "free" }] },
  [key("a", 1), key("a", 2), key("b", 1, { via: ["inner"] }), key("b", 2, { via: ["inner"] }), key("c", 1, { via: ["inner"] })]), gemini()],
};

async function open(t, engine, lang, scene, width = 1100) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.route("**/*", async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", fields: [] }, { id: "codex", name: "Codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: now.toISOString(), seq: 2, totals: { requests: 2, rerouted: 0, errors: 0 }, routes: scenes[scene]() });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  });
  await page.goto("http://magpie.test/?view=routing");
  await page.locator(".rt-accts li.rt-route").nth(1).waitFor();
  const say = (key, vars = {}) => page.evaluate(([lang, key, vars]) => {
    const s = (lang !== "en" && I18N[lang]?.[key]) || key;
    return s.replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? `{${k}}`);
  }, [lang, key, vars]);
  // the heading called name, folded as a click on it folds it
  const folded = async (name) => {
    const li = page.locator(".rt-accts li.rt-sub", { has: page.locator("b", { hasText: new RegExp(`^${name}$`) }) });
    if (await li.evaluate((e) => e.classList.contains("open"))) await li.locator(".chev").click();
    await page.waitForFunction((n) => [...document.querySelectorAll(".rt-accts li.rt-sub")].some((e) => e.querySelector("b").textContent === n && !e.classList.contains("open") && e.querySelector(".n").textContent), name);
    return { li, n: (await li.locator(".n").textContent()).trim(), line: (await li.locator("em").textContent()).trim() };
  };
  return { page, errors, say, folded };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine} ${lang}: a group's heading counts its models as the head does, not its keys`, async (t) => {
      const { page, errors, say, folded } = await open(t, engine, lang, "free");
      const free = await folded("Free"), three = await say("{n} on", { n: 3 });
      assert.equal(free.n, three);
      assert.ok(free.line.includes(await say("{n} available", { n: 3 })), free.line);
      // the head, with that group picked out as its latest request
      const head = await page.locator(".rt-what").textContent();
      if (head.includes("Free")) assert.ok(head.includes(three), head);
      const g = await folded("Gemini");
      assert.equal(g.n, await say("one on"));
      assert.ok(g.line.includes(await say("{n} available", { n: 1 })), g.line);
      assert.deepEqual(errors, []);
    });
  }
  test(`${engine}: a model whose every key rests isn't available; one with a key left is`, async (t) => {
    const { errors, say, folded } = await open(t, engine, "en", "resting");
    const free = await folded("Free");
    assert.equal(free.n, await say("{n} on", { n: 3 }));
    assert.ok(free.line.includes(await say("{n} available", { n: 2 })), free.line);
    assert.ok(free.line.includes(await say("{n} resting", { n: 1 })), free.line);
    assert.deepEqual(errors, []);
  });
  test(`${engine}: accounts that are members of their own are counted one by one`, async (t) => {
    const { errors, say, folded } = await open(t, engine, "en", "accounts");
    const free = await folded("Free");
    assert.equal(free.n, await say("{n} on", { n: 3 }));
    assert.ok(free.line.includes(await say("{n} available", { n: 3 })), free.line);
    assert.deepEqual(errors, []);
  });
  test(`${engine}: a group in the group counts its own models, at 360 px too`, async (t) => {
    const { page, errors, say, folded } = await open(t, engine, "en", "nested", 360);
    assert.equal((await folded("Inner")).n, await say("{n} on", { n: 2 }));
    assert.equal((await folded("Free")).n, await say("{n} on", { n: 3 }));
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    assert.ok(wide <= 0, `the page is ${wide} px wider than the window`);
    assert.deepEqual(errors, []);
  });
}
