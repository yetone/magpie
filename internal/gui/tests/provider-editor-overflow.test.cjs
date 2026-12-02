// #8121: a desktop provider editor must show every word and keep its
// fields inside the scrolling body, including German at 420px
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { provPrefsProviders, inEditor } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const NAMES = { codex: "Codex", claude: "Claude Code", "agy-cli": "Antigravity CLI" };

function serve(lang, web) {
  // Verdana, a wide interface font macOS and Windows install, picked as the
  // interface font, cramps the labels as the report's Linux desktop did
  const uiFont = { family: "Verdana", name: "Verdana", weight: 400, style: "normal", stretch: 100 };
  const settings = { theme: "light", lang, guideHidden: true, uiFont, codexUsers: ["ann@example.test"], claudeUsers: ["ann@example.test"] };
  const providers = provPrefsProviders(Object.keys(NAMES), NAMES);
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web, uiFont })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(t, engine, lang, width, web = false) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  await page.addInitScript(() => Object.defineProperty(navigator, "platform", { get: () => "Linux x86_64" }));
  const errors = [];
  page.on("pageerror", (e) => {
    if (engine === "webkit" && /due to access control checks/.test(e.message)) return;
    // WebKit under load reports a ResizeObserver loop as a page error (#8283)
    if (engine === "webkit" && e.message === "ResizeObserver loop completed with undelivered notifications.") return;
    errors.push(e.message);
  });
  await page.route("**/*", serve(lang, web));
  return { page, errors };
}

async function editor(page, id) {
  await page.goto(`http://magpie.test/?view=providers&edit=${id}`);
  const advanced = page.locator(".editor details.advanced");
  await advanced.waitFor();
  if (!(await advanced.evaluate((d) => d.open))) {
    await inEditor(page, advanced.locator(":scope > summary"));
    await advanced.locator(":scope > summary").click();
  }
  await page.waitForFunction(() => !document.querySelector("#modal").getAnimations({ subtree: true })
    .some((a) => a.playState === "running" && a.effect?.getComputedTiming().endTime !== Infinity));
}

async function screenshot(page, name) {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${width} ${lang}: desktop provider preference names wrap inside their column`, async (t) => {
      const { page, errors } = await open(t, engine, lang, width);
      await editor(page, "codex");
      const row = page.locator(".editor #codexResetDaysRow"), name = row.locator(".name");
      // Reach the row, rather than requiring its name's centre to be a
      // click target: #8104 independently guards the day pair beside it
      await inEditor(page, row);
      const cut = await name.evaluate((e) => {
        const b = e.getBoundingClientRect(), walker = document.createTreeWalker(e, NodeFilter.SHOW_TEXT), outside = [];
        while (walker.nextNode()) {
          const node = walker.currentNode;
          for (let i = 0; i < node.length; i++) {
            const r = document.createRange();
            r.setStart(node, i); r.setEnd(node, i + 1);
            const box = r.getBoundingClientRect();
            if (box.right > b.right + 1 || box.left < b.left - 1) outside.push(node.data[i]);
          }
        }
        return { outside: outside.join(""), width: b.width, text: e.textContent };
      });
      await screenshot(page, `${engine}-${width}-${lang}-provider-name`);
      assert.equal(cut.outside, "", `every character fits its name, without ellipsis: ${JSON.stringify(cut)}`);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${width} ${lang}: desktop provider fields never scroll sideways`, async (t) => {
      const { page, errors } = await open(t, engine, lang, width);
      for (const id of Object.keys(NAMES)) {
        await editor(page, id);
        const tick = page.locator(".editor label.tick.count-free");
        await inEditor(page, tick);
        const body = page.locator(".editor > .ebody");
        const r = await tick.boundingBox();
        await page.mouse.move(r.x + r.width / 2, r.y + r.height / 2);
        await page.mouse.wheel(240, 0);
        await page.waitForTimeout(100);
        const bounds = await tick.evaluate((e) => {
          const body = e.closest(".ebody"), b = body.getBoundingClientRect(), text = document.createRange();
          text.selectNodeContents(e.querySelector("span"));
          const r = text.getBoundingClientRect();
          return { client: body.clientWidth, scroll: body.scrollWidth, left: body.scrollLeft, right: r.right, edge: b.left + body.clientWidth };
        });
        if (id === "codex") await screenshot(page, `${engine}-${width}-${lang}-provider-free`);
        assert.ok(bounds.scroll <= bounds.client + 1, `${id}'s editor has no horizontal overflow: ${JSON.stringify(bounds)}`);
        assert.equal(bounds.left, 0, `${id}'s horizontal wheel cannot move its fields`);
        assert.ok(bounds.right <= bounds.edge + 1, `${id}'s whole tick label stays in the body`);
        const input = tick.locator("input");
        await input.check();
        assert.equal(await input.isChecked(), true, "the wrapped label's tick is usable");
        assert.equal(await body.evaluate((e) => e.scrollLeft), 0, "pressing the tick does not pan the editor");
      }
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine} 420 de: web provider fields keep their narrow layout`, async (t) => {
    const { page, errors } = await open(t, engine, "de", 420, true);
    await editor(page, "codex");
    const tick = page.locator(".editor label.tick.count-free");
    await inEditor(page, tick);
    assert.equal(await tick.evaluate((e) => { const b = e.closest(".ebody"); return b.scrollWidth <= b.clientWidth + 1; }), true);
    await tick.locator("input").check();
    assert.deepEqual(errors, []);
  });
}
