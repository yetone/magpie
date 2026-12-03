// Run with Node's test runner and Playwright on the module path; see README.md.
// ClinePass names a reply by its virtual model config. A config named
// for the model asked (vmc/cw-glm-53-fallbacks for glm-5.3, leon38998 on
// Discord, 12-03), kept unmarked by the gateway, shows no swap on the
// Routing page and a plain served name on the Usage page's Requests; one
// named for another model (vmc/cw-glm-53-flash-fallbacks for glm-5.3)
// reads as any swap does, the same on both pages: "served …", "likely
// another model". Who answered is the Upstream tag. English and Chinese;
// the API is faked. MAGPIE_ROUTE_ASSETS points at an older asset folder
// to watch it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTE_ASSETS || path.join(__dirname, "../assets"));
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const SAME = "vmc/cw-glm-53-fallbacks";
const FLASH = "vmc/cw-glm-53-flash-fallbacks";
const GLM = "cline-pass/glm-5.3";
const key = { id: "clinepass", provider: "clinepass", name: "ClinePass", kind: "provider", model: GLM };
const other = { id: "relay", provider: "relay", name: "Relay", kind: "provider", model: "gpt-5.5" };
// newest first: glm-5.3's own config, glm-5.3-flash's, another vendor's swap
const cases = [
  { k: key, model: GLM, served: SAME, swapped: false, upstream: "openai-compatible-private" },
  { k: key, model: GLM, served: FLASH, swapped: true, upstream: "openai-compatible-private" },
  { k: other, model: "gpt-5.5", served: "gpt-4o-mini", swapped: true },
];
const routes = cases.map((c, i) => ({
  id: 100 - i, seq: 100 - i, time: at(i), agent: "codex", model: c.k.id + "/" + c.model, provider: c.k.id,
  order: [c.k], tries: [{ id: c.k.id, model: c.model, start: at(i), done: true, status: 200, ms: 900, served: c.served, swapped: c.swapped, ...(c.upstream ? { upstream: c.upstream } : {}) }],
  done: true, status: 200, ms: 900, tokens: 1200, served: c.served, swapped: c.swapped,
}));
const ROWS = cases.slice(0, 2).map((c, i) => ({
  t: at(i), agent: "codex", agentName: "Codex", icon: "codex-color", provider: "clinepass", providerName: "ClinePass",
  req: "clinepass/" + c.model, model: c.model, served: c.served, swapped: c.swapped, upstream: c.upstream, in: 300, out: 40, ms: 2000, status: 200, rid: "gen-" + i, ep: "/backend-api/codex/responses → /v1/chat/completions",
}));

function serve(lang) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") {
      const d = url.searchParams.get("day");
      return json({ cut: false, days: [{ day, requests: routes.length }], routes: d ? routes : [] });
    }
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/requests") return json({ period: url.searchParams.get("period"), rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0, input: 300, output: 40, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, unpriced: 1, agents: [{ id: "codex", name: "Codex", icon: "codex-color" }] });
    if (url.pathname === "/api/usage/requests/content") return json({ found: false, why: "read" });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 1, errors: 0, input: 300, output: 40, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 1, cost: 0, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const want = {
  en: { tags: ["", "served " + FLASH, "served gpt-4o-mini"], swap: /likely another model/, upstream: "Upstream: openai-compatible-private" },
  zh: { tags: ["", "实际 " + FLASH, "实际 gpt-4o-mini"], swap: /很可能换成了别的模型/, upstream: "上游：openai-compatible-private" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a ClinePass config named for the model asked is no swap, another model's reads as one on both pages`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const context = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(20000); // room for a busy machine: a GUI suite beside it
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-cline-route.png`), fullPage: true });
        }
        await browser.close();
      });
      await page.goto("http://magpie.test/?view=routing");
      await page.locator(".rt-days .rt-day").nth(1).waitFor({ state: "visible", timeout: 15000 });
      await page.locator(".rt-days .rt-day").nth(1).click();
      await page.locator(".rt-req").nth(cases.length - 1).waitFor();
      const w = want[lang];

      const tags = await page.locator(".rt-req").evaluateAll((rows) => rows.map((r) => {
        const s = r.querySelector(".to .swap");
        return s ? [s.textContent, s.title] : ["", ""];
      }));
      assert.deepEqual(tags.map((x) => x[0]), w.tags);
      assert.match(tags[1][1], w.swap);
      assert.match(tags[2][1], w.swap);
      const ups = await page.locator(".rt-req").evaluateAll((rows) => rows.map((r) => r.querySelector(".to .upstream")?.textContent || ""));
      assert.deepEqual(ups, [w.upstream, w.upstream, ""]);

      // the story of the ClinePass swap says the same
      await page.locator(".rt-req").nth(1).click();
      const said = await page.waitForFunction((src) => {
        const li = document.querySelector(".rt-steps li.swap");
        return li && new RegExp(src).test(li.textContent) && li.textContent;
      }, w.swap.source).then((h) => h.jsonValue(), (e) => page.locator(".rt-steps li.swap").first().textContent().catch(() => String(e)));
      assert.match(said, w.swap);

      // the Usage page's Requests: the config named for the model asked is
      // plain, the other one amber with the Routing page's words
      await page.locator('[data-view="usage"]').first().click();
      await page.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
      await page.locator(".led tbody tr.led-row").nth(1).waitFor();
      const served = await page.locator(".led tbody tr.led-row").evaluateAll((rows, names) => rows.map((r) => {
        const cell = [...r.querySelectorAll(".model-value, .swap")].find((e) => names.includes(e.textContent));
        return cell ? [cell.textContent, cell.classList.contains("swap"), cell.title] : ["", false, ""];
      }), [SAME, FLASH]);
      assert.deepEqual(served.map((x) => x.slice(0, 2)), [[SAME, false], [FLASH, true]]);
      assert.equal(served[1][2], tags[1][1], "the Usage page says the Routing page's words");
      assert.deepEqual(errors, []);
    });
  }
}
