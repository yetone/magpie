// Run with Node's test runner and Playwright on the module path; see README.md.
// yuu_xin04 on X (0.1.6941): a skill's Remove said 「保存中…」 on the
// sheet's Remove button and in the status while it was on its way. A
// Library change now says what it does: a removal says Removing… (a
// skill's from its sheet, an MCP server's from its row's sheet), and a
// skill's Put back, which gives it back rather than removing it, keeps
// Saving…. The change is held at the fake API, so the words are read while
// it is on its way. In every language, in Chromium and WebKit, wide and
// narrow. No backend: the API is faked here. MAGPIE_ASSETS runs it against
// older assets.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const HOME = "/Users/yuu";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const lib = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers: st.servers, foundServers: [], projects: [], newSkills: [], checkDue: false,
  problems: [], skills: st.skills, foundSkills: [],
});

let I18N;
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

// a change waits at the API until the test lets it go (st.let)
function server(lang, st, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(st));
    if (url.pathname === "/api/library/mcp/check") return json({ servers: Object.fromEntries(req.postDataJSON().names.map((n) => [n, { state: "ok", tools: 2 }])) });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.endsWith("/reveal")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      await new Promise((r) => { st.let = r; });
      if (what === "skills/remove") st.skills = st.skills.filter((s) => s.name !== body.name);
      if (what === "servers/remove") st.servers = st.servers.filter((s) => s.name !== body.name);
      return json({ ...lib(st), result: { changed: ["claude"] } });
    }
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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a Library change says what it does while it is on its way", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [980, 400]) for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const st = {
          skills: [
            { name: "notes", kind: "", description: "Notes", agents: ["claude"], back: ["claude"] },
            { name: "mine", kind: "", description: "Made here", agents: ["claude"] },
          ],
          servers: [{ name: "exa", transport: "http", url: "https://mcp.exa.ai/mcp", agents: ["claude"] }],
        };
        const posts = [], errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", sessionStorage.getItem("tab") || "skills"); localStorage.setItem("magpie.skillPart", "library"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
        await page.route("**/*", server(lang, st, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        const sheet = page.locator("#modal .lib-editor");
        const status = page.locator("#status");

        // pressed in the sheet: while the change waits, the button pressed
        // and the status both say word; then the change lands
        const pending = async (button, what, word) => {
          const n = posts.length;
          await button.click();
          while (posts.length === n) await page.waitForTimeout(20);
          assert.equal(posts.at(-1).what, what);
          await page.waitForFunction(() => document.querySelector("#modal .lib-editor .bar button.saving"));
          assert.equal((await sheet.locator(".bar button.saving").textContent()).trim(), word, `${lang}: the pressed button`);
          assert.equal((await status.textContent()).trim(), word, `${lang}: the status`);
          st.let();
          await sheet.waitFor({ state: "detached" });
        };

        const row = (name) => v.locator(".lib-skill").filter({ has: page.locator(".name", { hasText: new RegExp("^" + name) }) });
        const trash = (name) => row(name).locator("button.lib-icon.danger");
        const ask = async (name) => {
          await row(name).hover();
          await trash(name).click();
          await sheet.waitFor();
          assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Remove {name}?", { name }));
        };

        // the reporter's case: a skill's Remove says Removing…, not Saving…
        await row("mine").waitFor();
        await ask("mine");
        await pending(sheet.locator(".bar button.primary"), "skills/remove", w("Removing…"));
        await row("mine").waitFor({ state: "detached" });
        assert.equal((await status.textContent()).trim(), w("{name} removed", { name: "mine" }));

        // Put back gives the skill back to its agents: it is not said as a removal
        await ask("notes");
        await pending(sheet.locator(".bar button.lib-putback"), "skills/remove", w("Saving…"));

        // a sibling: an MCP server's Remove, from its row's sheet
        await page.evaluate(() => sessionStorage.setItem("tab", "mcp"));
        await page.reload();
        await page.locator('button[data-view="library"]').click();
        const srow = v.locator(".lib-server").filter({ has: page.locator(".name", { hasText: /^exa/ }) });
        await srow.waitFor();
        await srow.hover();
        await srow.locator(".lib-rowacts .lib-icon.danger").click();
        await sheet.waitFor();
        await pending(sheet.locator(".bar button.primary"), "servers/remove", w("Removing…"));
        await srow.waitFor({ state: "detached" });

        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
