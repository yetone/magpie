// Run with Node's test runner and Playwright on the module path; see README.md.
// ggbr on Discord: Library › Instructions opened with DeepSeek Harness
// (set up, its file off) as a row and Codex and Antigravity (not set up,
// off too) folded into one row, "Codex, Antigravity · Antigravity CLI",
// with nothing to say why the two were folded and the third not. A fold
// of the agents the Agents page has under Not set up now waits for three
// or more rows, as folding two into one saves a row and hides them, and
// the row says Not set up. Chromium and WebKit, English and Chinese,
// narrow and wide. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "C:\\Users\\ggbr";
const NAMES = { dsh: "DeepSeek Harness", codex: "Codex", antigravity: "Antigravity", agy: "Antigravity CLI", cursor: "Cursor", gemini: "Gemini CLI" };
const field = (value) => ({ key: "model", label: "model", value, options: value ? [{ value, label: value, icon: "generic" }] : [] });
// DeepSeek Harness is set up; the rest have nothing set
const stateAgents = (ids) => ids.map((id) => ({ id, name: NAMES[id], path: `~/.${id}/settings.json`, icon: "generic", wired: id === "dsh", fields: [field(id === "dsh" ? "deepseek-v4" : "")] }));
const row = (id, extra = {}) => ({ agent: id, name: NAMES[id], icon: "generic", path: `${HOME}\\.${id}\\AGENTS.md`, on: false, extra: "", ...extra });
// Antigravity's app and agy read one file: one row (b1473e38b8)
const rows = (ids) => ids.filter((id) => id !== "agy").map((id) => (id === "antigravity" ? row(id, { name: "Antigravity · Antigravity CLI", icon: "antigravity-color", path: `${HOME}\\.gemini\\GEMINI.md`, same: ["agy"] }) : row(id)));
const library = (ids) => ({
  dir: `${HOME}\\.magpie\\library`, backups: `${HOME}\\.magpie\\backups`, home: HOME,
  agents: ids.map((id) => ({ id, name: NAMES[id], icon: id.startsWith("a") ? "antigravity-color" : "generic", instructions: `${HOME}\\.${id}\\AGENTS.md`,
    ...(id === "agy" ? { sameSkills: ["antigravity"] } : id === "antigravity" ? { sameSkills: ["agy"] } : {}) })),
  instructions: { shared: "", sets: [{ id: "default", name: "", on: false, text: "" }], agents: rows(ids) },
  servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
});

function server(lang, ids) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: stateAgents(ids), profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(library(ids));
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
async function open(browser, lang, width, ids, errors) {
  const ctx = await browser.newContext({ viewport: { width, height: 760 } });
  await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => errors.push(e.message));
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  await page.route("http://magpie.test/**", server(lang, ids));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  await page.locator(`${view} .lib-body:not(.lib-skel) .lib-list > .lib-row`).first().waitFor();
  return { ctx, page };
}
// the agents' list, not the sets'
const listed = (page) => page.locator(`${view} .lib-list:not(:has(> .lib-set))`).first().evaluate((l) => [...l.children].map((r) =>
  r.classList.contains("lib-hubfolded") ? "fold" : r.querySelector(".name")?.firstChild?.textContent).filter(Boolean));

const { I18N } = strings();
const say = (lang, key, v = {}) => (lang === "en" ? key : I18N[lang][key]).replace(/\{(\w+)\}/g, (_, k) => v[k]);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Instructions folds agents not set up only when three or more, and says why", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["en", "zh"]) {
      for (const width of [420, 1000]) {
        await t.test(`${lang} ${width} ggbr's three rows`, async () => {
          const { ctx, page } = await open(browser, lang, width, ["dsh", "codex", "antigravity", "agy"], errors);
          await page.waitForTimeout(200);
          // every row on open, none folded: two not set up beside one set up
          assert.deepEqual(await listed(page), ["DeepSeek Harness", "Codex", "Antigravity · Antigravity CLI"]);
          assert.equal(await page.locator(`${view} .lib-hubfolded`).count(), 0);
          assert.deepEqual(await page.evaluate(() => [document.documentElement.scrollWidth <= innerWidth, scrollX]), [true, 0]);
          await ctx.close();
        });
        await t.test(`${lang} ${width} four not set up: folded, and it says Not set up`, async () => {
          const { ctx, page } = await open(browser, lang, width, ["dsh", "codex", "antigravity", "agy", "cursor", "gemini"], errors);
          const fold = page.locator(`${view} .lib-list > .lib-hubfolded`);
          await fold.waitFor();
          assert.deepEqual(await listed(page), ["DeepSeek Harness", "fold"]);
          assert.equal((await fold.locator(".name").textContent()).trim(), say(lang, "{first} and {n} more", { first: "Codex, Antigravity · Antigravity CLI", n: 2 }));
          assert.equal(await fold.locator(".lib-foldwhy").textContent(), say(lang, "Not set up"));
          // the note and the chevron stay on the row's one line
          const [r, w] = await Promise.all([fold.boundingBox(), fold.locator(".lib-foldwhy").boundingBox()]);
          assert(w.x + w.width <= r.x + r.width && w.y >= r.y && w.y + w.height <= r.y + r.height, "Not set up sits inside the row");
          await fold.click();
          await page.waitForFunction(() => !document.querySelector("#view-library .lib-hubfolded"));
          assert.deepEqual(await listed(page), ["DeepSeek Harness", "Codex", "Antigravity · Antigravity CLI", "Cursor", "Gemini CLI"]);
          assert.deepEqual(await page.evaluate(() => [document.documentElement.scrollWidth <= innerWidth, scrollX]), [true, 0]);
          await ctx.close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
