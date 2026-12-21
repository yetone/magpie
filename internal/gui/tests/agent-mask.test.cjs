// Run with Node's test runner and Playwright on the module path; see README.md.
// rgb_cn on X: masking was one switch for every agent. An agent's Details
// now has its own under Advanced, the three a gateway key has: As in
// Settings (what Settings says, named), On or Off, saved for that agent by
// the id its lists are kept by (settings.AgentRedact). The fold opens by
// itself while one is set, and stays as the reader left it on a pick. An
// agent with a settings list has it in the list's Advanced; one with none
// in an Advanced of its own. Every language, narrow too.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { agentRow } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const words = {
  en: { every: "As in Settings · On", on: "On", off: "Off", label: "Masking", more: "Advanced" },
  zh: { every: "跟随设置 · 开启", on: "开启", off: "关闭", label: "脱敏", more: "高级" },
  "zh-TW": { every: "跟隨設定 · 開啟", on: "開啟", off: "關閉", label: "脫敏", more: "進階" },
  ja: { every: "設定に従う · オン", on: "オン", off: "オフ", label: "マスク", more: "詳細設定" },
  de: { every: "Wie in Einstellungen · An", on: "An", off: "Aus", label: "Maskierung", more: "Erweitert" },
  ko: { every: "설정 따름 · 켬", on: "켬", off: "끔", label: "마스킹", more: "고급" },
};
const row = (id) => `.row.agent[data-id="${id}"]`;

async function openPage(t, engine, lang, width, own = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
  const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-agent-mask.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  // Settings masks; OpenCode (a settings list) and Aider (none) set
  // nothing of their own unless the test says
  const cur = { lang, theme: "light", redact: true, agentRedact: own };
  // Aider: no fields, so no settings list; it lists magpie's models itself
  const agents = [agentRow("opencode", "OpenCode"), { ...agentRow("aider", "Aider"), fields: [], models: { shown: 1, listed: 1, by: [{ name: "Relay", icon: "generic", n: 1 }] } }];
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url()), json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents, profiles: [], settings: cur });
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/settings/agent-redact") {
      const body = route.request().postDataJSON();
      posts.push(body);
      const m = { ...cur.agentRedact };
      if (body.mode) m[body.agent] = body.mode; else delete m[body.agent];
      cur.agentRedact = m;
      return json(cur);
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  });
  await page.goto("http://magpie.test/?view=agents");
  await page.locator(row("opencode") + " .ag-link").waitFor();
  return { page, errors, posts };
}

const overflows = (page) => page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
const modeOf = (page, id) => page.locator(row(id) + " .ag-mask").getAttribute("data-mode");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) for (const width of [1180, 390]) {
    test(`${engine} ${lang} ${width}: an agent's Details sets its own masking under Advanced`, async (t) => {
      const w = words[lang];
      const { page, errors, posts } = await openPage(t, engine, lang, width);
      for (const id of ["opencode", "aider"]) {
        await page.locator(row(id) + " .ag-link").click();
        const fold = page.locator(row(id) + " details.own-fields");
        await fold.waitFor({ state: "attached" });
        // seldom changed: folded while nothing is set
        assert.equal(await fold.evaluate((d) => d.open), false, id);
        assert.equal((await fold.locator(":scope > summary").textContent()).trim(), w.more);
        await fold.locator(":scope > summary").click();
        const pick = page.locator(row(id) + " .ag-mask");
        await pick.waitFor();
        assert.equal(await page.locator(row(id) + " .agent-mask .name").textContent(), w.label);
        assert.equal((await pick.textContent()).trim(), w.every);
        assert.equal(await overflows(page), false, id + ": the page scrolls sideways");

        await pick.click();
        await page.locator(".sess-menu .pm-item", { hasText: new RegExp(`^\\s*${w.on}\\s*$`) }).click();
        await page.waitForFunction((id) => document.querySelector(`.row.agent[data-id="${id}"] .ag-mask`)?.dataset.mode === "on", id);
        assert.deepEqual(posts.at(-1), { agent: id, mode: "on" });
        assert.equal((await page.locator(row(id) + " .ag-mask").textContent()).trim(), w.on);

        await page.locator(row(id) + " .ag-mask").click();
        await page.locator(".sess-menu .pm-item", { hasText: new RegExp(`^\\s*${w.off}\\s*$`) }).click();
        await page.waitForFunction((id) => document.querySelector(`.row.agent[data-id="${id}"] .ag-mask`)?.dataset.mode === "off", id);
        assert.deepEqual(posts.at(-1), { agent: id, mode: "off" });
        assert.equal(await overflows(page), false, id + ": the page scrolls sideways");

        // back to what Settings says, the fold still open as it was left
        await page.locator(row(id) + " .ag-mask").click();
        await page.locator(".sess-menu .pm-item", { hasText: w.every }).click();
        await page.waitForFunction((id) => document.querySelector(`.row.agent[data-id="${id}"] .ag-mask`)?.dataset.mode === "", id);
        assert.deepEqual(posts.at(-1), { agent: id, mode: "" });
        assert.equal(await fold.evaluate((d) => d.open), true, id + ": the fold closed under the reader");
      }
      assert.equal(posts.length, 6);
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: an agent with its own masking set shows it open`, async (t) => {
    const { page, errors } = await openPage(t, engine, "en", 390, { opencode: "off", aider: "on" });
    for (const [id, mode, name] of [["opencode", "off", "Off"], ["aider", "on", "On"]]) {
      await page.locator(row(id) + " .ag-link").click();
      const pick = page.locator(row(id) + " .ag-mask");
      await pick.waitFor();
      assert.equal(await page.locator(row(id) + " details.own-fields").evaluate((d) => d.open), true, id);
      assert.equal(await modeOf(page, id), mode);
      assert.equal((await pick.textContent()).trim(), name);
    }
    assert.deepEqual(errors, []);
  });
}
