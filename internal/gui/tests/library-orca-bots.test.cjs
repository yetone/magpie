// Run with Node's test runner and Playwright on the module path; see README.md.
// Orca's bots are places for the library's skills (#11377): each is a
// target of its own, orca#<folder>, and three or more go behind one Orca
// chip with a count, as Hermes' profiles do, whose menu ticks them one at a
// time. A bot is given nothing it wasn't picked for: a new skill starts
// with none of them ticked, while Bring in still offers them, unticked. A
// computer with no bot has no Orca chip. Chromium and WebKit, 420px and
// 980px, English and Chinese; no click moves the page. The API is faked.
// SHOTS=<folder> keeps a picture of the row and its menu.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/me";
const agent = (id, name, icon) => ({ id, name, icon, skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
// as the library's Read gives a bot: skills alone, and pickOnly
const bot = (folder, name) => ({ id: "orca#" + folder, name: "Orca · " + name, icon: "orca", skills: `${HOME}/.orca/bots/${folder}/skills`, pickOnly: true });
const BOTS = [bot("reviewer", "Reviewer"), bot("release-notes", "Release notes"), bot("triage", "Triage")];
const fresh = (bots) => ({
  bots, foundSkills: [{ name: "alpha", description: "Alpha does a thing", agents: ["claude"] }],
  skills: [{ name: "mango", description: "Mango does a thing", kind: "local", agents: ["claude"] }],
});
const lib = (state) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code", "claudecode-color"), agent("codex", "Codex", "openai"), ...state.bots],
  instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], problems: [],
  skills: state.skills, foundSkills: state.foundSkills,
});

function server(lang, state, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(state));
    if (url.pathname === "/api/library/skill") return json({ text: `---\nname: ${url.searchParams.get("name")}\n---\n`, path: `${HOME}/.magpie/library/skills/x/SKILL.md` });
    if (url.pathname.startsWith("/api/library/skills/") && req.method() === "POST") {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/skills/", "");
      posts.push({ what, body });
      if (what === "agents") state.skills.find((s) => s.name === body.name).agents = [...body.agents].sort();
      if (what === "create") state.skills.push({ name: body.name, description: body.description, kind: "local", agents: body.agents });
      return json({ ...lib(state), result: { changed: [], problems: [] } });
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Orca's bots in the Library", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, width, state, posts, errors, part) => {
      const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
      await ctx.addInitScript((p) => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", p); } catch {} }, part);
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, state, posts));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      return { ctx, page, view: page.locator("#view-library") };
    };
    const tops = (page) => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => (e.id || e.className) + ":" + e.scrollTop).join(" "));
    const sideways = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    const items = (menu) => menu.locator(".pm-item").evaluateAll((es) => es.map((e) => (e.getAttribute("aria-checked") === "true" ? "+" : "-") + e.querySelector(".pm-name").textContent));

    for (const width of [420, 980]) for (const lang of ["en", "zh"]) {
      await t.test(`${lang} ${width}: one chip, a bot at a time`, async () => {
        const state = fresh(BOTS), posts = [], errors = [];
        const { ctx, page, view } = await open(lang, width, state, posts, errors, "library");
        const row = view.locator(".lib-skill > .lib-agents").first();
        const chip = row.locator(".lib-ag.profiles");
        await chip.waitFor();
        assert.equal(await chip.count(), 1);
        assert.equal(await row.locator('.lib-ag[data-agent^="orca"]').count(), 0, "a chip a bot");
        assert.equal(await chip.evaluate((c) => c.classList.contains("on")), false, "a bot was on unpicked");
        const top = await tops(page);
        await chip.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        const r = await menu.boundingBox();
        assert(r.x >= 0 && r.x + r.width <= width + 0.5, "the menu runs off the window: " + JSON.stringify(r));
        // the heading, Orca, and each bot by its own name
        assert.match(await menu.locator(".pm-group").textContent(), /Orca/);
        for (const b of BOTS) assert.equal(await menu.locator(".pm-item", { hasText: b.name.split(" · ")[1] }).count(), 1, b.name);
        assert.equal(await menu.locator(".pm-item.on").count(), 0);
        await menu.locator(".pm-item", { hasText: "Release notes" }).click();
        await page.waitForFunction(() => document.querySelector("#view-library .lib-ag.profiles .cnt")?.textContent === "1");
        for (let i = 0; !posts.length && i < 100; i++) await page.waitForTimeout(20);
        assert.deepEqual(posts.map((p) => [p.what, p.body.name, [...p.body.agents].sort()]), [["agents", "mango", ["claude", "orca#release-notes"]]]);
        assert.equal(await tops(page), top, "the click moved the page");
        assert((await sideways(page)) <= 0, "the page scrolls sideways");
        if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, `orca-bots-${engine}-${lang}-${width}.png`) });
        assert.deepEqual(errors, []);
        await ctx.close();
      });

      await t.test(`${lang} ${width}: a new skill goes to no bot unasked`, async () => {
        const state = fresh(BOTS), posts = [], errors = [];
        const { ctx, page, view } = await open(lang, width, state, posts, errors, "library");
        await view.locator("[data-lib=new-skill]").click();
        const dlg = page.locator(".lib-newskill");
        await dlg.waitFor();
        // offered there, each by its name as any agent in a sheet, and off
        const chips = await dlg.locator(".lib-ag[data-agent]").evaluateAll((cs) => cs.map((c) => (c.classList.contains("on") ? "+" : "-") + c.dataset.agent).sort());
        assert.deepEqual(chips, ["+claude", "+codex", ...BOTS.map((b) => "-" + b.id)].sort());
        await dlg.locator("input").first().fill("pear");
        await dlg.locator("textarea").fill("Does a thing");
        await dlg.locator("button.primary").click();
        await page.locator(".lib-reader").waitFor();
        assert.deepEqual(posts.map((p) => [p.what, [...p.body.agents].sort()]), [["create", ["claude", "codex"]]]);
        assert.deepEqual(errors, []);
        await ctx.close();
      });

      await t.test(`${lang} ${width}: Bring in offers the bots, unticked`, async () => {
        const state = fresh(BOTS), posts = [], errors = [];
        const { ctx, page, view } = await open(lang, width, state, posts, errors, "found");
        await view.locator(".lib-found button.action").first().click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        const got = await items(menu);
        assert(got.includes("+Claude Code"), got.join(", "));
        for (const b of BOTS) assert(got.some((n) => n === "-" + b.name || n === "-" + b.name.split(" · ")[1]), `${b.name} isn't offered unticked: ${got.join(", ")}`);
        assert.deepEqual(posts, []);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }

    await t.test("no bot, no Orca", async () => {
      const state = fresh([]), posts = [], errors = [];
      const { ctx, page, view } = await open("en", 980, state, posts, errors, "library");
      await view.locator(".lib-skill > .lib-agents .lib-ag[data-agent=claude]").first().waitFor();
      assert.equal(await view.locator('.lib-ag.profiles, .lib-ag[data-agent^="orca"]').count(), 0);
      assert.deepEqual(errors, []);
      await ctx.close();
    });
  });
}
