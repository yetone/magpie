// Run with Node's test runner and Playwright on the module path; see README.md.
// canlee886 on X: GPT-6.3-Astra came into a ChatGPT subscription's list in
// a background fetch. Under Picked only it sat folded in "Show the other
// 4", and Fetch models again said "ChatGPT: 9 models · same as last time",
// so nothing told the user it was there. A model new to the user and not
// picked is drawn under Picked only, marked New, and Fetch models names it,
// whether this fetch or one before brought it. With no record yet of what
// the user has seen, what the vendor listed in the last week (recent) is
// new and the rest is not; a model a later read brings is new too. Picking
// it takes its mark off, and a Save makes every model seen. A provider
// with no recent models has none new. Every GUI language, Chromium and
// WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const PICKS = ["gpt-6.2-codex", "gpt-6.2", "gpt-6.1", "gpt-6", "gpt-5.5"];

function chatgpt(ids, chosen) {
  return {
    id: "codex", name: "ChatGPT", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
    models: ids.map((id) => ({ id, name: id === "gpt-6.3-astra" ? "GPT-6.3-Astra" : "", on: chosen.includes(id) })),
    chosen, fetched: new Date().toISOString(), recent: ["gpt-6.3-astra"],
    agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
    account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
  };
}
const relay = () => ({
  id: "relay", name: "Relay", icon: "generic", host: "relay.example.com", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: ["m1", "m2", "m3"].map((id) => ({ id, name: id, on: id === "m1" })), chosen: ["m1"], fetched: new Date().toISOString(),
  agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…aaa" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
});

function serve(lang, w) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const list = () => ({ providers: [chatgpt(w.ids, w.chosen), relay()], presets: [], excluded: [], gateway: { running: true, window: true } });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(list());
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/provider/models") {
      // the list as the read before had it: "same as last time"
      return json({ count: w.ids.length, change: { added: [], removed: [] }, provider: chatgpt(w.ids, w.chosen) });
    }
    if (url.pathname === "/api/provider/save") {
      w.saved = req.postDataJSON();
      w.chosen = w.saved.models;
      return json(list());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    test(`${engine} ${lang}: a model new to the user shows under Picked only, and Fetch models names it`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 900, height: 820 }, reducedMotion: "reduce" })).newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-provider-new-models.png`) });
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const w = { ids: ["gpt-6.2-codex", "gpt-6.2", "gpt-6.1", "gpt-6", "gpt-5.5", "gpt-5.5-mini", "gpt-5.4", "o4", "gpt-6.3-astra"], chosen: [...PICKS] };
      await page.route("**/*", serve(lang, w));
      const tr = (s, v = {}) => page.evaluate(([l, s, v]) => {
        const w = l === "en" ? s : I18N[l][s];
        return w && w.replace(/\{(\w+)\}/g, (_, k) => v[k]);
      }, [lang, s, v]);

      const editor = page.locator("#modal:not([hidden]) .editor");
      const open = async (name) => {
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: name }).first().click();
        await editor.locator(".mchips .mchip").first().waitFor();
        // newmodels.js can come in after the first draw, which then draws
        // again (modDrawing): read the chips once it has (a red on a loaded
        // mote read them before)
        await page.evaluate(async () => { for (let p; p !== modDrawing;) await (p = modDrawing); });
      };
      // each chip drawn, its id and whether it is picked (*) or marked new (+)
      const chips = () => editor.locator(".mchips .mchip.pick").evaluateAll((cs) => cs.map((c) => c.dataset.model + (c.classList.contains("on") ? "*" : "") + (c.querySelector(".badge.new") ? "+" : "")).sort());
      const rest = () => editor.locator(".mchips .mchips-rest").textContent();
      const fetched = async (want) => {
        await page.evaluate(() => { document.querySelector("#status").textContent = ""; });
        await editor.locator(".mfoot .fetch-models:not(.busy)").click();
        const head = await tr("{p}: {n} models", { p: "ChatGPT", n: w.ids.length });
        await page.waitForFunction((k) => document.querySelector("#status").textContent.includes(k), head);
        assert.equal(await page.locator("#status").textContent(), [head, ...want].join(" · "));
        await editor.locator(".mfoot .fetch-models:not(.busy)").waitFor();
      };
      // the first look: the list as seen, but for what the vendor listed this week
      await open("ChatGPT");
      const newWord = await tr("New");
      assert.ok(newWord && await tr("New: {models}", { models: "x" }) && await tr("New in the vendor's list since your last Save"), `the words have their ${lang}`);
      assert.equal(await editor.locator(".mserves .opt.on").getAttribute("data-serves"), "picked", "Picked only");
      assert.deepEqual(await chips(), [...PICKS.map((id) => id + "*"), "gpt-6.3-astra+"].sort(), "Astra drawn among the picks, marked new");
      assert.equal(await editor.locator('.mchip[data-model="gpt-6.3-astra"] .badge.new').textContent(), newWord);
      assert.match(await editor.locator('.mchip[data-model="gpt-6.3-astra"]').getAttribute("title"), new RegExp(await tr("New in the vendor's list since your last Save")));
      assert.equal(await rest(), await tr("Show the other {n}", { n: 3 }), "the other three, not Astra, folded");
      await fetched([await tr("New: {models}", { models: "GPT-6.3-Astra" })]);
      assert.deepEqual(await chips(), [...PICKS.map((id) => id + "*"), "gpt-6.3-astra+"].sort(), "still marked after the fetch");

      // a model a later read brings (a background fetch), with the record kept
      w.ids = [...w.ids, "gpt-6.4"];
      await open("ChatGPT");
      assert.deepEqual(await chips(), [...PICKS.map((id) => id + "*"), "gpt-6.3-astra+", "gpt-6.4+"].sort(), "both new ones drawn");
      await fetched([await tr("New: {models}", { models: "GPT-6.3-Astra, gpt-6.4" })]);

      // picked: its mark goes; the other stays new
      await editor.locator('.mchip[data-model="gpt-6.3-astra"]').click();
      await editor.locator('.mchip.on[data-model="gpt-6.3-astra"]').waitFor();
      assert.equal(await editor.locator('.mchip[data-model="gpt-6.3-astra"] .badge.new').count(), 0, "a pick isn't new");
      assert.equal(await editor.locator('.mchip[data-model="gpt-6.4"] .badge.new').count(), 1);

      // saved: every model seen; gpt-6.4 folds with the others, and Fetch
      // models says the list is as it was
      await editor.locator(".bar button.primary").click();
      await page.locator("#modal:not([hidden]) .editor").waitFor({ state: "detached" });
      // done once it says so (the record is kept as the Save resolves)
      const done = await tr("{name} saved", { name: "ChatGPT" });
      await page.waitForFunction((k) => document.querySelector("#status").textContent.includes(k), done);
      assert.deepEqual([...w.saved.models].sort(), [...PICKS, "gpt-6.3-astra"].sort(), "the pick saved");
      await open("ChatGPT");
      assert.deepEqual(await chips(), [...PICKS, "gpt-6.3-astra"].map((id) => id + "*").sort(), "none new after the Save: " + await page.evaluate(() => localStorage.getItem("magpie.modelsSeen")));
      assert.equal(await rest(), await tr("Show the other {n}", { n: 4 }));
      await fetched([await tr("same as last time")]);

      // a provider whose list has nothing recent: none new, nothing unfolded
      await open("Relay");
      assert.equal(await editor.locator(".mchips .badge.new").count(), 0, "a list with nothing recent has none new");
      assert.deepEqual(errors, []);
    });
  }
}
