// Run with Node's test runner and Playwright on the module path; see README.md.
// An agent on the Routing stage takes a colour of the reader's own (cxzlw on
// Discord: the colour magpie gave DeepSeek Harness looked wrong to him, and
// with several agents sending at once the dots stay). Right-click its node,
// Custom color, and Settings' colour picker gives it one: its node, its wire
// and its rows in the list take it at once, it is kept after a reload, an
// agent magpie colours itself is never given the same one, and Automatic
// color gives it magpie's back. English, Chinese (simplified and
// traditional), Japanese, German and Korean, at 1100px and 420px, in the
// light and the dark; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const words = {
  en: ["Custom color", "Automatic color"],
  zh: ["自定义颜色", "自动颜色"],
  "zh-TW": ["自訂顏色", "自動顏色"],
  ja: ["カスタムカラー", "自動の色"],
  de: ["Eigene Farbe", "Automatische Farbe"],
  ko: ["사용자 지정 색상", "자동 색상"],
};

const AGENTS = [["qwenpaw", "QwenPaw"], ["zcode", "ZCode"], ["gemini", "Gemini CLI"], ["deveco", "DevEco"]];
const ago = (s) => new Date(Date.now() - s * 1e3).toISOString();
const route = (id, agent) => {
  const seat = { id: `p${id}#k`, provider: `p${id}`, name: `Provider ${id}`, who: `key-${id}`, kind: "key", model: "glm-5.1" };
  return { id, seq: id, time: ago(5 - id), agent, model: "glm-5.1", provider: seat.provider, done: false, order: [seat],
    tries: [{ id: seat.id, model: seat.model, start: ago(4), done: false }] };
};

function serve(lang, theme, live) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: AGENTS.map(([id, name]) => ({ id, name, path: "", fields: [] })), profiles: [], settings: { lang, theme } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        if (live.queued.length) return json(live.queued.shift());
        live.pending.push(request);
        return;
      }
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 4, rerouted: 0, errors: 0 }, routes: AGENTS.map(([id], i) => route(i + 1, id)) });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const [width, theme] of [[1100, "light"], [420, "dark"]]) {
      test(`${engine} ${lang} ${width}px ${theme}: an agent takes a colour of the reader's own from its node's menu`, async (t) => {
        const [custom, auto] = words[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce", colorScheme: theme });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (error) => errors.push(error.message));
        const live = { pending: [], queued: [], seq: 1 };
        await page.route("**/*", serve(lang, theme, live));
        // each agent's colour, by its id: its node's, its wire's, and its rows' swatches
        const colours = () => page.evaluate(() => Object.fromEntries([...document.querySelectorAll(".rt-src[data-agent]")]
          .map((n) => [n.dataset.agent, n.style.getPropertyValue("--agent").trim()])));
        const menu = page.locator(".pop.row-menu");
        const node = page.locator('.rt-src[data-agent="qwenpaw"]');
        await page.goto("http://magpie.test/?view=routing");
        await page.waitForFunction(() => document.querySelectorAll(".rt-src").length === 4);
        await page.waitForFunction(() => document.querySelectorAll(".rt-req").length >= 4);
        const before = await colours();
        assert.equal(new Set(Object.values(before)).size, 4, "agents' colours: " + JSON.stringify(before));

        // QwenPaw is given ZCode's colour: ZCode, coloured by magpie, moves off it
        await node.click({ button: "right" });
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".rm-name").allTextContents(), [custom], "nothing to set back yet");
        await menu.getByRole("menuitem", { name: custom }).click();
        const pop = page.locator(".pop.color-pop");
        await pop.waitFor();
        const mine = before.zcode;
        await pop.locator(".cp-hex input").fill(mine);
        await pop.locator(".cp-hex input").press("Enter");
        await pop.waitFor({ state: "detached" });
        await page.waitForFunction((c) => document.querySelector('.rt-src[data-agent="qwenpaw"]').style.getPropertyValue("--agent").trim() === c, mine);
        let now = await colours();
        assert.notEqual(now.zcode, mine, "ZCode kept the colour QwenPaw was given");
        assert.equal(new Set(Object.values(now)).size, 4, "agents' colours: " + JSON.stringify(now));
        assert.equal(now.gemini, before.gemini);
        assert.equal(now.deveco, before.deveco);
        // its wire and its row in the list take it too
        await page.waitForFunction((c) => [...document.querySelectorAll("svg path")].some((p) => p.style.getPropertyValue("--agent").trim() === c), mine);
        await page.waitForFunction((c) => [...document.querySelectorAll(".rt-req .ag")].some((s) => s.style.getPropertyValue("--agent").trim() === c), mine);
        assert.equal(await page.evaluate(() => JSON.parse(localStorage.getItem("magpie.routingAgentHues")).qwenpaw), mine);

        // kept after a reload, and the next request draws in it too (the
        // page before the reload left its trace wait unanswered)
        live.pending.length = 0;
        await page.reload();
        await page.waitForFunction(() => document.querySelectorAll(".rt-src").length === 4);
        now = await colours();
        assert.equal(now.qwenpaw, mine);
        assert.notEqual(now.zcode, mine);
        send(live, AGENTS.map(([id], i) => route(i + 1, id)).concat(route(5, "qwenpaw")));
        await page.waitForFunction(() => [...document.querySelectorAll(".rt-accts .who")].some((w) => w.textContent === "key-5"));
        assert.equal((await colours()).qwenpaw, mine);

        // Automatic color: magpie's own again, and nothing kept
        await node.click({ button: "right" });
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".rm-name").allTextContents(), [custom, auto]);
        await menu.getByRole("menuitem", { name: auto }).click();
        await page.waitForFunction((c) => document.querySelector('.rt-src[data-agent="qwenpaw"]').style.getPropertyValue("--agent").trim() !== c, mine);
        now = await colours();
        assert.equal(new Set(Object.values(now)).size, 4, "agents' colours: " + JSON.stringify(now));
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.routingAgentHues")), null);
        await page.waitForFunction((c) => [...document.querySelectorAll(".rt-req .ag")].some((s) => s.style.getPropertyValue("--agent").trim() === c), now.qwenpaw);
        assert.deepEqual(errors, []);
      });
    }
  }
}

function send(live, routes) {
  const d = { mine: true, now: new Date().toISOString(), seq: ++live.seq, totals: { requests: live.seq }, routes };
  const r = live.pending.shift();
  if (r) r.fulfill({ json: d }); else live.queued.push(d);
}
