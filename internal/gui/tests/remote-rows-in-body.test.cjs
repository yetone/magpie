// Run with Node's test runner and Playwright on the module path; see README.md.
// LOYSoLuI4PG4WlN on X (换行样式错误): a Remote magpie's Model names row,
// drawn by remotemagpie.js where app.js left a placeholder, sat between
// the dialog's head and its fields, its tick at the far left and "Model
// names" alone at the far right, on a row of their own. The dialog moves
// the fields into its scrolling body (frame) and left the placeholder
// behind. The row, and a saved one's Update row from the same module,
// are in the body's grid like every other: the label in the label
// column, the tick or the button where MCP servers' tick is, below that
// row. The Add sheet's editor and a saved one's, every language, both
// engines, at 947px (the report's) and 420px. No backend;
// `MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER`,
// `LANGS` and `WIDTHS` narrow a run, `ARTIFACT_DIR` keeps a screenshot of
// each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");

const presets = [{ id: "remote-magpie", name: "Remote magpie", icon: "magpie", kind: "remote", added: false, endpoint: "http://192.168.1.20:3425",
  note: "another computer's magpie, shared on its network" }];
const office = { id: "office", name: "Office", icon: "magpie", preset: "remote-magpie", chat: "http://office/v1", responses: "http://office/v1", anthropic: "http://office",
  libraryMCP: true, models: [{ id: "lib/m1", name: "Chat", on: true }], agents: [], key: { set: true, masked: "sk-…ab12" } };

function server(lang) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"dark",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "dark" } });
    if (url.pathname === "/api/providers") return json({ providers: [office], presets, excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/provider/pushlook") return json({ state: "behind", have: "v0.1.6200", latest: "v0.1.6300" });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// Each field's label and value boxes, found from its value: the label is
// the one before it in its grid. ref is MCP servers' row, made in app.js.
function rows(page, sels) {
  return page.evaluate((sels) => {
    const ed = document.querySelector("#modal .editor"), body = ed.querySelector(":scope > .ebody");
    const box = (n) => { const r = n.getBoundingClientRect(); return { left: r.left, right: r.right, top: r.top, bottom: r.bottom }; };
    const row = (sel) => {
      const v = ed.querySelector(sel);
      if (!v) return null;
      let value = v;
      while (value.parentElement !== body && value.parentElement !== ed) value = value.parentElement;
      const label = value.previousElementSibling;
      return { inBody: value.parentElement === body, label: label?.textContent, labelBox: box(label), valueBox: box(value), tick: box(v) };
    };
    return {
      // the dialog is its head, body and bar, nothing between them
      top: [...ed.children].map((c) => c.classList[0]),
      ref: row(".library-mcp"),
      rows: Object.fromEntries(sels.map((s) => [s, row(s)])),
    };
  }, sels);
}

const near = (a, b) => Math.abs(a - b) <= 1;

function laidOut(got, sels, words, where) {
  assert.deepEqual(got.top, ["ehead", "ebody", "bar"], where + ": the dialog's own rows");
  const ref = got.ref;
  assert(ref?.inBody, where + ": MCP servers' row is in the body");
  for (const s of sels) {
    const r = got.rows[s];
    assert(r, where + ": " + s + " drawn");
    assert(r.inBody, where + ": " + s + " in the body's grid");
    assert.equal(r.label, words[s], where + ": " + s + "'s label");
    // its label where every label is, its value where every value is
    assert(near(r.labelBox.left, ref.labelBox.left) && near(r.labelBox.right, ref.labelBox.right), `${where}: ${s}'s label at ${JSON.stringify(r.labelBox)}, MCP servers' at ${JSON.stringify(ref.labelBox)}`);
    assert(near(r.valueBox.left, ref.valueBox.left), `${where}: ${s} at ${r.valueBox.left}, MCP servers' tick at ${ref.valueBox.left}`);
    // the label beside its value or above it, never after it
    const beside = r.labelBox.right <= r.valueBox.left + 1 && r.labelBox.top < r.valueBox.bottom && r.valueBox.top < r.labelBox.bottom;
    const above = r.labelBox.bottom <= r.valueBox.top + 1;
    assert(beside || above, `${where}: ${s}'s label ${JSON.stringify(r.labelBox)} beside or above ${JSON.stringify(r.valueBox)}`);
    // under MCP servers' row, not over the fields
    assert(r.labelBox.top >= ref.valueBox.bottom - 1, `${where}: ${s} below MCP servers' row`);
  }
}

const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [947, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a Remote magpie's Model names and Update rows sit in the editor's grid", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of widths) {
      await t.test(`${lang} ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang));
        await page.goto("http://magpie.test/?view=providers");
        const tr = (k) => page.evaluate((k) => t(k), k);
        const words = { "label.upstream-providers": await tr("Model names"), ".push-update": await tr("Update") };
        const shot = async (name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator("#modal .editor").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `remote-rows-${engine}-${lang}-${width}-${name}.png`) });
        };

        // the Add sheet's: Model names alone, there's nothing to update yet
        await openAdd(page);
        await page.locator("#addSheet .tile", { has: page.locator(".n", { hasText: /^Remote magpie$/ }) }).click();
        await page.locator(".editor.new label.upstream-providers").waitFor();
        laidOut(await rows(page, ["label.upstream-providers"]), ["label.upstream-providers"], words, "new");
        await shot("new");
        await page.keyboard.press("Escape");
        await page.locator(".editor").waitFor({ state: "detached" });
        // Escape from the new-provider editor returns to the Add sheet, which
        // swaps the Providers list in place; a second Escape returns to the list
        await page.keyboard.press("Escape");
        await page.locator("#addSheet").waitFor({ state: "hidden" });

        // a saved one's: Model names, and Update while it runs an older release
        await page.locator('#providers .row[data-id="office"]').click();
        await page.locator(".editor .push-update").waitFor();
        const both = ["label.upstream-providers", ".push-update"];
        const got = await rows(page, both);
        laidOut(got, both, words, "saved");
        assert(got.rows[".push-update"].labelBox.top >= got.rows["label.upstream-providers"].valueBox.bottom - 1, "Update under Model names");
        await shot("saved");
        assert.equal(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
