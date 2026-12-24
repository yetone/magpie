// Run with Node's test runner and Playwright on the module path; see README.md.
// Library's sidebar list draws its One agent tabs with the agent's own
// logo, the one its row on Agents has (icon()), not a glyph: Claude
// plugins with Claude Code's colour mark, Pi packages with Pi's. Each sits
// in the glyphs' 14px column, level with its name, in one ink: it rests
// in --muted and takes the torch (navlamp.js) as a glyph does. Each is
// drawn in parts so it can act out its picture on hover (navmotion.css),
// and at rest it is its file's picture, held here pixel by pixel. Both
// engines, light and dark, English and Chinese. No backend: the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/aimer";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const lib = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("pi", "Pi"), agent("omp", "omp")],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
};

// read: what the library's answer waits for
function serve(lang, theme, read) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:${JSON.stringify(theme)},web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { url: "http://127.0.0.1:3425", running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/library") { await read; return json(lib); }
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.3.0", plugins: [], movable: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// a colour as sRGB, read through a canvas so oklab and color-mix compare
const rgbOf = (page, sel, prop) => page.$eval(sel, (e, prop) => {
  const c = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
  const rgb = (v) => { c.clearRect(0, 0, 1, 1); c.fillStyle = "#010203"; c.fillStyle = v; c.fillRect(0, 0, 1, 1); return [...c.getImageData(0, 0, 1, 1).data.slice(0, 3)]; };
  return { v: rgb(getComputedStyle(e)[prop]), muted: rgb(getComputedStyle(document.documentElement).getPropertyValue("--muted").trim()) };
}, prop);
// a logo's ink: a mask's background, or the fill of its parts that show
const inkOf = async (page, sel) => {
  const svg = await page.$(`${sel} svg.logo`);
  return svg ? rgbOf(page, `${sel} svg.logo > path:not([opacity="0"])`, "fill") : rgbOf(page, `${sel} .mask`, "backgroundColor");
};
const far = (a, b) => Math.hypot(a[0] - b[0], a[1] - b[1], a[2] - b[2]);
// read until ok() holds, or give the last read back after 10s: a transition
// under load can outlast any fixed wait, so the test waits on the state
const settle = async (read, ok) => {
  const end = Date.now() + 10000;
  for (;;) { const v = await read(); if (ok(v) || Date.now() > end) return v; await new Promise((r) => setTimeout(r, 50)); }
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Library's One agent rows show Claude Code's and Pi's own logos`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) for (const theme of ["light", "dark"]) await t.test(`${lang} ${theme}`, async () => {
      const context = await browser.newContext({ viewport: { width: 1100, height: 900 }, colorScheme: theme });
      t.after(() => context.close());
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const read = Promise.withResolvers();
      await page.route("**/*", serve(lang, theme, read.promise));
      await page.goto("http://magpie.test/");
      await page.waitForSelector("#nav button.on");
      await page.locator('#nav button[data-view="library"]').click();
      await page.waitForFunction(() => window.NAV_SUB_IC && document.querySelectorAll('.nav-sub[data-view="library"]:not(.leaving) .nav-s').length >= 10);
      // Pi's tab comes with the library, which answers after the first list
      // here, as on a loaded machine: the rows are read once it is listed
      read.resolve();
      await page.waitForFunction(() => {
        const tabs = [...document.querySelectorAll("#view-library .lib-tabs > button")];
        return tabs.some((b) => b.dataset.seg === "pi") && document.querySelectorAll('.nav-sub[data-view="library"]:not(.leaving) .nav-s').length === tabs.length;
      });
      await page.waitForFunction(() => [...document.querySelectorAll(".nav-sub, .nav-sub *")].every((e) => e.getAnimations().every((a) => a.playState !== "running")));

      const rows = await page.evaluate(() => {
        const name = (seg) => document.querySelector(`.lib-tabs [data-seg="${seg}"]`)?.textContent.trim().split(" · ")[0];
        return { plugins: name("plugins"), pi: name("pi"), rows: [...document.querySelectorAll('.nav-sub[data-view="library"]:not(.leaving) .nav-s')].map((s) => {
          const ic = s.querySelector(":scope > svg, :scope > .nav-s-ic > .ic"), b = ic?.getBoundingClientRect(), nb = s.querySelector(":scope > span").getBoundingClientRect();
          return { text: s.querySelector(":scope > span").textContent, spans: s.querySelectorAll(":scope > span").length, logo: ic?.dataset.icon || "", glyph: ic?.tagName === "svg",
            img: !!ic?.querySelector("img"), mask: !!ic?.querySelector(":scope > :is(.mask, svg.logo)"), left: b?.left, w: b?.width, h: b?.height, mid: b && b.top + b.height / 2, nmid: nb.top + nb.height / 2,
            mw: ic?.querySelector(":scope > :is(.mask, svg.logo)")?.getBoundingClientRect().width, mh: ic?.querySelector(":scope > :is(.mask, svg.logo)")?.getBoundingClientRect().height };
        }) };
      });
      const claude = rows.rows.find((r) => r.text === rows.plugins), pi = rows.rows.find((r) => r.text === rows.pi);
      assert.ok(claude && pi, `both rows are listed: ${JSON.stringify(rows)}`);
      assert.equal(claude.logo, "claudecode-color", "Claude plugins shows Claude Code's logo");
      assert.ok(claude.mask && !claude.img && !claude.glyph, "Claude Code's logo is drawn in one ink, not its colour picture");
      assert.equal(pi.logo, "pi", "Pi packages shows Pi's logo");
      assert.ok(pi.mask && !pi.img && !pi.glyph, "Pi's logo is drawn in one ink");
      const glyphs = rows.rows.filter((r) => r.glyph);
      assert.ok(glyphs.length >= 8, "the other rows keep their glyphs");
      for (const r of [claude, pi]) {
        assert.equal(Math.round(r.w), 14, `${r.text}'s logo is 14px wide`);
        assert.equal(Math.round(r.h), 14, `${r.text}'s logo is 14px high`);
        assert.ok(Math.abs(r.left - glyphs[0].left) < 0.5, `${r.text}'s logo stands in the glyphs' column`);
        assert.ok(Math.abs(r.mid - r.nmid) <= 1.5, `${r.text}'s logo is level with its name`);
        assert.equal(r.spans, 1, `${r.text}'s row has its name as its one span, which the torch lights`);
        // drawn as high as a glyph's strokes reach (2.5 to 13.5 of 16), not across the whole box
        assert.ok(r.mw <= 11.5 && r.mh <= 11.5 && r.mw >= 10.5, `${r.text}'s logo is the glyphs' size: ${r.mw}x${r.mh}`);
      }
      // both rest in --muted, the glyphs' ink, with no colour of their own
      for (const logo of ["claudecode-color", "pi"]) {
        const c = await inkOf(page, `.nav-sub[data-view="library"] .nav-s .ic[data-icon="${logo}"]`);
        assert.ok(far(c.v, c.muted) < 6, `${logo} rests in --muted: ${JSON.stringify(c)}`);
      }

      // Pi's logo rests in --muted, as a glyph does, and takes the torch
      const piRow = `.nav-sub[data-view="library"] .nav-s:has(> .nav-s-ic > .ic[data-icon="pi"])`, piIc = `${piRow} > .nav-s-ic`;
      const rest = await inkOf(page, piIc);
      assert.ok(far(rest.v, rest.muted) < 6, `Pi's logo rests in --muted: ${JSON.stringify(rest)}`);
      await page.mouse.move(40, 300);
      await page.waitForFunction(() => document.documentElement.classList.contains("navlamp"));
      const at = await page.$eval(piIc, (e) => { const b = e.getBoundingClientRect(); return { x: b.left + b.width / 2, y: b.top + b.height / 2 }; });
      await page.mouse.move(at.x, at.y);
      await page.waitForFunction((s) => { const e = document.querySelector(s); return e.classList.contains("lit") && +e.style.getPropertyValue("--si") > 0.99; }, piIc);
      const on = await settle(() => inkOf(page, piIc), (c) => far(c.v, c.muted) > 30);
      assert.ok(far(on.v, on.muted) > 30, `Pi's logo is lit under the pointer: ${JSON.stringify(on)}`);

      // chosen, Claude's row's logo is whole, in the row's ink
      await page.locator(`.nav-sub[data-view="library"] .nav-s:has(> .nav-s-ic > .ic[data-icon="claudecode-color"])`).click();
      await page.waitForSelector(`.nav-sub[data-view="library"] .nav-s.cur > .nav-s-ic > .ic[data-icon="claudecode-color"] > :is(.mask, svg.logo)`);
      const cur = await settle(() => page.$eval(`.nav-s.cur > .nav-s-ic > .ic > :is(.mask, svg.logo)`, (i) => ({ w: i.getBoundingClientRect().width, o: getComputedStyle(i).opacity })),
        (c) => c.o === "1" && Math.round(c.w) === 11);
      assert.ok(cur.o === "1" && Math.round(cur.w) === 11, `the chosen row's logo is whole: ${JSON.stringify(cur)}`);

      // at rest each logo drawn in parts is its file's shapes: both drawn
      // in black at 96px, and no more than a few edge pixels apart
      const same = await page.evaluate(async () => {
        const pic = (src) => new Promise((ok, no) => { const i = new Image(); i.onload = () => ok(i); i.onerror = no; i.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(src); });
        const alpha = (img) => { const c = document.createElement("canvas"); c.width = c.height = 96; const x = c.getContext("2d"); x.drawImage(img, 0, 0, 96, 96); return x.getImageData(0, 0, 96, 96).data; };
        const out = {};
        for (const s of document.querySelectorAll('.nav-sub[data-view="library"] .nav-s .ic > svg.logo')) {
          const icon = s.parentElement.dataset.icon;
          let file = await (await fetch(`icons/${icon}.svg`)).text();
          // framed as the row frames it (a logo's box may sit off its file's)
          file = file.replace(/fill="[^"]*"/g, 'fill="#000"').replace(/<svg\b([^>]*)>/, (m, a) => (/\sfill=/.test(a) ? m : `<svg fill="#000"${a}>`)).replace(/ (width|height)="1em"/g, "").replace(/viewBox="[^"]*"/, `viewBox="${s.getAttribute("viewBox")}"`);
          const parts = [...s.querySelectorAll("path")].filter((p) => p.getAttribute("opacity") !== "0").map((p) => `<path d="${p.getAttribute("d")}" fill="#000" fill-rule="evenodd"/>`).join("");
          const a = alpha(await pic(file)), b = alpha(await pic(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="${s.getAttribute("viewBox")}">${parts}</svg>`));
          let off = 0, ink = 0;
          for (let i = 3; i < a.length; i += 4) { if (a[i] > 128) ink++; if (Math.abs(a[i] - b[i]) > 64) off++; }
          out[icon] = { off, ink };
        }
        return out;
      });
      for (const logo of ["claudecode-color", "pi", "omp"]) {
        assert.ok(same[logo], `${logo} is drawn in parts: ${JSON.stringify(same)}`);
        assert.ok(same[logo].ink > 1000 && same[logo].off <= 4, `${logo} at rest is its file's shapes: ${JSON.stringify(same[logo])}`);
      }
      assert.deepEqual(errors, []);
    });
  });
}
