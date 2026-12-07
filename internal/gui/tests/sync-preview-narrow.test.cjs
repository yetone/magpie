// Run with Node's test runner and Playwright on the module path; see README.md.
// The sync preview in a short, narrow window (doodlehuang on X, Windows,
// v0.1.5352, ~596px wide): in 「同步预览」, under 「从服务器同步到这台电脑：
// 供应商」, the line 「这台电脑上也改过：…」 ran into the list of changes, the
// list's names lay over its 更改/新增, and its bottom over the lines after
// it. Every line, list and the bar under them is clear of the others, each
// list as tall as its items up to the height it scrolls in, and a change's
// word beside its name, at 596px and narrower, short and tall, Windows' app
// and a browser, en/zh/zh-TW/ja/de, Chromium and WebKit. The API is faked;
// nothing is synced. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const minAgo = new Date(Date.now() - 60000).toISOString();
const base = { on: true, kind: "webdav", url: "https://dav.example.invalid/dav/", user: "me", passwordSet: true, passphraseSet: true, keys: true, agents: true, library: true, memory: true, last: minAgo };
// the reporter's: providers come here over a change made here too, and
// more parts after them
const items = (kind, names, change) => names.map((name) => ({ kind, name, change }));
const plan = (token) => ({
  token,
  parts: [
    { part: "providers", do: "in", replaces: true, items: [
      ...items("provider", ["OpenRouter", "DeepSeek", "Kimi Code", "Zhipu GLM Coding Plan", "Volcengine Ark", "MiniMax"], "changed"),
      ...items("provider", ["SiliconFlow", "Moonshot AI"], "added"),
    ] },
    { part: "settings", do: "in", replaces: true, items: items("setting", ["theme", "language", "tray", "currency", "proxy"], "changed") },
    { part: "library", do: "in", items: items("skills", ["review", "a-skill-named-at-length-".repeat(4)], "added") },
    { part: "agents", do: "up", items: items("agent", ["Claude Code", "Codex"], "changed") },
    { part: "profiles", do: "same" },
    { part: "memory", do: "same" },
  ],
  memory: { in: 3, up: 0 },
});

function serve(lang, web) {
  const settings = {
    theme: "light", lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  return async (route) => {
    const pathname = new URL(route.request().url()).pathname;
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/davsync") return json(base);
    if (pathname === "/api/davsync/preview") return json(plan("t1"));
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the sync preview reads clear in a short, narrow window", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const [width, height, web] of [[596, 620, false], [596, 900, false], [460, 560, false], [596, 620, true]]) {
      await t.test(`${lang} ${width}x${height} ${web ? "web" : "Windows app"}`, async (st) => {
        const ctx = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
        st.after(() => ctx.close());
        const page = await ctx.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        if (!web) await page.addInitScript(() => Object.defineProperty(navigator, "platform", { value: "Win32" }));
        await page.route("**/*", serve(lang, web));
        await page.goto("http://magpie.test/" + (web ? "" : "?mode=window"));
        await page.locator("#prefs").click();
        await openPart(page, "sync");
        const row = page.locator("#syncList .sync-preview-row");
        await row.waitFor();
        await row.locator("button").last().click();
        const modal = page.locator("#modal .sync-preview");
        await modal.locator(".sync-items").first().waitFor();
        await modal.evaluate((e) => Promise.all(e.closest(".dialog").getAnimations({ subtree: true }).map((a) => a.finished.catch(() => {}))));
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `sync-preview-narrow-${engine}-${lang}-${width}x${height}-${web ? "web" : "win"}.png`) });
        }
        const wrong = await modal.evaluate((ed) => {
          const out = [], body = ed.querySelector(":scope > .ebody") || ed;
          const kids = [...body.children].filter((e) => e.getBoundingClientRect().height > 0);
          const what = (e) => e.className + " " + JSON.stringify((e.textContent || "").slice(0, 24));
          // each one under the last, none over another
          for (let i = 1; i < kids.length; i++) {
            const a = kids[i - 1].getBoundingClientRect(), b = kids[i].getBoundingClientRect();
            if (b.top < a.bottom - 0.5) out.push(`${what(kids[i])} starts ${(a.bottom - b.top).toFixed(1)}px over ${what(kids[i - 1])}`);
          }
          // a list as tall as its items, up to the height it scrolls in
          for (const l of body.querySelectorAll(".sync-items")) {
            const want = Math.min(l.scrollHeight, parseFloat(getComputedStyle(l).maxHeight) || Infinity), h = l.getBoundingClientRect().height;
            if (h < want - 1) out.push(`a list ${h.toFixed(1)}px tall for ${want.toFixed(1)}px`);
          }
          // a change's word beside its name
          for (const it of body.querySelectorAll(".sync-item")) {
            const [n, c] = it.children;
            if (n.getBoundingClientRect().right > c.getBoundingClientRect().left + 0.5) out.push(`${n.textContent} runs into ${c.textContent}`);
          }
          const bar = ed.querySelector(":scope > .bar");
          if (bar && body !== ed && bar.getBoundingClientRect().top < body.getBoundingClientRect().bottom - 0.5) out.push("the bar lies over the body");
          if (body.scrollWidth > body.clientWidth + 0.5) out.push(`the body scrolls sideways by ${body.scrollWidth - body.clientWidth}px`);
          return out;
        });
        assert.deepEqual(wrong, []);
        assert.deepEqual(errors, []);
      });
    }
  });
}
