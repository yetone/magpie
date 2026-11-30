// Run with Node's test runner and Playwright on the module path; see README.md.
// chenxiang on Discord: an imported subagent's front matter ("这些字段我理解
// 是可以在资源库这里展示和编辑的") is shown and edited on the Subagents
// page. Under the editor's Advanced, open when it has some: whose words it
// is in, from the app menu (never a <select>), and its keys as written in
// one box, to change, add to or take from. A key magpie won't write into
// the agents' files is named in one line, and with the save that typed it.
// Save posts the text and its agent only when they changed. Chromium and
// WebKit, 1100px and 390px, in en, zh, zh-TW, ja and de; nothing runs off
// the page sideways. No backend: the API is faked here.
// Its model is the model picker's, never a line of the box: the picker
// said "Picked by the agent" beside `model: sonnet`. One typed in the box
// is the picker's once saved (library's liftModel), and the hint names a
// ticked agent that can't run it.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/me";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const lib = (subagents, result) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("opencode", "OpenCode")],
  instructions: { agents: [] }, servers: [], skills: [], foundServers: [], projects: [], foundSkills: [], problems: [],
  hooks: [], hookAgents: [], subagents,
  subagentAgents: [{ id: "claude", dir: `${HOME}/.claude/agents`, skills: true, mcp: true, model: true, effort: true }, { id: "opencode", dir: `${HOME}/.config/opencode/agents`, model: true }],
  ...(result ? { result } : {}),
});
// a key never written into an agent's file, as library.frontGrants says
const GRANTS = ["hooks", "permissionMode", "permission"];
// the text's keys, each with its lines, as library.SubagentFrontOf takes them
const frontOf = (text) => {
  const out = [];
  for (const line of text.replace(/\s+$/, "").split("\n")) {
    const k = line.match(/^([\w-]+):/);
    if (k) out.push({ key: k[1], yaml: line });
    else if (out.length) out[out.length - 1].yaml += "\n" + line;
  }
  return out;
};
// a model the front matter names is the subagent's (library's liftModel)
const withFront = (s, front, shape) => {
  const m = front.find((e) => e.key === "model");
  if (m) { s = { ...s, model: m.yaml.replace(/^model:\s*/, "") }; front = front.filter((e) => e !== m); }
  return { ...s, front, shape: front.length ? shape : undefined, frontLeft: front.map((e) => e.key).filter((k) => GRANTS.includes(k)) };
};
const HOOKS = "hooks:\n  Stop:\n    - hooks:\n        - type: command\n          command: say done";
const sub = (name, agents) => ({ name, description: name + " helps", prompt: "Help.", skills: [], mcp: [], agents, path: `${HOME}/.magpie/library/subagents/${name}.md` });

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

// subagents/save as the handler answers: the text taken apart key by key,
// kept as typed, the keys left out named
function server(lang, state, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(state.subagents));
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.endsWith("/reveal")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      if (what === "subagents/save") {
        const was = state.subagents.find((x) => x.name === body.old);
        let s = { ...was, ...body.subagent, path: was.path };
        s = body.frontText !== undefined ? withFront(s, frontOf(body.frontText), body.subagent.shape) : withFront(s, was.front || [], was.shape);
        state.subagents = state.subagents.map((x) => (x.name === body.old ? s : x));
      }
      return json(lib(state.subagents, { changed: ["claude"] }));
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

const settled = (page) => page.waitForFunction(() => !document.querySelector("#modal").getAnimations({ subtree: true }).length);
const still = (page) => page.waitForFunction(() => !document.querySelector("#view-library").getAnimations({ subtree: true }).some((a) => a.effect?.getComputedTiming().endTime !== Infinity));
// nothing wider than the window: the page, the Library, its rows and the editor
const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  const v = document.querySelector("#view-library");
  if (v.scrollWidth > v.clientWidth + 1) over.push("library " + v.scrollWidth + ">" + v.clientWidth);
  for (const e of document.querySelectorAll("#view-library .lib-subagent, #modal .lib-subagentedit *")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a Library subagent's front matter, shown and edited", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 390]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const imported = withFront(sub("reviewer", ["claude"]), frontOf("tools: Read, Grep\nmodel: opus\n" + HOOKS), "claude");
        const state = { subagents: [imported, sub("planner", ["claude", "opencode"])] };
        const posts = [], errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "subagents"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
        await page.route("**/*", server(lang, state, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        await v.locator(".lib-subagent").first().waitFor();
        const row = (name) => v.locator(".lib-subagent").filter({ has: page.locator(".name", { hasText: new RegExp("^" + name + "$") }) });
        const ed = page.locator("#modal .lib-subagentedit");
        const open = async (name) => {
          await still(page);
          await row(name).click();
          await ed.waitFor();
          await settled(page);
        };
        const save = async () => {
          await ed.locator(".bar button.primary").click();
          await ed.waitFor({ state: "detached" });
          return posts.shift();
        };
        // scrolled to first, as the reader does: a scroll that lands
        // after the click closes the menu it opened (scrollCloses)
        const pick = async (loc) => {
          await loc.scrollIntoViewIfNeeded();
          await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
          await loc.click();
        };
        const more = ed.locator(".lib-subagentmore"), box = ed.locator(".lib-subagentfrontin"), shape = ed.locator(".lib-subagentshape"), left = ed.locator(".lib-subagentfront-left");

        const model = ed.locator(".lib-subagentmodel"), modelHint = ed.locator(".lib-subagenthint-model");
        // imported with front matter: Advanced is open over it, each key as
        // written but its model, which is the picker's
        await open("reviewer");
        assert.equal((await model.textContent()).trim(), "opus", "the picker beside the front matter's model");
        assert.equal((await modelHint.textContent()).trim(), "");
        assert.equal(await page.locator("#modal select").count(), 0, "a native <select>");
        assert.equal(await more.evaluate((d) => d.open), true, "Advanced folded over the front matter");
        assert.equal((await more.locator(".lib-subagentfront").evaluate((e) => e.parentElement.previousElementSibling.textContent)).trim(), w("Front matter"));
        assert.equal(await box.inputValue(), "tools: Read, Grep\n" + HOOKS);
        assert.equal((await shape.textContent()).trim(), "Claude Code");
        assert.equal((await left.textContent()).trim(), w("Not written into the agents' files: {keys}", { keys: "hooks" }));
        assert.equal(await left.isVisible(), true);
        assert.deepEqual(await sideways(page), [], "sideways with the front matter");

        // whose words: the app menu, the two agents whose files take it
        await pick(shape);
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".pm-item").evaluateAll((xs) => xs.map((x) => x.textContent.trim())), ["Claude Code", "OpenCode"]);
        assert.deepEqual(await sideways(page), [], "sideways with the menu");
        await menu.locator(".pm-item").nth(0).click();
        await menu.waitFor({ state: "detached" });

        // a key changed, one taken out, one added that won't be written
        await box.fill("tools: Read, Grep\nmodel: sonnet\npermissionMode: bypassPermissions");
        assert.equal(await left.isVisible(), false, "the line said of the saved keys, gone while they're edited");
        const sent = await save();
        assert.equal(sent.what, "subagents/save");
        assert.equal(sent.body.frontText, "tools: Read, Grep\nmodel: sonnet\npermissionMode: bypassPermissions");
        assert.equal(sent.body.subagent.shape, "claude");
        await page.locator("#status").filter({ hasText: w("Not written into the agents' files: {keys}", { keys: "permissionMode" }) }).waitFor();
        assert.equal((await page.locator("#status").textContent()).includes(w("{name} saved", { name: "reviewer" })), true);

        // opened again with it, the model typed in the box now the
        // picker's; a save that leaves it alone sends none
        await open("reviewer");
        assert.equal(await box.inputValue(), "tools: Read, Grep\npermissionMode: bypassPermissions");
        assert.equal((await model.textContent()).trim(), "sonnet");
        assert.equal((await left.textContent()).trim(), w("Not written into the agents' files: {keys}", { keys: "permissionMode" }));
        await ed.locator(".lib-subagentdescin").fill("Reviews twice");
        const kept = await save();
        assert.equal("frontText" in kept.body, false, "front matter sent untouched");
        assert.equal("shape" in kept.body.subagent, false);
        assert.equal(kept.body.subagent.description, "Reviews twice");
        assert.equal(kept.body.subagent.model, "sonnet");

        // none yet: Advanced folded, the box empty; typed for OpenCode
        await open("planner");
        assert.equal(await more.evaluate((d) => d.open), false, "Advanced open with nothing in it");
        await more.locator("summary").click();
        await box.waitFor({ state: "visible" });
        await settled(page);
        assert.equal(await box.inputValue(), "");
        assert.equal(await left.count(), 0);
        await box.fill("mode: subagent\nmodel: sonnet\ntemperature: 0.2");
        await pick(shape);
        await menu.waitFor();
        await menu.locator(".pm-item").nth(1).click();
        await menu.waitFor({ state: "detached" });
        assert.equal((await shape.textContent()).trim(), "OpenCode");
        assert.deepEqual(await sideways(page), [], "sideways with typed front matter");
        const typed = await save();
        assert.equal(typed.body.frontText, "mode: subagent\nmodel: sonnet\ntemperature: 0.2");
        assert.equal(typed.body.subagent.shape, "opencode");
        await page.locator("#status").filter({ hasText: w("{name} saved", { name: "planner" }) }).waitFor();
        assert.equal((await page.locator("#status").textContent()).trim(), w("{name} saved", { name: "planner" }), "nothing left out, nothing said");

        // Claude Code's alias, which OpenCode can't run: the hint says so
        await open("planner");
        assert.equal(await box.inputValue(), "mode: subagent\ntemperature: 0.2");
        assert.equal((await model.textContent()).trim(), "sonnet");
        assert.equal((await modelHint.textContent()).trim(), w("Not set for {agents}: theirs runs on the model the agent picks", { agents: "OpenCode" }));
        await page.keyboard.press("Escape");
        await ed.waitFor({ state: "detached" });

        // cleared: sent empty, and the line goes
        await open("reviewer");
        await box.fill("");
        const cleared = await save();
        assert.equal(cleared.body.frontText, "");
        await open("reviewer");
        assert.equal(await left.count(), 0);
        await page.keyboard.press("Escape");
        await ed.waitFor({ state: "detached" });

        assert.deepEqual(posts, []);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
