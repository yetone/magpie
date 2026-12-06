// Run with Node's test runner and Playwright on the module path; see README.md.
// jwaitq on Discord (这个模型配置弹窗没有视觉居中…特别是右键具体模型的模型设置
// 出来的弹窗): a provider's Model settings sheet stands in the middle of
// what the veil covers, from its Model settings button and from a model's
// right-click, in the Windows, Linux and Mac apps and in a browser, at the
// report's two window sizes and phone-narrow. A tall one is as far from the
// foot as from the top and scrolls inside. A model's right-click shows that
// model alone, with no search, and no field has the focus. Once the reader
// types in it, its top stays where it was while the search narrows it; a
// resized window centres it again. Both engines, every language.
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function serve(lang, web) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "dark" } };
  const models = Array.from({ length: 8 }, (_, i) => ({ id: `sol-${i}-preview`, name: `Sol ${i}`, on: true, efforts: [], images: false }));
  const provider = { id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example/v1", responses: "", anthropic: "", models, agents: [], key: { set: true, masked: "sk-…1234" }, ready: true };
  const providers = { providers: [provider], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "dark", web })};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ models: [], pools: [], groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// the report's windows (Windows at 150%), and a phone's
const SIZES = [[1049, 997], [897, 998], [420, 820]];
const APPS = [["Win32", false], ["Linux x86_64", false], ["MacIntel", false], ["MacIntel", true]];

// where the card is, and the box the veil covers (the window; the Mac
// app's begins under its bar), both still
const measure = (page) => page.evaluate(() => {
  const s = document.querySelector(".msheet"), c = s.firstElementChild, m = document.querySelector("#modal");
  const b = c.getBoundingClientRect(), v = m.getBoundingClientRect();
  return { top: b.top, bottom: b.bottom, left: b.left, right: b.right, vTop: v.top, vBottom: v.bottom, vLeft: v.left, vRight: v.right,
    scrolls: c.scrollHeight > c.clientHeight + 1, moving: c.getAnimations().length + s.getAnimations().length };
});
const settle = async (page) => {
  await page.waitForFunction(() => {
    const s = document.querySelector(".msheet");
    return s && !s.closing && !s.getAnimations({ subtree: true }).some((a) => a.playState === "running");
  });
  return measure(page);
};
const centred = (b, what) => {
  const dx = (b.left + b.right) / 2 - (b.vLeft + b.vRight) / 2, dy = (b.top + b.bottom) / 2 - (b.vTop + b.vBottom) / 2;
  assert.ok(Math.abs(dx) <= 2, `${what}: ${dx.toFixed(1)}px right of the middle ${JSON.stringify(b)}`);
  assert.ok(Math.abs(dy) <= 2, `${what}: ${dy.toFixed(1)}px below the middle ${JSON.stringify(b)}`);
  assert.ok(b.top >= b.vTop && b.bottom <= b.vBottom && b.left >= b.vLeft && b.right <= b.vRight, `${what}: within the window ${JSON.stringify(b)}`);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [platform, web] of APPS) {
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      test(`${engine} ${platform} ${web ? "web" : "app"} ${lang}: Model settings' sheet stands in the middle of the window`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        for (const [width, height] of SIZES) {
          const ctx = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 1.5 });
          const page = await ctx.newPage();
          page.setDefaultTimeout(8000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => {
            if (engine === "webkit" && e.message === "ResizeObserver loop completed with undelivered notifications.") return;
            errors.push(e.message);
          });
          await page.addInitScript((p) => Object.defineProperty(navigator, "platform", { get: () => p }), platform);
          await page.route("**/*", serve(lang, web));
          await page.goto("http://magpie.test/?view=providers");
          const say = (k) => page.evaluate(([l, k]) => (l === "en" ? k : I18N[l][k]), [lang, k]);
          const w = { names: await say("Model settings"), menu: await say("Model settings…") };
          const at = `${width}x${height}`;
          await page.locator('.row.provider[data-id="relay"]').click();
          const button = page.locator(".mfoot button", { hasText: w.names });
          await button.waitFor();
          const sheet = page.locator("#modal .msheet");
          const card = sheet.locator(".mnames");
          const rows = card.locator(":scope > .mname:not([hidden])");

          // the button: every model, taller than the window, as far from
          // its foot as from its top, scrolling inside
          await button.click();
          await card.waitFor();
          let b = await settle(page);
          centred(b, `${at} the button's`);
          assert.ok(b.scrolls, `${at}: the tall card scrolls inside`);
          assert.ok(Math.abs((b.top - b.vTop) - (b.vBottom - b.bottom)) <= 2, `${at}: even margins ${JSON.stringify(b)}`);
          if (process.env.ARTIFACT_DIR && lang === "zh") await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${platform.split(" ")[0]}-${web ? "web" : "app"}-${width}-button.png`) });
          // typed in, its top stays as the search narrows it
          const find = card.locator(".mfind");
          assert.equal(await page.evaluate(() => document.activeElement?.matches(".msheet .mfind")), true, "the search has the focus");
          await find.pressSequentially("sol-3");
          assert.equal(await rows.count(), 1);
          let n = await settle(page);
          assert.ok(Math.abs(n.top - b.top) <= 1, `${at}: its top stayed as the search narrowed it (${b.top} → ${n.top})`);
          assert.ok(n.bottom < b.bottom - 100, `${at}: it is shorter`);
          // a resized window centres it again
          await page.setViewportSize({ width: width + 40, height: height - 60 });
          await page.waitForFunction(() => !document.querySelector(".msheet").classList.contains("held"));
          centred(await settle(page), `${at} resized`);
          await page.setViewportSize({ width, height });
          await page.keyboard.press("Escape"); // the search's text
          await page.keyboard.press("Escape");
          await sheet.waitFor({ state: "detached" });

          // a model's right-click: that model alone, short, in the middle,
          // no search, no field focused
          await page.locator(".mchip", { hasText: "Sol 3" }).first().click({ button: "right" });
          await page.locator(".row-menu .rm-item", { hasText: w.menu }).click();
          await card.waitFor();
          b = await settle(page);
          centred(b, `${at} the right-click's`);
          assert.equal(await rows.count(), 1);
          assert.equal(await rows.locator(".mwho code").textContent(), "sol-3-preview");
          assert.equal(await card.locator(".mfind").count(), 0, "no search for one model");
          assert.equal(await page.evaluate(() => document.activeElement === document.querySelector(".msheet .mnames")), true, "the card has the focus, no field");
          if (process.env.ARTIFACT_DIR && lang === "zh") await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${platform.split(" ")[0]}-${web ? "web" : "app"}-${width}-menu.png`) });
          // Tab goes on into it
          await page.keyboard.press("Tab");
          assert.equal(await page.evaluate(() => { const a = document.activeElement, c = document.querySelector(".msheet .mnames"); return a !== c && c.contains(a); }), true, "Tab goes on into the card");
          await page.keyboard.press("Escape");
          await sheet.waitFor({ state: "detached" });
          assert.deepEqual(errors, []);
          await ctx.close();
        }
      });
    }
  }
}
