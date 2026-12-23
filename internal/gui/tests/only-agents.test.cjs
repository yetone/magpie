// Run with Node's test runner and Playwright on the module path; see README.md.
// The agents that may use a provider (CyberCaius on Discord: only Claude
// Code on their own subscription). The editor's Advanced of every saved
// provider has Allowed agents: All agents, or those ticked in its menu,
// magpie's own requests first. A config folder's Claude Code goes with
// Claude Code. The choice waits for Save and goes out before the
// provider's own save; one put back as saved, and an editor left alone,
// send none. A new provider has no such row. In every language, wide and
// narrow, in Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const relay = (id, name, more) => ({
  id, name, icon: "generic", chat: `https://${id}.example.com/v1`, responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", maxConcurrency: null, ...more,
});

function serve(lang, posts) {
  const providers = { providers: [relay("open", "Open"), relay("kept", "Kept", { onlyAgents: ["claude", "gone"] })], presets: [], excluded: [], gateway: { running: true, window: true } };
  const agents = [
    { id: "claude", name: "Claude Code", icon: "", path: "/test/settings.json", fields: [] },
    { id: "claude#work", name: "Claude Code (work)", icon: "", path: "/test/work/settings.json", fields: [] },
    { id: "codex", name: "Codex", icon: "", path: "/test/config.toml", fields: [] },
  ];
  const state = { agents, profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/provider-keys") return json({ keys: [] });
    if (url.pathname.startsWith("/api/provider/") && req.method() === "POST") {
      posts.push({ action: url.pathname.slice("/api/provider/".length), body: req.postDataJSON() });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const STRINGS = ["Allowed agents", "All agents", "Agents that may use this provider", "Magpie's own requests"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",")) {
    for (const width of [900, 400]) {
      const open = async (t, name, shot) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${shot}-only-agents.png`) });
          }
          await browser.close();
        });
        page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [];
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: name }).click();
        const adv = page.locator(".editor details.advanced");
        await adv.waitFor({ state: "attached" });
        if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
        await page.locator(".editor .only-agents").waitFor();
        await page.waitForTimeout(300); // the editor drawn again as what it asked for comes in
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
        return { page, errors, posts, tr };
      };
      const btn = (page) => page.locator(".editor .only-agents");
      const menu = (page) => page.locator(".proto-menu");
      const item = (page, name) => menu(page).locator(".pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}$`) }) });
      const press = async (page) => {
        await btn(page).scrollIntoViewIfNeeded();
        await page.waitForTimeout(200);
        await btn(page).click();
        await menu(page).waitFor();
      };
      const shut = async (page) => { await page.keyboard.press("Escape"); await menu(page).waitFor({ state: "detached" }); };
      const save = async (page, tr) => page.locator(".editor .bar").getByRole("button", { name: await tr("Save"), exact: true }).click();
      const saved = async (page, posts) => { for (let i = 0; i < 60 && !posts.some((p) => p.action === "save"); i++) await page.waitForTimeout(50); assert(posts.some((p) => p.action === "save"), "saved"); };
      const inView = async (loc, what) => {
        const r = await loc.evaluate((e) => { const b = e.getBoundingClientRect(); return { l: b.left, r: b.right, w: innerWidth }; });
        assert(r.l >= 0 && r.r <= r.w + 0.5, `${what} runs out of the window: ${JSON.stringify(r)}`);
      };

      test(`${engine} ${lang} ${width}px: a provider is kept to the agents ticked, and Save writes it before the provider`, async (t) => {
        const { page, errors, posts, tr } = await open(t, "Open", "set");
        if (lang !== "en") {
          const lacking = await page.evaluate(([ks, l]) => ks.filter((k) => !I18N[l]?.[k]), [STRINGS, lang]);
          assert.deepEqual(lacking, [], `every string has its ${lang}`);
        }
        const own = await tr("Magpie's own requests"), all = await tr("All agents");
        assert.equal(await page.locator(".editor label", { hasText: await tr("Allowed agents") }).count(), 1);
        assert.equal(await btn(page).textContent(), all);
        assert.equal(await btn(page).getAttribute("aria-label"), await tr("Agents that may use this provider"));
        await press(page);
        await inView(menu(page), "the menu");
        assert.deepEqual(await menu(page).locator(".pm-name").allTextContents(), [all, own, "Claude Code", "Codex"], "magpie's own first, a config folder's Claude Code not on its own");
        await item(page, "Claude Code").click();
        assert.equal(await btn(page).textContent(), "Claude Code");
        await item(page, own).click();
        await shut(page);
        assert.deepEqual((await btn(page).textContent()).split(", ").sort(), ["Claude Code", own].sort());
        await inView(btn(page), "the button");
        assert.equal(posts.length, 0, "nothing written before Save");
        await save(page, tr);
        await saved(page, posts);
        const sent = posts.filter((p) => p.action === "onlyagents").map((p) => ({ ...p.body, agents: [...p.body.agents].sort() }));
        assert.deepEqual(sent, [{ id: "open", agents: ["claude", "magpie"] }]);
        assert(posts.findIndex((p) => p.action === "save") > posts.findIndex((p) => p.action === "onlyagents"), "the agents go out before the provider's save");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a kept provider says its agents, and All agents lets every one use it`, async (t) => {
        const { page, errors, posts, tr } = await open(t, "Kept", "kept");
        // one magpie no longer lists is named by its id, and stays in the menu
        assert.equal(await btn(page).textContent(), "Claude Code, gone");
        await press(page);
        assert.equal(await item(page, "gone").count(), 1);
        await item(page, await tr("All agents")).click();
        await page.waitForFunction((w) => document.querySelector(".editor .only-agents").textContent === w, await tr("All agents"));
        if (await menu(page).count()) await shut(page);
        await save(page, tr);
        await saved(page, posts);
        assert.deepEqual(posts.filter((p) => p.action === "onlyagents").map((p) => p.body), [{ id: "kept", agents: [] }]);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: put back as saved, or left alone, it sends nothing`, async (t) => {
        const { page, errors, posts, tr } = await open(t, "Kept", "back");
        await press(page);
        await item(page, "Codex").click();
        await item(page, "Codex").click();
        await shut(page);
        assert.equal(await btn(page).textContent(), "Claude Code, gone");
        await save(page, tr);
        await saved(page, posts);
        assert.equal(posts.filter((p) => p.action === "onlyagents").length, 0);
        assert.deepEqual(errors, []);
      });
    }
  }
}
