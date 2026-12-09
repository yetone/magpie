// A group member's name and provider take the row's free room before they
// ellipsize (onezion12344 on X: "DeepSeek V4.1 Flash 10…" and "OpenCode …"
// cut off with room to spare before the chips). All data is local.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, process.env.MAGPIE_ASSETS || "../assets");
const art = process.env.ARTIFACT_DIR;
const all = ["none", "minimal", "low", "medium", "high", "xhigh", "max"];
const low = all.slice(2);
// the reporter's fourteen rows: long names, long providers, free, every chip
const spec = [
  ["workbuddy-ai/deepseek-v4.1-flash", "Deepseek-V4.1-Flash", "workbuddy-ai", "WorkBuddy AI", { efforts: all, free: true, context: 1000000, acct: true }],
  ["opencode-go/deepseek-v4.1-flash-1017", "DeepSeek V4.1 Flash 1017 Preview", "opencode-go", "OpenCode Go Subscription", { efforts: low, context: 1000000, acct: true }],
  ["workbuddy/deepseek-v4.1-flash-std", "Deepseek-V4.1-Flash (Standard)", "workbuddy", "WorkBuddy Enterprise", { efforts: all, context: 1000000, acct: true }],
  ["trae-global/deepseek v4.1 flash"],
  ["nvidia/deepseek-v4.1-flash", "DeepSeek V4.1 Flash", "nvidia", "NVIDIA NIM (free)", { efforts: low, free: true, context: 1048576 }],
  ["trae-cn/deepseek-v4.1-flash-max", "DeepSeek-V4.1-Flash (Max)", "trae-cn", "Trae CN", { efforts: low, context: 1000000 }],
  ["litellm/deepseek-v4.1-flash", "DeepSeek V4.1 Flash (LiteLLM)", "litellm", "LiteLLM HKU HPC Cluster", { efforts: low, context: 1048576, acct: true }],
  ["workbuddy/deepseek-v4.1-flash", "DeepSeek-V4.1-Flash", "workbuddy", "WorkBuddy Enterprise", { efforts: all, context: 1000000 }],
  ["opencode-zen/deepseek-v4.1-flash-free", "DeepSeek V4.1 Flash Free", "opencode-zen", "OpenCode Zen Free Models", { efforts: low, free: true, context: 200000 }],
  ["opencode-zen-1/deepseek-v4.1-flash-free", "DeepSeek V4.1 Flash Free", "opencode-zen-1", "OpenCode Zen Free Models", { efforts: low, free: true, context: 200000 }],
  ["opencode-zen-2/deepseek-v4.1-flash"],
  ["inferx/deepseek-v4.1-flash-1017-basic", "deepseek-v4.1-flash-1017-basic", "inferx", "in ferx", { acct: true }],
  ["openscale/deepseek-v4.1-flash", "DeepSeek V4.1 Flash", "openscale", "openscale", { efforts: low, context: 1048576 }],
  ["doubao/deepseek-v4.1-flash", "DeepSeek V4.1 Flash", "doubao", "豆包工作台", { context: 256000 }],
];
const models = spec.filter((s) => s[1]).map(([id, name, provider, providerName, o]) => ({ id, name, provider, providerName, icon: "deepseek", ready: true, images: true, efforts: o.efforts, context: o.context, free: o.free }));
const accounts = Object.fromEntries(spec.filter((s) => s[4]?.acct).map(([, , p]) => [p, [{ id: `${p}/a1`, name: "first@example.com" }, { id: `${p}/a2`, name: "second@example.com" }]]));
const members = spec.map((s) => s[0]);
const groups = {
  models, drawers: [], pools: [], accounts,
  groups: [{ id: "auto", name: "auto/deepseek-v4.1-flash", members, off: [], routing: "order", ready: true, memberInfo: models.map((m) => ({ ...m, model: m.name })) }],
};
const edit = { en: "Edit", zh: "编辑" };

function serve(lang, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/groups") return json(groups);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], plugins: [], gateway: { running: true, window: true } });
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
  test(`${engine}: a member's name takes the row's free room before it ellipsizes`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(edit)) for (const width of [420, 900, 1200, 1600]) {
      await t.test(`${lang} ${width}`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 1100 }, reducedMotion: "reduce" });
        t.after(() => context.close());
        const page = await context.newPage(), errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=groups");
        await page.locator('.rt-group[data-id="auto"]').locator("button", { hasText: new RegExp(`^${edit[lang]}$`) }).click();
        const rows = page.locator(".rt-gedit .fallback:not(.rt-rules) > .fbl > .rt-mrow");
        await rows.first().waitFor();
        assert.equal(await rows.count(), 14);
        if (art) await page.locator(".rt-gedit").screenshot({ path: path.join(art, `member-names-${engine}-${lang}-${width}.png`) });
        const seen = await rows.evaluateAll((rows) => rows.map((row, i) => {
          const n = row.querySelector(":scope > .n"), parts = [...n.children];
          const cut = parts.filter((p) => p.scrollWidth > p.clientWidth + 0.5).map((p) => p.textContent);
          // the room the name could have had: the row's spacer and the
          // name box's own unused width, on the name's line
          const grow = row.querySelector(":scope > .grow");
          const nb = n.getBoundingClientRect();
          const onLine = grow && grow.getClientRects().length && Math.abs(grow.getBoundingClientRect().top - nb.top) < nb.height;
          const gap = parseFloat(getComputedStyle(n).columnGap) || 0;
          const used = parts.reduce((s, p) => s + p.getBoundingClientRect().width, 0) + gap * Math.max(0, parts.length - 1);
          const room = (onLine ? grow.getBoundingClientRect().width : 0) + Math.max(0, n.clientWidth - used);
          // a row whose chips and buttons share the name's line
          const last = row.lastElementChild.getBoundingClientRect();
          return { i, cut, room, oneLine: Math.abs(last.top - row.getBoundingClientRect().top) < 8, text: n.textContent };
        }));
        const squeezed = seen.filter((r) => r.cut.length && r.room > 1);
        assert.deepEqual(squeezed, [], "a cut-off name or provider with free room in its row");
        if (width >= 1600) {
          // wide, every row is one line and nothing is cut off
          assert.deepEqual(seen.filter((r) => r.cut.length || !r.oneLine), [], "a wide editor cuts a name off or wraps a row");
        }
        // the chips and buttons stay at the row's right edge, in one column
        const rights = await rows.evaluateAll((rows) => rows.map((r) => Math.round(r.lastElementChild.getBoundingClientRect().right - r.getBoundingClientRect().right)));
        assert.ok(rights.every((x) => Math.abs(x) <= 1), `a row's last button left the right edge: ${rights}`);
        const overflows = await rows.evaluateAll((rows) => rows.flatMap((row, i) => {
          const box = row.getBoundingClientRect();
          const out = [...row.children].flatMap((c) => {
            if (!c.getClientRects().length) return [];
            const child = c.getBoundingClientRect();
            return child.left < box.left - 0.5 || child.right > box.right + 0.5 ? [{ row: i, child: c.className }] : [];
          });
          if (i && box.top < rows[i - 1].getBoundingClientRect().bottom - 0.5) out.push({ row: i, overlapsPrevious: true });
          return out;
        }));
        assert.deepEqual(overflows, [], "a row's controls leave it or overlap the next row");
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "page overflows sideways");
        assert.deepEqual(posts, []);
        assert.deepEqual(errors, []);
        await context.close();
      });
    }
  });
}
