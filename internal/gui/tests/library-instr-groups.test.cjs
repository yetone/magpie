// Run with Node's test runner and Playwright on the module path; see README.md.
// CyberCaius on Discord: with several sets of shared instructions, an agent
// switched on read every set for every agent (the first, in practice), a
// set switched on went to every agent, and an agent's own instructions
// could go only into the shared text. Now a set switched on beside
// another is for none until given some, and its row shows the agents
// unlit; an agent switched on with two sets on or more is asked which it
// reads; and its own instructions go into a set on or a new set of its
// own, named after it. Chromium and WebKit, every language, wide and
// narrow; no backend, the API is faked. MAGPIE_ASSETS selects older
// assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const { I18N } = strings();
const tr = (lang, s) => I18N[lang]?.[s] ?? s;
const HOME = "/Users/caius";
const agents = [
  { id: "claude", name: "Claude Code", icon: "claudecode-color", on: true },
  { id: "codex", name: "Codex", icon: "codex", on: false, own: 3 },
  { id: "gemini", name: "Gemini CLI", icon: "gemini-color", on: false },
];
const library = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: agents.map((a) => ({ id: a.id, name: a.name, icon: a.icon, instructions: `${HOME}/.${a.id}/AGENTS.md` })),
  instructions: {
    shared: "Use tabs.",
    sets: [
      { id: "default", name: "", on: true, text: "Use tabs." },
      // switched on beside Default: for none until given some
      { id: "work", name: "Work", on: true, picked: true, text: "Company rules." },
      { id: "home", name: "Home", on: false, text: "Home rules." },
    ],
    agents: agents.map((a) => ({ agent: a.id, name: a.name, icon: a.icon, path: `${HOME}/.${a.id}/AGENTS.md`, on: a.on, own: a.own || 0, extra: "" })),
  },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});

function server(lang, lib, sent) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib });
    if (url.pathname === "/api/library/share/state") return route.fulfill({ json: { shared: {}, from: {}, liked: [] } });
    if (url.pathname.startsWith("/api/library/")) {
      sent.push({ path: url.pathname, body: route.request().postDataJSON() });
      return route.fulfill({ json: { ...lib, result: { changed: [] } } });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const view = "#view-library";
const until = async (page, ok) => { for (let i = 0; i < 250 && !ok(); i++) await page.waitForTimeout(20); };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an agent reads the set picked for it, and its own can go into a set of its own", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [980, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const sent = [];
        await page.route("**/*", server(lang, library(), sent));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const sets = page.locator(`${view} .lib-set`);
        await sets.nth(2).waitFor();

        // Work, for none yet: its row shows the agents switched on, unlit
        const chips = sets.nth(1).locator(":scope > .lib-agents .lib-ag[data-agent]");
        assert.deepEqual(await chips.evaluateAll((cs) => cs.map((c) => c.dataset.agent + ":" + c.getAttribute("aria-pressed"))), ["claude:false"]);
        // the Default, for every agent, shows none, as before
        assert.equal(await sets.nth(0).locator(".lib-agents").count(), 0, "a set for every agent shows no agents");

        // Codex switched on: which of the two sets on it reads
        const row = (name) => page.locator(`${view} .lib-row:not(.lib-set)`).filter({ has: page.locator(":scope > .who > .name", { hasText: new RegExp("^" + name + "$") }) });
        const sw = row("Codex").locator(":scope > .lib-switch");
        await sw.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-head").textContent(), tr(lang, "Shared instructions"));
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), [tr(lang, "Default"), "Work"]);
        // dismissed, nothing changes
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });
        assert.deepEqual(sent, []);
        assert.equal(await sw.getAttribute("aria-checked"), "false");
        await sw.click();
        await menu.locator(".pm-item", { hasText: "Work" }).click();
        await until(page, () => sent.length);
        assert.deepEqual(sent.map((x) => [x.path, x.body]), [["/api/library/instructions/save", { agents: ["claude", "codex"], join: { codex: "work" } }]]);

        // its own: into a set on, or a new set named after it
        sent.length = 0;
        await row("Codex").click();
        const move = page.locator(`${view} [data-detail="agent:codex"] button`, { hasText: tr(lang, "Move its own into the shared text") });
        await move.click();
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-head").textContent(), tr(lang, "Move into"));
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), [tr(lang, "Default"), "Work", tr(lang, "New set")]);
        assert.equal(await menu.locator(".pm-item").nth(2).locator(".pm-note").textContent(), "Codex");
        if (process.env.ARTIFACT_DIR && lang === "zh") await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `instr-groups-${engine}-${width}.png`) });
        // the menu stays inside the window, narrow too
        const box = await menu.boundingBox();
        assert(box.x >= 0 && box.x + box.width <= width + 0.5, `menu at ${JSON.stringify(box)}`);
        await menu.locator(".pm-item").nth(2).click();
        await until(page, () => sent.length);
        assert.deepEqual(sent.map((x) => [x.path, x.body]), [["/api/library/instructions/import", { name: "codex", newSet: "Codex" }]]);
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });

  // With one set on, and that one not for the agent, switching it on gives
  // it that set, without asking.
  test(engine + ": with one set on, not for the agent, it joins that one", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const ctx = await browser.newContext({ viewport: { width: 980, height: 860 }, reducedMotion: "reduce" });
    await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
    const page = await ctx.newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const lib = library();
    lib.instructions.sets = [{ id: "default", name: "", on: false, text: "" }, { id: "work", name: "Work", on: true, picked: true, agents: ["claude"], text: "Company rules." }];
    const sent = [];
    await page.route("**/*", server("en", lib, sent));
    await page.goto("http://magpie.test/");
    await page.locator('button[data-view="library"]').click();
    const gem = page.locator(`${view} .lib-row:not(.lib-set)`).filter({ has: page.locator(":scope > .who > .name", { hasText: /^Gemini CLI$/ }) });
    await gem.locator(":scope > .lib-switch").click();
    await until(page, () => sent.length);
    assert.equal(await page.locator(".proto-menu").count(), 0, "asked with one set on");
    assert.deepEqual(sent.map((x) => [x.path, x.body]), [["/api/library/instructions/save", { agents: ["claude", "gemini"], join: { gemini: "work" } }]]);
  });
}
