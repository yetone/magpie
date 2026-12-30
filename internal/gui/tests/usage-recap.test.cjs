// Run with Node's test runner and Playwright on the module path; see README.md.
// The year in review (0x0717_ on X asked for a 2026 recap): Usage ›
// Overview has a chart button next to "{year} in review". It opens
// a sheet of the year's calls, tokens and cost, the days used and the
// busiest one, where its calls begin and end, and the models, agents and
// providers with the most tokens. The year before is a switch away; a year
// none of whose calls has a price shows no cost tile; Escape closes it; a
// year with no call says so. The lists are the ones ranked as the page
// counts tokens, the cache's in or out (#10722), and the tokens tile says
// the cache's beside them either way (Sheldon43725597 on X). Nothing leaves the page's own address. In
// every language, Chromium and WebKit, wide and narrow; no backend, the
// API is faked. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const d = new Date();
// the year the button names: this one, the one just ended in January
const Y = d.getMonth() === 0 ? d.getFullYear() - 1 : d.getFullYear();
const tot = (calls, input, output, cost, unpriced = 0) => ({ calls, errors: 0, input, output, cache_write: 0, cache_read: 0, cost, unpriced });
const share = (id, name, icon, calls, input, cost) => ({ id, name, icon, ...tot(calls, input, input / 10, cost) });
// a row of the lists ranked with the cache's tokens counted
const cached = (id, read) => ({ ...share(id, id, "generic", 5, 1e6, 1), cache_read: read });

// a year whose cache is most of its tokens
function cachedYear(year) {
  const g = (id) => ({ ...share(id, id, "generic", 5, 0, 1), input: 4e8, output: 1e8, cache_read: 1.5e9, cache_write: 0 });
  const lists = { models: [g("m")], agents: [g("a")], providers: [g("p")] };
  return { ...recap(year), ...tot(12345, 523e6, 132e6, 1234.5), cache_read: 4e9, cache_write: 3e7, ...lists, with_cache: lists };
}

function recap(year, empty) {
  if (empty) return { year, from: "", to: `${year}-12-19`, years: [year], ...tot(0, 0, 0, 0), days: 0, models: [], agents: [], providers: [], with_cache: { models: [], agents: [], providers: [] } };
  if (year === Y - 1) {
    return {
      year, from: `${year}-12-29`, to: `${year}-12-31`, years: [Y, Y - 1], ...tot(3, 3000, 300, 0, 3), days: 2,
      busiest: { date: `${year}-12-29`, calls: 2, tokens: 2200, cost: 0, unpriced: 2 },
      models: [share("local-q", "local-q", "generic", 3, 3000, 0)], agents: [share("claude", "Claude Code", "claude", 3, 3000, 0)], providers: [share("ollama", "Ollama", "generic", 3, 3000, 0)],
    };
  }
  return {
    year, from: `${year}-03-03`, to: `${year}-12-19`, years: [Y, Y - 1], ...tot(12345, 98765432, 4321000, 1234.5), days: 87,
    busiest: { date: `${year}-07-10`, calls: 901, tokens: 1e7, cost: 90 },
    models: [share("gpt-5.5", "GPT-5.5", "openai", 8000, 7e7, 900), share("deepseek-v4", "DeepSeek V4 with a long name to shorten", "deepseek", 4345, 2.8e7, 334.5)],
    agents: [share("codex", "Codex", "codex", 8000, 7e7, 900), share("claude", "Claude Code", "claude", 4345, 2.8e7, 334.5)],
    providers: [share("openai", "OpenAI", "openai", 8000, 7e7, 900), share("deepseek", "DeepSeek", "deepseek", 4345, 2.8e7, 334.5)],
    with_cache: {
      models: [cached("cached-m", 3e8), cached("gpt-5.5", 1e8)],
      agents: [cached("cached-a", 3e8)],
      providers: [cached("cached-p", 3e8)],
    },
  };
}

function server(lang, width, { asked, hosts, empty, cache }) {
  return async (route) => {
    const url = new URL(route.request().url());
    hosts.add(url.host);
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${width < 600 ? "dark" : "light"}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang } });
    if (url.pathname === "/api/usage/recap") { asked.push(url.searchParams); const y = Number(url.searchParams.get("year")); return json(cache ? cachedYear(y) : recap(y, empty)); }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ ...tot(13, 4e6, 1e5, 4), reasoning: 0, bucket: "hour", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

const L = {
  en: { tokens: "tokens", withCache: "tokens with cache", parts: (a, b, c) => `${a} in · ${b} out · ${c} cache`, title: (y) => `${y} in review`, days: "days used", busiest: "Busiest: ", none: (y) => `No calls in ${y}` },
  zh: { tokens: "token", withCache: "token（含缓存）", parts: (a, b, c) => `输入 ${a} · 输出 ${b} · 缓存 ${c}`, title: (y) => `${y} 年度回顾`, days: "使用天数", busiest: "调用最多：", none: (y) => `${y} 年没有调用` },
  "zh-TW": { tokens: "token", withCache: "token（含快取）", parts: (a, b, c) => `輸入 ${a} · 輸出 ${b} · 快取 ${c}`, title: (y) => `${y} 年度回顧`, days: "使用天數", busiest: "呼叫最多：", none: (y) => `${y} 年沒有呼叫` },
  ja: { tokens: "トークン", withCache: "トークン（キャッシュ込み）", parts: (a, b, c) => `入力 ${a} · 出力 ${b} · キャッシュ ${c}`, title: (y) => `${y}年の振り返り`, days: "利用日数", busiest: "最多の日：", none: (y) => `${y}年の呼び出しはありません` },
  de: { tokens: "Token", withCache: "Token mit Cache", parts: (a, b, c) => `${a} Eingabe · ${b} Ausgabe · ${c} Cache`, title: (y) => `${y} im Rückblick`, days: "Tage genutzt", busiest: "Meiste Aufrufe: ", none: (y) => `Keine Aufrufe in ${y}` },
  ko: { tokens: "토큰", withCache: "캐시 포함 토큰", parts: (a, b, c) => `입력 ${a} · 출력 ${b} · 캐시 ${c}`, title: (y) => `${y}년 돌아보기`, days: "사용한 날", busiest: "가장 많은 날: ", none: (y) => `${y}년에는 호출이 없습니다` },
};
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(L);
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1180, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Overview opens the year in review", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const shots = process.env.ARTIFACT_DIR;
    if (shots) await fs.mkdir(shots, { recursive: true });

    const open = async (lang, width, opts = {}) => {
      const errors = [], asked = [], hosts = new Set();
      // wide with the sheet's full entrance, which grows it out of the
      // button, narrow with reduced motion's fade alone
      const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: width < 600 ? "reduce" : "no-preference" });
      t.after(() => context.close());
      if (opts.withCache) await context.addInitScript(() => localStorage.setItem("magpie.usageWithCache", "1"));
      const p = await context.newPage();
      p.setDefaultTimeout(5000);
      p.setDefaultNavigationTimeout(60000);
      p.on("pageerror", (e) => errors.push(e.message));
      await p.route("**/*", server(lang, width, { asked, hosts, ...opts }));
      await p.goto("http://magpie.test/");
      await p.locator('[data-view="usage"]').first().click();
      await p.locator("#usagePane:not([hidden]) #stats .kpi:not(.loading-kpi)").first().waitFor();
      return { p, errors, asked, hosts };
    };
    const text = (loc) => loc.evaluate((e) => e.textContent.replace(/\s+/g, " ").trim());
    const sheet = (p) => p.locator("#modal:not(.out) .us-recap");
    // the sheet at rest: its fade in (kept under reduced motion) done
    const settled = (p) => p.waitForFunction(() => document.querySelector("#modal").getAnimations({ subtree: true }).every((a) => a.playState === "finished"));
    // the sheet inside the window, nothing in it spilling sideways or a
    // figure cut short
    const fits = (p) => sheet(p).evaluate((ed) => {
      const bad = [];
      const r = ed.getBoundingClientRect();
      if (r.left < -1 || r.right > innerWidth + 1) bad.push(`sheet ${r.left}..${r.right} of ${innerWidth}`);
      if (document.documentElement.scrollWidth > innerWidth + 1) bad.push("page scrolls sideways");
      for (const e of ed.querySelectorAll(".ebody, .stats, .list, .kpi b")) if (e.scrollWidth > e.clientWidth + 1) bad.push(`${e.className || e.tagName} spills: ${e.textContent.slice(0, 30)}`);
      return bad;
    });
    // the tiles' rows: how many tops they sit at
    const tileRows = (p) => sheet(p).locator(".stats .kpi").evaluateAll((ks) => new Set(ks.map((k) => Math.round(k.getBoundingClientRect().top))).size);
    const dateIn = (p, s) => p.evaluate((s) => { const [y, m, d] = s.split("-").map(Number); return new Date(y, m - 1, d).toLocaleDateString(intlLang(), { month: "short", day: "numeric" }); }, s);

    for (const lang of LANGS) {
      const w = L[lang];
      for (const width of WIDTHS) {
        await t.test(`${lang} at ${width}`, async () => {
          const { p, errors, asked, hosts } = await open(lang, width);
          const btn = p.locator("#usageRecap");
          await btn.waitFor();
          const play = p.locator("#usageStory");
          assert.equal(await text(play.locator("b")), w.title(Y));
          const [playLabel, chartLabel] = await p.evaluate(() => [t("Play recap"), t("View yearly totals")]);
          assert.equal(await play.getAttribute("aria-label"), w.title(Y) + " · " + playLabel);
          assert.equal(await btn.getAttribute("aria-label"), w.title(Y) + " · " + chartLabel);
          assert.equal(await btn.getAttribute("title"), await btn.getAttribute("aria-label"));
          assert(await btn.evaluate((b) => { const r = b.getBoundingClientRect(); return r.right <= innerWidth + 1 && b.scrollWidth <= b.clientWidth + 1; }), "the button is whole, inside the window");
          await btn.click();
          await sheet(p).waitFor();
          await settled(p);
          assert.equal(asked.at(-1).get("year"), String(Y));
          assert.equal(await text(sheet(p).locator(".ehead b")), w.title(Y));
          assert.deepEqual(await sheet(p).locator(".segs .opt").allTextContents(), [String(Y), String(Y - 1)]);
          assert.equal(await text(sheet(p).locator(".segs .opt.on")), String(Y));
          assert.equal(await text(sheet(p).locator(".rc-span")), (await dateIn(p, `${Y}-03-03`)) + " – " + (await dateIn(p, `${Y}-12-19`)), "where the year's calls begin and end");
          const kpis = sheet(p).locator(".stats .kpi");
          assert.equal(await kpis.count(), 4, "calls, tokens, cost, days");
          assert.equal(await text(kpis.nth(0).locator("b")), "12345");
          const days = kpis.nth(3);
          assert.equal(await text(days.locator("b")), "87");
          assert.equal(await text(days.locator("span")), w.days);
          assert.equal(await text(days.locator("small")), w.busiest + (await dateIn(p, `${Y}-07-10`)));
          assert.notEqual(await text(kpis.nth(2).locator("b")), "", "a cost");
          if (shots) await p.screenshot({ path: path.join(shots, `recap-${engine}-${lang}-${width}.png`) });
          assert.equal(await sheet(p).locator(".list").count(), 3, "models, agents, providers");
          assert.deepEqual(await sheet(p).locator(".list .row .who .name").allTextContents(), ["GPT-5.5", "DeepSeek V4 with a long name to shorten", "Codex", "Claude Code", "OpenAI", "DeepSeek"]);
          assert.equal(await tileRows(p), width < 600 ? 2 : 1, "four tiles across, two by two when narrow");
          if (width >= 600) {
            // measured while the sheet grew, every row was stacked under its
            // name: a third of the room read for each column
            const lined = await p.waitForFunction(() => !document.querySelector("#modal .us-recap .list.us-stack"), null, { timeout: 3000 }).then(() => true, () => false);
            assert(lined, "the bars stand beside the names when the sheet is wide");
          }
          assert.deepEqual(await fits(p), []);

          // the year before: no priced call, so no cost tile
          await sheet(p).locator(".segs .opt", { hasText: String(Y - 1) }).click();
          await p.locator("#modal:not(.out) .us-recap .segs .opt.on", { hasText: String(Y - 1) }).waitFor();
          assert.equal(asked.at(-1).get("year"), String(Y - 1));
          assert.equal(await text(sheet(p).locator(".ehead b")), w.title(Y - 1));
          assert.equal(await sheet(p).locator(".stats .kpi").count(), 3, "calls, tokens, days: no $0");
          assert.deepEqual(await fits(p), []);

          await p.keyboard.press("Escape");
          await p.waitForFunction(() => { const m = document.querySelector("#modal"); return m.hidden || m.classList.contains("out"); });
          assert.deepEqual([...hosts], ["magpie.test"], "nothing asked of anywhere else");
          assert.deepEqual(errors, []);
        });
      }
    }

    await t.test("the lists are ranked as the page counts tokens", async () => {
      const { p, errors, asked } = await open("en", 1180);
      const names = () => sheet(p).locator(".list .row .who .name").allTextContents();
      const plain = ["GPT-5.5", "DeepSeek V4 with a long name to shorten", "Codex", "Claude Code", "OpenAI", "DeepSeek"];
      const withCache = ["cached-m", "gpt-5.5", "cached-a", "cached-p"];
      // the tokens tile's pick, as the reader sets it
      const count = async (name) => {
        await p.locator("#stats .kpi-pick").click();
        await p.locator(".proto-menu .pm-item", { hasText: name }).click();
      };
      const look = async () => {
        await p.locator("#usageRecap").click();
        await sheet(p).waitFor();
        await settled(p);
        const got = [await names(), await text(sheet(p).locator(".list .row .num b").first())];
        await p.keyboard.press("Escape");
        await p.waitForFunction(() => document.querySelector("#modal").hidden);
        return got;
      };
      assert.deepEqual(await look(), [plain, "77M"]);
      await count("With cache");
      assert.deepEqual(await look(), [withCache, "301M"]);
      await count("Without cache");
      assert.deepEqual(await look(), [plain, "77M"]);
      // picked while the year is still being read: the sheet draws as the
      // page counts by then
      let free;
      const held = new Promise((done) => { free = done; });
      await p.route("**/api/usage/recap?*", async (route) => { await held; await route.fallback(); });
      const n = asked.length;
      await p.locator("#usageRecap").click();
      await count("With cache");
      free();
      await sheet(p).waitFor();
      await settled(p);
      assert.deepEqual(await names(), withCache);
      assert.equal(asked.length, n + 1, "the year is read once");
      assert.deepEqual(errors, []);
    });

    for (const lang of LANGS) {
      const w = L[lang];
      for (const width of WIDTHS) {
        await t.test(`the tokens tile says the cache's, ${lang} at ${width}`, async () => {
          for (const withCache of [false, true]) {
            const { p, errors } = await open(lang, width, { cache: true, withCache });
            await p.locator("#usageRecap").click();
            await sheet(p).waitFor();
            await settled(p);
            const n = (x) => p.evaluate((x) => fmtN(x).replace(/\s+/g, " ").trim(), x);
            const tile = sheet(p).locator(".stats .kpi").nth(1);
            assert.equal(await text(tile.locator(":scope > span")), withCache ? w.withCache : w.tokens, "the label says whether the total counts the cache");
            assert.equal(await text(tile.locator("b")), await n(withCache ? 4685e6 : 655e6));
            assert.equal(await text(tile.locator("small")), w.parts(await n(523e6), await n(132e6), await n(403e7)));
            // a row's bar is its part of the same total: 500M of 655M, 2B
            // of 4.685B
            assert.deepEqual(await sheet(p).locator(".list .share i").evaluateAll((is) => is.map((i) => i.style.width)), Array(3).fill(withCache ? "42.7%" : "76.3%"));
            assert.deepEqual(await fits(p), []);
            assert.deepEqual(await tile.locator("small > span").evaluateAll((ss) => ss.filter((s) => s.scrollWidth > s.clientWidth + 1).map((s) => s.textContent)), [], "no count is cut short");
            if (shots) await p.screenshot({ path: path.join(shots, `recap-cache-${engine}-${lang}-${width}-${withCache ? "with" : "without"}.png`) });
            assert.deepEqual(errors, []);
            await p.context().close();
          }
        });
      }
    }

    await t.test("a sheet closed while a year is read stays closed", async () => {
      const { p, errors } = await open("en", 1180);
      await p.locator("#usageRecap").click();
      await sheet(p).waitFor();
      await settled(p);
      // the year before, picked and held until free() is called
      const pickHeld = async () => {
        let free;
        const held = new Promise((done) => { free = done; });
        await p.route("**/api/usage/recap?year=" + (Y - 1) + "*", async (route) => { await held; await route.fallback(); }, { times: 1 });
        const read = p.waitForResponse((r) => r.url().includes("recap?year=" + (Y - 1)));
        await sheet(p).locator(".segs .opt", { hasText: String(Y - 1) }).click();
        await p.keyboard.press("Escape");
        await p.waitForFunction(() => document.querySelector("#modal").hidden);
        // the answer read, and time for a sheet to be drawn of it
        return async () => { free(); await (await read).finished(); await p.waitForTimeout(200); };
      };
      let answer = await pickHeld();
      await answer();
      assert(await p.locator("#modal").evaluate((m) => m.hidden), "the closed sheet stays closed");
      // opened again while that read is out, it keeps the year it opens on
      await p.locator("#usageRecap").click();
      await sheet(p).waitFor();
      await settled(p);
      answer = await pickHeld();
      await p.locator("#usageRecap").click();
      await sheet(p).waitFor();
      await answer();
      assert.equal(await text(sheet(p).locator(".segs .opt.on")), String(Y), "the year picked in the closed sheet doesn't replace this one");
      assert.deepEqual(errors, []);
    });

    await t.test("a year with no call says so", async () => {
      for (const lang of LANGS) {
        const { p, errors } = await open(lang, 420, { empty: true });
        await p.locator("#usageRecap").click();
        await sheet(p).waitFor();
        await settled(p);
        assert.equal(await text(sheet(p).locator(".stats.empty")), L[lang].none(Y));
        assert.equal(await sheet(p).locator(".segs").count(), 0, "one year, no switch");
        assert.equal(await sheet(p).locator(".kpi, .list").count(), 0);
        if (shots) await p.screenshot({ path: path.join(shots, `recap-empty-${engine}-${lang}.png`) });
        await sheet(p).locator(".bar button.primary").click();
        await p.waitForFunction(() => { const m = document.querySelector("#modal"); return m.hidden || m.classList.contains("out"); });
        assert.deepEqual(errors, []);
      }
    });
  });
}
