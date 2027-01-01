// #8121: a desktop provider editor must show every word and keep its
// fields inside the scrolling body, including German at 420px
// #10361: a custom provider's form keeps every row inside it too, on a phone
// and in a small window, Advanced shut and open, before and after Detect
// APIs' answers; its field for a model to try stays wide enough to read.
// So does a saved provider's, a long model id and account name in its answers
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { provPrefsProviders, inEditor, recordNavigationErrors, openAdd } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const NAMES = { codex: "Codex", claude: "Claude Code", "agy-cli": "Antigravity CLI" };
const LONG = "accounts/fireworks/models/llama-v3p1-405b-instruct-long-context";
// saved: a preset's shows Endpoints with Test, one of the user's own Detect APIs
const relay = (id, preset) => ({ id, name: id, preset, icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: preset ? "https://relay.example.com" : "", catalog: "",
  agents: [], fallback: [], headers: {}, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", key: { set: true, masked: "sk-…one" },
  models: [{ id: LONG, name: "", on: true }, { id: "m-b", name: "", on: true }] });

function serve(lang, web) {
  // Verdana, a wide interface font macOS and Windows install, picked as the
  // interface font, cramps the labels as the report's Linux desktop did
  const uiFont = { family: "Verdana", name: "Verdana", weight: 400, style: "normal", stretch: 100 };
  const settings = { theme: "light", lang, guideHidden: true, uiFont, codexUsers: ["ann@example.test"], claudeUsers: ["ann@example.test"] };
  const providers = provPrefsProviders(Object.keys(NAMES), NAMES);
  providers.providers.push(relay("own", ""), relay("listed", "listed"));
  providers.presets.push({ id: "listed", name: "Listed", icon: "generic", chat: "https://relay.example.com/v1", added: true });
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
    if (url.pathname === "/api/provider/test") return json({ results: [{ protocol: "chat", ok: true, ms: 1240, model: LONG, account: "someone.with.a.long.name@example-company.com" }, { protocol: "anthropic", ok: false, status: 404, error: "model_not_found: The model does not exist or you do not have access to it" }] });
    if (url.pathname === "/api/provider/detect") {
      const { detectModels = ["m-a"] } = route.request().postDataJSON();
      const models = detectModels.map((model) => ({ model, results: ["chat", "responses", "anthropic", "gemini"].map((protocol) => ({ protocol, model, base: "https://relay.example.com/v1", ...(protocol === "chat" ? { ok: true, ms: 140 } : { ok: false, status: 404, error: "this group does not serve the model asked for" }) })) }));
      return json({ results: models[0].results, models });
    }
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
  recordNavigationErrors(page, engine, errors, (e) => {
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
        // Requests in a window wraps on a narrow window: on one line its number
        // was squeezed to 20px, and ja and de ran past the edge all the same
        const number = await page.locator(".editor .window-limit .window-requests").evaluate((e) => e.getBoundingClientRect().width);
        assert.ok(number >= 79, `${id}'s number of requests is ${number}px wide`);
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

  // what is drawn past the form's right edge, and whether the form scrolls to it
  const past = (page) => page.evaluate(() => {
    const b = document.querySelector("#modal .ebody"), edge = b.getBoundingClientRect().left + b.clientWidth;
    const out = [...b.querySelectorAll("*")].filter((e) => !e.closest("svg") && e.checkVisibility() && e.getBoundingClientRect().width && e.getBoundingClientRect().right > edge + 0.5)
      .map((e) => `${e.tagName.toLowerCase()}.${e.className} by ${(e.getBoundingClientRect().right - edge).toFixed(1)}`);
    return { scrolls: b.scrollWidth - b.clientWidth, out };
  });
  const SMALL = [[true, 320], [true, 360], [true, 390], [false, 360], [false, 420], [false, 560], [false, 900]];
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const [web, width] of SMALL) {
    test(`${engine} ${web ? "phone" : "window"} ${width} ${lang}: a custom provider's form keeps its rows inside`, async (t) => {
      const { page, errors } = await open(t, engine, lang, width, web);
      await page.goto("http://magpie.test/?view=providers");
      await openAdd(page);
      await page.locator("#addSheet .row-head .custom").click();
      const row = page.locator(".editor.new .detect .detect-row");
      await row.waitFor();
      assert.deepEqual(await past(page), { scrolls: 0, out: [] }, "the form as it opens");
      const at = await row.evaluate((r) => ({ field: r.querySelector(".detect-model").getBoundingClientRect().width, lines: new Set([...r.children].map((e) => { const b = e.getBoundingClientRect(); return Math.round((b.top + b.height / 2) / 8); })).size }));
      assert(at.field >= 110, `the model to try is ${at.field}px wide`);
      if (width === 900) assert.equal(at.lines, 1, "a row with room for it stays one line");
      // the window is never under 560 wide: narrower, only the form as it opens is held to it
      if (!web && width < 560) return assert.deepEqual(errors, []);
      const ed = page.locator(".editor.new");
      await ed.locator('input[type="url"][placeholder="https://…/v1"]').first().fill("https://relay.example.com/v1");
      await ed.locator(".add-models .detect-row input").fill("m-a, m-b");
      await ed.locator(".detect .detect-each").click();
      await ed.locator(".detect-out .detect-grid").waitFor();
      assert.equal(await ed.locator(".detect-out .ep .copy").count(), 3, "a refusal has its copy button");
      await screenshot(page, `${engine}-${web ? "phone" : "window"}-${width}-${lang}-custom-answers`);
      assert.deepEqual(await past(page), { scrolls: 0, out: [] }, "with the answers shown");
      await page.locator(".editor.new details").evaluateAll((all) => { for (const d of all) d.open = true; });
      await page.locator(".editor.new textarea.words").first().waitFor();
      await page.locator(".editor.new .pass-errors").waitFor();
      await screenshot(page, `${engine}-${web ? "phone" : "window"}-${width}-${lang}-custom-form`);
      assert.deepEqual(await past(page), { scrolls: 0, out: [] }, "with Advanced open");
      assert.deepEqual(errors, []);
    });
  }

  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const [web, width] of [[true, 320], [true, 360], [false, 560], [false, 900]]) {
    test(`${engine} ${web ? "phone" : "window"} ${width} ${lang}: a saved provider's form keeps its answers inside`, async (t) => {
      const { page, errors } = await open(t, engine, lang, width, web);
      const ed = page.locator("#modal .editor");
      // squeezed is a tick or cross an answer's words left no room for
      const squeezed = () => ed.locator(".ep .res > svg").evaluateAll((all) => all.map((e) => e.getBoundingClientRect().width).filter((w) => w < 9.5));
      await page.goto("http://magpie.test/?view=providers&edit=listed");
      await ed.locator(".eps:not(.detect-out) .ep").first().waitFor();
      assert.deepEqual(await past(page), { scrolls: 0, out: [] }, "a preset's form as it opens");
      const run = ed.locator(".eps button[data-tests]");
      await inEditor(page, run);
      await run.click();
      await ed.locator(".eps:not(.detect-out) .res.bad").waitFor();
      await screenshot(page, `${engine}-${web ? "phone" : "window"}-${width}-${lang}-saved-test`);
      assert.deepEqual(await past(page), { scrolls: 0, out: [] }, "with Test's answers");
      const answered = ed.locator(".eps:not(.detect-out) .res.ok");
      assert.equal((await answered.getAttribute("title")).split("\n")[0], await answered.locator("span").textContent(), "cut short, its words are whole in the tooltip");
      assert.deepEqual(await squeezed(), []);

      await page.goto("http://magpie.test/?view=providers&edit=own");
      await ed.locator(".detect-model").waitFor();
      await ed.locator(".detect-model").fill(LONG);
      const detect = ed.locator(".detect .detect-row button").first();
      await inEditor(page, detect);
      await detect.click();
      const only = ed.locator(".detect-acts .pick-api");
      await only.waitFor();
      await screenshot(page, `${engine}-${web ? "phone" : "window"}-${width}-${lang}-saved-detect`);
      assert.deepEqual(await past(page), { scrolls: 0, out: [] }, "with Detect APIs' answers");
      assert((await only.textContent()).includes(LONG));
      assert.equal(await only.evaluate((e) => e.scrollWidth <= e.clientWidth && e.scrollHeight <= e.clientHeight), true, "the button holds its words");
      assert.deepEqual(await squeezed(), []);
      assert.deepEqual(errors, []);
    });
  }
}
