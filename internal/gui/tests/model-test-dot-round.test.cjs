// Run with Node's test runner and Playwright on the module path; see README.md.
// A model chip's test dot is a circle (CyberCaius on Discord: after
// Test models the dot by "1.0M" was an oval, 13x18 in his screenshot).
// 99be47a5f5 trimmed a chip's words to their capitals and gave the line
// back as padding (`.mchip > span`), which reached every span in the
// chip: the dot took that padding on its 6px and grew taller than wide,
// and the chip's badges ("1.0M", free, New) lost their line to the trim.
// In a provider's editor, after Test models (answered, failed, queued
// and still waiting), every dot is 6x6, the badges keep their 14px
// line, and the chip's name is still trimmed to its capitals. The add
// form's dots and the Routing editor's are checked the same way with the
// real stylesheets. Wide and narrow, English and Chinese, Chromium and
// WebKit. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const IDS = ["gpt-5.4", "claude-opus-4.5", "slow-model", "queued-model", "free-model-with-a-rather-long-name-that-wraps"];
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: IDS.map((id) => ({ id, name: id, on: true, ...(id === "gpt-5.4" ? { context: 1048576 } : {}), ...(id.startsWith("free") ? { free: "plan" } : {}) })),
  agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
};
const answer = (id) => id === "claude-opus-4.5" ? { ok: false, status: 404, error: "no such model", model: id }
  : id === "queued-model" ? { ok: false, queued: "3 ahead", model: id }
  : { ok: true, ms: 123, model: id };

function serve(lang) {
  const providers = { providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    // the slow model's answer never comes: its dot stays waiting
    if (url.pathname === "/api/provider/test") {
      const body = route.request().postDataJSON();
      return json({ results: body.test.filter((id) => id !== "slow-model").map(answer) });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// every dot's box, and every badge's height in its chip: the layout box,
// before a transform (a failed dot is its x drawn at 1.5x, on the same box)
const measure = (sel) => [...document.querySelectorAll(sel)].map((d) => {
  const r = d.getBoundingClientRect(), s = new DOMMatrix(getComputedStyle(d).transform === "none" ? undefined : getComputedStyle(d).transform);
  return { cls: d.className, chip: d.parentElement.dataset.model || d.parentElement.textContent.trim(), w: +(r.width / s.a).toFixed(2), h: +(r.height / s.d).toFixed(2) };
});

function round(dots, where) {
  assert(dots.length, `${where}: dots drawn`);
  for (const d of dots) {
    assert(Math.abs(d.w - d.h) < 0.5, `${where}: ${d.chip}'s ${d.cls} is ${d.w}x${d.h}, not a circle`);
    assert(Math.abs(d.w - 6) < 0.5, `${where}: ${d.chip}'s ${d.cls} is ${d.w}px wide, not 6px`);
  }
}

const words = { en: { all: "Test models" }, zh: { all: "测试模型" } };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh"])) {
    for (const width of (process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [900, 420])) {
      test(`${engine} ${lang} ${width}: a tested chip's dot is a circle`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-model-test-dot.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Relay" }).click();
        await page.locator(".editor .mchips .mchip").first().waitFor();
        await page.locator(".editor .mfoot").getByRole("button", { name: words[lang].all, exact: true }).click();
        for (const s of ["ok", "bad", "queued", "wait"]) await page.locator(`.editor .mchips .tdot.${s}`).first().waitFor();

        const dots = await page.evaluate(measure, ".editor .mchips .mchip > .tdot");
        assert.deepEqual(dots.map((d) => d.cls.split(" ")[1]).sort(), ["bad", "ok", "ok", "queued", "wait"], "every model has its dot");
        round(dots, "editor");

        // its badges keep the line they are given (14px), as before the trim
        const badges = await page.evaluate(measure, ".editor .mchips .mchip > .badge");
        assert(badges.some((b) => b.chip === "gpt-5.4" && /ctx/.test(b.cls)), "gpt-5.4 shows its 1.0M");
        for (const b of badges) assert(Math.abs(b.h - 14) < 0.5, `${b.chip}'s ${b.cls} is ${b.h}px tall, not its 14px line`);

        // the name is still trimmed to its capitals (99be47a5f5): the chip
        // is 24px whatever the dot or badges beside it, and its words sit at
        // its middle
        const chips = await page.evaluate(() => [...document.querySelectorAll(".editor .mchips .mchip")].map((c) => {
          const r = c.getBoundingClientRect(), n = c.querySelector(":scope > span:not([class])").getBoundingClientRect();
          return { id: c.dataset.model, h: r.height, mid: (n.top + n.bottom) / 2 - (r.top + r.bottom) / 2, trimmed: CSS.supports("text-box: trim-both cap alphabetic") ? getComputedStyle(c.querySelector(":scope > span:not([class])")).textBoxTrim : "trim-both" };
        }));
        for (const c of chips) {
          assert(Math.abs(c.h - 24) < 0.5, `${c.id}'s chip is ${c.h}px tall`);
          assert(Math.abs(c.mid) < 1, `${c.id}'s name is ${c.mid}px off the chip's middle`);
          assert.equal(c.trimmed, "trim-both", `${c.id}'s name is trimmed to its capitals`);
        }
        assert.deepEqual(errors, []);
      });
    }
  }

  // the other dots of a model's test, with the real stylesheets: the add
  // form's chips (formtests.js), an account's tests (accttests.js) and the
  // Routing editor's Test (rt-mtest), at the trimmed and untrimmed words
  // they sit beside
  test(`${engine}: every model test's dot is a circle`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const states = ["ok", "bad", "queued", "wait"];
    const html = `<!doctype html><html data-theme="light"><head><meta charset="utf-8">
<link rel="stylesheet" href="/app.css"><link rel="stylesheet" href="/plugins/routing/routing.css">
<style>body { margin: 0; padding: 24px; background: var(--card); } .row { display: flex; gap: 12px; padding: 8px 0; }</style></head><body>
<div class="row add">${states.map((s) => `<button class="mchip pick on"><span>model-${s}</span><span class="badge ctx">1.0M</span><span class="tdot ${s}"></span></button>`).join("")}</div>
<div class="row acct-tests">${states.map((s) => `<div class="pm-note"><span class="tdot ${s}"></span><span>model-${s}</span></div>`).join("")}</div>
<div class="rt-gedit"><div class="fbrow">${states.map((s) => `<button class="text rt-mtest"><span class="tdot ${s}"></span><span>Test</span></button>`).join("")}</div></div>
</body></html>`;
    for (const width of [900, 420]) {
      const context = await browser.newContext({ viewport: { width, height: 600 }, reducedMotion: "reduce" });
      const p = await context.newPage();
      await p.route("**/*", async (route) => {
        const url = new URL(route.request().url());
        if (url.pathname === "/") return route.fulfill({ contentType: "text/html", body: html });
        if (url.pathname.endsWith(".css")) return route.fulfill({ contentType: "text/css", body: await fs.readFile(path.join(assets, url.pathname)) });
        return route.fulfill({ status: 404, body: "" });
      });
      await p.goto("http://magpie.test/");
      await p.evaluate(() => document.fonts.ready);
      round(await p.evaluate(measure, ".add .mchip > .tdot"), `add form at ${width}`);
      round(await p.evaluate(measure, ".acct-tests .pm-note .tdot"), `account tests at ${width}`);
      round(await p.evaluate(measure, ".rt-mtest .tdot"), `routing editor at ${width}`);
      await context.close();
    }
  });
}
