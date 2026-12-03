// Run with Node's test runner and Playwright on the module path; see README.md.
// jwaitq on Discord (这个模型设置的内嵌式列表UI感觉不好用…可以改成弹窗的吗…
// 右键模型这里加一个模型设置的选项): a provider's Model settings opens in a
// sheet of its own over its editor, the editor still and dimmed under it,
// the focus in it and given back to what opened it. A model chip's
// right-click has Model settings…, which opens the sheet on that model
// alone, its search saying its id; a changed search widens it again. What
// is typed there stays in the editor's draft once the sheet closes, even a
// field left mid-typing by Done, and the editor's Save sends it. Escape,
// Done and a click beside it close the sheet and never the editor; an
// Escape in a field being typed in puts back what it had and leaves the
// sheet open, as a field's Escape did. It comes in on the
// strong ease-out, under 300ms, and leaves faster; with reduced motion it
// only fades. Both engines, every language, wide and phone-narrow; no
// native select, no coloured left border.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function serve(lang, posts) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const models = Array.from({ length: 8 }, (_, i) => ({ id: `sol-${i}-preview`, name: `Sol ${i}`, on: true, efforts: [], images: false }));
  const provider = { id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example/v1", responses: "", anthropic: "", models, agents: [], key: { set: true, masked: "sk-…1234" }, ready: true };
  const providers = { providers: [provider], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } };
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ models: [], pools: [], groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname.startsWith("/api/provider/")) {
      posts.push({ path: url.pathname, body: req.postDataJSON() });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

const EASE = "cubic-bezier(0.23, 1, 0.32, 1)";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [900, 420]) {
      test(`${engine} ${lang} ${width}: Model settings opens in its own sheet, a chip's right-click on its model`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        const calm = width === 420;
        const page = await (await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: calm ? "reduce" : "no-preference" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        const say = (k) => page.evaluate(([l, k]) => (l === "en" ? k : I18N[l][k]), [lang, k]);
        const w = { names: await say("Model settings"), menu: await say("Model settings…"), done: await say("Done"), save: await say("Save") };
        for (const [k, v] of Object.entries(w)) assert.ok(v, `${k} is said in ${lang}`);
        if (lang !== "en") assert.notEqual(w.menu, "Model settings…");

        await page.locator('.row.provider[data-id="relay"]').click();
        const rename = page.locator(".mfoot button", { hasText: w.names });
        await rename.waitFor();
        const sheet = page.locator("#modal .msheet");
        const card = sheet.locator(".mnames");
        const rows = card.locator(":scope > .mname:not([hidden])");
        const editorInert = () => page.evaluate(() => !!document.querySelector("#modal .editor .ehead")?.closest("[inert]"));
        const open = () => page.locator("#modal:not([hidden]) .editor").count();
        assert.equal(await sheet.count(), 0, "the editor opens without it");
        const leave = await page.locator("#modal .ed-cancel").textContent();

        // the button: the sheet with every model, the editor inert under it.
        // Its motion is kept as it starts, as a loaded machine can finish it
        // before it is read
        await page.evaluate(() => {
          const animate = Element.prototype.animate;
          window.sheetMotion = [];
          Element.prototype.animate = function (...a) {
            const m = animate.apply(this, a);
            if (this.closest(".msheet")) sheetMotion.push(m);
            return m;
          };
        });
        await rename.click();
        await card.waitFor();
        const motion = await page.evaluate(() => sheetMotion.map((a) => {
          const k = a.effect.getKeyframes(), tm = a.effect.getTiming();
          return { transform: k.some((f) => f.transform), easing: tm.easing, duration: tm.duration };
        }));
        assert.ok(motion.length, "it comes in");
        for (const m of motion) {
          assert.equal(m.easing, EASE);
          assert.ok(m.duration > 0 && m.duration < 300, `${m.duration}ms`);
        }
        assert.equal(motion.some((m) => m.transform), !calm, calm ? "reduced motion only fades" : "it rises into place");
        assert.equal(await sheet.locator("[role=dialog]").getAttribute("aria-labelledby"), "msheetTitle");
        assert.equal((await card.locator(".mnhead b").textContent()).trim(), w.names);
        assert.equal(await rows.count(), 8);
        assert.ok(await editorInert(), "the editor is inert under it");
        assert.equal(await page.evaluate(() => !!document.activeElement?.closest(".msheet")), true, "the focus is in it");
        // over the whole window, the card within it
        const [box, view] = await Promise.all([sheet.boundingBox(), page.evaluate(() => [innerWidth, innerHeight])]);
        assert.ok(box.x <= 0 && box.y <= 0 && box.width >= view[0] - 1 && box.height >= view[1] - 1, JSON.stringify(box));
        const cb = await card.boundingBox();
        assert.ok(cb.x >= 0 && cb.x + cb.width <= view[0] && cb.y >= 0 && cb.y + cb.height <= view[1], JSON.stringify(cb));
        const done = card.locator(".mnhead button", { hasText: w.done });
        const db = await done.boundingBox();
        assert.ok(db.x + db.width <= view[0], "Done is in the window");
        assert.equal(await card.evaluate((e) => getComputedStyle(e).borderLeftStyle), "none");
        assert.equal(await page.locator("#modal select, .msheet select").count(), 0);
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-model-sheet.png`) });

        // Escape closes the sheet alone, the focus back on the button
        await page.keyboard.press("Escape");
        await sheet.waitFor({ state: "detached" });
        assert.equal(await open(), 1, "Escape left the editor open");
        assert.equal(await editorInert(), false);
        assert.equal(await page.evaluate(() => document.activeElement?.textContent), w.names);
        assert.equal(await page.locator("#modal .ed-cancel").textContent(), leave, "opening it alone is not an edit");

        // a chip's right-click: the sheet on that model alone
        const chip = (n) => page.locator(".mchip", { hasText: `Sol ${n}` }).first();
        const viaMenu = async (n) => {
          await chip(n).click({ button: "right" });
          await page.locator(".row-menu .rm-item", { hasText: w.menu }).click();
          await card.waitFor();
        };
        await viaMenu(3);
        assert.equal(await rows.count(), 1);
        assert.equal(await rows.locator(".mwho code").textContent(), "sol-3-preview");
        assert.equal(await card.locator(".mfind").inputValue(), "sol-3-preview");
        assert.equal(await page.evaluate(() => document.activeElement === document.querySelector(".msheet .mname:not([hidden]) .mwho input")), true, "its name field has the focus");
        // a name typed and left as it is: Done keeps it in the draft
        await rows.locator(".mwho input").fill("My Sol");
        await done.click();
        await sheet.waitFor({ state: "detached" });
        assert.equal(await open(), 1);
        assert.equal(await page.evaluate(() => document.activeElement?.closest(".mchip")?.textContent.includes("Sol 3")), true, "the focus is back on the chip");

        // its search widened: every model again
        await viaMenu(5);
        assert.equal(await rows.count(), 1);
        await card.locator(".mfind").fill("");
        assert.equal(await rows.count(), 8);
        // a click beside it closes it, not the editor
        await page.mouse.click(4, view[1] - 4);
        await sheet.waitFor({ state: "detached" });
        assert.equal(await open(), 1, "a click beside it left the editor open");

        // an Escape in a field puts back what was typed there, the sheet
        // still open; the next closes it
        await viaMenu(1);
        await rows.locator(".mwho input").fill("Nope");
        await page.keyboard.press("Escape");
        assert.equal(await rows.locator(".mwho input").inputValue(), "");
        assert.equal(await sheet.count(), 1, "the first Escape only put the field back");
        assert.equal(await page.evaluate(() => !!document.activeElement?.closest(".msheet")), true, "the focus stays in it");
        await page.keyboard.press("Escape");
        await sheet.waitFor({ state: "detached" });
        assert.equal(await open(), 1, "Escape left the editor open");

        // the button opens every model again, the name kept in it
        await rename.click();
        await card.waitFor();
        assert.equal(await rows.count(), 8);
        assert.equal(await card.locator(".mname", { has: page.locator("code", { hasText: "sol-3-preview" }) }).locator(".mwho input").inputValue(), "My Sol");
        await done.click();
        await sheet.waitFor({ state: "detached" });

        assert.deepEqual(posts, [], "nothing is sent before the Save");
        await page.getByRole("button", { name: w.save, exact: true }).click();
        await page.waitForFunction(() => document.querySelector("#modal").hidden);
        assert.deepEqual(posts.map((p) => p.path), ["/api/provider/save"]);
        const prefs = posts[0].body.modelPrefs || {};
        assert.equal(prefs["sol-3-preview"]?.name, "My Sol");
        assert.equal(prefs["sol-1-preview"]?.name, undefined, "the Escaped name isn't sent");
        assert.deepEqual(errors, []);
      });
    }
  }
}
