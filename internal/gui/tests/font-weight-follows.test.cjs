// A chosen interface face's weight reaches every word the same way
// (Yi_timeL on X: with PingFang SC Bold the sidebar's pages were Bold
// while Settings' labels stayed Medium, and with ExtraLight the other way
// round). Every authored weight moves by the chosen face's distance from
// Regular, the code font's own for text drawn in the code font. Real
// assets, faked API, Chromium and WebKit, every language, wide (sidebar)
// and narrow (tabs). MAGPIE_FONT_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const assets = process.env.MAGPIE_FONT_ASSETS || path.resolve(__dirname, "../assets");
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const UI = "UI Test Sans", CODE = "Code Test Mono";
const face = (family, weight) => ({ family, name: "W" + weight, weight, style: "normal", stretch: 100 });
// the report's Bold, and its ExtraLight, with the code font the other way
const CHOICES = [{ uiFont: face(UI, 700), codeFont: face(CODE, 200) }, { uiFont: face(UI, 200), codeFont: face(CODE, 700) }];

async function open(browser, lang, width) {
  const context = await browser.newContext({ locale: lang, viewport: { width, height: 820 }, reducedMotion: "reduce" });
  const cur = { lang, theme: "light", textSize: 100, currency: "usd", tray: "panel", version: "0.1.0", visionModels: [], imageGenModels: [] };
  const fonts = [UI, CODE].map(name => ({ name, styles: [200, 400, 700].map(w => face(name, w)) }));
  const page = await context.newPage();
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", e => errors.push(e.message));
  await page.route("**/*", async route => {
    const url = new URL(route.request().url());
    const json = data => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs=${JSON.stringify(cur)};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/fonts") return json(fonts);
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: cur });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { return await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { return route.fulfill({ status: 404, body: "not found" }); }
  });
  await page.goto("http://magpie.test/?view=settings&tab=general");
  await page.locator("#uiFontRow .font-family").waitFor({ state: "attached" });
  await page.locator("#themeSegs .opt").first().waitFor({ state: "attached" });
  // and shown: Settings stays unseen until its first draw is in (setShow)
  await page.waitForFunction(() => !document.querySelector("#view-settings.set-wait"));
  return { context, page, errors };
}

// Every visible word's weight with no font chosen, then with the choice, read
// in one task so no poll repaints between them.
function weights(page, choice) {
  return page.evaluate(([choice, CODE]) => {
    const words = [];
    const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    for (let n; (n = walk.nextNode());) {
      const e = n.parentElement;
      if (n.textContent.trim() && e && !words.includes(e)) words.push(e);
    }
    const read = () => words.map(e => {
      const s = getComputedStyle(e);
      const shown = !!e.getClientRects().length && s.visibility !== "hidden" && !e.closest("[hidden], [aria-hidden=true]");
      return { shown, weight: Number(s.fontWeight), code: s.fontFamily.replace(/"/g, "").startsWith(CODE) };
    });
    window.desktopFonts.apply({});
    const before = read();
    window.desktopFonts.apply(choice);
    const after = read();
    window.desktopFonts.apply({});
    const name = e => e.tagName.toLowerCase() + [...e.classList].map(c => "." + c).join("") + (e.closest("#side") ? " (sidebar)" : "") + " “" + e.textContent.trim().slice(0, 24) + "”";
    return words.map((e, i) => ({ name: name(e), side: !!e.closest("#side"), label: e.matches(".row .name"), ...after[i], was: before[i].weight, shownBefore: before[i].shown }))
      .filter(w => w.shown && w.shownBefore);
  }, [choice, CODE]);
}

const clamp = w => Math.min(1000, Math.max(1, w));

for (const [engineName, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  test(`${engineName}: a chosen face's weight moves every word's weight alike`, async () => {
    const browser = await engine.launch();
    try {
      for (const lang of LANGS) for (const width of [1200, 420]) {
        const { context, page, errors } = await open(browser, lang, width);
        try {
          for (const choice of CHOICES) {
            const ui = choice.uiFont.weight - 400, code = choice.codeFont.weight - 400;
            const words = await weights(page, choice);
            const where = `${lang} ${width}px, interface ${choice.uiFont.weight}, code ${choice.codeFont.weight}`;
            assert.ok(words.length > 40, `${where}: Settings must show its words (${words.length})`);
            if (width >= 1024) {
              // the report's own pair: a sidebar page beside a Settings label
              const item = words.find(w => w.side && !w.label && w.was === 400), label = words.find(w => w.label);
              assert.ok(item && label, `${where}: the sidebar and a Settings label must both show`);
              assert.equal(label.weight - item.weight, label.was - item.was,
                `${where}: a Settings label (${label.was} → ${label.weight}) must stay as far from a sidebar page (${item.was} → ${item.weight}) as with no font chosen`);
            }
            const wrong = words.filter(w => w.weight !== clamp(w.was + (w.code ? code : ui)))
              .map(w => `${w.name}: ${w.was} → ${w.weight}, want ${clamp(w.was + (w.code ? code : ui))}${w.code ? " (code)" : ""}`);
            assert.deepEqual([...new Set(wrong)], [], `${where}: every word's weight moves with the chosen face`);
          }
          assert.deepEqual(errors, []);
        } finally { await context.close(); }
      }
    } finally { await browser.close(); }
  });
}

// What no page above shows is held by its stylesheet: a weight is written
// relative to the chosen face, and a family names the chosen font first.
test("every stylesheet's weights and families follow the chosen fonts", async () => {
  const files = [];
  const walk = async dir => {
    for (const d of await fs.readdir(dir, { withFileTypes: true })) {
      const p = path.join(dir, d.name);
      // vendor/ is a library's files as published (Temml's math fonts draw
      // a README's math, not the chosen face's words), kept unchanged
      if (d.isDirectory()) { if (p !== path.join(assets, "vendor")) await walk(p); } else if (d.name.endsWith(".css")) files.push(p);
    }
  };
  await walk(assets);
  assert.ok(files.length >= 5, "the stylesheets must be found");
  const bad = [];
  for (const file of files) {
    const css = (await fs.readFile(file, "utf8")).replace(/\/\*[\s\S]*?\*\//g, m => m.replace(/[^\n]/g, " "));
    css.split("\n").forEach((line, i) => {
      const at = `${path.relative(assets, file)}:${i + 1}`;
      for (const m of line.matchAll(/font-weight:\s*([^;}]+)/g)) {
        const v = m[1].trim();
        if (!/^(inherit|var\(--(ui|code)-weight, inherit\)|calc\(\d+ \+ var\(--(ui|code)-shift, 0\)\))$/.test(v)) bad.push(`${at}: font-weight: ${v}`);
      }
      for (const m of line.matchAll(/(?<![-\w])font:\s*([^;}]+)/g)) {
        const v = m[1].trim();
        if (v === "inherit" || /^calc\(.*\) "Segoe Fluent Icons"/.test(v)) continue;
        if (!/^var\(--(ui|code)-style, normal\) (var\(--(ui|code)-weight, 400\)|calc\(\d+ \+ var\(--(ui|code)-shift, 0\)\)) .*var\(--(ui|code)-font, var\(--(font|code)\)\)$/.test(v)) bad.push(`${at}: font: ${v}`);
      }
      for (const m of line.matchAll(/font-family:\s*([^;}]+)/g)) {
        const v = m[1].trim();
        if (!/^(inherit|var\(--ui-font, var\(--font\)\)|var\(--code-font, var\(--code\)\))$/.test(v)) bad.push(`${at}: font-family: ${v}`);
      }
    });
  }
  assert.deepEqual(bad, [], "a weight is calc(N + var(--ui-shift, 0)) or --code-shift, a family var(--ui-font, …) or var(--code-font, …)");
});
