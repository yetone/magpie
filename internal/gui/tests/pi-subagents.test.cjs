// Run with Node's test runner and Playwright on the module path; see README.md.
// Pi's subagents are pi-subagents' subagents.defaultModel and
// defaultThinking (yingxianyu on X: a tiny square no one found, and no way
// to set their effort). They are one Subagents line of the opened row, each
// control said in words (Model, Thinking), never squares of the row: there
// only when the extension is (the fields have options) or one is set, and a
// Pi without it has none. Unset, the model says "same as model", the parent
// session's model pi-subagents runs a subagent on; its picker opens on Same
// as model with the main model in the note. The thinking level is picked
// with or without a subagent model, and its title says which subagents it
// reaches. A pick a sync took off, its model no longer given to Pi (gone),
// marks the model and says which model waits, until a pick of the user's.
// A click scrolls nothing and the row fits a narrow window, in every
// language, Chromium and WebKit. No backend: the API is faked.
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
    { key: "subagent_effort", label: "subagent effort", value: "", options: withExt ? [{ value: "off" }, { value: "low" }, { value: "high" }] : [] },
  ],
});
const fresh = () => ({ agents: [piRow("pi", true), piRow("pi@wsl:Ubuntu", false)], profiles: [] });
// a pick on a model magpie stopped giving Pi, which the sync took off
// (piSubagentSynced): the subagents run on the lead's model meanwhile
const goneRow = () => {
  const a = piRow("pi", true);
  a.fields.find((f) => f.key === "subagent").gone = "magpie/v/old";
  return { agents: [a], profiles: [] };
};

function server(lang, sets, start = fresh) {
  let cur = start();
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
      const f = cur.agents.find((a) => a.id === body.agent).fields.find((f) => f.key === body.field);
      // a pick forgets the one taken off, as the field's Set does
      f.value = body.value;
      delete f.gone;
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
  en: { subagents: "Subagents", tags: ["model", "thinking"], same: "same as model", pick: "Same as model", effort: "subagent effort", unset: "each subagent's own level, else Pi's default", set: "for the subagents that name no level of their own", gone: "v/old isn't available now; the subagents use this until it is back" },
  zh: { subagents: "子代理", tags: ["模型", "思考"], same: "同主模型", pick: "同主模型", effort: "子代理推理强度", unset: "每个子代理用它自己设的强度，没设的用 Pi 的默认", set: "只用于没有自己设强度的子代理", gone: "v/old 现在不可用，子代理先用这个，等它恢复后自动换回" },
  "zh-TW": { subagents: "子代理", tags: ["模型", "思考"], same: "同主模型", pick: "同主模型", effort: "子代理推理強度", unset: "每個子代理用它自己設的強度，沒設的用 Pi 的預設", set: "只用於沒有自己設強度的子代理", gone: "v/old 現在無法使用，子代理先用這個，等它恢復後自動換回" },
  ja: { subagents: "サブエージェント", tags: ["モデル", "思考"], same: "モデルと同じ", pick: "モデルと同じ", effort: "サブエージェントの推論レベル", unset: "各サブエージェントは自身のレベル、未設定なら Pi の既定", set: "自身のレベルを持たないサブエージェントに使います", gone: "v/old は現在使えないため、戻るまでサブエージェントはこちらを使います" },
  de: { subagents: "Subagenten", tags: ["Modell", "Thinking"], same: "wie Modell", pick: "Wie Modell", effort: "Reasoning-Effort der Subagenten", unset: "jeder Subagent auf seiner eigenen Stufe, sonst auf Pis Standard", set: "für die Subagenten ohne eigene Stufe", gone: "v/old ist gerade nicht verfügbar; die Subagenten nutzen dies, bis es wieder da ist" },
};

const row = (id) => `.row.agent[data-id="${id}"]`;
const panel = (id) => `${row(id)} .ag-exp`;
const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W);

for (const engine of engines) {
  for (const lang of langs) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: Pi's subagents line is pi-subagents' model and thinking`, async (t) => {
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
          await page.locator(panel(id)).waitFor();
          await page.waitForFunction(() => !document.getAnimations().length);
        };
        const lineOf = (id) => page.locator(`${panel(id)} .ag-kv`, { has: page.locator(".ag-k", { hasText: w.subagents }) });
        // never a square of the row
        await page.locator(row("pi")).waitFor();
        for (const k of ["subagent", "subagent_effort"]) assert.equal(await page.locator(`${row("pi")} .field.extra[data-key="${k}"]`).count(), 0, k);
        // without pi-subagents: nothing to pick, no line
        await open("pi@wsl:Ubuntu");
        assert.equal(await lineOf("pi@wsl:Ubuntu").count(), 0, "a Subagents line for a Pi without pi-subagents");
        assert.equal(await page.locator(`${row("pi@wsl:Ubuntu")} [data-key^="subagent"]`).count(), 0);
        await open("pi");
        const line = lineOf("pi");
        assert.equal(await line.count(), 1);
        // Model, Thinking, each in words
        const keyed = () => Promise.all(["subagent", "subagent_effort"].map((k) => line.locator(`[data-key="${k}"] > .k`).textContent()));
        assert.deepEqual(await keyed(), w.tags);
        const model = line.locator('[data-key="subagent"]'), eff = line.locator('[data-key="subagent_effort"]');
        assert.equal(await model.locator(".v").textContent(), w.same);
        assert.ok((await model.getAttribute("aria-label")).includes(w.same), await model.getAttribute("aria-label"));
        // the level is picked with no subagent model: pi-subagents takes it alone
        assert.ok(!(await eff.isDisabled()), "Pi's subagent thinking held behind a model");
        const said = await eff.getAttribute("aria-label");
        assert.ok(said.includes(w.effort) && said.includes(w.unset), said);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page scrolls sideways");

        await reach(page, model);
        const y = await page.evaluate(() => scrollY);
        await model.click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        assert.equal(await page.evaluate(() => scrollY), y, "the click scrolled the page");
        const first = await page.locator("#pop #list li").first().innerText();
        assert(first.includes(w.pick) && first.includes("GLM"), first);
        const pop = await page.locator("#pop").boundingBox();
        assert(pop.x >= 0 && pop.x + pop.width <= width, JSON.stringify(pop));
        await page.locator("#pop #list li", { hasText: "Flash" }).first().click();
        await page.waitForFunction((s) => document.querySelector(s)?.textContent === "Flash", `${panel("pi")} [data-key="subagent"] .v`);
        assert.deepEqual(sets, [{ agent: "pi", field: "subagent", value: "magpie/v/flash" }]);

        // a level: the title says which subagents it reaches
        const high = await page.evaluate(() => effortName({ value: "high" }));
        await reach(page, eff);
        const y2 = await page.evaluate(() => scrollY);
        await eff.click();
        await page.locator("#pop.effort-picker:not([hidden])").waitFor();
        assert.equal(await page.evaluate(() => scrollY), y2, "the click scrolled the page");
        // Pi's levels, the last of them high
        await page.locator("#effortRange").evaluate((r) => {
          r.value = String(document.querySelectorAll("#effortTicks i").length - 1);
          r.dispatchEvent(new Event("input", { bubbles: true }));
          r.dispatchEvent(new Event("change", { bubbles: true }));
        });
        await page.waitForFunction((v) => document.querySelector('.row.agent[data-id="pi"] .ag-exp [data-key="subagent_effort"] .v')?.textContent === v, high);
        assert.deepEqual(sets.at(-1), { agent: "pi", field: "subagent_effort", value: "high" });
        const now = await eff.getAttribute("aria-label");
        assert.ok(now.includes(high) && now.includes(w.set), now);
        assert.deepEqual(await keyed(), w.tags);
        await page.keyboard.press("Escape");
        await page.locator("#pop").waitFor({ state: "hidden" });

        // Same as model takes the model out again, the level stays
        await reach(page, model);
        await model.click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        await page.locator("#pop #list li").first().click();
        await page.waitForFunction((s) => document.querySelector(s)?.textContent !== "Flash", `${panel("pi")} [data-key="subagent"] .v`);
        assert.deepEqual(sets.at(-1), { agent: "pi", field: "subagent", value: "" });
        assert.equal(await model.locator(".v").textContent(), w.same);
        assert.ok(!(await eff.isDisabled()));
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page scrolls sideways");
        assert.deepEqual(errors, []);
      });
    }
  }
}

for (const engine of engines) {
  for (const lang of langs) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: Pi's subagents line says a pick taken off for a gone model`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await browser.newPage({ viewport: { width, height: 760 } });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], sets = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, sets, goneRow));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-pi-subagents-gone.png`) });
          }
          await browser.close();
        });
        await page.goto("http://magpie.test/");
        const link = page.locator(`${row("pi")} .ag-link`);
        await page.waitForFunction(() => !document.getAnimations().length);
        await reach(page, link);
        await link.click();
        await page.locator(panel("pi")).waitFor();
        await page.waitForFunction(() => !document.getAnimations().length);
        const model = page.locator(`${panel("pi")} .ag-kv [data-key="subagent"]`);
        // on the lead's model meanwhile, and saying which pick waits
        assert.equal(await model.locator(".v").textContent(), w.same);
        assert.equal(await model.evaluate((b) => b.classList.contains("gone")), true, "no mark on the line");
        const said = await model.getAttribute("aria-label");
        assert.ok(said.includes(w.gone) && said.includes(w.same), said);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page scrolls sideways");
        // a pick of the user's since is the one that holds: the mark goes
        await reach(page, model);
        await model.click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        await page.locator("#pop #list li", { hasText: "Flash" }).first().click();
        await page.waitForFunction((s) => document.querySelector(s)?.textContent === "Flash", `${panel("pi")} [data-key="subagent"] .v`);
        assert.deepEqual(sets, [{ agent: "pi", field: "subagent", value: "magpie/v/flash" }]);
        assert.equal(await model.evaluate((b) => b.classList.contains("gone")), false, "the mark outlived the pick");
        assert.ok(!(await model.getAttribute("aria-label")).includes(w.gone));
        assert.deepEqual(errors, []);
      });
    }
  }
}
