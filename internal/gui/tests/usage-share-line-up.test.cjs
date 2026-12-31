// Run with Node's test runner and Playwright on the module path; see README.md.
// The Usage page's lists (Agents, Models, Accounts, Gateway keys) draw each
// row's share of the tokens as a bar. A bar chart's bars share one start
// and one track (Guanran928 on X): each bar began after its own logo and
// ended where its own figures began, so a row with a long "… cached · hit
// rate …" line had a short track, the Other row's began under its chevron,
// a row with actions ended its track elsewhere, and the rows folded under
// Other were indented with their bars. Every track of a list now starts at
// one place and is one width, the rows opened under Other and those opened
// under the hidden line included. Chromium and WebKit, every language, a
// wide window, narrow ones and magpie web on a phone; no backend, the API
// is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];

const now = Date.now();
const ago = (ms) => new Date(now - ms).toISOString();
const H = 3600e3, D = 24 * H;
// figures of every length: a row with a long cache line, one with a short
// one, one with nothing cached, a cost and none
const G = (id, name, input, output, cache, cost, last, icon) => ({ id, name, icon: icon || "generic", calls: 10 + input % 977, errors: input % 3, retried: input % 2, input, output, cache_read: cache, cache_write: 0, cost, ...(last ? { last } : {}) });
const KEPT = [
  G("opencode", "OpenCode", 4.73e9, 1.09e8, 2.081e10, 142.43, ago(H)),
  G("deepseek", "DeepSeek Harness", 2.07e8, 5.1e7, 1.019e10, 141.72, ago(H)),
  G("zcode", "ZCode", 3.7e7, 7.5e6, 1.6e9, 45.69, ago(H)),
  G("claude-desktop", "Claude Desktop", 19700, 7.7e6, 1.57e9, 664.03, ago(H)),
  G("curl", "curl", 174, 126, 0, 0, ago(H)),
  G("laptop", "laptop", 58, 16, 0, 0, ago(H)),
  G("hidden-one", "python-httpx", 900, 100, 0, 0, ago(H)),
];
// small clients idle for days: folded into Other
const FOLDED = [];
for (let i = 0; i < 7; i++) FOLDED.push(G("t" + i, "client-" + i, 900 - i, 10 * i, i ? 5e3 * i : 0, i ? 0.01 * i : 0, ago(5 * D)));
const AGENTS = [...KEPT, ...FOLDED];
const sum = (gs, k) => gs.reduce((n, g) => n + g[k], 0);
const MODELS = [
  { ...G("m1", "glm-5", 4e9, 1e8, 2e10, 120.5), model: "glm-5", provider: "p" },
  { ...G("m2", "deepseek-v4", 9e8, 6e7, 1e10, 99), model: "deepseek-v4", provider: "p" },
  { ...G("m3", "tiny", 300, 20, 0, 0), model: "tiny", provider: "p" },
  // a row with no model of its own has no actions
  { ...G("m4", "", 70000, 900, 0, 0) },
];
const ACCOUNTS = [
  { ...G("p@me", "me", 5e9, 2e8, 3e10, 300), provider: "p", account: "me", sub: "P" },
  { ...G("p@you", "you", 2000, 100, 0, 0), provider: "p", account: "you", sub: "P" },
];
const KEYS = [
  { ...G("k1", "laptop key", 3e9, 1e8, 1e10, 50) },
  { ...G("k2", "ci", 120, 40, 0, 0) },
];
const USAGE = {
  calls: sum(AGENTS, "calls"), errors: 0, input: sum(AGENTS, "input"), output: sum(AGENTS, "output"), reasoning: 0, cache_read: sum(AGENTS, "cache_read"), cache_write: 0, unpriced: 0, cost: sum(AGENTS, "cost"), bucket: "day",
  series: [],
  path: "~/.config/magpie/usage.jsonl",
  agents: AGENTS, models: MODELS, accounts: ACCOUNTS, callerKeys: KEYS,
};

function server(lang, web) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const settings = () => ({ lang, theme: "light", usageAgentsHidden: ["hidden-one"] });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [], profiles: [], settings: settings(), fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json(USAGE);
    if (url.pathname === "/api/providers") return json({ providers: [{ id: "p", name: "P", type: "openai", accounts: [] }], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// every bar's track of one list: where it starts and how wide it is
const tracks = (p, sel) => p.evaluate((sel) => [...document.querySelectorAll(sel)].filter((s) => s.offsetParent).map((s) => {
  const b = s.getBoundingClientRect(), row = s.closest(".row");
  return { id: row.dataset.id, left: +b.left.toFixed(1), width: +b.width.toFixed(1) };
}), sel);
function lineUp(list, what) {
  assert(list.length >= 2, `${what}: at least two bars to compare`);
  const [first] = list;
  const off = list.filter((x) => Math.abs(x.left - first.left) > 0.75 || Math.abs(x.width - first.width) > 0.75);
  assert.deepEqual(off, [], `${what}: every bar starts at ${first.left} and is ${first.width} wide (${first.id})`);
  assert(first.width >= 40, `${what}: the track has room (${first.width}px)`);
}

const SIZES = [{ width: 1200, web: false }, { width: 760, web: false }, { width: 560, web: false }, { width: 390, web: true }];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": every bar of a Usage list starts at one place and is one width", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const { width, web } of SIZES) {
        await t.test(`${lang} ${width}${web ? " web" : ""}`, async () => {
          const errors = [];
          const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce", hasTouch: web, isMobile: web && engine === "chromium" });
          const p = await ctx.newPage();
          p.setDefaultTimeout(5000);
          p.setDefaultNavigationTimeout(60000);
          p.on("pageerror", (e) => errors.push(e.message));
          await p.route("**/*", server(lang, web));
          await p.goto("http://magpie.test/");
          const nav = p.locator('[data-view="usage"]:visible').first();
          if (await nav.count()) await nav.click();
          else await p.evaluate(() => show("usage"));
          await p.locator("#usageAgents .row.stat.us-other").waitFor();
          await p.locator("#usageKeys .row.stat").first().waitFor();

          // Other and the hidden line opened: their rows are the list's too
          await p.locator("#usageAgents .us-other").click();
          await p.locator("#usageAgents .us-folded .row.stat").first().waitFor();
          await p.locator("#usageAgentsHid .us-hidline").click();
          await p.locator("#usageAgentsHid .row.stat").first().waitFor();
          await p.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await p.evaluate(() => document.querySelector("#usageAgents").scrollIntoView({ block: "start" }));
            await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-share-line-up.png`) });
          }
          lineUp(await tracks(p, "#usageAgents .row.stat .share, #usageAgentsHid .row.stat .share"), "Agents");
          lineUp(await tracks(p, "#usageModels .row.stat .share"), "Models");
          lineUp(await tracks(p, "#usageAccounts .row.stat .share"), "Accounts");
          lineUp(await tracks(p, "#usageKeys .row.stat .share"), "Gateway keys");

          // a hovered row's actions show over its bar's end, the track left
          // as it was
          if (!web) {
            const before = await tracks(p, "#usageAgents .row.stat .share");
            await p.locator('#usageAgents > .row.stat[data-id="curl"]').hover();
            lineUp(await tracks(p, "#usageAgents .row.stat .share"), "Agents, one row hovered");
            assert.deepEqual(await tracks(p, "#usageAgents .row.stat .share"), before, "a hover moves no bar");
          }

          // nothing is wider than the page
          const wide = await p.evaluate(() => { const v = document.querySelector("#view-usage"); return [v.scrollWidth, v.clientWidth]; });
          assert(wide[0] <= wide[1] + 1, "no sideways scroll: " + wide);
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}

// Out of sight a list has no width, which was taken for a new one: leaving
// the page lined every bar up with nothing to see, and coming back did it
// once more before the page's first picture. The lists now come back as they
// stood, with nothing written; another window's width or font meanwhile is
// lined up for as ever.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": back on the page, the bars stand as they were lined up", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const errors = [];
    const p = await browser.newPage({ viewport: { width: 1200, height: 800 }, reducedMotion: "reduce" });
    p.on("pageerror", (e) => errors.push(e.message));
    await p.route("**/*", server("en", false));
    await p.goto("http://magpie.test/");
    const go = async (view) => {
      await p.locator(`#nav button[data-view="${view}"]`).click();
      await p.locator("#view-" + view).waitFor();
      await p.evaluate(() => new Promise((r) => { const next = (n) => n ? requestAnimationFrame(() => next(n - 1)) : r(); next(6); }));
    };
    await go("usage");
    await p.locator("#usageKeys .row.stat").first().waitFor();
    const LISTS = "#usageAgents, #usageModels, #usageAccounts, #usageKeys";
    const stand = () => p.evaluate((sel) => [...document.querySelectorAll(sel)].map((b) => `${b.id} ${b.className} ${b.style.cssText}`), LISTS);
    // how often the lists' columns are written on a way out and back, with
    // what changed meanwhile; they stand then as they would lined up now
    const away = async (change = async () => {}) => {
      await p.evaluate((sel) => {
        window.linedN = 0;
        window.lined = new MutationObserver((rs) => { window.linedN += rs.length; });
        for (const b of document.querySelectorAll(sel)) window.lined.observe(b, { attributes: true, attributeFilter: ["class", "style"] });
      }, LISTS);
      await go("providers");
      await change();
      await go("usage");
      const wrote = await p.evaluate(() => { const n = window.linedN + window.lined.takeRecords().length; window.lined.disconnect(); return n; });
      const back = await stand();
      await p.evaluate(() => usageLineUp());
      assert.deepEqual(back, await stand(), "the lists stand as they would lined up now");
      lineUp(await tracks(p, "#usageAgents .row.stat .share"), "Agents, back on the page");
      return wrote;
    };
    const first = await stand();
    assert(first.every((s) => /--us-num: \d{2,}px/.test(s)), "lined up as the page opens: " + first);
    assert.equal(await away(), 0, "nothing is written on the lists on a way out and back");
    assert.deepEqual(await stand(), first);
    await away(() => p.setViewportSize({ width: 700, height: 800 }));
    assert.notDeepEqual(await stand(), first, "a narrower window's lists are lined up for it");
    await away(() => p.setViewportSize({ width: 1200, height: 800 }));
    assert.deepEqual(await stand(), first);
    await away(() => p.evaluate(() => {
      const root = document.documentElement;
      root.style.setProperty("--ui-font", "monospace");
      root.setAttribute("data-fonts", "");
    }));
    assert.notDeepEqual(await stand(), first, "another font's figures are measured anew");
    assert.deepEqual(errors, []);
  });
}
