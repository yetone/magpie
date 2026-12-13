// Run with Node's test runner and Playwright on the module path; see README.md.
// A group's editor is tall (a model a row), and the reader scrolls down to its
// Save. Saving closes the editor, and the page shrinks by the editor's height:
// with the group's own row not the last of the list, the browser's clamp after
// the shrink left the reader at the foot of the list — rows they never clicked
// — while the row they were editing was above the window. The row saved comes
// back into sight instead, as near to where they were as the shorter content
// allows. In every language, Chromium and WebKit, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
// enough models that the editor is taller than the window it is opened in
const models = Array.from({ length: 18 }, (_, i) => ({
  id: `p/m${i}`, name: `M${i}`, providerName: "P", icon: "generic",
}));
const memberInfo = (ms) => ms.map((m) => ({ id: m.id, ready: true, name: m.name, provider: "p", model: m.id, icon: "generic" }));
const mk = (id, name, ms) => ({
  id, name, routing: "", ready: true, members: ms.map((m) => m.id), memberInfo: memberInfo(ms),
});
// the group last of the list is the one the foot still shows: the row saved is
// the first, as a reader's mid-list group is not the one that ends the list
const groups = [
  mk("big", "Big", models),
  ...Array.from({ length: 14 }, (_, i) => mk(`g${i}`, `G${i}`, models.slice(0, 3))),
];

function serve(lang) {
  const data = () => ({ models, pools: [], deciders: [], found: false, groups });
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (d) => r.fulfill({ json: d });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(data());
    if (url.pathname === "/api/groups/save") return json(data());
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// What the reader sees: whether the row saved is in the view's own box, how many
// rows are at all, and how much of the view's foot is the room kept for a click.
const seen = (page) => page.evaluate(() => {
  const v = document.querySelector("#view-groups");
  const vr = v.getBoundingClientRect();
  const rows = [...v.querySelectorAll(".rt-group")];
  const inBox = (r) => { const b = r.getBoundingClientRect(); return b.bottom > vr.top && b.top < vr.bottom; };
  const room = v.querySelector(":scope > .view-room");
  return {
    inSight: rows.filter(inBox).length,
    savedInSight: !!rows.find((r) => r.dataset.id === "big" && inBox(r)),
    rows: rows.length,
    room: room ? Math.round(room.getBoundingClientRect().height) : 0,
    window: Math.round(vr.height),
    scrollTop: Math.round(v.scrollTop),
    max: Math.round(v.scrollHeight - v.clientHeight),
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
    test(`${engine} ${lang} ${width}px: a group saved mid-list keeps its row in sight`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-mid-list-after-save.png`) });
        }
        await browser.close();
      });
      const page = await (await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=groups");
      await page.locator(".rt-group[data-id=big]").waitFor();

      // narrow, the row is below the window's foot; magpie moves the page
      // only for the reader, so it is wheeled to as a reader would
      const row = page.locator(".rt-group[data-id=big]");
      const vb = await page.locator("#view-groups").boundingBox();
      await page.mouse.move(vb.x + vb.width / 2, vb.y + vb.height / 2);
      for (let i = 0; i < 100; i++) {
        const b = await row.boundingBox();
        if (b && b.y >= vb.y && b.y + Math.min(b.height, 40) <= vb.y + vb.height) break;
        await page.mouse.wheel(0, 80);
        await page.waitForTimeout(20);
      }
      await page.waitForTimeout(200);
      // on its name: a provider named on the card opens the provider
      await row.click({ position: { x: 40, y: 12 } });
      const saveText = await page.evaluate(() => t("Save"));
      const save = page.locator(".rt-gedit button", { hasText: new RegExp(`^${saveText}$`) });
      await save.waitFor();
      const view = page.locator("#view-groups");
      const box = await view.boundingBox();
      // the reader scrolls down to the editor's foot: the editor is taller
      // than the window (its Save stays in sight on the way, held at the
      // view's foot, but the case here is a Save from down the page)
      await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
      for (let i = 0; i < 200; i++) {
        const b = await page.locator(".rt-gedit").boundingBox();
        if (b && b.y + b.height <= box.y + box.height) break;
        if (await view.evaluate((v) => v.scrollTop + v.clientHeight >= v.scrollHeight - 1)) break;
        await page.mouse.wheel(0, 120);
        await page.waitForTimeout(20);
      }
      await page.waitForTimeout(300);
      const before = await seen(page);
      assert(before.scrollTop > 0, "the reader must be down the page, not at its top");
      assert.equal(before.rows, groups.length - 1, "the editor stands in the saved group's place");

      await save.click();
      await page.waitForTimeout(1200);
      const after = await seen(page);
      assert.equal(after.rows, groups.length, "the editor closed, every group's row drawn again");
      assert(after.scrollTop <= after.max + 1, `the view is past its content: ${after.scrollTop} > ${after.max}`);
      assert(after.room < after.window, `a blank room of ${after.room}px in a ${after.window}px window`);
      assert(after.inSight > 0, "not one group row in sight: the page is blank after the Save");
      assert(after.savedInSight,
        `the row saved is out of sight after the Save: scrollTop=${after.scrollTop} max=${after.max} of ${after.rows} rows`);
      assert.deepEqual(errors, [], "no page error");
    });
  }
}
