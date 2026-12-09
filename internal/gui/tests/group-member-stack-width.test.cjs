// Nested groups and ordinary models share a name column in the member editor
// All data and assets are served from local fixtures (#4549)
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const icons = ["openai", "claudecode-color", "deepseek", "qwen", "google"];
const models = icons.map((icon, i) => ({ id: `p${i}/model`, name: `Model ${i}`, provider: `p${i}`, providerName: `Provider ${i}`, icon, ready: true }));
const nested = (id, n) => ({ id, name: id, members: models.slice(0, n).map((m) => m.id), off: [], ready: true, memberInfo: models.slice(0, n).map((m) => ({ ...m, model: m.name })) });
const groups = {
  models, drawers: [], pools: [],
  groups: [
    { id: "parent", name: "Parent", members: [models[0].id, "group/one", "group/three", "group/five"], off: [], routing: "order", ready: true },
    nested("one", 1), nested("three", 3), nested("five", 5),
    { id: "plain", name: "Plain", members: models.slice(0, 2).map((m) => m.id), off: [], routing: "order", ready: true },
    { id: "single", name: "Single", members: [models[0].id, "group/one"], off: [], routing: "order", ready: true },
  ],
};
const edit = { en: "Edit", zh: "编辑", "zh-TW": "編輯", ja: "編集", de: "Bearbeiten" };

function serve(lang, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/groups") return json(groups);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], plugins: [], gateway: { running: true, window: true } });
    // the card's savings line is a read (GET), not a save (#8263)
    if (url.pathname === "/api/groups/savings") return json({});
    if (url.pathname === "/api/groups/saved") return json({}); // what every group saved, over the page (saved.js)
    // the editor's dry plan of where requests would go: a read, not a save
    if (url.pathname === "/api/groups/plan") return json({});
    if (url.pathname.startsWith("/api/groups/")) posts.push(url.pathname);
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ contentType, body: await fs.readFile(file) }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: nested member logos keep one name column`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(edit)) for (const width of [420, 1180]) {
      await t.test(`${lang} ${width}`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 1100 }, reducedMotion: "reduce" });
        t.after(() => context.close());
        const page = await context.newPage(), errors = [], posts = [];
        recordNavigationErrors(page, engine, errors); // a goto in WebKit can cut off a fetch, the routing savings' among them (#1350)
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=groups");
        const card = page.locator('.rt-group[data-id="parent"]');
        await card.locator("button", { hasText: new RegExp(`^${edit[lang]}$`) }).click();
        const rows = page.locator(".rt-gedit .fallback:not(.rt-rules) > .fbl > .rt-mrow");
        await rows.first().waitFor();
        assert.equal(await rows.count(), 4);
        const boxes = await rows.locator(":scope > .n").evaluateAll((names) => names.map((n) => n.getBoundingClientRect().toJSON()));
        assert.ok(Math.max(...boxes.map((b) => b.x)) - Math.min(...boxes.map((b) => b.x)) <= 0.5, `member names have different starts: ${boxes.map((b) => b.x).join(", ")}`);
        assert.deepEqual(await rows.locator(".ic-stack").evaluateAll((stacks) => stacks.map((s) => s.querySelectorAll(".disc").length)), [3, 4]);
        const overflows = await rows.evaluateAll((rows) => rows.flatMap((row, i) => {
          const box = row.getBoundingClientRect();
          const out = [...row.children].flatMap((c) => {
            if (!c.getClientRects().length) return [];
            const child = c.getBoundingClientRect();
            return child.left < box.left - 0.5 || child.right > box.right + 0.5 ? [{ row: i, child: c.className, left: child.left, right: child.right, rowLeft: box.left, rowRight: box.right }] : [];
          });
          if (i && box.top < rows[i - 1].getBoundingClientRect().bottom - 0.5) out.push({ row: i, overlapsPrevious: true });
          return out;
        }));
        assert.deepEqual(overflows, [], "member logos and controls fit without overlapping adjacent rows");
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "page overflows sideways");
        for (const id of ["plain", "single"]) {
          await page.goto("http://magpie.test/?view=groups");
          await page.locator(`.rt-group[data-id="${id}"]`).locator("button", { hasText: new RegExp(`^${edit[lang]}$`) }).click();
          await rows.first().waitFor();
          const compact = await rows.evaluateAll((rows) => rows.map((row) => {
            const handle = row.querySelector(".rt-mhandle").getBoundingClientRect();
            const name = row.querySelector(":scope > .n").getBoundingClientRect();
            return name.left - handle.right;
          }));
          if (width === 1180) assert.ok(compact.every((gap) => gap < 40), `${id}: a list without stacked logos stays compact: ${compact}`);
          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${id}: page overflows sideways`);
        }
        assert.deepEqual(posts, []);
        assert.deepEqual(errors, []);
        await context.close();
      });
    }
  });
}
