// Run with Node's test runner and Playwright on the module path; see README.md.
// The Library's Memory tab imports claude-mem's memories (#8642): while
// claude-mem keeps some that aren't here, a claude-mem row in the memory
// card says how many and Import adds them in one request, in use (the user
// asked for them; ApocalypseYun on X had 18,750 To review), which the list
// then shows; with none left the row is gone. A store that can't
// be read says why and offers nothing; no store, no row. Every language,
// wide and narrow, Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/mem";
const library = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "codex", name: "Codex", icon: "", instructions: `${HOME}/.codex/AGENTS.md` }],
  instructions: { shared: "", sets: [{ id: "default", name: "", on: true, text: "" }], agents: [] },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
};
const theirs = [
  { id: "m_cm1", text: "Use SQLite for the cache\nPicked SQLite over Redis: the app runs offline.", kind: "episode", scope: "project:github.com/acme/widgets", tags: ["claude-mem", "decision"], created: "2026-03-15T09:26:53Z", updated: "2026-03-15T09:26:53Z" },
  { id: "m_cm2", text: "Port 8080 is taken by the proxy", kind: "fact", scope: "project:github.com/acme/widgets", tags: ["claude-mem", "gotcha"], created: "2026-03-16T09:26:53Z", updated: "2026-03-16T09:26:53Z" },
  { id: "m_cm3", text: "Builds with make", kind: "fact", scope: "global", tags: ["claude-mem", "how-it-works", "scratch"], created: "2026-03-17T09:26:53Z", updated: "2026-03-17T09:26:53Z" },
];
function state() {
  return {
    memories: [{ id: "a1", text: "Use pnpm, never npm, in this repo", kind: "rule", scope: "global", origin: "user", status: "active", created: "2026-11-01T10:00:00Z", updated: "2026-11-01T10:00:00Z" }],
    projects: {}, digest: true, agents: [],
  };
}

function server(lang, mem, store, sent) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: library });
    if (url.pathname.startsWith("/api/memory/distill")) return route.fulfill({ json: { on: false, model: "", auto: "", running: false, models: [] } });
    if (url.pathname === "/api/memory/claudemem") {
      if (route.request().method() === "POST") {
        sent.push(url.pathname);
        await store.gate;
        const add = theirs.filter((m) => !mem.memories.some((x) => x.id === m.id)).map((m) => ({ ...m, origin: "imported", status: "active", sources: [{ agent: "claude-mem", at: m.created }] }));
        mem.memories.push(...add);
        store.new = 0;
        return route.fulfill({ json: { ...mem, imported: add.length } });
      }
      return route.fulfill({ json: store });
    }
    if (url.pathname.startsWith("/api/memory")) return route.fulfill({ json: mem });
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
  en: { import: "Import", importing: "Importing…", review: "To review", inUse: "In use", offer: "3 memories to import", done: "Imported 3 memories" },
  zh: { import: "导入", importing: "导入中…", review: "待确认", inUse: "使用中", offer: "3 条记忆可导入", done: "已导入 3 条记忆" },
  "zh-TW": { import: "匯入", importing: "匯入中…", review: "待確認", inUse: "使用中", offer: "3 則記憶可匯入", done: "已匯入 3 則記憶" },
  ja: { import: "インポート", importing: "インポート中…", review: "確認待ち", inUse: "使用中", offer: "インポートできる記憶が 3 件", done: "3 件の記憶をインポートしました" },
  de: { import: "Importieren", importing: "Wird importiert…", review: "Zu prüfen", inUse: "In Verwendung", offer: "3 Erinnerungen zum Importieren", done: "3 Erinnerungen importiert" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Memory tab imports claude-mem's memories in use", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const open = async (lang, width, store, sent, mem = state()) => {
      const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
      await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "memory"); } catch {} });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, mem, store, sent));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator(`${view} .lib-memcard .lib-memdigest`).waitFor();
      return [ctx, page];
    };
    const fits = async (page) => {
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "the page scrolls sideways");
      const card = await page.locator(`${view} .lib-memcard`).boundingBox();
      for (const b of await page.locator(`${view} .lib-memclaudemem > *`).all()) {
        const r = await b.boundingBox();
        if (r) assert.ok(r.x + r.width <= card.x + card.width + 1, "the row is cut off");
      }
    };
    for (const lang of Object.keys(words)) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const w = words[lang];
        const sent = [];
        let release;
        const [ctx, page] = await open(lang, width, { found: true, new: 3, gate: new Promise((r) => { release = r; }) }, sent);
        const row = page.locator(`${view} .lib-memcard .lib-memclaudemem`);
        await row.waitFor();
        assert.equal(await row.locator(".name").textContent(), "claude-mem");
        assert.equal(await row.locator(".sub").textContent(), w.offer);
        assert.equal(await page.locator(`${view} .lib-memstatus .opt`, { hasText: w.review }).count(), 0, "To review with nothing to review");
        assert.equal(await page.locator(`${view} select`).count(), 0, "a native select");
        await fits(page);

        await row.locator(".lib-cmimport", { hasText: w.import }).click();
        // while it runs the button says so and takes no second click
        const busy = row.locator(".lib-cmimport", { hasText: w.importing });
        await busy.waitFor();
        assert.ok(await busy.isDisabled(), "Import can be clicked again while it runs");
        await fits(page);
        release();
        await page.locator("#status", { hasText: w.done }).waitFor();
        assert.deepEqual(sent, ["/api/memory/claudemem"]);
        // In use, with what was imported in it beside the user's own; nothing
        // To review, nothing left to offer
        await page.locator(`${view} .lib-memstatus .opt.on`, { hasText: w.inUse }).waitFor();
        await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-mems .lib-mem").length === 4);
        assert.deepEqual(await page.evaluate(() => [...document.querySelectorAll("#view-library .lib-mems .lib-mem")].map((r) => r.dataset.id).sort()), ["a1", "m_cm1", "m_cm2", "m_cm3"]);
        assert.equal(await page.locator(`${view} .lib-memstatus .opt`, { hasText: w.review }).count(), 0, "an import waits To review");
        await row.waitFor({ state: "detached" });
        await ctx.close();

        // a store that can't be read says why and offers no import
        const [ctx2, page2] = await open(lang, width, { found: true, new: 0, error: "can't open /Users/mem/.claude-mem/claude-mem.db: file is not a database" }, sent);
        const bad = page2.locator(`${view} .lib-memcard .lib-memclaudemem`);
        await bad.waitFor();
        assert.match(await bad.locator(".sub.err").textContent(), /file is not a database/);
        assert.equal(await bad.locator("button").count(), 0, "an import from a store that can't be read");
        await fits(page2);
        await ctx2.close();

        // none at all, or nothing new: no row
        for (const store of [{ found: false, new: 0 }, { found: true, new: 0 }]) {
          const [ctx3, page3] = await open(lang, width, store, sent);
          await page3.locator(`${view} .lib-mems`).waitFor();
          assert.equal(await page3.locator(`${view} .lib-memclaudemem`).count(), 0, JSON.stringify(store));
          await ctx3.close();
        }
        assert.equal(sent.length, 1);
      });
    }
    assert.deepEqual(errors, []);
  });
}
