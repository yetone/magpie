// Run with Node's test runner and Playwright on the module path; see README.md.
// rigentei on X (Docker, v0.1.5234): "skills 目前只能单个删除或者全部吗？能否按
// 分组删除？" Library → Skills groups its skills by where they came from, and
// a big group into parts, but each row had its own trash and nothing on a
// heading. A group's heading and a part's now have a trash of their own: it
// asks first in the page (no window.confirm), naming the group (or group ›
// part) and how many, and posts those names to skills/remove-all, the same
// change Select's Remove… makes, each skill taken out as its row's Remove
// takes it. Cancel posts nothing; the click doesn't fold or open the
// heading; while filtering only the skills the filter shows go. Chromium
// and WebKit, 1100px and 390px, in en and zh; no click moves the page,
// nothing runs off it sideways. No backend: the API is faked here.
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
  // ten from two folders of acme/kit: a group split into two parts
  ...["alpha-1", "alpha-2", "alpha-3", "alpha-4", "alpha-5"].map(gh("acme/kit", "skills/a")),
  ...["beta-1", "beta-2", "beta-3", "beta-4", "beta-5"].map(gh("acme/kit", "skills/b")),
  ...["gamma-1", "gamma-2", "delta-1"].map(gh("other/pack", "skills")),
  local("keep-me"), local("keep-two"), local("keep-three"),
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
// nothing wider than the window: the page, the Library, its rows, bar and sheet
const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  const v = document.querySelector("#view-library");
  if (v.scrollWidth > v.clientWidth + 1) over.push("library " + v.scrollWidth + ">" + v.clientWidth);
  for (const e of document.querySelectorAll("#view-library .lib-skill, #view-library .lib-grouphead, #view-library .lib-pickbar, #view-library .lib-pickbar > *, #modal .lib-editor, #modal .lib-editor .bar > *")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  // a heading's chips, trash and chevron stay in it
  for (const h of document.querySelectorAll("#view-library .lib-grouphead, #view-library .lib-subhead")) {
    const r = h.getBoundingClientRect();
    for (const c of h.children) {
      const b = c.getBoundingClientRect();
      if (b.width && b.right > r.right + 0.5) over.push(c.className + " past its heading " + Math.round(b.right) + ">" + Math.round(r.right));
    }
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a group's or a part's skills out of the library from its heading", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 390]) for (const lang of ["en", "zh"]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const state = { skills: fixture() };
        const posts = [], errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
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
        const names = () => state.skills.map((s) => s.name).sort();
        const shown = async () => (await v.locator(".lib-skill .who > .name").evaluateAll((ns) => ns.map((n) => n.firstChild.textContent))).sort();
        const group = (repo) => v.locator(".lib-group").filter({ has: page.locator(".lib-grouphead .name", { hasText: new RegExp("^" + repo + "$") }) });
        const part = (label) => v.locator(".lib-subhead").filter({ has: page.locator(".name", { hasText: new RegExp("^" + label + "$") }) });
        const sheet = page.locator("#modal .lib-editor");
        const kit = group("acme/kit");
        await kit.waitFor();
        await part("skills/a").waitFor();
        assert.equal((await shown()).length, 16);
        assert.deepEqual(await sideways(page), [], "sideways at first");

        // the group's trash says what it takes; asked first, naming the
        // group and how many; Cancel posts nothing, and the heading is as
        // it was, open
        const kitRm = kit.locator(".lib-grouphead .lib-grouprm");
        assert.equal(await kitRm.getAttribute("title"), w("Remove the skills in {group}", { group: "acme/kit" }));
        await press(page, kitRm);
        await sheet.waitFor();
        await settled(page);
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Remove the {n} skills in {group}?", { n: 10, group: "acme/kit" }));
        await sheet.locator(".lib-confirm").filter({ hasText: w("They are taken out of the library and out of {agents}.", { agents: "Claude Code" }) }).waitFor();
        assert.equal((await sheet.locator(".bar button.primary").textContent()).trim(), w("Remove {n}", { n: 10 }));
        assert.deepEqual(await sideways(page), [], "sideways with the sheet");
        await sheet.locator(".bar button", { hasText: w("Cancel") }).click();
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(posts, [], "Cancel posted");
        assert(await kit.locator(".lib-grouphead").evaluate((h) => h.classList.contains("open")), "the trash's click folded the group");
        assert.equal((await shown()).length, 16);

        // a part's trash: the sheet names group › part, Remove takes its
        // five and leaves the rest
        const aRm = part("skills/a").locator(".lib-grouprm");
        assert.equal(await aRm.getAttribute("title"), w("Remove the skills in {group}", { group: "acme/kit › skills/a" }));
        await press(page, aRm);
        await sheet.waitFor();
        await settled(page);
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Remove the {n} skills in {group}?", { n: 5, group: "acme/kit › skills/a" }));
        await sheet.locator(".bar button.primary").click();
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(posts, [{ what: "skills/remove-all", body: { names: ["alpha-1", "alpha-2", "alpha-3", "alpha-4", "alpha-5"] } }]);
        await page.waitForFunction(() => !document.querySelector("#view-library .lib-skill .who > .name")?.textContent.startsWith("alpha"));
        assert.deepEqual(await shown(), ["beta-1", "beta-2", "beta-3", "beta-4", "beta-5", "delta-1", "gamma-1", "gamma-2", "keep-me", "keep-three", "keep-two"]);
        await page.locator("#status").filter({ hasText: w("{n} skills removed", { n: 5 }) }).waitFor();

        // filtering: the heading's trash takes only the skills shown
        posts.length = 0;
        const q = v.locator(".lib-skillq");
        await q.fill("gamma");
        const other = group("other/pack");
        await other.locator(".lib-grouphead .sub").filter({ hasText: w("{n} of {total} skills", { n: 2, total: 3 }) }).waitFor();
        await press(page, other.locator(".lib-grouphead .lib-grouprm"));
        await sheet.waitFor();
        await settled(page);
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Remove the {n} skills in {group}?", { n: 2, group: "other/pack" }));
        await sheet.locator(".bar button.primary").click();
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(posts, [{ what: "skills/remove-all", body: { names: ["gamma-1", "gamma-2"] } }]);
        assert.deepEqual(names(), ["beta-1", "beta-2", "beta-3", "beta-4", "beta-5", "delta-1", "keep-me", "keep-three", "keep-two"]);
        await q.fill("");
        await v.locator(".lib-skill .who > .name", { hasText: /^delta-1/ }).waitFor();

        // one left in a group: the sheet says the one
        posts.length = 0;
        await press(page, group("other/pack").locator(".lib-grouphead .lib-grouprm"));
        await sheet.waitFor();
        await settled(page);
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Remove the 1 skill in {group}?", { group: "other/pack" }));
        assert.equal((await sheet.locator(".bar button.primary").textContent()).trim(), w("Remove"));
        await sheet.locator(".bar button.primary").click();
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(posts, [{ what: "skills/remove-all", body: { names: ["delta-1"] } }]);
        assert.deepEqual(names(), ["beta-1", "beta-2", "beta-3", "beta-4", "beta-5", "keep-me", "keep-three", "keep-two"]);
        assert.deepEqual(await sideways(page), [], "sideways after");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
