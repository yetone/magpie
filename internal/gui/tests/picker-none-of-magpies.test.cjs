// Run with Node's test runner and Playwright on the module path; see README.md.
// An agent whose model list leaves out every one of magpie's models ("Only
// models I pick" on, none of them ticked) had a model picker of Default and
// its own models alone, with no word of why: magpie's providers and routing
// groups seemed gone, and only switching it off and on brought a group back
// (linrongbin16 on Discord, Claude Code). Its picker says so now, in a row
// that opens the agent's model list; a picker with magpie's models has no
// such row. Chromium and WebKit, wide and narrow, in every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const PICK = "Pick magpie's models…";
const WHY = "{agent}'s model list has none of them";
const own = [
  { value: "claude-haiku-5-5", label: "claude-haiku-5-5", group: "Claude Code", direct: "api.lingqu.io" },
  { value: "claude-sonnet-5", label: "claude-sonnet-5", group: "Claude Code", direct: "api.lingqu.io" },
];
const magpies = [
  { value: "group/minimax", ref: "group/minimax", label: "minimax", group: "Routing groups", note: "routing group · via magpie" },
  { value: "roxy/glm-5", ref: "roxy/glm-5", label: "glm-5", group: "Roxy", note: "Roxy · via magpie" },
];
const list = [
  { id: "group/minimax", name: "minimax", group: "Routing groups", hidden: true },
  { id: "roxy/glm-5", name: "glm-5", group: "Roxy", hidden: true },
];

function fixture(lang, none) {
  const asked = [];
  const state = {
    agents: [{ id: "claude", name: "Claude Code", path: "/test/.claude/settings.json", icon: "claude",
      fields: [{ key: "model", label: "model", value: "claude-haiku-5-5", options: none ? own : [...own, ...magpies] }],
      models: none ? { shown: 0, listed: 2 } : { shown: 2, listed: 2 } }],
    profiles: [], settings: { lang, theme: "light", guideHidden: true },
  };
  async function serve(route) {
    const req = route.request();
    const url = new URL(req.url());
    if (url.pathname.startsWith("/api/")) asked.push([req.method(), url.pathname]);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: state });
    if (url.pathname === "/api/agents/cli") return route.fulfill({ json: { agents: {}, pending: false } });
    if (url.pathname === "/api/agent-models/claude") return route.fulfill({ json: { models: list, only: true } });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await route.fulfill(body ? { body, contentType } : { status: 404, body: "" });
  }
  return { serve, asked };
}

const names = (page) => page.locator("#list li .v").allInnerTexts();

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1000, 440]) {
      test(`${engine} ${lang} ${width}px: a picker with none of magpie's models says so and opens the model list`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const none of [false, true]) {
          const page = await browser.newPage({ viewport: { width, height: 760 } });
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const fx = fixture(lang, none);
          await page.route("http://magpie.test/**", fx.serve);
          await page.goto("http://magpie.test/");
          await page.locator('#nav button[data-view="agents"]').click();
          await page.locator('#agents .row.agent[data-id="claude"]').waitFor();
          const field = page.locator('#agents .row.agent[data-id="claude"] [data-key="model"]').first();
          if (!(await field.isVisible())) await page.locator("#agents .ag-link").first().click();
          await field.click();
          await page.locator("#list li .v").first().waitFor();
          const [said, why] = await page.evaluate((k) => k.map((x) => t(x, { agent: "Claude Code" })), [PICK, WHY]);
          if (lang !== "en") assert.notDeepEqual([said, why], [PICK, WHY.replace("{agent}", "Claude Code")], "said in the page's language");
          const shown = await names(page);
          if (!none) {
            assert(!shown.includes(said), `no such row beside magpie's models: ${JSON.stringify(shown)}`);
            assert.deepEqual(errors, []);
            await page.close();
            continue;
          }
          const at = shown.indexOf(said);
          assert(at >= 0, `the row is there: ${JSON.stringify(shown)}`);
          assert(at < shown.indexOf("claude-sonnet-5"), "above the agent's own models");
          const row = page.locator("#list li", { hasText: said });
          assert.equal(await row.locator(".n").getAttribute("title"), why, "with why, whole on hover");

          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-none-of-magpies-picker.png`) });
          }
          // picked: the agent's model list opens, nothing is set
          await row.click();
          await page.locator(".am-pop:not(.leaving)").waitFor();
          assert(fx.asked.some(([m, p]) => m === "GET" && p === "/api/agent-models/claude"), "its list read");
          assert.deepEqual(fx.asked.filter(([, p]) => p === "/api/set" || p.startsWith("/api/agents/connect")), [], "nothing set or connected");
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-none-of-magpies-list.png`) });
          }
          assert.deepEqual(errors, [], "page runtime errors");
          await page.close();
        }
      });
    }
  }
}
