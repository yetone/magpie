// Run with Node's test runner and Playwright on the module path; see README.md.
// Hermes sets a model for each side task besides its chat model (`hermes
// model` › auxiliary models: Vision, Compression, … and Delegation), and
// magpie's Hermes row picked the chat model only (kawa_tsura on X). Each
// side task comes as a field keyed "aux:<task>": connected, the opened row
// has an Auxiliary models line folded under Advanced, shut until opened,
// with one line per task (its name in the reader's language, its model
// picker) in Hermes's own order, and no square of the row's own. A click
// opens the app's model picker with Default first, noted as putting back
// what Hermes had before magpie; a model picked is posted for that task
// alone, and the fold stays open through the redraw. No click scrolls the
// page. In every language, at a normal and a narrow width, in both engines.
// No backend: the API is faked here; MAGPIE_ASSETS selects older assets to
// see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const models = [{ value: "magpie/v/glm", label: "GLM", ref: "v/glm" }, { value: "magpie/v/flash", label: "Flash", ref: "v/flash" }];
// hermes_aux.go's hermesAuxSlots
const tasks = [
  ["vision", "Vision"], ["compression", "Compression"], ["approval", "Approval"], ["mcp", "MCP"], ["title_generation", "Title generation"],
  ["review", "Review"], ["memory_query_rewrite", "Memory query rewrite"], ["tts_audio_tags", "TTS audio tags"], ["voice_chat", "Voice chat"],
  ["triage_specifier", "Triage specifier"], ["kanban_decomposer", "Kanban decomposer"], ["profile_describer", "Profile describer"],
  ["curator", "Curator"], ["group_router", "Group router"], ["delegation", "Delegation"],
];
const fresh = () => ({
  agents: [{
    id: "hermes", name: "Hermes", path: "/test/.hermes/config.yaml", icon: "hermes", wired: true,
    fields: [
      { key: "model", label: "model", value: "magpie/v/glm", options: models },
      ...tasks.map(([k, label]) => ({ key: "aux:" + k, label, value: k === "vision" ? "google/gemini-3-flash" : "", quiet: true, options: models })),
    ],
  }],
  profiles: [],
});

function server(lang, sets) {
  let cur = fresh();
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { ...cur, settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/set") {
      const body = req.postDataJSON();
      sets.push(body);
      cur = JSON.parse(JSON.stringify(cur));
      cur.agents.find((a) => a.id === body.agent).fields.find((f) => f.key === body.field).value = body.value;
      return route.fulfill({ json: { ...cur, settings: { lang, theme: "light" } } });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/agents/cli") return route.fulfill({ json: { agents: {}, pending: false } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the words as i18n.js has them
const W = {
  en: { head: "Auxiliary models", adv: "Advanced", vision: "Vision", memory: "Memory query rewrite", delegation: "Delegation", def: "Default", note: "put back what Hermes had before magpie" },
  zh: { head: "辅助模型", adv: "高级", vision: "视觉", memory: "记忆查询改写", delegation: "委派", def: "默认", note: "还原 Hermes 接入 magpie 之前的设置" },
  "zh-TW": { head: "輔助模型", adv: "進階", vision: "視覺", memory: "記憶查詢改寫", delegation: "委派", def: "預設", note: "還原 Hermes 接入 magpie 之前的設定" },
  ja: { head: "補助モデル", adv: "詳細設定", vision: "画像認識", memory: "メモリ検索の書き換え", delegation: "委任", def: "デフォルト", note: "Hermes を magpie 接続前の設定に戻す" },
  de: { head: "Hilfsmodelle", adv: "Erweitert", vision: "Bilderkennung", memory: "Gedächtnisabfrage umschreiben", delegation: "Delegation", def: "Standard", note: "Stand von Hermes vor magpie wiederherstellen" },
};

const row = '.row.agent[data-id="hermes"]';

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(W)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: each Hermes side task picks its own model`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await browser.newPage({ viewport: { width, height: 800 } });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], sets = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, sets));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-hermes-aux.png`), fullPage: true });
          }
          await browser.close();
        });
        await page.goto("http://magpie.test/");
        await page.locator(row).waitFor();
        // no side task's picker in the row itself
        assert.equal(await page.locator(`${row} > * .field[data-key^="aux:"]`).count(), 0);

        await page.locator(`${row} .ag-link`).click();
        await page.locator(`${row} .ag-exp`).waitFor();
        // a line of its own, folded under Advanced and shut
        const fold = page.locator(`${row} .ag-exp details.ag-aux`);
        const k = fold.locator("xpath=ancestor::div[contains(@class,'ag-v')]/preceding-sibling::div[1]");
        assert.equal(await k.textContent(), w.head);
        assert.equal(await fold.locator("summary").textContent(), w.adv);
        assert.equal(await fold.evaluate((d) => d.open), false);
        assert.equal(await page.locator(`${row} .ag-exp .field[data-key^="aux:"]:visible`).count(), 0);

        const y0 = await page.evaluate(() => scrollY);
        await fold.locator("summary").click();
        assert.equal(await page.evaluate(() => scrollY), y0, "opening the fold scrolled the page");
        const keys = await fold.locator('.field.ag-pick[data-key^="aux:"]').evaluateAll((es) => es.map((e) => e.dataset.key));
        assert.deepEqual(keys, tasks.map(([k]) => "aux:" + k));
        const tier = (k) => fold.locator(`.field.ag-pick[data-key="aux:${k}"]`).locator("xpath=..").locator(".ag-tier");
        assert.equal(await tier("vision").textContent(), w.vision);
        assert.equal(await tier("delegation").textContent(), w.delegation);
        // the longest name reads whole, on two lines if short of room
        assert.ok(await tier("memory_query_rewrite").evaluate((e) => e.scrollWidth <= e.clientWidth && e.scrollHeight <= e.clientHeight), "Memory query rewrite is cut short");
        assert.equal(await tier("memory_query_rewrite").textContent(), w.memory);
        // the pickers line up beside the names, wide enough to read
        const boxes = await fold.locator('.field.ag-pick[data-key^="aux:"]').evaluateAll((es) => es.map((e) => e.getBoundingClientRect()).map((r) => [Math.round(r.left), r.width]));
        assert.equal(new Set(boxes.map(([l]) => l)).size, 1, JSON.stringify(boxes));
        assert.ok(boxes.every(([, wd]) => wd >= 140), JSON.stringify(boxes));
        // the user's own Vision model, as Hermes has it, its name said once
        assert.equal(await fold.locator('.field[data-key="aux:vision"] .v').textContent(), "google/gemini-3-flash");
        assert.equal(await fold.locator('.field[data-key="aux:vision"] .k:visible').count(), 0);
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the Agents view overflows");

        // the app's model picker, Default first, noted as putting back Hermes's own
        const pick = fold.locator('.field.ag-pick[data-key="aux:compression"]');
        const y = await page.evaluate(() => scrollY);
        await pick.click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        assert.equal(await page.evaluate(() => scrollY), y, "the click scrolled the page");
        assert.equal(await page.locator("#pop").evaluate((e) => e.classList.contains("model-picker")), true);
        const first = await page.locator("#pop #list li").first().innerText();
        assert.ok(first.includes(w.def) && first.includes(w.note), first);
        await page.locator("#pop #list li", { hasText: "Flash" }).first().click();
        // posted for Compression alone; the fold stays open through the redraw
        await page.waitForFunction(() => document.querySelector('.row.agent[data-id="hermes"] .ag-exp details.ag-aux .field[data-key="aux:compression"] .v')?.textContent === "Flash");
        assert.deepEqual(sets, [{ agent: "hermes", field: "aux:compression", value: "magpie/v/flash" }]);
        assert.equal(await page.locator(`${row} .ag-exp details.ag-aux`).evaluate((d) => d.open), true);
        assert.equal(await page.locator(`${row} .ag-exp details.ag-aux .field[data-key="aux:vision"] .v`).textContent(), "google/gemini-3-flash");
        assert.deepEqual(errors, []);
      });
    }
  }
}
