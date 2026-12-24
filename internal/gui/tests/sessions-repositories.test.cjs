// Run with Node's test runner and Playwright on the module path; see README.md.
// Usage › Sessions counts a git repository once, whichever clone or worktree
// of it a session ran in, and its Projects chart the other computers' use of
// it too (cheez_ai on X: "how do I group sessions by GitHub or GitLab
// repository? I'd like one repository's usage across my computers"). The
// API is faked as the server answers it: repos says which repository each
// folder is in, others what the other computers spent in each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, process.env.MAGPIE_SESS_ASSETS || "../assets");
const day = "2026-12-20", prev = "2026-12-19";
const APP = "github.com/acme/app", OTHER = "gitlab.com/north/app", SITE = "github.com/acme/site", AWAY = "github.com/acme/firmware";
const repos = { "/src/app": APP, "/src/app-again": APP, "/work/trees/fix-login": APP, "/src/other": OTHER, "/src/site": SITE };
const use = (cwd, input, model = "claude-opus-5-5", agent = "claude") => ({ agent, cwd, model, input, output: 0, cache_read: 0, cache_write: 0, cost: input / 1e6, priced: true });
const days = [
  { date: prev, usage: [use("/src/app", 300000), use("/src/other", 150000, "gpt-6", "codex")], active: [] },
  { date: day, usage: [use("/src/app-again", 200000), use("/work/trees/fix-login", 100000), use("/src/site", 90000), use("/home/me/notes", 50000)], active: [] },
];
const away = (computer, repo, input, model = "claude-opus-5-5", agent = "claude") => ({ computer, repo, agent, model, input, output: 0, cache_read: 0, cache_write: 0, cost: input / 1e6, priced: true });
const others = [away("Studio", APP, 400000), away("Laptop", APP, 50000, "gpt-6", "codex"), away("Studio", AWAY, 120000)];
const session = (id, cwd, model = "claude-opus-5-5", agent = "claude") => ({ agent, id, name: agent === "codex" ? "Codex" : "Claude Code", title: "In " + cwd, cwd, start: day + "T08:00:00Z", last: day + "T09:00:00Z", models: [{ model, input: 1000, output: 1, priced: true }], input: 1000, output: 1, cost: 0, resume: "", path: "/test/" + id });
const sessions = [session("a", "/src/app"), session("b", "/src/app-again"), session("c", "/work/trees/fix-login"), session("d", "/src/other", "gpt-6", "codex"), session("e", "/src/site"), session("f", "/home/me/notes")];

const T = {
  en: { projects: "Projects", every: "All computers", here: "This computer", tokens: "{n} tokens", only: "Click to show only this", again: "Click again to show every one" },
  zh: { projects: "项目", every: "全部电脑", here: "本机", tokens: "{n} token", only: "点击只看这一项", again: "再点一次显示全部" },
};

// answer is what the page is given now; asked are the overviews' queries
function serve(lang, theme, answer, asked) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/sessions/progress") return json({ indexing: false });
    if (url.pathname === "/api/sessions") return json({ sessions, dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: prev, to: day, days, agents: { claude: "Claude Code", codex: "Codex" }, ...answer });
    if (url.pathname === "/api/sessions/overview") {
      asked.push(url.searchParams);
      return json({ count: 6, median: 1000, p90: 2000, days: [2, 4], messages: [3, 5], output: [0, 0], top: { tokens: [], cost: [], active: [] } });
    }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const bars = (page) => page.locator("#sessProjects .sess-bar").evaluateAll((rs) => rs.map((r) => ({
  tag: r.tagName, name: r.querySelector(".n").textContent, n: r.querySelector(".v").textContent, tip: r.title.split("\n") })));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, width, theme] of [["en", 1100, "light"], ["zh", 980, "light"], ["zh", 420, "dark"]]) {
    test(`${engine} ${lang} ${width}px: a repository's sessions are counted together`, async (t) => {
      const w = T[lang], n = (x) => w.tokens.replace("{n}", x);
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const context = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce", timezoneId: "Asia/Shanghai" });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], asked = [], answer = {};
      page.on("pageerror", (e) => errors.push(e.message));
      const shot = async (name, el) => {
        if (!process.env.ARTIFACT_DIR) return;
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await (el || page).screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}.png`) });
      };
      t.after(() => browser.close());
      await page.clock.install({ time: new Date(day + "T12:00:00Z") });
      await page.route("**/*", serve(lang, theme, answer, asked));
      await page.addInitScript(() => { localStorage.setItem("magpie.usageTab", "sessions"); localStorage.setItem("magpie.sessRange", "all"); });
      // the page's own poll, fifteen seconds on, with another answer
      const poll = async (next, until) => {
        for (const k of Object.keys(answer)) delete answer[k];
        Object.assign(answer, next);
        await page.clock.runFor(16000);
        await page.waitForFunction(until);
      };
      await page.goto("http://magpie.test/?view=usage");
      await page.locator("#sessGrid:not([hidden])").waitFor();
      const head = page.locator("#sessProjects .label"), tile = page.locator("#sessStats .kpi").last();

      // no folder's repository known: each folder by itself, as before
      assert.deepEqual((await bars(page)).map((b) => b.name), ["app", "app-again", "other", "fix-login", "site", "notes"]);
      assert.equal(await tile.locator("b").textContent(), "6");
      // the folder picked now is in a repository at the next poll
      await page.locator("#sessProjects .sess-bar", { hasText: "app-again" }).click();
      await page.waitForFunction(() => document.querySelectorAll("#sessList .sess-item").length === 1);
      assert.equal(asked.at(-1).get("cwd"), "/src/app-again");
      assert.equal(asked.at(-1).get("repo"), null);
      await poll({ repos }, () => document.querySelectorAll("#sessList .sess-item").length === 3);
      assert.equal(await page.locator("#sessFolder span").first().textContent(), "acme/app");
      assert.equal(asked.at(-1).get("repo"), APP);
      assert.equal(asked.at(-1).get("cwd"), null);
      assert.equal(await tile.locator("b").textContent(), "1");
      const picked = (await bars(page)).find((b) => b.name === "acme/app");
      assert.deepEqual(picked.tip, [APP, "/src/app", "/src/app-again", "/work/trees/fix-login", w.again]);
      await page.locator("#sessProjects .sess-bar.on").click();

      // every one: a repository once, two of one name told apart, a folder
      // in none as it was, and nothing said of other computers
      await page.waitForFunction(() => document.querySelectorAll("#sessList .sess-item").length === 6);
      assert.deepEqual((await bars(page)).map((b) => [b.name, b.n]), [["acme/app", "600K"], ["north/app", "150K"], ["site", "90.0K"], ["notes", "50.0K"]]);
      assert.equal(await tile.locator("b").textContent(), "4");
      assert.match(await tile.locator("small").textContent(), /67%.*acme\/app|acme\/app.*67%/);
      assert.equal(await head.textContent(), w.projects);
      assert.deepEqual((await bars(page)).at(-1).tip, ["/home/me/notes", w.only]);
      await shot("this-computer");

      // the pick has each once, found by any of its folders too
      await page.locator("#sessFolder").click();
      await page.locator(".sess-menu .sc-q").fill("fix-login");
      const found = page.locator(".sess-menu .sc-list .pm-item");
      await page.waitForFunction(() => document.querySelectorAll(".sess-menu .sc-list .pm-item").length === 1);
      assert.equal(await found.locator(".pm-name").textContent(), "acme/app");
      assert.equal(await found.locator(".pm-note").textContent(), APP + " · " + n("600K"));
      assert.equal(await found.getAttribute("title"), [APP, "/src/app", "/src/app-again", "/work/trees/fix-login"].join("\n"));
      await page.keyboard.press("Escape");

      // two other computers' days came in: the chart counts them and says so;
      // the tiles stay this computer's
      const was = await page.locator("#sessStats").textContent();
      await poll({ repos, others }, () => document.querySelectorAll("#sessProjects .sess-bar").length === 5);
      assert.equal(await head.textContent(), w.projects + " · " + w.every);
      const all = await bars(page);
      assert.deepEqual(all.map((b) => [b.name, b.n, b.tag]), [["acme/app", "1.1M", "BUTTON"], ["north/app", "150K", "BUTTON"], ["firmware", "120K", "DIV"], ["site", "90.0K", "BUTTON"], ["notes", "50.0K", "BUTTON"]]);
      assert.deepEqual(all[0].tip, [APP, "/src/app", "/src/app-again", "/work/trees/fix-login", w.here + " · " + n("600K"), "Studio · " + n("400K"), "Laptop · " + n("50.0K"), w.only]);
      assert.deepEqual(all[2].tip, [AWAY, "Studio · " + n("120K")]);
      assert.equal(await page.locator("#sessStats").textContent(), was);
      if (process.env.ARTIFACT_DIR) { // the chart whole, clear of a narrow window's tabs
        await page.evaluate(() => document.activeElement?.blur());
        await page.mouse.move(width / 2, 700);
        await page.mouse.wheel(0, (await page.locator("#sessProjects").boundingBox()).y - 300);
        await page.waitForTimeout(400);
      }
      await shot("all-computers");
      await shot("projects", page.locator("#sessProjects"));

      // one only another computer had can't be picked, and doesn't look it
      const gone = page.locator("#sessProjects .sess-bar.away");
      const bg = (l) => l.evaluate((e) => getComputedStyle(e).backgroundColor);
      const rest = await bg(gone);
      await gone.hover();
      assert.equal(await bg(gone), rest);
      const before = asked.length;
      await gone.click();
      assert.equal(await page.locator("#sessProjects .sess-bar.on").count(), 0);
      assert.equal(asked.length, before);
      const own = page.locator("#sessProjects .sess-bar", { hasText: "site" });
      const plain = await bg(own);
      await own.hover();
      assert.notEqual(await bg(own), plain);

      // under an agent, the other computers' part is that agent's
      await page.locator("#sessAgent").click();
      await page.locator(".sess-menu .pm-item", { hasText: "Codex" }).click();
      await page.waitForFunction(() => document.querySelectorAll("#sessProjects .sess-bar").length === 2);
      assert.deepEqual((await bars(page)).map((b) => [b.name, b.n, b.tag]), [["north/app", "150K", "BUTTON"], ["acme/app", "50.0K", "DIV"]]);

      const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      assert.ok(wide <= 0, "the page scrolls sideways by " + wide);
      assert.deepEqual(errors, []);
    });
  }
}
