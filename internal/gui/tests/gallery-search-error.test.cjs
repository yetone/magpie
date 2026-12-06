// Run with Node's test runner and Playwright on the module path; see README.md.
// A search in a gallery of usemagpie.ai whose first page fails (ManTouMT,
// #9122): the error is said, in place of the last search's cards or of
// "nothing matches", whether that search had cards or none and no page
// after. The groups' gallery and the rules market, which share the code.
// A search that works again brings its cards. In every language, Chromium
// and WebKit. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const HOME = "/Users/ada";
const group = (i) => ({ id: "g" + String(i).padStart(11, "0"), url: `https://usemagpie.ai/g/${i}`, title: `Group ${i}`, author: "ZYY", description: "x first, then y", version: 1, members: ["a/x", "b/y"], routing: "order", rules: 2, likes: 0, here: 1 });
const rule = (i) => ({ id: "r" + String(i).padStart(11, "0"), url: `https://usemagpie.ai/r/${i}`, title: `Rule ${i}`, author: "ada", version: 1, name: `rule-${i}`, excerpt: "Run the tests first." });
const lib = { dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude/mcp.json`, instructions: `${HOME}/.claude/CLAUDE.md` }],
  instructions: { shared: "", sets: [], agents: [] },
  servers: [], skills: [], foundServers: [], projects: [], foundSkills: [], problems: [],
  hooks: [], hookAgents: [], subagents: [], subagentAgents: [], commands: [], commandAgents: [],
  rules: [], ruleAgents: [{ id: "claude", dir: `${HOME}/.claude/rules`, paths: true }] };

// q "" has three, "none" nothing, "down" the site down; never a page after
const answer = (q, of) => q === "down" ? [502, { error: "offline" }] : [200, q === "none" ? [] : [of(0), of(1), of(2)]];

function serve(lang, asked) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    const body = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], pools: [], deciders: [], found: true, groups: [], links: {}, from: {} });
    if (url.pathname === "/api/groups/community") {
      const b = body();
      asked.push(b.q || "");
      const [status, groups] = answer(b.q || "", group);
      return status === 200 ? json({ groups, more: false }) : json(groups, status);
    }
    if (url.pathname === "/api/library") return json(lib);
    if (url.pathname === "/api/library/share/state") return json({ shared: {}, from: {}, liked: [] });
    if (url.pathname === "/api/library/share/list") {
      const b = body();
      asked.push(b.q || "");
      const [status, items] = answer(b.q || "", rule);
      return status === 200 ? json({ items, more: false }) : json(items, status);
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return r.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// each gallery: how it opens, its search, its cards and the line it says
const GALLERIES = {
  groups: {
    at: "/?view=gallery",
    open: async () => {},
    root: (p) => p.locator("#view-gallery"),
    q: ".rt-gal-q", card: ".rt-gal-card", note: ".rt-gal-none",
    none: "No shared group matches",
  },
  rules: {
    at: "/",
    open: async (p) => {
      await p.locator('button[data-view="library"]').click();
      await p.locator("#view-library .lib-tomarket").click();
    },
    root: (p) => p.locator('#view-library .lib-mkt[data-libmkt="rules"]'),
    q: ".lib-mktq", card: ".lib-mktcard", note: ".mk-msg",
    none: "Nothing matches “{q}”.",
  },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [name, g] of Object.entries(GALLERIES)) {
    for (const lang of LANGS) {
      test(`${engine} ${lang}: a ${name} search whose first page fails says so`, async (t) => {
        const asked = [], errors = [];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const ctx = await browser.newContext({ viewport: { width: 1024, height: 691 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "rules"); } catch {} });
        const page = await ctx.newPage();
        t.after(() => browser.close());
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
        await page.route("**/*", serve(lang, asked));
        await page.goto("http://magpie.test" + g.at);
        await g.open(page);
        const root = g.root(page);
        const cards = root.locator(g.card), note = root.locator(g.note), q = root.locator(g.q);
        const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
        const down = await say("Couldn't reach usemagpie.ai: {error}", { error: "offline" });
        const search = async (s) => {
          const n = asked.length;
          await q.fill(s);
          for (let i = 0; i < 50 && asked.length <= n; i++) await page.waitForTimeout(50);
          assert.equal(asked.at(-1), s, "the search not asked");
          await page.waitForTimeout(200);
        };
        const said = async () => (await note.allTextContents()).map((s) => s.trim());

        // a search with cards and no page after, then one the site fails
        await cards.nth(2).waitFor();
        await search("down");
        assert.deepEqual(await said(), [down]);
        assert.equal(await cards.count(), 0, "the last search's cards under this one");

        // working again
        await search("");
        await cards.nth(2).waitFor();
        assert.deepEqual(await said(), []);

        // a search with nothing, then one the site fails
        await search("none");
        assert.deepEqual(await said(), [await say(g.none, { q: "none" })]);
        await search("down");
        assert.deepEqual(await said(), [down], "the error read as nothing matching");
        assert.equal(await cards.count(), 0);

        assert.deepEqual(errors, []);
      });
    }
  }
}
