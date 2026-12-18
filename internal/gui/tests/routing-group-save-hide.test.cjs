// Run with Node's test runner and Playwright on the module path; see README.md.
// The line under a routing group's Tokens row, what its last 7 days saved
// ("近 7 天 …，比全用 … 省 …"), put away on its own (chen on Discord,
// 12-07, who wanted the line gone and the 智能路由已省 panel and sidebar
// card kept). A right-click on the line opens the app's own menu with Hide
// this line alone, not the card's menu; it hides every group's line,
// saves noGroupSavings through /api/settings/savings (a setting, so it
// outlives a restart and an upgrade), and the status line says where it
// comes back: Settings › General › Advanced, whose fold is open while the
// line is away. The panel and the sidebar card stay, the line stays away
// after a reload and isn't asked for, and On there brings it back. So does
// Settings › General's 智能路由已省 (Routing savings) turned Off and On:
// On shows everything Off hid (OnurBennm on X, whose lines stayed away).
// Every language, Chromium and WebKit, at a phone's width and a window's.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { holdWrite, until } = require("./held-write.cjs");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/cheap", name: "cheap", providerName: "A", icon: "generic" },
  { id: "b/dear", name: "dear", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[0].toUpperCase() }));
const groups = [
  { id: "mix", name: "Mix", members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) },
  { id: "duo", name: "Duo", members: ["b/dear", "a/cheap"], ready: true, memberInfo: info(["b/dear", "a/cheap"]) },
];
const dayOf = (back) => {
  const d = new Date();
  d.setDate(d.getDate() - back);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};
const saved = (p) => {
  const days = Array.from({ length: 30 }, (_, i) => ({ day: dayOf(29 - i), cost: 0.4, alone: 2 }));
  return { period: p || "30d", cost: 12, alone: 60, calls: 40, unpriced: 0, groups: [{ id: "mix", name: "Mix", cost: 12, alone: 60, member: "b/dear", calls: 40, daily: days.map((d) => [d.cost, d.alone]) }], days };
};

const words = {
  en: { item: "Hide this line", row: "Savings on group cards", said: "Line hidden; Savings on group cards in Settings › General › Advanced brings it back" },
  zh: { item: "隐藏这一行", row: "路由组卡片上的已省", said: "已隐藏这一行，在 设置 › 常规 › 高级 › 路由组卡片上的已省 选 开启 即可恢复" },
  "zh-TW": { item: "隱藏這一行", row: "路由組卡片上的已省", said: "已隱藏這一行，在 設定 › 常規 › 進階 › 路由組卡片上的已省 選 開啟 即可恢復" },
  ja: { item: "この行を隠す", row: "ルーティンググループのカードの節約額", said: "行を隠しました。設定 › 一般 › 詳細設定 › ルーティンググループのカードの節約額 を オン にすると戻ります" },
  de: { item: "Diese Zeile ausblenden", row: "Ersparnis auf Gruppenkarten", said: "Zeile ausgeblendet; „An“ bei Einstellungen › Allgemein › Erweitert › Ersparnis auf Gruppenkarten holt sie zurück" },
};

// st: the saved settings, as the server keeps them (api.go's
// settings/savings and settingsapi.Merge); log: what was asked and posted
function serve(lang, st, log) {
  const settings = () => ({ lang, theme: "light", searchVendors: [], searchAPIs: [], ...st });
  const bootPrefs = () => ({ lang, theme: "light", web: true, ...Object.fromEntries(["noSavings", "noSavingsCard", "noSavingsPanel", "noGroupSavings"].filter((k) => st[k]).map((k) => [k, true])) });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    const posted = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify(bootPrefs())};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        const b = posted();
        log.push(["settings", b]);
        // the Settings page's save never changes noGroupSavings (Merge)
        const { noGroupSavings: _, ...rest } = b;
        Object.assign(st, rest);
        if (b.noSavings === false) st.noSavingsCard = st.noSavingsPanel = st.noGroupSavings = false;
      }
      return json(settings());
    }
    if (url.pathname === "/api/settings/savings") {
      const b = posted();
      log.push(["savings", b]);
      if ("on" in b) {
        st.noSavings = !b.on;
        if (b.on) st.noSavingsCard = st.noSavingsPanel = st.noGroupSavings = false;
      }
      if ("card" in b) st.noSavingsCard = !b.card;
      if ("panel" in b) st.noSavingsPanel = !b.panel;
      if ("groups" in b) st.noGroupSavings = !b.groups;
      return json(settings());
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    // each group's own week (savingLine)
    if (url.pathname === "/api/groups/savings") {
      log.push(["gsave"]);
      return json({ mix: { cost: 1.95, alone: 8.25, member: "b/dear", calls: 2 }, duo: { cost: 3.1, alone: 6.4, member: "b/dear", calls: 3 } });
    }
    if (url.pathname === "/api/groups/saved") return json(saved(url.searchParams.get("period")));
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

async function open(t, engine, { lang = "en", width = 1280, st = {} } = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
  const page = await ctx.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], log = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, st, log));
  await page.goto("http://magpie.test/?view=groups");
  return { page, errors, log };
}

// shown: the box takes room on the page
const shown = (page, q) => page.evaluate((q) => [...document.querySelectorAll(q)].some((e) => e.getClientRects().length > 0), q);
const line = (id) => `#view-groups .rt-group[data-id="${id}"] .rt-gsave`;
const asked = (log) => log.filter(([k]) => k === "gsave").length;
const root = (page) => page.evaluate(() => { const d = document.documentElement.dataset; return [d.savings, d.savingsPanel, d.savingsCard, d.groupSavings].map((v) => v || "").join(); });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const width of lang === "en" ? [390, 1280] : [390]) {
      test(`${engine} ${lang} ${width}: a group's saving line hides on its own, the panel kept, and Settings › General › Advanced brings it back`, async (t) => {
        const st = {};
        const { page, errors, log } = await open(t, engine, { lang, width, st });
        await page.locator(line("mix")).waitFor({ timeout: boot });
        await page.locator(line("duo")).waitFor({ timeout: boot });
        await page.locator("#view-groups .sv-hero").waitFor({ timeout: boot });

        // the line's own menu, the app's, with its one item: not the card's
        await page.locator(line("mix")).click({ button: "right" });
        const menu = page.locator(".row-menu");
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".rm-item .rm-name").allTextContents(), [w.item]);
        assert.equal(await shown(page, "select"), false, "no native picker");
        const box = await menu.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width + 0.5, `the menu inside the window: ${JSON.stringify(box)}`);
        await menu.locator(".rm-item").click();

        await page.waitForFunction(() => document.documentElement.dataset.groupSavings === "off");
        await page.waitForFunction((s) => document.querySelector("#status")?.textContent === s, w.said);
        // said at the press; the write reaches the server after
        await until(() => log.some(([k]) => k === "savings"));
        assert.deepEqual(log.filter(([k]) => k === "savings").map(([, b]) => b), [{ groups: false }]);
        assert.equal(st.noGroupSavings, true);
        assert.equal(await shown(page, ".row-menu"), false, "the menu closed");
        assert.equal(await shown(page, "#view-groups .rt-gsave"), false, "every group's line gone");
        assert.equal(await shown(page, "#view-groups .sv-hero"), true, "the 智能路由已省 panel kept");
        assert.equal(await root(page), ",,,off", "Routing savings, the panel and the small cards kept");
        if (width > 800) assert.equal(await shown(page, "#side .sv-sidebox .sv-side"), true, "the sidebar card kept");

        // after a reload (boot.js), still away and not asked for
        await page.reload();
        await page.locator('#view-groups .rt-group[data-id="mix"]').waitFor({ timeout: boot });
        await page.locator("#view-groups .sv-hero").waitFor({ timeout: boot });
        const before = asked(log);
        await page.waitForTimeout(1500); // the first reads' moment (saved.js waits 800ms)
        assert.equal(await shown(page, "#view-groups .rt-gsave"), false, "no line after a reload");
        assert.equal(asked(log), before, "a group's week not asked for while away");

        // Settings › General › Advanced: open while the line is away, On brings it back
        await page.evaluate(() => window.show("settings"));
        const row = page.locator("#groupSavingsRow");
        await row.locator(".segs").waitFor({ timeout: boot });
        assert.equal(await page.locator("#generalMore").evaluate((d) => d.open), true, "Advanced open while the line is away");
        assert.equal((await row.locator(".name").textContent()).trim(), w.row);
        assert.match(await row.locator(".opt").nth(0).getAttribute("class"), /\bon\b/, "Off");
        await row.locator(".opt").nth(1).click();
        await page.waitForFunction(() => !document.documentElement.dataset.groupSavings);
        assert.deepEqual(log.filter(([k]) => k === "savings").at(-1)[1], { groups: true });
        assert.equal(st.noGroupSavings, false);
        await page.evaluate(() => window.show("groups"));
        await page.locator(line("mix")).waitFor({ timeout: boot });
        await page.locator(line("duo")).waitFor({ timeout: boot });
        assert.deepEqual(errors, []);
      });
    }
  }

  // Routing savings Off hides the line with the rest, and On brings back
  // everything Off hid: the panel, the small cards and a line its own Hide
  // put away (OnurBennm on X turned it Off and On, and the lines stayed
  // away), the server's mark cleared
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: Hide this line, then Routing savings Off and On, brings the lines back`, async (t) => {
      const st = {};
      const { page, errors, log } = await open(t, engine, { lang, st });
      await page.locator(line("mix")).waitFor({ timeout: boot });
      await page.locator(line("mix")).click({ button: "right" });
      const menu = page.locator(".row-menu");
      await menu.waitFor();
      assert.deepEqual(await menu.locator(".rm-item .rm-name").allTextContents(), [words[lang].item]);
      await menu.locator(".rm-item").click();
      // said at the press; the save is in once the server has it
      await page.waitForFunction((s) => document.querySelector("#status")?.textContent === s, words[lang].said);
      await until(() => st.noGroupSavings === true);
      await page.evaluate(() => window.show("settings"));
      const row = page.locator("#savingsRow");
      // its choices are drawn by the lazy appearance.js
      await row.locator(".opt").nth(1).waitFor({ timeout: boot });
      assert.equal(await row.locator(".name").innerText(), lang === "zh" ? "智能路由已省" : "Routing savings");
      await row.locator(".opt").nth(0).click();
      await page.waitForFunction(() => document.documentElement.dataset.savings === "off");
      await row.locator(".opt").nth(1).click();
      await page.waitForFunction(() => !document.documentElement.dataset.savings && !document.documentElement.dataset.groupSavings);
      assert.equal(st.noGroupSavings, false, "the line's own Hide cleared by On");
      assert.equal(await root(page), ",,,", "nothing left off");
      await page.evaluate(() => window.show("groups"));
      await page.locator(line("mix")).waitFor({ timeout: boot });
      await page.locator(line("duo")).waitFor({ timeout: boot });
      assert.deepEqual(errors, []);
    });
  }
}

// Hide this line says where the lines come back at the press, the write
// still held (as the panel's Hide, chen on Discord, 12-18); a write that
// fails brings them back and says why instead.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const fails of [false, true]) {
    test(`${engine}: Hide this line says so before its write answers${fails ? ", and a failed write brings the lines back" : ""}`, async (t) => {
      const st = {}, w = words.en;
      const { page, errors, log } = await open(t, engine, { st });
      await page.locator(line("mix")).waitFor({ timeout: boot });
      const write = await holdWrite(page, "/api/settings/savings");
      await page.locator(line("mix")).click({ button: "right" });
      await page.locator(".row-menu .rm-item").click();
      await write.asked();
      await page.waitForFunction((s) => document.querySelector("#status")?.textContent === s, w.said);
      assert.equal(await shown(page, "#view-groups .rt-gsave"), false, "the lines gone at the press");
      // a state read's sync() while the write is out leaves it gone
      await page.evaluate(() => window.routingSavedShown());
      assert.equal(await shown(page, "#view-groups .rt-gsave"), false, "the lines still gone after a sync while the write is out");
      assert.equal(log.filter(([k]) => k === "savings").length, 0, "the write still held");
      if (fails) {
        write.fail("disk full");
        await page.waitForFunction(() => document.querySelector("#status")?.textContent === "disk full");
        await page.locator(line("mix")).waitFor();
        assert.equal(st.noGroupSavings, undefined, "nothing saved");
      } else {
        write.go();
        await until(() => log.some(([k]) => k === "savings"));
        assert.equal(await page.evaluate(() => document.documentElement.dataset.groupSavings), "off");
        assert.deepEqual(log.filter(([k]) => k === "savings").map(([, b]) => b), [{ groups: false }]);
        assert.equal(await page.locator("#status").textContent(), w.said, "still said once written");
      }
      assert.deepEqual(errors, []);
    });
  }
}

// The status line sends the reader to Settings while the write is still
// out: Settings opened then is drawn, never left blank. Its read began
// before the write was in and answered after, so it drew nothing (the
// write's answer is newer), and this write draws no Settings of its own
// (chromium on a busy machine, 12-18). Held both ways round: the write in
// before the read answers, and after
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const writeFirst of [true, false]) {
    test(`${engine}: Settings opened while Hide this line's write is out is drawn (write in ${writeFirst ? "before" : "after"} the read)`, async (t) => {
      const st = {}, w = words.en;
      const { page, errors, log } = await open(t, engine, { st });
      await page.locator(line("mix")).waitFor({ timeout: boot });
      const write = await holdWrite(page, "/api/settings/savings");
      await page.locator(line("mix")).click({ button: "right" });
      await page.locator(".row-menu .rm-item").click();
      await write.asked();
      await page.waitForFunction((s) => document.querySelector("#status")?.textContent === s, w.said);
      const read = await holdWrite(page, "/api/settings");
      await page.evaluate(() => window.show("settings"));
      await read.asked();
      const answered = (p) => page.waitForResponse((r) => new URL(r.url()).pathname === p);
      const [first, second] = writeFirst ? [write, read] : [read, write];
      const firstIn = answered(writeFirst ? "/api/settings/savings" : "/api/settings");
      first.go();
      await firstIn;
      second.go();
      await page.locator("#savingsRow .opt").nth(1).waitFor({ timeout: boot });
      assert.equal(await page.locator("#savingsRow .opt.on").count(), 1);
      assert.deepEqual(log.filter(([k]) => k === "savings").map(([, b]) => b), [{ groups: false }]);
      assert.deepEqual(errors, []);
    });
  }
}
