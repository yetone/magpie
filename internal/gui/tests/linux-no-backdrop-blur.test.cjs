// Run with Node's test runner and Playwright on the module path; see README.md.
// The Linux app's WebKitGTK draws without accelerated compositing, where a
// backdrop blur is repainted by the CPU on every frame (a full-window modal
// cost 25ms a frame against 16ms with none). On Linux the app's modals,
// pickers and sticky Settings head draw without the blur; elsewhere they keep it.
// Without it the text scrolling under a held head showed through its 92%
// ground between the tabs, so on Linux those grounds are solid. A menu's too
// (.pop, a tip, the scroll capsule), and the bar over a rule's sub-rules: the
// page's text showed through their 92 to 96%.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const sheets = ["app.css", "plugins.css", "plugins/library/shared.css", "plugins/library/library.css"].map((f) => path.resolve(__dirname, "../assets", f));
const probe = `<div class="modal" id=m></div><div class="pop" id=p></div>
<div class="view"><div class="pop" id=vp></div><div class="lib-subbar" id=sb></div></div>
<div id="view-settings"><div class="set-head" id=h>x</div></div>
<div class="view-ends" id=ve></div><div class="set-hint" id=sh></div>
<div id="addSheet"><div class="row-head" id=ah>x</div></div>
<div id="view-agents"><div class="ag-head">x</div></div><div class="lib-head">x</div>
<div id="view-plugins" class="pm-hold"><div class="pm-bar">x</div></div>`;
// what is held at the top while the page scrolls under it, by its ::before
const held = ["#view-settings .set-head", "#addSheet .row-head", "#view-agents .ag-head", ".lib-head", "#view-plugins .pm-bar"];
const menus = ["#p", "#vp", "#sh", "#ve"];
// a background image, as appearance.go draws it: the pages' cards let it through
const WALL = require("./fixtures/look-wallpaper.json");
const styled = async (page, cls) => {
  await page.setContent(`<body class="${cls}">${probe}</body>`);
  for (const f of sheets) await page.addStyleTag({ content: await fs.readFile(f, "utf8") });
};

for (const [name, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  test(`${name}: backdrop blur is off on Linux only`, async () => {
    const b = await engine.launch();
    try {
      const out = {};
      for (const cls of ["linux", ""]) {
        const page = await b.newPage();
        await styled(page, cls);
        out[cls || "other"] = await page.evaluate(() => {
          const bf = (el, pseudo) => { const s = getComputedStyle(el, pseudo); return s.backdropFilter || s.webkitBackdropFilter || "none"; };
          return [bf(m), bf(p), bf(h, "::before"), bf(ve), bf(sh), bf(ah, "::before")];
        });
        await page.close();
      }
      assert.deepEqual(out.linux, ["none", "none", "none", "none", "none", "none"]);
      for (const v of out.other) assert.notEqual(v, "none");
    } finally { await b.close(); }
  });
  test(`${name}: a head held at the top is solid on Linux only`, async () => {
    const b = await engine.launch();
    try {
      for (const cls of ["linux", "window linux", ""]) for (const colorScheme of ["light", "dark"]) {
        const page = await b.newPage({ colorScheme });
        await styled(page, cls);
        const grounds = await page.evaluate((held) => held.map((q) => getComputedStyle(document.querySelector(q), "::before").backgroundColor), held);
        for (const [i, v] of grounds.entries()) {
          const solid = /^rgb\(/.test(v), clear = /(\/|,) 0?\.92\)$/.test(v);
          assert(cls ? solid : clear, `${cls || "elsewhere"}, ${colorScheme}: ${held[i]} is ${v}`);
        }
        await page.close();
      }
    } finally { await b.close(); }
  });
  test(`${name}: a menu, and the bar over sub-rules, is solid on Linux only`, async () => {
    const b = await engine.launch();
    try {
      for (const cls of ["linux", "window linux", "panel linux", ""]) for (const colorScheme of ["light", "dark"]) {
        const page = await b.newPage({ colorScheme });
        await styled(page, cls);
        const look = (of) => page.evaluate((of) => of.map((q) => getComputedStyle(document.querySelector(q)).backgroundColor), of);
        for (const wall of ["", ", over a wallpaper"]) {
          if (wall) await page.addStyleTag({ content: WALL[32] });
          // a wallpaper makes the menus glass (chen on Discord), only where it blurs
          for (const [i, v] of (await look([...menus, "#sb"])).entries()) assert.match(v, cls ? /^rgb\(/ : wall && i < menus.length ? /\/ 0?\.64\)$/ : /(\/|,) 0?\.9[246]\)$/, `${cls || "elsewhere"}, ${colorScheme}${wall}: ${[...menus, "#sb"][i]}`);
        }
        // Omarchy's menus are its theme's background (internal/omarchy)
        await page.evaluate(() => { document.documentElement.className = "omarchy"; document.documentElement.style.setProperty("--pop-bg", "rgb(1, 2, 3)"); });
        assert.deepEqual(await look(menus), menus.map(() => "rgb(1, 2, 3)"), `Omarchy, ${cls || "elsewhere"}, ${colorScheme}`);
        await page.close();
      }
    } finally { await b.close(); }
  });
}
