// Run with Node's test runner and Playwright on the module path; see README.md.
// (jasonidae on X) Take over on a skill under "Project's own" makes it the
// library's for that project alone: the page posts projects/skill-adopt
// with the project and the skill's path, says so in the reader's language,
// and the row leaves "Project's own" for the project's skills. A skill the
// library has the very same of (library "same") has Take over and no Use
// everywhere; one the library has another of (library "other"), or one in
// a folder no agent here reads, has neither. A refusal is said in the
// reader's language (api.go's said). In every language, at a narrow width,
// both buttons stay on their row.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/emo";
const DIR = HOME + "/code/app";
const agent = (id, name, more = {}) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json`, ...more });
const skill = (name, agents) => ({ name, description: "", agents, files: ["SKILL.md"] });
const lib = (taken) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    agent("claude", "Claude Code", { projectSkills: ".claude/skills" }),
    agent("pi", "Pi", { projectSkills: ".agents/skills" }),
  ],
  instructions: { agents: [] }, servers: [], subagents: [], foundServers: [], foundSkills: [], hooks: [], hookAgents: [], plugins: [],
  skills: [skill("pdf", []), skill("docx", []), ...(taken ? [skill("mine", [])] : [])],
  projects: [{
    dir: DIR, name: "app", copy: false, skills: taken ? { mine: ["claude"] } : {}, placed: taken ? [".claude/skills/mine"] : [], servers: {}, subagents: {}, plugins: {}, hooks: {}, wrote: {},
    own: { skills: [
      ...(taken ? [] : [{ name: "mine", path: ".claude/skills/mine", description: "Mine" }]),
      { name: "pdf", path: ".agents/skills/pdf", library: "same" },
      { name: "docx", path: ".agents/skills/docx", library: "other" },
      { name: "team", path: ".claude/skills/team" },
      { name: "loose", path: ".omp/skills/loose" },
    ] },
  }],
});

const GIT = "{name} is in the project's git, so the repository gives it to everyone who clones it: magpie leaves it as the project's own";

function server(lang, posts) {
  let taken = false;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib(taken) });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST") {
      const body = req.postDataJSON();
      posts.push({ path: url.pathname, body });
      if (url.pathname === "/api/library/projects/skill-adopt" && body.path === ".claude/skills/team") {
        return route.fulfill({ status: 400, json: { error: GIT.replace("{name}", "team"), code: "take_over", said: GIT, name: "team" } });
      }
      if (url.pathname === "/api/library/projects/skill-adopt") taken = true;
      return route.fulfill({ json: { ...lib(taken), result: { changed: [], problems: [] } } });
    }
    if (url.pathname === "/api/library/native") return route.fulfill({ json: [] });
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

// a click where the element is, as the reader's: Playwright's own click
// first scrolls it into view. The page draws the library again once its
// data comes, so the box is read once the element shown is the one to stay
const press = async (page, loc) => {
  let b = null;
  for (let i = 0; !b && i < 50; i++) {
    await loc.waitFor({ state: "visible" });
    b = await loc.boundingBox();
  }
  assert.ok(b, "nothing to press");
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
};

// a box that stays where it is over two frames
const still = async (loc) => {
  let last = "";
  for (;;) {
    const b = JSON.stringify(await loc.boundingBox());
    if (b === last) return;
    last = b;
    await loc.page().evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  }
};

// the reader wheels the library's view (not a click) till what they'll
// press is in sight there, above the tab bar a narrow window has at its
// foot, and presses it once the scroll has come to rest
const reach = async (page, loc) => {
  const v = await page.locator("#view-library").boundingBox();
  await page.mouse.move(v.x + v.width / 2, v.y + v.height / 2);
  for (let i = 0; i < 30; i++) {
    const b = await loc.boundingBox();
    if (b && await loc.evaluate((e, [x, y]) => e.contains(document.elementFromPoint(x, y)), [b.x + b.width / 2, b.y + b.height / 2])) {
      await page.evaluate(() => new Promise((done) => {
        const at = () => document.getElementById("view-library").scrollTop;
        let last = at(), rest = 0;
        const tick = () => { const now = at(); rest = now === last ? rest + 1 : 0; last = now; rest >= 5 ? done() : requestAnimationFrame(tick); };
        requestAnimationFrame(tick);
      }));
      return;
    }
    await page.mouse.wheel(0, b && b.y < v.y ? -120 : 120);
    await page.waitForTimeout(80);
  }
  assert.fail(`${loc} is never in sight: ${JSON.stringify(await loc.boundingBox())}`);
};

const words = {
  en: ["Take over", "Use everywhere", "mine is magpie's now, used in this project only", "team is in the project's git"],
  zh: ["接管", "在所有项目中使用", "mine 已由 magpie 接管，只在这个项目中使用", "team 在项目的 git 里"],
  "zh-TW": ["接管", "在所有專案中使用", "mine 已由 magpie 接管，只在這個專案中使用", "team 在專案的 git 裡"],
  ja: ["引き継ぐ", "すべてのプロジェクトで使う", "mine を magpie が引き継ぎました", "team はプロジェクトの git に入っていて"],
  de: ["Übernehmen", "Überall verwenden", "mine gehört jetzt magpie", "team ist im Git des Projekts"],
  ko: ["넘겨받기", "전체에서 사용", "이제 magpie가 mine 항목을 관리하며", "team 항목은 프로젝트의 git에 있어서"],
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Take over makes a project's own skill the library's for that project alone", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) {
      const [take, everywhere, done, refused] = words[lang];
      for (const width of [860, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const posts = [];
          const ctx = await browser.newContext({ viewport: { width, height: 760 } });
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, posts));
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          const card = page.locator("#view-library .lib-project");
          await card.waitFor();
          await press(page, card.locator(".lib-projhead"));
          const rows = card.locator(".lib-projownrow");
          await rows.first().waitFor();
          assert.equal(await rows.count(), 5);
          assert.deepEqual(posts, [], "opening the card takes nothing over");
          const row = (p) => card.locator(`.lib-projownrow[data-path="${p}"]`);
          const names = async (p) => (await row(p).locator("button").allTextContents()).map((s) => s.trim());
          assert.deepEqual(await names(".claude/skills/mine"), [take, everywhere]);
          assert.deepEqual(await names(".agents/skills/pdf"), [take], "the library's very same pdf: Take over alone");
          assert.deepEqual(await names(".agents/skills/docx"), [], "the library has another docx: neither");
          assert.equal(await card.locator('.lib-projownrow:not([data-path]) button').count(), 0, "loose (no agent reads it) has none");

          // both buttons stay on their row, the page doesn't scroll sideways
          const go = row(".claude/skills/mine").locator("button", { hasText: take });
          await still(go);
          const [r, ...bs] = await row(".claude/skills/mine").evaluate((e) => [e, ...e.querySelectorAll("button")].map((x) => x.getBoundingClientRect().toJSON()));
          for (const b of bs) assert.ok(b.x >= r.x - 0.5 && b.x + b.width <= r.x + r.width + 0.5 && b.y >= r.y - 0.5 && b.y + b.height <= r.y + r.height + 0.5, `a button leaves its row: ${JSON.stringify({ r, b })}`);
          assert.ok(await page.evaluate(() => document.scrollingElement.scrollWidth <= document.scrollingElement.clientWidth), "the page doesn't scroll sideways");

          // a refusal is said in the reader's language, the row left
          const team = row(".claude/skills/team").locator("button", { hasText: take });
          await reach(page, team);
          await press(page, team);
          await page.locator("#status", { hasText: refused }).waitFor();
          assert.equal(await row(".claude/skills/team").count(), 1);

          await reach(page, go);
          await press(page, go);
          await page.locator("#status", { hasText: done }).waitFor();
          await row(".claude/skills/mine").waitFor({ state: "detached" });
          assert.deepEqual(posts, [
            { path: "/api/library/projects/skill-adopt", body: { dir: DIR, path: ".claude/skills/team" } },
            { path: "/api/library/projects/skill-adopt", body: { dir: DIR, path: ".claude/skills/mine" } },
          ]);
          assert.equal(await rows.count(), 4, "mine left Project's own");
          await ctx.close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
