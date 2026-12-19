// Run with Node's test runner and Playwright on the module path; see README.md.
// @Eternalfate__ on X: with every skill brought into the library from the
// agents, a skill's only way out was Put back, which gave it back to the
// agent it came from, so nothing took it off the computer. Each such
// skill now has the trash every skill has, and its sheet names the folder
// that goes: the one the import moved into the library, or its entry in
// ~/.agents/skills when the library only linked to it there, moved to the
// backups or, unticked, deleted; a folder elsewhere it linked to stays,
// with no tick. An agent's own skill by the name is said to stay. Remove
// sends skills/remove with delete, Put back (its own test,
// skill-put-back) without. A skill from anywhere else is as before. In
// every language, in Chromium and WebKit, wide and narrow. No backend:
// the API is faked here. MAGPIE_ASSETS runs it against older assets.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const HOME = "/Users/ef";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const skills = () => [
  { name: "notes", kind: "", description: "Notes", agents: ["claude", "codex"], back: ["claude", "codex"] },
  { name: "pdf", kind: "folder", description: "PDFs", source: `${HOME}/.agents/skills/pdf`, shared: `${HOME}/.agents/skills/pdf`, agents: ["claude"], back: ["claude"] },
  { name: "dev", kind: "folder", description: "Work in progress", source: `${HOME}/src/dev`, agents: ["claude"], back: ["claude"] },
  { name: "mine", kind: "", description: "Made here", agents: ["claude"] },
];
const lib = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex"), agent("goose", "Goose")],
  instructions: { agents: [] }, servers: [], foundServers: [], projects: [], newSkills: [], checkDue: false,
  // Goose has a notes of its own, which the library's isn't
  problems: st.skills.some((s) => s.name === "notes") ? [{ agent: "goose", what: "skill:notes", own: true, error: "Goose has a skill of its own called notes" }] : [],
  skills: st.skills, foundSkills: [],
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

function server(lang, st, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(st));
    if (url.pathname === "/api/library/skills/remove") {
      const body = req.postDataJSON();
      posts.push(body);
      st.skills = st.skills.filter((s) => s.name !== body.name);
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

// nothing in the sheet reaches past the window's edge
const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#modal .lib-editor, #modal .lib-editor .bar > *, #modal .lib-editor .lib-confirm, #modal .lib-keepbox")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a skill brought in from the agents is taken off the computer from its trash", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [980, 400]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const st = { skills: skills() };
        const posts = [], errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
        await page.route("**/*", server(lang, st, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const row = (name) => page.locator("#view-library .lib-skill").filter({ has: page.locator(".name", { hasText: new RegExp("^" + name) }) });
        await row("notes").waitFor();
        const sheet = page.locator("#modal .lib-editor");
        const lines = async () => (await sheet.locator(".lib-confirm").allTextContents()).map((s) => s.trim());
        const box = sheet.locator("label.lib-keepbox input[type=checkbox]");
        const trash = (name) => row(name).locator("button.lib-icon.danger");
        const ask = async (name) => {
          await row(name).hover();
          assert.equal(await trash(name).count(), 1, `${name} has no trash`);
          await trash(name).click();
          await sheet.waitFor();
          assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Remove {name}?", { name }));
        };
        const remove = async (name, body) => {
          const go = sheet.locator(".bar button.primary");
          assert.equal((await go.textContent()).trim(), w("Remove"));
          await go.click();
          await sheet.waitFor({ state: "detached" });
          assert.deepEqual(posts.at(-1), body);
          await row(name).waitFor({ state: "detached" });
          assert.equal((await page.locator("#status").textContent()).trim(), w("{name} removed", { name }));
        };
        const putBack = (agents) => w("Put back in {agents}", { agents });

        // the trash on every row: none is a Put back
        for (const n of ["notes", "pdf", "dev", "mine"]) {
          await row(n).hover();
          assert.equal(await trash(n).count(), 1, `${n} has no trash`);
          assert.equal(await row(n).locator("button.lib-putback").count(), 0);
        }

        // moved into the library: that folder goes, named; Goose's own stays
        await ask("notes");
        const notesAt = "~/.magpie/library/skills/notes";
        assert.deepEqual(await lines(), [
          w("It is taken out of every agent it was given to, and its folder, {path}, is moved to magpie's backups.", { path: notesAt }),
          w("{agents} keep their own skill by this name: it isn't the library's, and stays as it is.", { agents: "Goose" }),
        ]);
        assert.equal(await box.isChecked(), true);
        assert.equal((await sheet.locator(".bar button.lib-putback").textContent()).trim(), putBack("Claude Code, Codex"));
        assert.deepEqual(await sideways(page), [], `${lang} ${width}px`);
        await box.uncheck();
        assert.deepEqual(await lines(), [
          w("It is taken out of every agent it was given to, and its folder, {path}, is deleted, with no copy kept.", { path: notesAt }),
          w("{agents} keep their own skill by this name: it isn't the library's, and stays as it is.", { agents: "Goose" }),
        ]);
        await remove("notes", { name: "notes", delete: true, noBackup: true });

        // linked from ~/.agents/skills: its entry there is what goes (the
        // tick was left off last time, so it starts off)
        await ask("pdf");
        assert.equal(await box.isChecked(), false);
        await box.check();
        assert.deepEqual(await lines(), [
          w("It is taken out of every agent it was given to, and its folder, {path}, is moved to magpie's backups.", { path: "~/.agents/skills/pdf" }),
        ]);
        await remove("pdf", { name: "pdf", delete: true });

        // linked from a folder elsewhere: that folder stays, and nothing
        // is deleted, so no tick
        await ask("dev");
        assert.deepEqual(await lines(), [
          w("It is taken out of every agent it was given to. The folder it was linked from, {path}, stays where it is.", { path: "~/src/dev" }),
        ]);
        assert.equal(await box.count(), 0);
        assert.deepEqual(await sideways(page), [], `${lang} ${width}px`);
        await remove("dev", { name: "dev", delete: true });

        // one made here, never in an agent: as before, no Put back
        await ask("mine");
        assert.equal(await sheet.locator(".bar button.lib-putback").count(), 0);
        assert.deepEqual(await lines(), [w("It is taken out of every agent it was given to, and its folder is moved to magpie's backups.")]);
        await remove("mine", { name: "mine" });

        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
