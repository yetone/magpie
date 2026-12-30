// Run with Node's test runner and Playwright on the module path; see README.md.
// The skill router, on the Library's Skills tab: its own part, the first
// and the one open at first, holds a Skill router row with a switch and,
// under the tab's single Advanced fold (#9872), its settings; the install
// card and the list are the library part's. Off, no skill has a router
// button. On (posts skills/router {on: true}), each skill an agent may
// pick itself gets a button in the list that keeps it out of the router
// (skills/router-direct), and a skill only for the user to type gets
// none. A skill kept out shows "Not through the router", and the same
// button lists it again. An agent that keeps its own skills is named under
// the row with why, and one whose router description has no room for
// every name with how many are only in its list. In the Advanced fold, one
// field names the router's skill in place of magpie-skills
// (skills/router-name, qingnianxiaozhe on X): shut while the user gave it
// no name, its name in the row's words once given, a name magpie refuses
// said and nothing redrawn, "" for the default again. With two or more
// skills, the list's heading picker filters All / Through the router / Not
// through the router (direct and manual-only), with counts. In every
// language, both engines, wide and narrow, in each part: no sideways
// scroll.
// Its button opens nothing, so it is never drawn as a link out
// (linkglyph.cjs, m0eaki on X), and on and off are two drawings;
// MAGPIE_ASSETS selects older assets to see it fail.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");
const linkOut = require("./linkglyph.cjs");
// the sidebar's Skills star, as navicons.js draws it
const SKILLS_STAR = require("node:fs").readFileSync(path.join(__dirname, "../assets/navicons.js"), "utf8").match(/\n    skills: \[\["sk", "([^"]+)"/)[1];

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
// what the app draws on what does open somewhere else: the main window, a
// page on the web, another app, a plugin's place on Plugins
const LINKS = [["index.html", /id="open"[^]*?<path d="([^"]+)"/], ["app.js", /const OUT = "([^"]+)"/], ["plugins.js", /const OUTL = "([^"]+)"/], ["pluginpagemenu.js", /const GO = "([^"]+)"/], ["plugins/library/client.js", /\n    out: "([^"]+)"/]]
  .map(([f, re]) => require("node:fs").readFileSync(path.join(assets, f), "utf8").match(re)[1]);
const HOME = "/Users/mg";
const fixture = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  skillRouter: st.on, skillRouterName: st.name || "magpie-skills", skillRouterNamed: !!st.name,
  agents: [
    { id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, ...(st.on ? { skillRouter: "on", routerUnnamed: 37 } : {}) },
    { id: "codex", name: "Codex", icon: "", skills: `${HOME}/.codex/skills`, ...(st.on ? { skillRouter: "on", routerUnnamed: 1 } : {}) },
    { id: "opencode", name: "OpenCode", icon: "", skills: `${HOME}/.config/opencode/skills`, ...(st.on ? { skillRouter: "on", routerUnnamed: 37 } : {}) },
    { id: "pi", name: "Pi", icon: "", skills: `${HOME}/.agents/skills`, ...(st.on ? { skillRouter: "shared" } : {}) },
  ],
  instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [{ name: "mine", description: "Its own", agents: ["claude"] }], problems: [],
  skills: st.empty ? [] : [
    { name: "pdf", description: "Read PDFs", kind: "folder", agents: ["claude", "pi"], ...(st.direct ? { router: "direct" } : {}) },
    { name: "deploy", description: "Ship it", kind: "folder", agents: ["claude"], manual: true },
  ],
});

let I18N;
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

function server(lang, st) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${st.web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(fixture(st));
    if (url.pathname === "/api/library/skills/router") {
      const body = req.postDataJSON();
      st.sent.push(["router", body]);
      st.on = body.on;
      return json({ ...fixture(st), result: { changed: ["claude"] } });
    }
    if (url.pathname === "/api/library/skills/router-name") {
      const body = req.postDataJSON();
      st.sent.push(["name", body]);
      if (body.name === "pdf") return route.fulfill({ status: 400, json: { error: 'skill router name "pdf": a skill in the library is called that' } });
      st.name = body.name;
      return json({ ...fixture(st), result: { changed: ["claude", "codex", "opencode"] } });
    }
    if (url.pathname === "/api/library/skills/router-direct") {
      const body = req.postDataJSON();
      st.sent.push(["direct", body]);
      st.direct = body.on;
      return json({ ...fixture(st), result: { changed: ["claude"] } });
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

const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#view-library .lib-skillrouter, #view-library .lib-skillrouter .lib-switch, #view-library .lib-hub-why, #view-library .lib-direct, #view-library .lib-routedirect, #view-library .lib-skillmore, #view-library .lib-routername, #view-library .lib-skillroute")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push(e.className + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

// two cards one over the other in the Library's body, with nothing between,
// keep room between them (the owner, 11-23: the install card sat on the
// Skill router's): every pair of boxed neighbours is at least 10px apart
const crowded = (page) => page.evaluate(() => {
  const boxed = (e) => { const c = getComputedStyle(e); return parseFloat(c.borderTopWidth) > 0 || c.backgroundColor !== "rgba(0, 0, 0, 0)"; };
  const kids = [...document.querySelectorAll("#view-library .lib-body:not(.lib-skel) > *")].filter((e) => e.getBoundingClientRect().height);
  const out = [];
  for (let i = 1; i < kids.length; i++) {
    if (!boxed(kids[i - 1]) || !boxed(kids[i])) continue;
    const gap = kids[i].getBoundingClientRect().top - kids[i - 1].getBoundingClientRect().bottom;
    if (gap < 10) out.push(`${kids[i - 1].className} | ${kids[i].className}: ${gap.toFixed(1)}px`);
  }
  return { n: kids.length, out };
});

// a control the list's length has put under the Library's sticky head
// (four lines over the list in German at 420px) is brought to the middle
// first, as a reader scrolls to it
const press = async (loc) => {
  await loc.evaluate((e) => e.scrollIntoView({ block: "center" }));
  await loc.click();
};

// the Skills tab's part k, opened by its segment (the router part is open
// at first; the list is the library part's)
const part = async (page, k) => {
  await press(page.locator(`#view-library .lib-skillparts .opt[data-seg="${k}"]`));
  await page.locator(`#view-library .lib-skillparts .opt[data-seg="${k}"][aria-pressed="true"]`).waitFor();
  await page.locator(k === "router" ? "#view-library .lib-skillrouter" : "#view-library .lib-skillshead, #view-library .lib-todiscover").first().waitFor();
};

const shot = async (page, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `skill-router-${name}.png`), fullPage: true });
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the skill router on the Skills tab", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    for (const width of [1100, 420]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const st = { on: false, direct: false, sent: [], web: width < 800 };
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, st));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        const row = v.locator(".lib-skillrouter");
        await row.waitFor();

        // its own part, the first and the one open at first: the install
        // card is Discover's, the skill list the library part's
        assert.deepEqual(await v.locator(".lib-skillparts .opt").evaluateAll((os) => os.map((o) => o.dataset.seg)).then((ks) => ks.slice(0, 2)), ["router", "library"]);
        assert.equal(await v.locator('.lib-skillparts .opt[data-seg="router"]').getAttribute("aria-pressed"), "true");
        assert.equal(await v.locator(".lib-install").count(), 0, "the install card is not in the router part");
        assert.equal(await v.locator(".lib-groups").count(), 0, "the list is not in the router part");

        assert.equal(await v.locator(".lib-skillrouter-empty").count(), 0, "with library skills, no line on importing them");
        // its mark is the sidebar Skills star, not a skill's page
        assert.equal(await row.locator(".lib-glyph svg path").getAttribute("d"), SKILLS_STAR, "the Skill router row has the sidebar's Skills icon");
        // off: the row and its switch, no router buttons, no why
        assert.equal((await row.locator(".name").textContent()).trim(), w("Skill router"));
        const sw = row.locator(".lib-switch");
        assert.equal(await sw.getAttribute("aria-checked"), "false");
        assert.equal(await v.locator(".lib-routedirect").count(), 0);
        assert.equal(await v.locator(".lib-hub-why").count(), 0);
        assert.equal(await v.locator(".lib-routermore").count(), 0, "no separate router Advanced fold");
        assert.equal(await v.locator(".lib-routername").count(), 0, "off, no router name field");
        assert.equal(await v.locator(".lib-skillroute").count(), 0, "off, no router filter");
        assert.equal(await v.locator("details.adv-fold").count(), 1, "one Advanced fold");
        assert.equal((await row.locator(".sub").first().textContent()).trim(), w("Give each agent one skill, {name}, that lists its skills, in place of each one: its prompt carries one description instead of every skill's.", { name: "magpie-skills" }));
        assert.deepEqual(await sideways(page), []);
        { const c = await crowded(page); assert.ok(c.n > 2, "the body is measured"); assert.deepEqual(c.out, [], "cards apart, off"); }
        await shot(page, `${engine}-${lang}-${width}-off`);

        // on
        await sw.click();
        await row.locator('.lib-switch[aria-checked="true"]').waitFor();
        assert.deepEqual(st.sent.shift(), ["router", { on: true }]);
        assert.equal(await row.locator(".lib-switch").getAttribute("aria-checked"), "true");
        // Pi keeps its own skills, and the page says why
        const why = v.locator('.lib-hub-why[data-why="shared"]');
        assert.equal((await why.textContent()).trim(), w("{agents} reads ~/.agents/skills, which other agents read too, so it keeps each skill of its own.", { agents: "Pi" }));
        // Claude Code has a skill of its own the library lacks: it stays in
        // its prompt, the router can't list it, and the page says so
        const found = v.locator('.lib-hub-why[data-why="found"]');
        assert.equal((await found.textContent()).trim(), w("{agents} has skills of its own that aren't in the library, so the router doesn't list them: bring them in under In your agents.", { agents: "Claude Code" }));
        // the router's description has no room for every name (niuniu_8964
        // on X): how many are only in its list, the agents with the same
        // count on one line
        const unnamed = v.locator('.lib-hub-why[data-why="unnamed"]');
        assert.deepEqual((await unnamed.allTextContents()).map((s) => s.trim()), [
          w("{agents} sees {n} of the router's skills only once it opens the router: its description has no room to name them.", { n: 37, agents: "Claude Code, OpenCode" }),
          w("{agents} sees 1 of the router's skills only once it opens the router: its description has no room to name it.", { agents: "Codex" }),
        ]);
        assert.equal(await v.locator(".lib-hub-why").count(), 4);
        assert.deepEqual(await sideways(page), []);
        { const c = await crowded(page); assert.ok(c.n > 2, "the body is measured"); assert.deepEqual(c.out, [], "cards apart, on"); }
        await shot(page, `${engine}-${lang}-${width}-on`);
        // the list, the library part: a button on pdf, none on deploy (only
        // for the user to type); the router's row and its asides are not there
        await part(page, "library");
        await v.locator(".lib-routedirect").first().waitFor();
        const pdf = v.locator(".lib-row", { has: page.locator(".lib-routedirect") });
        assert.equal(await pdf.count(), 1);
        assert.match(await pdf.textContent(), /pdf/);
        assert.equal(await pdf.locator(".lib-routedirect").getAttribute("aria-pressed"), "false");
        // it opens nothing, so it isn't drawn as a link out (m0eaki on X)
        const glyph = () => v.locator(".lib-routedirect svg path").evaluateAll((ps) => ps.map((p) => p.getAttribute("d")).join(" "));
        const listed = await glyph();
        assert.ok(LINKS.length > 3 && LINKS.every(linkOut), "the app's link glyphs are told as links out");
        assert.equal(linkOut(listed), false, `the router button is drawn as a link out: ${listed}`);
        assert.equal(await v.locator(".lib-skillrouter").count(), 0, "the router row is not in the library part");
        assert.equal(await v.locator(".lib-hub-why").count(), 0, "the router's asides are not in the library part");
        assert.equal(await v.locator(".lib-skillmore").count(), 0, "the tab's Advanced is not in the library part");
        assert.deepEqual(await sideways(page), []);
        { const c = await crowded(page); assert.ok(c.n > 2, "the list is measured"); assert.deepEqual(c.out, [], "cards apart, the list"); }
        await shot(page, `${engine}-${lang}-${width}-on-list`);
        await part(page, "router");

        // the router's name, inside the tab's single Advanced fold (#9872)
        assert.equal(await v.locator(".lib-routermore").count(), 0, "no duplicate router Advanced fold");
        assert.equal(await v.locator("details.adv-fold").count(), 1, "one Advanced fold when router is on");
        const more = v.locator(".lib-skillmore");
        assert.equal(await more.count(), 1);
        assert.equal(await more.evaluate((d) => d.open), false, "no name given: Advanced is shut");
        assert.equal((await more.locator("> summary").textContent()).trim(), w("Advanced"));
        await press(more.locator("> summary"));
        const field = more.locator("input.lib-routername");
        await field.waitFor();
        assert.equal(await field.inputValue(), "");
        assert.equal(await field.getAttribute("placeholder"), "magpie-skills");
        assert.equal(await field.getAttribute("aria-label"), w("Skill router name"));
        assert.equal((await more.locator(".lib-routername-row .name").textContent()).trim(), w("Skill router name"));
        assert.equal((await more.locator(".lib-skillauto .name").textContent()).trim(), w("Update by themselves"));
        assert.deepEqual(await sideways(page), []);
        await field.fill("skills-hub");
        await field.press("Enter");
        await row.locator(".sub", { hasText: "skills-hub" }).waitFor();
        assert.deepEqual(st.sent.shift(), ["name", { name: "skills-hub" }]);
        assert.equal((await row.locator(".sub").first().textContent()).trim(), w("Each agent is given one skill, {name}, that lists its skills. It reads a skill when a task fits it, so its prompt carries one description instead of every skill's. Restart an agent for it to read the change.", { name: "skills-hub" }));
        assert.equal((await page.locator("#status").textContent()).trim(), w("The agents' router skill is called {name} now — restart them to use it", { name: "skills-hub" }));
        assert.equal(await v.locator(".lib-skillmore").evaluate((d) => d.open), true, "a name given: Advanced is open");
        assert.equal(await v.locator("input.lib-routername").inputValue(), "skills-hub");
        assert.deepEqual(await sideways(page), []);
        { const c = await crowded(page); assert.deepEqual(c.out, [], "cards apart, named"); }
        await shot(page, `${engine}-${lang}-${width}-named`);
        // a name magpie refuses: its reason said, the name as it was
        await v.locator("input.lib-routername").fill("pdf");
        await v.locator("input.lib-routername").press("Enter");
        await page.locator("#status.err").waitFor();
        assert.deepEqual(st.sent.shift(), ["name", { name: "pdf" }]);
        assert.match(await page.locator("#status").textContent(), /a skill in the library is called that/);
        assert.equal((await row.locator(".sub").first().textContent()).includes("skills-hub"), true);
        // emptied: magpie-skills again
        await v.locator("input.lib-routername").fill("");
        await v.locator("input.lib-routername").press("Enter");
        await row.locator(".sub", { hasText: "magpie-skills" }).waitFor();
        assert.deepEqual(st.sent.shift(), ["name", { name: "" }]);
        assert.equal(await v.locator("input.lib-routername").inputValue(), "");

        // the list's heading, the library part: router filter picker: All (2), Through the router (1: pdf), Not through (1: deploy, manual)
        await part(page, "library");
        const rpick = v.locator(".lib-skillroute");
        await rpick.waitFor();
        assert.equal((await rpick.textContent()).trim(), w("Skill router"));
        const skillNames = () => v.locator(".lib-groups .lib-row.lib-skill .name").evaluateAll((ns) => ns.map((n) => n.firstChild.textContent.trim()));
        const pickRoute = async (idx) => {
          await press(v.locator(".lib-skillroute"));
          const items = page.locator(".lib-routemenu .pm-item");
          await items.nth(idx).waitFor();
          const notes = await items.locator(".pm-note").allTextContents();
          await items.nth(idx).click();
          return notes.map((s) => s.trim());
        };
        assert.deepEqual(await pickRoute(2), ["2", "1", "1"], "counts before marking pdf direct");
        assert.deepEqual(await skillNames(), ["deploy"], "Not through the router shows manual-only deploy");
        assert.equal((await rpick.textContent()).trim(), w("Not through the router"));
        assert.equal(await rpick.evaluate((e) => e.classList.contains("set")), true);
        assert.deepEqual(await sideways(page), []);
        // inverse: Through the router shows pdf alone
        assert.deepEqual(await pickRoute(1), ["2", "1", "1"]);
        assert.deepEqual(await skillNames(), ["pdf"], "Through the router shows pdf alone");
        assert.equal((await rpick.textContent()).trim(), w("Through the router"));

        // pdf kept out of the router while filtered to Through the router -> empty state
        await press(v.locator(".lib-routedirect").first());
        await v.locator(".lib-groups .lib-none").waitFor();
        assert.deepEqual(st.sent.shift(), ["direct", { name: "pdf", on: true }]);
        assert.equal((await v.locator(".lib-groups .lib-none").textContent()).trim(), w("No skill goes through the router."));
        // switch to Not through the router -> both pdf and deploy shown
        assert.deepEqual(await pickRoute(2), ["2", "0", "2"], "counts after marking pdf direct");
        assert.deepEqual((await skillNames()).sort(), ["deploy", "pdf"]);
        assert.equal((await v.locator(".lib-tag.lib-direct").textContent()).trim(), w("Not through the router"));
        assert.equal(await v.locator(".lib-routedirect.on").getAttribute("aria-pressed"), "true");
        // kept out, it is another drawing, not the same one in a colour
        assert.notEqual(await glyph(), listed, "on and off are the same drawing");
        assert.equal(linkOut(await glyph()), false, `kept out, the router button is drawn as a link out: ${await glyph()}`);
        assert.deepEqual(await sideways(page), []);
        await shot(page, `${engine}-${lang}-${width}-direct`);

        // the same button lists pdf again; while filtered to direct, only deploy remains
        await press(v.locator(".lib-routedirect.on"));
        await v.locator(".lib-tag.lib-direct").waitFor({ state: "detached" });
        assert.deepEqual(st.sent.shift(), ["direct", { name: "pdf", on: false }]);
        assert.deepEqual(await skillNames(), ["deploy"]);

        // off again, in the router part: no router name; and in the list no
        // router buttons, no filter, and filter resets so both return
        await part(page, "router");
        await press(v.locator(".lib-skillrouter .lib-switch"));
        await v.locator('.lib-skillrouter .lib-switch[aria-checked="false"]').waitFor();
        assert.equal(await v.locator(".lib-routername").count(), 0);
        await part(page, "library");
        await v.locator(".lib-groups .lib-row.lib-skill").first().waitFor();
        assert.equal(await v.locator(".lib-skillroute").count(), 0);
        assert.equal(await v.locator(".lib-routedirect").count(), 0);
        assert.deepEqual((await skillNames()).sort(), ["deploy", "pdf"]);
        assert.deepEqual(st.sent.shift(), ["router", { on: false }]);
        assert.deepEqual(st.sent, []);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}

// The owner (11-23): every skill still in the agents' own folders, none in
// the library, and no Skill router row at all. With agents it is there, in
// the router part open at first, and says it lists the library's skills,
// so the agents' own are imported for it, under In your agents. The MCP
// tab's router row shows with no server alike, in its router part, and
// "No servers in the library yet" in its servers part.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the skill router with no skill in the library yet", async (t) => {
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 420]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const st = { on: false, direct: false, empty: true, sent: [], web: width < 800 };
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, st));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        const row = v.locator(".lib-skillrouter");
        await row.waitFor();
        assert.equal((await row.locator(".name").textContent()).trim(), w("Skill router"));
        assert.equal((await row.locator(".lib-skillrouter-empty").textContent()).trim(), w("It lists the library's skills. Import the agents' own skills, under In your agents, for it to list them."));
        // the router part is the one open at first, with no skill too; the
        // install card is Discover's
        assert.equal(await v.locator('.lib-skillparts .opt[data-seg="router"]').getAttribute("aria-pressed"), "true");
        assert.equal(await v.locator(".lib-install").count(), 0, "the install card is not in the router part");
        assert.deepEqual(await sideways(page), []);
        await shot(page, `${engine}-${lang}-${width}-empty`);
        await part(page, "library");
        assert.equal(await v.locator(".lib-skillrouter").count(), 0, "the router row is not in the library part");
        assert.deepEqual(await sideways(page), []);
        await part(page, "router");
        assert.equal(await v.locator("details.adv-fold").count(), 0, "empty and off: no Advanced fold");
        await row.locator(".lib-switch").click();
        await row.locator('.lib-switch[aria-checked="true"]').waitFor();
        assert.deepEqual(st.sent.shift(), ["router", { on: true }]);
        assert.equal(await v.locator("details.adv-fold").count(), 1, "empty and on: single Advanced fold for router name");
        await press(v.locator(".lib-skillmore > summary"));
        await v.locator(".lib-skillmore input.lib-routername").waitFor();
        assert.equal(await v.locator(".lib-skillauto").count(), 0, "empty: no Update by themselves row");
        assert.equal(await v.locator("#lib-skillhow").count(), 0, "empty: no Give skills as row");

        // the MCP tab, agents and no server: its router row is there too,
        // in the router part, open at first; "No servers in the library
        // yet" is the servers part's
        const mctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        await mctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); } catch {} });
        const mp = await mctx.newPage();
        mp.setDefaultTimeout(5000);
        mp.setDefaultNavigationTimeout(60000);
        mp.on("pageerror", (e) => errors.push(e.message));
        await mp.route("**/*", server(lang, st));
        await mp.goto("http://magpie.test/");
        await mp.locator('button[data-view="library"]').click();
        await mp.locator("#view-library .lib-hub").waitFor();
        assert.equal(await mp.locator("#view-library .lib-skillrouter").count(), 0, "the MCP tab, not Skills");
        assert.equal(await mp.locator('#view-library .lib-mcpparts .opt[data-seg="router"]').getAttribute("aria-pressed"), "true", "the MCP router part is open at first");
        assert.equal(await mp.locator("#view-library .lib-empty").count(), 0, "the empty list is not in the router part");
        assert.deepEqual(await sideways(mp), []);
        await press(mp.locator('#view-library .lib-mcpparts .opt[data-seg="servers"]'));
        await mp.locator("#view-library .lib-empty").waitFor();
        assert.equal(await mp.locator("#view-library .lib-hub").count(), 0, "the router row is not in the servers part");
        assert.deepEqual(await sideways(mp), []);
        await mctx.close();
        assert.deepEqual(await sideways(page), []);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
