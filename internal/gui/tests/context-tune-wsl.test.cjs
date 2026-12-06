// Run with Node's test runner and Playwright on the module path; see README.md.
// Nine499 on #7460: Claude Code run in a WSL distro, magpie on Windows.
// Usage › Context had one Claude Code card, and its Use wrote the window
// into Windows' settings.json. A distro's Claude Code is a card of its
// own, named as /api/state names it, and Use and Undo on it go to
// that install (claude@wsl:<distro>), this computer's to "claude". In
// Chromium and WebKit, in English and Chinese, wide and narrow.
// MAGPIE_ASSETS runs it against another version's assets.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const curve = (lo, hi, best) => {
  const pts = [];
  for (let v = lo; v <= hi; v += 10000) pts.push({ value: v, cost: 1e9 + Math.abs(v - best) * 3000, compacts: Math.round(9e6 / v) });
  return pts;
};
const facts = { calls: 4100, streams: 60, compacts: 813, peak: 166000, after: 57000, growth: 1000, rework: 4700, quick: 0.95, pause: 0.045, away: 0.005, hour: 0.9 };
const wslName = "Claude Code · WSL Ubuntu";

function tune(set) {
  const opus = set["claude@wsl:Ubuntu/compact/claude-opus-5"];
  return {
    days: 7,
    agents: [
      // this computer's: its own cache, no calls
      { agent: "claude", calls: 0, advice: [{ knob: "cache_ttl", setting: {}, few: true }] },
      { agent: "claude@wsl:Ubuntu", calls: 4300, advice: [
        { knob: "compact", model: "claude-opus-5", setting: opus || {},
          compact: { model: "claude-opus-5", current: opus ? +opus.value : 200000, best: 150000, cost: 1.9e9, low: 1.46e9, curve: curve(100000, 200000, 150000), facts } },
        { knob: "cache_ttl", setting: { value: "1h", source: "settings" }, few: true },
        // Long conversations Sync wrote into the distro: Claude Code's own
        { knob: "compact", model: "claude-sonnet-5", setting: { value: "400000", source: "long" }, few: true },
      ] },
    ],
  };
}

function serve(lang, posts) {
  const state = { agents: [
    { id: "claude", name: "Claude Code", path: "/test/claude", fields: [] },
    { id: "claude@wsl:Ubuntu", name: wslName, wsl: "Ubuntu", path: "/test/wsl/claude", fields: [] },
  ], profiles: [], settings: { lang, theme: "light" } };
  const set = {};
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json({ ...state.settings, agentCompacts: { claude: { at: 400000 } } });
    if (url.pathname === "/api/tune") return json(tune(set));
    if (url.pathname === "/api/tune/apply" || url.pathname === "/api/tune/undo") {
      const b = JSON.parse(r.request().postData());
      posts.push({ path: url.pathname, ...b });
      const key = [b.agent, b.knob, b.model].join("/");
      if (url.pathname.endsWith("apply")) set[key] = { value: b.value, source: "model", ours: true };
      else delete set[key];
      return json(set[key] || {});
    }
    if (url.pathname === "/api/context") return json({ days: 7, agents: [], sessions: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType, status: 200 });
  };
}

const undo = { en: "Undo", zh: "撤销" };
const long = { en: `Long conversations in ${wslName}`, zh: `${wslName} 的长对话` };
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a WSL distro's Claude Code is a card of its own, changed in that install`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(undo)) for (const [width, height] of [[420, 760], [1100, 760]]) {
      await t.test(`${lang}, ${width}x${height}`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.usageTab", "context"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [];
        await page.route("**/*", serve(lang, posts));
        // the settings read first, as the Settings page or an agent's sheet
        // reads them: the card says whose Long conversations it is
        await page.goto("http://magpie.test/?view=agents");
        await page.evaluate(() => { loadSettings(); });
        await page.waitForFunction(() => prefs?.agentCompacts);
        await page.locator('#nav button[data-view="usage"]').evaluate((b) => b.click());
        const cards = page.locator(".ctx-tune");
        await cards.first().waitFor();
        assert.equal(await cards.count(), 2);
        assert.equal(await cards.nth(0).locator(".ctx-who b").innerText(), "Claude Code");
        const wsl = cards.nth(1);
        assert.equal(await wsl.locator(".ctx-who b").innerText(), wslName);
        // the distro's Claude Code follows Claude Code's own Long conversations
        await wsl.getByText(long[lang]).waitFor();

        // the window's Use; the card's cache row has a Use of its own
        const use = wsl.locator(".ctx-tune-row button.primary", { hasText: "150K" });
        await use.evaluate((b) => b.click());
        await wsl.locator(".ctx-tune-row button", { hasText: undo[lang] }).first().waitFor();
        assert.deepEqual(posts, [{ path: "/api/tune/apply", agent: "claude@wsl:Ubuntu", knob: "compact", model: "claude-opus-5", value: "150000" }]);
        assert.match(await page.locator("#status").innerText(), new RegExp(wslName));
        await wsl.locator(".ctx-tune-row button", { hasText: undo[lang] }).first().evaluate((b) => b.click());
        await use.waitFor();
        assert.deepEqual(posts[1], { path: "/api/tune/undo", agent: "claude@wsl:Ubuntu", knob: "compact", model: "claude-opus-5", value: "" });

        const over = await page.evaluate(() => {
          const view = document.querySelector("#view-usage");
          return view.scrollWidth > view.clientWidth + 1 ? view.scrollWidth + ">" + view.clientWidth : "";
        });
        assert.equal(over, "");
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
