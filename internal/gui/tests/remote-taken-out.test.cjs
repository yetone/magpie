// Run with Node's test runner and Playwright on the module path; see README.md.
// Blues on Discord: a skill taken from a Remote magpie and removed here
// came back only once "Use its skills and prompts" was turned off, saved,
// turned on and saved again. Under that switch, a saved Remote magpie's
// editor says what was removed here and offers Bring back
// (/api/provider/libraryback). Nothing shows when nothing was removed or
// the switch is off. Every language, both engines, at 947px and 420px.
// No backend; `MAGPIE_ASSETS` selects older assets to see it fail,
// `BROWSER`, `LANGS` and `WIDTHS` narrow a run, `ARTIFACT_DIR` keeps a
// screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");

const base = { name: "Office", icon: "magpie", preset: "remote-magpie", chat: "http://office/v1", responses: "http://office/v1", anthropic: "http://office",
  models: [{ id: "lib/m1", name: "Chat", on: true }], agents: [], key: { set: true, masked: "sk-…ab12" } };
const providers = [
  { ...base, id: "office", libraryShared: true, libraryTakenOut: ["pdf", "notes"], libraryTakenSets: 1 },
  { ...base, id: "home", name: "Home", libraryShared: true },
  { ...base, id: "lab", name: "Lab", libraryShared: false, libraryTakenOut: ["pdf"] },
];

function server(lang, asked) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"dark",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "dark" } });
    if (url.pathname === "/api/providers") return json({ providers, presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/provider/pushlook") return json({ state: "current" });
    if (url.pathname === "/api/provider/libraryback") {
      asked.push(req.postDataJSON());
      return json({ forgot: 3, takenOut: [], takenSets: 0 });
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [947, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a Remote magpie's editor brings back what was removed here", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of widths) {
      await t.test(`${lang} ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], asked = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, asked));
        await page.goto("http://magpie.test/?view=providers");
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
        const shot = async (name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator("#modal .editor").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `remote-taken-out-${engine}-${lang}-${width}-${name}.png`) });
        };
        const open = async (id) => {
          await page.locator(`#providers .row[data-id="${id}"]`).click();
          await page.locator(".editor label.library-shared").waitFor();
        };
        const close = async () => {
          await page.keyboard.press("Escape");
          await page.locator(".editor").waitFor({ state: "detached" });
        };

        // removed here: said under its switch, in the same ticks
        await open("office");
        const row = page.locator(".editor .taken-out");
        await row.waitFor();
        assert.equal(await row.locator(".hint").textContent(), await tr("Removed here: {names} and {n} prompt sets", { names: "pdf, notes", n: 1 }));
        const go = row.locator("button.taken-back");
        assert.equal(await go.textContent(), await tr("Bring back"));
        const place = await page.evaluate(() => {
          const sw = document.querySelector(".editor label.library-shared"), box = document.querySelector(".editor .taken-out");
          return { same: sw.parentElement === box.parentElement, after: sw.nextElementSibling === box,
            below: box.getBoundingClientRect().top >= sw.getBoundingClientRect().bottom - 1, right: box.getBoundingClientRect().right <= document.querySelector("#modal .editor").getBoundingClientRect().right + 1 };
        });
        assert.deepEqual(place, { same: true, after: true, below: true, right: true }, lang + " " + width + ": under its switch");
        await shot("removed");
        await go.click();
        await row.locator(".hint", { hasText: await tr("Brought back") }).waitFor();
        assert.deepEqual(asked, [{ id: "office" }]);
        assert.equal(await row.locator("button").count(), 0, "nothing left to bring back");
        await shot("back");
        assert.equal(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        await close();

        // nothing removed, or the switch off: no row
        for (const id of ["home", "lab"]) {
          await open(id);
          assert.equal(await page.locator(".editor .taken-out").count(), 0, id + ": a row with nothing to bring back");
          await close();
        }
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
