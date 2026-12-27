// Run with Node's test runner and Playwright on the module path; see README.md.
// Magnitude (github.com/magnitudedev/magnitude) is a local engine with no key
// on this computer that speaks Chat under /inference/v1 and Anthropic
// Messages under /inference/anthropic, and no Responses magpie offers: a tile
// under On this machine in the Add sheet with the Magnitude mark (a mask of
// icons/magnitude.svg, which loads) and its note in each language, whose
// editor offers http://localhost:10100 as the address and marks the key
// optional. Add with nothing typed keeps the preset's URLs; an address typed
// (another port) moves Chat and Anthropic there, keeping their /inference
// paths, and gives no Responses. English, Chinese (Simplified and
// Traditional), Japanese, German and Korean; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const presets = [
  { id: "ollama", name: "Ollama", icon: "ollama", kind: "local", chat: "http://localhost:11434/v1", noKey: true, note: "your local models", added: false },
  { id: "magnitude", name: "Magnitude", icon: "magnitude", kind: "local", chat: "http://localhost:10100/inference/v1", anthropic: "http://localhost:10100/inference/anthropic", noKey: true, note: "local server, port 10100 by default", added: false },
];
const note = { en: "local server, port 10100 by default", zh: "本地服务，默认端口 10100", "zh-TW": "本地伺服器，預設連接埠 10100", ja: "ローカルサーバー、既定のポートは 10100", de: "lokaler Server, standardmäßig Port 10100", ko: "로컬 서버, 기본 포트 10100" };
const optional = { en: "optional for local servers", zh: "本地服务可不填", "zh-TW": "本地服務可不填", ja: "ローカルサーバーでは任意", de: "optional für lokale Server", ko: "로컬 서버는 선택 사항" };
// the Add sheet's heading over the local servers
const section = { en: "On this machine", zh: "本机", "zh-TW": "本機", ja: "このマシン上", de: "Auf diesem Rechner", ko: "이 컴퓨터" };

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
  test(engine + ": Magnitude is added at its port with no key", async (t) => {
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
          const tile = page.locator("#addSheet .tile", { hasText: /Magnitude/ });
          assert.equal(await tile.count(), 1);
          // under On this machine, beside Ollama
          const grid = tile.locator("xpath=..");
          assert.equal(await grid.locator(".tile", { hasText: /Ollama/ }).count(), 1);
          assert.match(await grid.evaluate((g) => (g.previousElementSibling?.textContent || "")), new RegExp(section[lang]));
          const ic = tile.locator(".ic").first();
          assert.equal(await ic.getAttribute("data-icon"), "magnitude");
          assert.match(await ic.locator(".mask").getAttribute("style"), /icons\/magnitude\.svg/);
          assert.match(await tile.getAttribute("title"), new RegExp(note[lang].replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
          // a mask that fails to load turns its icon generic
          assert.ok(await page.evaluate(() => new Promise((done) => { const i = new Image(); i.onload = () => done(true); i.onerror = () => done(false); i.src = "icons/magnitude.svg"; })), "icons/magnitude.svg loads");
          assert.equal(await ic.evaluate((e) => e.classList.contains("generic")), false);
          await tile.click();
          const ed = page.locator(".editor");
          await ed.locator(".ehead b", { hasText: "Magnitude" }).waitFor();
          const address = ed.locator("input.address");
          assert.equal(await address.getAttribute("placeholder"), "http://localhost:10100");
          const key = ed.locator("input[type=password]").first();
          assert.equal(await key.getAttribute("placeholder"), optional[lang]);
          // another port, as `magnitude serve --port` sets it
          const port = width === 440 ? 10101 : 10100;
          if (port === 10101) await address.fill("localhost:10101");
          await ed.locator(".bar button").last().click();
          for (let i = 0; i < 50 && !saves.length; i++) await page.waitForTimeout(50);
          assert.equal(saves.length, 1);
          assert.equal(saves[0].preset, "magnitude");
          if (port === 10100) {
            // nothing typed: the preset's own URLs, which the server fills in
            assert.ok(!saves[0].chat && !saves[0].responses && !saves[0].anthropic, JSON.stringify(saves[0]));
          } else {
            assert.equal(saves[0].chat, `http://localhost:${port}/inference/v1`);
            assert.ok(!saves[0].responses, JSON.stringify(saves[0]));
            assert.equal(saves[0].anthropic, `http://localhost:${port}/inference/anthropic`);
          }
          assert.ok(!saves[0].key, "no key");
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
