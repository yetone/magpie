// Run with Node's test runner and Playwright on the module path; see README.md.
// llama.cpp's llama-server is a local server with no key: a tile in the Add
// sheet with the llama.cpp mark (a mask of icons/llamacpp.svg, which loads)
// and its note in each language, whose editor offers http://localhost:9931
// (llama-server's port since v0.7.0) as the address and marks the key
// optional. Add with nothing typed keeps the preset's URLs; an address
// typed (its Docker image's 8080) moves Chat and Anthropic there, and no
// Responses is sent either way. English, Chinese (Simplified and
// Traditional), Japanese and German; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const presets = [
  { id: "ollama", name: "Ollama", icon: "ollama", kind: "local", chat: "http://localhost:11434/v1", noKey: true, note: "your local models", added: false },
  { id: "llamacpp", name: "llama.cpp", icon: "llamacpp", kind: "local", chat: "http://localhost:9931/v1", anthropic: "http://localhost:9931", noKey: true, note: "local server, port 9931 by default", added: false },
];
const note = { en: "local server, port 9931 by default", zh: "本地服务，默认端口 9931", "zh-TW": "本地伺服器，預設連接埠 9931", ja: "ローカルサーバー、既定のポートは 9931", de: "lokaler Server, standardmäßig Port 9931" };
const optional = { en: "optional for local servers", zh: "本地服务可不填", "zh-TW": "本地服務可不填", ja: "ローカルサーバーでは任意", de: "optional für lokale Server" };

// one provider already added, so the list is not the empty welcome
const base = {
  icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "qwen3", name: "Qwen3", on: true }], agents: [], fallback: [], headers: {},
  key: { set: false, masked: "", optional: true }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", searches: false, unredacted: false,
};
const home = { ...base, id: "ollama", name: "Ollama", icon: "ollama", preset: "ollama", host: "localhost:11434", chat: "http://localhost:11434/v1" };

function server(lang, saves) {
  const list = { providers: [home], presets, excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(list);
    if (url.pathname === "/api/provider/save") { saves.push(route.request().postDataJSON()); return json(list); }
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": llama.cpp is added at llama-server's port with no key", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(note)) {
      for (const width of [900, 440]) {
        await t.test(`${lang} ${width}`, async () => {
          const saves = [];
          const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, saves));
          await page.goto("http://magpie.test/?view=providers");
          await openAdd(page);
          const tile = page.locator("#addSheet .tile", { hasText: /llama\.cpp/ });
          assert.equal(await tile.count(), 1);
          const ic = tile.locator(".ic").first();
          assert.equal(await ic.getAttribute("data-icon"), "llamacpp");
          assert.match(await ic.locator(".mask").getAttribute("style"), /icons\/llamacpp\.svg/);
          assert.match(await tile.getAttribute("title"), new RegExp(note[lang].replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
          // a mask that fails to load turns its icon generic
          assert.ok(await page.evaluate(() => new Promise((done) => { const i = new Image(); i.onload = () => done(true); i.onerror = () => done(false); i.src = "icons/llamacpp.svg"; })), "icons/llamacpp.svg loads");
          assert.equal(await ic.evaluate((e) => e.classList.contains("generic")), false);
          await tile.click();
          const ed = page.locator(".editor");
          await ed.locator(".ehead b", { hasText: "llama.cpp" }).waitFor();
          const address = ed.locator("input.address");
          assert.equal(await address.getAttribute("placeholder"), "http://localhost:9931");
          const key = ed.locator("input[type=password]").first();
          assert.equal(await key.getAttribute("placeholder"), optional[lang]);
          // its Docker image and builds before v0.7.0 listen on 8080
          const port = width === 440 ? 8080 : 9931;
          if (port === 8080) await address.fill("localhost:8080");
          await ed.locator(".bar button").last().click();
          for (let i = 0; i < 50 && !saves.length; i++) await page.waitForTimeout(50);
          assert.equal(saves.length, 1);
          assert.equal(saves[0].preset, "llamacpp");
          if (port === 9931) {
            // nothing typed: the preset's own URLs, which the server fills in
            assert.ok(!saves[0].chat && !saves[0].anthropic, JSON.stringify(saves[0]));
          } else {
            assert.equal(saves[0].chat, `http://localhost:${port}/v1`);
            assert.equal(saves[0].anthropic, `http://localhost:${port}`);
          }
          assert.ok(!saves[0].responses, "no Responses: llama-server drops custom tools there");
          assert.ok(!saves[0].key, "no key");
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
