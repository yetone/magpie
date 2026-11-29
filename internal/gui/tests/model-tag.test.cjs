// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's own few words by a model (m.tag, Axel Burks on Discord: one
// more tag beside the load, hidden unless the plugin writes it, to tell
// models apart and pick one by): drawn as written, beside the load, on the
// provider editor's chips, the model picked on an Agents row and each row
// of its picker. A model given none draws none; markup in one is text,
// never markup; a long one is cut short inside its chip, row or button,
// never pushing it wider. Grey and small as the load beside it, no colour
// of its own. Chromium and WebKit, at a narrow and a wide window, in every
// language; no backend, the API is faked here. ARTIFACT_DIR keeps
// screenshots.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const html = "<b>Thinks</b><img src=x onerror=window.pwned=1>";
const long = "超长上下文窗口适合阅读整个代码库与长文档的模型标签";
const inhouse = {
  id: "inhouse", name: "In-house", icon: "generic", host: "llm.example.com", chat: "https://llm.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [
    { id: "wide", name: "Wide", on: false, tag: "1M context", load: 87.4 },
    { id: "plain", name: "Plain", on: false, load: 10 },
    { id: "marked", name: "Marked", on: false, tag: html },
    { id: "long", name: "Long", on: false, tag: long },
  ],
  chosen: [], fetched: new Date(Date.now() - 3600e3).toISOString(), agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
};
const option = (id, label, tag) => ({ value: id, ref: id, label, group: "In-house", icon: "generic", ...(tag ? { tag } : {}) });
const options = [option("inhouse/wide", "Wide", "1M context"), option("inhouse/plain", "Plain"), option("inhouse/marked", "Marked", html), option("inhouse/long", "Long", long)];
const loads = { "inhouse/wide": 87.4, "inhouse/plain": 10 };

function serve(lang, picked) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", icon: "codex-color", wired: true, fields: [{ key: "model", label: "model", value: picked, options }] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [inhouse], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/model-loads") return json(loads);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// what each surface's holder (a chip, a row, a button) shows: its tag's
// text, title and child elements, whether the tag sits inside the holder
// and isn't cut off by more than its ellipsis, whether it comes before the
// load, and how it looks next to a ctx badge
function read(holders, name) {
  const within = (b, r) => b.width > 0 && b.left >= r.left - 0.5 && b.right <= r.right + 0.5 && b.top >= r.top - 0.5 && b.bottom <= r.bottom + 0.5;
  return holders.map((h) => {
    const tags = h.querySelectorAll(".mtag"), g = tags[0], load = h.querySelector(".badge.load");
    if (!g) return { name: h.querySelector(name)?.textContent, count: 0 };
    const s = getComputedStyle(g), ctx = document.createElement("span");
    ctx.className = "badge ctx";
    g.parentNode.append(ctx);
    const c = getComputedStyle(ctx);
    const look = [s.color === c.color, s.backgroundColor === c.backgroundColor, s.fontSize, s.backgroundImage, parseFloat(s.borderLeftWidth) <= 1, s.textTransform];
    ctx.remove();
    return {
      name: h.querySelector(name)?.textContent, count: tags.length, text: g.textContent, title: g.title, children: g.children.length,
      inside: within(g.getBoundingClientRect(), h.getBoundingClientRect()), oneLine: g.getClientRects().length === 1 && g.getBoundingClientRect().height <= 18,
      cut: g.scrollWidth > g.clientWidth + 1, beforeLoad: !load || !!(g.compareDocumentPosition(load) & Node.DOCUMENT_POSITION_FOLLOWING), look,
    };
  });
}

// read over what selector finds, in one task of the page's: a picker drawn
// again between finding its rows and reading them (a load or state read
// coming in) left detached rows to read, with no style or box
const readAll = (page, selector, name) => page.evaluate(([src, selector, name]) => new Function("return " + src)()([...document.querySelectorAll(selector)], name), [read.toString(), selector, name]);

async function open(engine, width, t, name) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `model-tag-${engine}-${width}-${name}.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  return page;
}

const same = (r) => assert.deepEqual(r.look, [true, true, "9px", "none", true, "none"], `${r.name}: grey and small as a ctx badge, written as given: ${JSON.stringify(r.look)}`);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [390, 1100]) {
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      test(`${engine} ${width} ${lang}: the provider editor's chips show a model's tag`, async (t) => {
        const page = await open(engine, width, t, `${lang}-editor`);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, "inhouse/wide"));
        await page.goto("http://magpie.test/?view=providers");
        const editor = page.locator("#modal:not([hidden]) .editor");
        await page.locator(".row.provider", { hasText: "In-house" }).click();
        await editor.locator(".mchips .mchip").first().waitFor();
        const by = Object.fromEntries((await readAll(page, "#modal:not([hidden]) .editor .mchips .mchip", "span")).map((r) => [r.name, r]));
        assert.equal(by.Plain.count, 0, "a model with no tag draws none");
        assert.deepEqual([by.Wide.count, by.Wide.text, by.Wide.title, by.Wide.cut, by.Wide.beforeLoad], [1, "1M context", "1M context", false, true]);
        assert.deepEqual([by.Marked.text, by.Marked.children], [html, 0], "markup is text");
        assert.equal(by.Long.title, long, "the whole tag reads on hover");
        for (const r of [by.Wide, by.Marked, by.Long]) {
          assert(r.inside && r.oneLine, `${r.name}: the tag on one line inside its chip: ${JSON.stringify(r)}`);
          same(r);
        }
        assert.equal(await page.evaluate(() => window.pwned), undefined, "the tag's markup ran");
        assert(await editor.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the editor scrolls sideways");
        assert.deepEqual(errors, []);
      });

      for (const picked of ["inhouse/wide", "inhouse/long", "inhouse/plain"]) test(`${engine} ${width} ${lang}: an Agents row and its picker show the tag of ${picked}`, async (t) => {
        const page = await open(engine, width, t, `${lang}-agents-${picked.split("/")[1]}`);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("http://magpie.test/**", serve(lang, picked));
        await page.goto("http://magpie.test/");
        await page.locator('#nav [data-view="agents"]').click();
        const field = page.locator('#agents [data-key="model"]').first();
        await field.locator(".v").waitFor();
        if (picked !== "inhouse/long") await field.locator(".badge.load").waitFor();
        const [f] = await readAll(page, '#agents [data-key="model"]', ".v");
        if (picked === "inhouse/plain") assert.equal(f.count, 0, "a model with no tag draws none");
        else {
          assert.equal(f.count, 1);
          assert.equal(f.title, picked === "inhouse/wide" ? "1M context" : long);
          assert(f.inside && f.oneLine && f.beforeLoad, `the tag on one line inside the button, before the load: ${JSON.stringify(f)}`);
          if (picked === "inhouse/wide") assert.deepEqual([f.text, f.cut], ["1M context", false]);
          same(f);
        }
        // the name keeps its room: the tag gives way first (a long one once
        // squeezed the name to nothing in the wide row's fixed-width button)
        const nameCut = await field.evaluate((b) => { const v = b.querySelector(".v"); return v.scrollWidth - v.clientWidth; });
        assert(nameCut <= 1, `the model's name is cut by ${nameCut}px beside its tag`);
        assert(await field.evaluate((b) => { const r = b.getBoundingClientRect(); return r.left >= -0.5 && r.right <= innerWidth + 0.5; }), "the button runs off the window");

        await field.click();
        await page.locator("#list li .v", { hasText: "Long" }).waitFor();
        // drawn again once the loads are read: read the rows after that
        await page.locator("#list .badge.load").first().waitFor();
        const by = Object.fromEntries((await readAll(page, "#list li:not(.group):not(.custom)", ".v")).map((r) => [r.name, r]));
        assert.equal(by.Plain.count, 0, "a model with no tag draws none");
        assert.deepEqual([by.Wide.text, by.Wide.cut], ["1M context", false]);
        assert.deepEqual([by.Marked.text, by.Marked.children], [html, 0], "markup is text");
        assert.equal(by.Long.title, long);
        for (const r of [by.Wide, by.Marked, by.Long]) {
          assert(r.count === 1 && r.inside && r.oneLine && r.beforeLoad, `${r.name}: the tag on one line inside its row, before the load: ${JSON.stringify(r)}`);
          same(r);
        }
        assert(await page.locator("#list").evaluate((l) => l.scrollWidth <= l.clientWidth + 1), "the picker scrolls sideways");
        const names = await page.locator("#list li .v").evaluateAll((vs) => vs.filter((v) => v.scrollWidth > v.clientWidth + 1).map((v) => v.textContent));
        assert.deepEqual(names, [], "a model's name cut beside its tag");
        assert.equal(await page.evaluate(() => window.pwned), undefined, "the tag's markup ran");
        assert.deepEqual(errors, []);
      });
    }
  }
}
