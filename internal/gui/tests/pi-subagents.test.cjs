// Run with Node's test runner and Playwright on the module path; see README.md.
// Pi's subagents square is pi-subagents' subagents.defaultModel (yingxianyu
// on X): Pi has none of its own, so the square is there only when the
// extension is (the field has options) or a model is set, and a Pi without
// it has none. Unset it says "same as model", the parent session's model
// pi-subagents runs a subagent on; its picker opens on Same as model with
// the main model in the note, posts a model picked and "" for Same as
// model again. A click scrolls nothing and the row fits a narrow window,
// in every language, Chromium and WebKit. No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const models = [{ value: "magpie/v/glm", label: "GLM", ref: "v/glm" }, { value: "magpie/v/flash", label: "Flash", ref: "v/flash" }];
const piRow = (id, withExt) => ({
  id, name: "Pi", path: "/test/settings.json", icon: "pi", wired: true,
  fields: [
    { key: "model", label: "model", value: "magpie/v/glm", options: models },
    { key: "effort", label: "thinking", value: "", options: [{ value: "low" }, { value: "high" }] },
    { key: "subagent", label: "subagents", value: "", options: withExt ? models : [] },
  ],
});
const fresh = () => ({ agents: [piRow("pi", true), piRow("pi@wsl:Ubuntu", false)], profiles: [] });

function server(lang, sets) {
  let cur = fresh();
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ ...cur, settings: { lang, theme: "light" } });
    if (url.pathname === "/api/set") {
      const body = req.postDataJSON();
      sets.push(body);
      cur = JSON.parse(JSON.stringify(cur));
      cur.agents.find((a) => a.id === body.agent).fields.find((f) => f.key === body.field).value = body.value;
      return json({ ...cur, settings: { lang, theme: "light" } });
    }
    if (url.pathname === "/api/gateway/trace") return json({ mine: true, routes: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the words as i18n.js has them
const W = {
  en: { same: "subagents: same as model", set: "subagents: Flash", pick: "Same as model" },
  zh: { same: "子代理：同主模型", set: "子代理：Flash", pick: "同主模型" },
  "zh-TW": { same: "子代理：同主模型", set: "子代理：Flash", pick: "同主模型" },
  ja: { same: "サブエージェント：モデルと同じ", set: "サブエージェント：Flash", pick: "モデルと同じ" },
  de: { same: "Subagenten: wie Modell", set: "Subagenten: Flash", pick: "Wie Modell" },
};

const row = (id) => `.row.agent[data-id="${id}"]`;
const square = (id) => `${row(id)} .field.extra[data-key="subagent"]`;
const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W);

for (const engine of engines) {
  for (const lang of langs) {
    for (const width of [1100, 560]) {
      test(`${engine} ${lang} ${width}px: Pi's subagents square is pi-subagents' model`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await browser.newPage({ viewport: { width, height: 760 } });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], sets = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, sets));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-pi-subagents.png`) });
          }
          await browser.close();
        });
        await page.goto("http://magpie.test/");
        const open = async (id) => {
          const link = page.locator(`${row(id)} .ag-link`);
          if (await link.getAttribute("aria-expanded") !== "true") {
            await page.waitForFunction(() => !document.getAnimations().length);
            await reach(page, link);
            await link.click();
          }
          await page.locator(`${row(id)} .field[data-key="model"]`).first().waitFor();
          await page.waitForFunction(() => !document.getAnimations().length);
        };
        // without pi-subagents: nothing to pick, no square
        await open("pi@wsl:Ubuntu");
        assert.equal(await page.locator(square("pi@wsl:Ubuntu")).count(), 0, "a square for a Pi without pi-subagents");
        await open("pi");
        await page.locator(square("pi")).waitFor();
        await reach(page, page.locator(square("pi")));

        const sq = page.locator(square("pi"));
        assert.equal(await sq.getAttribute("aria-label"), w.same);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page scrolls sideways");

        const y = await page.evaluate(() => scrollY);
        await sq.click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        assert.equal(await page.evaluate(() => scrollY), y, "the click scrolled the page");
        const first = await page.locator("#pop #list li").first().innerText();
        assert(first.includes(w.pick) && first.includes("GLM"), first);
        const pop = await page.locator("#pop").boundingBox();
        assert(pop.x >= 0 && pop.x + pop.width <= width, JSON.stringify(pop));

        await page.locator("#pop #list li", { hasText: "Flash" }).first().click();
        await page.waitForFunction((s) => document.querySelector(s + ".set"), square("pi"));
        assert.deepEqual(sets, [{ agent: "pi", field: "subagent", value: "magpie/v/flash" }]);
        assert.equal(await sq.getAttribute("aria-label"), w.set);

        // Same as model takes it out again
        await sq.click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        await page.locator("#pop #list li").first().click();
        await page.waitForFunction((s) => !document.querySelector(s + ".set"), square("pi"));
        assert.deepEqual(sets.at(-1), { agent: "pi", field: "subagent", value: "" });
        assert.equal(await sq.getAttribute("aria-label"), w.same);
        assert.deepEqual(errors, []);
      });
    }
  }
}
