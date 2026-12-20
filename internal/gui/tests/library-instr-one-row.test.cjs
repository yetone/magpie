// Run with Node's test runner and Playwright on the module path; see README.md.
// ggbr on Discord (Windows, the library synced with a Mac): Library ›
// Instructions listed Antigravity and Antigravity CLI as two rows of one
// /Users/…/.gemini/config/GEMINI.md on the Mac. The backend now gives
// agents reading one file one row (same: the others), named for all of
// them. The page hides it only with all of them hidden, gives it agy's
// aside when agy is one of them, and switching it off posts none of them.
// On Skills the Mac's two are one chip, as this computer's twins are.
// Every language, both engines, 980px and 420px. No backend: the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "C:\\Users\\ggbr";
const MAC = "/Users/ggbr/.gemini/config";
const ON = ["Mo's Mac"];
let hidden = [];
const instructions = () => ({
  shared: "Be brief.",
  sets: [{ id: "default", name: "", on: true, text: "Be brief." }],
  agents: [
    { agent: "codex", name: "Codex", icon: "", path: `${HOME}\\.codex\\AGENTS.md`, on: true, extra: "" },
    { agent: "antigravity", name: "Antigravity · Antigravity CLI", icon: "antigravity-color", path: `${MAC}/GEMINI.md`, on: true, extra: "", elsewhere: ON, same: ["agy"] },
  ],
});
const fixture = () => ({
  dir: `${HOME}\\.magpie\\library`, backups: `${HOME}\\.magpie\\backups`, home: HOME,
  agents: [
    { id: "codex", name: "Codex", icon: "", instructions: `${HOME}\\.codex\\AGENTS.md`, skills: `${HOME}\\.codex\\skills` },
    { id: "agy", name: "Antigravity CLI", icon: "antigravity-color", elsewhere: ON, instructions: `${MAC}/GEMINI.md`, skills: `${MAC}/skills`, mcp: `${MAC}/mcp_config.json`, sameSkills: ["antigravity"], sameMCP: ["antigravity"] },
    { id: "antigravity", name: "Antigravity", icon: "antigravity-color", elsewhere: ON, instructions: `${MAC}/GEMINI.md`, skills: `${MAC}/skills`, mcp: `${MAC}/mcp_config.json`, sameSkills: ["agy"], sameMCP: ["agy"] },
  ],
  instructions: instructions(), foundSkills: [], problems: [], foundServers: [], projects: [], servers: [],
  skills: [{ name: "pdf", kind: "folder", description: "Read PDFs", source: `${HOME}\\skills\\pdf`, agents: ["agy", "antigravity"] }],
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

function server(lang, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", agentsHidden: hidden } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") return json(fixture());
    if (url.pathname === "/api/library/share/state") return json({ shared: {}, from: {}, liked: [] });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST") {
      posts.push({ path: url.pathname, ...req.postDataJSON() });
      return json({ part: "instructions", instructions: instructions(), result: { changed: [], problems: [] } });
    }
    if (url.pathname.startsWith("/api/library/market/")) return json({ items: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const sideways = (page) => page.evaluate(() => {
  const w = document.documentElement.clientWidth;
  const over = [];
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#view-library .lib-row")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push(e.className + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": agents reading one instructions file are one row", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    const open = async (lang, width, tab, posts, errors) => {
      const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      // Skills' rows are in its In the library part
      await ctx.addInitScript((x) => { try { localStorage.setItem("magpie.libTab", x); localStorage.setItem("magpie.skillPart", "library"); } catch {} }, tab);
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, posts));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      return { ctx, page, v: page.locator("#view-library") };
    };

    for (const width of [980, 420]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} ${width}px`, async () => {
        // the app hidden on the Agents page, agy not: the row is agy's too
        hidden = ["antigravity"];
        const errors = [], posts = [];
        const { ctx, page, v } = await open(lang, width, "instructions", posts, errors);
        const rows = v.locator(".lib-row", { hasText: "GEMINI.md" });
        await rows.first().waitFor();
        assert.equal(await rows.count(), 1, "one row for the file");
        const row = rows.first();
        assert.equal((await row.locator(".name").innerText()).trim(), "Antigravity · Antigravity CLI");
        assert.equal(await row.locator(".lib-tag", { hasText: tr(lang, "Hidden") }).count(), 0, "hidden with agy shown");
        assert.deepEqual(await sideways(page), [], "past the row's edge");

        // open: agy's aside is said, as for agy's own row
        await row.click();
        const det = v.locator('.lib-detail[data-detail="agent:antigravity"]');
        await det.waitFor();
        assert.equal(await det.locator(".lib-aside", { hasText: tr(lang, "Antigravity reads Gemini CLI's ~/.gemini/GEMINI.md as well as this file, so text given to both is read twice.") }).count(), 1, "agy's aside");

        // off: neither of them is posted, Codex stays
        const sent = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/library/instructions/save");
        await row.locator(".lib-switch").click();
        await sent;
        assert.equal(posts.length, 1);
        assert.deepEqual(posts[0].agents, ["codex"]);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }

    await t.test("hidden with all of them", async () => {
      hidden = ["agy", "antigravity"];
      const errors = [], posts = [];
      const { ctx, v } = await open("en", 980, "instructions", posts, errors);
      const row = v.locator(".lib-row", { hasText: "GEMINI.md" });
      await row.waitFor();
      // on, so listed to be switched off (#475), and said hidden
      assert.equal(await row.locator(".lib-tag", { hasText: "Hidden" }).count(), 1);
      assert.deepEqual(errors, []);
      await ctx.close();
    });

    await t.test("Skills: the other computer's two are one chip", async () => {
      hidden = [];
      const errors = [], posts = [];
      const { ctx, page, v } = await open("en", 980, "skills", posts, errors);
      const row = v.locator(".lib-row", { hasText: "Read PDFs" }).first();
      await row.locator(".lib-agents").waitFor();
      for (const id of ["agy", "antigravity"]) assert.equal(await row.locator(`.lib-ag[data-agent="${id}"]`).count(), 0, `${id} has a chip of its own`);
      const chip = row.locator('.lib-ag[data-members="agy\tantigravity"]');
      assert.equal(await chip.count(), 1, "no one chip for both");
      assert.equal(await chip.getAttribute("aria-pressed"), "true");
      const sent = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/library/skills/agents");
      await chip.click();
      await sent;
      assert.deepEqual(posts.map((p) => p.agents), [[]]);
      assert.deepEqual(errors, []);
      await ctx.close();
    });
  });
}
