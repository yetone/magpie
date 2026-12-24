// Run with Node's test runner and Playwright on the module path; see README.md.
// Kelen_Yc on X (a screenshot, zh, dark, a desktop window): hy4std's Set
// price… sheet offered "使用 hy4 的价格 $0.834 / $8.5", and the offer's
// price was drawn over its words and over the "Price, $ / 1M tokens" line,
// "其他模型…" sat alone at the left, and the four price boxes started to
// its right. The sheet is an .editor, whose body is two columns, a name
// and its field: the offer took the 132px name column and the boxes the
// other. With no offer the four boxes stood in that narrow column, one a
// line, their names flush right. Every row of the sheet runs its width:
// the offer with its price on one line, Other model… on that line too,
// then the boxes side by side, each name over its box; nothing drawn over
// anything else, the boxes where they are without the offer. Every
// language, Chromium and WebKit, at 1100, 560 and 420 wide; no backend,
// the API is faked; MAGPIE_ASSETS selects older assets to see it fail,
// BROWSER, LANGS and WIDTHS narrow a run, ARTIFACT_DIR keeps screenshots.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));

const LINKED = "hy4std", LISTED = "hy4-turbo";
const P = (input, output) => ({ input, output, cache_read: input / 10, cache_write: input * 1.25 });
const G = (model) => ({ id: "relay/" + model, name: model, icon: "generic", calls: 10, input: 900, output: 100, cache_read: 0, cache_write: 0, cost: 0, provider: "relay", model, unpriced: 10 });
const usage = { calls: 20, errors: 0, input: 1800, output: 200, reasoning: 0, cache_read: 0, cache_write: 0, unpriced: 20, cost: 0, bucket: "day", series: [], path: "~/.config/magpie/usage.jsonl", agents: [], models: [G(LINKED), G(LISTED)] };

function serve(lang) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const settings = () => ({ lang, theme: "dark" });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"dark",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/model-price") {
      // hy4std: no price anywhere, hy4 the likeliest; hy4-turbo: a list's
      // price, so no offer, the sheet as it was before offers
      const model = url.searchParams.get("model");
      return json(model === LINKED ? { model, price: null, likely: { model: "hy4", name: "Hy4", price: P(0.834, 8.5) } } : { model, price: null, maker: P(0.834, 8.5) });
    }
    if (url.pathname === "/api/usage") return json(usage);
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/sessions/progress") return json({ indexing: false });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: ["/test/sessions"] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const L = {
  en: { use: "Use the price of hy4", other: "Other model…" },
  zh: { use: "使用 hy4 的价格", other: "其他模型…" },
  "zh-TW": { use: "使用 hy4 的價格", other: "其他模型…" },
  ja: { use: "hy4 の価格を使う", other: "別のモデル…" },
  de: { use: "Preis von hy4 verwenden", other: "Anderes Modell…" },
};

// where each thing the sheet's body draws sits: a text's own box (a
// range round it, not its element's, which a grid cell or a button
// stretches), each field, and the rows themselves
const measure = (p) => p.evaluate(() => {
  const body = document.querySelector("#modal .price-ask .ebody") || document.querySelector("#modal .price-ask");
  const box = (r) => ({ l: r.left, t: r.top, r: r.right, b: r.bottom });
  const of = (n) => n && n.getClientRects().length ? box(n.getBoundingClientRect()) : null;
  const drawn = [];
  const walk = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
  for (let n; (n = walk.nextNode());) {
    if (!n.textContent.trim() || n.parentElement.closest("[hidden]")) continue;
    const range = document.createRange();
    range.selectNodeContents(n);
    for (const r of range.getClientRects()) if (r.width && r.height) drawn.push({ what: n.textContent.trim(), ...box(r) });
  }
  for (const i of body.querySelectorAll("input")) drawn.push({ what: "input " + i.dataset.part, ...of(i) });
  const parts = [...body.querySelectorAll(".price-ask-parts .mpart")].map((m) => ({ name: of(m.querySelector("span")), field: of(m.querySelector("input")) }));
  return {
    body: of(body), drawn, parts,
    text: of(body.querySelector(".lib-confirm")),
    like: of(body.querySelector(".price-like")),
    use: of(body.querySelector(".price-like-use")),
    per: of(body.querySelector(".price-like-per")),
    other: of(body.querySelector(".price-like-other")),
    unit: of(body.querySelector(".price-ask-unit")),
    grid: of(body.querySelector(".price-ask-parts")),
    wide: document.documentElement.scrollWidth <= innerWidth + 1,
  };
});

const near = (a, b) => Math.abs(a - b) <= 1.5;
const over = (a, b) => Math.min(a.r, b.r) - Math.max(a.l, b.l) > 1 && Math.min(a.b, b.b) - Math.max(a.t, b.t) > 1;

// nothing the sheet draws is drawn over anything else, and it is all in
// the window and inside the body's width
function apart(m, says) {
  for (const [i, a] of m.drawn.entries()) {
    assert.ok(a.l >= m.body.l - 1 && a.r <= m.body.r + 1, `${says}: "${a.what}" is inside the sheet ${JSON.stringify([a, m.body])}`);
    for (const b of m.drawn.slice(i + 1)) assert.ok(!over(a, b), `${says}: "${a.what}" and "${b.what}" are drawn over each other ${JSON.stringify([a, b])}`);
  }
  assert.ok(m.wide, says + ": no sideways scroll");
}

// the four boxes side by side or two by two, each name over its box and
// lined up with it, the first at the body's text edge, under the unit
function boxes(m, says) {
  assert.equal(m.parts.length, 4);
  assert.ok(near(m.grid.l, m.text.l) && near(m.grid.r, m.text.r), `${says}: the boxes run the sheet's width ${JSON.stringify([m.grid, m.text])}`);
  assert.ok(m.unit.b <= m.parts[0].name.t + 1, says + ": the unit is over the boxes");
  for (const [n, { name, field }] of m.parts.entries()) {
    assert.ok(near(name.l, field.l), `${says}: box ${n}'s name starts where it does ${JSON.stringify([name, field])}`);
    assert.ok(name.b <= field.t + 1, `${says}: box ${n}'s name is over it`);
    assert.ok(field.r - field.l >= 100, `${says}: box ${n} is ${field.r - field.l}px wide`);
  }
  assert.ok(near(m.parts[0].field.t, m.parts[1].field.t), says + ": the first two boxes side by side");
  assert.ok(near(m.parts[0].field.l, m.text.l), says + ": the first box at the text's edge");
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a Set price sheet's offer and boxes each have their own place", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(L))) {
      const w = L[lang];
      for (const width of (process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 560, 420])) {
        await t.test(lang + " " + width, async () => {
          const errors = [];
          const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce", colorScheme: "dark" });
          t.after(() => ctx.close());
          const p = await ctx.newPage();
          p.setDefaultTimeout(5000);
          p.setDefaultNavigationTimeout(60000);
          p.on("pageerror", (e) => errors.push(e.message));
          await p.route("**/*", serve(lang));
          await p.goto("http://magpie.test/?view=usage");
          const sheet = p.locator("#modal .price-ask");
          const open = async (model) => {
            const row = p.locator(`#usageModels .row.stat[data-id="relay/${model}"]`);
            // the click brings the row into view itself, and looks it up
            // again when a late redraw of the list has replaced it; a scroll
            // asked for on its own fails there (#10646)
            await row.click({ button: "right" });
            await p.locator(".row-menu .rm-item").first().click();
            await sheet.waitFor();
            await sheet.locator("input").first().waitFor();
            // measured and shot where it comes to rest, not on its way in
            await p.evaluate(() => Promise.all(document.getAnimations().map((a) => a.finished.catch(() => {}))));
          };
          const shot = async (name) => {
            if (!process.env.ARTIFACT_DIR) return;
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}.png`) });
          };

          // hy4std: the offer, its price and Other model… on one row
          await open(LINKED);
          assert.equal((await sheet.locator(".price-like-use").evaluate((b) => b.firstChild.textContent)).trim(), w.use);
          assert.equal((await sheet.locator(".price-like-per").textContent()).trim(), "$0.834 / $8.5");
          await shot("offer");
          const m = await measure(p);
          const says = `${engine} ${lang} ${width} offer`;
          apart(m, says);
          assert.ok(near(m.like.l, m.text.l) && near(m.like.r, m.text.r), `${says}: the offer's row runs the sheet's width ${JSON.stringify([m.like, m.text])}`);
          assert.ok(m.like.t >= m.text.b - 1 && m.unit.t >= m.like.b - 1, says + ": the offer is between the text and the boxes");
          assert.ok(m.per.t < m.use.b && m.per.b > m.use.t && m.per.l >= m.use.l, says + ": the price is on the offer's line");
          assert.ok(m.other.t < m.like.b && m.other.b > m.like.t, says + ": Other model… is on the offer's row");
          assert.equal((await sheet.locator(".price-like-other").textContent()).trim(), w.other);
          boxes(m, says);
          const at = m.parts.map((x) => [Math.round(x.field.l), Math.round(x.field.r)]);
          await sheet.locator("input").first().press("Escape");
          await sheet.waitFor({ state: "detached" });

          // hy4-turbo: a list price, no offer; the boxes where they were
          await open(LISTED);
          assert.equal(await sheet.locator(".price-like").count(), 0);
          await shot("listed");
          const n = await measure(p);
          apart(n, `${engine} ${lang} ${width} listed`);
          boxes(n, `${engine} ${lang} ${width} listed`);
          assert.deepEqual(n.parts.map((x) => [Math.round(x.field.l), Math.round(x.field.r)]), at, "the boxes are where they are with the offer");
          await sheet.locator("input").first().press("Escape");

          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
