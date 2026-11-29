// Run with Node's test runner and Playwright on the module path; see README.md.
// Antigravity CLI's subagents and swarm workers name only agy's own Gemini
// models, never one of magpie's (songlairui on X). Its subagent model is
// the opened row's Subagents line, as Pi's and Kimi Code's are, never a
// square of the row: there only while agy is on magpie (the field has
// options) or one is set. Unset, it says agy's own Gemini and that those
// run only where magpie serves them; a pick posts the model's id and
// Default posts "". The Routing page tells a moved and a kept pick in
// agy's name. English, Simplified and Traditional Chinese, Japanese and
// German, Chromium and WebKit, wide and narrow. All APIs and assets are
// intercepted; no backend or external network is used.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { value: "fake/m1", label: "M1", ref: "fake/m1", group: "Fake" },
  { value: "fake/m2", label: "M2", ref: "fake/m2", group: "Fake" },
];
const lead = "magpie/fake/m1";
const fresh = (wired = true) => ({
  agents: [{
    id: "agy", name: "Antigravity CLI", icon: "antigravity-color", path: "/home/u/.gemini/antigravity-cli/settings.json", wired,
    fields: [
      { key: "model", label: "model", value: wired ? lead : "", options: [{ value: lead, label: "M1", ref: "fake/m1", group: "Fake" }] },
      { key: "effort", label: "effort", value: "", options: wired ? [{ value: "" }, { value: "low" }, { value: "high" }] : [] },
      { key: "subagent", label: "subagent model", value: "", options: wired ? models : [] },
    ],
  }],
  profiles: [],
});

const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const seat = { id: "fake", provider: "fake", name: "Fake", who: "Test key", kind: "key", agent: "agy", model: "m2" };
const routes = [
  { id: 2, seq: 2, time: at(0), agent: "agy", model: "gemini-3.8-flash", provider: "fake", subagent: { asked: "gemini-3.8-flash", to: "fake/m2" },
    order: [seat], tries: [{ id: "fake", model: "m2", start: at(0), done: true, status: 200, ms: 900 }], done: true, status: 200, ms: 900, tokens: 1200 },
  { id: 1, seq: 1, time: at(1), agent: "agy", model: "gemini-3.8-flash", provider: "google", subagent: { asked: "gemini-3.8-flash", to: "fake/m2", kept: "it is disabled in magpie" },
    order: [{ ...seat, id: "google", provider: "google", name: "Google", model: "gemini-3.8-flash" }], tries: [{ id: "google", model: "gemini-3.8-flash", start: at(1), done: true, status: 200, ms: 900 }], done: true, status: 200, ms: 900, tokens: 1200 },
];

function server(lang, fixture) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ ...fixture.state, settings: { lang, theme: "light", guideHidden: true } });
    if (url.pathname === "/api/set") {
      const body = req.postDataJSON();
      fixture.sets.push(body);
      fixture.state = JSON.parse(JSON.stringify(fixture.state));
      fixture.state.agents.find((a) => a.id === body.agent).fields.find((f) => f.key === body.field).value = body.value;
      return json({ ...fixture.state, settings: { lang, theme: "light", guideHidden: true } });
    }
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") {
      const d = url.searchParams.get("day");
      return json({ cut: false, days: [{ day, requests: routes.length }], routes: d ? routes : [] });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// Expected reader-facing words, independent of the translation lookup.
const W = {
  en: { subagents: "Subagents", tag: "model", same: "agy's own Gemini",
    unset: "Antigravity CLI's subagents and swarm workers ask for its own Gemini models, which run only where magpie serves them",
    def: "Default", note: "each subagent on the model Antigravity CLI's lead asks for",
    moved: "Antigravity CLI requested a subagent on gemini-3.8-flash; magpie put it on fake/m2, the model set for its subagents.",
    kept: "Antigravity CLI requested a subagent on gemini-3.8-flash and it stayed there: its subagents are set to fake/m2, but it is disabled in magpie." },
  zh: { subagents: "子代理", tag: "模型", same: "agy 自带的 Gemini",
    unset: "Antigravity CLI 的子代理和 swarm 工作代理只会请求它自带的 Gemini 模型，只有 magpie 提供该模型时才能运行",
    def: "默认", note: "每个子代理都用 Antigravity CLI 主代理请求的模型",
    moved: "Antigravity CLI 请求了使用 gemini-3.8-flash 的子代理；magpie 将其改用 fake/m2，即为它的子代理设定的模型。",
    kept: "Antigravity CLI 请求了使用 gemini-3.8-flash 的子代理，并保留在该模型上：它的子代理设为 fake/m2，但该模型在 magpie 中已停用。" },
  "zh-TW": { subagents: "子代理", tag: "模型", same: "agy 內建的 Gemini",
    unset: "Antigravity CLI 的子代理和 swarm 工作代理只會請求它內建的 Gemini 模型，只有 magpie 提供該模型時才能執行",
    def: "預設", note: "每個子代理都用 Antigravity CLI 主代理請求的模型",
    moved: "Antigravity CLI 請求了使用 gemini-3.8-flash 的子代理；magpie 將其改用 fake/m2，即為它的子代理設定的模型。",
    kept: "Antigravity CLI 請求了使用 gemini-3.8-flash 的子代理，並保留在該模型上：它的子代理設為 fake/m2，但該模型在 magpie 中已停用。" },
  ja: { subagents: "サブエージェント", tag: "モデル", same: "agy 自身の Gemini",
    unset: "Antigravity CLI のサブエージェントと swarm のワーカーは自身の Gemini モデルしか要求せず、magpie がそのモデルを提供している場合にのみ動きます",
    def: "デフォルト", note: "各サブエージェントは Antigravity CLI のリードがリクエストしたモデルを使います",
    moved: "Antigravity CLI が gemini-3.8-flash のサブエージェントをリクエストしました。magpie はサブエージェント用に設定された fake/m2 に切り替えました。",
    kept: "Antigravity CLI が gemini-3.8-flash のサブエージェントをリクエストし、そのモデルのままになりました。サブエージェントは fake/m2 に設定されていますが、このモデルは magpie で無効になっています。" },
  de: { subagents: "Subagenten", tag: "Modell", same: "agys eigenes Gemini",
    unset: "Die Subagenten und Swarm-Worker von Antigravity CLI fordern nur dessen eigene Gemini-Modelle an, die nur laufen, wo magpie sie bereitstellt",
    def: "Standard", note: "jeder Subagent auf dem Modell, das der Haupt-Agent von Antigravity CLI anfordert",
    moved: "Antigravity CLI hat einen Subagent mit gemini-3.8-flash angefordert; magpie hat ihn auf fake/m2 gesetzt, das für seine Subagenten festgelegte Modell.",
    kept: "Antigravity CLI hat einen Subagent mit gemini-3.8-flash angefordert, und er blieb dort: Seine Subagenten sind auf fake/m2 gesetzt, aber es ist in magpie deaktiviert." },
};

const row = '.row.agent[data-id="agy"]';
const written = (page) => page.waitForResponse((r) => new URL(r.url()).pathname === "/api/set");
const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W);

for (const engine of engines) {
  for (const lang of langs) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: Antigravity CLI's Subagents line and routing story`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await browser.newPage({ viewport: { width, height: 760 } });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], fixture = { state: fresh(), sets: [] };
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, fixture));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-agy-subagent-model.png`) });
          }
          await browser.close();
        });
        await page.goto("http://magpie.test/");
        await page.locator(row).waitFor();
        assert.equal(await page.locator(`${row} .field.extra[data-key="subagent"]`).count(), 0, "no subagent square on the row");
        const link = page.locator(`${row} .ag-link`);
        await reach(page, link);
        await link.click();
        await page.locator(`${row} .ag-exp`).waitFor();
        await page.waitForFunction(() => !document.getAnimations().length);
        const line = page.locator(`${row} .ag-exp .ag-kv`, { has: page.locator(".ag-k", { hasText: w.subagents }) });
        assert.equal(await line.count(), 1, "one Subagents line");
        assert.equal(await page.locator(`${row} .field.extra[data-key="subagent"]`).count(), 0, "no square in the opened row either");
        const model = line.locator('[data-key="subagent"]');
        assert.equal(await model.count(), 1);
        assert.equal(await model.locator(":scope > .k").textContent(), w.tag, "the model said in words");
        assert.equal(await line.locator('[data-key^="subagent_"], .ag-pool').count(), 0, "no thinking or pool on agy's line");
        assert.equal(await model.locator(".v").textContent(), w.same);
        const unsetTitle = await model.getAttribute("title");
        assert.ok(unsetTitle.includes(w.same) && unsetTitle.includes(w.unset), unsetTitle);
        assert.equal(await model.getAttribute("aria-label"), unsetTitle);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        const box = await model.boundingBox();
        assert(box && box.x >= 0 && box.x + box.width <= width, JSON.stringify(box));

        await reach(page, model);
        const y = await page.evaluate(() => scrollY);
        await model.click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        assert.equal(await page.evaluate(() => scrollY), y, "opening the line's model does not scroll");
        assert.equal(await page.locator("#pop").evaluate((e) => e.classList.contains("model-picker")), true, "app's own model picker");
        assert.equal(await page.locator("select").count(), 0, "no native select");
        const first = await page.locator("#pop #list li").first().evaluate((e) => [e.querySelector(".v")?.textContent, e.querySelector(".n")?.textContent]);
        assert.deepEqual(first, [w.def, w.note], "translated Default first");
        const items = await page.locator("#pop #list li").allInnerTexts();
        for (const m of models) assert(items.some((s) => s.includes(m.label)), `${m.label} offered by magpie`);
        const pop = await page.locator("#pop").boundingBox();
        assert(pop && pop.x >= 0 && pop.x + pop.width <= width, JSON.stringify(pop));
        const left = await page.locator(`${row} .ag-exp [data-key="subagent"], #pop #list li`).evaluateAll((es) => es.flatMap((e) => [e, ...e.querySelectorAll("*")]).filter((e) => {
          const s = getComputedStyle(e);
          return parseFloat(s.borderLeftWidth) > 1 && s.borderLeftWidth !== s.borderRightWidth;
        }).length);
        assert.equal(left, 0, "no coloured left border on the line or picker rows");

        await page.locator("#pop #list li", { hasText: "M2" }).first().click();
        await page.waitForFunction((s) => document.querySelector(s)?.textContent === "M2", `${row} .ag-exp [data-key="subagent"] .v`);
        assert.deepEqual(fixture.sets, [{ agent: "agy", field: "subagent", value: "fake/m2" }], "a pick posts the model's id");
        const setTitle = await model.getAttribute("title");
        assert.ok(setTitle.includes("M2") && !setTitle.includes(w.unset), setTitle);
        assert.equal(await page.evaluate(() => scrollY), y, "picking does not scroll");

        await reach(page, model);
        await model.click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        await page.locator("#pop #list li").first().click();
        await page.waitForFunction((s) => document.querySelector(s)?.textContent !== "M2", `${row} .ag-exp [data-key="subagent"] .v`);
        assert.deepEqual(fixture.sets.at(-1), { agent: "agy", field: "subagent", value: "" }, "Default posts an empty value");
        assert.equal(await model.locator(".v").textContent(), w.same);

        fixture.state = fresh(false);
        await page.goto("http://magpie.test/");
        await page.locator(row).waitFor();
        assert.equal(await page.locator(`${row} [data-key="subagent"]`).count(), 0, "agy off magpie, with nothing to pick or set, has no square");

        for (const [i, said] of [[0, w.moved], [1, w.kept]]) {
          await page.goto("http://magpie.test/?view=routing");
          await page.locator(".rt-days .rt-day").nth(1).click();
          await page.locator(".rt-req").nth(1).waitFor();
          await page.locator(".rt-req").nth(i).evaluate((e) => e.click());
          await page.waitForFunction((i) => document.querySelectorAll(".rt-req")[i]?.getAttribute("aria-pressed") === "true", i);
          const story = await page.locator(".rt-steps").textContent();
          assert(story.includes(said), `agy ${i === 0 ? "moved" : "kept"} story: ${said}\nnot in\n${story}`);
          assert.equal(await page.locator(".rt-steps .aside", { hasText: said }).count(), 1, "one subagent aside");
          assert.equal(await page.locator(".rt-steps .kind").count(), 0, "agy has no Codex purpose tag");
          if (i === 1 && lang !== "en") assert(!story.includes("it is disabled in magpie"), "kept reason must be translated");
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
