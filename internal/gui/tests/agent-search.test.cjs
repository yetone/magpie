// Run with Node's test runner and Playwright on the module path; see README.md.
// The Agents page's search (#agQ, app.js agentsBox, agentsearch.js): with a long list it
// finds an agent by each word of its name or id, the folded and hidden ones
// too, in one list with no fold, no "Show more" and no dragging; says so
// when none matches; Escape empties it, then leaves it; ⌘F (Ctrl+F) reaches
// it. Beside the sidebar it sits in the title bar, as Settings' does; with
// the tabs across the top it sits at their end, and on a phone-wide window
// on a line of its own, inside the window. A short list has no search.
// Chromium and WebKit, every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const ref = (v) => ({ value: v, label: v, ref: v });
const agent = (id, name, wired = false) => ({
  id, name, path: "/test/" + id, wired,
  fields: [{ key: "model", label: "model", value: wired ? "sub/opus-5.5" : "", options: [ref("sub/opus-5.5")] }],
});
const AGENTS = [
  agent("claude", "Claude Code", true),
  agent("codex", "Codex", true),
  agent("opencode", "OpenCode", true),
  agent("kimi", "Kimi Code"),
  agent("qwen", "Qwen Code"),
  agent("gemini", "Gemini CLI"),
  agent("roo", "Roo Code"), // hidden by hand
  agent("goose", "Goose"),
  agent("crush", "Crush"),
  agent("amp", "Amp"),
];

function serve(lang, agents = AGENTS, late) {
  const state = { served: 3, agents, profiles: [], settings: { lang, theme: "light", guideHidden: true, agentsHidden: ["roo"] } };
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: state });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true, window: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    // agentsearch.js held until the test lets it go: what is typed before
    // it comes in is found
    if (late && url.pathname === "/agentsearch.js") await late.promise;
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const WORDS = {
  en: ["Search agents…", "No agent matches “zz”"],
  zh: ["搜索 Agent…", "没有和「zz」匹配的 Agent"],
  "zh-TW": ["搜尋 Agent…", "沒有和「zz」匹配的 Agent"],
  ja: ["エージェントを検索…", "「zz」に一致するエージェントはありません"],
  de: ["Agents suchen…", "Kein Agent passt zu „zz“"],
  ko: ["에이전트 검색…", "“zz”에 맞는 에이전트가 없어요"],
};

async function open(browser, lang, { width = 1100, nav = "side", agents, late } = {}) {
  const ctx = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" });
  await ctx.addInitScript((n) => { try { localStorage.setItem("magpie.navLayout", n); } catch {} }, nav);
  const page = await ctx.newPage();
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, agents, late));
  // a held agentsearch.js can be asked for before the page's load: WebKit
  // then waits for it to call the page loaded
  await page.goto("http://magpie.test/", late ? { waitUntil: "domcontentloaded" } : {});
  await page.locator('.row.agent[data-id="claude"]').waitFor();
  return { page, errors, close: () => ctx.close() };
}

const ids = (page) => page.evaluate(() => [...document.querySelectorAll("#agents .row.agent[data-id]")].map((r) => r.dataset.id));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Agents page's search finds every agent, in every language", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(WORDS)) {
      await t.test(lang, async () => {
        const { page, errors, close } = await open(browser, lang);
        const q = page.locator("#agQ");
        await q.waitFor();
        // the finding comes in with the box (agentsearch.js)
        await page.waitForFunction(() => !!self.agentsFound);
        assert.equal(await q.getAttribute("placeholder"), WORDS[lang][0]);
        assert.equal(await q.getAttribute("aria-label"), WORDS[lang][0]);
        // in the title bar beside the sidebar, as Settings' search is
        const box = await q.boundingBox();
        assert.ok(box.y < 40, `in the title bar: y=${box.y}`);
        assert.ok(box.x + box.width <= 1100, "inside the window");
        // folded at first
        assert.ok(await page.locator("#agents .agent-more").count(), "the rest are folded");

        // each word, against name or id, spaces and case aside; folded and hidden ones too
        await q.fill("code");
        assert.deepEqual(await ids(page), ["claude", "codex", "opencode", "kimi", "qwen", "roo"], "in use, then unset, then hidden");
        assert.equal(await page.locator("#agents .agent-fold, #agents .agent-more, #agentsManage").count(), 0, "no fold, no Show more, no Manage while finding");
        assert.equal(await page.locator("#agNone").isHidden(), true);
        await q.fill("CLAUDE code");
        assert.deepEqual(await ids(page), ["claude"]);
        await q.fill("geminicli");
        assert.deepEqual(await ids(page), ["gemini"]);
        await q.fill("roo");
        assert.deepEqual(await ids(page), ["roo"], "a hidden agent is found");
        // found rows don't drag: only some of their neighbours are in view
        assert.equal(await page.evaluate(() => !!document.querySelector('#agents .row.agent[data-id="roo"] .ag-handle').onpointerdown), false);
        await q.fill("claude");
        assert.equal(await page.evaluate(() => !!document.querySelector('#agents .row.agent[data-id="claude"] .ag-handle').onpointerdown), false, "an agent in use doesn't drag while finding");

        // none
        await q.fill("zz");
        assert.deepEqual(await ids(page), []);
        assert.equal(await page.locator("#agNone").textContent(), WORDS[lang][1]);
        assert.equal(await page.locator("#agents").isVisible(), false, "no empty card under it");

        // Escape empties it, the fold is back; again, it leaves the box
        await q.press("Escape");
        assert.equal(await q.inputValue(), "");
        assert.equal(await page.locator("#agNone").isHidden(), true);
        assert.ok(await page.locator("#agents .agent-more").count(), "folded again");
        assert.ok(await page.locator('#agents .row.agent[data-id="claude"] .ag-handle').evaluate((b) => !!b.onpointerdown), "drags again");
        await q.press("Escape");
        assert.notEqual(await page.evaluate(() => document.activeElement?.id), "agQ", "left the box");

        // ⌘F (Ctrl+F) reaches it
        await page.keyboard.press("ControlOrMeta+f");
        assert.equal(await page.evaluate(() => document.activeElement?.id), "agQ");
        assert.deepEqual(errors, []);
        await close();
      });
    }
  });

  test(engine + ": with the tabs across the top, and phone-wide", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 390]) {
      await t.test(String(width), async () => {
        let release;
        const late = { promise: new Promise((r) => { release = r; }) };
        const { page, errors, close } = await open(browser, "de", { width, nav: "top", late });
        const q = page.locator("#agQ");
        await q.waitFor();
        const [box, tabs] = await Promise.all([q.boundingBox(), page.locator("#view-agents .ra-head").boundingBox()]);
        assert.ok(box.x + box.width <= width, `inside the window: ${box.x}+${box.width}`);
        if (width > 560) assert.ok(Math.abs(box.y + box.height / 2 - (tabs.y + tabs.height / 2)) < 4, "on the tabs' line");
        else assert.ok(box.y >= tabs.y + tabs.height, "on a line of its own under the tabs");
        // typed before agentsearch.js is in: found once it is
        await q.fill("kimi");
        assert.equal(await page.evaluate(() => !!self.agentsFound), false, "typed before the finding came in");
        release();
        await page.waitForFunction(() => [...document.querySelectorAll("#agents .row.agent[data-id]")].map((r) => r.dataset.id).join() === "kimi");
        // the other computers' tab has no search
        await page.locator('#view-agents .ra-head .opt[data-seg="others"]').click();
        assert.equal(await q.isVisible(), false);
        assert.deepEqual(errors, []);
        await close();
      });
    }
  });

  test(engine + ": a short list has no search", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const { page, errors, close } = await open(browser, "en", { agents: AGENTS.slice(0, 7) });
    assert.equal(await page.locator("#agQ").isVisible(), false);
    assert.deepEqual(errors, []);
    await close();
  });
}
