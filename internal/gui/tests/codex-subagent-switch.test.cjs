// Run with Node's test runner and Playwright on the module path; see README.md.
// Codex's subagent switch and its subagent model go together (zhb10087 on
// X: "Open Codex with" sat between them, and nothing said whether the
// picker needs the switch). In Codex's settings the model's row comes
// right after the switch's. The picker works on its own: a ChatGPT
// account's model, or any model for a lead whose tasks go as text. Only a
// model of another provider's needs the switch for a GPT lead, whose task
// is sealed with it off (the gateway's codexSubagentPick), and only then
// does the row say so: switched on, or a ChatGPT account's model picked,
// the line is the plain one again. Both engines, wide and narrow, five
// languages and Korean; no backend, the API is faked here. MAGPIE_ASSETS
// selects older assets to see it fail; BROWSER and LANGS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, openAgentSettings, recordNavigationErrors } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const own = [{ value: "gpt-5.5", label: "GPT-5.5", ref: "openai/gpt-5.5" }];
const picks = [
  { value: "codex/gpt-6-astra", label: "GPT-6 Astra", note: "me@example.com · via magpie", group: "ChatGPT", ref: "codex/gpt-6-astra", icon: "openai", opens: true },
  { value: "deepseek/deepseek-v4.1-flash", label: "DeepSeek-V4.1-Flash", note: "DeepSeek · via magpie", group: "DeepSeek", ref: "deepseek/deepseek-v4.1-flash", icon: "deepseek" },
];

function server(lang, posts) {
  let settings = {
    lang, theme: "light", tray: "panel", compactAt: 200000, codexAgentsV1: false,
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [], titleModels: [], redactWords: [],
  };
  let agents = [{
    id: "codex", name: "Codex", path: "/test/config.toml", icon: "codex-color", wired: true,
    fields: [
      { key: "model", label: "model", value: "gpt-5.5", options: own },
      { key: "subagent_model", label: "subagent model", value: "deepseek/deepseek-v4.1-flash", options: picks },
    ],
  }];
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents, profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/set") {
      const body = req.postDataJSON();
      posts.push(body);
      agents = JSON.parse(JSON.stringify(agents));
      agents[0].fields.find((f) => f.key === body.field).value = body.value;
      return json({ agents, profiles: [], settings: { lang, theme: "light" } });
    }
    if (url.pathname === "/api/settings/codex-agents-v1") {
      const body = req.postDataJSON();
      posts.push(body);
      settings = { ...settings, codexAgentsV1: body.on };
      return json(settings);
    }
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try {
      await route.fulfill({ body: await fs.readFile(file), contentType });
    } catch {
      await route.fulfill({ status: 404, body: "" });
    }
  };
}

// the words as i18n.js has them
const W = {
  en: { set: "Every subagent runs on this model, even when the lead names another. Lead's pick lets the lead choose again.",
    needs: "A GPT lead's subagents run on it only with “Codex subagents on any model” on.", on: "On" },
  zh: { set: "所有子代理都使用此模型，主代理另行指定也不生效。选择「由主代理自选」可恢复由主代理选择。",
    needs: "主代理使用 GPT 模型时，需开启「Codex 子代理可用任意模型」，子代理才会使用此模型。", on: "开启" },
  "zh-TW": { set: "所有子代理都使用此模型，主代理另行指定也不生效。選擇「由主代理自選」可恢復由主代理選擇。",
    needs: "主代理使用 GPT 模型時，需開啟「Codex 子代理可用任意模型」，子代理才會使用此模型。", on: "開啟" },
  ja: { set: "リードが別のモデルを指定しても、すべてのサブエージェントがこのモデルで動きます。「リードが選ぶ」を選ぶと、選択をリードに戻します。",
    needs: "リードが GPT のときは、「Codex のサブエージェントで任意のモデル」をオンにしないと、サブエージェントはこのモデルを使いません。" },
  de: { set: "Alle Subagenten laufen auf diesem Modell, auch wenn der Haupt-Agent ein anderes nennt. „Wahl des Haupt-Agenten“ lässt ihn wieder wählen.",
    needs: "Bei einem GPT als Haupt-Agent laufen die Subagenten nur dann auf diesem Modell, wenn „Codex-Subagenten auf jedem Modell“ an ist." },
  ko: { set: "메인 에이전트가 다른 모델을 지정해도 모든 subagent가 이 모델로 실행돼요. '메인 에이전트가 선택'을 고르면 메인 에이전트가 다시 고를 수 있어요.",
    needs: "메인 에이전트가 GPT면 '모든 모델로 Codex Subagent 실행'을 켜야 subagent가 이 모델로 실행돼요." },
};

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(W);
const box = '.row.agent[data-id="codex"] .ag-prefs';
const line = (page) => page.locator("#codexSubagentModelRow .who .sub").textContent();

for (const engine of engines) {
  for (const lang of langs) {
    for (const width of [1100, 440]) {
      test(`${engine} ${lang} ${width}px: Codex's subagent model sits under its switch, and says when it needs it`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", server(lang, posts));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=agents");
        await openAgentSettings(page, "codex");

        // the model's row right after the switch's, nothing between
        const order = await page.locator(box).evaluate((b) => [...b.querySelectorAll(":scope [id$=Row]")].filter((r) => r.checkVisibility()).map((r) => r.id));
        const at = order.indexOf("codexAgentsV1Row");
        assert(at >= 0, order.join(" "));
        assert.equal(order[at + 1], "codexSubagentModelRow", order.join(" "));

        // switch off, another provider's model: the row says it needs it
        assert.equal(await line(page), w.set + " " + w.needs);
        assert.equal(await page.locator("#codexSubagentModelRow .who").getAttribute("title"), w.set + " " + w.needs);

        // switched on: the plain line
        await page.locator("#codexAgentsV1Segs .opt:not(.on)").click();
        await page.waitForFunction(() => document.querySelector("#codexAgentsV1Segs .opt.on") === document.querySelectorAll("#codexAgentsV1Segs .opt")[1]);
        assert.deepEqual(posts.at(-1), { on: true });
        await page.waitForFunction((s) => document.querySelector("#codexSubagentModelRow .who .sub").textContent === s, w.set);

        // off again, and a ChatGPT account's model: it needs no switch
        await page.locator("#codexAgentsV1Segs .opt:not(.on)").click();
        await page.waitForFunction((s) => document.querySelector("#codexSubagentModelRow .who .sub").textContent === s, w.set + " " + w.needs);
        assert.deepEqual(posts.at(-1), { on: false });
        await page.locator("#codexSubagentModelRow button").click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        await page.locator("#pop #list li", { hasText: "GPT-6 Astra" }).first().click();
        await page.locator("#codexSubagentModelRow button", { hasText: "GPT-6 Astra" }).waitFor();
        assert.deepEqual(posts.at(-1), { agent: "codex", field: "subagent_model", value: "codex/gpt-6-astra" });
        assert.equal(await line(page), w.set);

        // the rows fit, in every language
        assert(await page.locator(box).evaluate((b) => b.scrollWidth <= b.clientWidth + 1), `${lang} ${width}: the rows fit the opened row`);
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${lang} ${width}: no sideways scroll`);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator("#codexAgentsV1Row").scrollIntoViewIfNeeded();
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-codex-subagent-switch.png`) });
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
