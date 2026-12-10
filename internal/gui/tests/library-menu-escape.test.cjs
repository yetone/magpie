// Run with Node's test runner and Playwright on the module path; see README.md.
// zhangwj9991 on X: in the Library's New subagent dialog, the model menu
// opened and Escape pressed closed the dialog and left the menu on the
// screen, over nothing; the same with its Effort menu and a hook's When it
// runs. The Library's Escape, on the document, came before the menu's.
// Now an open menu takes the first Escape alone (app.js menuEscape) and
// the dialog keeps its place; the second closes the dialog, as on the Mac.
// A dialog put away with a menu open (its Cancel, the backdrop, a close
// from code as leaving the page or a save does) takes the menu with it.
// In en, zh, zh-TW, ja and de on Chromium and WebKit. `MAGPIE_ASSETS`
// selects older assets to see it fail; `BROWSER` and `LANGS` narrow a run.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/wj";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const SUB_AGENTS = [
  { id: "claude", dir: `${HOME}/.claude/agents`, skills: true, mcp: true, effort: true },
  { id: "codex", dir: `${HOME}/.codex/agents`, model: true, effort: true },
];
const HOOK_AGENTS = [
  { id: "claude", file: `${HOME}/.claude/settings.json`, events: ["PreToolUse", "PostToolUse", "Notification", "Stop", "SessionStart"] },
  { id: "codex", file: `${HOME}/.codex/hooks.json`, events: ["PreToolUse", "PostToolUse", "Stop", "SessionStart"] },
];
const MODELS = [{ id: "openai/gpt-6-sol", name: "GPT-6 Sol", note: "OpenAI", provider: "openai", providerName: "OpenAI", efforts: ["low", "medium", "high"] }];
const lib = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers: [], skills: [], foundServers: [], projects: [], foundSkills: [], problems: [],
  hooks: [{ name: "bark", event: "Stop", matcher: "", command: "say done", agents: ["claude"] }], hookAgents: HOOK_AGENTS,
  subagents: [{ name: "reviewer", description: "Reviews a diff.", prompt: "You review code.", skills: [], mcp: [], agents: ["claude"], path: `${HOME}/.magpie/library/subagents/reviewer.md` }],
  subagentAgents: SUB_AGENTS, subagentModels: MODELS,
});

let I18N;
function tr(lang, key) {
  if (lang === "en") return key;
  assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
  return I18N[lang][key];
}

function server(lang, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib());
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST") { posts.push(url.pathname); return json(lib()); }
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

const settled = (page) => page.waitForFunction(() => !document.querySelector("#modal").getAnimations({ subtree: true }).length);
// every menu or popover on the screen: the app menu and the model picker
const menusShown = (page) => page.evaluate(() => [...document.querySelectorAll(".proto-menu, #pop:not([hidden])")].filter((e) => e.getClientRects().length).map((e) => e.id || e.className));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a menu in a Library dialog takes the first Escape, and goes with the dialog", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    // each picker the report names, in the dialog it is in
    const PICKERS = [
      ["Effort", "subagents", ".lib-subagentedit", "New subagent", ".lib-subagenteffort"],
      ["Model", "subagents", ".lib-subagentedit", "New subagent", ".lib-subagentmodel"],
      ["When it runs", "hooks", ".lib-hookedit", "New hook", ".lib-hookevent"],
    ];
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
      const w = (key) => tr(lang, key);
      for (const [what, tab, sel, title, anchor] of PICKERS) {
        // how the dialog goes: Escape twice (the first closes the menu
        // alone, its button focused, the dialog kept), or with the menu
        // open, by its Cancel, the backdrop, or from code (leaving the
        // page, a save's closeModal)
        for (const how of ["Escape", "Cancel", "backdrop", "code"]) {
          await t.test(`${lang} ${what} ${how}`, async (st) => {
            const posts = [], errors = [];
            const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
            st.after(() => ctx.close().catch(() => {}));
            await ctx.addInitScript((x) => { try { localStorage.setItem("magpie.libTab", x); } catch {} }, tab);
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            page.on("pageerror", (e) => errors.push(e.message));
            page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
            await page.route("**/*", server(lang, posts));
            await page.goto("http://magpie.test/");
            await page.locator('button[data-view="library"]').click();
            const v = page.locator("#view-library"), modal = page.locator("#modal");
            await v.locator(".after-list button").click();
            const ed = page.locator("#modal " + sel);
            await ed.waitFor();
            await settled(page);
            assert.equal((await ed.locator(".ehead b").textContent()).trim(), w(title));
            await ed.locator(anchor).click();
            await page.waitForFunction(() => [...document.querySelectorAll(".proto-menu, #pop:not([hidden])")].some((e) => e.getClientRects().length));
            if (how === "Escape") {
              await page.keyboard.press("Escape");
              await page.waitForTimeout(150);
              assert.deepEqual(await menusShown(page), [], "the menu stayed open on the first Escape");
              assert.equal(await modal.isHidden(), false, "the first Escape closed the dialog");
              assert.equal(await ed.locator(anchor).evaluate((b) => b === document.activeElement), true, "the menu's button lost the focus");
              await page.keyboard.press("Escape");
            } else if (how === "Cancel") await ed.locator(".bar button", { hasText: w("Cancel") }).click();
            else if (how === "backdrop") await page.mouse.click(4, 450);
            else await page.evaluate(() => closeModal());
            await modal.waitFor({ state: "hidden" });
            assert.deepEqual(await menusShown(page), [], "a menu left on the screen");
            assert.deepEqual(posts, []);
            assert.deepEqual(errors, []);
          });
        }
      }
    }
  });
}
