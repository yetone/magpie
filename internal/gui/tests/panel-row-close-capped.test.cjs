// Run with Node's test runner and Playwright on the module path; see README.md.
// An agent's row opened and closed again in the tray panel leaves the panel
// as tall as before (ALL on Discord, Windows: after opening Codex's row to
// pick a model and closing it, the panel stayed at its least, 220px, three
// rows showing). Under reduced motion the row's box closed with no
// transition, so the page had already lost its height when the panel's
// edge was moved by it again. The window here takes the height asked for
// between the tray's least and most (220 to 560), as panelFrame does, so an
// opened row holds the panel at its tallest as on the reporter's screen.
// Each case: open and close one row; open one, then another, then close it;
// open and close within a beat, before the first move has settled. Under
// reduced motion a row opens at once too, as it closes. With and
// without reduced motion, en zh zh-TW ja de, Chromium and WebKit;
// MAGPIE_ASSETS selects older assets to see it fail, BROWSER, LANGS and
// MOTION narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const MIN = 220, MAX = 560;

function agents() {
  const options = ["gpt-6.1-sol", "gpt-6-sol", "glm-5"].map((m) => ({ value: "magpie/codex/" + m, ref: "codex/" + m, label: m, group: "ChatGPT" }));
  const effort = { key: "effort", label: "effort", value: "high", options: ["low", "medium", "high"].map((v) => ({ value: v, label: v })) };
  // five in use, as on the reporter's panel, and five more folded under them
  const set = ["claude", "codex", "opencode", "pi", "gemini"].map((id) => ({
    id, name: id, path: "/test/" + id, wired: true,
    fields: [{ key: "model", label: "model", value: "magpie/codex/gpt-6.1-sol", options }, effort, { key: "small", label: "small model", value: "magpie/codex/glm-5", options }],
  }));
  const unset = ["kimi", "qwen", "crush", "goose", "droid"].map((id) => ({ id, name: id, path: "/test/" + id, fields: [{ key: "model", label: "model", value: "", options }] }));
  return [...set, ...unset];
}

function serve(page, lang) {
  const state = { agents: agents(), profiles: [], settings: { lang, theme: "dark" } };
  const fits = [];
  const handler = async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"dark",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/window/fit") {
      // the tray's panel: the height asked for, between its least and most
      const h = Number(url.searchParams.get("h"));
      fits.push(h);
      await page.setViewportSize({ width: 440, height: Math.min(MAX, Math.max(MIN, h)) }).catch(() => {});
      return route.fulfill({ status: 204 });
    }
    if (url.pathname === "/api/gateway/trace") return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
  return { handler, fits };
}

// a fit that has settled: no new height asked for, and no row's box moving
async function settled(page, fits) {
  let n = -1;
  while (n !== fits.length) {
    n = fits.length;
    await page.waitForFunction(() => !document.getAnimations().some((a) => a.playState === "running" && a.effect?.target?.closest?.(".ag-open")));
    await page.waitForTimeout(500);
  }
  return fits[fits.length - 1];
}

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const motions = process.env.MOTION ? [process.env.MOTION] : ["no-preference", "reduce"];

for (const engine of engines) {
  test(`${engine}: a row opened and closed leaves the tray panel as it was`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const motion of motions) {
      await t.test(`${lang} ${motion}`, async () => {
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width: 440, height: 520 }, reducedMotion: motion });
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const s = serve(page, lang);
        await page.route("**/*", s.handler);
        await page.goto("http://magpie.test/?mode=panel");
        const row = (id) => page.locator(`#agents > .row.agent:has(.name:text-is("${id}"))`).first();
        await row("gemini").waitFor();
        const before = await settled(page, s.fits);
        // the rows in use and the fold's button are whole in it
        const whole = () => page.evaluate(() => { const v = document.querySelector("#view-agents"); return v.scrollHeight - v.clientHeight; });
        assert(await whole() <= 0, `the panel was short of its rows at ${before}px`);
        const say = (what) => `${what}: ${s.fits.join(" ")}`;

        // Codex opened, held at the panel's tallest, and closed
        await row("codex").locator(".who").click();
        if (motion === "reduce") {
          // under reduced motion the row opens at once, as it closes and as
          // the panel's edge moves (calm), not over 320ms
          const moving = await page.evaluate(() => document.getAnimations().filter((a) => a.effect?.target?.closest?.(".ag-open")).length);
          assert.equal(moving, 0, "the row's box moved opening under reduced motion");
        }
        const opened = await settled(page, s.fits);
        assert(opened > before, say("opening Codex's row didn't grow the panel"));
        await row("codex").locator(".who").click();
        assert.equal(await settled(page, s.fits), before, say("closing Codex's row"));
        assert(await whole() <= 0, say("the rows don't fit after closing"));

        // one row opened, then another (the first closes), then it closed
        await row("codex").locator(".who").click();
        await settled(page, s.fits);
        await row("claude").locator(".who").click();
        await settled(page, s.fits);
        assert.equal(await page.locator("#agents .row.agent.open").count(), 1);
        await row("claude").locator(".who").click();
        assert.equal(await settled(page, s.fits), before, say("closing Claude's row after Codex's"));

        // opened and closed within a beat, before the first move settled
        await row("opencode").locator(".who").click();
        await page.waitForTimeout(60);
        await row("opencode").locator(".who").click();
        assert.equal(await settled(page, s.fits), before, say("opening and closing OpenCode's row at once"));
        assert(await whole() <= 0, say("the rows don't fit after a quick open and close"));

        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
