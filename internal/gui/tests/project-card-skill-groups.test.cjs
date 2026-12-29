// Run with Node's test runner and Playwright on the module path; see README.md.
  // A project's own skills list is grouped by source as the Library's list is:
  // a heading for each repository the project's skills come from and this
  // computer's, a big group again by the folder its skills sit in, with each
  // heading's count, its agents' chips and its fold — its own, not the
  // Library's list's, which has the same groups. One group alone is flat.
// In every language at phone width, on Chromium and WebKit. No backend: the
// API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/emo";
const APP = HOME + "/code/app";
const agent = (id, name, more = {}) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, ...more });
const gh = (name, folder, repo = "acme/kit") => ({
  name, description: name + " things", agents: [], kind: "github",
  source: `https://github.com/${repo}/tree/main/${folder}/${name}`,
});
const local = (name) => ({ name, description: name + " things", agents: [], kind: "folder", source: `${HOME}/.agents/skills/${name}` });

const KIT_SKILLS = ["esw-one", "esw-two", "esw-three", "hls-one", "hls-two", "vivado-one", "vivado-two", "vivado-three", "vivado-four"];
const SKILLS = [
  gh("esw-one", "esw"), gh("esw-two", "esw"), gh("esw-three", "esw"),
  gh("hls-one", "hls"), gh("hls-two", "hls"),
  gh("vivado-one", "vivado"), gh("vivado-two", "vivado"), gh("vivado-three", "vivado"), gh("vivado-four", "vivado"),
  gh("tool-one", "tools", "other/tool"),
  local("local-one"),
];
const INITIAL = {
  "esw-one": ["claude"], "esw-two": ["codex"], "esw-three": ["claude", "codex"],
  "hls-one": ["claude"], "hls-two": ["codex"],
  "vivado-one": ["claude"], "vivado-two": ["claude"], "vivado-three": ["codex"], "vivado-four": ["claude"],
  "tool-one": ["claude"],
  "local-one": ["codex"],
};

function server(lang, posts) {
  let projectSkills = { ...INITIAL };
  const lib = () => ({
    dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
    agents: [
      agent("claude", "Claude Code", { projectSkills: ".claude/skills" }),
      agent("codex", "Codex", { projectSkills: ".agents/skills" }),
    ],
    instructions: { agents: [] }, servers: [], skills: SKILLS, foundServers: [], foundSkills: [],
    projects: [{ dir: APP, name: "app", copy: false, skills: { ...projectSkills }, placed: [], servers: {}, wrote: {} }],
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib() });
    if (url.pathname === "/api/library/projects/skills") {
      const b = req.postDataJSON();
      posts.push(b);
      for (const n of b.names) {
        if (b.agents.length) projectSkills[n] = b.agents;
        else delete projectSkills[n];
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

const here = { en: "On this computer", zh: "本机", "zh-TW": "本機", ja: "このコンピュータ", de: "Auf diesem Computer", ko: "이 컴퓨터" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a project's skills are grouped by source as the Library's are", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => { if (errors.length) console.log(errors); await browser.close(); });
    for (const lang of Object.keys(here)) {
      await t.test(lang, async () => {
        const posts = [];
        const ctx = await browser.newContext({ viewport: { width: 420, height: 1800 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();

        // the Library's own groups first: the project's should name and split
        // the same sources
        await page.locator("#view-library .lib-group .lib-grouphead").first().waitFor();
        const libGroups = await page.locator("#view-library .lib-group .lib-grouphead .who .name").allTextContents();
        const libParts = await page.locator('#view-library .lib-group[data-group="gh:acme/kit"] .lib-subhead .name').allTextContents();
        assert.deepEqual(libGroups, ["acme/kit", "other/tool", here[lang]]);

        const card = page.locator("#view-library .lib-project").filter({ hasText: "~/code/app" });
        await card.locator(".lib-projhead").click();
        await card.locator(".lib-projskill").first().waitFor();
        assert.equal(await card.locator(".lib-projgrouphead").count(), 3, "a heading for each source");
        const names = async (loc) => loc.evaluateAll((ns) => ns.map((n) => n.textContent.trim()));
        assert.deepEqual(await names(card.locator(".lib-projgrouphead .who .name")), libGroups, "headings match the Library's groups");
        assert.deepEqual(await names(card.locator(".lib-projparthead .name")), libParts, "a big repository is split as the Library splits it");
        assert.deepEqual(libParts, ["esw", "hls", "vivado"]);
        const kit = card.locator(".lib-projgrouphead").filter({ hasText: "acme/kit" });
        assert.match(await kit.locator(".sub").textContent(), /\b9\b/);
        assert.deepEqual(await names(card.locator(".lib-projparthead .sub")), ["3", "2", "4"]);
        assert.equal(await card.locator(".lib-projskill").count(), 11, "every skill of the project is listed");
        assert.match(await card.locator(".lib-projagents-label").textContent(), /\b11\b/);
        assert.ok(await page.evaluate(() => document.scrollingElement.scrollWidth <= document.scrollingElement.clientWidth), "the page doesn't scroll sideways");

        // a group's heading folds and opens its skills, apart from the
        // Library's own group of the same source
        const libKit = page.locator('#view-library .lib-group[data-group="gh:acme/kit"]');
        await kit.click();
        await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-project .lib-projskill").length === 2);
        assert.equal(await kit.locator(".lib-projparthead").count(), 0, "a folded group hides its parts");
        assert.equal(JSON.parse(await page.evaluate(() => localStorage.getItem("magpie.libProjectFolds")))[APP + "\ngh:acme/kit"], true, "the project card keeps its fold of the group");
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.libSkillFolds")), null, "the Library's list has no fold of it");
        assert.equal(await libKit.locator(".lib-subhead").count(), 3, "the Library's group stays open");
        await card.locator(".lib-projgrouphead").filter({ hasText: "acme/kit" }).click();
        await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-project .lib-projskill").length === 11);

        // a part's heading folds its own skills
        const hls = card.locator(".lib-projparthead").filter({ hasText: "hls" });
        await hls.click();
        await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-project .lib-projskill").length === 9);
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.libSkillFolds")), null, "nor a part's");
        assert.equal(await libKit.locator(".lib-subhead").count(), 3, "the Library's part stays open");
        await card.locator(".lib-projparthead").filter({ hasText: "hls" }).click();
        await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-project .lib-projskill").length === 11);

        // and folding it in the Library leaves the project card's list alone
        await libKit.locator(":scope > .lib-grouphead > .chev").click();
        await page.waitForFunction(() => document.querySelectorAll('#view-library .lib-group[data-group="gh:acme/kit"] .lib-subhead').length === 0);
        assert.equal(await card.locator(".lib-projskill").count(), 11, "the project card's group stays open");
        await libKit.locator(":scope > .lib-grouphead > .chev").click();
        await page.waitForFunction(() => document.querySelectorAll('#view-library .lib-group[data-group="gh:acme/kit"] .lib-subhead').length === 3);

        // a group heading's chips turn the whole group on for an agent at once
        posts.length = 0;
        await card.locator(".lib-projgrouphead").filter({ hasText: "acme/kit" }).locator('.lib-ag[data-agent="codex"]').press("Enter");
        await page.waitForFunction(() => [...document.querySelectorAll("#view-library .lib-project .lib-projgrouphead")]
          .some((h) => h.textContent.includes("acme/kit") && h.querySelector('.lib-ag[data-agent="codex"]')?.classList.contains("on")));
        const added = posts.flatMap((p) => p.names);
        assert.deepEqual([...new Set(added)].sort(), ["esw-one", "hls-one", "vivado-four", "vivado-one", "vivado-two"], "the whole group's missing skills go in for Codex");
        assert.ok(posts.every((p) => p.dir === APP && p.agents.includes("codex") && p.names.every((n) => KIT_SKILLS.includes(n))), "only the group's skills are written");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
