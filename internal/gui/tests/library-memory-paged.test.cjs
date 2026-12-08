// Run with Node's test runner and Playwright on the module path; see README.md.
// The Library's Memory tab draws a long list a page at a time
// (ApocalypseYun on X: 18,750 imported memories took seconds on every key
// typed): the first 100, then Show more adds 100 under them, which stay
// as they are. A search starts again from 100, ↓ past the last row drawn
// draws the next page, and Select's All picks every memory listed, drawn
// or not, for one request; a search keeps the picks it still lists. Every
// language, wide and narrow, Chromium and WebKit; no backend, the API is
// faked here.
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
const N = 250;
const id = (i) => "m_cm" + String(i).padStart(3, "0");
function memories() {
  const t0 = Date.parse("2025-06-01T08:00:00Z");
  const ms = [{ id: "a1", text: "Use pnpm, never npm, in this repo", kind: "rule", scope: "global", origin: "user", status: "active", created: "2026-11-01T10:00:00Z", updated: "2026-11-01T10:00:00Z" }];
  // newest first in the list: a1, then m_cm000 … m_cm249
  for (let i = 0; i < N; i++) {
    const at = new Date(t0 + (N - i) * 60000).toISOString();
    ms.push({ id: id(i), text: `Imported note ${i}`, kind: "fact", scope: "global", tags: ["claude-mem"], origin: "imported", status: "active", sources: [{ agent: "claude-mem", at }], created: at, updated: at });
  }
  return { memories: ms, projects: {}, digest: true, agents: [] };
}

function server(lang, state, sent) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: library });
    if (url.pathname.startsWith("/api/memory/distill")) return route.fulfill({ json: { on: false, model: "", auto: "", running: false, models: [] } });
    if (url.pathname.startsWith("/api/memory")) {
      if (route.request().method() === "POST") {
        const body = route.request().postDataJSON();
        sent.push({ path: url.pathname, body });
        if (url.pathname === "/api/memory/status") for (const m of state.memories) if (body.ids.includes(m.id)) m.status = body.status;
      }
      return route.fulfill({ json: state });
    }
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
const more = {
  en: (n) => `Show more (${n} left)`,
  zh: (n) => `显示更多（还有 ${n} 个）`,
  "zh-TW": (n) => `顯示更多（還有 ${n} 個）`,
  ja: (n) => `さらに表示（残り ${n} 件）`,
  de: (n) => `Mehr zeigen (noch ${n})`,
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Memory tab draws a long list a page at a time", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(more)) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}`, async (t) => {
        const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
        t.after(() => ctx.close());
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "memory"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const sent = [];
        await page.route("**/*", server(lang, memories(), sent));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const rows = page.locator(`${view} .lib-mems .lib-mem`);
        const next = page.locator(`${view} .lib-memnext`);
        await rows.first().waitFor();
        const drawn = () => page.evaluate(() => document.querySelectorAll("#view-library .lib-mems .lib-mem").length);
        const count = (n) => page.waitForFunction((n) => document.querySelectorAll("#view-library .lib-mems .lib-mem").length === n, n);
        const fits = async () => {
          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "the page scrolls sideways");
          const body = await page.locator(`${view} .lib-body`).boundingBox();
          for (const b of await page.locator(`${view} .lib-membar > *, ${view} .lib-memnext, ${view} .lib-mempickbar > *`).all()) {
            const r = await b.boundingBox();
            if (r) assert.ok(r.x + r.width <= body.x + body.width + 1, "a control is cut off");
          }
        };

        // the first 100 of 251, newest first, and how many are left
        await count(100);
        assert.equal(await next.textContent(), more[lang](151));
        assert.equal(await rows.nth(1).getAttribute("data-id"), id(0));
        await fits();
        // Show more adds 100 under the rows drawn, which stay as they were
        await page.evaluate(() => { document.querySelector("#view-library .lib-mems .lib-mem").dataset.kept = "1"; });
        await next.click();
        await count(200);
        assert.equal(await rows.first().getAttribute("data-kept"), "1", "Show more drew the list again");
        assert.equal(await next.textContent(), more[lang](51));
        await next.click();
        await count(251);
        assert.equal(await next.count(), 0, "Show more with nothing left");

        // a search starts again from 100: "note 1" is every note with a 1 in it
        const q = page.locator(`${view} .lib-memq`);
        await q.fill("note 1");
        await count(100);
        const ones = Array.from({ length: N }, (_, i) => String(i)).filter((s) => s.includes("1")).length;
        assert.equal(await next.textContent(), more[lang](ones - 100));
        await q.fill("");
        await count(100);
        assert.equal(await next.textContent(), more[lang](151));

        // ↓ past the last row drawn draws the next page and goes on to it
        // Return to the toolbar with a scroll key before clicking Select
        await page.locator(view).press("Home");
        await page.locator(`${view} .lib-memselect`).click();
        await page.locator(`${view} .lib-mempickbar`).waitFor();
        // Select focuses the first box on its next animation frame
        await page.waitForFunction(() => document.activeElement === document.querySelector("#view-library .lib-mems .lib-pickbox"));
        await rows.nth(99).click();
        await rows.nth(99).locator(".lib-pickbox").press("ArrowDown");
        await count(200);
        assert.equal(await page.evaluate(() => document.activeElement.closest(".lib-mem")?.dataset.id), id(99));
        // All picks every one listed, drawn or not, and acts on them in one request
        await page.locator(`${view} .lib-mempickall`).click();
        assert.match(await page.locator(`${view} .lib-mempickbar .lib-pickn`).textContent(), /251/);
        assert.equal(await drawn(), 200, "All drew every memory");
        await fits();
        // a search keeps the picks it still lists, drawn or not: a1 isn't a note
        await q.fill("note");
        await count(100);
        assert.match(await page.locator(`${view} .lib-mempickbar .lib-pickn`).textContent(), /250/);
        await page.locator(`${view} .lib-mempickbar .lib-memto`).click();
        await page.locator(`${view} .lib-mempickbar`).waitFor({ state: "detached" });
        const st = sent.filter((s) => s.path === "/api/memory/status");
        assert.equal(st.length, 1);
        assert.equal(st[0].body.ids.length, 250);
        assert.ok(!st[0].body.ids.includes("a1"));
        assert.equal(st[0].body.status, "archived");
      });
    }
    assert.deepEqual(errors, []);
  });
}
