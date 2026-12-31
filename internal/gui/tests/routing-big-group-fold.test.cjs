// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group too tall for the window folds on the Routing page's
// stage (skingstyle48487 on X: with 13 providers on, and 20, the group's
// list and its wires took more than a screen and had to be scrolled to).
// Alone on the stage, a route whose rows, open, are nine or more and run
// past the window's foot starts under its heading, folded: it says how
// many it routes to and who answered, and a request flies to it. One that
// fits keeps its rows, with no heading, as before. Opened or folded from
// the heading in place, the page doesn't move, and kept across a reload;
// Expand's Accounts opens it. At 420px nothing spills. English, Chinese
// (both), Japanese and German, Chromium and WebKit; no backend, the API is
// faked here. MAGPIE_ROUTING_ASSETS runs it on older assets.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.resolve(__dirname, "../assets"));
const now = new Date();
const ago = (s) => new Date(now.getTime() - s * 1e3).toISOString();
const M = "glm-5";
const names20 = ["Zhipu", "Moonshot", "DeepSeek", "Qwen", "MiniMax", "StepFun", "Volcengine", "Baidu", "Tencent", "SiliconFlow",
  "OpenRouter", "Groq", "Together", "Fireworks", "Cerebras", "Novita", "Hyperbolic", "Nebius", "Lambda", "DeepInfra"];
// a group of n providers, one account or key each: every third an account
const order = (n) => names20.slice(0, n).map((name, i) => i % 3 === 0
  ? { id: `p${i}@u${i}@x.test`, provider: `p${i}`, name, who: `u${i}@x.test`, kind: "account", model: M, plan: "Pro" }
  : { id: `p${i}#k${i}`, provider: `p${i}`, name, who: `sk-…${1000 + i}`, kind: "key", model: M });
const route = (n, id, ans) => {
  const o = order(n);
  return { id, seq: id, time: ago(60 - id), agent: "claude", model: "group/big", provider: o[ans].provider, done: true, status: 200, ms: 900, tokens: 1200,
    group: { id: "big", name: "Big", routing: "", members: o.map((w) => `${w.provider}/${M}`) }, order: o,
    tries: [{ id: o[ans].id, model: M, start: ago(59 - id), done: true, status: 200, ms: 900 }] };
};

function serve(lang, n, live) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        if (live.queued.length) return json(live.queued.shift());
        live.pending.push(request);
        return;
      }
      const first = () => json({ mine: true, now: now.toISOString(), seq: 2, totals: { requests: 2, rerouted: 0, errors: 0 }, routes: [route(n, 1, 0), route(n, 2, Math.min(8, n - 1))] });
      // held, the page has laid its stage out before the rows come
      if (live.late) { live.late(first); return; }
      return first();
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, n, width, height, late = false) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height }, reducedMotion: "reduce" });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const live = { pending: [], queued: [], seq: 2, late: null };
  await page.route("**/*", serve(lang, n, live));
  const ready = async () => {
    let send;
    if (late) live.late = (f) => send(f);
    const held = late && new Promise((r) => { send = r; });
    await page.goto("http://magpie.test/?view=routing");
    if (held) {
      const reply = await held;
      live.late = null;
      // two frames after the page is in: its ResizeObserver has told the
      // stage's width (storyW) before the rows come, as on a loaded
      // machine whose trace answers late
      await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
      await reply();
    }
    await page.locator(".rt-accts > li").first().waitFor();
    // the latest request's row (or the heading it flies to) lit
    await page.waitForFunction(() => document.querySelector(".rt-accts > li.on"));
  };
  await ready();
  const send = (...routes) => {
    const d = { mine: true, now: new Date().toISOString(), seq: ++live.seq, totals: { requests: live.seq }, routes };
    const r = live.pending.shift();
    if (r) r.fulfill({ json: d }); else live.queued.push(d);
  };
  const say = (key, vars = {}) => page.evaluate(([lang, key, vars]) => {
    const s = (lang !== "en" && I18N[lang]?.[key]) || key;
    return s.replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? `{${k}}`);
  }, [lang, key, vars]);
  const head = page.locator(".rt-accts li.rt-sub.rt-route");
  // what the stage lists, top to bottom: a route's heading (+ open or -
  // folded), or an account's or key's row
  const names = () => page.locator(".rt-accts > li").evaluateAll((lis) => lis.map((li) => li.classList.contains("rt-sub")
    ? (li.classList.contains("rt-route") ? "route:" : "sub:") + li.querySelector("b").textContent + (li.classList.contains("open") ? "+" : "-")
    : li.querySelector(".who")?.textContent));
  const viewTop = () => page.evaluate(() => document.querySelector("#view-routing").scrollTop);
  // the stage's foot in the window, and the window's own
  const foot = () => page.evaluate(() => [document.querySelector(".rt-stage").getBoundingClientRect().bottom, document.querySelector("#view-routing").getBoundingClientRect().bottom]);
  return { page, errors, send, say, head, names, ready, viewTop, foot };
}

const whos = (n) => order(n).map((w) => w.who);
const spills = (page, sel) => page.locator(sel).evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth + 1 || e.getBoundingClientRect().right > document.documentElement.clientWidth)
  .map((e) => e.className + ": " + e.textContent.trim().slice(0, 60)));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a group of 13 providers too tall for the window starts folded under its heading; opened and folded in place, kept; Accounts opens it`, async (t) => {
      const { page, errors, send, say, head, names, ready, viewTop, foot } = await open(t, engine, lang, 13, 1100, 760);
      assert.deepEqual(await names(), ["route:Big-"]);
      const [stageFoot, viewFoot] = await foot();
      assert.ok(stageFoot <= viewFoot, `the stage ends at ${stageFoot}, the window at ${viewFoot}`);
      assert.equal(await head.locator(".n").textContent(), await say("{n} on", { n: 13 }));
      const answered = await say("answered this request");
      const said = (await head.locator(":scope > .pick").textContent()).trim();
      assert.ok(said.endsWith(` · Tencent · sk-…1008: ${answered}`), said);
      assert.ok((await head.locator("em").textContent()).includes(await say("{n} available", { n: 13 })));
      assert.equal(await head.getAttribute("aria-expanded"), "false");
      assert.equal((await head.getAttribute("title")).split("\n").pop(), await say("Show where this route goes"));
      assert.equal(await head.evaluate((li) => li.classList.contains("on")), true);
      // a wire to the agent and one to the heading: none to a folded row
      assert.equal(await page.locator(".rt-wires path[d]").count(), 2);

      // a request answered by another of them flies to the heading, which says so
      send(route(13, 3, 4));
      await page.waitForFunction(() => document.querySelector(".rt-accts li.rt-route > .pick")?.textContent.includes("sk-…1004"));
      assert.deepEqual(await names(), ["route:Big-"]);

      // opened from its heading: the page doesn't move, and the heading
      // goes up to the top of the stage, beside the agent (alone, it was
      // set level with magpie), with its rows under it
      const vt = await viewTop();
      await head.click();
      await page.waitForFunction(() => document.querySelector(".rt-accts li.rt-route").classList.contains("open"));
      assert.deepEqual(await names(), ["route:Big+", ...whos(13)]);
      const [headTop, stageTop] = await page.evaluate(() => [document.querySelector(".rt-accts li.rt-route").getBoundingClientRect().top, document.querySelector(".rt-stage").getBoundingClientRect().top]);
      assert.ok(headTop >= stageTop && headTop - stageTop < 40, `the heading at ${headTop}, the stage at ${stageTop}`);
      assert.equal(await viewTop(), vt);
      assert.equal((await head.getAttribute("title")).split("\n").pop(), await say("Fold this route into one row"));
      assert.equal(await page.locator(".rt-wires path[d]").count(), 1 + 1 + 13);
      // kept across a reload
      await ready();
      assert.deepEqual(await names(), ["route:Big+", ...whos(13)]);
      // folded by the reader: kept too
      await head.click();
      await page.waitForFunction(() => !document.querySelector(".rt-accts li.rt-route").classList.contains("open"));
      await ready();
      assert.deepEqual(await names(), ["route:Big-"]);

      // Expand's Accounts opens every row, with no heading, as before
      await page.locator("#rtDepth").click();
      const menu = page.locator(".proto-menu.rt-depth-menu");
      await menu.locator(".pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${await say("Accounts")}$`) }) }).click();
      await menu.waitFor({ state: "detached" });
      await page.waitForFunction((n) => document.querySelectorAll(".rt-accts > li").length === n, 13);
      assert.deepEqual(await names(), whos(13));
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: groups of 20 at 1440px and 420px fold; 13 in a window tall enough, 5, and 8 too tall for theirs keep their rows`, async (t) => {
      {
        const { page, errors, head, names, foot } = await open(t, engine, lang, 20, 1440, 900, true);
        assert.deepEqual(await names(), ["route:Big-"]);
        const [stageFoot, viewFoot] = await foot();
        assert.ok(stageFoot <= viewFoot, `the stage ends at ${stageFoot}, the window at ${viewFoot}`);
        assert.equal(await head.getAttribute("aria-expanded"), "false");
        assert.deepEqual(errors, []);
        await page.close();
      }
      {
        const { page, errors, names, say, head } = await open(t, engine, lang, 20, 420, 800);
        assert.deepEqual(await names(), ["route:Big-"]);
        assert.equal(await head.locator(".n").textContent(), await say("{n} on", { n: 20 }));
        assert.deepEqual(await spills(page, ".rt-stage, .rt-accts > li, .rt-accts li em"), []);
        // opened, its rows fit the narrow window too
        await head.click();
        await page.waitForFunction(() => document.querySelector(".rt-accts li.rt-route").classList.contains("open"));
        assert.deepEqual(await names(), ["route:Big+", ...whos(20)]);
        assert.deepEqual(await spills(page, ".rt-stage, .rt-accts > li"), []);
        assert.deepEqual(errors, []);
        await page.close();
      }
      for (const [n, w, h] of [[13, 1440, 1400], [5, 1100, 760]]) {
        const { page, errors, names } = await open(t, engine, lang, n, w, h);
        assert.deepEqual(await names(), whos(n), `${n} at ${w}x${h}`);
        assert.equal(await page.locator(".rt-wires path[d]").count(), 1 + n);
        assert.deepEqual(errors, []);
        await page.close();
      }
      // eight run past a short window and keep their rows: a route folds
      // from nine (TALL), not for a stage a row or two too long
      {
        const { page, errors, names, foot } = await open(t, engine, lang, 8, 1100, 480);
        assert.deepEqual(await names(), whos(8));
        const [stageFoot, viewFoot] = await foot();
        assert.ok(stageFoot > viewFoot, `the stage ends at ${stageFoot}, the window at ${viewFoot}`);
        assert.deepEqual(errors, []);
        await page.close();
      }
    });
  }
}
