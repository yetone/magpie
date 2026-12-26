// Run with Node's test runner and Playwright on the module path; see README.md.
// magpie web on an iPhone: every page sat to the right, 16px on its left and
// 6px on its right (rigentei on X, Routing and Library). A page's bar comes
// out of its right padding, by the width layout.js measures (--bar), and iOS
// gives the two boxes different bars: a page's is drawn over it and takes no
// room, while a box with `visibility: hidden`, as the measured one was, is
// given the styled bar's 10px (WebKit, RenderLayerScrollableArea:
// showsOverflowControls, canUseCompositedScrolling). Playwright's WebKit is
// the Mac's, so that rule is played here; the same pages are also held with
// the bar a browser draws itself. Each page on phones upright and turned, in
// Chromium and WebKit; the API is faked. MAGPIE_ASSETS selects older assets
// to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const SIZES = [[390, 844], [844, 390], [320, 700], [430, 932]];

function serve(ios) {
  const settings = { lang: "zh", theme: "light" };
  return async (route) => {
    const { pathname } = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"zh",theme:"light",web:true};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (pathname === "/api/groups") return json({ groups: [], models: [], pools: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    let body = await fs.readFile(file).catch(() => null);
    if (body && ios && pathname === "/app.css") body += "\nbody .view::-webkit-scrollbar { display: none; width: 0; height: 0; }";
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

// iOS's half that CSS can't say: a hidden box's bar takes its styled 10px
const hiddenBar = () => {
  const own = Object.getOwnPropertyDescriptor(Element.prototype, "clientWidth").get;
  Object.defineProperty(Element.prototype, "clientWidth", { configurable: true, get() {
    const w = own.call(this);
    return this.classList.contains("view") && getComputedStyle(this).visibility === "hidden" ? w - 10 : w;
  } });
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) for (const ios of [true, false]) {
  test(`${engine}: a page's sides are even on a phone, ${ios ? "its bar over it, as on iOS" : "its bar beside it"}`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium", ignoreDefaultArgs: ["--hide-scrollbars"] }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(20000);
    page.setDefaultNavigationTimeout(60000);
    if (ios) await page.addInitScript(hiddenBar);
    await page.route("**/*", serve(ios));
    await page.goto("http://magpie.test/?view=agents");
    const ids = await page.evaluate(() => [...document.querySelectorAll(".view[id^='view-']")].map((v) => v.id.slice(5)));
    const wrong = [], tried = [];
    for (const id of ids) {
      await page.setViewportSize({ width: SIZES[0][0], height: SIZES[0][1] });
      await page.goto(`http://magpie.test/?view=${id}`);
      if (!await page.evaluate((id) => !!document.getElementById("view-" + id)?.offsetParent, id)) continue; // a page this fixture doesn't open
      tried.push(id);
      for (const [width, height] of SIZES) {
        await page.setViewportSize({ width, height });
        // where a block that fills the page's column sits
        const at = await page.evaluate(async (id) => {
          await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
          const v = document.getElementById("view-" + id), b = document.createElement("div");
          b.style.cssText = "flex:none;align-self:stretch;height:1px";
          v.append(b);
          const r = b.getBoundingClientRect(), box = v.getBoundingClientRect();
          b.remove();
          return { left: r.left - box.left, right: box.right - r.right, bar: v.offsetWidth - v.clientWidth, said: getComputedStyle(document.documentElement).getPropertyValue("--bar"), wide: innerWidth };
        }, id);
        assert.equal(at.wide, width);
        assert.equal(at.bar, ios ? 0 : 10, `${id}: the bar this case is about`);
        if (Math.abs(at.left - at.right) > .5) wrong.push(`${id} at ${width}: ${at.left}px on the left, ${at.right}px on the right`);
        if (parseFloat(at.said) !== at.bar) wrong.push(`${id} at ${width}: --bar is ${at.said}, the page's bar takes ${at.bar}px`);
      }
    }
    assert(tried.length >= 8, `pages tried: ${tried}`);
    assert.deepEqual(wrong, []);
  });
}
