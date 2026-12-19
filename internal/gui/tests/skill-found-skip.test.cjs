// Run with Node's test runner and Playwright on the module path; see README.md.
// windy on Discord: Hermes has many skills of its own, for itself only, so
// Library › Skills can leave an agent out of finding skills. Under
// Advanced, "Look for skills in" reads All agents until one is left out,
// then All but it; its app menu ticks every agent with skills on this
// computer, an agent and its twin as one, and closed it posts the ones
// unticked, once, and only when changed. One left out before that isn't
// shown any more stays left out. Advanced opens by itself while one is
// left out (Advanced is the Skill router part's; with Hermes left out its
// found skill goes, and the In your agents part with it). Chromium and
// WebKit, 980px and 420px, en, zh, zh-TW, ja and de; no click moves the
// page. No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, process.env.MAGPIE_ASSETS || "../assets");
const HOME = "/Users/windy";
const agent = (id, name, more = {}) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json`, ...more });
const lib = (s) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    agent("claude", "Claude Code", { sameSkills: ["claude-desktop"] }), agent("codex", "Codex"), agent("hermes", "Hermes Agent"),
    // Claude Desktop reads Claude Code's skills: one row with it
    agent("claude-desktop", "Claude", { sameSkills: ["claude"] }),
    // on another computer: looked through there
    agent("hermes@linux", "Hermes Agent (linux)", { elsewhere: ["linux"] }),
  ],
  instructions: { agents: [] }, servers: [], foundServers: [], projects: [], problems: [],
  foundSkills: s.skip.includes("hermes") ? [] : [{ name: "cloudflare", description: "Cloudflare", agents: ["hermes"] }],
  foundSkip: s.skip.length ? s.skip : undefined,
  skills: [{ name: "notes", description: "Notes", kind: "local", agents: ["codex"] }],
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
      // as SetFoundSkip answers: the view with the agents left out
      if (what === "skills/found-skip") state.skip = [...body.agents].sort();
      return json({ ...lib(state), result: { changed: [], problems: [] } });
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

const scrolled = (page) => page.evaluate(() => [window.scrollX, window.scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop || e.scrollLeft).map((e) => `${e.className}:${e.scrollTop},${e.scrollLeft}`)].join(" "));
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an agent left out of finding skills", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      await browser.close();
    });
    const open = async (lang, width, state, posts) => {
      const ctx = await browser.newContext({ viewport: { width, height: 760 } });
      await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "router"); } catch {} });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, state, posts));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      // Advanced is the router part's, the part open at first
      await page.locator("#view-library .lib-skillrouter").waitFor();
      return page;
    };
    const wide = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    const settle = (page) => page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().endTime !== Infinity).map((a) => a.finished.catch(() => {}))));
    const fits = async (page, loc, width, what) => {
      await settle(page);
      const b = await loc.boundingBox();
      assert.ok(b && b.x >= 0 && b.x + b.width <= width + 0.5, `${what} runs out of the window: ${JSON.stringify(b)}`);
    };
    const more = (page) => page.locator("#view-library .lib-skillmore");
    const found = (page) => page.locator('#view-library .lib-skillparts .opt[data-seg="found"]');
    const advanced = async (page) => {
      await more(page).waitFor({ state: "attached" });
      if (!(await more(page).evaluate((d) => d.open))) await more(page).locator("> summary").click();
      return more(page);
    };
    // closed by a click outside it, on nothing that acts
    const shut = async (page) => {
      await page.locator(".proto-menu").waitFor();
      await page.mouse.click(2, 300);
      await page.locator(".proto-menu").waitFor({ state: "detached" });
    };

    for (const lang of langs) for (const width of [980, 420]) {
      const label = tr(lang, "Look for skills in"), all = tr(lang, "All agents");
      const names = ["Claude", "Codex", "Hermes Agent"];

      await t.test(`${lang} ${width}: Hermes left out, then looked through again`, async () => {
        const posts = [], state = { skip: [] };
        const page = await open(lang, width, state, posts);
        // nothing left out: Advanced stays shut
        assert.equal(await more(page).evaluate((d) => d.open), false);
        const m = await advanced(page);
        const row = m.locator(".lib-foundskip");
        await row.waitFor();
        assert.equal(await row.locator(".label").textContent(), label);
        const pick = row.locator(".lib-foundskippick");
        assert.equal((await pick.textContent()).trim(), all);
        await fits(page, row, width, "the row");
        // scrolled to by the reader's wheel: a scroll the reader didn't
        // make is put back (app.js's backToReader)
        await page.mouse.move(width / 2, 380);
        for (let i = 0; i < 40; i++) {
          const r = await pick.boundingBox();
          if (r && r.y > 80 && r.y + r.height < 600) break;
          await page.mouse.wheel(0, 120);
          await page.waitForTimeout(50);
        }
        const before = await scrolled(page);
        // Hermes's found skill: the In your agents part's one
        assert.equal((await found(page).textContent()).trim(), tr(lang, "In your agents") + " · 1");
        await pick.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-head").textContent(), label);
        // this computer's agents with skills, Claude Code with its twin
        assert.deepEqual(await menu.locator(".pm-name").allTextContents(), names);
        assert.deepEqual(await menu.locator(".pm-item.on .pm-name").allTextContents(), names);
        await fits(page, menu, width, "the menu");
        // ticked off and on again: nothing changed, nothing posted
        await menu.locator(".pm-item", { hasText: "Codex" }).click();
        await menu.locator(".pm-item", { hasText: "Codex" }).click();
        await shut(page);
        assert.deepEqual(posts, []);
        // measured before a change: a found skill gone shortens the page
        assert.equal(await scrolled(page), before, "a click scrolled the page");
        await pick.click();
        await page.locator(".proto-menu .pm-item", { hasText: "Hermes Agent" }).click();
        assert.deepEqual(posts, [], "posted before the menu closed");
        await shut(page);
        await page.locator("#status").filter({ hasText: tr(lang, "Skills aren't looked for in {agents} now", { agents: "Hermes Agent" }) }).waitFor();
        assert.deepEqual(posts, [{ what: "skills/found-skip", body: { agents: ["hermes"] } }]);
        assert.equal((await m.locator(".lib-foundskippick").textContent()).trim(), tr(lang, "All but {agents}", { agents: "Hermes Agent" }));
        // Hermes's found skill is gone with it: no In your agents part now
        assert.equal(await found(page).count(), 0, "In your agents is still there with Hermes left out");
        await m.locator(".lib-foundskippick").click();
        assert.deepEqual(await page.locator(".proto-menu .pm-item.on .pm-name").allTextContents(), ["Claude", "Codex"]);
        await page.locator(".proto-menu .pm-item", { hasText: "Hermes Agent" }).click();
        await shut(page);
        await page.locator("#status").filter({ hasText: tr(lang, "Skills are looked for in every agent now") }).waitFor();
        assert.deepEqual(posts.slice(1), [{ what: "skills/found-skip", body: { agents: [] } }]);
        assert.equal((await m.locator(".lib-foundskippick").textContent()).trim(), all);
        assert.ok((await wide(page)) <= 0, "the page runs off sideways");
        await page.context().close();
      });

      await t.test(`${lang} ${width}: left out, Advanced is open; a twin goes with its agent; one not shown stays left out`, async () => {
        const posts = [], state = { skip: ["claude", "claude-desktop", "kiro"] };
        const page = await open(lang, width, state, posts);
        await more(page).locator(".lib-foundskip").waitFor();
        assert.equal(await more(page).evaluate((d) => d.open), true, "Advanced is shut with an agent left out");
        const pick = more(page).locator(".lib-foundskippick");
        assert.equal((await pick.textContent()).trim(), tr(lang, "All but {agents}", { agents: "Claude" }));
        await pick.click();
        assert.deepEqual(await page.locator(".proto-menu .pm-item.on .pm-name").allTextContents(), ["Codex", "Hermes Agent"]);
        await page.locator(".proto-menu .pm-item", { hasText: "Hermes Agent" }).click();
        await shut(page);
        await page.locator("#status").filter({ hasText: tr(lang, "Skills aren't looked for in {agents} now", { agents: "Claude, Hermes Agent" }) }).waitFor();
        assert.deepEqual(posts, [{ what: "skills/found-skip", body: { agents: ["kiro", "claude", "claude-desktop", "hermes"] } }]);
        await page.context().close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
