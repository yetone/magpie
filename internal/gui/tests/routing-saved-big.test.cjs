// Run with Node's test runner and Playwright on the module path; see README.md.
// A large saving stays inside its cards (hh0592821 on Discord: entering the
// Routing groups page from another page, a large saved sum ran past the
// card, and after 7 days and back to 30 days it was cut off). The page's
// big figure shrinks to say itself whole, the chart is drawn at the card's
// width, and nothing scrolls the page sideways: on the first frames after
// the page is entered from Agents, after each period's switch, after the
// window is resized while it is shown, and with the figures rolling. The
// sidebar's card says its sum whole too, not cut to an ellipsis. In
// dollars and in yuan, every language, Chromium and WebKit, from the
// reporter's window (macOS app, 1580px) to a phone's width.
// MAGPIE_ROUTING_ASSETS selects older assets to see it fail; BROWSER,
// LANGS and WIDTHS narrow a run, and ARTIFACT_DIR keeps a screenshot of
// each.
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
// what each period saved: 30 days the reporter's size (it ended in 73.82),
// 7 days a million and more, all time larger still
const SAVED = { "30d": 98765432173.82, "7d": 1234567.89, all: 296296296521.46 };
const COST = 2000;
const period = (p, n) => {
  const saved = SAVED[p], alone = saved + COST;
  const days = Array.from({ length: n }, (_, i) => ({ day: dayOf(n - 1 - i), cost: i % 3 ? COST / n : 0, alone: i % 3 ? alone / n : 0 }));
  const daily = (k) => days.map((d) => [d.cost * k, d.alone * k]);
  return {
    period: p, cost: COST, alone, calls: 40, unpriced: 0,
    groups: [
      { id: "mix", name: "Mix", cost: COST * 0.6, alone: alone * 0.6, member: "b/dear", calls: 30, daily: daily(0.6) },
      { id: "even", name: "Even", cost: COST * 0.4, alone: alone * 0.4, member: "b/dear", calls: 10, daily: daily(0.4) },
    ],
    days,
  };
};
const saved = { "7d": period("7d", 7), "30d": period("30d", 30), all: period("all", 9) };
const RATE = 7.2;
const CURRENCIES = { $: { settings: {}, rate: 1 }, "¥": { settings: { currency: "cny" }, rate: RATE } };
// the amount with the word beside it, as each language orders the two
const WORD = { en: "Saved ", zh: "已省 ", "zh-TW": "已省 ", ja: "節約額 ", de: "Gespart: ", ko: "절감액 " };
const say = (sign, v, lang = "en") => WORD[lang] + sign + v.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });

function serve(lang, settings) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", ...settings }, fx: { rate: RATE, at: new Date().toISOString(), stale: false, yuan: [] } });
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

async function open(t, engine, { lang, width, settings, motion = "reduce", name, at = "/?view=agents", store = {} }) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: motion })).newPage();
  const shots = [];
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      for (const [file, png] of shots) await fs.writeFile(path.join(process.env.ARTIFACT_DIR, file), png);
    }
    await browser.close();
  });
  page.shot = async (w) => { if (process.env.ARTIFACT_DIR) shots.push([`${engine}-${lang}-${w}-routing-saved-big${name}.png`, await page.screenshot()]); };
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("http://magpie.test/**", serve(lang, settings));
  await page.addInitScript((store) => { for (const [k, v] of Object.entries(store)) localStorage.setItem(k, v); }, store);
  // entered from another page, the reporter's way
  await page.goto("http://magpie.test" + at);
  if (at.includes("mode=panel")) return { page, errors };
  // the sidebar's card is there once a period is read (hidden in a
  // narrow window's top bar layout, so only attached)
  await page.locator("#side .side-foot .sv-side .sv-v").waitFor({ state: "attached", timeout: boot });
  return { page, errors };
}

// where the page's figure, the chart and the sidebar's sum are, against
// the cards they are in; run in the page, on one frame
function look() {
  const hero = document.querySelector("#view-groups .sv-hero");
  if (!hero || hero.hidden || !hero.querySelector(".sv-big")) return null;
  const inner = (n) => {
    const r = n.getBoundingClientRect(), c = getComputedStyle(n);
    return { l: r.left + parseFloat(c.borderLeftWidth) + parseFloat(c.paddingLeft), r: r.right - parseFloat(c.borderRightWidth) - parseFloat(c.paddingRight) };
  };
  const text = (n) => {
    const g = document.createRange();
    g.selectNodeContents(n);
    const rs = [...g.getClientRects()].filter((r) => r.width > 0);
    return { l: Math.min(...rs.map((r) => r.left)), r: Math.max(...rs.map((r) => r.right)) };
  };
  const big = hero.querySelector(".sv-big"), svg = hero.querySelector(".sv-chart > svg").getBoundingClientRect();
  const v = document.querySelector("#view-groups");
  const out = { card: inner(hero), says: big.textContent, sum: text(big), cut: big.scrollWidth - big.clientWidth, chart: { l: svg.left, r: svg.right }, wider: hero.scrollWidth - hero.clientWidth, sideways: Math.max(v.scrollWidth - v.clientWidth, document.documentElement.scrollWidth - innerWidth) };
  // what runs past the page, when something does: the outermost of each
  if (out.sideways > 1) {
    const edge = v.getBoundingClientRect().right, past = [...v.querySelectorAll("*")].filter((n) => n.getBoundingClientRect().right > edge + 1);
    const outer = past.filter((n) => !past.includes(n.parentElement));
    // the toolbar's New button alone is #10282 (it runs past a narrow page
    // for a frame whatever the sum, at 420px in German and Japanese)
    out.toolbarOnly = outer.length > 0 && outer.every((n) => n.matches("button.rt-gnew"));
    out.past = outer.slice(0, 6).map((n) => `${n.tagName.toLowerCase()}.${[...n.classList].join(".")} ${Math.round(n.getBoundingClientRect().width)}`);
  }
  const side = document.querySelector("#side .side-foot .sv-side:not(.folded)");
  const sum = side?.querySelector(":scope > .sv-v");
  if (sum && sum.offsetParent) Object.assign(out, { sideCard: inner(side), sideSum: text(sum), sideCut: sum.scrollWidth - sum.clientWidth, sideSays: sum.textContent });
  return out;
}
// what is wrong in one look, or nothing
function wrong(m, want) {
  const bad = [];
  const inside = (a, b) => a.l >= b.l - 0.5 && a.r <= b.r + 0.5;
  if (!inside(m.sum, m.card)) bad.push(`the sum ${JSON.stringify(m.says)} at ${Math.round(m.sum.l)}..${Math.round(m.sum.r)} past its card ${Math.round(m.card.l)}..${Math.round(m.card.r)}`);
  if (m.cut > 0.5) bad.push(`the sum cut by ${m.cut}px`);
  if (!inside(m.chart, m.card)) bad.push(`the chart at ${Math.round(m.chart.l)}..${Math.round(m.chart.r)} past its card ${Math.round(m.card.l)}..${Math.round(m.card.r)}`);
  if (m.wider > 1) bad.push(`the card's insides ${m.wider}px wider than it`);
  if (m.sideways > 1 && !m.toolbarOnly) bad.push(`the page scrolls ${m.sideways}px sideways (${(m.past || []).join(", ")})`);
  if (m.sideCard) {
    if (!inside(m.sideSum, m.sideCard)) bad.push(`the sidebar's sum ${JSON.stringify(m.sideSays)} past its card`);
    if (m.sideCut > 0.5) bad.push(`the sidebar's sum cut by ${m.sideCut}px`);
  }
  if (want && m.says !== want) bad.push(`the sum says ${JSON.stringify(m.says)}, not ${JSON.stringify(want)}`);
  if (want && m.sideSays && m.sideSays !== want) bad.push(`the sidebar says ${JSON.stringify(m.sideSays)}, not ${JSON.stringify(want)}`);
  return bad;
}
// show runs in the page and looks on each of its first frames
async function frames(page, show, n = 12) {
  return page.evaluate(async ([show, look, n]) => {
    const seen = [];
    const at = new Function("return " + look)();
    new Function(show)();
    for (let i = 0; i < n; i++) {
      await new Promise((r) => requestAnimationFrame(r));
      const m = at();
      if (m) seen.push(m);
    }
    return seen;
  }, [show, look.toString(), n]);
}
async function settled(page, want) {
  // a roll has ended when the figure says what it was rolling to
  if (want) await page.waitForFunction((want) => document.querySelector("#view-groups .sv-big")?.textContent === want, want, { timeout: 5000 }).catch(() => {});
  await page.waitForFunction(() => !document.getAnimations().some((a) => a.playState === "running"), null, { timeout: 5000 }).catch(() => {});
  return page.evaluate(`(${look})()`);
}
const per = (page, id) => page.locator(`#view-groups .sv-pers .opt[data-period="${id}"]`).click();

const ENGINES = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
// down to 390: narrower, the page's toolbar runs past it whatever the sum (#10282)
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1580, 1280, 1000, 760, 420, 390];

for (const engine of ENGINES) {
  for (const lang of LANGS) {
    for (const [sign, { settings, rate }] of Object.entries(CURRENCIES)) {
      test(`${engine} ${lang} ${sign}: a large saving stays inside its cards, entered from another page, on each period and size`, async (t) => {
        const want = (p) => say(sign, SAVED[p] * rate, lang);
        const { page, errors } = await open(t, engine, { lang, width: WIDTHS[0], settings, name: sign === "$" ? "" : "-cny" });
        for (const w of WIDTHS) {
          await page.evaluate(() => window.show("agents"));
          await page.setViewportSize({ width: w, height: 900 });
          // the window at this size for a while, as the reporter's was
          await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(r, 100)))));
          // the first frames after the page is entered
          const first = await frames(page, `window.show("groups")`);
          assert(first.length, `${w}: the page's card drawn (${errors.join("; ")})`);
          for (const [i, m] of first.entries()) assert.deepEqual(wrong(m), [], `${w}, frame ${i + 1} after entering`);
          assert.deepEqual(wrong(await settled(page, want("30d")), want("30d")), [], `${w}: entered`);
          // 7 days and back to 30 (the reporter's way), and all time
          for (const p of ["7d", "30d", "all", "30d"]) {
            await per(page, p);
            assert.deepEqual(wrong(await settled(page, want(p)), want(p)), [], `${w}: ${p}`);
          }
          await page.shot(w);
        }
        // resized while it is shown, wide to narrow and back
        for (const w of [...WIDTHS].reverse()) {
          await page.setViewportSize({ width: w, height: 900 });
          await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
          assert.deepEqual(wrong(await settled(page, want("30d")), want("30d")), [], `${w}: resized to it`);
        }
        assert.deepEqual(errors, []);
      });
    }
  }
  // with motion on the figures roll; a roll down from a longer figure stays
  // inside the card on every frame, and the sum it settles on is whole
  test(`${engine}: rolling figures stay inside the card`, async (t) => {
    const w = 420;
    const { page, errors } = await open(t, engine, { lang: "en", width: w, settings: {}, motion: "no-preference", name: "-roll" });
    const into = await frames(page, `window.show("groups")`, 40);
    for (const [i, m] of into.entries()) assert.deepEqual(wrong(m), [], `frame ${i + 1} after entering`);
    await per(page, "all");
    await settled(page, say("$", SAVED.all));
    const down = await frames(page, `document.querySelector('#view-groups .sv-pers .opt[data-period="7d"]').click()`, 40);
    for (const [i, m] of down.entries()) assert.deepEqual(wrong(m), [], `frame ${i + 1} of all time to 7 days`);
    assert.deepEqual(wrong(await settled(page, say("$", SAVED["7d"])), say("$", SAVED["7d"])), []);
    assert.deepEqual(errors, []);
  });
}

// the one-line rows that say the sum (the card folded, the sidebar's card
// folded, the tray panel's line) keep it inside them too, with the
// largest figure there is
const inRow = (row) => row.evaluate((r) => {
  const v = r.querySelector(".sv-v"), g = document.createRange();
  g.selectNodeContents(v);
  const t = g.getBoundingClientRect(), b = r.getBoundingClientRect();
  return { says: v.textContent, over: Math.max(0, Math.round(Math.max(t.right - b.right, b.left - t.left, v.scrollWidth - v.clientWidth))) };
});
for (const engine of ENGINES) for (const lang of LANGS) {
  for (const width of [1580, 390]) {
    test(`${engine} ${lang} ${width}: the folded cards' rows keep the largest sum inside them`, async (t) => {
      const { page, errors } = await open(t, engine, { lang, width, settings: { currency: "cny" }, name: "-folded", store: { "magpie.savedFolded": "1", "magpie.savedSideFolded": "1", "magpie.savedPeriod": "all" } });
      await page.evaluate(() => window.show("groups"));
      const want = say("¥", SAVED.all * RATE, lang);
      const top = page.locator("#view-groups .sv-hero .sv-top");
      await page.waitForFunction((want) => document.querySelector("#view-groups .sv-hero .sv-top .sv-v")?.textContent === want, want, { timeout: boot });
      assert.deepEqual(await inRow(top), { says: want, over: 0 }, "the folded card");
      if (width > 900) assert.deepEqual(await inRow(page.locator("#side .side-foot .sv-side .sv-head")), { says: want, over: 0 }, "the folded sidebar card");
      assert.deepEqual(errors, []);
    });
  }
  test(`${engine} ${lang}: the tray panel's line keeps the largest sum inside it`, async (t) => {
    const { page, errors } = await open(t, engine, { lang, width: 380, settings: { currency: "cny" }, name: "-panel", at: "/?mode=panel", store: { "magpie.savedPeriod": "all" } });
    const want = say("¥", SAVED.all * RATE, lang);
    const strip = page.locator("#view-agents > .sv-stripbox > .sv-strip");
    await page.waitForFunction((want) => document.querySelector("#view-agents .sv-strip .sv-v")?.textContent === want, want, { timeout: boot });
    assert.deepEqual(await inRow(strip), { says: want, over: 0 });
    assert.deepEqual(errors, []);
  });
}
