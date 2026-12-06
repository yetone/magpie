// The Library's tabs for what only some agents read (hooks, environment
// variables, subagents, slash commands, rules) show while an agent here can
// be given it, the library has some of it, or a project's agent takes it,
// and come back once such an agent is here (gizmo_ds on X: much of the
// Library's list is for certain agents). In the page's strip and the
// sidebar's list alike. Chromium and WebKit, every language, wide and
// narrow; no backend, the API is faked here.
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/aimer";
const agent = (id, name, more) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json`, ...more });
const SOME = ["hooks", "env", "subagents", "commands", "rules"];
const EVERY = ["instructions", "memory", "mcp", "skills"];
const OTHERS = ["plugins", "rtk", "bili", "ctxmode"];

// what /api/library says of these agents: Goose takes none of the five
// (hooks, variables and rules each say why; subagents and slash commands
// leave it out), Claude Code takes all five
function library(agents, own = {}) {
  const ids = agents.map((a) => a.id);
  const takes = (id) => id === "claude";
  const no = (what) => (id) => takes(id) ? { id } : { id, no: `${id} has no ${what} magpie can write` };
  return {
    dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
    agents,
    instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], foundHooks: [],
    skills: [], servers: [], plugins: [],
    hooks: [], env: [], subagents: [], commands: [], rules: [],
    hookAgents: ids.map(no("hooks")),
    envAgents: ids.map(no("environment settings")),
    subagentAgents: ids.filter(takes).map((id) => ({ id })),
    commandAgents: ids.filter(takes).map((id) => ({ id })),
    ruleAgents: ids.map(no("rules")),
    ...own,
  };
}

let LIB;
function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(LIB);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { url: "http://127.0.0.1:3425", running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the strip's tabs, by id, and the sidebar's rows, by name
const strip = (page) => page.locator("#view-library .lib-tabs > button:not([hidden])").evaluateAll((bs) => bs.map((b) => b.dataset.seg));
const stripNames = (page) => page.locator("#view-library .lib-tabs > button:not([hidden])").evaluateAll((bs) => bs.map((b) => b.textContent.trim().split(" · ")[0]));
const side = (page) => page.locator("#side .nav-sub:not(.leaving) .nav-s").evaluateAll((ss) => ss.map((s) => s.textContent.trim()));
const sameSet = (a, b) => assert.deepEqual([...a].sort(), [...b].sort());
// a row's name, its count left off ("Rules1", "Rules · 1")
const bare = (names) => names.map((n) => n.replace(/[\s·]*\d+$/, ""));

const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const WIDTHS = (process.env.WIDTHS || "1100,420").split(",").map(Number);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Library's tabs for some agents show only with one of them`, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, width, tab = "instructions") => {
      const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      // wide, the sidebar's list; narrow, the strip over the page
      await context.addInitScript(([tab, layout]) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.navLayout", layout); } catch {} }, [tab, width < 700 ? "top" : "side"]);
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang));
      await page.goto("http://magpie.test/");
      await page.waitForSelector("#nav button.on");
      await page.locator('#nav button[data-view="library"]').click();
      await page.locator("#view-library .lib-tabs > button").first().waitFor({ state: "attached" });
      await page.waitForFunction(() => !document.querySelector("#view-library .lib-skel"));
      return { page, context, errors };
    };
    // the sidebar lists what the strip holds, where the window has one
    const sideMatches = async (page, width) => {
      if (width < 700) return;
      const want = await stripNames(page);
      await page.waitForFunction((n) => document.querySelectorAll("#side .nav-sub:not(.leaving) .nav-s").length === n, want.length);
      sameSet(bare(await side(page)), bare(want));
    };

    for (const lang of LANGS) for (const width of WIDTHS) await t.test(`${lang} ${width}px`, async () => {
      // no agent here takes any of the five: none of their tabs, the rest as before
      LIB = library([agent("goose", "Goose")]);
      const { page, context, errors } = await open(lang, width, "rules");
      t.after(() => context.close());
      await page.waitForFunction(() => !document.querySelector('#view-library .lib-tabs > button[data-seg="hooks"]'));
      sameSet(await strip(page), [...EVERY, ...OTHERS]);
      // the tab last picked was Rules: the page opens on its first tab instead
      assert.equal(await page.locator("#view-library .lib-tabs > button.on").getAttribute("data-seg"), "instructions");
      await sideMatches(page, width);
      // no sideways scroll at this width
      const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      assert.ok(over <= 0, "no sideways scroll: " + over);

      // Claude Code installed: all five come back, with nothing reloaded
      LIB = library([agent("goose", "Goose"), agent("claude", "Claude Code")]);
      await page.evaluate(() => window.dispatchEvent(new Event("focus")));
      await page.waitForFunction(() => document.querySelector('#view-library .lib-tabs > button[data-seg="rules"]'));
      sameSet(await strip(page), [...EVERY, ...SOME, ...OTHERS]);
      await sideMatches(page, width);
      // and a tab of the five opens
      if (width < 700) await page.locator('#view-library .lib-tabs > button[data-seg="hooks"]').click();
      else {
        const name = (await stripNames(page))[(await strip(page)).indexOf("hooks")];
        await page.locator("#side .nav-sub:not(.leaving) .nav-s").filter({ hasText: name }).first().click();
      }
      await page.waitForFunction(() => document.querySelector("#view-library .lib-tabs > button.on")?.dataset.seg === "hooks");
      assert.deepEqual(errors, []);
    });

    await t.test("what the library holds keeps its tab", async () => {
      LIB = library([agent("goose", "Goose")], { rules: [{ name: "style", body: "Use tabs.", agents: [] }], env: [{ name: "HTTPS_PROXY", value: "http://127.0.0.1:7890", agents: [] }] });
      const { page, context, errors } = await open("en", 1100);
      t.after(() => context.close());
      await page.waitForFunction(() => document.querySelector('#view-library .lib-tabs > button[data-seg="rules"]'));
      sameSet(await strip(page), [...EVERY, "env", "rules", ...OTHERS]);
      await sideMatches(page, 1100);
      assert.deepEqual(errors, []);
    });

    await t.test("an agent that takes project hooks, or one that runs its own, keeps Hooks", async () => {
      LIB = library([agent("goose", "Goose"), agent("agy", "Antigravity", { projectHooks: `${HOME}/p/.agents/hooks.json` })]);
      let { page, context } = await open("en", 1100);
      await page.waitForFunction(() => document.querySelector('#view-library .lib-tabs > button[data-seg="hooks"]'));
      sameSet(await strip(page), [...EVERY, "hooks", ...OTHERS]);
      await context.close();
      LIB = library([agent("goose", "Goose")], { foundHooks: [{ agent: "goose", event: "Stop", command: "say done" }] });
      ({ page, context } = await open("en", 1100));
      t.after(() => context.close());
      await page.waitForFunction(() => document.querySelector('#view-library .lib-tabs > button[data-seg="hooks"]'));
      sameSet(await strip(page), [...EVERY, "hooks", ...OTHERS]);
    });

    await t.test("a library with no list of who takes them shows every tab", async () => {
      LIB = library([agent("goose", "Goose")]);
      for (const k of ["hookAgents", "envAgents", "subagentAgents", "commandAgents", "ruleAgents"]) delete LIB[k];
      const { page, context } = await open("en", 1100);
      t.after(() => context.close());
      await page.waitForFunction(() => document.querySelector('#view-library .lib-tabs > button[data-seg="rules"]'));
      sameSet(await strip(page), [...EVERY, ...SOME, ...OTHERS]);
    });

    await t.test("a tab opened from another page shows while it is open", async () => {
      LIB = library([agent("goose", "Goose")]);
      const { page, context } = await open("en", 1100);
      t.after(() => context.close());
      await page.waitForFunction(() => !document.querySelector('#view-library .lib-tabs > button[data-seg="env"]'));
      await page.evaluate(() => magpie.call("library", "env", "goose"));
      await page.waitForFunction(() => document.querySelector("#view-library .lib-tabs > button.on")?.dataset.seg === "env");
    });
  });
}
