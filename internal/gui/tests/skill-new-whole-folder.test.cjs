// Run with Node's test runner and Playwright on the module path; see README.md.
// vizmoe42 on X: every skill of a repository's folder was in the library,
// the repository added one, and an update brought in only the skills the
// library had. A skill added to a folder the user took whole (auto) is
// counted in the heading's Update, and Update takes it in; one from a
// folder the user picked some of is offered only, to Add or Ignore. In
// English and Chinese, at 860px and 440px, in Chromium and WebKit. No
// backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/viz";
const REPO = "cursor/plugins";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills` });
const sk = (name) => ({ name, description: name + " skill", kind: "github", source: `https://github.com/${REPO}/tree/main/pstack/skills/${name}`, agents: ["claude", "codex"], check: { name, status: "current" } });
const fresh = (name, auto) => ({ id: `https://github.com/${REPO}/tree/main/pstack/skills/${name}`, name, description: name, repo: REPO, path: "pstack/skills/" + name, from: `https://github.com/${REPO}/tree/main/pstack/skills`, agents: ["claude", "codex"], ...(auto ? { auto: true } : {}) });
const lib = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers: [], skills: st.skills, foundServers: [], projects: [], foundSkills: [],
  newSkills: st.newSkills,
});

function server(lang, posts, st) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib(st) });
    if (url.pathname === "/api/library/skills/add-new") {
      const { names } = req.postDataJSON();
      posts.push({ what: "add-new", names });
      const hit = st.newSkills.filter((n) => names.includes(n.id));
      st.newSkills = st.newSkills.filter((n) => !names.includes(n.id));
      st.skills = [...st.skills, ...hit.map((n) => sk(n.name))];
      return route.fulfill({ json: { ...lib(st), result: { changed: ["claude", "codex"], installed: hit.map((n) => n.name) } } });
    }
    if (url.pathname.startsWith("/api/library/skills/update")) {
      const body = req.postDataJSON() || {};
      posts.push({ what: url.pathname.split("/").pop(), ...body });
      const hit = st.newSkills.filter((n) => (body.new || []).includes(n.id));
      st.newSkills = st.newSkills.filter((n) => !hit.includes(n));
      st.skills = [...st.skills.map((s) => (body.names || []).includes(s.name) ? sk(s.name) : s), ...hit.map((n) => sk(n.name))];
      return route.fulfill({ json: { ...lib(st), result: { updated: body.names || [], installed: hit.map((n) => n.name) } } });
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

const press = async (page, loc) => {
  const b = await loc.boundingBox();
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
};

const words = {
  en: { update2: "Update 2", update: "Update 1", tip: "Adds it to the library for Claude Code, Codex, which have its repository's other skills", installed: "1 skill installed" },
  zh: { update2: "更新 2 个", update: "更新 1 个", tip: "加入资源库并分配给 Claude Code, Codex（它们已有同仓库的其他技能）", installed: "已安装 1 个技能" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Update takes in what a folder taken whole added", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const width of [860, 440]) for (const lang of ["en", "zh"]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = words[lang], posts = [];
        const st = { skills: [sk("architect"), sk("arena")], newSkills: [fresh("no-prose", true), fresh("picked-out", false)] };
        const ctx = await browser.newContext({ viewport: { width, height: 1400 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posts, st));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        await page.locator("#view-library .lib-body:not(.lib-skel) .lib-row").first().waitFor();
        const v = page.locator("#view-library");
        // both are listed; only the one from the folder taken whole is counted
        assert.deepEqual(await v.locator(".lib-newskill .name").allTextContents(), ["no-prose", "picked-out"]);
        const up = v.locator(".lib-skillshead button.lib-updall:not(.lib-select):not(.lib-barmore)");
        assert.equal((await up.textContent()).trim(), w.update);
        assert.equal(await up.getAttribute("title"), w.tip);
        const box = await up.boundingBox();
        assert(box && box.x >= 0 && box.x + box.width <= width, `Update out of view: ${JSON.stringify(box)}`);

        await press(page, up);
        await page.waitForTimeout(300);
        assert.deepEqual(posts, [{ what: "add-new", names: [fresh("no-prose").id] }]);
        assert.equal((await page.locator("#status").textContent()).trim(), w.installed);
        assert.deepEqual(await v.locator(".lib-newskill .name").allTextContents(), ["picked-out"], "the one picked out stays offered");
        assert.equal(await v.locator(".lib-skillshead button.lib-updall:not(.lib-select):not(.lib-barmore):not(.lib-updallnow)").count(), 0, "nothing left to update");
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}

// #9244 (JJasonSun on Discord): an update of the skills named takes in
// nothing it wasn't given. The heading's Update counts a changed skill
// and a folder taken whole's new one, and sends both, the new one by ID;
// the one from a folder picked in part isn't sent.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Update of a changed skill sends the folder's new one by ID", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const width of [860, 440]) for (const lang of ["en", "zh"]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = words[lang], posts = [];
        const stale = { ...sk("architect"), check: { name: "architect", status: "update" } };
        const st = { skills: [stale, sk("arena")], newSkills: [fresh("no-prose", true), fresh("picked-out", false)] };
        const ctx = await browser.newContext({ viewport: { width, height: 1400 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posts, st));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        await page.locator("#view-library .lib-body:not(.lib-skel) .lib-row").first().waitFor();
        const v = page.locator("#view-library");
        const up = v.locator(".lib-skillshead button.lib-updall:not(.lib-select):not(.lib-barmore)");
        assert.equal((await up.textContent()).trim(), w.update2);
        await press(page, up);
        await page.waitForTimeout(300);
        assert.deepEqual(posts, [{ what: "update-some", names: ["architect"], new: [fresh("no-prose").id] }]);
        assert.deepEqual(await v.locator(".lib-newskill .name").allTextContents(), ["picked-out"], "the one picked out stays offered");
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
