// Run with Node's test runner and Playwright on the module path; see README.md.
// The skills filter is drawn only while the library holds more than eight
// skills. A removal made while filtering (a heading's trash, Select's
// Remove…, a row's) could take it to eight or fewer: the filter went, what
// it held stayed, and the list kept hiding every skill it didn't match,
// with nothing left to clear it. With the filter gone its words go too and
// every skill left is shown. Chromium and WebKit, en and zh. No backend: the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/me";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
// a skill installed from repo's folder dir on GitHub
const gh = (repo, dir) => (name) => ({ name, description: name + " does a thing", kind: "github", repo, source: `https://github.com/${repo}/tree/main/${dir}/${name}`, agents: ["claude"] });
const local = (name) => ({ name, description: name + " does a thing", kind: "local", agents: ["claude", "codex"] });
const lib = (skills) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers: [], skills, foundServers: [], projects: [], foundSkills: [], problems: [],
});
const fixture = () => [
  ...["alpha-1", "alpha-2", "alpha-3", "alpha-4", "alpha-5", "alpha-6", "alpha-7", "alpha-8"].map(gh("acme/kit", "skills")),
  local("keep-me"), local("zeta"),
];

let I18N;
// the words the page says in lang; a string missing from a language fails
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

// remove-all as RemoveSkills answers: the names posted go
function server(lang, state, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(state.skills));
    // the list's own ask for its descriptions in the page's language
    if (url.pathname === "/api/library/market/translate") return json({ texts: [] });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.endsWith("/reveal")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      if (what === "skills/remove-all") {
        state.skills = state.skills.filter((s) => !body.names.includes(s.name));
        return json({ ...lib(state.skills), result: { changed: ["claude"] } });
      }
      return json(lib(state.skills));
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// a click where the thing is, as the reader's, and what was clicked stays
// where it was on the screen while the click redraws around it
const press = async (page, loc) => {
  await reach(page, loc);
  await page.waitForFunction(() => !document.querySelector("#view-library").getAnimations({ subtree: true }).some((a) => a.effect?.getComputedTiming().endTime !== Infinity));
  const b = await loc.boundingBox();
  const sel = String(loc);
  const scrolls = () => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => (e.id || e.className) + ":" + e.scrollTop).join(" "));
  const top = await scrolls();
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
  await page.waitForTimeout(200);
  assert.equal(await scrolls(), top, `${sel}'s click scrolled the page`);
  if (!(await loc.count())) return;
  const a = await loc.boundingBox();
  if (a && a.width) assert(Math.abs(a.y - b.y) <= 1, `${sel} moved on the screen from ${Math.round(b.y)} to ${Math.round(a.y)}`);
};
// the reader scrolls the Library (not a click) till what they'll press is
// out from under the bar that stays in view at its foot: at 390px a row's
// chips wrap, and the last rows start under it
const reach = async (page, loc) => {
  for (let i = 0; i < 20; i++) {
    const b = await loc.boundingBox();
    if (b && await loc.evaluate((e, [x, y]) => e.contains(document.elementFromPoint(x, y)), [b.x + b.width / 2, b.y + b.height / 2])) {
      // the wheel's scroll has come to rest before the reader clicks
      await page.evaluate(() => new Promise((done) => {
        const at = () => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop).join(" ");
        let last = at(), still = 0;
        const tick = () => { const now = at(); still = now === last ? still + 1 : 0; last = now; still >= 5 ? done() : requestAnimationFrame(tick); };
        requestAnimationFrame(tick);
      }));
      return;
    }
    const vh = page.viewportSize().height, up = b.y + b.height / 2 < vh / 2;
    // the wheel over the list, never over the tab bar at the window's foot
    await page.mouse.move(b.x + b.width / 2, Math.min(Math.max(up ? b.y + b.height + 20 : b.y - 40, 10), vh - 120));
    await page.mouse.wheel(0, up ? -120 : 120);
    await page.waitForTimeout(80);
  }
  assert.fail(`${loc} is never out from under the bar`);
};
const settled = (page) => page.waitForFunction(() => !document.querySelector("#modal").getAnimations({ subtree: true }).length);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the filter's words go with the filter", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      await t.test(lang, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const state = { skills: fixture() };
        const posts = [], errors = [];
        const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
        await page.route("**/*", server(lang, state, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        const shown = async () => (await v.locator(".lib-skill .who > .name").evaluateAll((ns) => ns.map((n) => n.firstChild.textContent))).sort();
        const sheet = page.locator("#modal .lib-editor");
        const kit = v.locator(".lib-group").filter({ has: page.locator(".lib-grouphead .name", { hasText: /^acme\/kit$/ }) });
        await kit.waitFor();
        assert.equal((await shown()).length, 10);

        // filtering, the group's eight go: two are left, too few for a filter
        const q = v.locator(".lib-skillq");
        await q.fill("alpha");
        await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-skill").length === 8);
        await press(page, kit.locator(".lib-grouphead .lib-grouprm"));
        await sheet.waitFor();
        await settled(page);
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Remove the {n} skills in {group}?", { n: 8, group: "acme/kit" }));
        await sheet.locator(".bar button.primary").click();
        await sheet.waitFor({ state: "detached" });
        assert.equal(posts.length, 1);
        await page.locator("#status").filter({ hasText: w("{n} skills removed", { n: 8 }) }).waitFor();

        // no filter on the page, and none hiding the two left
        await v.locator(".lib-skill .who > .name", { hasText: /^zeta/ }).waitFor();
        assert.equal(await q.count(), 0);
        assert.deepEqual(await shown(), ["keep-me", "zeta"]);
        assert.equal(await v.locator(".lib-none").count(), 0);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
