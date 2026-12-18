// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group's Tokens row put away (chen on Discord, 12-09). A
// right-click on the row opens the app's own menu with Hide this line
// alone, not the card's menu; it hides every group's Tokens row, the plan
// bars and the saving line kept, saves noGroupTokens through
// /api/settings/group-tokens (a setting in settings.json, so it outlives a
// restart, another window and an upgrade), and the status line says where
// it comes back: Settings › General › Advanced, whose fold is open while
// the rows are away. They stay away after a reload, and On there brings
// them back. Every language, Chromium and WebKit, at a phone's width and
// a window's. MAGPIE_ASSETS=<dir> runs it against older assets to see it
// fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { holdWrite, until } = require("./held-write.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const models = [
  { id: "a/cheap", name: "cheap", providerName: "A", icon: "generic" },
  { id: "b/dear", name: "dear", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[0].toUpperCase() }));
const groups = [
  { id: "mix", name: "Mix", members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) },
  { id: "duo", name: "Duo", members: ["b/dear", "a/cheap"], ready: true, memberInfo: info(["b/dear", "a/cheap"]) },
];
// a key A's vendor counts in tokens, so each group has a plan bar and a
// Tokens row over it
const quotas = [{ provider: "a", name: "A", user: "", plan: "Pro", readAt: iso(now),
  windows: [{ name: "Monthly", used: 40, amount: 4_000_000, limit: 10_000_000, unit: "token", resetsAt: iso(now + 20 * 864e5) }] }];
const day = (k) => { const d = new Date(now); d.setDate(d.getDate() - 13 + k); return d.toLocaleDateString("sv"); };
const tokens = { days: [...Array(14)].map((_, k) => day(k)), groups: { mix: [...Array(14)].map(() => 1_000_000), duo: [...Array(14)].map(() => 500_000) } };

const words = {
  en: { item: "Hide this line", row: "Tokens on group cards", said: "Tokens hidden; Tokens on group cards in Settings › General › Advanced brings them back" },
  zh: { item: "隐藏这一行", row: "路由组卡片上的 Token", said: "已隐藏 Token 行，在 设置 › 常规 › 高级 › 路由组卡片上的 Token 选 开启 即可恢复" },
  "zh-TW": { item: "隱藏這一行", row: "路由組卡片上的 Token", said: "已隱藏 Token 行，在 設定 › 常規 › 進階 › 路由組卡片上的 Token 選 開啟 即可恢復" },
  ja: { item: "この行を隠す", row: "ルーティンググループのカードのトークン", said: "トークンの行を隠しました。設定 › 一般 › 詳細設定 › ルーティンググループのカードのトークン を オン にすると戻ります" },
  de: { item: "Diese Zeile ausblenden", row: "Token auf Gruppenkarten", said: "Token-Zeilen ausgeblendet; „An“ bei Einstellungen › Allgemein › Erweitert › Token auf Gruppenkarten holt sie zurück" },
};

// st: the saved settings, as the server keeps them (api.go's
// settings/group-tokens; settingsapi.Merge never changes it); log: what
// was posted
function serve(lang, st, log) {
  const settings = () => ({ lang, theme: "light", quotaLeft: true, searchVendors: [], searchAPIs: [], ...st });
  const bootPrefs = () => ({ lang, theme: "light", web: true, ...(st.noGroupTokens ? { noGroupTokens: true } : {}) });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    const posted = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify(bootPrefs())};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        const { noGroupTokens: _, ...rest } = posted();
        Object.assign(st, rest);
      }
      return json(settings());
    }
    if (url.pathname === "/api/settings/group-tokens") {
      const b = posted();
      log.push(b);
      st.noGroupTokens = !b.on;
      return json(settings());
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/groups/savings") return json({ mix: { cost: 1.95, alone: 8.25, member: "b/dear", calls: 2 } });
    if (url.pathname === "/api/usage/groups") return json(tokens);
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/window/fit") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;
// shown: the box takes room on the page
const shown = (page, q) => page.evaluate((q) => [...document.querySelectorAll(q)].some((e) => e.getClientRects().length > 0), q);
const row = (id) => `#view-groups .rt-group[data-id="${id}"] .rt-gtok`;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a group's Tokens row hides every group's, the bars kept, and Settings › General › Advanced brings them back`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, w] of Object.entries(words)) for (const width of [390, 1280]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], log = [], st = {};
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, st, log));
          await page.goto("http://magpie.test/?view=groups");
          await page.locator(row("mix")).waitFor({ timeout: boot });
          await page.locator(row("duo")).waitFor({ timeout: boot });
          await page.locator('#view-groups .rt-group[data-id="mix"] .rt-gsave').waitFor({ timeout: boot });

          // the row's own menu, the app's, with its one item: not the card's
          await page.locator(row("mix")).click({ button: "right" });
          const menu = page.locator(".row-menu");
          await menu.waitFor();
          assert.deepEqual(await menu.locator(".rm-item .rm-name").allTextContents(), [w.item]);
          assert.equal(await shown(page, "select"), false, "no native picker");
          const box = await menu.boundingBox();
          assert.ok(box.x >= 0 && box.x + box.width <= width + 0.5, `the menu inside the window: ${JSON.stringify(box)}`);
          await menu.locator(".rm-item").click();

          await page.waitForFunction(() => document.documentElement.dataset.groupTokens === "off");
          await page.waitForFunction((s) => document.querySelector("#status")?.textContent === s, w.said);
          assert.equal(await page.locator("#status").evaluate((s) => s.classList.contains("ok")), true, "said as done");
          // said at the press; the write reaches the server after
          await until(() => log.length);
          assert.deepEqual(log, [{ on: false }]);
          assert.equal(st.noGroupTokens, true);
          assert.equal(await shown(page, ".row-menu"), false, "the menu closed");
          assert.equal(await shown(page, "#view-groups .rt-gtok"), false, "every group's Tokens row gone");
          assert.equal(await shown(page, '#view-groups .rt-group[data-id="mix"] .rt-gquota'), true, "the plan bars kept");
          assert.equal(await shown(page, '#view-groups .rt-group[data-id="mix"] .rt-gsave'), true, "the saving line kept");
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${over}px past the window`);

          // after a reload (boot.js), still away
          await page.reload();
          await page.locator('#view-groups .rt-group[data-id="mix"] .rt-gquota').waitFor({ timeout: boot });
          await page.locator('#view-groups .rt-group[data-id="mix"] .rt-gtok').waitFor({ state: "attached", timeout: boot });
          assert.equal(await shown(page, "#view-groups .rt-gtok"), false, "no Tokens row after a reload");

          // Settings › General › Advanced: open while the rows are away, On brings them back
          await page.evaluate(() => window.show("settings"));
          const pref = page.locator("#groupTokensRow");
          await pref.locator(".segs").waitFor({ timeout: boot });
          assert.equal(await page.locator("#generalMore").evaluate((d) => d.open), true, "Advanced open while the rows are away");
          assert.equal((await pref.locator(".name").textContent()).trim(), w.row);
          assert.match(await pref.locator(".opt").nth(0).getAttribute("class"), /\bon\b/, "Off");
          await pref.locator(".opt").nth(1).click();
          await page.waitForFunction(() => !document.documentElement.dataset.groupTokens);
          assert.deepEqual(log.at(-1), { on: true });
          assert.equal(st.noGroupTokens, false);
          await page.evaluate(() => window.show("groups"));
          await page.locator(row("mix")).waitFor({ timeout: boot });
          await page.locator(row("duo")).waitFor({ timeout: boot });
          if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-tokens-hide-${engine}-${lang}-${width}.png`) });
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}

// Hide this line says where the rows come back at the press, the write
// still held (as the Routing panel's Hide, chen on Discord, 12-18); a
// write that fails brings them back and says why instead.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const fails of [false, true]) {
    test(`${engine}: a Tokens row's Hide this line says so before its write answers${fails ? ", and a failed write brings the rows back" : ""}`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], log = [], st = {}, w = words.en;
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve("en", st, log));
      await page.goto("http://magpie.test/?view=groups");
      await page.locator(row("mix")).waitFor({ timeout: boot });
      const write = await holdWrite(page, "/api/settings/group-tokens");
      await page.locator(row("mix")).click({ button: "right" });
      await page.locator(".row-menu .rm-item").click();
      await write.asked();
      await page.waitForFunction((s) => document.querySelector("#status")?.textContent === s, w.said);
      assert.equal(await shown(page, "#view-groups .rt-gtok"), false, "the rows gone at the press");
      // a state read's sync() while the write is out leaves it gone
      await page.evaluate(() => window.routingSavedShown());
      assert.equal(await shown(page, "#view-groups .rt-gtok"), false, "the rows still gone after a sync while the write is out");
      assert.deepEqual(log, [], "the write still held");
      if (fails) {
        write.fail("disk full");
        await page.waitForFunction(() => document.querySelector("#status")?.textContent === "disk full");
        await page.locator(row("mix")).waitFor();
        assert.equal(st.noGroupTokens, undefined, "nothing saved");
      } else {
        write.go();
        await until(() => log.length);
        assert.deepEqual(log, [{ on: false }]);
        assert.equal(await page.evaluate(() => document.documentElement.dataset.groupTokens), "off");
        assert.equal(await page.locator("#status").textContent(), w.said, "still said once written");
      }
      assert.deepEqual(errors, []);
    });
  }
}
