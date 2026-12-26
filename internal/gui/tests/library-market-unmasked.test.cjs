// Run with Node's test runner and Playwright on the module path; see README.md.
// The Library's side of what chen said on Discord of the plugins' Changelog
// (plugin-notes-unmasked.test.cjs): with Hide accounts on, a market's cards
// and pages name their authors to anyone, so a name there that is one of the
// user's accounts' too stays in sight. The user's own words on the same card
// (the name a rule was imported as) are hidden as anywhere, and so is a Pi
// package asked for by its address. No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { click } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const HOME = "/Users/tester", SITE = "https://usemagpie.ai";
const ACCOUNT = "chen"; // the account, and who the markets name
const RULE = "aaaaaaaaaaaa";
const rule = { id: RULE, url: `${SITE}/r/${RULE}`, title: "Go tests", author: "chen", description: "What chen checks first", version: 1, name: "testing", excerpt: "Run the tests.", uses: 12, imported: "rules:chen tests" };
const server = { id: "io.github.chen/notes", name: "notes", title: "Notes", publisher: "chen", description: "Notes by chen", transport: "stdio", runs: "npx", inputs: [] };
const skill = (name) => ({ id: `chen/skills/${name}`, name, source: "chen/skills", skillId: name, installs: 3000, icon: "" });

function serve(lang) {
  const codex = { id: "codex", name: "Codex", icon: "openai", models: [], agents: [], key: {}, account: { agent: "codex", agentName: "Codex", agentIcon: "openai", user: ACCOUNT, logins: [{ user: ACCOUNT, active: true }] } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/plugins/counts") return json({ plugins: {}, servers: {}, liked: [] });
    if (url.pathname === "/api/providers") return json({ providers: [codex], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/library") {
      return json({
        dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
        agents: [{ id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json`, instructions: `${HOME}/.claude/CLAUDE.md` }],
        instructions: { shared: "", agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
        hooks: [], hookAgents: [], subagents: [], subagentAgents: [], commands: [], commandAgents: [],
        rules: [{ name: "chen tests", body: "Run the tests.", agents: [], files: {} }], ruleAgents: [{ id: "claude", dir: `${HOME}/.claude/rules`, paths: true }],
      });
    }
    if (url.pathname === "/api/library/share/state") return json({ shared: {}, from: {}, liked: [] });
    if (url.pathname === "/api/library/share/list") return json({ items: [structuredClone(rule)] });
    if (url.pathname === "/api/library/share/get") return json({ ...rule, kind: "rules", public: true, item: { magpie: "rule", version: 1, rule: { name: "testing", body: "As chen says, run the tests." } } });
    if (url.pathname === "/api/library/market/servers") return json({ items: [structuredClone(server)] });
    if (url.pathname === "/api/library/market/skills") return json({ items: [skill("tdd"), skill("prd")] });
    if (url.pathname === "/api/library/market/about") return json(Object.fromEntries(route.request().postDataJSON().ids.map((id) => [id, "A skill by chen"])));
    if (url.pathname === "/api/library/skills/probe") return json({ source: "chen/skills", kind: "github", candidates: [{ name: "tdd", path: "skills/tdd", description: "chen tests first." }, { name: "prd", path: "skills/prd", description: "Writes a PRD." }] });
    if (url.pathname === "/api/library/icon") return route.fulfill({ status: 404, body: "" });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine} ${lang}: with Hide accounts on, the authors the Library's markets name stay in sight`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [980, 420]) {
        const errors = [];
        const open = async (store) => {
          const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
          await context.addInitScript((s) => { try { for (const k in s) localStorage.setItem(k, s[k]); } catch {} }, { "magpie.maskEmails": "1", ...store });
          const page = await context.newPage();
          page.setDefaultTimeout(8000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
          await page.route("**/*", serve(lang));
          await page.goto("http://magpie.test/?view=library");
          // the account is known to the page, and is what gets hidden
          await page.waitForFunction((name) => { const p = document.createElement("p"); p.textContent = name; document.body.append(p); return new Promise((r) => setTimeout(() => { const on = !!p.querySelector(".pii"); p.remove(); r(on); }, 60)); }, ACCOUNT);
          return { context, page };
        };
        const frames = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(r)))));
        const clear = async (page, box, words, what) => {
          await box.first().waitFor({ state: "attached" });
          // a hidden name is dots, so the words themselves may never come
          await box.filter({ hasText: words }).or(box.locator(".pii")).first().waitFor({ state: "attached" });
          await frames(page);
          assert.equal(await box.locator(".pii").count(), 0, `${width} ${what}: a name in public words is blurred`);
          assert.ok(await box.filter({ hasText: words }).count(), `${width} ${what}: says "${words}"`);
        };

        { // the rules market: a card with the user's own name for it, and its page
          const { context, page } = await open({ "magpie.libTab": "rules" });
          await click(page, page.locator("#view-library .lib-tomarket"));
          const card = page.locator('#view-library .lib-mktcard[data-id="' + RULE + '"]');
          await clear(page, card.locator(".mk-who"), "chen", "a rule's card");
          await clear(page, card.locator(".mk-desc"), "chen checks", "a rule's card, what it is");
          const hid = await card.locator(".mk-have .pii").first().waitFor({ state: "attached" }).then(() => true, () => false);
          assert.ok(hid, `${width}: the user's own name for a rule is in sight`);
          await click(page, card.locator(".mk-title"));
          const sheet = page.locator("#modal .lib-mktsheet");
          await clear(page, sheet.locator(".mk-who"), "chen", "a rule's page");
          await clear(page, sheet.locator(".mk-about"), "chen checks", "a rule's page, what it is");
          await clear(page, sheet.locator(".lib-mktbody"), "As chen says", "a rule's text");
          await context.close();
        }
        { // the MCP servers' market
          const { context, page } = await open({ "magpie.libTab": "mcp", "magpie.mcpPart": "discover" });
          const card = page.locator('#view-library .mk-card[data-id="' + server.id + '"]');
          await clear(page, card.locator(".mk-who"), "chen", "a server's card");
          await clear(page, card.locator(".mk-desc"), "by chen", "a server's card, what it is");
          if (process.env.SHOTS && lang === "zh") await page.screenshot({ path: path.join(process.env.SHOTS, `market-unmasked-${engine}-${width}.png`) });
          await click(page, card.locator(".mk-title"));
          const sheet = page.locator("#modal");
          await clear(page, sheet.locator(".mk-who"), "chen", "a server's page");
          await clear(page, sheet.locator(".mk-about"), "by chen", "a server's page, what it is");
          await context.close();
        }
        { // the skills' market: a repository's card, and the skills in it
          const { context, page } = await open({ "magpie.libTab": "skills", "magpie.skillPart": "discover" });
          const card = page.locator('#view-library .mk-card[data-id="repo:chen/skills"]');
          await clear(page, card.locator(".mk-who"), "chen", "a repository's card");
          await click(page, card.locator(".mk-title"));
          const sheet = page.locator("#modal .mk-reposheet");
          await clear(page, sheet.locator(".mk-who"), "chen", "a repository's page");
          await clear(page, sheet.locator(".mk-repopicks"), "chen tests first", "a repository's skills");
          await context.close();
        }
        assert.deepEqual(errors, []);
      }
    });
  }
}
