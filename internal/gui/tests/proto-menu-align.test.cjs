// Run with Node's test runner and Playwright on the module path; see README.md.
// Dropdown menus (.pop.proto-menu, .sess-menu, .font-menu) keep symmetric
// vertical padding on single-line and two-line items and clean horizontal
// alignment (Guanran928 on X: plugins.css's unscoped .pm-note / .pm-name /
// .pm-head leaked into every dropdown, giving empty notes 8px of bottom space
// and shifting non-empty notes 2px right). Also checks that #view-plugins and
// .pm-detail keep their own .pm-name / .pm-note styles. English and Chinese,
// Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const fonts = Array.from({ length: 30 }, (_, i) => ({
  name: i === 0 ? "Baskerville" : `Font Family ${i}`,
  styles: [{ family: i === 0 ? "Baskerville" : `Font Family ${i}`, name: "Regular", weight: 400, style: "normal", stretch: 100 }],
}));

function serve(lang) {
  const cur = {
    lang, theme: "light", textSize: 100, currency: "usd", tray: "panel",
    version: "0.1.0", visionModels: [], imageGenModels: [],
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs=${JSON.stringify({ ...cur, web: false })};` });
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
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "not found" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: dropdown menu items have symmetric padding and clean alignment`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 1000, height: 820 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=general");
      await settingsDrawn(page);
      await page.waitForFunction(() => fontList !== null);

      // 1. Single-line searchable menu (Interface font -> .pop.proto-menu.sess-menu.font-menu)
      await page.locator("#uiFontRow .font-family").click();
      await page.locator(".font-menu .pm-item").first().waitFor();
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-proto-menu-align.png`) });
      }
      const fontCheck = await page.evaluate(() => {
        const menu = document.querySelector(".font-menu");
        const menuStyle = getComputedStyle(menu);
        const head = menu.querySelector(".pm-head");
        const input = menu.querySelector(".sc-q");
        const items = [...menu.querySelectorAll(".pm-item")].slice(0, 6).map((it) => {
          const r = it.getBoundingClientRect();
          const nm = it.querySelector(".pm-name");
          const nt = it.querySelector(".pm-note");
          const tk = it.querySelector(".pm-tick");
          const nr = nm.getBoundingClientRect();
          return {
            name: nm.textContent,
            display: getComputedStyle(nm).display,
            noteDisplay: getComputedStyle(nt).display,
            noteHeight: nt.getBoundingClientRect().height,
            topGap: Math.round((nr.top - r.top) * 10) / 10,
            botGap: Math.round((r.bottom - nr.bottom) * 10) / 10,
            tickLeft: Math.round(tk.getBoundingClientRect().left * 10) / 10,
          };
        });
        menu.scrollTop = 180;
        const stickyTop = Math.round((menu.querySelector(".sc-top").getBoundingClientRect().top - menu.getBoundingClientRect().top) * 10) / 10;
        return {
          menuPadTop: menuStyle.paddingTop,
          headTextLeft: Math.round((head.getBoundingClientRect().left + parseFloat(getComputedStyle(head).paddingLeft)) * 10) / 10,
          inputPadLeft: parseFloat(getComputedStyle(input).paddingLeft),
          stickyTop,
          items,
        };
      });
      assert.equal(fontCheck.menuPadTop, "4px", "openProtoMenu sess-menu keeps 4px top padding");
      assert.equal(fontCheck.inputPadLeft, 8, "search input inner padding matches item horizontal padding");
      assert.ok(fontCheck.stickyTop >= 0, `sticky search top clipped above menu: ${fontCheck.stickyTop}`);
      for (const it of fontCheck.items) {
        assert.equal(it.display, "block", `${it.name}: .pm-name must not inherit flex from plugins.css`);
        assert.equal(it.noteDisplay, "none", `${it.name}: empty .pm-note must be hidden`);
        assert.equal(it.noteHeight, 0, `${it.name}: empty .pm-note must take 0 height`);
        assert.ok(Math.abs(it.topGap - it.botGap) <= 1, `${it.name}: asymmetric vertical padding top=${it.topGap} bottom=${it.botGap}`);
        assert.ok(Math.abs(it.tickLeft - fontCheck.headTextLeft) <= 1, `${it.name}: tick left (${it.tickLeft}) misaligned with header (${fontCheck.headTextLeft})`);
      }
      await page.keyboard.press("Escape");

      // 2. Two-line menu with non-empty .pm-note via openProtoMenu
      const twoLine = await page.evaluate(() => {
        const anchor = document.querySelector("#uiFontRow .font-family");
        openProtoMenu(anchor, [
          { v: "a", name: "First option", note: "Explains the first option" },
          { v: "b", name: "Second option", note: "" },
        ], "a", () => {}, "Test menu", "sess-menu", "right");
        const menu = document.querySelector(".proto-menu");
        const [first, second] = [...menu.querySelectorAll(".pm-item")];
        const fr = first.getBoundingClientRect();
        const fnm = first.querySelector(".pm-name").getBoundingClientRect();
        const fnt = first.querySelector(".pm-note");
        const fntr = fnt.getBoundingClientRect();
        const fnts = getComputedStyle(fnt);
        const sr = second.getBoundingClientRect();
        const snm = second.querySelector(".pm-name").getBoundingClientRect();
        const out = {
          notePad: `${fnts.paddingTop} ${fnts.paddingRight} ${fnts.paddingBottom} ${fnts.paddingLeft}`,
          leftDiff: Math.round(Math.abs(fnm.left - fntr.left) * 10) / 10,
          firstTopGap: Math.round((fnm.top - fr.top) * 10) / 10,
          firstBotGap: Math.round((fr.bottom - fntr.bottom) * 10) / 10,
          secondTopGap: Math.round((snm.top - sr.top) * 10) / 10,
          secondBotGap: Math.round((sr.bottom - snm.bottom) * 10) / 10,
          gapBetween: Math.round((sr.top - fr.bottom) * 10) / 10,
        };
        closeProtoMenu();
        return out;
      });
      assert.equal(twoLine.notePad, "0px 0px 0px 0px", "plugins.css .pm-note padding must not leak into proto-menu");
      assert.ok(twoLine.leftDiff <= 0.5, `.pm-name and .pm-note left edges misaligned by ${twoLine.leftDiff}px`);
      assert.ok(Math.abs(twoLine.firstTopGap - twoLine.firstBotGap) <= 1, `two-line padding asymmetric: top=${twoLine.firstTopGap} bot=${twoLine.firstBotGap}`);
      assert.ok(Math.abs(twoLine.secondTopGap - twoLine.secondBotGap) <= 1, `single-line padding asymmetric: top=${twoLine.secondTopGap} bot=${twoLine.secondBotGap}`);
      assert.equal(twoLine.gapBetween, 1, "sess-menu direct items keep 1px gap");

      // 3. Plugins view and detail modal still keep plugins.css .pm-name / .pm-note styles
      const pluginsCss = await page.evaluate(() => {
        const vp = document.getElementById("view-plugins");
        const wasHidden = vp.hidden;
        vp.hidden = false;
        const nm = document.createElement("div");
        nm.className = "pm-name";
        const nt = document.createElement("p");
        nt.className = "pm-note";
        nt.textContent = "Note";
        vp.append(nm, nt);
        const res = {
          nameDisplay: getComputedStyle(nm).display,
          notePad: `${getComputedStyle(nt).paddingTop} ${getComputedStyle(nt).paddingLeft}`,
        };
        nm.remove();
        nt.remove();
        vp.hidden = wasHidden;
        return res;
      });
      assert.equal(pluginsCss.nameDisplay, "flex", "#view-plugins .pm-name keeps flex layout");
      assert.equal(pluginsCss.notePad, "4px 2px", "#view-plugins .pm-note keeps its padding");

      assert.deepEqual(errors, []);
    });
  }
}
