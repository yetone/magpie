// Run with Node's test runner and Playwright on the module path; see README.md.
// #10927 (Morganwan90): Library › Project skills offers a project-level batch
// Agent row (.lib-projagents) to toggle an agent (or All) across every listed
// skill in the project while preserving each skill's other agents, plus a
// per-row All chip on each .lib-projskill row.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/emo";
const APP = HOME + "/code/app";
const agent = (id, name, more = {}) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, projectSkills: `.${id}/skills`, ...more });

function server(lang, posts) {
  const skills = {
    pdf: ["claude", "codex"],
    docx: ["claude"],
    shared: ["codex"],
  };
  const skillsOff = {};
  const lib = () => ({
    dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
    agents: [
      agent("claude", "Claude Code", { projectSkills: ".claude/skills", projectSkillOff: true }),
      agent("codex", "Codex", { projectSkills: ".agents/skills" }),
      agent("cursor", "Cursor", { projectSkills: ".cursor/skills" }),
    ],
    instructions: { agents: [] },
    servers: [],
    skills: [
      { name: "pdf", description: "pdf things", agents: [] },
      { name: "docx", description: "docx things", agents: [] },
      { name: "shared", description: "shared global skill", agents: ["claude"] },
    ],
    foundServers: [],
    foundSkills: [],
    projects: [{
      dir: APP,
      name: "app",
      copy: false,
      skills: { ...skills },
      skillsOff: { ...skillsOff },
      placed: [],
      servers: {},
      wrote: {},
    }],
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib() });
    if (url.pathname === "/api/library/projects/skills" || url.pathname === "/api/library/projects/skill") {
      const b = req.postDataJSON();
      posts.push({ path: url.pathname.replace("/api/library/", ""), ...b });
      const names = b.names || (b.name ? [b.name] : []);
      for (const n of names) {
        if (b.agents?.length) skills[n] = [...b.agents];
        else delete skills[n];
      }
      return route.fulfill({ json: { ...lib(), result: { changed: [], problems: [] } } });
    }
    if (url.pathname === "/api/library/projects/skill-off") {
      const b = req.postDataJSON();
      posts.push({ path: "projects/skill-off", ...b });
      const names = b.names || (b.name ? [b.name] : []);
      for (const n of names) {
        if (b.agents?.length) skillsOff[n] = [...b.agents];
        else delete skillsOff[n];
      }
      return route.fulfill({ json: { ...lib(), result: { changed: [], problems: [] } } });
    }
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const litAgents = (row) => row.locator(".lib-ag.on[data-agent]").evaluateAll((cs) => cs.map((c) => c.dataset.agent).sort());

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": project skills card supports batch agent toggling and per-row All chip", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["en", "zh"]) {
      await t.test(lang, async () => {
        const posts = [];
        const ctx = await browser.newContext({ viewport: { width: 920, height: 1100 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();

        const card = page.locator("#view-library .lib-project").filter({ hasText: "~/code/app" });
        await card.waitFor();
        await card.locator(".lib-projhead").click();

        const batch = card.locator(".lib-projagents");
        await batch.waitFor();
        const srow = (name) => card.locator(".lib-projskill").filter({ has: page.locator(".who > .name", { hasText: new RegExp("^" + name + "$") }) }).first();

        // Initial batch chip states: claude=on (all 3), codex=some (2/3), cursor=off (0/3)
        assert.deepEqual(await litAgents(batch), ["claude"]);
        assert.match(await batch.locator('.lib-ag[data-agent="codex"]').getAttribute("class"), /\bsome\b/);
        assert.equal(await batch.locator(".lib-ag.all").count(), 1, "batch row has All chip");
        assert.equal(await srow("docx").locator(".lib-ag.all").count(), 1, "individual project skill row has All chip");

        // 1. Batch-add Cursor across all 3 skills while preserving each skill's existing agents
        await batch.locator('.lib-ag[data-agent="cursor"]').press("Enter");
        await page.waitForFunction(() => document.querySelectorAll('#view-library .lib-projskill .lib-ag.on[data-agent="cursor"]').length === 3);
        assert.deepEqual(await litAgents(srow("pdf")), ["claude", "codex", "cursor"]);
        assert.deepEqual(await litAgents(srow("docx")), ["claude", "cursor"]);
        assert.deepEqual(await litAgents(srow("shared")), ["claude", "codex", "cursor"]);
        assert.deepEqual(await litAgents(batch), ["claude", "cursor"]);

        // 2. Batch-remove Claude across all 3 skills (own skills via projects/skills, global skill via projects/skill-off)
        posts.length = 0;
        await batch.locator('.lib-ag[data-agent="claude"]').press("Enter");
        await page.waitForFunction(() => document.querySelectorAll('#view-library .lib-projskill .lib-ag.on[data-agent="claude"]').length === 0);
        assert.deepEqual(await litAgents(srow("pdf")), ["codex", "cursor"]);
        assert.deepEqual(await litAgents(srow("docx")), ["cursor"]);
        assert.deepEqual(await litAgents(srow("shared")), ["codex", "cursor"]);
        assert.ok(posts.some((p) => p.path === "projects/skill-off" && p.names.includes("shared") && p.agents.includes("claude")),
          `expected projects/skill-off for global skill shared: ${JSON.stringify(posts)}`);

        // 3. Per-row All chip on docx enables all 3 agents on docx alone
        await srow("docx").locator(".lib-ag.all").press("Enter");
        await page.waitForFunction(() => {
          const rows = [...document.querySelectorAll("#view-library .lib-projskill")];
          const d = rows.find((r) => r.querySelector(".who > .name")?.textContent.trim() === "docx");
          return d && d.querySelectorAll(".lib-ag.on[data-agent]").length === 3;
        });
        assert.deepEqual(await litAgents(srow("docx")), ["claude", "codex", "cursor"]);
        assert.deepEqual(await litAgents(srow("pdf")), ["codex", "cursor"], "pdf untouched by docx per-row All");

        // 4. Batch All chip turns every agent on across every skill in the project
        await batch.locator(".lib-ag.all").press("Enter");
        await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-projskill .lib-ag.on[data-agent]").length === 9);
        assert.deepEqual(await litAgents(batch), ["claude", "codex", "cursor"]);
        assert.equal(await batch.locator(".lib-ag.all").getAttribute("aria-pressed"), "true");

        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
