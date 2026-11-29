// #6935: drawing Memory's search again must keep the focused input in the
// document, including while a semantic-ranking reply arrives during IME
// composition. Chromium uses native CDP composition commands; WebKit checks
// the composition event lifecycle and ordinary input, not a native OS IME
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_MEMORY_ASSETS || path.resolve(__dirname, "../assets");
const selector = "#view-library input.lib-memq";
const library = {
  dir: "/fixture/library", backups: "/fixture/backups", home: "/fixture",
  agents: [{ id: "codex", name: "Codex", icon: "", instructions: "/fixture/.codex/AGENTS.md" }],
  instructions: { shared: "", sets: [{ id: "default", name: "", active: true, text: "" }], agents: [] },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
};
const state = {
  memories: [
    { id: "m1", text: "你好，偏好中文回复", kind: "preference", scope: "global", origin: "user", status: "active", created: "2026-11-01T10:00:00Z", updated: "2026-11-01T10:00:00Z" },
    { id: "m2", text: "Use pnpm as the package manager", kind: "rule", scope: "global", origin: "user", status: "active", created: "2026-11-01T10:00:00Z", updated: "2026-11-01T10:00:00Z" },
  ],
  projects: {}, digest: true, agents: ["codex"],
};

function serve(lang, ranked, external, late) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.origin !== "http://magpie.test") { external.push(url.origin); return route.abort(); }
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(library);
    if (url.pathname === "/api/memory") return json(state);
    if (url.pathname === "/api/memory/distill") return json({ on: false, model: "", auto: "", running: false, models: [], efforts: [], ranges: [7, 30], days: 7 });
    if (url.pathname === "/api/memory/semantic") return json({ on: true, installed: true, reading: false, downloading: false });
    if (url.pathname === "/api/memory/stats") return json({ days: [], active: 2 });
    if (url.pathname === "/api/memory/rank") {
      const body = route.request().postDataJSON();
      ranked.push(body);
      if (body.q === "stale ranking") await late.wait;
      return json({ ids: body.q === "nihao" || body.q === "你好" ? ["m1"] : body.q === "package manager" ? ["m2"] : [] });
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { return await route.fulfill({ contentType, body: await fs.readFile(file) }); }
    catch { return route.fulfill({ status: 404, body: "" }); }
  };
}

async function watch(page) {
  await page.locator(selector).focus();
  await page.evaluate((selector) => {
    const q = document.querySelector(selector);
    window.__memoryInput = q;
    window.__memoryRemoved = 0;
    new MutationObserver((records) => {
      for (const r of records) for (const n of r.removedNodes) {
        if (n === q || n.contains?.(q)) window.__memoryRemoved++;
      }
    }).observe(document.body, { childList: true, subtree: true });
  }, selector);
}

async function kept(page, value, focused = true) {
  assert.deepEqual(await page.evaluate((selector) => {
    const q = window.__memoryInput;
    return {
      value: document.querySelector(selector).value,
      same: document.querySelector(selector) === q,
      focused: document.activeElement === q,
      connected: q.isConnected,
      removed: window.__memoryRemoved,
    };
  }, selector), { value, same: true, focused, connected: true, removed: 0 });
}

async function reread(page) {
  await Promise.all([
    page.waitForResponse((r) => new URL(r.url()).pathname === "/api/memory"),
    page.waitForResponse((r) => new URL(r.url()).pathname === "/api/library"),
    page.evaluate(() => window.dispatchEvent(new Event("focus"))),
  ]);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Memory search keeps its input through composition and ranking`, async (t) => {
    assert.ok(["chromium", "webkit"].includes(engine));
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}`, async (t) => {
        const context = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
        t.after(() => context.close());
        await context.addInitScript(() => { localStorage.setItem("magpie.libTab", "memory"); });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const ranked = [], errors = [], external = [];
        const late = {};
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, ranked, external, late));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const rows = page.locator("#view-library .lib-mems .lib-mem");
        await rows.first().waitFor();
        // Wait out the lazy stats import before measuring input lifetime
        await page.waitForFunction(() => !!window.memStatsCard);
        await watch(page);
        const q = page.locator(selector);
        if (engine === "chromium") {
          const cdp = await context.newCDPSession(page);
          await cdp.send("Input.imeSetComposition", { text: "nihao", selectionStart: 5, selectionEnd: 5 });
          // A real ranking reply redraws the tab before the IME commits
          await rows.first().waitFor();
          await reread(page);
          await cdp.send("Input.insertText", { text: "你好" });
          await cdp.detach();
        } else {
          await q.evaluate((q) => {
            q.dispatchEvent(new CompositionEvent("compositionstart", { bubbles: true, data: "" }));
            q.value = "nihao";
            q.dispatchEvent(new InputEvent("input", { bubbles: true, data: "nihao", inputType: "insertCompositionText", isComposing: true }));
          });
          await rows.first().waitFor();
          await reread(page);
          await q.evaluate((q) => {
            q.value = "你好";
            q.dispatchEvent(new InputEvent("input", { bubbles: true, data: "你好", inputType: "insertCompositionText", isComposing: true }));
            q.dispatchEvent(new CompositionEvent("compositionend", { bubbles: true, data: "你好" }));
          });
        }
        await kept(page, "你好");
        assert.ok(ranked.some((r) => r.q === "nihao" && r.status === "active"));
        await rows.first().waitFor();
        assert.match(await rows.first().textContent(), /你好/);
        await q.fill("hello");
        await q.press("ArrowLeft");
        await page.keyboard.insertText("x");
        await kept(page, "hellxo");
        assert.deepEqual(await q.evaluate((q) => [q.selectionStart, q.selectionEnd]), [5, 5]);
        await q.press("Backspace");
        await kept(page, "hello");
        await q.fill("");
        await page.keyboard.insertText("你好");
        await kept(page, "你好");
        await q.fill("no-memory-matches-this");
        await page.locator("#view-library .lib-mems .lib-none").waitFor();
        assert.equal(await rows.count(), 0);
        await q.fill("你好");
        await rows.first().waitFor();
        await kept(page, "你好");
        // A late rank must retain an unfocused input without taking focus
        await q.fill("package manager");
        await q.evaluate((q) => q.blur());
        await page.locator('#view-library .lib-mems .lib-mem[data-id="m2"]').waitFor();
        await kept(page, "package manager", false);
        await q.focus();
        await q.fill("你好");
        await rows.first().waitFor();
        await kept(page, "你好");
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1));
        const bar = await page.locator("#view-library .lib-membar").boundingBox();
        for (const control of await page.locator("#view-library .lib-membar > *").all()) {
          const r = await control.boundingBox();
          if (r) assert.ok(r.x >= bar.x - 1 && r.x + r.width <= bar.x + bar.width + 1, "a search control overflows");
        }
        if (process.env.ARTIFACT_DIR && (lang === "zh" || lang === "en" && width === 980)) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `memory-ime-${engine}-${lang}-${width}.png`), fullPage: true });
        }
        // A rank started in Memory must not redraw the tab opened meanwhile
        let release;
        late.wait = new Promise((resolve) => { release = resolve; });
        t.after(() => release());
        const requested = page.waitForRequest((r) => new URL(r.url()).pathname === "/api/memory/rank" && r.postDataJSON().q === "stale ranking");
        await q.fill("stale ranking");
        await requested;
        for (const tab of ["skills", "mcp", "instructions"]) {
          // Narrow windows use sidebar tabs and hide this header; exercise
          // the same tab handler without scrolling the hidden header into view
          await page.locator(`#view-library .lib-tabs [data-seg="${tab}"]`).evaluate((b) => b.click());
          assert.equal(await page.locator(`#view-library .lib-tabs [data-seg="${tab}"].on`).count(), 1);
          assert.equal(await page.locator(selector).count(), 0);
        }
        const answered = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/memory/rank" && r.request().postDataJSON().q === "stale ranking");
        release();
        await answered;
        assert.equal(await page.locator('#view-library .lib-tabs [data-seg="instructions"].on').count(), 1);
        await page.locator('#view-library .lib-tabs [data-seg="memory"]').evaluate((b) => b.click());
        assert.equal(await q.inputValue(), "stale ranking");
        await watch(page);
        await q.fill("你好");
        await rows.first().waitFor();
        await kept(page, "你好");
        assert.deepEqual(errors, []);
        assert.deepEqual(external, []);
      });
    }
  });
}
