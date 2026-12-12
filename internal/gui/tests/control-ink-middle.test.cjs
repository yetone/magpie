// Run with Node's test runner and Playwright on the module path; see README.md.
// A control's words sit at its middle (CattenLinger on X, KDE: after the
// labels kept their tops, 「有些控件裏仍然向上偏」). His recording of a
// provider's editor: the words of each choice (Billing's Auto/Plan/Pay as
// you go, Proxy's System/Direct/Custom), of Save and Close and of each tick
// sat ~4px over the middle of their box. His system font puts the baseline
// near the middle of the line, and a box centred the line, not the words.
//
// fixtures/line-mid.otf is that font (label-ink.test.cjs says how it was
// made). In Copilot's editor and the top navigation, every choice, text
// button, chip, plan and tick has its words' ink within ALLOWED of the
// middle of its box (a tick: of its box's middle), and the fix changes no
// box's size: each is as tall with the trim taken away, in the test font
// and the system's, there and on every page app-pages.cjs visits. Every
// language, the window and a phone's browser, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const fsp = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { server, visitPages } = require("./app-pages.cjs");

const ALLOWED = 1.2; // CSS px
const assets = path.resolve(process.env.MAGPIE_GUI_ASSETS || path.resolve(__dirname, "../assets"));
const FONT = fs.readFileSync(path.join(__dirname, "fixtures", "line-mid.otf"));
const copilot = {
  id: "copilot", name: "Copilot", icon: "githubcopilot", chat: "", responses: "", anthropic: "", catalog: "", host: "github.com",
  models: [{ id: "gpt-5", name: "GPT-5", on: true }, { id: "claude-sonnet-4.5", name: "Claude Sonnet 4.5", on: false }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "copilot", agentName: "Copilot", user: "LatenLinger", plan: "PRO", logins: [{ user: "LatenLinger", plan: "PRO", active: true, on: true }] },
  proxy: "http://10.0.20.1:7890", takesLimitRestOff: true, takesPassErrors: true,
};
const serve = (lang, web) => async (route) => {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/line-mid.otf") return route.fulfill({ body: FONT, contentType: "font/otf" });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"dark",web:${web}};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "dark" } });
  if (url.pathname === "/api/providers") return json({ providers: [copilot], presets: [], excluded: [], gateway: { running: true, window: true } });
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fsp.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
};
const sizes = [[false, 655, 771], [true, 390, 760]];
const langs = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
// the top navigation's words; a phone's tab bar has its icons over them
const controls = (web) => "#modal :is(.opt, .cxpick, .text, .mchip, .acc .plan)" + (web ? "" : ", #nav button");

// each control's words: the middle of their capitals (the canvas's measure
// in the same font: the line's box starts at the font's ascent over its
// baseline) against the middle of the box, and the box's height; a tick's
// words against its box
function measure(sel) {
  const ctx = document.createElement("canvas").getContext("2d");
  const inkMid = (node) => {
    const el = node.parentElement, cs = getComputedStyle(el);
    ctx.font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
    const range = document.createRange();
    range.selectNodeContents(node);
    const rects = [...range.getClientRects()].filter((x) => x.width > 0);
    if (rects.length !== 1) return null; // one line of words
    // the capitals' middle: what a word with a descender or an accent
    // centres by too
    const m = ctx.measureText("H");
    return rects[0].top + m.fontBoundingBoxAscent - m.actualBoundingBoxAscent / 2;
  };
  const words = (el) => { const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT); const out = []; for (let n; (n = w.nextNode());) if (n.data.trim()) out.push(n); return out; };
  const name = (e) => e.tagName.toLowerCase() + [...e.classList].map((c) => "." + c).join("");
  const out = [];
  for (const c of document.querySelectorAll(sel)) {
    const r = c.getBoundingClientRect();
    if (!r.width || !r.height) continue;
    const w = words(c);
    const mid = w.length === 1 ? inkMid(w[0]) : null;
    out.push({ what: `${name(c)} ${JSON.stringify(c.textContent.trim().slice(0, 24))}`, off: mid == null ? null : mid - (r.top + r.height / 2), h: r.height });
  }
  for (const l of document.querySelectorAll("#modal label.tick")) {
    const box = l.querySelector("input"), w = words(l);
    const r = box.getBoundingClientRect();
    const mid = w.length === 1 ? inkMid(w[0]) : null;
    out.push({ what: `tick ${JSON.stringify(l.textContent.trim().slice(0, 24))}`, off: mid == null ? null : mid - (r.top + r.height / 2), h: l.getBoundingClientRect().height });
  }
  return out;
}

for (const [engine, browserType] of [["chromium", chromium], ["webkit", webkit]]) {
  if (process.env.BROWSER && process.env.BROWSER !== engine) continue;
  test(engine + ": a control's words sit at its middle", async (t) => {
    const browser = await browserType.launch();
    t.after(() => browser.close());
    for (const font of ["line-mid", "system"]) for (const [web, width, height] of sizes) for (const lang of langs) {
      const at = `${font} ${lang} ${web ? "web " : ""}${width}x${height}`;
      const context = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
      const page = await context.newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      if (font === "line-mid") await page.addInitScript(() => document.addEventListener("DOMContentLoaded", () => {
        const s = document.createElement("style");
        s.textContent = '@font-face { font-family: "Line Mid"; src: url(/line-mid.otf); } :root { --font: "Line Mid" !important; }';
        document.head.append(s);
      }));
      await page.route("**/*", serve(lang, web));
      await page.goto("http://magpie.test/?view=providers");
      await page.evaluate(() => document.fonts.load('13px "Line Mid"'));
      await page.locator(".row.provider", { hasText: "Copilot" }).first().click();
      await page.locator("#modal .editor .ebody").waitFor();
      await page.waitForTimeout(700);
      const adv = page.locator("#modal .editor details.advanced");
      if (!(await adv.evaluate((d) => d.open))) { await adv.locator(":scope > summary").click(); await page.waitForTimeout(400); }
      await page.evaluate(() => document.fonts.ready);
      const now = await page.evaluate(measure, controls(web));
      assert.ok(now.filter((c) => c.what.startsWith("button.opt")).length >= 8 && now.some((c) => c.what.startsWith("tick")) && now.some((c) => /^button\.text\.primary/.test(c.what)), `${engine} ${at}: the choices, ticks and Save are measured (${now.length})`);
      if (font === "line-mid") {
        const off = now.filter((c) => c.off != null && Math.abs(c.off) > ALLOWED).map((c) => `${c.what}: ${c.off.toFixed(2)}px`);
        assert.deepEqual(off, [], `${engine} ${at}: words more than ${ALLOWED}px off their box's middle (negative is over it)`);
      }
      // no box changes size: each is as tall with the trim taken away
      await page.addStyleTag({ content: "* { text-box: none !important; --trim: 0px !important; }" });
      const was = await page.evaluate(measure, controls(web));
      assert.equal(was.length, now.length, `${engine} ${at}: the same controls without the trim`);
      const grew = now.map((c, i) => [c, was[i]]).filter(([a, b]) => Math.abs(a.h - b.h) > 0.5).map(([a, b]) => `${a.what}: ${a.h} (${b.h} without the trim)`);
      assert.deepEqual(grew, [], `${engine} ${at}: boxes whose height the trim changed`);
      assert.deepEqual(errors, [], `${engine} ${at}: page errors`);
      await context.close();
    }
  });
}

// every page: each trimmed control as tall and as wide as without the trim
const TRIMMED = ".opt, .seg button, .cxpick, .text, .mchip, .acc .plan, .acc.add, label.tick";
const boxes = (sel) => [...document.querySelectorAll(sel)].map((e) => { const r = e.getBoundingClientRect(); return { e, h: r.height, w: r.width }; }).filter((b) => b.h && b.w).map((b) => ({ what: b.e.tagName.toLowerCase() + [...b.e.classList].map((c) => "." + c).join("") + " " + JSON.stringify(b.e.textContent.trim().slice(0, 24)), h: b.h, w: b.w }));
for (const [engine, browserType] of [["chromium", chromium], ["webkit", webkit]]) {
  if (process.env.BROWSER && process.env.BROWSER !== engine) continue;
  test(engine + ": the trim changes no control's size on any page", async (t) => {
    const browser = await browserType.launch();
    t.after(() => browser.close());
    for (const lang of langs) {
      const context = await browser.newContext({ viewport: { width: 1180, height: 900 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang));
      const bad = [];
      let count = 0;
      await visitPages(page, async (view) => {
        const now = await page.evaluate(boxes, TRIMMED);
        const off = await page.addStyleTag({ content: "* { text-box: none !important; --trim: 0px !important; }" });
        const was = await page.evaluate(boxes, TRIMMED);
        await off.evaluate((s) => s.remove());
        assert.equal(was.length, now.length, `${engine} ${lang} ${view}: the same controls without the trim`);
        count += now.length;
        for (let i = 0; i < now.length; i++) if (Math.abs(now[i].h - was[i].h) > 0.5 || Math.abs(now[i].w - was[i].w) > 0.5) bad.push(`${view} ${now[i].what}: ${now[i].w}x${now[i].h} (${was[i].w}x${was[i].h} without)`);
      });
      assert.ok(count > 100, `${engine} ${lang}: controls measured (${count})`);
      assert.deepEqual(bad, [], `${engine} ${lang}: controls the trim resized`);
      assert.deepEqual(errors, [], `${engine} ${lang}: page errors`);
      await context.close();
    }
  });
}
