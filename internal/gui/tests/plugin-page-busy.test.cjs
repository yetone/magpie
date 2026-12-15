// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's page at work that the reader left (pluginpages.js renderBusy;
// chen on Discord: a chat left mid-answer was easy to forget). The page
// says it is busy (magpie.busy, or the bare message the chat page sends);
// on any other page the header shows one quiet pill with the page's name
// in the window's language, and a click takes the reader back to it. On
// the page itself, or with nothing at work, there is none. A page at work
// keeps its frame past the 10 minutes a left page has, and is let go once
// it is done. The pill fades in and out, and with reduced motion it still
// fades while its spinner stands still. Every language, the desktop
// window wide and narrow and a phone's browser, Chromium and WebKit; a
// clock stands in for time and the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const bridge = path.resolve(__dirname, "../pagebridge.js");

const CHAT = "c".repeat(32), OTHER = "d".repeat(32);
const entry = (tok, name, more = {}) => ({
  spec: "/x/" + name, name, key: "plugin-" + name, title: name, reads: [],
  url: `/_magpie/plugin/${tok}/index.html`, ...more,
});
const pages = [
  entry(CHAT, "chat", { title: "Chat", titles: { zh: "对话", "zh-TW": "對話", ja: "チャット" } }),
  entry(OTHER, "other", { title: "Other" }),
];
// the chat page says it is busy as page-chat does, with the bare message;
// the other through the bridge
const PAGE = `<!doctype html><meta charset="utf-8"><script src="_magpie/bridge.js"></script>
<script>window.say = (on) => parent.postMessage({ magpie: 1, method: "busy", params: { busy: on } }, "*");</script><p>page</p>`;

const SAYS = {
  en: "Chat is running",
  zh: "对话运行中",
  "zh-TW": "對話執行中",
  ja: "チャット実行中",
  de: "Chat läuft",
};
const LAYOUTS = {
  wide: { width: 1100, height: 700, web: false },
  narrow: { width: 420, height: 700, web: false },
  phone: { width: 390, height: 760, web: true },
};

function server(lang, web) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugin-pages") return json(pages);
    if (url.pathname === "/api/plugin-panels") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const m = url.pathname.match(/^\/_magpie\/plugin\/([0-9a-f]{32})\/(.+)$/);
    if (m) {
      const headers = { "X-Content-Type-Options": "nosniff", "Cache-Control": "no-cache" };
      if (m[2] === "_magpie/bridge.js") return route.fulfill({ headers: { ...headers, "Content-Type": "text/javascript" }, body: await fs.readFile(bridge) });
      if (m[2] === "index.html") return route.fulfill({ headers: { ...headers, "Content-Type": "text/html" }, body: PAGE });
      return route.fulfill({ status: 404, body: "" });
    }
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const MIN = 60e3;
const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(SAYS);
const layouts = process.env.LAYOUTS ? process.env.LAYOUTS.split(",") : Object.keys(LAYOUTS);

for (const engine of engines) {
  for (const lang of langs) {
    for (const layout of layouts) {
      const L = LAYOUTS[layout];
      test(`${engine} ${lang} ${layout}: a page at work the reader left shows in the header, and takes them back`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const context = await browser.newContext({ viewport: { width: L.width, height: L.height }, reducedMotion: lang === "de" ? "reduce" : "no-preference" });
        const page = await context.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.clock.install({ time: Date.now() });
        await page.route("**/*", server(lang, L.web));
        await page.goto("http://magpie.test/");
        await page.locator("#nav button[data-plugin-page]").nth(1).waitFor({ state: "attached" });

        const pill = page.locator(".top .page-busy");
        const shown = async () => (await pill.count()) > 0 && pill.isVisible();
        async function opened(key, tok) {
          await page.evaluate((k) => show("plugin-" + k), key);
          let f;
          for (let i = 0; i < 100 && !(f = page.frames().find((x) => x.url().includes(tok))); i++) await page.waitForTimeout(50);
          await f.waitForFunction(() => window.magpie?.theme);
          return f;
        }
        const pass = async (ms) => { await page.clock.runFor(ms); await page.waitForTimeout(100); };
        const frames = (key) => page.locator(`#view-plugin-${key} iframe.plugin-frame`).count();

        // nothing at work: no pill, on any page
        const chat = await opened("chat", CHAT);
        await page.evaluate(() => show("agents"));
        await pass(500);
        assert.equal(await shown(), false, "nothing at work: no pill");

        // at work, on its own page: no pill there
        await page.evaluate(() => show("plugin-chat"));
        await chat.evaluate(() => say(true));
        await pass(500);
        assert.equal(await shown(), false, "on the page at work: no pill");

        // another page: the pill, with the page's name in the reader's language
        await page.evaluate(() => show("agents"));
        await pill.waitFor({ state: "visible" });
        await page.waitForFunction(() => getComputedStyle(document.querySelector(".page-busy")).opacity === "1");
        const tight = await page.evaluate(() => document.querySelector(".top").classList.contains("tight"));
        if (!tight) assert.equal((await pill.innerText()).trim(), SAYS[lang], "says the page and that it runs");
        assert.equal(await pill.getAttribute("aria-label"), SAYS[lang], "named for a screen reader");
        // in the header, whole, beside the icons and over nothing
        const box = await page.evaluate(() => {
          const r = document.querySelector(".page-busy").getBoundingClientRect();
          const top = document.querySelector(".top").getBoundingClientRect();
          const span = document.querySelector(".page-busy span");
          const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
          return {
            inside: r.left >= top.left && r.right <= top.right + 0.5 && r.top >= top.top && r.bottom <= top.bottom + 0.5,
            whole: span.offsetParent === null || span.scrollWidth <= span.clientWidth + 1,
            hit: !!hit?.closest(".page-busy"),
            scroll: document.documentElement.scrollWidth <= innerWidth,
          };
        });
        assert.deepEqual(box, { inside: true, whole: true, hit: true, scroll: true }, "in the header, whole, on top");
        // its spinner turns, unless motion is reduced; it fades either way
        const look = await page.evaluate(() => ({
          spin: getComputedStyle(document.querySelector(".page-busy-spin")).animationName,
          fade: getComputedStyle(document.querySelector(".page-busy")).transitionProperty.includes("opacity"),
        }));
        assert.deepEqual(look, { spin: lang === "de" ? "none" : "spin", fade: true }, "spinner and fade");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `page-busy-${engine}-${lang}-${layout}.png`) });

        // still there on a third page, and past the 10 minutes a left page has
        await page.evaluate(() => show("plugins"));
        await pass(11 * MIN);
        assert.equal(await shown(), true, "on every other page");
        assert.equal(await frames("chat"), 1, "a page at work keeps its frame");

        // a click takes the reader back; there, no pill
        await pill.click();
        await page.waitForFunction(() => view === "plugin-chat");
        await pass(300);
        assert.equal(await shown(), false, "back on the page: no pill");

        // done while away: the pill fades and goes
        await page.evaluate(() => show("agents"));
        await pill.waitFor({ state: "visible" });
        await chat.evaluate(() => say(false));
        await pass(300);
        assert.equal(await shown(), false, "done: no pill");
        // and, done, it is let go 10 minutes after
        await pass(10 * MIN + 1000);
        assert.equal(await frames("chat"), 0, "done: let go as any left page");

        // the bridge's magpie.busy says it as well, for any page
        const other = await opened("other", OTHER);
        await other.evaluate(() => magpie.busy(true));
        await page.evaluate(() => show("agents"));
        await pill.waitFor({ state: "visible" });
        assert.equal(await pill.getAttribute("aria-label"), lang === "en" ? "Other is running" : await page.evaluate(() => t("{name} is running", { name: "Other" })));
        await pill.click();
        await page.waitForFunction(() => view === "plugin-other");
        assert.deepEqual(errors, []);
      });
    }
  }
}
