// Run with Node's test runner and Playwright on the module path; see README.md.
// CattenLinger on X (KDE, Wayland, WebKitGTK): "編輯供應商相關條目時，介面會
// 隨着鍵盤輸入不斷往上跳動". His recording: Copilot's editor scrolled to its
// foot, the proxy address being typed in, and the fields jumping up by
// steps while he typed, his pointer still.
// The field typed in stays where the reader left it: a scroll no one asked
// for is put back, and a redraw of the editor, drawn short until its rows
// come in, leaves it where it was. WebKitGTK has no scroll anchoring to put
// a redraw's scroll back, so the page here has none either
// (overflow-anchor: none). The reader's own wheel still scrolls the fields,
// and Tab still moves on. In every language, the window's size and a
// phone's browser, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_GUI_ASSETS || path.resolve(__dirname, "../assets"));
const copilot = {
  id: "copilot", name: "Copilot", icon: "githubcopilot", chat: "", responses: "", anthropic: "", catalog: "", host: "github.com",
  models: [{ id: "gpt-5", name: "GPT-5", on: true }, { id: "claude-sonnet-4.5", name: "Claude Sonnet 4.5", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "copilot", agentName: "Copilot", user: "LatenLinger", plan: "PRO", logins: [{ user: "LatenLinger", plan: "PRO", active: true, on: true }] },
  proxy: "http://10.0.20.1:7890", takesLimitRestOff: true, takesPassErrors: true,
};
const serve = (lang, web) => async (route) => {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"dark",web:${web}};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "dark" } });
  if (url.pathname === "/api/providers") return json({ providers: [copilot], presets: [], excluded: [], gateway: { running: true, window: true } });
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
};
// his window (655x771 at 110%), and a phone's browser
const sizes = [[false, 655, 771], [true, 390, 760]];
const langs = (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",");
const field = "#modal input.proxy-url";
// the field's top, every frame from here until read
const watch = (page) => page.evaluate((sel) => {
  window.__tops = [];
  const tick = () => { const f = document.querySelector(sel); if (f) window.__tops.push(f.getBoundingClientRect().top); window.__raf = requestAnimationFrame(tick); };
  tick();
}, field);
const seen = (page) => page.evaluate(() => { cancelAnimationFrame(window.__raf); return window.__tops; });
const farthest = (tops, from) => Math.max(...tops.map((y) => Math.abs(y - from)));

for (const [engine, browserType] of [["chromium", chromium], ["webkit", webkit]]) {
  if (process.env.BROWSER && process.env.BROWSER !== engine) continue;
  test(engine + ": the field typed in stays where the reader left it", async (t) => {
    const browser = await browserType.launch();
    t.after(() => browser.close());
    for (const [web, width, height] of sizes) for (const lang of langs) {
      const at = `${lang} ${web ? "web " : ""}${width}x${height}`;
      const context = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
      const page = await context.newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.addInitScript(() => document.addEventListener("DOMContentLoaded", () => {
        const s = document.createElement("style");
        s.textContent = "* { overflow-anchor: none !important; }";
        document.head.append(s);
      }));
      await page.route("**/*", serve(lang, web));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Copilot" }).first().click();
      await page.locator("#modal .editor .ebody").waitFor();
      await page.waitForTimeout(700);
      const adv = page.locator("#modal .editor details.advanced");
      if (!(await adv.evaluate((d) => d.open))) { await adv.locator(":scope > summary").click(); await page.waitForTimeout(500); }
      // scrolled to the foot, as he had it
      const body = page.locator("#modal .editor .ebody");
      const bb = await body.boundingBox();
      await page.mouse.move(bb.x + bb.width / 2, bb.y + bb.height / 2);
      for (let i = 0; i < 12; i++) await page.mouse.wheel(0, 400);
      await page.waitForFunction(() => { const b = document.querySelector("#modal .ebody"); return b.scrollHeight - b.clientHeight - b.scrollTop < 1; }, null, { timeout: 3000 });
      await page.waitForTimeout(700);
      const fb = await page.locator(field).boundingBox();
      assert.ok(fb.y > bb.y && fb.y + fb.height < bb.y + bb.height, `${engine} ${at}: the proxy field is in sight at the foot`);
      await page.mouse.click(fb.x + fb.width - 10, fb.y + fb.height / 2);
      await page.waitForTimeout(300);
      const y0 = await page.locator(field).evaluate((f) => f.getBoundingClientRect().top);

      // typing, and a scroll no one asked for between the keys
      await watch(page);
      await page.keyboard.press("End");
      await page.keyboard.type("0");
      await body.evaluate((b) => { b.scrollTop -= 120; });
      await page.waitForTimeout(150);
      await page.keyboard.press("Backspace");
      await body.evaluate((b) => { b.scrollTop -= 40; });
      await page.waitForTimeout(250);
      const stray = await page.locator(field).evaluate((f) => f.getBoundingClientRect().top);
      await seen(page);
      assert.ok(Math.abs(stray - y0) <= 1, `${engine} ${at}: a scroll no one asked for was put back (${y0} → ${stray})`);

      // the editor drawn again while typed in, its rows coming in after
      for (let i = 0; i < 3; i++) {
        await watch(page);
        await page.evaluate(() => renderProviders());
        await page.waitForTimeout(450);
        const tops = await seen(page);
        assert.ok(farthest(tops.slice(-3), y0) <= 1, `${engine} ${at}: drawn again (${i + 1}), the field stayed (${y0} → ${tops.at(-1)})`);
        assert.equal(await page.evaluate(() => document.activeElement?.matches("input.proxy-url")), true, `${engine} ${at}: the field kept the focus`);
      }
      await page.keyboard.type("1");
      assert.equal(await page.locator(field).inputValue(), "http://10.0.20.1:78901", `${engine} ${at}: what was typed is in the field`);

      // the reader's own wheel scrolls the fields, and they stay scrolled
      const before = await body.evaluate((b) => b.scrollTop);
      await page.mouse.move(bb.x + bb.width / 2, bb.y + bb.height / 2);
      await page.mouse.wheel(0, -240);
      await page.waitForFunction((w) => document.querySelector("#modal .ebody").scrollTop < w - 50, before, { timeout: 2000 });
      await page.waitForTimeout(900);
      const after = await body.evaluate((b) => b.scrollTop);
      assert.ok(after < before - 50, `${engine} ${at}: the wheel scrolled the fields (${before} → ${after})`);
      // Tab moves on, to the field under it
      await page.keyboard.press("Tab");
      assert.equal(await page.evaluate(() => document.activeElement?.matches("input.proxy-url")), false, `${engine} ${at}: Tab moved the focus on`);
      assert.deepEqual(errors, [], `${engine} ${at}: page errors`);
      await context.close();
    }
  });
}
