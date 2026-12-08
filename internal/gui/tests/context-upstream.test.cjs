// Run with Node's test runner and Playwright on the module path; see README.md.
// supermc5657 on Discord: Pi through the agy-cli plugin was counted 11.3K,
// and the card spread the 11.3K over what Pi sent, so its 651-token prompt
// read 5K and its tools 6.3K, where Pi alone shows 1.5K. The vendor's
// count beyond what the agent sent (gateway.PartUpstream) is its own part,
// "Added upstream": the legend, the grid, the map and the stack bar show
// Pi's parts at their size and the rest apart, in a plain grey; it opens
// no text and has no tab of its own, and the state's tip says so. Every
// language, at a desk's and a phone's width, Chromium and WebKit;
// MAGPIE_ASSETS selects older assets to see it fail, BROWSER, LANGS and
// WIDTHS narrow a run, and ARTIFACT_DIR keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const now = Date.now();
const ago = (m) => new Date(now - m * 60000).toISOString();

// the reporter's request, as the gateway now gives it: Pi's 1,465 tokens
// at their size and the 9,853 more the vendor counted
const latest = {
  window: 512000, tokens: 11318, counted: true, turns: 1,
  parts: [
    { kind: "system", tokens: 651, items: [{ name: "prompt", tokens: 651 }] },
    { kind: "tools", tokens: 812, items: [{ name: "edit", tokens: 338 }, { name: "read", tokens: 196 }, { name: "bash", tokens: 158 }, { name: "write", tokens: 120 }] },
    { kind: "chat", tokens: 2, items: [{ name: "1", tag: "turn", tokens: 2 }] },
    { kind: "upstream", tokens: 9853 },
  ],
};
const context = (days) => ({
  days,
  agents: [
    { agent: "pi", requests: 1, sessions: 1, errors: 0, calls: 1, median: 11318, p90: 11318, baseline: 1463, window: 512000, cache: 0, growth: 0, peakFill: 0.02, compacts: 0,
      shares: { system: 0.058, tools: 0.072, chat: 0.0002, upstream: 0.87 }, mcp: 0,
      score: 90, scores: [{ key: "cache", points: 25, most: 35 }, { key: "lean", points: 25, most: 25 }, { key: "pace", points: 20, most: 20 }, { key: "reliable", points: 20, most: 20 }],
      tags: [], models: ["agy-cli/gemini-3.5-pro"], latestId: 7, latestTime: ago(2) },
  ],
  sessions: [
    { agent: "pi", key: "pi-0001", title: "你好", model: "agy-cli/gemini-3.5-pro", first: ago(2), last: ago(2), requests: 1, peak: 11318, window: 512000,
      latest, latestId: 7, points: [{ id: 7, time: ago(2), tokens: 11318 }] },
  ],
});

function serve(lang, asked) {
  const state = { agents: [{ id: "pi", name: "Pi", path: "/test/pi", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/context") return json(context(+url.searchParams.get("days")));
    if (url.pathname === "/api/context/text") {
      asked.push(url.searchParams.get("kind"));
      return r.fulfill({ json: { id: 7, kind: url.searchParams.get("kind"), items: [], kept: 10 } });
    }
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

async function wheelTo(page, l) {
  const v = await page.locator("#view-usage").boundingBox();
  await page.mouse.move(v.x + v.width / 2, 300);
  for (let i = 0; i < 40 && await l.evaluate((b) => b.getBoundingClientRect().bottom > innerHeight - 70); i++) {
    await page.mouse.wheel(0, 120);
    await page.waitForTimeout(50);
  }
  for (let last = null, same = 0, i = 0; i < 60 && same < 2; i++) {
    await page.waitForTimeout(100);
    const now = await l.evaluate((b) => { const r = b.getBoundingClientRect(); return r.x + "," + r.y + "," + document.querySelector("#view-usage")?.scrollTop; });
    same = now === last ? same + 1 : 0;
    last = now;
  }
}

const words = {
  en: { up: "Added upstream", sys: "System prompt", tools: "Tools", tip: /added upstream/ },
  zh: { up: "上游添加", sys: "系统提示词", tools: "工具", tip: /上游添加/ },
  "zh-TW": { up: "上游添加", sys: "系統提示詞", tools: "工具", tip: /上游添加/ },
  ja: { up: "上流で追加", sys: "システムプロンプト", tools: "ツール", tip: /上流で追加/ },
  de: { up: "Unterwegs hinzugefügt", sys: "Systemprompt", tools: "Tools", tip: /unterwegs hinzugefügt/ },
};
const LANGS = (process.env.LANGS || Object.keys(words).join(",")).split(",");
const WIDTHS = (process.env.WIDTHS || "1100,420").split(",").map(Number);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const width of WIDTHS) {
      const w = words[lang];
      test(`${engine} ${lang} ${width}px: what the vendor counted beyond the agent's request is its own part`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 } })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], asked = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, asked));
        await page.addInitScript(() => { try { if (!sessionStorage.getItem("set")) { localStorage.clear(); localStorage.setItem("magpie.usageTab", "context"); localStorage.setItem("magpie.ctxLook", "grid"); sessionStorage.setItem("set", "1"); } } catch {} });
        await page.goto("http://magpie.test/?view=usage");
        const row = page.locator(".ctx-sess-row").first();
        await row.waitFor();
        await wheelTo(page, row);
        await row.click();
        const card = page.locator(".ctx-sess.open .ctx-card");
        await card.waitFor();

        // the legend: Pi's parts at their size, the rest apart
        const leg = (k) => card.locator(".ctx-leg", { has: page.locator(".dot.k-" + k) });
        const val = async (k) => (await leg(k).locator(".v").innerText()).trim();
        assert.equal(await val("system"), "651");
        assert.equal(await val("tools"), "812");
        assert.equal(await val("upstream"), "9.9K");
        assert.equal((await leg("upstream").locator(".n").innerText()).trim(), w.up);
        assert.equal(await card.locator(".ctx-big b").first().innerText(), "11.3K");
        // in a grey of its own: not a part's colour, nor the free cells'
        const colours = await card.evaluate((c) => {
          const bg = (s) => getComputedStyle(c.querySelector(s)).backgroundColor;
          return { up: bg(".ctx-leg .dot.k-upstream"), parts: ["system", "tools", "chat"].map((k) => bg(".ctx-leg .dot.k-" + k)), free: bg(".ctx-leg .dot.free") };
        });
        assert.ok(!colours.parts.includes(colours.up) && colours.up !== colours.free, JSON.stringify(colours));
        const [r, g, b] = colours.up.match(/[\d.]+/g).map(Number);
        assert.ok(Math.max(r, g, b) - Math.min(r, g, b) < 12, "a plain grey: " + colours.up);

        // its cells: the used ones but a cell for each of Pi's three parts,
        // each under a cell's 1,280 tokens
        const cells = await card.evaluate((c) => {
          const n = (s) => c.querySelectorAll(".ctx-waffle > i" + s).length;
          return { up: n(".k-upstream"), used: n(":not(.free)") };
        });
        assert.ok(cells.used === 9 && cells.up === cells.used - 3, JSON.stringify(cells));

        // it opens nothing, and is no tab of the contents
        assert.equal(await leg("upstream").getAttribute("role"), null);
        assert.equal(await leg("system").getAttribute("role"), "button");
        const up = card.locator(".ctx-waffle > i.k-upstream").first();
        await wheelTo(page, up);
        await up.click();
        await leg("upstream").click();
        await page.waitForTimeout(300);
        assert.deepEqual(asked, [], "the part added upstream asked for text");
        assert.ok(await page.locator("#modal").isHidden());
        assert.equal(await up.evaluate((e) => getComputedStyle(e).cursor), "default");
        const tabs = (await card.locator(".ctx-contents .segs button").allInnerTexts()).map((s) => s.trim());
        assert.ok(tabs.includes(w.tools) && !tabs.includes(w.up), tabs.join(" | "));

        // the state says how it was counted
        assert.match(await card.locator(".ctx-state").getAttribute("title"), w.tip);

        // the map: a tile of its own, which opens nothing either
        await card.locator(".ctx-look-b[data-k='map']").click();
        const tile = card.locator(".ctx-map > .ctx-tile.k-upstream");
        await tile.waitFor();
        await page.waitForTimeout(500);
        assert.equal(await card.locator(".ctx-map > .ctx-tile.k-system").count(), 1);
        await tile.click();
        await page.waitForTimeout(300);
        assert.deepEqual(asked, []);
        await card.locator(".ctx-map > .ctx-tile.k-system").click();
        await page.locator("#modal .ctx-view").waitFor();
        assert.deepEqual(asked, ["system"], "Pi's own parts still open");

        if (process.env.ARTIFACT_DIR) {
          await page.keyboard.press("Escape");
          await page.locator("#modal").waitFor({ state: "hidden" });
          await card.locator(".ctx-look-b[data-k='grid']").click();
          await page.mouse.move(0, 0);
          await page.setViewportSize({ width, height: 1600 });
          await card.scrollIntoViewIfNeeded();
          await page.waitForTimeout(600);
          await card.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `context-upstream-${engine}-${lang}-${width}.png`) });
        }
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), "the page scrolls sideways");
        assert.deepEqual(errors, []);
      });
    }
  }
}
