// Run with Node's test runner and Playwright on the module path; see README.md.
// normalcoder_ on X: some 70 hooks over their agents, not in the library,
// each brought in by two clicks (its row's Bring in, then the menu's). The
// Hooks tab's In your agents has Bring in all now, as Skills' Take over
// is: one click, no menu, posting hooks/import-some with every found
// hook's key, so each stays with the agent that has it and none is given
// to another (no hooks/agents-some). The toast names those agents, and one
// that couldn't be brought in (two commands, a second copy of one entry)
// says why on its row, found again by what it is, since a twin's key moves
// when the other is brought in. Select picks several, the bar's Bring in
// opening the agents menu and posting hooks/import-some with the keys
// picked. A row's own Bring in is as it was (library-found-hooks). In en
// and every language the page has, at 980 and 420px wide: the head's
// buttons stay in the head, nothing sideways. MAGPIE_ASSETS runs it on
// older assets. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/nc";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const CLAUDE = `${HOME}/.claude/settings.json`, CODEX = `${HOME}/.codex/hooks.json`;
const HOOK_AGENTS = [
  { id: "claude", file: CLAUDE, events: ["PreToolUse", "PostToolUse", "Notification", "Stop"] },
  { id: "codex", file: CODEX, events: ["PreToolUse", "PostToolUse", "Stop"] },
];
const FOUND = () => [
  { key: "k-say", agent: "claude", event: "Stop", commands: ["say done"], file: CLAUDE, hook: { name: "say", event: "turn-end", command: "say done", agents: ["claude"] } },
  { key: "k-twin", agent: "claude", event: "Stop", commands: ["say done"], file: CLAUDE, why: "twice" },
  { key: "k-fmt", agent: "claude", event: "PostToolUse", matcher: "Edit", commands: ["prettier -w"], file: CLAUDE, hook: { name: "prettier", event: "after-tool", matcher: "Edit", command: "prettier -w", agents: ["claude"] } },
  { key: "k-note", agent: "codex", event: "Stop", commands: ["notify-me"], file: CODEX, hook: { name: "notify-me", event: "turn-end", command: "notify-me", agents: ["codex"] } },
  { key: "k-two", agent: "codex", event: "PostToolUse", matcher: "Bash", commands: ["lint-a", "lint-b"], file: CODEX, why: "several" },
  { key: "k-rtk", agent: "claude", event: "PreToolUse", matcher: "Bash", commands: ["rtk hook claude"], file: CLAUDE, own: "rtk" },
];
const lib = (state) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers: [], skills: [], foundServers: [], projects: [], foundSkills: [], problems: [],
  hooks: state.hooks, hookAgents: HOOK_AGENTS, foundHooks: state.found,
});
const WHY = { twice: "it is in the agent's file twice", several: "it runs several commands" };

let I18N;
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

// what the library does: each key that can be is brought in for its own
// agent, the rest named with why; one left beside its twin gets a new key
function importSome(state, keys) {
  const brought = {}, unimported = [];
  for (const k of [...keys].sort()) {
    const f = state.found.find((x) => x.key === k);
    if (!f?.hook) { unimported.push({ agent: f?.agent, what: "hook:" + k, error: WHY[f?.why] || "gone" }); continue; }
    state.hooks = [...state.hooks, f.hook];
    brought[k] = f.hook.name;
  }
  state.found = state.found.filter((x) => !brought[x.key]).map((x) => (x.key === "k-twin" && brought["k-say"] ? { ...x, key: "k-twin-moved" } : x));
  return { changed: ["claude", "codex"], unimported, brought };
}

function server(lang, state, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(state));
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.endsWith("/reveal")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      let result = { changed: ["claude"] };
      if (what === "hooks/import-some") result = importSome(state, body.names);
      if (what === "hooks/import") {
        const f = state.found.find((x) => body.names.includes(x.key));
        state.hooks = [...state.hooks, f.hook];
        state.found = state.found.filter((x) => !body.names.includes(x.key));
      }
      if (what === "hooks/agents-some") {
        state.hooks = state.hooks.map((h) => (body.names.includes(h.name) ? { ...h, agents: [...new Set([...h.agents, ...body.agents])] } : h));
      }
      return json({ ...lib(state), result });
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

const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  const v = document.querySelector("#view-library");
  if (v.scrollWidth > v.clientWidth + 1) over.push("library " + v.scrollWidth + ">" + v.clientWidth);
  for (const e of document.querySelectorAll("#view-library .lib-foundhookhead > *, #view-library .lib-foundhook, #view-library .lib-foundhook *, #view-library .lib-foundbar *")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  // the head's buttons sit in the head
  const head = document.querySelector("#view-library .lib-foundhookhead")?.getBoundingClientRect();
  for (const b of document.querySelectorAll("#view-library .lib-foundhookhead button")) {
    const r = b.getBoundingClientRect();
    if (head && (r.left < head.left - 0.5 || r.right > head.right + 0.5 || r.top < head.top - 0.5 || r.bottom > head.bottom + 0.5)) over.push("head button " + b.textContent);
  }
  return over;
});

const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : null;
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [980, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": every hook found in the agents brought in at once", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    for (const lang of LANGS || ["en", ...Object.keys(I18N)]) {
      for (const width of WIDTHS) {
        await t.test(`${lang} at ${width}`, async () => {
          const w = (key, vars) => tr(lang, key, vars);
          const open = async (state, posts, errors) => {
            const ctx = await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
            await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "hooks"); } catch {} });
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", server(lang, state, posts));
            await page.goto("http://magpie.test/");
            await page.locator('button[data-view="library"]').click();
            await page.locator("#view-library .lib-foundhook").first().waitFor();
            return { ctx, page };
          };

          // Bring in all: one click, every key, nothing given to more agents
          {
            const state = { hooks: [], found: FOUND() }, posts = [], errors = [];
            const { ctx, page } = await open(state, posts, errors);
            const rows = page.locator("#view-library .lib-foundhook"), head = page.locator("#view-library .lib-foundhookhead");
            assert.equal(await rows.count(), 5, "RTK's own hook isn't listed");
            const twin = rows.nth(1);
            const twinIn = twin.getByRole("button", { name: w("Bring in"), exact: true });
            assert(await twinIn.isDisabled(), "a second copy of an entry can't be brought in");
            assert.equal(await twinIn.getAttribute("title"), w("It is in this file twice: the library keeps one of them, and this copy can only be removed"));
            const all = head.getByRole("button", { name: w("Bring in all"), exact: true });
            assert.equal(await all.getAttribute("title"), w("Move them into the library, for the agents that have them"));
            assert.equal(await head.getByRole("button", { name: w("Select"), exact: true }).count(), 1);
            assert.deepEqual(await sideways(page), [], `nothing sideways at ${width}`);

            await all.click();
            const done = w("{n} hooks are in the library now, for {agents}", { n: 3, agents: "Claude Code, Codex" });
            await page.locator("#status").filter({ hasText: done }).waitFor();
            assert.deepEqual(posts, [{ what: "hooks/import-some", body: { names: ["k-say", "k-twin", "k-fmt", "k-note", "k-two"] } }], "one post, no menu, none given to another agent");
            const said = await page.locator("#status").textContent();
            assert(said.includes(w("{name} wasn't brought in: {error}", { name: "Claude Code · Stop", error: w("It is in this file twice: the library keeps one of them, and this copy can only be removed") })), said);
            assert(said.includes(w("(and {n} more)", { n: 1 })), said);
            assert.deepEqual(state.hooks.map((h) => h.name + ":" + h.agents).sort(), ["notify-me:codex", "prettier:claude", "say:claude"]);

            // the two left say why on their rows, the twin under its new key
            await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-foundhook").length === 2);
            const errs = await rows.locator(".lib-pickerr").allTextContents();
            assert.deepEqual(errs, [
              w("Not brought in: {error}", { error: w("It is in this file twice: the library keeps one of them, and this copy can only be removed") }),
              w("Not brought in: {error}", { error: w("It runs several commands: the library keeps a hook as one command") }),
            ]);
            assert.equal(await head.getByRole("button", { name: w("Bring in all"), exact: true }).count(), 0, "none left that can be brought in");
            assert.deepEqual(await sideways(page), [], `nothing sideways at ${width} after`);
            assert.deepEqual(errors, []);
            await ctx.close();
          }

          // Select: two picked, the bar's Bring in, given to Claude Code too
          {
            const state = { hooks: [], found: FOUND() }, posts = [], errors = [];
            const { ctx, page } = await open(state, posts, errors);
            const rows = page.locator("#view-library .lib-foundhook");
            await page.locator("#view-library .lib-foundhookhead").getByRole("button", { name: w("Select"), exact: true }).click();
            const bar = page.locator("#view-library .lib-foundbar");
            await bar.waitFor();
            assert.equal((await bar.locator(".lib-pickn").textContent()).trim(), w("Pick hooks to bring them in together"));
            assert.equal(await rows.locator(".lib-pickbox").count(), 3, "only the ones that can be brought in get a box");
            await rows.filter({ hasText: "notify-me" }).locator(".name").click();
            await rows.filter({ hasText: "prettier -w" }).locator(".name").click();
            assert.equal((await bar.locator(".lib-pickn").textContent()).trim(), w("{n} selected", { n: 2 }));
            assert.deepEqual(await sideways(page), [], `the bar fits at ${width}`);
            await bar.getByRole("button", { name: w("Bring in"), exact: true }).click();
            const menu = page.locator(".proto-menu");
            await menu.waitFor();
            await menu.locator(".pm-item", { hasText: "Claude Code" }).click();
            await menu.locator(".pm-go").click();
            const done = w("{n} hooks are in the library now, for {agents}", { n: 2, agents: "Claude Code" });
            await page.locator("#status").filter({ hasText: done }).waitFor();
            assert.deepEqual(posts, [
              { what: "hooks/import-some", body: { names: ["k-fmt", "k-note"] } },
              { what: "hooks/agents-some", body: { names: ["prettier", "notify-me"], agents: ["claude"], on: true } },
            ]);
            assert.deepEqual(state.hooks.map((h) => h.name + ":" + h.agents), ["prettier:claude", "notify-me:codex,claude"]);
            await page.waitForFunction(() => !document.querySelector("#view-library .lib-foundbar"));
            assert.equal(await rows.count(), 3);
            assert.deepEqual(errors, []);
            await ctx.close();
          }
        });
      }
    }
  });
}
