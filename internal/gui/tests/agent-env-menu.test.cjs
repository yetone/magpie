// Run with Node's test runner and Playwright on the module path; see README.md.
// SecSummers on X: an environment variable for an agent, added from the
// Agents page. An agent the Library can give one (state's env) has "Add
// environment variable" in its row's menu, beside its own settings; one it
// can't has no such item. The item opens the Library on its Environment
// variables tab, even when another tab was left open, with a new
// variable's editor that has that agent alone picked, and Add posts
// env/save for it. Nothing new on the row itself. In Chromium and WebKit,
// in every language, in the window, at a narrow width and in the tray
// panel, with no sideways scroll. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/allen";
const libAgent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const lib = (env) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [libAgent("claude", "Claude Code"), libAgent("codex", "Codex"), libAgent("cursor", "Cursor")],
  instructions: { agents: [] }, servers: [], skills: [], foundServers: [], projects: [], foundSkills: [], problems: [],
  env,
  envAgents: [
    { id: "claude", file: `${HOME}/.claude/settings.json` },
    { id: "codex", file: `${HOME}/.codex/config.toml` },
    { id: "cursor", no: "Cursor has no environment settings magpie can write" },
  ],
});
const field = (value) => ({ key: "model", label: "model", value, options: [{ value, label: value, icon: "generic" }] });
const agents = [
  { id: "claude", name: "Claude Code", path: "~/.claude/settings.json", icon: "claude", wired: true, env: true, fields: [field("claude-sonnet-5")] },
  { id: "codex", name: "Codex", path: "~/.codex/config.toml", icon: "codex", wired: true, env: true, fields: [field("gpt-5.5")] },
  { id: "cursor", name: "Cursor", path: "~/.cursor/cli-config.json", icon: "cursor", wired: true, fields: [field("auto")] },
];

function server(lang, state, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents, profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(state.env));
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.endsWith("/reveal")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      if (what === "env/save") state.env = [...state.env.filter((x) => x.name !== body.old), body.env];
      return json({ ...lib(state.env), result: { changed: body.env?.agents || [] } });
    }
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll(".row-menu, .row-menu *, #modal .lib-envedit *")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "-" + Math.round(r.right));
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an agent's row menu adds a variable for it", async (t) => {
    const { I18N } = strings();
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const where of ["window", "narrow", "panel"]) {
        await t.test(`${lang} ${where}`, async () => {
          const w = (key) => (lang === "en" ? key : I18N[lang][key]);
          const word = w("Add environment variable");
          assert.equal(typeof word, "string", `${lang} has no "Add environment variable"`);
          const state = { env: [{ name: "HTTPS_PROXY", value: "http://127.0.0.1:7890", agents: ["claude"] }] };
          const posts = [], errors = [];
          const size = { window: { width: 1100, height: 760 }, narrow: { width: 640, height: 760 }, panel: { width: 360, height: 640 } }[where];
          const ctx = await browser.newContext({ viewport: size, reducedMotion: "reduce" });
          // another tab left open: the item still lands on the variables
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
          await page.route("**/*", server(lang, state, posts));
          await page.goto("http://magpie.test/" + (where === "panel" ? "?mode=panel" : ""));
          const row = (id) => page.locator(`.row.agent[data-id="${id}"]`);
          await row("codex").waitFor();
          const item = () => page.locator(".row-menu .rm-item", { hasText: word });

          // the row itself gains nothing
          assert.equal(await row("codex").getByText(word).count(), 0, "the row says it");

          // an agent the Library can't give one has no such item
          await row("cursor").click({ button: "right" });
          await page.locator(".row-menu").waitFor();
          assert.equal(await item().count(), 0, "Cursor's menu offers a variable");
          await page.keyboard.press("Escape");
          await page.waitForFunction(() => !document.querySelector(".row-menu"));

          await row("codex").click({ button: "right" });
          await item().waitFor();
          assert.deepEqual(await sideways(page), []);
          await item().click();

          // the Library, on its variables tab, with a new one's editor for Codex alone
          const ed = page.locator("#modal .lib-envedit");
          await ed.waitFor();
          assert.equal(await page.locator("#view-library").isHidden(), false, "the Library isn't shown");
          const on = await page.locator("#view-library .lib-tabs .opt.on").textContent();
          assert.ok(on.startsWith(w("Environment variables")), `the tab shown is ${on}`);
          const picked = await ed.locator(".lib-ag.on").evaluateAll((cs) => cs.map((c) => c.dataset.agent));
          assert.deepEqual(picked, ["codex"]);
          assert.deepEqual(await sideways(page), []);

          await ed.locator("input").first().fill("NO_PROXY");
          await ed.locator("input").nth(1).fill("localhost");
          await ed.getByRole("button", { name: w("Add"), exact: true }).click();
          for (let i = 0; i < 40 && !posts.length; i++) await page.waitForTimeout(50);
          assert.equal(posts.length, 1);
          assert.equal(posts[0].what, "env/save");
          assert.deepEqual(posts[0].body, { old: "", env: { name: "NO_PROXY", value: "localhost", agents: ["codex"] } });
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
