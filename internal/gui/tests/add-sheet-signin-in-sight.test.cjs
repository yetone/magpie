// Run with Node's test runner and Playwright on the module path; see README.md.
// A subscription's tile in the Providers add sheet opens its sign-in under
// the last tile of its section. On a narrow window, or with enough plugins on
// any, that is out of sight, and the tile seemed to do nothing: the same
// fault as Add gateway key's (Yi_timeL on X), and as Sign in's on Plugins ›
// Installed (plugin-signin-scrolls.test.cjs). The press takes the reader to
// it: for Claude and ChatGPT, whose question is drawn once its script is in,
// and for a plugin's, drawn at once. Nothing moves when it is in sight
// already, nor on a redraw after the reader has gone back up. Without the
// script that does it (addfloat.js) the sign-in still opens. In every
// language, at 980 and 420px, Chromium and WebKit; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const V = "#view-providers";

const subs = Array.from({ length: 60 }, (_, i) => {
  const n = String(i).padStart(2, "0");
  return { id: `p${n}`, pid: `p${n}`, name: `Plugin ${n}`, icon: "generic", spec: `opencode-p${n}-auth`, signedIn: true, models: 2, methods: [{ type: "api", label: "API key" }] };
});
// a provider there already, so the sheet is opened by its button
const other = {
  id: "deepseek", name: "DeepSeek", icon: "deepseek", chat: "https://api.deepseek.com/v1", responses: "", anthropic: "", catalog: "", routing: "",
  models: [{ id: "deepseek-chat", name: "DeepSeek Chat", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  preset: "deepseek", key: { set: true, masked: "sk-…ab12" },
};

function server(lang) {
  const providers = { providers: [other], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: subs };
  const plugins = { plugins: subs.map((x) => ({ spec: x.spec, providers: [x.name], named: true, version: "0.1.0", moved: [] })), bun: true, bunVersion: "1.3.0", picker: false, mirror: false };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/plugins") return json(plugins);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a subscription's tile takes the reader to its sign-in", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const [width, height] of [[980, 640], [420, 640], [980, 2600]]) {
      await t.test(`${lang} ${width}×${height}`, async () => {
        const page = await (await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator("#providers .row[data-id]").first().waitFor();
        await page.locator("#addProvider").click();
        const top = () => page.locator(V).evaluate((v) => v.scrollTop);
        const settle = () => page.evaluate(() => new Promise((r) => setTimeout(r, 400)));
        const box = () => page.evaluate((v) => {
          const b = document.querySelector("#addSheet .signing");
          if (!b) return null;
          const r = b.getBoundingClientRect(), w = document.querySelector(v).getBoundingClientRect();
          return { whole: r.top >= w.top - 1 && r.bottom <= w.bottom + 1, words: b.innerText.trim().slice(0, 60), top: Math.round(r.top), bottom: Math.round(r.bottom), view: [Math.round(w.top), Math.round(w.bottom)] };
        }, V);
        const back = async () => {
          await page.mouse.move(width / 2, 300);
          for (let i = 0; i < 40 && await top(); i++) { await page.mouse.wheel(0, -600); await page.waitForTimeout(40); }
          assert.equal(await top(), 0, "the reader is back at the top");
        };
        await page.locator('#addSheet .tile[data-pick="Claude"]').waitFor();
        for (const [pick, has] of [["Claude", ".tt"], ["ChatGPT", ".tt"], ["Plugin 00", ".callback-form input"]]) {
          await back();
          // its name: a warning mark beside it has a press of its own
          await page.locator(`#addSheet .tile[data-pick="${pick}"] .nm > .n`).click();
          await page.waitForFunction(([pick, has]) => {
            const b = document.querySelector("#addSheet .signing");
            return b?.querySelector(has) && document.querySelector(`#addSheet .tile.on[data-pick="${pick}"]`);
          }, [pick, has]);
          await settle();
          const b = await box();
          assert(b?.whole, `${pick}: its sign-in is in sight: ${JSON.stringify(b)}`);
          // Claude's section is three rows at 980px, its sign-in in sight
          const near = height > 2000 || (width > 900 && pick !== "Plugin 00");
          if (near) assert.equal(await top(), 0, `${pick}: in sight already, nothing moves`);
          else assert((await top()) > 0, `${pick}: the page went down to it`);
          if (process.env.ARTIFACT_DIR) await page.screenshot({ path: `${process.env.ARTIFACT_DIR}/tile-${engine}-${lang}-${width}x${height}-${pick.replace(" ", "")}.png` });
          // gone back up, a redraw leaves the reader there
          await back();
          await page.evaluate(() => renderProviders());
          await settle();
          assert.equal(await top(), 0, `${pick}: a redraw moved the page`);
        }
        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }
    await t.test("addfloat.js not to be had: the sign-in opens all the same", async () => {
      const page = await (await browser.newContext({ viewport: { width: 980, height: 640 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", server("en"));
      await page.route("**/addfloat.js", (route) => route.fulfill({ status: 404, body: "" }));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator("#providers .row[data-id]").first().waitFor();
      await page.locator("#addProvider").click();
      await page.locator('#addSheet .tile[data-pick="Claude"] .nm > .n').click();
      await page.locator("#addSheet .signing .tt").waitFor();
      assert.equal(await page.evaluate(() => typeof window.signInSeen), "undefined");
      await page.context().close();
    });
  });
}
