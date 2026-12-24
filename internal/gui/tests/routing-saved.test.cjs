// Run with Node's test runner and Playwright on the module path; see README.md.
// What the routing groups saved (/api/groups/saved), in large type where
// magpie opens: a card at the top of the sidebar's foot that opens the
// Routing groups page, a line over the tray panel's tabs that opens it in
// the window, and over the page itself the figure with its days, each
// group's share, the periods and Share. Nothing at all while nothing was
// saved. Every language, Chromium and WebKit, wide and a phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/cheap", name: "cheap", providerName: "A", icon: "generic" },
  { id: "b/dear", name: "dear", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[0].toUpperCase() }));
const groups = ["mix", "even"].map((id) => ({ id, name: id[0].toUpperCase() + id.slice(1), members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) }));

const dayOf = (back) => {
  const d = new Date();
  d.setDate(d.getDate() - back);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};
const days = (n, cost, alone) => Array.from({ length: n }, (_, i) => ({ day: dayOf(n - 1 - i), cost: i % 3 ? cost / n : 0, alone: i % 3 ? alone / n : 0 }));
// each group's own days ([cost, alone] a day) its share of every day's
const period = (p, cost, alone, n) => {
  // mix on every day of calls, even on the last three alone
  const all = days(n, cost, alone), daily = (c, a) => all.map((d) => [d.cost * c, d.alone * a]);
  const late = (c, a) => all.map((_, i) => (i >= n - 3 ? [(cost * c) / 3, (alone * a) / 3] : [0, 0]));
  return {
    period: p, cost, alone, calls: 40, unpriced: 2,
    groups: [
      { id: "mix", name: "Mix", cost: cost * 0.4, alone: alone * 0.7, member: "b/dear", calls: 30, daily: daily(0.4, 0.7) },
      { id: "even", name: "Even", cost: cost * 0.6, alone: alone * 0.3, member: "b/dear", calls: 10, daily: late(0.6, 0.3) },
    ],
    days: all,
  };
};
const saved = { "7d": period("7d", 1.95, 8.25, 7), "30d": period("30d", 12.5, 63.8, 30), all: period("all", 40, 240, 9) };
const none = { period: "30d", cost: 0, alone: 0, calls: 0, groups: [], days: days(30, 0, 0) };
// calls that saved nothing: chen's month (12-23), every one of them on the
// priciest member or on one that cost more; and one of no known price
const level = (p) => ({ period: p, cost: 59.67, alone: 58.1, calls: 412, groups: [{ id: "mix", name: "Mix", cost: 59.67, alone: 58.1, member: "claude/claude-opus-5-5", calls: 412 }], days: days(p === "7d" ? 7 : 30, 59.67, 58.1) });
const unknown = { ...none, unpriced: 3 };
const nothing = {
  en: { k: "Smart routing", s: "Saved $", aria: "Saved by routing", month: "Past 30 days", none: "Nothing saved in this period" },
  zh: { k: "智能路由", s: "已省 $", aria: "智能路由已省", month: "近 30 天", none: "这段时间没有省下" },
  "zh-TW": { k: "智慧路由", s: "已省 $", aria: "智慧路由已省", month: "近 30 天", none: "這段時間沒有省下" },
  ja: { k: "スマートルーティング", s: "節約額 $", aria: "ルーティングで節約", month: "過去 30 日", none: "この期間の節約はありません" },
  de: { k: "Smartes Routing", s: "Gespart: $", aria: "Durch Routing gespart", month: "Letzte 30 Tage", none: "In diesem Zeitraum nichts gespart" },
  ko: { k: "스마트 라우팅", s: "절감액 $", aria: "라우팅 절감액", month: "최근 30일", none: "이 기간에는 절감액이 없어요" },
};

// a day that cost $1.48 more than on the priciest member, for its cached
// input or its input at all, a day that saved $2, and the tooltip's
// sentence of 200 calls
const lost = {
  en: { cache: "spent $13.58, $1.48 more because of cached input", input: "spent $13.58, $1.48 more because of input", saved: "saved $2.00, spent $1.00", why: "200 calls cost $1.83 more than they would have on the group's priciest member, because of their cached input." },
  zh: { cache: "花 $13.58，因为缓存输入多花 $1.48", input: "花 $13.58，因为输入多花 $1.48", saved: "省 $2.00，花 $1.00", why: "200 次调用比用组内最贵的成员多花了 $1.83，因为缓存输入更贵。" },
  "zh-TW": { cache: "花 $13.58，因為快取輸入多花 $1.48", input: "花 $13.58，因為輸入多花 $1.48", saved: "省 $2.00，花 $1.00", why: "200 次呼叫比用組內最貴的成員多花了 $1.83，因為快取輸入更貴。" },
  ja: { cache: "$13.58 使用、キャッシュ入力の分 $1.48 多め", input: "$13.58 使用、入力の分 $1.48 多め", saved: "$2.00", why: "200 件の呼び出しは、キャッシュ入力の料金のため、グループ内で最も高いメンバーより $1.83 多くかかりました。" },
  de: { cache: "$13.58 ausgegeben, $1.48 mehr wegen Eingabe aus dem Cache", input: "$13.58 ausgegeben, $1.48 mehr wegen der Eingabe", saved: "$2.00", why: "200 Aufrufe kosteten wegen ihrer Eingabe aus dem Cache $1.83 mehr als mit dem teuersten Mitglied der Gruppe." },
  ko: { cache: "비용 $13.58, 캐시 입력 때문에 $1.48 더 들었어요", input: "비용 $13.58, 입력 때문에 $1.48 더 들었어요", saved: "$2.00", why: "호출 200건은 캐시 입력 비용 때문에 그룹에서 가장 비싼 멤버보다 $1.83 더 들었어요." },
};

const words = {
  en: { k: "Smart routing", s: "Saved $", sub: "80% less · Past 30 days", week: "Past 7 days" },
  zh: { k: "智能路由", s: "已省 $", sub: "少花 80% · 近 30 天", week: "近 7 天" },
  "zh-TW": { k: "智慧路由", s: "已省 $", sub: "少花 80% · 近 30 天", week: "近 7 天" },
  ja: { k: "スマートルーティング", s: "節約額 $", sub: "80% 削減 · 過去 30 日", week: "過去 7 日" },
  de: { k: "Smartes Routing", s: "Gespart: $", sub: "80 % weniger · Letzte 30 Tage", week: "Letzte 7 Tage" },
};

function serve(lang, web, answer, seen) {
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
    if (url.pathname === "/api/groups/saved") {
      seen.periods.push(url.searchParams.get("period"));
      return json(await answer(url.searchParams.get("period")));
    }
    if (url.pathname === "/api/copy") {
      seen.copied.push(r.request().postDataJSON().text);
      return json({});
    }
    if (url.pathname === "/api/image") {
      const b = r.request().postDataJSON();
      seen.images.push(b);
      return json(b.action === "save" ? { path: "~/Downloads/" + b.name + ".png" } : { ok: true });
    }
    if (url.pathname === "/api/window/main") {
      seen.opened.push(url.search);
      return json({});
    }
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

async function open(t, engine, { lang = "en", width = 1280, web = false, answer = (p) => saved[p || "30d"], at = "/?view=groups", name = "", motion = "reduce" } = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: motion })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      // a thumb's glide (WAAPI, not held by reduced motion) settled first
      await page.waitForFunction(() => !document.getAnimations().some((a) => a.playState === "running"), null, { timeout: 2000 }).catch(() => {});
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-routing-saved${name}.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], seen = { periods: [], copied: [], opened: [], images: [] };
  page.on("pageerror", (e) => errors.push(e.message));
  // the page's own address only: WebKit routes the picture's blob: URL too
  await page.route("http://magpie.test/**", serve(lang, web, answer, seen));
  await page.goto("http://magpie.test" + at);
  return { page, errors, seen };
}
const noPlaceholder = (s) => assert(!/\{[a-z]+\}/.test(s), `a placeholder left in ${JSON.stringify(s)}`);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    test(`${engine} ${lang}: the sidebar and the groups page say what routing saved`, async (t) => {
      const { page, errors, seen } = await open(t, engine, { lang });
      const side = page.locator("#side .side-foot .sv-side");
      await side.waitFor({ timeout: boot });
      assert.equal(await side.locator(".sv-k").textContent(), w.k);
      assert.equal(await side.locator(".sv-v").textContent(), w.s + "51.30");
      assert.equal(await side.locator(".sv-sub").textContent(), w.sub);
      assert.equal(await side.locator(".sv-spark polyline").count(), 1, "the days drawn under it");
      const tip = await side.getAttribute("title");
      assert(tip.includes("$12.50") && tip.includes("$63.80"), tip);
      noPlaceholder(tip);
      // over Settings, in the sidebar's foot
      const [card, prefs] = await Promise.all([side.boundingBox(), page.locator("#side #prefs").boundingBox()]);
      assert(card.y + card.height <= prefs.y + 0.5, `over Settings: ${JSON.stringify({ card, prefs })}`);

      const hero = page.locator("#view-groups .sv-hero");
      await hero.waitFor({ timeout: boot });
      assert.equal(await hero.locator(".sv-big").textContent(), w.s + "51.30");
      // the word is said as the amount is: small and grey over a large bare
      // amount, it read as money spent (_yuchanns_ on X, 12-24)
      const type = await hero.locator(".sv-big").evaluate((n) => [n, n.querySelector(".sv-n")].map((e) => { const c = getComputedStyle(e); return [c.fontSize, c.fontWeight, c.color].join(" "); }));
      assert.equal(type[0], type[1], "the word in the amount's type and colour");
      assert.equal(await hero.locator(".sv-k").textContent(), w.k);
      const sub = await hero.locator(".sv-sub").textContent();
      assert(sub.includes("$12.50") && sub.includes("$63.80"), sub);
      noPlaceholder(sub + (await hero.textContent()));
      // over the groups, each group's share most saved first
      const [h, first] = await Promise.all([hero.boundingBox(), page.locator('#view-groups .rt-group[data-id="mix"]').boundingBox()]);
      assert(h.y + h.height <= first.y, "over the groups");
      assert.deepEqual(await hero.locator(".sv-gname").allTextContents(), ["Mix", "Even"]);
      assert.equal(await hero.locator(".sv-chart polygon").count(), 1, "the room between the lines drawn");
      const border = await hero.evaluate((e) => { const c = getComputedStyle(e); return c.borderLeftWidth !== c.borderRightWidth || c.borderLeftColor !== c.borderRightColor; });
      assert.equal(border, false, "no left-border accent");

      // another period: asked for, and said in both places
      await hero.locator(".sv-pers .opt", { hasText: w.week }).click();
      await page.waitForFunction(() => document.querySelector("#view-groups .sv-big .sv-n")?.textContent === "$6.30");
      await page.waitForFunction(() => document.querySelector("#side .sv-side .sv-v .sv-n")?.textContent === "$6.30");
      assert(seen.periods.includes("7d"), JSON.stringify(seen.periods));
      assert.equal(await page.evaluate(() => localStorage.getItem("magpie.savedPeriod")), "7d", "kept for the next start");
      assert.deepEqual(errors, []);
    });
  }

  // Share hands on a picture of the card, not a sentence (the owner,
  // 12-05): copied at once, in a sheet that copies and saves it
  // (routing-saved-sharecard.test.cjs draws it in every language)
  test(`${engine}: Share copies a picture of the card`, async (t) => {
    const { page, errors, seen } = await open(t, engine, { at: "/?view=agents", name: "-share" });
    const side = page.locator("#side .sv-side");
    await side.waitFor({ timeout: boot });
    // the sidebar's card folds when pressed (chen, 12-05); the page is
    // the sidebar's Routing link away
    await page.evaluate(() => window.show("groups"));
    await page.locator("#view-groups .sv-hero").waitFor({ timeout: boot });
    assert.equal(await page.locator("#view-groups").isVisible(), true, "the groups page shown");
    await page.locator("#view-groups .sv-share").click();
    const sheet = page.locator("#modal .sv-sheet");
    await sheet.waitFor();
    const copyB = sheet.locator(".sv-copy");
    await page.waitForFunction(() => document.querySelector("#modal .sv-copy")?.classList.contains("done"));
    assert.equal(await copyB.textContent(), "Copied");
    assert.equal(seen.images.length, 1, "copied once, as it opened");
    assert.equal(seen.images[0].action, "copy");
    assert.equal(Buffer.from(seen.images[0].png, "base64").subarray(1, 4).toString(), "PNG");
    assert.deepEqual(seen.copied, [], "no sentence copied");
    // the picture in the sheet, the sentence what it says to a reader who can't see it
    const pic = sheet.locator("img.sv-pic");
    await page.waitForFunction(() => document.querySelector("#modal img.sv-pic")?.naturalWidth > 0);
    assert.equal(await pic.evaluate((i) => i.naturalWidth), 2400);
    assert.equal(await pic.getAttribute("alt"), "magpie's routing groups saved me $51.30 in the last 30 days, 80% less than always using the priciest model. https://usemagpie.ai");
    await sheet.locator(".sv-save").click();
    await page.waitForFunction(() => document.querySelector("#status")?.textContent.startsWith("Saved to"));
    assert.equal(seen.images.length, 2);
    assert.equal(seen.images[1].action, "save");
    assert.match(seen.images[1].name, /^magpie-saved-\d{4}-\d\d-\d\d$/);
    assert.equal(seen.images[1].png, seen.images[0].png, "the same picture saved");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: each group's row draws its own days, and picks them for the chart`, async (t) => {
    const { page, errors } = await open(t, engine, { name: "-group" });
    const hero = page.locator("#view-groups .sv-hero");
    await hero.waitFor({ timeout: boot });
    // mix: $44.66 alone, $5.00 spent; even: $19.14 alone, $7.50 spent
    assert.deepEqual(await hero.locator(".sv-gname").allTextContents(), ["Mix", "Even"]);
    assert.deepEqual(await hero.locator(".sv-gsaved").allTextContents(), ["$39.66", "$11.64"]);
    assert.deepEqual(await hero.locator(".sv-gpct").allTextContents(), ["89% less", "61% less"]);
    assert.equal(await hero.locator(".sv-group .sv-gspark polyline").count(), 2, "a line on every row");
    const lines = await hero.locator(".sv-gspark polyline").evaluateAll((ls) => ls.map((l) => l.getAttribute("points")));
    assert.notEqual(lines[0], lines[1], "each its own days");
    const cost = () => hero.locator(".sv-chart .sv-cost").getAttribute("points");
    const every = await cost();
    assert.equal(await hero.locator(".sv-read").textContent(), "Past 30 days");

    // a row picked: the chart is its days, said over it, the row pressed
    const even = hero.locator('.sv-group[data-id="even"]');
    await even.click();
    await page.waitForFunction(() => document.querySelector("#view-groups .sv-read")?.textContent === "Even · Past 30 days");
    assert.notEqual(await cost(), every, "the group's own line");
    assert.equal(await even.getAttribute("aria-pressed"), "true");
    // kept over another period
    await hero.locator(".sv-pers .opt", { hasText: "Past 7 days" }).click();
    await page.waitForFunction(() => document.querySelector("#view-groups .sv-big .sv-n")?.textContent === "$6.30");
    assert.equal(await hero.locator(".sv-read").textContent(), "Even · Past 7 days");
    await hero.locator(".sv-pers .opt", { hasText: "Past 30 days" }).click();
    await page.waitForFunction(() => document.querySelector("#view-groups .sv-big .sv-n")?.textContent === "$51.30");
    // again, by its key: every group's, and the key's place kept
    await even.focus();
    await page.keyboard.press("Enter");
    await page.waitForFunction(() => document.querySelector("#view-groups .sv-read")?.textContent === "Past 30 days");
    assert.equal(await cost(), every);
    assert.equal(await page.evaluate(() => document.activeElement?.dataset.id), "even", "focus on the row drawn again");
    assert.equal(await even.getAttribute("aria-pressed"), "false");
    assert.deepEqual(errors, []);
  });

  // iTialx on X, 12-24: their Nov 3 cost more than the priciest member alone,
  // and its line left the chart over the top
  for (const [what, list] of [
    ["a day of a month", days(30, 60, 300).map((d, i) => (i === 12 ? { ...d, cost: 50 } : d))],
    ["the only day", [{ day: dayOf(0), cost: 50, alone: 40 }]],
    ["a day with nothing to weigh it by", [{ day: dayOf(1), cost: 50, alone: 0 }, { day: dayOf(0), cost: 0, alone: 0 }]],
  ]) {
    test(`${engine}: ${what} dearer than the priciest member alone stays inside the chart`, async (t) => {
      const sum = (k) => list.reduce((n, d) => n + d[k], 0);
      const cost = sum("cost"), alone = Math.max(sum("alone"), cost + 1);
      const answer = (p) => ({ period: p || "30d", cost, alone, calls: 40, days: list,
        groups: [{ id: "mix", name: "Mix", cost, alone, member: "b/dear", calls: 40, daily: list.map((d) => [d.cost, d.alone]) }] });
      const { page, errors } = await open(t, engine, { name: "-over-" + list.length, answer });
      const hero = page.locator("#view-groups .sv-hero");
      await hero.locator(".sv-chart svg").waitFor({ timeout: boot });
      // every point's height, the box's own 0 to 88 with room for the stroke
      const drawn = () => hero.locator(".sv-chart").evaluate((c) => {
        const box = c.querySelector("svg").viewBox.baseVal;
        const ys = (q) => (c.querySelector(q)?.getAttribute("points") || "").split(/[ ,]+/).filter((_, i) => i % 2).map(Number);
        return { h: box.height, cost: ys(".sv-cost"), alone: ys(".sv-alone"), gap: ys(".sv-gap") };
      });
      const inside = async (whose) => {
        const c = await drawn();
        assert.equal(c.cost.length, Math.max(2, list.length), `${whose}: the cost's line drawn`);
        for (const k of ["cost", "alone", "gap"]) for (const y of c[k]) assert(y >= 1 && y <= c.h - 1, `${whose}: ${k} at ${y}, outside 0 to ${c.h}`);
        assert(Math.min(...c.cost) < Math.min(...c.alone), `${whose}: the dearer day still over the dashed line`);
      };
      await inside("every group");
      await hero.locator('.sv-group[data-id="mix"]').click();
      await page.waitForFunction(() => document.querySelector("#view-groups .sv-read")?.textContent.startsWith("Mix"));
      await inside("a picked group");
      assert.deepEqual(errors, []);
    });
  }

  // such a day said "saved $0.00" beside a cost over the dashed line, and
  // a period of them "Nothing saved", with no word of why
  for (const [lang, w] of Object.entries(lost)) {
    test(`${engine} ${lang}: a day dearer than the priciest member alone says why, and so does the figure's tooltip`, async (t) => {
      const list = [{ day: dayOf(2), cost: 13.58, alone: 12.1 }, { day: dayOf(1), cost: 13.58, alone: 12.1, input: true }, { day: dayOf(0), cost: 1, alone: 3 }];
      let alone = 40;
      const answer = (p) => ({ period: p || "30d", cost: 28.16, alone, calls: 40, days: list, moreCalls: 200, more: 1.83,
        groups: [{ id: "mix", name: "Mix", cost: 28.16, alone, member: "b/dear", calls: 40, daily: list.map((d) => [d.cost, d.alone]) }] });
      const { page, errors } = await open(t, engine, { lang, name: "-lost", answer });
      const hero = page.locator("#view-groups .sv-hero"), read = hero.locator(".sv-read");
      await hero.locator(".sv-chart svg").waitFor({ timeout: boot });
      assert((await hero.locator(".sv-big").getAttribute("title")).endsWith(w.why), await hero.locator(".sv-big").getAttribute("title"));
      const over = async (i) => {
        const b = await hero.locator(".sv-chart").boundingBox();
        await page.mouse.move(b.x + (b.width - 2) * (i / 2) + 1, b.y + b.height / 2);
        return read.textContent();
      };
      for (const whose of ["every group", "a picked group"]) {
        const said = [await over(0), await over(1), await over(2)];
        for (const [i, v] of [w.cache, w.input, w.saved].entries()) assert(said[i].includes(v), `${whose}: ${said[i]}, not ${v}`);
        said.forEach(noPlaceholder);
        if (whose === "every group") {
          await hero.locator('.sv-group[data-id="mix"]').click();
          await page.waitForFunction(() => document.querySelector("#view-groups .sv-read")?.textContent.startsWith("Mix"));
        }
      }
      // a period that nets no saving has no row to unfold: its line says it
      alone = 28;
      await page.evaluate(() => {
        const now = Date.now;
        Date.now = () => now() + 61e3;
        window.dispatchEvent(new Event("focus"));
      });
      await hero.locator(".sv-none").waitFor();
      assert((await hero.locator(".sv-none").getAttribute("title")).endsWith(w.why), await hero.locator(".sv-none").getAttribute("title"));
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: with motion on, the figures roll up, the chart sweeps in and the rows follow`, async (t) => {
    const { page, errors } = await open(t, engine, { motion: "no-preference" });
    // every figure the sidebar's card and the page's say on the way, kept
    await page.evaluate(() => {
      window.said = { side: [], big: [] };
      new MutationObserver(() => {
        const s = document.querySelector("#side .sv-side .sv-v .sv-n")?.textContent, b = document.querySelector("#view-groups .sv-big .sv-n")?.textContent;
        if (s && s !== window.said.side.at(-1)) window.said.side.push(s);
        if (b && b !== window.said.big.at(-1)) window.said.big.push(b);
      }).observe(document.body, { subtree: true, childList: true, characterData: true });
    });
    await page.waitForFunction(() => document.querySelector("#view-groups .sv-big .sv-n")?.textContent === "$51.30" && document.querySelector("#side .sv-side .sv-v .sv-n")?.textContent === "$51.30", null, { timeout: boot });
    const said = await page.evaluate(() => window.said);
    const n = (v) => Number(v.slice(1).replace(/,/g, ""));
    for (const k of ["side", "big"]) {
      const v = said[k].map(n);
      assert(v.length >= 4, `${k} rolled through ${said[k].join(" ")}`);
      assert(v.every((x, i) => !i || x >= v[i - 1]), `${k} only goes up: ${said[k].join(" ")}`);
      assert.equal(v.at(-1), 51.3);
    }
    const looks = () => page.evaluate(() => ({
      sweep: getComputedStyle(document.querySelector("#view-groups .sv-chart > svg")).animationName,
      rows: [...document.querySelectorAll("#view-groups .sv-group")].map((r) => getComputedStyle(r).animationName + " " + getComputedStyle(r).animationDelay),
    }));
    assert.deepEqual(await looks(), { sweep: "sv-sweep", rows: ["sv-row 0.12s", "sv-row 0.148s"] });
    // another group picked: its days sweep in, the rows stay where they are
    await page.locator('#view-groups .sv-group[data-id="even"]').click();
    await page.waitForFunction(() => document.querySelector('#view-groups .sv-group[data-id="even"]').getAttribute("aria-pressed") === "true");
    assert.deepEqual(await looks(), { sweep: "sv-sweep", rows: ["none 0s", "none 0s"] });
    // the page left and shown again draws it again, the same: nothing moves
    await page.evaluate(() => window.show("routing"));
    await page.evaluate(() => window.show("groups"));
    await page.waitForFunction(() => !document.querySelector("#view-groups").hidden);
    assert.deepEqual(await looks(), { sweep: "none", rows: ["none 0s", "none 0s"] });
    // a new period: the big figure rolls from the old one, down this time
    await page.evaluate(() => { window.said.big = []; });
    await page.locator('#view-groups .sv-pers .opt[data-period="7d"]').click();
    await page.waitForFunction(() => document.querySelector("#view-groups .sv-big .sv-n")?.textContent === "$6.30");
    const down = (await page.evaluate(() => window.said.big)).map(n);
    assert(down.length >= 3 && down.every((x, i) => !i || x <= down[i - 1]), `rolled down: ${down.join(" ")}`);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a row of one logo leaves no blank before the group's name`, async (t) => {
    const { page, errors } = await open(t, engine, { name: "-logos" });
    const row = page.locator('#view-groups .rt-group[data-id="mix"]');
    await row.waitFor({ timeout: boot });
    const [handle, name] = await Promise.all([row.locator("> .rt-ghandle").boundingBox(), row.locator(".nm b").boundingBox()]);
    assert(handle.width <= 24, `the logo cell ${handle.width}px`);
    assert(name.x - (handle.x + handle.width) <= 13, `the name ${name.x - handle.x - handle.width}px after it`);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a phone's width keeps the page's figure whole, no sideways scroll`, async (t) => {
    const { page, errors } = await open(t, engine, { width: 390, web: true, name: "-narrow" });
    const hero = page.locator("#view-groups .sv-hero");
    await hero.waitFor({ timeout: boot });
    const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    assert(over <= 0, `no sideways scroll (${over}px)`);
    const [h, big] = await Promise.all([hero.boundingBox(), hero.locator(".sv-big").boundingBox()]);
    assert(big.x + big.width <= h.x + h.width, "the figure inside its card");
    // the label and Share on one line, the periods under them
    const [k, share, pers] = await Promise.all([".sv-top .sv-k", ".sv-share", ".sv-pers"].map((q) => hero.locator(q).boundingBox()));
    assert(Math.abs(k.y + k.height / 2 - (share.y + share.height / 2)) < 4, "Share beside the label");
    assert(pers.y >= share.y + share.height, "the periods under them");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the tray panel says it over every tab and opens the window's groups`, async (t) => {
    const { page, errors, seen } = await open(t, engine, { width: 380, web: true, at: "/?mode=panel", name: "-panel" });
    const strip = page.locator("#view-agents > .sv-stripbox > .sv-strip");
    await strip.waitFor({ timeout: boot });
    assert.equal(await strip.evaluate((e) => e === e.parentElement.firstElementChild), true, "at the top");
    const text = await strip.textContent();
    assert(text.includes("$51.30") && text.includes("80% less") && !text.includes("Past 30 days"), text);
    assert.match(await strip.getAttribute("title"), /^Past 30 days\n/, "the period in its tooltip");
    const cut = await strip.evaluate((e) => [e, e.querySelector(".sv-k")].filter((n) => n.scrollWidth > n.clientWidth).length);
    assert.equal(cut, 0, "nothing in it cut off");
    for (const tab of ["usage", "stats", "routing"]) {
      await page.evaluate((tab) => { document.body.dataset.ptab = tab; }, tab);
      assert.equal(await strip.isVisible(), true, `shown on ${tab}`);
    }
    await strip.click();
    for (let i = 0; i < 50 && !seen.opened.length; i++) await page.waitForTimeout(100);
    assert.deepEqual(seen.opened, ["?view=groups"]);
    assert.deepEqual(errors, []);
  });

  // a card that Settings said was On was gone while the month's calls
  // had saved nothing, with no word of why (chen on Discord, 12-23)
  for (const [lang, w] of Object.entries(nothing)) {
    test(`${engine} ${lang}: calls that saved nothing keep the cards, saying so`, async (t) => {
      const { page, errors } = await open(t, engine, { lang, answer: (p) => level(p || "30d"), name: "-level" });
      const side = page.locator("#side .side-foot .sv-side");
      await side.waitFor({ timeout: boot });
      assert.equal(await side.locator(".sv-k").textContent(), w.k);
      assert.equal(await side.locator(".sv-v").textContent(), w.s + "0.00", "never below zero");
      assert.equal(await side.locator(".sv-sub").textContent(), w.month, "no percent of nothing");
      assert.equal(await side.locator(".sv-spark").count(), 0, "no line of nothing");
      // Japanese and Korean name the one it is held against first
      const title = await side.getAttribute("title");
      for (const v of ["$59.67", "$58.10"]) assert.ok(title.includes(v), `what was spent, against what: ${title}`);
      assert.equal(await side.locator(".sv-go").getAttribute("aria-label"), `${w.aria} $0.00 · ${w.month}`);
      const cut = await side.evaluate((e) => [...e.querySelectorAll(".sv-k, .sv-v, .sv-sub")].filter((n) => n.scrollWidth > n.clientWidth + 1).map((n) => n.textContent));
      assert.deepEqual(cut, [], "nothing in it cut off");
      // it folds to its row and opens again, as any other
      await side.locator(".sv-go").click();
      await page.waitForFunction(() => document.querySelector("#side .sv-side").classList.contains("folded") && !document.querySelector("#side .sv-side .sv-k"));
      assert.equal(await side.locator(".sv-v").textContent(), w.s + "0.00");
      assert.equal(await side.locator(".sv-pct").count(), 0);
      await side.locator(".sv-go").click();
      await side.locator(".sv-k").waitFor();
      // the groups page keeps its card, its periods to pick from
      const hero = page.locator("#view-groups .sv-hero");
      assert.equal(await hero.locator(".sv-none").textContent(), w.none);
      const whole = await hero.locator(".sv-none").getAttribute("title");
      for (const v of ["$59.67", "$58.10"]) assert.ok(whole.includes(v), `the page says it too: ${whole}`);
      assert.equal(await hero.locator(".sv-pers .opt").count(), 3);
      assert.equal(await hero.locator(".sv-share, .sv-big").count(), 0, "nothing to share");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: the tray panel keeps its line when the calls saved nothing`, async (t) => {
      const { page, errors, seen } = await open(t, engine, { lang, width: 380, web: true, at: "/?mode=panel", answer: (p) => level(p || "30d"), name: "-level-panel" });
      const strip = page.locator("#view-agents > .sv-stripbox > .sv-strip");
      await strip.waitFor({ timeout: boot });
      assert.equal(await strip.textContent(), w.k + w.s + "0.00");
      assert.equal((await strip.getAttribute("title")).split("\n")[0], w.month);
      const cut = await strip.evaluate((e) => [e, e.querySelector(".sv-k")].filter((n) => n.scrollWidth > n.clientWidth).length);
      assert.equal(cut, 0, "nothing in it cut off");
      await strip.click();
      for (let i = 0; i < 50 && !seen.opened.length; i++) await page.waitForTimeout(100);
      assert.deepEqual(seen.opened, ["?view=groups"]);
      assert.deepEqual(errors, []);
    });
  }

  // the word never stands without its figure while a period is read
  test(`${engine}: a period not read yet says no "Saved" of nothing`, async (t) => {
    let go;
    const held = new Promise((r) => { go = r; });
    const { page, errors, seen } = await open(t, engine, { answer: async (p) => { if (p === "7d") await held; return saved[p || "30d"]; }, name: "-unread" });
    const hero = page.locator("#view-groups .sv-hero");
    await hero.locator(".sv-big").waitFor({ timeout: boot });
    await hero.locator('.sv-pers .opt[data-period="7d"]').click();
    for (let i = 0; i < 50 && !seen.periods.includes("7d"); i++) await page.waitForTimeout(100);
    assert.equal(await hero.locator(".sv-none").textContent(), "");
    assert.equal(await page.locator(".sv-big:visible, .sv-v:visible, .sv-side:visible").count(), 0, "no sum, nor its word");
    go();
    await hero.locator(".sv-big").waitFor();
    assert.equal(await hero.locator(".sv-big").textContent(), "Saved $6.30");
    assert.equal(await page.locator("#side .sv-side .sv-v").textContent(), "Saved $6.30");
    assert.deepEqual(errors, []);
  });

  for (const [what, answer] of [["no call", none], ["no call of a known price", unknown]]) {
    test(`${engine}: ${what}, nothing said`, async (t) => {
      const { page, errors, seen } = await open(t, engine, { answer: () => answer, name: "-none" });
      await page.locator('#view-groups .rt-group[data-id="mix"]').waitFor({ timeout: boot });
      for (let i = 0; i < 50 && !seen.periods.length; i++) await page.waitForTimeout(100);
      await page.waitForTimeout(300); // its answer drawn, if it drew anything
      assert(seen.periods.length >= 1, "asked");
      assert.equal(await page.locator(".sv-side:visible, .sv-hero:visible, .sv-strip:visible").count(), 0);
      assert.deepEqual(errors, []);
    });
  }
}
