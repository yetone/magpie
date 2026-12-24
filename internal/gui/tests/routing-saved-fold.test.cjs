// Run with Node's test runner and Playwright on the module path; see README.md.
// The Routing groups page's "Saved by routing" card folds (chen on
// Discord, 12-04: it takes a lot of the page). A chevron at the end of its
// top row folds it to one short row, the label, the sum and the percent,
// with no chart, sentence, periods or group rows; it opens again the same
// way, and a reload keeps it as it was left. The sidebar's card stays
// whole either way, and folds on its own (the owner, 12-04): a press
// anywhere on it folds it to the sum and the percent and opens it again
// (chen, 12-05; routing-saved-side-toggle.test.cjs has its × and widths).
// As either folds or opens, the sum and the percent travel between their
// places. Every language, Chromium and WebKit, wide and a phone's width,
// motion on and reduced.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[0].toUpperCase() }));
const models = [
  { id: "a/cheap", name: "cheap", providerName: "A", icon: "generic" },
  { id: "b/dear", name: "dear", providerName: "B", icon: "generic" },
];
const groups = ["mix", "even"].map((id) => ({ id, name: id[0].toUpperCase() + id.slice(1), members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) }));
const dayOf = (back) => {
  const d = new Date();
  d.setDate(d.getDate() - back);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};
// what a period saved: $51.30 of $63.80 in 30 days, $6.30 of $8.25 in 7
const period = (p, cost, alone, n) => {
  const days = Array.from({ length: n }, (_, i) => ({ day: dayOf(n - 1 - i), cost: cost / n, alone: alone / n }));
  return {
    period: p, cost, alone, calls: 40, unpriced: 0, days,
    groups: [
      { id: "mix", name: "Mix", cost: cost * 0.4, alone: alone * 0.7, member: "b/dear", calls: 30, daily: days.map((d) => [d.cost * 0.4, d.alone * 0.7]) },
      { id: "even", name: "Even", cost: cost * 0.6, alone: alone * 0.3, member: "b/dear", calls: 10, daily: days.map((d) => [d.cost * 0.6, d.alone * 0.3]) },
    ],
  };
};
const saved = { "7d": period("7d", 1.95, 8.25, 7), "30d": period("30d", 12.5, 63.8, 30), all: period("all", 40, 240, 9) };

const words = {
  en: { k: "Smart routing", s: "Saved $", pct: "80% less", fold: "Fold", unfold: "Unfold" },
  zh: { k: "智能路由", s: "已省 $", pct: "少花 80%", fold: "收起", unfold: "展开" },
  "zh-TW": { k: "智慧路由", s: "已省 $", pct: "少花 80%", fold: "收起", unfold: "展開" },
  ja: { k: "スマートルーティング", s: "節約額 $", pct: "80% 削減", fold: "折りたたむ", unfold: "展開" },
  de: { k: "Smartes Routing", s: "Gespart: $", pct: "80 % weniger", fold: "Einklappen", unfold: "Aufklappen" },
  ko: { k: "스마트 라우팅", s: "절감액 $", pct: "80% 절감", fold: "접기", unfold: "펼치기" },
};

function serve(lang, web) {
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
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/groups/saved") return json(saved[url.searchParams.get("period") || "30d"]);
    if (url.pathname === "/api/window/fit") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

async function open(t, engine, { lang = "en", width = 1280, motion = "reduce", name = "" } = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: motion })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.waitForFunction(() => !document.getAnimations().some((a) => a.playState === "running"), null, { timeout: 2000 }).catch(() => {});
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-routing-saved-fold${name}.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, width < 600));
  await page.goto("http://magpie.test/?view=groups");
  return { page, errors };
}

// the card's height once whatever moves in it has settled
const settled = (page) => page.waitForFunction(() => !document.querySelector("#view-groups .sv-hero").getAnimations({ subtree: true }).some((a) => a.playState === "running"), null, { timeout: 3000 });
const shown = (hero, q) => hero.locator(q).evaluateAll((ns) => ns.filter((n) => n.getClientRects().length).length);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const width of [1280, 390]) {
      test(`${engine} ${lang} ${width}px: the savings card folds to its sum, opens again, and is kept folded`, async (t) => {
        const { page, errors } = await open(t, engine, { lang, width, name: `-${width}` });
        const hero = page.locator("#view-groups .sv-hero");
        await hero.locator(".sv-big").waitFor({ timeout: boot });
        const open0 = (await hero.boundingBox()).height;
        const fold = hero.locator(".sv-top .sv-fold");
        assert.equal(await fold.getAttribute("aria-expanded"), "true");
        assert.equal(await fold.getAttribute("aria-label"), w.fold);
        assert.equal(await fold.getAttribute("title"), w.fold);

        await fold.click();
        await page.waitForFunction(() => document.querySelector("#view-groups .sv-hero")?.classList.contains("folded"));
        await settled(page);
        // one row: the label, the sum and the percent; nothing else of it
        for (const q of [".sv-big", ".sv-chart", ".sv-groups", ".sv-group", ".sv-pers", ".sv-share", ".sv-read", ".sv-axis"]) assert.equal(await shown(hero, q), 0, `${q} folded away`);
        assert.equal(await hero.locator(".sv-top .sv-k").textContent(), w.k);
        assert.equal(await hero.locator(".sv-top .sv-v").textContent(), w.s + "51.30");
        assert.equal(await hero.locator(".sv-top .sv-pct").textContent(), w.pct);
        const box = await hero.boundingBox();
        assert(box.height <= 52, `folded ${box.height}px high (open ${open0}px)`);
        const [k, v, pct, chev] = await Promise.all([".sv-k", ".sv-v", ".sv-pct", ".sv-fold"].map((q) => hero.locator(".sv-top " + q).boundingBox()));
        const mid = (b) => b.y + b.height / 2;
        for (const b of [v, pct, chev]) assert(Math.abs(mid(b) - mid(k)) < 3, `on the label's line: ${JSON.stringify({ k, b })}`);
        assert(v.x + v.width <= pct.x && pct.x + pct.width <= chev.x && chev.x + chev.width <= box.x + box.width, "the sum, the percent and the chevron in order, inside the card");
        const cut = await hero.locator(".sv-top .sv-v, .sv-top .sv-pct").evaluateAll((ns) => ns.filter((n) => n.scrollWidth > n.clientWidth).length);
        assert.equal(cut, 0, "the sum and the percent said whole");
        assert.equal(await fold.getAttribute("aria-expanded"), "false");
        assert.equal(await fold.getAttribute("aria-expanded"), "false");
        assert.equal(await fold.getAttribute("title"), w.unfold);
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert(over <= 0, `no sideways scroll (${over}px)`);
        // the sidebar's card is whole still
        if (width > 600) assert.equal(await page.locator("#side .sv-side .sv-spark polyline").count(), 1);

        // kept across a reload
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.savedFolded")), "1");
        await page.reload();
        await hero.locator(".sv-top .sv-v").waitFor({ timeout: boot });
        assert.equal(await hero.evaluate((e) => e.classList.contains("folded")), true, "still folded after a reload");
        assert.equal(await shown(hero, ".sv-chart"), 0);

        // and opened again, by the keyboard: everything back, focus kept
        await fold.focus();
        await page.keyboard.press("Enter");
        await hero.locator(".sv-big").waitFor();
        await settled(page);
        assert.equal(await hero.locator(".sv-big").textContent(), w.s + "51.30");
        assert.equal(await shown(hero, ".sv-group"), 2);
        assert.equal(await shown(hero, ".sv-chart"), 1);
        assert.equal(await fold.getAttribute("aria-expanded"), "true");
        assert.equal(await page.evaluate(() => document.activeElement?.classList.contains("sv-fold")), true, "focus on the chevron");
        assert(Math.abs((await hero.boundingBox()).height - open0) < 2, "as tall as before");
        await page.reload();
        await hero.locator(".sv-big").waitFor({ timeout: boot });
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.savedFolded")), null);
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: with motion on, the card's height glides to the folded row and back, what goes fades, and the chevron turns`, async (t) => {
    const { page, errors } = await open(t, engine, { motion: "no-preference", name: "-motion" });
    const hero = page.locator("#view-groups .sv-hero");
    await hero.locator(".sv-big").waitFor({ timeout: boot });
    await settled(page);
    const tall = (await hero.boundingBox()).height;
    const fold = hero.locator(".sv-fold");
    // the chevron is pressed and every glide it starts is held at once, in
    // the page's own tick: a busy machine can't finish a 200ms glide before
    // the test reads it. `at` is how far in it is held
    const press = (at) => page.evaluate((at) => {
      const h = document.querySelector("#view-groups .sv-hero");
      h.querySelector(".sv-fold").click();
      // the card's own entrance (CSS, played again when the page draws it) and a hover aside
      const all = h.getAnimations({ subtree: true }).filter((a) => !(a instanceof CSSAnimation) && !(a instanceof CSSTransition));
      for (const a of all) { a.pause(); a.currentTime = a.effect.getTiming().duration * at; }
      const out = h.querySelector(":scope > .sv-out");
      return {
        glides: h.getAnimations().filter((a) => all.includes(a)).map((a) => ({ ms: a.effect.getTiming().duration, easing: a.effect.getTiming().easing, from: a.effect.getKeyframes()[0].height })),
        turned: h.querySelector(".sv-fold svg").getAnimations().length,
        going: out && { chart: !!out.querySelector(".sv-chart"), fades: out.getAnimations().map((a) => a.effect.getKeyframes().map((k) => k.opacity).join("→")) },
        height: h.getBoundingClientRect().height,
      };
    }, at);
    const play = () => page.evaluate(() => { for (const a of document.querySelector("#view-groups .sv-hero").getAnimations({ subtree: true })) if (a.playState === "paused") a.play(); });
    const down = await press(0);
    assert.equal(down.glides.length, 1, JSON.stringify(down));
    assert.equal(Math.round(parseFloat(down.glides[0].from)), Math.round(tall), "from the open card's height");
    assert(down.glides[0].ms < 300 && down.glides[0].easing.replace(/ /g, "") === "cubic-bezier(0.23,1,0.32,1)", JSON.stringify(down));
    assert.equal(down.turned, 1, "the chevron turns");
    // what folds away fades under the closing card, not gone at once
    assert.deepEqual(down.going, { chart: true, fades: ["1→0"] });
    await play();
    await settled(page);
    assert.equal(await hero.locator(".sv-out").count(), 0, "gone once folded");
    const short = (await hero.boundingBox()).height;
    // opened, held half way, and folded again: it glides back from where it was
    const up = await press(0.5);
    assert.equal(up.glides.length, 1, JSON.stringify(up));
    assert(up.glides[0].ms < 300 && up.glides[0].ms > down.glides[0].ms, "opening is a little slower than folding");
    assert.equal(up.going, null, "nothing goes as it opens");
    const back = await press(0);
    assert.equal(back.glides.length, 1, "one glide at a time");
    const from = parseFloat(back.glides[0].from);
    assert(from > short + 1 && from < tall - 1, `from part of the way: ${from} between ${short} and ${tall}`);
    assert(Math.abs(from - up.height) < 2, `from where the card stood: ${from}, ${up.height}`);
    await play();
    await settled(page);
    assert(Math.abs((await hero.boundingBox()).height - short) < 2, "folded again");
    await fold.click();
    await settled(page);
    assert(Math.abs((await hero.boundingBox()).height - tall) < 2, "open again, as tall as before");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: with motion reduced, the card folds at once and what opens fades in`, async (t) => {
    const { page, errors } = await open(t, engine, { name: "-calm" });
    const hero = page.locator("#view-groups .sv-hero");
    await hero.locator(".sv-big").waitFor({ timeout: boot });
    await settled(page);
    const fold = hero.locator(".sv-fold");
    await fold.click();
    // a colour's hover or the card's own entrance may play; nothing changes size or place
    const moves = await page.evaluate(() => document.querySelector("#view-groups .sv-hero").getAnimations({ subtree: true }).flatMap((a) => Object.keys(a.effect.getKeyframes()[0]).filter((k) => /height|width|transform|translate|rotate|scale|top|left/i.test(k))));
    assert.deepEqual(moves, [], "nothing moves as it folds");
    await fold.click();
    const fades = await page.evaluate(() => document.querySelector("#view-groups .sv-hero").getAnimations({ subtree: true }).filter((a) => !(a instanceof CSSAnimation) && !(a instanceof CSSTransition)).map((a) => Object.keys(a.effect.getKeyframes()[0]).filter((k) => !["offset", "easing", "composite", "computedOffset"].includes(k)).join()));
    assert(fades.length && fades.every((k) => k === "opacity"), `only fades: ${JSON.stringify(fades)}`);
    assert.deepEqual(errors, []);
  });

  // the sidebar's card folds as the page's does (the owner, 12-04:
  // 这两块是可以折叠的), on its own and kept on its own; the card itself
  // is what folds it (chen, 12-05)
  for (const [lang, w] of Object.entries(words)) {
    test(`${engine} ${lang}: the sidebar's card folds to its sum when pressed, opens again, and is kept`, async (t) => {
      const { page, errors } = await open(t, engine, { lang, name: "-side" });
      const side = page.locator("#side .sv-side");
      await side.locator(".sv-spark").waitFor({ timeout: boot });
      const calm = () => page.waitForFunction(() => !document.querySelector("#side .sv-side").getAnimations({ subtree: true }).some((a) => a.playState === "running"), null, { timeout: 3000 });
      await calm();
      const open0 = (await side.boundingBox()).height;
      const fold = side.locator(".sv-go");
      assert.equal(await fold.getAttribute("aria-expanded"), "true");
      await side.click();
      await page.waitForFunction(() => document.querySelector("#side .sv-side")?.classList.contains("folded"));
      await calm();
      assert.equal(await shown(side, ".sv-spark"), 0, "the days folded away");
      assert.equal(await shown(side, ".sv-sub"), 0);
      assert.equal(await side.locator(".sv-head .sv-v").textContent(), w.s + "51.30");
      // the word takes the room of the percent's own words where both don't
      // fit: its figure stays
      const said = await side.locator(".sv-head .sv-pct").textContent();
      assert([w.pct, w.pct.match(/\d+\s*%/)[0]].includes(said), `the percent: ${said}`);
      // the words it leaves out are in the card's tooltip, and its own name
      assert.equal((await side.getAttribute("title")).split("\n")[0], w.pct);
      const name = await side.locator(".sv-head .sv-pct").evaluate((n) => [n.title, n.getAttribute("role"), n.getAttribute("aria-label")]);
      assert.deepEqual(name, said === w.pct ? ["", null, null] : [w.pct, "img", w.pct]);
      const box = await side.boundingBox();
      assert(box.height <= 34, `folded ${box.height}px high (open ${open0}px)`);
      const [v, pct, chev] = await Promise.all([".sv-v", ".sv-pct", ".sv-fold"].map((q) => side.locator(".sv-head " + q).boundingBox()));
      const mid = (b) => b.y + b.height / 2;
      for (const b of [pct, chev]) assert(Math.abs(mid(b) - mid(v)) < 3, `on the sum's line: ${JSON.stringify({ v, b })}`);
      assert(box.x <= v.x && v.x + v.width <= pct.x && pct.x + pct.width <= chev.x && chev.x + chev.width <= box.x + box.width + 0.5, `the sum, the percent and the chevron in order, inside the card: ${JSON.stringify({ v, pct, chev, box })}`);
      const cut = await side.locator(".sv-head .sv-v, .sv-head .sv-pct").evaluateAll((ns) => ns.filter((n) => n.scrollWidth > n.clientWidth).length);
      assert.equal(cut, 0, "the sum and the percent said whole");
      assert.equal(await fold.getAttribute("aria-expanded"), "false");
      // the page's card is its own: still open
      assert.equal(await page.locator("#view-groups .sv-hero").evaluate((e) => e.classList.contains("folded")), false);
      assert.equal(await page.evaluate(() => [localStorage.getItem("magpie.savedSideFolded"), localStorage.getItem("magpie.savedFolded")].join()), "1,");
      await page.reload();
      await side.locator(".sv-head .sv-v").waitFor({ timeout: boot });
      assert.equal(await side.evaluate((e) => e.classList.contains("folded")), true, "still folded after a reload");
      // a key opens it again, and opens no page
      await page.evaluate(() => window.show("agents"));
      await fold.focus();
      await page.keyboard.press("Enter");
      await side.locator(".sv-spark").waitFor();
      assert.equal(await page.evaluate(() => document.activeElement?.classList.contains("sv-go")), true, "focus kept on the card");
      assert.equal(await fold.getAttribute("aria-expanded"), "true");
      assert.equal(await page.locator("#view-groups").isVisible(), false, "the card opens no page");
      await calm();
      assert(Math.abs((await side.boundingBox()).height - open0) < 2, "as tall as before");
      assert.equal(await page.evaluate(() => localStorage.getItem("magpie.savedSideFolded")), null);
      assert.deepEqual(errors, []);
    });
  }

  // the sum and the percent travel: as a glide starts each is drawn where
  // it was said before, the big figure shrinking into the row and growing
  // out of it, in the page's card and the sidebar's
  test(`${engine}: with motion on, the sum and the percent travel between the open card and the folded row`, async (t) => {
    const { page, errors } = await open(t, engine, { motion: "no-preference", name: "-travel" });
    await page.locator("#view-groups .sv-hero .sv-big").waitFor({ timeout: boot });
    await page.locator("#side .sv-side .sv-spark").waitFor({ timeout: boot });
    await page.waitForFunction(() => !document.getAnimations().some((a) => a.playState === "running" && !(a instanceof CSSTransition)), null, { timeout: 3000 });
    // the figures done rolling too: one still short of its last digits is
    // narrower than the one the row says
    await page.waitForFunction(() => ["#view-groups .sv-hero .sv-big", "#side .sv-side > .sv-v"].every((q) => document.querySelector(q)?.textContent === "Saved $51.30"), null, { timeout: boot });
    for (const card of ["#view-groups .sv-hero", "#side .sv-side"]) {
      for (const way of ["fold", "open"]) {
        const r = await page.evaluate((q) => {
          const c = document.querySelector(q);
          const live = (m) => [...c.querySelectorAll(`[data-m="${m}"]`)].find((n) => !n.closest(".sv-out, .sv-ghost"));
          const text = (n) => { const g = document.createRange(); g.selectNodeContents(n); const b = g.getBoundingClientRect(); return { x: b.left, y: b.top + b.height / 2, w: b.width, h: b.height, said: n.textContent }; };
          const was = { sum: text(live("sum")), pct: text(live("pct")) };
          (c.querySelector(":scope > .sv-go") || c.querySelector(".sv-fold")).click();
          const all = c.getAnimations({ subtree: true }).filter((a) => !(a instanceof CSSAnimation) && !(a instanceof CSSTransition));
          for (const a of all) { a.pause(); a.currentTime = 0; }
          const now = { sum: text(live("sum")), pct: text(live("pct")) };
          const out = [...c.querySelectorAll(".sv-out [data-m], .sv-ghost [data-m]")].filter((n) => getComputedStyle(n).visibility !== "hidden").length;
          const moving = ["sum", "pct"].map((m) => live(m).getAnimations().filter((a) => all.includes(a)).map((a) => [a.effect.getTiming().duration, a.effect.getTiming().easing.replace(/ /g, "")]));
          for (const a of all) a.play();
          return { was, now, out, moving };
        }, card);
        ["sum", "pct"].forEach((m, i) => {
          const [a, b] = [r.was[m], r.now[m]];
          // the percent's words are left out in a narrow row: as tall then
          const size = m === "pct" && a.said !== b.said ? Math.abs(a.h - b.h) : Math.abs(a.w - b.w);
          assert(Math.abs(a.x - b.x) < 2 && Math.abs(a.y - b.y) < 2 && size < 2, `${card} ${way}: the ${m} starts where it was said: ${JSON.stringify(r)}`);
          assert.equal(r.moving[i].length, 1, `${card} ${way}: the ${m} moves: ${JSON.stringify(r.moving)}`);
          const [ms, easing] = r.moving[i][0];
          assert(ms < 300 && easing === "cubic-bezier(0.23,1,0.32,1)", JSON.stringify(r.moving));
        });
        assert.equal(r.out, 0, `${card} ${way}: said once, not also where it was`);
        await page.waitForFunction((q) => !document.querySelector(q).getAnimations({ subtree: true }).some((a) => a.playState === "running"), card, { timeout: 3000 });
        assert.equal(await page.locator(card + " :is(.sv-out, .sv-ghost)").count(), 0, "what went is gone");
      }
    }
    assert.deepEqual(errors, []);
  });

  test(`${engine}: with motion reduced, the sidebar's card folds at once and what opens fades in`, async (t) => {
    const { page, errors } = await open(t, engine, { name: "-side-calm" });
    const side = page.locator("#side .sv-side");
    await side.locator(".sv-spark").waitFor({ timeout: boot });
    const moved = () => page.evaluate(() => document.querySelector("#side .sv-side").getAnimations({ subtree: true }).filter((a) => !(a instanceof CSSAnimation) && !(a instanceof CSSTransition)).map((a) => Object.keys(a.effect.getKeyframes()[0]).filter((k) => !["offset", "easing", "composite", "computedOffset"].includes(k)).join()));
    await side.click();
    assert.deepEqual((await moved()).filter((k) => k !== "opacity"), [], "nothing moves as it folds");
    await side.click();
    const fades = await moved();
    assert(fades.length && fades.every((k) => k === "opacity"), `only fades: ${JSON.stringify(fades)}`);
    assert.deepEqual(errors, []);
  });
}
