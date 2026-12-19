// Run with Node's test runner and Playwright on the module path; see README.md.
// qingnianxiaozhe on X: after the skills were brought into the Library, new
// ones keep turning up in ~/.agents/skills and the agents' own folders (npx
// skills, a company CLI, skill-creator), and each had to be brought in and
// handed over by hand. A line over the install card says how many are new
// and takes them over in one click: it posts their names, the line goes and
// the toast names the agents they went to. Not now posts them to be left
// where they are, still on In your agents' part (the Skills tab is in
// parts, the line on the library's). A clicked button scrolls nothing; in
// English and Chinese.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/qing";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills` });
const found = [
  { name: "grilling", description: "Grill a plan", agents: ["codex"], shared: `${HOME}/.agents/skills/grilling` },
  { name: "orca-cli", description: "Orca", agents: ["pi"], shared: `${HOME}/.agents/skills/orca-cli` },
];
const skills = [
  { name: "pdf", description: "Read PDFs", agents: ["claude", "codex"] },
  { name: "docx", description: "Write Word files", agents: ["claude", "codex"] },
];
const lib = (left, taken) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex"), agent("pi", "Pi")],
  instructions: { agents: [] }, servers: [], foundServers: [], projects: [],
  skills: [...skills, ...taken.map((f) => ({ name: f.name, description: f.description, agents: ["claude", "codex"] }))],
  foundSkills: left, newFoundSkills: left.map((f) => f.name), takeOverAgents: ["claude", "codex"],
});

function server(lang, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib(found, []) });
    if (url.pathname === "/api/library/skills/take-over") {
      const { names } = req.postDataJSON();
      posts.push(["take-over", names]);
      const taken = found.filter((f) => names.includes(f.name));
      return route.fulfill({ json: { ...lib(found.filter((f) => !names.includes(f.name)), taken), result: { changed: ["claude", "codex", "pi"] } } });
    }
    if (url.pathname === "/api/library/skills/leave-found") {
      const { names } = req.postDataJSON();
      posts.push(["leave-found", names]);
      return route.fulfill({ json: { ...lib(found, []), newFoundSkills: [] } });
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

const scrolled = (page) => page.evaluate(() => [window.scrollX, window.scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop || e.scrollLeft).map((e) => `${e.className}:${e.scrollTop},${e.scrollLeft}`)].join(" "));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": take over the skills found since", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const open = async (lang, posts, width = 980) => {
      const ctx = await browser.newContext({ viewport: { width, height: 800 } });
      await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, posts));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator("#view-library .lib-body:not(.lib-skel) .lib-row").first().waitFor();
      return page;
    };
    const line = (page) => page.locator("#view-library .lib-newfound-row");

    await t.test("in English: taken over in one click", async () => {
      const posts = [];
      const page = await open("en", posts);
      assert.equal(await line(page).count(), 1);
      assert.equal((await line(page).locator(".name").textContent()).trim(), "2 new skills in your agents");
      assert.equal((await line(page).locator(".sub").textContent()).trim(), "grilling, orca-cli");
      const take = line(page).locator("button.lib-takeover");
      assert.equal((await take.textContent()).trim(), "Take over");
      assert.match(await take.getAttribute("title"), /give them to Claude Code, Codex, as most of your skills are/);
      // it sits over the install card, with room between them
      const gap = await page.evaluate(() => {
        const a = document.querySelector("#view-library .lib-newfound").getBoundingClientRect();
        const b = document.querySelector("#view-library .lib-newfound").nextElementSibling.getBoundingClientRect();
        return b.top - a.bottom;
      });
      assert.ok(gap >= 8, "room under the line: " + gap);
      const before = await scrolled(page);
      await take.click();
      await page.waitForTimeout(300);
      assert.deepEqual(posts, [["take-over", ["grilling", "orca-cli"]]]);
      assert.equal(await line(page).count(), 0, "the line is gone");
      assert.equal((await page.locator("#status").textContent()).trim(), "2 skills are in the library now, for Claude Code, Codex");
      assert.equal(await scrolled(page), before, "the click scrolls nothing");
    });

    await t.test("in Chinese: Not now leaves them", async () => {
      const posts = [];
      const page = await open("zh", posts);
      assert.equal((await line(page).locator(".name").textContent()).trim(), "Agent 中有 2 个新技能");
      assert.equal((await line(page).locator("button.lib-takeover").textContent()).trim(), "接管");
      const leave = line(page).locator("button.lib-leavefound");
      assert.equal((await leave.textContent()).trim(), "暂不");
      const before = await scrolled(page);
      await leave.click();
      await page.waitForTimeout(300);
      assert.deepEqual(posts, [["leave-found", ["grilling", "orca-cli"]]]);
      assert.equal(await line(page).count(), 0, "the line is gone");
      assert.equal(await scrolled(page), before, "the click scrolls nothing");
      await page.locator('#view-library .lib-skillparts .opt[data-seg="found"]').click();
      await page.locator("#view-library .lib-foundhead").waitFor();
      assert.equal(await page.locator("#view-library .lib-found").count(), 2, "they are still under In your agents");
    });

    await t.test("narrow: the line fits", async () => {
      const page = await open("de", [], 420);
      const box = await line(page).boundingBox();
      const take = await line(page).locator("button.lib-takeover").boundingBox();
      assert.ok(take.x + take.width <= box.x + box.width + 0.5, "Take over stays in the row");
    });

    assert.deepEqual(errors, []);
  });
}
