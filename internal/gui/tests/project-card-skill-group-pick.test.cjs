// Run with Node's test runner and Playwright on the module path; see README.md.
// #1734: a group on a project's card takes some of its skills and several
// agents in one go. The group heading's menu (.lib-projgroupick) lists the
// group's skills under its name (a heading that ticks the whole group), the
// agents under All agents, and Install; the skills ticked go in for the
// agents ticked in one projects/skills request (each skill keeping the
// agents it had), a skill the Library itself gives an agent goes through
// projects/skill-off, and closing the menu without Install writes nothing.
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
const agent = (id, name, more = {}) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, projectSkills: `.${id}/skills`, projectSkillOff: true, ...more });
const gh = (name, folder, repo = "acme/kit") => ({
  name, description: name + " things", agents: [], kind: "github",
  source: `https://github.com/${repo}/tree/main/${folder}/${name}`,
});
const local = (name) => ({ name, description: name + " things", agents: [], kind: "folder", source: `${HOME}/.agents/skills/${name}` });

const SKILLS = [
  gh("esw-one", "esw"), gh("esw-two", "esw"), gh("esw-three", "esw"),
  gh("hls-one", "hls"), { ...gh("hls-two", "hls"), agents: ["gemini"] },
  gh("tool-one", "tools", "other/tool"),
  local("local-one"),
];
const INITIAL = {
  "esw-one": ["claude"], "esw-two": ["claude"], "esw-three": ["gemini"],
  "hls-one": ["claude"],
  "tool-one": ["claude"],
  "local-one": ["codex"],
};
const OFF = { "hls-two": ["gemini"] };

// dsh: the project is a subfolder of one DeepSeek Harness reads, so the
// project gives it none; hls-two it has from the Library itself, off here
function server(lang, posts, dsh = false) {
  let projectSkills = { ...INITIAL };
  let skillsOff = dsh ? { "hls-two": ["dsh", "gemini"] } : { ...OFF };
  const lib = () => ({
    dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
    agents: [agent("claude", "Claude Code"), agent("codex", "Codex"), agent("gemini", "Gemini"), ...(dsh ? [agent("dsh", "DeepSeek Harness")] : [])],
    instructions: { agents: [] }, servers: [], skills: dsh ? SKILLS.map((s) => s.name === "hls-two" ? { ...s, agents: ["gemini", "dsh"] } : s) : SKILLS, foundServers: [], foundSkills: [],
    projects: [{ dir: APP, name: "app", copy: false, skills: { ...projectSkills }, skillsOff: { ...skillsOff }, placed: [], servers: {}, wrote: {}, ...(dsh ? { dshRoot: HOME + "/code" } : {}) }],
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib() });
    if (url.pathname === "/api/library/projects/skills") {
      const b = req.postDataJSON();
      posts.push({ path: "projects/skills", ...b });
      for (const n of b.names) {
        if (b.agents.length) projectSkills[n] = b.agents;
        else delete projectSkills[n];
      }
      return route.fulfill({ json: { ...lib(), result: { changed: [], problems: [] } } });
    }
    if (url.pathname === "/api/library/projects/skill-off") {
      const b = req.postDataJSON();
      posts.push({ path: "projects/skill-off", ...b });
      for (const n of b.names) {
        if (b.agents.length) skillsOff[n] = b.agents;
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

const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a project group takes some of its skills for several agents in one go", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => { if (errors.length) console.log(errors); await browser.close(); });
    for (const lang of LANGS) {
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

        const card = page.locator("#view-library .lib-project").filter({ hasText: "~/code/app" });
        await card.locator(".lib-projhead").click();
        await card.locator(".lib-projskill").first().waitFor();
        const kit = card.locator(".lib-projgrouphead").filter({ hasText: "acme/kit" });
        const menu = page.locator(".proto-menu");
        const items = menu.locator(".pm-item");
        const names = () => items.evaluateAll((bs) => bs.map((b) => b.querySelector(".pm-name")?.textContent ?? b.textContent.trim()));
        const checked = () => items.evaluateAll((bs) => bs.map((b) => b.getAttribute("aria-checked")));
        const item = (name) => menu.locator(".pm-item").filter({ has: page.locator(".pm-name", { hasText: new RegExp("^" + name + "$") }) });

        // the group's heading carries the menu: its skills, its agents, Install
        await kit.locator(".lib-projgroupick").click();
        await menu.waitFor();
        assert.deepEqual((await names()).slice(0, 6), ["acme/kit", "esw-one", "esw-two", "esw-three", "hls-one", "hls-two"], "the whole group's skills under its name");
        assert.deepEqual((await names()).slice(7), ["Claude Code", "Codex", "Gemini"].concat([await names()].at(-1).at(-1)), "the agents after All agents, Install last");
        assert.equal((await checked()).filter((v) => v === "true").length, 0, "nothing ticked to start");
        assert.ok(await items.last().evaluate((b) => b.classList.contains("pm-go")), "the last item is Install");

        // the heading ticks the whole group, and takes it back
        await menu.locator(".pm-group", { hasText: "acme/kit" }).click();
        assert.deepEqual((await checked()).slice(0, 6), ["true", "true", "true", "true", "true", "true"], "the heading ticks every skill of the group");
        assert.equal((await checked())[7], "false", "and no agent");
        await menu.locator(".pm-group", { hasText: "acme/kit" }).click();
        assert.deepEqual((await checked()).slice(0, 6), ["false", "false", "false", "false", "false", "false"]);

        // two of its skills, two agents: one request, the agents they had kept
        await item("esw-one").click();
        await item("esw-two").click();
        await item("Claude Code").click();
        await item("Codex").click();
        assert.deepEqual(posts, [], "nothing is written while the menu is open");
        await menu.locator(".pm-go").click();
        await page.waitForFunction(() => document.querySelectorAll(".proto-menu").length === 0
          && [...document.querySelectorAll("#view-library .lib-projskill")].some((r) => r.textContent.includes("esw-one") && r.querySelector('.lib-ag.on[data-agent="codex"]')));
        assert.deepEqual(posts, [{ path: "projects/skills", dir: APP, names: ["esw-one", "esw-two"], agents: ["claude", "codex"] }], "one projects/skills write for both skills and both agents");
        const on = (name) => card.locator(".lib-projskill").filter({ hasText: name }).first().locator(".lib-ag.on[data-agent]").evaluateAll((cs) => cs.map((c) => c.dataset.agent).sort());
        assert.deepEqual(await on("esw-one"), ["claude", "codex"]);
        assert.deepEqual(await on("esw-two"), ["claude", "codex"]);
        assert.deepEqual(await on("esw-three"), ["gemini"], "a skill not ticked keeps its agents");

        // a skill the Library itself gives Gemini, off in this project: Gemini
        // gets it back there (projects/skill-off), no projects/skills write
        await kit.locator(".lib-projgroupick").click();
        await menu.waitFor();
        await item("hls-two").click();
        await item("Gemini").click();
        await menu.locator(".pm-go").click();
        await page.waitForFunction(() => document.querySelectorAll(".proto-menu").length === 0
          && [...document.querySelectorAll("#view-library .lib-projskill")].some((r) => r.textContent.includes("hls-two") && r.querySelector('.lib-ag.on[data-agent="gemini"]')));
        assert.deepEqual(JSON.parse(JSON.stringify(posts.slice(1))), [{ path: "projects/skill-off", dir: APP, names: ["hls-two"], agents: [] }], "a Library-given skill is turned back on through skill-off");

        // closed without Install: nothing written
        await kit.locator(".lib-projgroupick").click();
        await menu.waitFor();
        await item("hls-one").click();
        await item("Codex").click();
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => document.querySelectorAll(".proto-menu").length === 0);
        await page.waitForTimeout(300);
        assert.equal(posts.length, 2, "closing the menu without Install writes nothing");
        assert.deepEqual(await on("hls-one"), ["claude"]);

        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });

  test(engine + ": the menu offers only agents the project can give a skill to, and counts only the skills it changed", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const posts = [], errors = [];
    const ctx = await browser.newContext({ viewport: { width: 900, height: 1800 } });
    await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
    const page = await ctx.newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", server("en", posts, true));
    await page.goto("http://magpie.test/");
    await page.locator('button[data-view="library"]').click();
    const card = page.locator("#view-library .lib-project").filter({ hasText: "~/code/app" });
    await card.locator(".lib-projhead").click();
    await card.locator(".lib-projskill").first().waitFor();
    const menu = page.locator(".proto-menu");
    const names = () => menu.locator(".pm-name").allTextContents();
    const pick = (group) => card.locator(".lib-projgrouphead").filter({ hasText: group }).locator(".lib-projgroupick");

    // no skill of other/tool can reach DeepSeek Harness here
    await pick("other/tool").click();
    await menu.waitFor();
    const tools = await names();
    assert.ok(tools.includes("Gemini") && !tools.includes("DeepSeek Harness"), "other/tool offers " + tools);
    await page.keyboard.press("Escape");
    await menu.waitFor({ state: "detached" });

    // acme/kit has one: esw-one stays as it was, and isn't said to be on
    await pick("acme/kit").click();
    await menu.waitFor();
    for (const name of ["esw-one", "hls-two", "DeepSeek Harness"]) await menu.locator(".pm-item").filter({ has: page.locator(".pm-name", { hasText: new RegExp("^" + name + "$") }) }).click();
    await menu.locator(".pm-go").click();
    await page.waitForFunction(() => document.body.textContent.includes("on for DeepSeek Harness"));
    const text = await page.evaluate(() => document.body.textContent.match(/\S+(?: skills are| is) on for DeepSeek Harness/)[0]);
    assert.equal(text, "hls-two is on for DeepSeek Harness");
    assert.deepEqual(JSON.parse(JSON.stringify(posts)), [{ path: "projects/skill-off", dir: APP, names: ["hls-two"], agents: ["gemini"] }]);
    assert.deepEqual(errors, []);
    await ctx.close();
  });
}
