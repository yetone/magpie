// Run with Node's test runner and Playwright on the module path; see README.md.
// A profile's name being typed, in "＋ Save current"'s field or a profile's
// Rename, stays while the panel or window is put away and comes back
// (gpt666666 on X: a click in the browser put the tray panel away, and
// what was half typed was gone). The window losing focus kept the field
// only to close it 100 ms later, and the panel shown again read the state
// afresh, which drew the profiles without it. Here the page's focus goes
// (document.hasFocus false, the field's blur), the page is hidden and shown
// as magpie does it (magpieWindowVisibility), the state is read again and
// the focus comes back: the name is there, Enter saves or renames with it.
// A click elsewhere in the page still closes the field, and a save closes
// it. In the panel and the window, both engines, every language. No
// backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = ["model-a", "model-b"].map((m) => ({ value: m, label: m }));
const agent = (id) => ({ id, name: id, path: "/test/" + id, fields: [{ key: "model", label: "model", value: "model-a", options: models }] });

function server(lang, calls) {
  let profiles = [{ name: "work", summary: "" }];
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const state = () => ({ agents: [agent("codex"), agent("claude")], profiles, settings: { lang, theme: "light" } });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") { calls.push("state"); return route.fulfill({ json: state() }); }
    if (url.pathname === "/api/profile/save") {
      const { name } = req.postDataJSON();
      calls.push("save " + name);
      profiles = [...profiles, { name, summary: "" }].sort((a, b) => (a.name < b.name ? -1 : 1));
      return route.fulfill({ json: state() });
    }
    if (url.pathname === "/api/profile/rename") {
      const { name, to } = req.postDataJSON();
      calls.push("rename " + name + " " + to);
      profiles = profiles.map((p) => (p.name === name ? { ...p, name: to } : p));
      return route.fulfill({ json: state() });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// away puts the page away as a click in another app does: the focus goes
// (the field's blur, with the document no longer focused), the page is
// hidden, then shown again, the state read afresh, and the focus is back.
async function away(page, calls) {
  const reads = calls.filter((c) => c === "state").length;
  await page.evaluate(() => {
    window.__focus = Document.prototype.hasFocus;
    Document.prototype.hasFocus = () => false;
    document.activeElement?.dispatchEvent(new FocusEvent("blur"));
    dispatchEvent(new Event("blur"));
  });
  await page.waitForTimeout(250); // past the field's 100 ms
  await page.evaluate(() => window.magpieWindowVisibility(false));
  await page.waitForTimeout(100);
  await page.evaluate(() => { window.magpieWindowVisibility(true); Document.prototype.hasFocus = window.__focus; });
  for (let i = 0; i < 50 && calls.filter((c) => c === "state").length <= reads; i++) await page.waitForTimeout(100);
  await page.waitForTimeout(400);
  assert(calls.filter((c) => c === "state").length > reads, "the page shown again reads the state afresh");
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a profile name being typed outlasts the window put away", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(() => browser.close());

    for (const mode of ["panel", "window"]) {
      for (const [lang, width] of [["en", 440], ["zh", 360], ["zh-TW", 440], ["ja", 360], ["de", 440]]) {
        await t.test(`${mode} ${lang} ${width}px`, async () => {
          const calls = [];
          const page = await (await browser.newContext({ viewport: { width: mode === "panel" ? width : width + 400, height: 560 } })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, calls));
          await page.goto("http://magpie.test/" + (mode === "panel" ? "?mode=panel" : ""));
          await page.locator('#profiles .chip:has-text("work")').waitFor({ state: "attached" });
          if (mode === "panel") {
            await page.locator("#profBtn").click();
            await page.locator(".profiles.open").waitFor();
          }
          const button = page.locator("#save"), field = page.locator(".profiles > .chip-input");
          const add = await page.evaluate(() => t("＋ Save current")), save = await page.evaluate(() => t("Save"));

          // ＋ Save current, half a name, the window put away and back
          await button.click();
          await field.pressSequentially("half typ");
          await away(page, calls);
          assert.equal(await field.count(), 1, "the name field is still open");
          assert.equal(await field.inputValue(), "half typ", "with what was typed");
          assert.equal((await button.textContent()).trim(), save, "and the button saves");
          await field.focus();
          await field.press("End");
          await field.pressSequentially("ed");
          await field.press("Enter");
          await page.locator('#profiles .chip:has-text("half typed")').waitFor();
          assert(calls.includes("save half typed"), calls.join(", "));
          assert.equal(await field.count(), 0, "a save closes the field");
          assert.equal((await button.textContent()).trim(), add);

          // a click elsewhere in the page still closes it, typed or not
          await button.click();
          await field.pressSequentially("dropped");
          await page.locator(".profiles").click({ position: { x: 4, y: 4 } });
          await page.waitForTimeout(250);
          assert.equal(await field.count(), 0, "a click away closes the field");

          // Rename, half typed, the window put away and back
          await page.locator('#profiles .chip:has-text("work") > span').first().click(); // its name, not its ↻
          await page.locator(".prof-detail .pd-rename").click();
          const rename = page.locator(".pd-rename-input");
          await rename.waitFor();
          await rename.fill("work-ne");
          await away(page, calls);
          assert.equal(await rename.count(), 1, "the rename field is still open");
          assert.equal(await rename.inputValue(), "work-ne");
          await rename.focus();
          await rename.press("End");
          await rename.pressSequentially("w");
          await rename.press("Enter");
          await page.locator('#profiles .chip:has-text("work-new")').waitFor();
          assert(calls.includes("rename work work-new"), calls.join(", "));
          assert.deepEqual(errors, []);
          await page.context().close();
        });
      }
    }
  });
}
