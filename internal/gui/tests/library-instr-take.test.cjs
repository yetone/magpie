// Run with Node's test runner and Playwright on the module path; see README.md.
// #12087: an agent's edit of its instructions file had no way back into the
// shared text but by hand. An agent's row whose file was edited has Take
// into the library beside Write the library's text again: it posts that
// agent in take, says so in a toast, and the row is as any other after it.
// A row not edited has neither. Chromium and WebKit, in every language,
// narrow and wide. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/me";
const NAMES = { claude: "Claude Code", codex: "Codex" };
const field = { key: "model", label: "model", value: "", options: [] };
const row = (id, edited) => ({ agent: id, name: NAMES[id], icon: "generic", path: `${HOME}/.${id}/AGENTS.md`, on: true, extra: "", ...(edited ? { edited: true } : {}) });
const library = (edited) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: Object.keys(NAMES).map((id) => ({ id, name: NAMES[id], icon: "generic", instructions: `${HOME}/.${id}/AGENTS.md` })),
  instructions: { shared: "Use tabs.", sets: [{ id: "default", name: "", on: true, text: "Use tabs." }], agents: [row("claude", edited), row("codex", false)] },
  servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
});

function server(lang, posts) {
  let edited = true;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: Object.keys(NAMES).map((id) => ({ id, name: NAMES[id], path: `~/.${id}`, icon: "generic", wired: true, fields: [field] })), profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library/instructions/save") {
      posts.push(JSON.parse(req.postData()));
      edited = false;
      return json({ ...library(edited), result: { changed: [], problems: [] } });
    }
    if (url.pathname === "/api/library") return json(library(edited));
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const view = "#view-library";
const { I18N } = strings();
const say = (lang, key, v = {}) => (lang === "en" ? key : I18N[lang][key]).replace(/\{(\w+)\}/g, (_, k) => v[k]);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an agent's edited file is taken into the library from its row", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      for (const width of [420, 1000]) {
        await t.test(`${lang} ${width}`, async () => {
          const posts = [];
          const ctx = await browser.newContext({ viewport: { width, height: 760 } });
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
          const page = await ctx.newPage();
          page.on("pageerror", (e) => errors.push(e.message));
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          await page.route("http://magpie.test/**", server(lang, posts));
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          const rowOf = (id) => page.locator(`${view} .lib-list > .lib-row`).filter({ hasText: NAMES[id] }).first();
          const detail = (id) => page.locator(`${view} [data-detail="agent:${id}"]`);
          const name = (key) => ({ name: say(lang, key), exact: true });
          await rowOf("codex").click();
          await detail("codex").waitFor();
          assert.equal(await detail("codex").getByRole("button", name("Take into the library")).count(), 0);
          await rowOf("claude").click();
          const take = detail("claude").getByRole("button", name("Take into the library"));
          const rewrite = detail("claude").getByRole("button", name("Write the library's text again"));
          await take.waitFor();
          assert.equal(await rewrite.count(), 1);
          assert.equal(await take.getAttribute("title"), say(lang, "Puts what was changed in {agent}'s files into the shared text, for every agent that gets it", { agent: "Claude Code" }));
          // both words whole, inside the row's detail and not on each other
          const [d, a, b] = await Promise.all([detail("claude").boundingBox(), take.boundingBox(), rewrite.boundingBox()]);
          for (const x of [a, b]) assert(x.x >= d.x && x.x + x.width <= d.x + d.width + 0.5, "the button is inside the detail");
          assert(a.x + a.width <= b.x || a.y + a.height <= b.y, "the two buttons are apart");
          assert.deepEqual(await page.evaluate(() => [document.documentElement.scrollWidth <= innerWidth, scrollX]), [true, 0]);
          await take.click();
          await page.getByText(say(lang, "{agent}'s changes are in the library now", { agent: "Claude Code" }), { exact: true }).first().waitFor();
          assert.deepEqual(posts, [{ take: ["claude"] }]);
          await take.waitFor({ state: "detached" });
          assert.equal(await rewrite.count(), 0);
          await ctx.close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
