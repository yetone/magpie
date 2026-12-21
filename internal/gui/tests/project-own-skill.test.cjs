// Run with Node's test runner and Playwright on the module path; see README.md.
// (jasonidae on X) A skill the project keeps in its own folder stays under
// "Project's own" and is the project's: Use everywhere on that one skill is
// the only way it goes to the agents user-wide. A skill the library has by
// that name, or one in a folder no agent here reads, has no button. In every
// language and at a narrow width the button stays on its row. (Take over
// beside it: project-own-skill-takeover.test.cjs.)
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
const lib = (raised) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    agent("claude", "Claude Code", { projectSkills: ".claude/skills" }),
    agent("pi", "Pi", { projectSkills: ".agents/skills" }),
  ],
  instructions: { agents: [] }, servers: [], subagents: [], foundServers: [], foundSkills: [], hooks: [], hookAgents: [], plugins: [],
  skills: [skill("pdf", []), ...(raised ? [skill("mine", ["claude"])] : [])],
  projects: [{
    dir: DIR, name: "app", copy: false, skills: {}, placed: [], servers: {}, subagents: {}, plugins: {}, hooks: {}, wrote: {},
    own: { skills: [
      { name: "mine", path: ".claude/skills/mine", description: "Mine", ...(raised ? { library: "other" } : {}) },
      { name: "pdf", path: ".agents/skills/pdf", library: "other" },
      { name: "loose", path: ".omp/skills/loose" },
    ] },
  }],
});

function server(lang, posts) {
  let raised = false;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib(raised) });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST") {
      posts.push({ path: url.pathname, body: req.postDataJSON() });
      if (url.pathname === "/api/library/projects/skill-everywhere") raised = true;
      return route.fulfill({ json: { ...lib(raised), result: { changed: [], problems: [] } } });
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
// first scrolls it into view
const press = async (page, loc) => {
  const b = await loc.boundingBox();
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
  en: "Use everywhere", zh: "在所有项目中使用", "zh-TW": "在所有專案中使用",
  ja: "すべてのプロジェクトで使う", de: "Überall verwenden", ko: "전체에서 사용",
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a project's own skill goes everywhere only by its button", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) {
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
          assert.equal(await rows.count(), 3);
          assert.deepEqual(posts, [], "opening the card raises nothing");
          const mine = card.locator('.lib-projownrow[data-path=".claude/skills/mine"]');
          const go = mine.locator("button", { hasText: words[lang] });
          assert.equal(await go.count(), 1);
          assert.equal((await go.textContent()).trim(), words[lang]);
          assert.equal(await card.locator(".lib-projownrow button").count(), 2, "mine's Take over and Use everywhere; pdf (the library has another) and loose (no agent reads it) have none");
          // measured once the card has opened, both in one frame
          await still(go);
          const [r, b] = await mine.evaluate((row) => [row, row.querySelector("button")].map((e) => e.getBoundingClientRect().toJSON()));
          assert.ok(b.x >= r.x - 0.5 && b.x + b.width <= r.x + r.width + 0.5 && b.y >= r.y - 0.5 && b.y + b.height <= r.y + r.height + 0.5, `the button stays on its row: ${JSON.stringify({ r, b })}`);
          const sv = await page.evaluate(() => document.scrollingElement.scrollWidth <= document.scrollingElement.clientWidth);
          assert.ok(sv, "the page doesn't scroll sideways");
          await reach(page, go);
          await press(page, go);
          await page.waitForFunction(() => !document.querySelector('.lib-projownrow[data-path=".claude/skills/mine"] button'));
          assert.deepEqual(posts, [{ path: "/api/library/projects/skill-everywhere", body: { dir: DIR, path: ".claude/skills/mine" } }]);
          assert.equal(await rows.count(), 3, "the project keeps it as its own");
          await ctx.close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
