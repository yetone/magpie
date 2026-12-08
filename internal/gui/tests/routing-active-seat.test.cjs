// Concurrent requests in the same routing plan show progress only beside
// the account answering the selected request (#8670, zane668)
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const langs = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const order = [1, 2].map((i) => ({ id: `codex#a${i}`, provider: "codex", name: "Codex", who: `codex-${i}`, kind: "account", model: "gpt-5.5" }));

function serve(lang) {
  const now = Date.now();
  const iso = (seconds) => new Date(now - seconds * 1000).toISOString();
  const routes = [1, 2].map((i) => ({
    id: i, seq: i, time: iso(60 - i), agent: "codex", model: "gpt-5.5", provider: "codex", done: false,
    order, tries: [{ id: `codex#a${i}`, model: "gpt-5.5", start: iso(40), done: false }],
    bytes: i === 2 ? 5120 : 1024, estTok: i === 2 ? 49 : 10, contentAt: i === 2 ? now - 30000 : now,
  }));
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true, reduceMotion: true })};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light", reduceMotion: true } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return;
      return json({ mine: true, now: new Date(now).toISOString(), seq: 2, totals: { requests: 2, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: concurrent accounts keep the selected request's progress on its seat`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of [1100, 420]) {
      await t.test(`${lang} ${width}px`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await context.newPage();
          page.setDefaultTimeout(10000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang));
          await page.goto("http://magpie.test/?view=routing");
          await page.waitForFunction(() => document.querySelectorAll(".rt-accts li.now").length === 2);
          const rows = await page.locator(".rt-accts li.now").evaluateAll((items) => items.map((li) => ({
            name: li.querySelector("b")?.textContent,
            progress: li.querySelector(".pick")?.textContent.trim(),
            quiet: li.classList.contains("quiet"),
          })));
          const selected = rows.find((r) => r.name.includes("codex-2"));
          const other = rows.find((r) => r.name.includes("codex-1"));
          assert(selected && other, `both occupied accounts are visible: ${JSON.stringify(rows)}`);
          assert.match(selected.progress, /5(?:[.,]0)?\s*KiB/, "the selected reply's bytes stay beside its account");
          assert.match(selected.progress, /49/, "the selected reply's token estimate is present");
          assert.doesNotMatch(other.progress, /KiB|49/, "another request never inherits the selected reply's numbers");
          const otherLabel = await page.evaluate(() => t("answering another request…"));
          assert.match(other.progress, new RegExp(otherLabel.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
          assert.equal(selected.quiet, true, "the selected reply with no new content is quiet");
          assert.equal(other.quiet, false, "the other active reply does not inherit the selected reply's quiet state");
          assert.deepEqual(errors, []);
          if (process.env.ARTIFACT_DIR && lang === "zh") {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `routing-active-seat-${engine}-${width}.png`) });
          }
        } finally { await context.close(); }
      });
    }
  });
}
