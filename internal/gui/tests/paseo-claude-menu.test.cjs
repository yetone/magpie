// Run with Node's test runner and Playwright on the module path; see README.md.
// magpie writes its models into Paseo's Claude Code menu alone
// (agents.providers.claude.additionalModels), so the Paseo row says that
// menu by name, never "Paseo's model menu". Where Paseo has Claude turned
// off, the row says so, in amber, and that it must be turned on there:
// magpie doesn't turn it on. Paseo's Codex lists what Codex itself does,
// so with Codex here and not connected the row points to it (BoYanZh,
// #9088: the row counted 215 models while Paseo's Codex menu had none).
// Every language, Chromium and WebKit, wide and narrow, the words whole.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function server(lang, { off, codex }) {
  const agents = [{
    id: "paseo", name: "Paseo", path: "~/.paseo/config.json", icon: "generic", wired: true, menu: true, menuIn: "Claude Code", menuOff: off,
    fields: [{ key: "provider", label: "provider", value: "magpie", options: [{ value: "magpie", label: "magpie", icon: "magpie", note: "every magpie model in Paseo's Claude model picker" }] }],
    models: { shown: 215, listed: 215, by: [{ name: "Routing groups", n: 4 }, { name: "DeepSeek", n: 211 }], names: ["Never stuck"] },
  }];
  if (codex) agents.push({
    id: "codex", name: "Codex", path: "~/.codex/config.toml", icon: "codex", wired: codex === "on",
    fields: [{ key: "model", label: "model", value: codex === "on" ? "magpie/ds/pro" : "gpt-5.5", options: [{ value: "magpie/ds/pro", label: "DeepSeek Pro", ref: "ds/pro" }] }],
  });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents, profiles: [], settings: { lang, theme: "light", guideHidden: true } });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await route.fulfill(body ? { body, contentType } : { status: 404, body: "" });
  };
}

const cases = [
  { name: "Claude on, Codex connected", off: false, codex: "on" },
  { name: "Claude on, no Codex here", off: false, codex: "" },
  { name: "Claude off, Codex not connected", off: true, codex: "off" },
  { name: "Claude on, Codex not connected", off: false, codex: "off" },
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1000, 560]) {
      test(`${engine} ${lang} ${width}px: the Paseo row says its models are in Claude Code's menu`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const c of cases) {
          const page = await browser.newPage({ viewport: { width, height: 800 } });
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, c));
          await page.goto("http://magpie.test/");
          const row = page.locator('.row.agent[data-id="paseo"]');
          await row.waitFor();
          const tr = (s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]);
          const v = { n: 215, agent: "Paseo", menu: "Claude Code" };
          const want = [await tr(c.off ? "{menu} is off in {agent} · turn it on there to use magpie's {n} models" : "Connected · {n} models in {agent}'s {menu} model menu", v)];
          if (c.codex === "off") want.push(await tr("for {other} in {agent}, connect {other}", { other: "Codex", agent: "Paseo" }));
          const line = row.locator(".ag-st").first();
          const words = line.locator(".ag-st-t");
          assert.equal(await words.textContent(), want.join(" · "), c.name);
          assert.ok(!want[0].includes("{"), `${lang} left a slot: ${want[0]}`);
          // the old words, which read as every menu in Paseo
          assert.ok(!(await row.textContent()).includes(await tr("Connected · {n} models in {agent}'s model menu", { n: 215, agent: "Paseo" })), c.name);
          const look = await line.evaluate((l) => {
            const w = l.querySelector(".ag-st-t");
            return { wait: l.classList.contains("wait"), cut: w.scrollWidth > w.clientWidth + 1, overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth };
          });
          assert.deepEqual(look, { wait: c.off, cut: false, overflow: 0 }, c.name);
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await row.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${c.off ? "off" : "on"}-${c.codex || "none"}.png`) });
          }
          assert.deepEqual(errors, [], c.name);
          await page.close();
        }
      });
    }
  }
}
