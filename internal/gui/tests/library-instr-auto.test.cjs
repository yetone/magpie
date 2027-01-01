// Run with Node's test runner and Playwright on the module path; see README.md.
// An agent's edit of its instructions file can go into the library by itself
// (AXmake110 on X: pressing Take into the library each time is slow). The
// switch is under the agents, in Advanced: folded while it is off, open
// while it is on, saved as takeEdits, and off until it is turned on.
// Chromium and WebKit, in every language, narrow and wide. No backend: the
// API is faked here.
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
const row = (id) => ({ agent: id, name: NAMES[id], icon: "generic", path: `${HOME}/.${id}/AGENTS.md`, on: true, extra: "" });
const library = (on) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: Object.keys(NAMES).map((id) => ({ id, name: NAMES[id], icon: "generic", instructions: `${HOME}/.${id}/AGENTS.md` })),
  instructions: { shared: "Use tabs.", sets: [{ id: "default", name: "", on: true, text: "Use tabs." }], agents: [row("claude"), row("codex")], takeEdits: on },
  servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
});

function server(lang, posts, on) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: Object.keys(NAMES).map((id) => ({ id, name: NAMES[id], path: `~/.${id}`, icon: "generic", wired: true, fields: [field] })), profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library/instructions/save") {
      const body = JSON.parse(req.postData());
      posts.push(body);
      if ("takeEdits" in body) on = body.takeEdits;
      return json({ ...library(on), result: { changed: [], problems: [] } });
    }
    if (url.pathname === "/api/library") return json(library(on));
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
const say = (lang, key) => lang === "en" ? key : I18N[lang][key];
const KEY = "Take agents' edits into the library automatically";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": agents' edits are taken by themselves once switched on", async (t) => {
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
          const open = async (on) => {
            const page = await ctx.newPage();
            page.on("pageerror", (e) => errors.push(e.message));
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            await page.route("http://magpie.test/**", server(lang, posts, on));
            await page.goto("http://magpie.test/");
            await page.locator('button[data-view="library"]').click();
            const more = page.locator(`${view} details.lib-instrmore`);
            await more.waitFor();
            return { page, more, knob: more.getByRole("switch", { name: say(lang, KEY), exact: true }) };
          };
          const { page, more, knob } = await open(false);
          assert.equal(await more.evaluate((d) => d.open), false, "folded while it is off");
          await more.locator("summary").click();
          await knob.waitFor();
          assert.equal(await knob.getAttribute("aria-checked"), "false", "off until it is turned on");
          assert.deepEqual(posts, [], "opening the fold saves nothing");
          // the words are whole and apart from the switch, and nothing
          // scrolls sideways
          const words = more.locator(".lib-instrtake .name");
          assert.equal(await words.textContent(), say(lang, KEY));
          assert(await words.evaluate((n) => n.scrollWidth <= n.clientWidth), "the name is cut off");
          const [r, w, k] = await Promise.all([more.locator(".lib-instrtake").boundingBox(), words.boundingBox(), knob.boundingBox()]);
          assert(w.x + w.width <= k.x && k.x + k.width <= r.x + r.width + 0.5 && w.y >= r.y && w.y + w.height <= r.y + r.height + 0.5, `the name and its switch are in the row, apart: ${JSON.stringify([r, w, k])}`);
          assert.deepEqual(await page.evaluate(() => [document.documentElement.scrollWidth <= innerWidth, scrollX]), [true, 0]);
          if (process.env.SHOT && lang === (process.env.SHOT_LANG || "zh")) { await more.scrollIntoViewIfNeeded(); await page.screenshot({ path: `${process.env.SHOT}-${engine}-${width}.png` }); }
          await knob.click();
          await page.getByText(say(lang, "Agents' edits go into the library by themselves now"), { exact: true }).first().waitFor();
          assert.deepEqual(posts, [{ takeEdits: true }]);
          await page.waitForFunction((v) => document.querySelector(`${v} .lib-instrtake [role=switch]`)?.getAttribute("aria-checked") === "true", view);
          await knob.click();
          await page.getByText(say(lang, "Agents' edits stay in their own files until you take them"), { exact: true }).first().waitFor();
          assert.deepEqual(posts, [{ takeEdits: true }, { takeEdits: false }]);
          await page.close();
          // on: open from the start, so it's seen why no row asks
          const again = await open(true);
          assert.equal(await again.more.evaluate((d) => d.open), true, "open while it is on");
          assert.equal(await again.knob.getAttribute("aria-checked"), "true");
          await ctx.close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
