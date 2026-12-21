// Run with Node's test runner and Playwright on the module path; see README.md.
// A model's own note is set in the editor's Model settings (lixiaoshuang15
// on X): one line Claude Desktop's model menu shows under the model's name,
// sent to no model. Few set one, so it is under the model's Advanced fold,
// closed while the model has none and open while it has one. A saved one
// shows in its line; one typed is staged as
// modelPrefs[id].note on one line, which the Save sends; Escape puts back
// what it had; Restore default sends it empty. Every language, Chromium
// and WebKit, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { sheetIn, sheetDone } = require("./model-sheet.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example/v1", responses: "", anthropic: "", catalog: "",
  models: [
    { id: "deepseek-v4.1-flash", name: "DeepSeek V4.1 Flash", on: true, context: 1000000, output: 384000 },
    { id: "glm-5", name: "GLM-5", on: true, context: 200000, output: 128000, note: "For long refactors" },
  ],
  chosen: ["deepseek-v4.1-flash", "glm-5"], agents: [], fallback: [], headers: {}, 
  key: { set: true, masked: "sk-…aaa" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true,
};

function serve(lang, saves) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const list = { providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(list);
    if (url.pathname === "/api/provider/save") { saves.push(req.postDataJSON()); return json(list); }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const say = (page, lang, s) => page.evaluate(([l, s]) => (l === "en" ? s : I18N[l][s]), [lang, s]);
const tip = "Shown under {id} in Claude Desktop’s model menu, before what magpie says of it, from Desktop’s next start; never sent to a model";
const hint = "Shown in Claude Desktop’s model menu";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1200, 420]) {
      test(`${engine} ${lang} ${width}px: a model's own note is set in Model settings`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], saves = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, saves));
        await page.goto("http://magpie.test/?view=providers");
        const L = {};
        for (const k of ["Model settings", "Advanced", "Note", "System prompt", "Restore default", tip, hint]) {
          L[k] = await say(page, lang, k);
          assert.ok(L[k], `${k} has its ${lang}`);
        }
        await page.locator(".row.provider", { hasText: "Relay" }).click();
        const editor = page.locator("#modal:not([hidden]) .editor");
        await editor.getByRole("button", { name: L["Model settings"], exact: true }).click();
        await sheetIn(page);
        const names = editor.locator(".mnames:not([hidden])");
        const row = (id) => names.locator(".mname", { has: page.locator("code", { hasText: new RegExp(`^${id.replace(/\./g, "\\.")}$`) }) });
        const note = (id) => row(id).locator(".mnote input");
        const fold = (id) => row(id).locator("details.madv");

        // under Advanced: closed with no note, so the row reads light; open with one
        assert.equal(await fold("deepseek-v4.1-flash").locator("summary").textContent(), L["Advanced"]);
        assert.equal(await fold("deepseek-v4.1-flash").getAttribute("open"), null, "closed with no note");
        assert.ok(!(await note("deepseek-v4.1-flash").isVisible()), "the line is folded away with no note");
        assert.notEqual(await fold("glm-5").getAttribute("open"), null, "open with a note");
        await fold("deepseek-v4.1-flash").locator("summary").click();
        assert.ok(await note("deepseek-v4.1-flash").isVisible(), "opening Advanced shows the line");

        // a saved one shows; none is empty, with the hint; it says where it goes
        assert.equal(await row("glm-5").locator(".mnote span").textContent(), L["Note"]);
        assert.equal(await note("glm-5").inputValue(), "For long refactors");
        assert.equal(await note("deepseek-v4.1-flash").inputValue(), "");
        assert.equal(await note("deepseek-v4.1-flash").getAttribute("placeholder"), L[hint]);
        assert.equal(await row("deepseek-v4.1-flash").locator(".mnote").getAttribute("title"), L[tip].replace("{id}", "deepseek-v4.1-flash"));
        assert.ok(await row("glm-5").getByRole("button", { name: L["Restore default"], exact: true }).isVisible(), "a model with its own note can be restored");
        // a line of its own, the row's width, fitting in it, after the system prompt, before Restore default
        const r = await row("deepseek-v4.1-flash").boundingBox(), b = await row("deepseek-v4.1-flash").locator(".mnote").boundingBox();
        const i = await note("deepseek-v4.1-flash").boundingBox(), s = await row("deepseek-v4.1-flash").locator(".msys").boundingBox();
        assert.ok(b.x >= r.x - 0.5 && b.x + b.width <= r.x + r.width + 0.5, `the line fits its model row (${JSON.stringify([r, b])})`);
        assert.ok(b.width > r.width / 2 && i.width > 120, `the line takes the row's width (${JSON.stringify([r, b, i])})`);
        assert.ok(b.y >= s.y + s.height - 1, `the note comes after the system prompt (${JSON.stringify([b, s])})`);
        const rb = await row("glm-5").getByRole("button", { name: L["Restore default"], exact: true }).boundingBox();
        const nb = await row("glm-5").locator(".mnote").boundingBox();
        assert.ok(nb.y + nb.height <= rb.y + 1, `the note comes before Restore default (${JSON.stringify([nb, rb])})`);

        // typed over lines and spaces: staged on one line, unsaved shown, nothing sent yet; Enter keeps the editor open
        await note("deepseek-v4.1-flash").click();
        await page.keyboard.type("Cheap,   fast");
        await page.keyboard.press("Enter");
        assert.ok(await editor.isVisible(), "Enter in the line keeps the editor open");
        assert.ok(await row("deepseek-v4.1-flash").locator(".munsaved").isVisible(), "the row says unsaved");
        assert.equal(await note("deepseek-v4.1-flash").evaluate((i) => i.maxLength), 160);
        // Escape puts back what it had
        await note("glm-5").fill("Something else");
        await note("glm-5").press("Escape");
        assert.equal(await note("glm-5").inputValue(), "For long refactors");
        assert.deepEqual(saves, [], "nothing is sent before the Save");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-model-note.png`) });
        }
        await sheetDone(page);
        await editor.locator(".bar button.primary").click();
        for (let i = 0; i < 100 && !saves.length; i++) await page.waitForTimeout(20);
        assert.equal(saves.length, 1);
        assert.deepEqual(saves[0].modelPrefs, { "deepseek-v4.1-flash": { note: "Cheap, fast" } });

        // Restore default takes the model's own away
        await page.locator(".row.provider", { hasText: "Relay" }).click();
        if (!(await editor.locator(".mnames:not([hidden])").count())) await editor.getByRole("button", { name: L["Model settings"], exact: true }).click();
        await sheetIn(page);
        await row("glm-5").getByRole("button", { name: L["Restore default"], exact: true }).click();
        assert.equal(await note("glm-5").inputValue(), "");
        await sheetDone(page);
        await editor.locator(".bar button.primary").click();
        for (let i = 0; i < 100 && saves.length < 2; i++) await page.waitForTimeout(20);
        assert.equal(saves.length, 2);
        assert.deepEqual(saves[1].modelPrefs, { "glm-5": { note: "" } });
        assert.deepEqual(errors, []);
      });
    }
  }
}
