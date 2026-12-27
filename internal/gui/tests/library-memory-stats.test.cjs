// Run with Node's test runner and Playwright on the module path; see README.md.
// Library › Memory's numbers (the owner, 11-25: 创建率、召回率、更新率、清洗率
// and their trend): four tiles over the last 7 days, each named in the
// reader's language with what it counts said on hover, a value and its
// days as small columns, read from /api/memory/stats. A tile picked opens
// its chart: a column a day, none for a day with nothing to count (before
// counting began, or no searches that day); what was made counts every
// day, a day no memory file names as 0. The day's exact numbers on hover. The chart is columns or a line (the owner, 11-25:
// 折线图跟柱状图切换), the choice kept across a reload. 30 days reads the
// counts again. Every language, wide
// and narrow, Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { boxes, cutOff, overflows } = require("./one-step.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/mem";
const library = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "codex", name: "Codex", icon: "", instructions: `${HOME}/.codex/AGENTS.md` }],
  instructions: { shared: "", sets: [{ id: "default", name: "", on: true, text: "" }], agents: [] },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
};
const memories = {
  memories: [{ id: "a1", text: "Use pnpm, never npm, in this repo", kind: "rule", scope: "global", origin: "user", status: "active", created: "2026-11-01T10:00:00Z", updated: "2026-11-02T10:00:00Z" }],
  projects: {}, digest: true, agents: [],
};

// the last n local days, oldest first, as memory.Stats names them
const dayNames = (n) => Array.from({ length: n }, (_, i) => {
  const d = new Date();
  d.setDate(d.getDate() - (n - 1 - i));
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
});
// 7 days: counted from the third; the first dated by the memories' files
function week() {
  const n = dayNames(7);
  return {
    since: n[2], active: 20, candidates: 2, used: 6,
    days: [
      { day: n[0], recorded: false, backfilled: true, created: { user: 1 } },
      { day: n[1], recorded: false },
      { day: n[2], recorded: true, created: { agent: 2 }, updated: 1, searches: 4, found: 3, recalled: 5 },
      { day: n[3], recorded: true },
      { day: n[4], recorded: true, created: { inferred: 3 }, updated: 2, cleaned: { tidy: 2, you: 1 }, searches: 2, found: 1, recalled: 1 },
      { day: n[5], recorded: true, searches: 2, found: 2, recalled: 3 },
      { day: n[6], recorded: true, created: { user: 1 }, cleaned: { expiry: 1 } },
    ],
  };
}
function month() {
  const n = dayNames(30);
  return {
    since: n[25], active: 20, candidates: 2, used: 9,
    days: n.map((day, i) => (i >= 25 ? { day, recorded: true, created: { agent: 1 }, searches: 2, found: 1, recalled: 1 } : i % 6 ? { day, recorded: false } : { day, recorded: false, backfilled: true, created: { user: 2 } })),
  };
}

// mirror960896 on X, the week as reported: 239 made, 25 of 60 searches
// found something, 93 updates and 219 cleaned, 2 memories in use, counted
// from the third day. The first day counted searched 6 times and found
// nothing, as memory.Stats writes it (Day's omitempty sends no found and
// no recalled). Over the memories in use, updates read 4,650% and
// cleanups 10,950%.
function reported() {
  const n = dayNames(7);
  return {
    since: n[2], active: 2, candidates: 0, used: 2,
    days: [
      { day: n[0], recorded: false, backfilled: true, created: { user: 30 } },
      { day: n[1], recorded: false, backfilled: true, created: { user: 29 } },
      { day: n[2], created: { agent: 60 }, updated: 20, cleaned: { you: 100 }, searches: 6, recorded: true },
      { day: n[3], created: { agent: 40 }, updated: 30, cleaned: { tidy: 60 }, searches: 20, found: 10, recalled: 14, recorded: true },
      { day: n[4], created: { inferred: 40 }, updated: 25, cleaned: { agent: 30 }, searches: 18, found: 9, recalled: 12, recorded: true },
      { day: n[5], created: { agent: 40 }, updated: 18, cleaned: { expiry: 29 }, searches: 16, found: 6, recalled: 8, recorded: true },
      { day: n[6], recorded: true },
    ],
  };
}
// a number as the reader's language writes it, and each one's unit for updates a day
const dec = (lang, s) => (lang === "de" ? s.replace(".", ",") : s);
const perDay = { en: "updates/day", zh: "次/天", "zh-TW": "次/天", ja: "回/日", de: "/Tag" };

function server(lang, asked, theme = "light", stats = null) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: library });
    if (url.pathname === "/api/memory/stats") {
      const days = url.searchParams.get("days");
      asked.push(days);
      return route.fulfill({ json: stats ? stats() : days === "30" ? month() : week() });
    }
    if (url.pathname === "/api/memory/semantic" || url.pathname === "/api/memory/distill") return route.fulfill({ json: null });
    if (url.pathname === "/api/memory") return route.fulfill({ json: memories });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const view = "#view-library";
const words = {
  en: { bar: "Bar chart", line: "Line chart", names: ["Creation rate", "Recall rate", "Update rate", "Cleanup rate"], recallAbout: /share that returned at least one memory/, subs: [/7 new/, /6 of 8 searches/, /3 updated/, /4 cleaned up/], searches: /Agent searches/, since: /Counted from/ },
  zh: { bar: "柱状图", line: "折线图", names: ["创建率", "召回率", "更新率", "清洗率"], recallAbout: /至少找到一条记忆的比例/, subs: [/7/, /8 次搜索中找到 6 次/, /更新 3 次/, /清洗 4 条/], searches: /Agent 搜索/, since: /开始统计/ },
  "zh-TW": { bar: "長條圖", line: "折線圖", names: ["建立率", "召回率", "更新率", "清理率"], recallAbout: /至少找到一則記憶的比例/, subs: [/7/, /8 次搜尋中找到 6 次/, /更新 3 次/, /清理 4 則/], searches: /Agent 搜尋/, since: /開始統計/ },
  ja: { bar: "棒グラフ", line: "折れ線グラフ", names: ["作成率", "リコール率", "更新率", "整理率"], recallAbout: /1件以上見つかった割合/, subs: [/7/, /8 回の検索中 6 回ヒット/, /3 回更新/, /4 件整理/], searches: /エージェントの検索/, since: /から集計/ },
  de: { bar: "Balkendiagramm", line: "Liniendiagramm", names: ["Neuzugänge", "Trefferquote", "Aktualisierungsrate", "Aufräumrate"], recallAbout: /mindestens eine Erinnerung gefunden/, subs: [/7 neue/, /6 von 8 Suchen/, /3 aktualisiert/, /4 aufgeräumt/], searches: /Suchen von Agenten/, since: /Gezählt seit/ },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Memory tab shows how memory is made, recalled, updated and cleaned, and its trend", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const w = words[lang];
        // what was made and what was updated are averages a day (updates
        // over the 5 days counted); recall a share of the searches; cleanup
        // a share of the memories in use or to review in these days (4 of
        // 20 in use, 2 to review and the 4 that left)
        const values = ["1" + { en: "new/day", zh: "条/天", "zh-TW": "則/天", ja: "件/日", de: "/Tag" }[lang], "75%", dec(lang, "0.6") + perDay[lang], dec(lang, "15.4") + "%"];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "memory"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const mine = [];
        page.on("pageerror", (e) => { errors.push(e.message); mine.push(e.message); });
        const asked = [];
        await page.route("**/*", server(lang, asked));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const card = page.locator(`${view} .lib-memstats:not(.wait)`);
        await card.waitFor();
        assert.deepEqual(asked, ["7"]);

        // four tiles, in order, named in the reader's language, above the switches
        const tiles = card.locator(".ms-tile");
        assert.equal(await tiles.count(), 4);
        const [[box], [switches]] = await boxes(page, `${view} .lib-memstats`, `${view} .lib-memcard`);
        assert.ok(box.y + box.height <= switches.y, "the numbers aren't above the switches");
        for (let i = 0; i < 4; i++) {
          const tile = tiles.nth(i);
          assert.equal((await tile.locator(".ms-name").textContent()).trim(), w.names[i]);
          assert.equal((await tile.locator(".ms-value").textContent()).replace(/\s/g, ""), values[i]);
          assert.match(await tile.locator(".ms-sub").textContent(), w.subs[i]);
          // a column a day
          assert.equal(await tile.locator(".ms-spark > span").count(), 7);
        }
        assert.deepEqual(await cutOff(page, `${view} .lib-memstats`, `${view} .lib-memstats .ms-tile`), [], "a tile is cut off");
        const text = [".ms-name", ".ms-value", ".ms-sub"].map((c) => `${view} .lib-memstats .ms-tile ${c}`).join(", ");
        assert.deepEqual(await overflows(page, text), [], "a tile's text overflows");
        assert.match(await tiles.nth(1).getAttribute("title"), w.recallAbout);
        // what was made counts every day, a day no file names as 0; what
        // was updated has nothing before counting began
        assert.equal(await tiles.nth(0).locator(".ms-spark > span:not(:has(i))").count(), 0);
        assert.equal(await tiles.nth(2).locator(".ms-spark > span:not(:has(i))").count(), 2);
        // wide, a row of four; narrow, two rows of two
        const [placed] = await boxes(page, `${view} .lib-memstats .ms-tile`);
        assert.equal(new Set(placed.map((r) => Math.round(r.y))).size, width > 560 ? 1 : 2);
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "the page scrolls sideways");

        // nothing is charted until a tile is picked, and there's no chart style to pick
        assert.equal(await card.locator(".ms-chart").count(), 0);
        assert.equal(await card.locator(".ms-style").count(), 0);
        await tiles.nth(1).click();
        const chart = page.locator(`${view} .lib-memstats .ms-chart[data-metric="recall"]`);
        await chart.waitFor();
        assert.equal(await page.locator(`${view} .lib-memstats .ms-tile.on`).getAttribute("data-metric"), "recall");
        const cols = chart.locator(".ms-col");
        assert.equal(await cols.count(), 7);
        // a column for each day with searches; none before counting, none on a day without searches
        assert.deepEqual(await cols.evaluateAll((cs) => cs.map((c) => !!c.querySelector("i"))), [false, false, true, false, true, true, false]);
        assert.match(await chart.locator(".ms-note").textContent(), w.since);
        // the day's exact numbers on hover, read out over the plot, never on a bar
        const read = chart.locator(".ms-read");
        assert.match(await read.textContent(), w.recallAbout);
        const recall = `${view} .lib-memstats .ms-chart[data-metric="recall"]`;
        const c4 = (await boxes(page, `${recall} .ms-col`))[0][4];
        await page.mouse.move(c4.cx, c4.y + c4.height - 4);
        await chart.locator(".ms-read.on").waitFor();
        assert.match(await read.textContent(), /50\s?%/);
        assert.match(await read.textContent(), w.searches);
        const [[rb], [pb]] = await boxes(page, `${recall} .ms-read`, `${recall} .ms-plot`);
        assert.ok(rb.y + rb.height <= pb.y + 1, "the day's numbers are on the plot");
        assert.deepEqual(await cutOff(page, recall, `${recall} .ms-read`), [], "the day's numbers are cut off");
        await page.mouse.move(1, 1);
        await chart.locator(".ms-read:not(.on)").waitFor();
        assert.match(await read.textContent(), w.recallAbout);

        // as a line: beside the period, two icons named in the reader's language
        const style = (id) => page.locator(`${view} .lib-memstats .ms-head .ms-style .opt[data-seg="${id}"]`);
        assert.equal(await style("bars").getAttribute("aria-label"), w.bar);
        assert.equal(await style("line").getAttribute("title"), w.line);
        assert.equal(await style("bars").getAttribute("aria-pressed"), "true");
        const [[sb], [pr]] = await boxes(page, `${view} .lib-memstats .ms-head .ms-style .opt[data-seg="line"]`, `${view} .lib-memstats .ms-range`);
        assert.ok(Math.abs(sb.cy - pr.cy) < 2 && sb.x < pr.x, "the chart style isn't beside the period");
        await style("line").click();
        const lined = page.locator(`${view} .lib-memstats .ms-chart[data-metric="recall"] .ms-plot.line`);
        await lined.waitFor();
        // a line through the counted run, a dot for the day alone, no columns
        assert.equal(await lined.locator(".ms-col i").count(), 0);
        assert.equal(await lined.locator(".ms-stroke").count(), 1);
        assert.equal(await lined.locator(".ms-pt").count(), 1);
        assert.equal(await lined.locator(".ms-dot").count(), 0);
        // hovered, the day's dot sits on its value and its numbers above the plot
        const l4 = (await boxes(page, `${recall} .ms-plot.line .ms-col`))[0][4];
        await page.mouse.move(l4.cx, l4.y + 8);
        const lread = page.locator(`${view} .lib-memstats .ms-chart .ms-read.on`);
        await lread.waitFor();
        assert.match(await lread.textContent(), /50\s?%/);
        assert.match(await lread.textContent(), w.searches);
        const [[dot], [marks], [said], [plot]] = await boxes(page, `${recall} .ms-dot`, `${recall} .ms-marks`, `${recall} .ms-read.on`, `${recall} .ms-plot.line`);
        assert.ok(Math.abs(dot.cx - l4.cx) < 2, "the dot isn't on its day");
        assert.ok(Math.abs(dot.cy - marks.cy) < 2, "the dot isn't at 50%");
        assert.ok(said.y + said.height <= plot.y + 1, "the day's numbers are on the plot");
        await page.mouse.move(1, 1);
        await lined.locator(".ms-dot").waitFor({ state: "detached" });

        // kept across a reload
        await page.reload();
        await page.locator('button[data-view="library"]').click();
        await page.locator(`${view} .lib-memstats:not(.wait) .ms-tile >> nth=1`).click();
        await lined.waitFor();
        assert.equal(await style("line").getAttribute("aria-pressed"), "true");
        // and back to columns
        await style("bars").click();
        await page.locator(`${view} .lib-memstats .ms-chart[data-metric="recall"] .ms-plot:not(.line)`).waitFor();
        assert.deepEqual(await page.locator(`${view} .lib-memstats .ms-chart .ms-col`).evaluateAll((cs) => cs.map((c) => !!c.querySelector("i"))), [false, false, true, false, true, true, false]);

        // 30 days reads the counts again; the chart stays on its metric
        await card.locator('.ms-range .opt[data-seg="30"]').click();
        await page.locator(`${view} .lib-memstats .ms-chart[data-metric="recall"] .ms-col >> nth=29`).waitFor();
        assert.deepEqual(asked, ["7", "7", "30"]);
        assert.equal(await page.locator(`${view} .lib-memstats .ms-tile >> nth=0`).locator(".ms-spark > span").count(), 30);
        // what was made: the days before counting, dated by the files, drawn like the rest
        await page.locator(`${view} .lib-memstats .ms-tile >> nth=0`).click();
        const made = page.locator(`${view} .lib-memstats .ms-chart[data-metric="created"]`);
        await made.waitFor();
        assert.equal(await made.locator(".ms-col.back i").count(), 5);
        // as a line: a count's 0 is a value, so one line through all 30
        // days, a day no file made on the baseline, never a dot alone
        await style("line").click();
        await made.locator(".ms-plot.line").waitFor();
        assert.equal(await made.locator(".ms-stroke").count(), 1);
        assert.equal(await made.locator(".ms-pt").count(), 0);
        const created = `${view} .lib-memstats .ms-chart[data-metric="created"]`;
        const z1 = (await boxes(page, `${created} .ms-col`))[0][1];
        await page.mouse.move(z1.cx, z1.y + 8);
        await made.locator(".ms-dot").waitFor();
        const [[zdot], [zmarks]] = await boxes(page, `${created} .ms-dot`, `${created} .ms-marks`);
        assert.ok(Math.abs(zdot.cy - (zmarks.y + zmarks.height)) < 2, "a day with nothing made isn't on the baseline");
        assert.match(await made.locator(".ms-read.on strong").textContent(), /^0$/);
        await page.mouse.move(1, 1);
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "the chart scrolls the page sideways");
        // picked again, it folds away
        await page.locator(`${view} .lib-memstats .ms-tile >> nth=0`).click();
        await page.locator(`${view} .lib-memstats .ms-chart`).waitFor({ state: "detached" });
        assert.deepEqual(mine, []);
        await ctx.close();
      });
    }
  });
}

// WCAG's contrast of two computed rgb() colours, the second under the first
const contrast = (fg, bg) => {
  const rgb = (c) => c.match(/[\d.]+/g).map(Number);
  const lum = ([r, g, b]) => [r, g, b].map((v) => (v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4).reduce((n, v, i) => n + v * [0.2126, 0.7152, 0.0722][i], 0);
  const [a, b] = [lum(rgb(fg)), lum(rgb(bg))].sort((x, y) => y - x);
  return (a + 0.05) / (b + 0.05);
};

// mirror960896 on X (dark): the recall line wasn't there, only the hovered
// day's dot, stuck at the top over "NaN%". A day of searches that found
// nothing comes without its found, and its NaN broke the whole run of the
// line. Now that day is 0%, on the baseline, and the line runs through it
// and the days after, readable on the card in dark and light.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  // 26 made in a day had an axis to 50, half of it empty (as the usage
  // chart's, Threo9_ on X)
  test(engine + ": the trend's axis ends at the next round number over its highest day", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [most, want] of [[1, "2 1"], [5, "6 3"], [21, "24 12"], [26, "30 15"], [101, "120 60"]]) {
      const ctx = await browser.newContext({ viewport: { width: 980, height: 900 }, reducedMotion: "reduce" });
      await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "memory"); } catch {} });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const n = dayNames(7);
      await page.route("**/*", server("en", [], "light", () => ({ since: n[0], active: most, candidates: 0, used: 0, days: n.map((day, i) => ({ day, recorded: true, created: { agent: i === 3 ? most : 1 } })) })));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      const labels = page.locator(`${view} .lib-memstats:not(.wait) .ms-chart[data-metric="created"] .ms-grid span`);
      await page.locator(`${view} .lib-memstats:not(.wait) .ms-tile`).first().click();
      await labels.first().waitFor();
      assert.equal((await labels.allTextContents()).join(" "), want, `${most} made in a day`);
      await ctx.close();
    }
  });

  test(engine + ": the reported week: a day of searches that found nothing is 0% on the recall line, no rate over 100%, in dark and light", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const theme of ["dark", "light"]) for (const lang of Object.keys(words)) for (const width of [980, 420]) {
      await t.test(`${theme} ${lang} ${width}`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", colorScheme: theme });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "memory"); localStorage.setItem("magpie.memStatsChart", "line"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const mine = [];
        page.on("pageerror", (e) => mine.push(e.message));
        await page.route("**/*", server(lang, [], theme, reported));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const card = page.locator(`${view} .lib-memstats:not(.wait)`);
        await card.waitFor();
        assert.equal(await page.evaluate(() => document.documentElement.dataset.theme), theme);
        // the reporter's tiles: 34.1 made a day, 41.7% recalled, 18.6
        // updates a day over the 5 days counted, and 219 of the 221
        // memories in use in these days cleaned. No rate is over 100%.
        const tiles = card.locator(".ms-tile");
        const shown = [];
        for (let i = 0; i < 4; i++) shown.push((await tiles.nth(i).locator(".ms-value").textContent()).replace(/\s/g, ""));
        assert.deepEqual(shown.slice(1), [dec(lang, "41.7") + "%", dec(lang, "18.6") + perDay[lang], dec(lang, "99.1") + "%"]);
        assert.ok(shown[0].startsWith(dec(lang, "34.1")), `made a day reads ${shown[0]}`);
        for (const v of shown) if (v.endsWith("%")) assert.ok(parseFloat(v.replace(",", ".")) <= 100, `${v} is over 100%`);
        const text = [".ms-name", ".ms-value", ".ms-sub"].map((c) => `${view} .lib-memstats .ms-tile ${c}`).join(", ");
        assert.deepEqual(await overflows(page, text), [], "a tile's text overflows");
        const tile = tiles.nth(1);
        await tile.click();
        const lined = page.locator(`${view} .lib-memstats .ms-chart[data-metric="recall"] .ms-plot.line`);
        await lined.waitFor();

        // one line from the day that found nothing to the last that found some
        const stroke = lined.locator(".ms-stroke");
        assert.equal(await stroke.count(), 1);
        assert.equal(await lined.locator(".ms-pt").count(), 0);
        assert.doesNotMatch(await stroke.getAttribute("d"), /NaN/);
        const recall = `${view} .lib-memstats .ms-chart[data-metric="recall"]`;
        const [cols, [sb]] = await boxes(page, `${recall} .ms-col`, `${recall} .ms-stroke`);
        const c2 = cols[2], c5 = cols[5];
        assert.ok(Math.abs(sb.x - c2.cx) < 3 && Math.abs(sb.x + sb.width - c5.cx) < 3, "the line doesn't run from the day that found nothing to the last day that found some");
        // nothing on the card reads NaN, nor places a mark at NaN
        assert.equal(await card.evaluate((c) => /NaN/.test(c.textContent + [...c.querySelectorAll("[aria-label], [style]")].map((e) => e.getAttribute("aria-label") + e.getAttribute("style")).join(""))), false);

        // that day hovered: 0%, its dot on the baseline
        await page.mouse.move(c2.cx, c2.y + 8);
        const read = page.locator(`${view} .lib-memstats .ms-chart .ms-read.on`);
        await read.waitFor();
        assert.equal((await read.locator("strong").textContent()).replace(/\s/g, ""), "0%");
        assert.doesNotMatch(await read.textContent(), /NaN/);
        const [[dot], [marks]] = await boxes(page, `${recall} .ms-dot`, `${recall} .ms-marks`);
        assert.ok(Math.abs(dot.cy - (marks.y + marks.height)) < 2, "the day that found nothing isn't on the baseline");

        // the line and the dot read on the card: 3:1, WCAG's bar for a mark
        const [line, mark, ground] = await page.evaluate((v) => {
          const plot = document.querySelector(`${v} .lib-memstats .ms-plot.line`);
          let e = plot, bg = "rgba(0, 0, 0, 0)";
          while (e && /rgba\(0, 0, 0, 0\)|transparent/.test(bg = getComputedStyle(e).backgroundColor)) e = e.parentElement;
          return [getComputedStyle(plot.querySelector(".ms-stroke")).stroke, getComputedStyle(plot.querySelector(".ms-dot")).backgroundColor, bg];
        }, view);
        assert.ok(contrast(line, ground) >= 3, `the line (${line}) is faint on the card (${ground}): ${contrast(line, ground).toFixed(2)}:1`);
        assert.ok(contrast(mark, ground) >= 3, `the dot (${mark}) is faint on the card (${ground}): ${contrast(mark, ground).toFixed(2)}:1`);
        await page.mouse.move(1, 1);
        assert.deepEqual(mine, []);
        await ctx.close();
      });
    }
  });
}
