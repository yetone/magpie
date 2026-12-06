// Run with Node's test runner and Playwright on the module path; see README.md.
// Paseo hands each model in its Claude Code menu to the Claude Code on this
// computer, which answers /login for them until it is on magpie itself. So
// while Paseo is connected and Claude Code isn't (menuConnect in
// /api/state), the Paseo row says, in amber, to connect Claude Code first
// and why, and has a button that runs Claude Code's own connect. magpie
// never connects it for Paseo: nothing is posted until the button is
// clicked (BoYanZh on Discord). Every language, Chromium and WebKit, wide
// and narrow, the words whole.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function server(lang, { off }, posts) {
  let claudeOn = false;
  const agents = () => [{
    id: "paseo", name: "Paseo", path: "~/.paseo/config.json", icon: "generic", wired: true, menu: true, menuIn: "Claude Code", menuOff: off, menuConnect: claudeOn ? undefined : "claude",
    fields: [{ key: "provider", label: "provider", value: "magpie", options: [{ value: "magpie", label: "magpie", icon: "magpie", note: "every magpie model in Paseo's Claude model picker" }] }],
    models: { shown: 215, listed: 215, by: [{ name: "Routing groups", n: 4 }, { name: "DeepSeek", n: 211 }], names: ["Never stuck"] },
  }, {
    id: "claude", name: "Claude Code", path: "~/.claude/settings.json", icon: "claude", wired: claudeOn, source: "sub",
    fields: [{ key: "model", label: "model", value: claudeOn ? "magpie/ds/pro" : "", options: [{ value: "magpie/ds/pro", label: "DeepSeek Pro", ref: "ds/pro" }] }],
  }];
  const state = () => ({ agents: agents(), profiles: [], settings: { lang, theme: "light", guideHidden: true } });
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (req.method() === "POST" && url.pathname.startsWith("/api/agents/")) {
      posts.push(url.pathname);
      if (url.pathname === "/api/agents/connect/claude") claudeOn = true;
      return json({ ...state(), connected: { how: "set" } });
    }
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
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
  { name: "Claude on in Paseo, Claude Code not connected", off: false },
  { name: "Claude off in Paseo, Claude Code not connected", off: true },
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1000, 560]) {
      test(`${engine} ${lang} ${width}px: the Paseo row says to connect Claude Code first, and connects it on a click`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const c of cases) {
          const posts = [];
          const page = await browser.newPage({ viewport: { width, height: 800 } });
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, c, posts));
          await page.goto("http://magpie.test/");
          const row = page.locator('.row.agent[data-id="paseo"]');
          await row.waitFor();
          const tr = (s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]);
          const v = { n: 215, agent: "Paseo", menu: "Claude Code" };
          const want = c.off
            ? [await tr("{menu} is off in {agent} · turn it on there to use magpie's {n} models", v), await tr("connect {menu} to magpie too", v)]
            : [await tr("Connect {menu} to magpie first · until then the models in {agent}'s {menu} menu answer /login", v)];
          for (const w of want) assert.ok(!w.includes("{"), `${lang} left a slot: ${w}`);
          const en = c.off ? ["Claude Code is off in Paseo · turn it on there to use magpie's 215 models", "connect Claude Code to magpie too"] : ["Connect Claude Code to magpie first · until then the models in Paseo's Claude Code menu answer /login"];
          if (lang === "en") assert.deepEqual(want, en);
          else for (const i in want) assert.notEqual(want[i], en[i], `${lang} untranslated`);
          const line = row.locator(".ag-st").first();
          assert.equal(await line.locator(".ag-st-t").textContent(), want.join(" · "), c.name);
          // Claude on in Paseo: its menu has the models, which answer /login
          if (!c.off) assert.ok(want[0].includes("/login"), c.name);
          const go = line.locator("button");
          assert.equal(await go.count(), 1, c.name);
          assert.equal((await go.textContent()).trim(), await tr("Connect {agent}", { agent: "Claude Code" }), c.name);
          const look = await line.evaluate((l) => {
            const w = l.querySelector(".ag-st-t"), b = l.querySelector("button").getBoundingClientRect(), r = l.closest(".row").getBoundingClientRect();
            return { wait: l.classList.contains("wait"), cut: w.scrollWidth > w.clientWidth + 1, inRow: b.left >= r.left && b.right <= r.right + 0.5, overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth };
          });
          assert.deepEqual(look, { wait: true, cut: false, inRow: true, overflow: 0 }, c.name);
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await row.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `connect-claude-${engine}-${lang}-${width}-${c.off ? "off" : "on"}.png`) });
          }
          // shown, never acted on: Claude Code is connected only by the click
          assert.deepEqual(posts, [], c.name);
          await go.click();
          await page.waitForFunction(() => state.agents.find((a) => a.id === "claude")?.wired);
          assert.deepEqual(posts, ["/api/agents/connect/claude"], c.name);
          await line.locator("button").waitFor({ state: "detached" });
          const after = await row.locator(".ag-st").first().locator(".ag-st-t").textContent();
          assert.equal(after, await tr(c.off ? "{menu} is off in {agent} · turn it on there to use magpie's {n} models" : "Connected · {n} models in {agent}'s {menu} model menu", v), c.name);
          assert.equal(await row.locator(".ag-st").first().evaluate((l) => l.classList.contains("wait")), c.off, c.name);
          assert.deepEqual(errors, [], c.name);
          await page.close();
        }
      });
    }
  }
}
