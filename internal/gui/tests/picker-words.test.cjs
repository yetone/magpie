// Run with Node's test runner and Playwright on the module path; see README.md.
// A search of several words in a model picker finds a model each word
// matches, in its id or its name, in any order: pwn2ooown's "mistral glm"
// found nothing while "mistral" and "glm" each did (#9274). A model the
// whole query matches still comes first. In Chromium and WebKit, at a
// narrow window, in every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const row = (group, icon, id, label) => ({ value: id, ref: id, label, group, icon });
const options = [
  row("Claude", "claude-color", "magpie/claude/claude-opus-4-7", "Claude Opus 4.7"),
  row("Mistral", "mistral-color", "magpie/mistral/zai-glm-5-3", "GLM 5.3"),
  row("Mistral", "mistral-color", "magpie/mistral/devstral-2", "Devstral 2"),
  row("ZCode", "zcode", "magpie/zcode/glm-5-turbo", "GLM 5 Turbo"),
];

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", icon: "codex-color", wired: false, fields: [{ key: "model", label: "model", value: "magpie/claude/claude-opus-4-7", options }] }], profiles: [], settings: { lang, theme: "light", guideHidden: true } } });
    if (url.pathname === "/api/agents/cli") return route.fulfill({ json: { agents: {}, pending: false } });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the rows the search finds, by name (the "use as typed" row left out)
const found = (page) => page.evaluate(() => [...document.querySelectorAll("#list li:not(.group):not(.custom)")].map((li) => li.textContent));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1000, 440]) {
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      test(`${engine} ${width}px ${lang}: a search of several words finds a model each word matches`, async () => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        try {
          const page = await browser.newPage({ viewport: { width, height: 760 } });
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("http://magpie.test/**", serve(lang));
          await page.goto("http://magpie.test/");
          await page.locator('#nav button[data-view="agents"]').click();
          await page.locator('#agents [data-key="model"]').first().click();
          await page.locator("#q").waitFor();
          for (const [q, first, not] of [
            ["mistral glm", "GLM 5.3", ["Claude Opus", "GLM 5 Turbo"]],
            ["glm  mistral", "GLM 5.3", ["Claude Opus", "GLM 5 Turbo"]],
            // one word in the id, the other in the name
            ["zcode turbo", "GLM 5 Turbo", ["Claude Opus", "GLM 5.3", "Devstral"]],
          ]) {
            await page.locator("#q").fill(q);
            await page.waitForFunction((n) => [...document.querySelectorAll("#list li:not(.group):not(.custom)")][0]?.textContent.includes(n), first);
            const rows = await found(page);
            assert(rows[0].includes(first), `${q}: ${JSON.stringify(rows)}`);
            for (const n of not) assert(!rows.some((r) => r.includes(n)), `${q} found ${n}: ${JSON.stringify(rows)}`);
          }
          await page.locator("#q").fill("mistral nothing");
          await page.waitForFunction(() => !document.querySelector("#list li:not(.group):not(.custom)"));
          assert.deepEqual(errors, [], "page runtime errors");
        } finally {
          await browser.close();
        }
      });
    }
  }
}
