// Run with Node's test runner and Playwright on the module path; see README.md.
// A shared group opened in the gallery plays its routing, as its page on
// usemagpie.ai does: your agent → magpie → a row a rule, each with the
// model it goes to here, or the name it was shared by, dashed, when this
// magpie has none, and a last row for what no rule matches. A row clicked
// (or Enter) opens to say all of it. A turn plays out: magpie lights the
// rule that matched and says why under the stage, whose height holds
// still meanwhile. A group with no rules plays its routing instead: in
// order, the first model rate limited every third request hands it on.
// The models' list folds under the stage. At the window's narrowest the
// rows go under the two nodes, inside the card. Closed, the stage stops.
// In every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const models = [
  { id: "a/x", name: "Ex", providerName: "A", icon: "generic" },
  { id: "b/z", name: "Zed", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true }));
const card = (id, title, members, more) => ({ id, url: `https://usemagpie.ai/g/${id}`, title, author: "ann", version: 1, members, routing: "order", likes: 0, here: 1, ...more });
const RULED = card("g1", "Ruled", ["custom/y", "a/x"], { rules: 2 });
const SPREAD = card("g2", "Spread", ["a/x", "b/z", "custom/y"], {});
const RULES = [{ intent: "Writes or changes code. Anything else is not this.", use: "custom/y" }, { images: true, use: "a/x" }];
const PREVIEW = {
  g1: {
    plan: { name: "Ruled", routing: "order", members: [{ shared: "custom/y", here: "" }, { shared: "a/x", here: "a/x", served: true }], rules: 2 },
    group: { name: "Ruled", members: ["custom/y", "a/x"], routing: "order", classifier: "a/x", rules: RULES },
  },
  g2: {
    plan: { name: "Spread", routing: "order", members: [{ shared: "a/x", here: "a/x", served: true }, { shared: "b/z", here: "b/z", served: true }, { shared: "custom/y", here: "" }] },
    group: { name: "Spread", members: ["a/x", "b/z", "custom/y"], routing: "order" },
  },
};

function serve(lang) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    const body = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups: [{ id: "mine", name: "Mine", members: ["a/x", "b/z"], ready: true, memberInfo: info(["a/x", "b/z"]) }], links: {}, from: {} });
    if (url.pathname === "/api/groups/community") return json({ groups: [RULED, SPREAD], more: false });
    if (url.pathname === "/api/groups/preview") {
      const p = PREVIEW[body().source];
      return json({ text: "", source: body().source, into: "", plan: p.plan, shared: { magpie: "routing-group", version: 1, group: p.group } });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// countFrames counts the frames the code in file asks for (asked), and how
// many the screen has drawn since the last one (quiet)
const countFrames = (file) => {
  const raf = window.requestAnimationFrame;
  window.asked = window.quiet = 0;
  window.requestAnimationFrame = (fn) => {
    if (new Error().stack.includes(file)) asked++, quiet = 0;
    return raf.call(window, fn);
  };
  const drawn = () => { quiet++; raf.call(window, drawn); };
  raf.call(window, drawn);
};

async function open(t, engine, lang, name, opts, init) {
  const errors = [];
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width: 1024, height: 691 }, ...opts })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `gallery-flow-${name}-${engine}-${lang}.png`) }).catch(() => {});
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
  await page.addInitScript(countFrames, "routing/client.js");
  if (init) await page.addInitScript(init);
  await page.route("**/*", serve(lang));
  await page.goto("http://magpie.test/?view=gallery");
  const view = page.locator("#view-gallery");
  const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
  return { page, view, errors, say };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  // a wait's end was worked out as what was left of it, added to the clock:
  // now and then the sum rounded to just short, and the stage stood still
  test(`${engine}: the stage plays on through every wait`, async (t) => {
    const { page, view, errors } = await open(t, engine, "en", "on", {}, () => {
      // its waits 20 times as fast, and frames so far apart that a sum falls
      // short within the first few rows
      const raf = window.requestAnimationFrame, timer = window.setTimeout;
      const own = () => new Error().stack.includes("routing/client.js");
      let at = 0;
      window.requestAnimationFrame = (fn) => raf.call(window, own() ? () => fn(at += 49.9) : fn);
      window.setTimeout = (fn, ms, ...a) => timer.call(window, fn, own() ? ms / 20 : ms, ...a);
      window.lit = 0;
      new MutationObserver((ms) => { lit += ms.filter((m) => m.target.matches(".rt-gf-rows > li.on") && !/\bon\b/.test(m.oldValue)).length; })
        .observe(document, { subtree: true, attributeFilter: ["class"], attributeOldValue: true });
    });
    await view.locator(".rt-gal-card[data-id=g1]").click();
    await page.waitForFunction(() => lit >= 8, null, { timeout: 60000 });
    assert.deepEqual(errors, []);
  });

  // it asked for one each time the screen was drawn from the first group
  // opened until magpie quit, whatever page was up
  test(`${engine}: the stage asks for frames only while something flies, and none once another page is up`, async (t) => {
    const { page, view, errors } = await open(t, engine, "en", "unseen", {});
    await view.locator(".rt-gal-card[data-id=g1]").click();
    await view.locator(".rt-gf-rows > li").nth(2).waitFor();
    // between flights it waits with no frame
    await page.waitForFunction(() => asked > 0 && quiet >= 20, null, { timeout: 15000 });
    // the lit wire's dashes go by steps, not by the frame
    const dash = await page.waitForFunction(() => {
      const p = document.querySelector(".rt-gf .rt-wires path.live");
      return p && getComputedStyle(p).animationTimingFunction;
    }, null, { timeout: 15000 });
    assert.match(await dash.jsonValue(), /^steps\(/);
    // left with a magpie in the air: it stays where it was
    await page.waitForFunction(() => {
      if (quiet > 1 || !document.querySelector(".rt-gf .rt-flier")) return false;
      document.querySelector("button[data-view=providers]").click();
      return true;
    }, null, { timeout: 15000 });
    await page.waitForFunction(() => quiet >= 60, null, { timeout: 10000 });
    assert.equal(await page.locator(".rt-gf .rt-flier").count(), 1, "the flight went on with nobody there");
    // back: it flies on, to the next row lit
    const n = await page.evaluate(() => { show("gallery"); return asked; });
    await page.waitForFunction((n) => asked > n + 5, n);
    await page.waitForFunction(() => document.querySelector(".rt-gf-rows > li.on"), null, { timeout: 15000 });
    assert.deepEqual(errors, []);
  });

  for (const lang of LANGS) {
    test(`${engine} ${lang}: a group's rules play on a stage, each with its model here`, async (t) => {
      const { page, view, errors, say } = await open(t, engine, lang, "rules", {});
      await view.locator(".rt-gal-card[data-id=g1]").click();
      const flow = view.locator(".rt-gal-detail .rt-gf");
      const rows = flow.locator(".rt-gf-rows > li");
      await rows.nth(2).waitFor();
      await page.evaluate(() => { window.gf = document.querySelector(".rt-gf"); });
      // a row a rule, then what the rest go to
      assert.deepEqual(await rows.locator("> b").allTextContents(), ["Writes or changes code", await say("has an image"), await say("Any other turn")]);
      assert.deepEqual(await rows.locator("> .no").allTextContents(), ["1", "2", "·"]);
      // the first's model isn't here: the name it was shared by, dashed
      const miss = rows.nth(0).locator(".rt-gf-mc");
      assert.equal(await miss.getAttribute("class"), "rt-gf-mc none");
      assert.equal(await miss.locator(".mn").textContent(), "y");
      assert((await miss.getAttribute("title")).includes(await say("Not in your magpie")));
      // the second's is, by its name here
      const here = rows.nth(1).locator(".rt-gf-mc");
      assert.equal(await here.getAttribute("class"), "rt-gf-mc");
      assert.equal(await here.locator(".mn").textContent(), "Ex");
      assert.equal(await rows.nth(2).locator(".rt-gf-mc .mn").textContent(), await say("In order"));
      // drawn true: the agent's name on its node's centre (the Routing
      // page's colour dot is not drawn here), a chip's words on one line
      // through its middle (no other page's class lifts them), and a chip
      // with no logo as much room on its left as on its right
      const geo = await flow.evaluate((f) => {
        // where the letters are, not their box: a ::before inside the box,
        // or a box shorter than its line, moves the letters and not the box
        const box = (e) => {
          if (e.matches(".ic, svg")) return e.getBoundingClientRect();
          const r = document.createRange();
          r.selectNodeContents(e);
          return r.getBoundingClientRect();
        };
        const mid = (r) => [(r.left + r.right) / 2, (r.top + r.bottom) / 2];
        const src = f.querySelector(".rt-gf-src");
        const sb = src.getBoundingClientRect();
        const off = [];
        for (const k of [...src.children].filter((k) => k.textContent || k.matches("svg"))) off.push(Math.abs(mid(box(k))[0] - mid(sb)[0]));
        const chips = [...f.querySelectorAll(".rt-gf-mc")].map((c) => {
          const cb = c.getBoundingClientRect(), ks = [...c.children].filter((k) => !k.matches(".ic"));
          const first = box(c.firstElementChild), last = box(c.lastElementChild);
          return { words: ks.map((k) => Math.abs(mid(box(k))[1] - mid(cb)[1])), inside: ks.every((k) => box(k).top >= cb.top && box(k).bottom <= cb.bottom), sides: c.querySelector(".ic") ? 0 : Math.abs((first.left - cb.left) - (cb.right - last.right)) };
        });
        return { off, chips };
      });
      assert(geo.off.every((d) => d <= 1), `the agent's node off its centre: ${geo.off}`);
      for (const c of geo.chips) {
        assert(c.inside && c.words.every((d) => d <= 1.5), `a chip's words off its middle: ${JSON.stringify(c)}`);
        assert(c.sides <= 1, `a chip with no logo lopsided: ${JSON.stringify(c)}`);
      }
      // the models' list is folded under it
      const list = view.locator(".rt-gal-models");
      const fold = view.locator("button.rt-gal-sub");
      assert.equal(await fold.textContent(), await say("Models"));
      assert(await list.isHidden(), "the models' list is open under the stage");
      await fold.click();
      await list.locator(".rt-gimp-m").nth(1).waitFor();
      assert.equal(await fold.getAttribute("aria-expanded"), "true");
      await fold.click();
      assert(await list.isHidden());

      // a row opens to say all of it: by click, and by Enter
      await rows.nth(1).click();
      await rows.nth(1).locator("> small").waitFor();
      assert.equal(await rows.nth(1).locator("> small").textContent(), `${await say("has an image")} → A · Ex`);
      assert.equal(await rows.nth(1).getAttribute("aria-expanded"), "true");
      await rows.nth(0).focus();
      await page.keyboard.press("Enter");
      assert.equal(await rows.nth(0).getAttribute("aria-expanded"), "true");
      assert.equal(await rows.nth(0).locator("> small").textContent(), `${await say("asks for “{intent}”", { intent: RULES[0].intent })} → y`);
      await page.keyboard.press(" ");
      assert.equal(await rows.nth(0).getAttribute("aria-expanded"), "false");

      // it plays: the rule clicked last (the first) is played next, lit,
      // its model said missing; the card's height holds while it plays
      const cap = flow.locator(".rt-gf-cap");
      const card = view.locator(".rt-gal-detail");
      const h0 = (await card.boundingBox()).height;
      const heights = new Set();
      const tick = setInterval(() => card.boundingBox().then((b) => b && heights.add(Math.round(b.height))).catch(() => {}), 150);
      t.after(() => clearInterval(tick));
      await page.waitForFunction(() => document.querySelector(".rt-gf-rows > li:first-child.on"), null, { timeout: 15000 });
      if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `gallery-flow-playing-${engine}-${lang}.png`) });
      assert.equal(await cap.textContent(), await say("Rule {n} matches, but {m} isn't in your magpie yet.", { n: 1, m: "y" }));
      assert.equal(await flow.locator(".rt-sky .rt-flier").count() > 0, true, "no magpie flew");
      await page.waitForTimeout(600);
      clearInterval(tick);
      assert.deepEqual([...heights].filter((h) => Math.abs(h - h0) > 1), [], "the card moved while it played");

      // closed: the stage lets go of its clock
      await page.keyboard.press("Escape");
      await view.locator(".rt-gal-card[data-id=g1]").waitFor();
      await page.waitForFunction(() => window.gf.dataset.gone === "1");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a group's page is as wide as the gallery it opened from`, async (t) => {
      // the owner's window: a card capped at 760px left a third of it blank
      const { page, view, errors } = await open(t, engine, lang, "wide", { reducedMotion: "reduce", viewport: { width: 1472, height: 900 } });
      const card = view.locator(".rt-gal-card[data-id=g1]");
      await card.waitFor();
      const cards = await view.locator(".rt-gal-cards").boundingBox();
      await card.click();
      await view.locator(".rt-gal-detail .rt-gf-rows > li").nth(2).waitFor();
      const d = await view.locator(".rt-gal-detail").boundingBox();
      assert(Math.abs(d.x - cards.x) <= 1 && Math.abs(d.x + d.width - (cards.x + cards.width)) <= 1, `the page ${JSON.stringify(d)} spans the gallery ${JSON.stringify(cards)}`);
      // its rows keep a reading width (stretched to the card, a rule sat
      // 800px from its model), inside it
      for (const b of await view.locator(".rt-gf-rows > li").evaluateAll((ls) => ls.map((l) => l.getBoundingClientRect().toJSON()))) assert(b.right <= d.x + d.width + 0.5 && b.width >= 300 && b.width <= 440.5, `a row ${JSON.stringify(b)} past the card or not at a reading width`);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a group without rules plays its routing, narrow too`, async (t) => {
      const { page, view, errors, say } = await open(t, engine, lang, "sim", { reducedMotion: "reduce", viewport: { width: 420, height: 780 } });
      await view.locator(".rt-gal-card[data-id=g2]").click();
      const flow = view.locator(".rt-gal-detail .rt-gf.sim");
      const rows = flow.locator(".rt-gf-rows > li");
      await rows.nth(2).waitFor();
      assert.deepEqual(await rows.locator(".rt-gf-mc .mn").allTextContents(), ["Ex", "Zed", "y"]);
      // narrow: the rows under the two nodes, inside the card
      await page.waitForFunction(() => document.querySelector(".rt-gf").classList.contains("narrow"));
      const box = await view.locator(".rt-gal-detail").boundingBox();
      for (const b of await rows.evaluateAll((ls) => ls.map((l) => l.getBoundingClientRect().toJSON()))) assert(b.left >= box.x && b.right <= box.x + box.width + 0.5, `a row past the card: ${JSON.stringify(b)}`);
      const [src, list] = await Promise.all([flow.locator(".rt-gf-src").boundingBox(), flow.locator(".rt-gf-rows").boundingBox()]);
      assert(list.y >= src.y + src.height, "the rows beside the nodes at the narrowest");
      // in order: the first takes every request, rate limited on its third,
      // which goes on to the next
      await page.waitForFunction(() => document.querySelector(".rt-gf-rows > li.rest"), null, { timeout: 20000 });
      assert.equal(await rows.nth(0).locator("> em").textContent(), await say("rate limited"));
      assert.equal(await flow.locator(".rt-gf-cap").textContent(), await say("{m} is rate limited. magpie passes the request on; your agent never sees the error.", { m: "Ex" }));
      assert.equal(await rows.nth(0).getAttribute("role"), null, "a model's row reads as a button with no rule to open");
      assert.deepEqual(errors, []);
    });
  }
}
