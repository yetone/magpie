// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group's rule that names several models puts them in order by
// dragging their chips (imwritingbugs on X: the models of a rule could only
// be reordered by removing them and adding them again). A chip dragged
// over the others lands where it is let go, the grip before it shows on
// the chip under the pointer only, and the drag is no pick. Alt+arrows
// move the focused chip from the keyboard, which stays on it. Saved, use
// and more go in the new order, the order the router tries them in. A rule
// of one model has nothing to drag. No click or drag moves the page.
// Chromium and WebKit, every language, at a wide and a phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/opus", name: "opus", providerName: "A", icon: "generic", context: 1000000, ready: true },
  { id: "b/flash", name: "flash-preview-0520", providerName: "B", icon: "generic", context: 1000000, ready: true },
  { id: "c/mini", name: "mini", providerName: "C", icon: "generic", context: 1000000, ready: true },
  { id: "d/nano", name: "nano", providerName: "D", icon: "generic", context: 1000000, ready: true },
];
const members = models.map((m) => m.id);
const groups = () => ({
  models, deciders: [], pools: [],
  groups: [{ id: "main", name: "Main", members, routing: "order", ready: true,
    rules: [{ use: "a/opus", more: ["b/flash", "c/mini"], images: true }, { use: "d/nano", tokens: 5000 }],
    memberInfo: members.map((id) => ({ id, ready: true, context: 1000000, images: true })) }],
});
const words = {
  en: { edit: "Edit", save: "Save", tip: "Drag to reorder · Alt+arrow keys to move" },
  zh: { edit: "编辑", save: "保存", tip: "按住拖动调整位置 · Alt+方向键移动" },
  "zh-TW": { edit: "編輯", save: "儲存", tip: "按住拖動調整位置 · Alt+方向鍵移動" },
  ja: { edit: "編集", save: "保存", tip: "ドラッグで並べ替え · Alt+矢印キーで移動" },
  de: { edit: "Bearbeiten", save: "Speichern", tip: "Ziehen zum Umsortieren · Alt+Pfeiltasten zum Verschieben" },
};

function serve(lang, posts) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404 }); }
  };
}

// wheel a control into sight, as the reader would (the page keeps still
// for any other scroll)
async function bring(page, loc) {
  const height = page.viewportSize().height;
  await page.mouse.move(Math.min(550, (page.viewportSize().width / 2) | 0), 300);
  for (let i = 0; i < 30; i++) {
    const y = (await loc.boundingBox()).y;
    if (y > 120 && y < height - 260) break;
    await page.mouse.wheel(0, y < 120 ? -300 : 300);
    await page.waitForTimeout(150);
  }
  await page.waitForTimeout(150);
}
async function press(page, loc) {
  await bring(page, loc);
  const b = await loc.boundingBox();
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
}
// drag a chip by its middle until its start stands on another's start
// (or, to the end, its end on the other's end)
async function drag(page, from, onto, { end = false, held = async () => {} } = {}) {
  const a = await from.boundingBox(), b = await onto.boundingBox();
  const x = a.x + a.width / 2, y = a.y + a.height / 2, dx = end ? b.x + b.width - a.x - a.width : b.x - a.x, dy = b.y - a.y;
  await page.mouse.move(x, y);
  await page.mouse.down();
  for (let i = 1; i <= 10; i++) await page.mouse.move(x + (dx * i) / 10, y + (dy * i) / 10);
  await page.waitForTimeout(50);
  await held();
  await page.mouse.up();
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    for (const width of [1100, 390]) {
      test(`${engine} ${lang} ${width}: a rule's models are dragged into order`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 1400 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=groups");
        const group = page.locator(".rt-group").first();
        await group.waitFor();
        await press(page, group.locator("button", { hasText: w.edit }));
        const ed = page.locator(".rt-gedit");
        const row = ed.locator(".rt-rule").first();
        await row.waitFor();
        const chip = (name) => row.locator(".rt-then .rt-model", { hasText: name });
        const order = () => row.locator(".rt-then .rt-model").evaluateAll((bs) => bs.map((b) => b.textContent.trim().split(" · ")[0].split("-")[0]));
        assert.deepEqual(await order(), ["opus", "flash", "mini"]);

        // each chip says how; a rule of one model has nothing to drag
        assert.equal(await chip("mini").getAttribute("title"), w.tip);
        assert.equal(await ed.locator(".rt-rule").nth(1).locator(".rt-model").getAttribute("title"), null);
        assert.equal(await ed.locator(".rt-rule").nth(1).locator(".rt-ud").count(), 0);

        await bring(page, row.locator(".rt-then"));
        const grips = () => row.locator(".rt-ud").evaluateAll((cs) => cs.map((c) => getComputedStyle(c, "::before").opacity).join());
        // the grip shows on the chip under the pointer only
        await page.mouse.move(1, 1);
        await page.waitForFunction(() => [...document.querySelectorAll(".rt-ud")].every((c) => getComputedStyle(c, "::before").opacity === "0"));
        await chip("flash").hover();
        await page.waitForFunction(() => [...document.querySelectorAll(".rt-rule:first-child .rt-ud")].map((c) => getComputedStyle(c, "::before").opacity).join() === "0,1,0");
        assert.equal(await grips(), "0,1,0");

        const at = () => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => [e.id || e.className, e.scrollTop]).join(";") + "|" + Math.round(document.querySelector(".rt-gedit").getBoundingClientRect().top));
        const before = await at();

        // drag "mini" onto "opus": it goes first
        await drag(page, chip("mini"), chip("opus"));
        assert.deepEqual(await order(), ["mini", "opus", "flash"], "the drag moved it");
        await page.waitForTimeout(100);
        assert.equal(await page.locator("#list li").count(), 0, "the drag opened the chip's picker");
        assert.equal(await page.locator(".pop:not([hidden]), .row-menu").count(), 0, "the drag opened something");
        assert.equal(await row.locator(".drag-slot").count(), 0, "the slot stays behind");
        // dragged off and back where it was: nothing moves, and no pick
        {
          const o = await chip("opus").boundingBox(), x = o.x + o.width / 2, y = o.y + o.height / 2;
          await page.mouse.move(x, y);
          await page.mouse.down();
          for (let i = 1; i <= 6; i++) await page.mouse.move(x + i * 10, y + i * 4);
          await page.waitForTimeout(350);
          for (let i = 5; i >= 0; i--) await page.mouse.move(x + i * 10, y + i * 4);
          await page.mouse.up();
          await page.waitForTimeout(100);
          assert.deepEqual(await order(), ["mini", "opus", "flash"]);
          assert.equal(await page.locator("#list li").count(), 0, "a drag let go where it began opened the picker");
        }
        // "opus" back to the start, past "mini"
        await drag(page, chip("opus"), chip("mini"));
        assert.deepEqual(await order(), ["opus", "mini", "flash"]);
        // held over the first place, the long "flash" has the others make
        // room at its own width: no chip lies over another or over the
        // slot, which shows where it lands
        await drag(page, chip("flash"), chip("opus"), { held: async () => {
          const boxes = await row.locator(".rt-ud:not(.dragging), .drag-slot").evaluateAll((cs) => cs.map((c) => { const r = c.getBoundingClientRect(); return { k: c.className, l: r.left, r: r.right, t: r.top, b: r.bottom }; }));
          assert.equal(boxes.length, 3, "a slot shows where it lands");
          for (const a of boxes) for (const b of boxes) {
            if (a === b) continue;
            assert(a.r <= b.l + 1 || b.r <= a.l + 1 || a.b <= b.t + 1 || b.b <= a.t + 1, `${a.k} lies over ${b.k}: ${JSON.stringify([a, b])}`);
          }
        } });
        assert.deepEqual(await order(), ["flash", "opus", "mini"]);
        // where the chips share one line, one goes to the end held past
        // the last (on a phone's width the line wraps, and a chip lands
        // where it is held: tried by the drags to the start above)
        const tops = await row.locator(".rt-ud").evaluateAll((cs) => new Set(cs.map((c) => Math.round(c.getBoundingClientRect().top))).size);
        if (width > 900) {
          assert.equal(tops, 1, "the chips share a line");
          await drag(page, chip("flash"), chip("mini"), { end: true });
          assert.deepEqual(await order(), ["opus", "mini", "flash"]);
          await drag(page, chip("mini"), chip("flash"), { end: true });
          assert.deepEqual(await order(), ["opus", "flash", "mini"]);
        } else {
          await drag(page, chip("opus"), chip("flash"));
          assert.deepEqual(await order(), ["opus", "flash", "mini"]);
        }

        // a press let go where it was is still a pick
        await press(page, chip("flash"));
        await page.locator("#list li").first().waitFor();
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => !document.querySelector("#list li") || !document.querySelector("#list li").offsetParent);

        // Alt+arrows from the keyboard, which stays on the moved chip
        await chip("opus").focus();
        await page.keyboard.press("Alt+ArrowRight");
        assert.deepEqual(await order(), ["flash", "opus", "mini"]);
        assert(await chip("opus").evaluate((b) => b === document.activeElement), "the keyboard left the moved chip");
        await page.keyboard.press("Alt+ArrowDown");
        await page.keyboard.press("Alt+ArrowDown"); // past the last: stays
        assert.deepEqual(await order(), ["flash", "mini", "opus"]);
        await page.keyboard.press("Alt+ArrowLeft");
        assert.deepEqual(await order(), ["flash", "opus", "mini"]);
        await page.keyboard.press("Alt+ArrowUp");
        assert.deepEqual(await order(), ["opus", "flash", "mini"]);
        await page.keyboard.press("Alt+ArrowUp"); // past the first: stays
        assert.deepEqual(await order(), ["opus", "flash", "mini"]);
        await chip("mini").focus();
        await page.keyboard.press("Alt+ArrowLeft");
        await page.keyboard.press("Alt+ArrowLeft");
        assert.deepEqual(await order(), ["mini", "opus", "flash"]);
        assert.equal(await at(), before, "a click or drag moved the page");

        await press(page, ed.locator("button.primary", { hasText: w.save }));
        await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
        const rules = posts.filter((p) => p.path === "/api/groups/save").at(-1).body.rules;
        assert.deepEqual([rules[0].use, rules[0].more], ["c/mini", ["a/opus", "b/flash"]], "saved in the order shown");
        assert.equal(rules[0].images, true, "the rule keeps its condition");
        assert.deepEqual([rules[1].use, rules[1].more], ["d/nano", undefined]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
