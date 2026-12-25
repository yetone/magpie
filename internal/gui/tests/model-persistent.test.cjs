// Run with Node's test runner and Playwright on the module path; see README.md.
// lmio07426558 on X, after v0.1.6375 ("没有持续这个选项"): a relay's
// GPT-6.3 Astra, on Responses and Anthropic's Messages with its API on
// Auto, showed 低 中 高 很高 最高 in Model settings and no 持续. The
// backend now lists persistent after max there (provider.ListedEfforts):
// the row ticks it with the rest, in the GUI's word for it, and unticking
// it saves the other five kept. In the "Not in its list" fold, ticking the
// list's levels back sets nothing. Every language, Chromium and WebKit,
// wide and narrow.
//
// MiPoNianYou on X: a custom provider's Astra had no 持续 and nowhere to
// give it one. A provider that may be given it by hand (persists) has it in
// the fold's levels for any model, and beside the levels of one whose own
// aren't known, where there is a Responses URL or the model is an Astra.
// It is greyed, saying "Responses only", while the model is asked on
// another API, and follows an API chosen on the same row before the Save.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { sheetIn, sheetDone } = require("./model-sheet.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const ASTRA = ["low", "medium", "high", "xhigh", "max", "persistent"];
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "", responses: "https://relay.example/v1", anthropic: "https://relay.example", catalog: "",
  models: [
    { id: "gpt-6.3-astra", name: "GPT-6.3 Astra", on: true, context: 922000, output: 128000, efforts: ASTRA, images: true },
  ],
  chosen: ["gpt-6.3-astra"], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…aaa" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true,
};

const FIVE = ASTRA.slice(0, 5);
const base = { icon: "generic", catalog: "", agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…aaa" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true };
const byHand = {
  ...base, id: "relay", name: "Relay", chat: "https://relay.example/v1", responses: "https://relay.example/v1", anthropic: "", speaks: ["chat", "responses"], persists: true,
  models: [
    { id: "house-day", name: "House Day", on: true, context: 922000, output: 128000, efforts: FIVE, images: true },
    { id: "house-plain", name: "House Plain", on: true, context: 922000, output: 128000, efforts: ASTRA, given: true, images: true },
  ],
  chosen: ["house-day", "house-plain"],
};
const chatOnly = {
  ...base, id: "chatonly", name: "Chat only", chat: "https://chat.example/v1", responses: "", anthropic: "", speaks: ["chat"], persists: true,
  models: [
    { id: "gpt-6.3-astra", name: "GPT-6.3 Astra", on: true, context: 922000, output: 128000, efforts: FIVE, images: true },
    { id: "house-other", name: "House Other", on: true, context: 922000, output: 128000, efforts: FIVE, images: true },
  ],
  chosen: ["gpt-6.3-astra", "house-other"],
};

function serve(lang, saves, providers = [relay]) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const list = { providers, presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(list);
    if (url.pathname === "/api/provider/save") { saves.push(req.postDataJSON()); return json(list); }
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const say = (page, lang, s) => page.evaluate(([l, s]) => (l === "en" ? s : I18N[l][s]), [lang, s]);
const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
const LIST_LEVELS = ["none", "minimal", "low", "medium", "high", "xhigh", "max"];
// the reporter's zh words, as the GUI says them
const ZH = ["低", "中", "高", "很高", "最高", "持续"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1200, 420]) {
      test(`${engine} ${lang} ${width}: Model settings offers a relay's GPT-6.3 Astra Persistent`, async (t) => {
        const browser = await launch(engine);
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], saves = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, saves));
        await page.goto("http://magpie.test/?view=providers");
        const L = {};
        for (const k of ["Model settings", "Not in its list", ...ASTRA]) {
          L[k] = await say(page, lang, k);
          assert.ok(L[k], `${k} has its ${lang}`);
        }
        await page.locator(".row.provider", { hasText: "Relay" }).click();
        const editor = page.locator("#modal:not([hidden]) .editor");
        await editor.getByRole("button", { name: L["Model settings"], exact: true }).click();
        await sheetIn(page);
        const row = editor.locator(".mnames:not([hidden]) .mname", { has: page.locator("code", { hasText: /^gpt-6\.3-astra$/ }) });
        const offered = row.locator(":scope > .mlevels");
        const words = await offered.locator("label.tick span").allTextContents();
        assert.deepEqual(words, ASTRA.map((l) => L[l]), "the six levels, Persistent last");
        if (lang === "zh") assert.deepEqual(words, ZH);
        const boxes = offered.locator("input[type=checkbox]");
        assert.deepEqual(await boxes.evaluateAll((bs) => bs.map((b) => b.checked)), ASTRA.map(() => true));
        const last = await offered.locator("label.tick").last().boundingBox();
        assert.ok(last.x >= 0 && last.x + last.width <= width + 0.5, `Persistent in the window: ${JSON.stringify(last)}`);

        // the fold: the list's levels ticked again set nothing
        const fold = row.locator("details.mmore");
        await fold.locator("summary").click();
        const box = (l) => fold.locator(".mlevels input[type=checkbox]").nth(LIST_LEVELS.indexOf(l));
        await box("low").click();
        await box("low").click();

        // Persistent unticked: the other five kept
        await boxes.nth(ASTRA.indexOf("persistent")).click();
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-model-persistent.png`) });
        }
        assert.deepEqual(saves, [], "nothing is sent before the Save");
        await sheetDone(page);
        await editor.locator(".bar button.primary").click();
        for (let i = 0; i < 100 && !saves.length; i++) await page.waitForTimeout(20);
        assert.equal(saves.length, 1);
        assert.deepEqual(saves[0].modelPrefs, { "gpt-6.3-astra": { efforts: ASTRA.slice(0, 5) } });
        assert.deepEqual(errors, []);
      });
    }
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1280, 420]) {
      test(`${engine} ${lang} ${width}: a model is given Persistent by hand, on Responses`, async (t) => {
        const browser = await launch(engine);
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], saves = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, saves, [byHand, chatOnly]));
        await page.goto("http://magpie.test/?view=providers");
        const L = {};
        for (const k of ["Model settings", "persistent", "Responses only", "Codex's day-long mode; other agents aren't offered it"]) {
          L[k] = await say(page, lang, k);
          assert.ok(L[k], `${k} has its ${lang}`);
        }
        const shot = async (name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.waitForTimeout(3000); // the sheet is in, and a Save's toast gone
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}.png`) });
        };
        const editor = page.locator("#modal:not([hidden]) .editor");
        const open = async (name) => {
          await page.locator(".row.provider", { hasText: name }).first().click();
          await editor.getByRole("button", { name: L["Model settings"], exact: true }).click();
          await sheetIn(page);
        };
        const row = (id) => editor.locator(".mnames:not([hidden]) .mname", { has: page.locator("code", { hasText: new RegExp(`^${id.replaceAll(".", "\\.")}$`) }) });
        const tickIn = (at) => at.locator("label.tick", { has: page.locator("span", { hasText: new RegExp(`^${L.persistent}$`) }) });
        // greyed or not, ticked or not, and what it says beside its name
        const stateOf = async (tk) => ({ can: await tk.locator("input").isEnabled(), on: await tk.locator("input").isChecked(), says: (await tk.locator(".hint").allTextContents()).join() });

        await open("Relay");
        const day = row("house-day"), fold = day.locator("details.mmore", { has: page.locator(".mlevels") });
        assert.equal(await tickIn(day.locator(":scope > .mlevels")).count(), 0, "nobody ticked it: the list's five levels");
        await fold.locator("summary").click();
        const given = tickIn(fold.locator(".mlevels"));
        assert.deepEqual(await stateOf(given), { can: true, on: false, says: "" });
        assert.equal(await given.getAttribute("title"), L["Codex's day-long mode; other agents aren't offered it"]);
        await given.click();
        assert.deepEqual(await stateOf(given), { can: true, on: true, says: "" });
        await given.scrollIntoViewIfNeeded();
        await shot("persistent-given");
        // asked on Chat, which can't say it, and back
        const api = (id) => day.locator(`.mapi .opt[data-api="${id}"]`);
        await api("chat").click();
        assert.deepEqual(await stateOf(given), { can: false, on: false, says: L["Responses only"] });
        const mid = (at) => at.evaluate((e) => { const r = e.getBoundingClientRect(); return r.top + r.height / 2; });
        assert.ok(Math.abs(await mid(given.locator("span").first()) - await mid(given.locator(".hint"))) < 1, "the words on one line");
        const box = await given.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width + 0.5, `in the window: ${JSON.stringify(box)}`);
        await api("responses").click();
        assert.deepEqual(await stateOf(given), { can: true, on: true, says: "" });
        // a model whose levels aren't known: in its own levels
        const plain = tickIn(row("house-plain").locator(":scope > .mlevels"));
        assert.deepEqual(await stateOf(plain), { can: true, on: false, says: "" });
        await plain.click();
        assert.deepEqual(await stateOf(plain), { can: true, on: true, says: "" });
        assert.deepEqual(saves, [], "nothing is sent before the Save");
        await sheetDone(page);
        await editor.locator(".bar button.primary").click();
        for (let i = 0; i < 100 && !saves.length; i++) await page.waitForTimeout(20);
        assert.equal(saves.length, 1);
        assert.deepEqual(saves[0].modelPrefs, { "house-day": { override: ASTRA, api: "responses" }, "house-plain": { efforts: ["persistent"] } });

        // a Chat address alone: greyed on an Astra, not there on another
        await editor.waitFor({ state: "hidden" }).catch(() => {});
        if (await editor.isVisible()) await page.keyboard.press("Escape");
        await open("Chat only");
        const astra = row("gpt-6.3-astra").locator("details.mmore", { has: page.locator(".mlevels") });
        await astra.locator("summary").click();
        assert.deepEqual(await stateOf(tickIn(astra)), { can: false, on: false, says: L["Responses only"] });
        await tickIn(astra).scrollIntoViewIfNeeded();
        await shot("persistent-chat-only");
        const other = row("house-other").locator("details.mmore", { has: page.locator(".mlevels") });
        await other.locator("summary").click();
        assert.equal(await tickIn(other).count(), 0);
        assert.deepEqual(errors, []);
      });
    }
  }
}
