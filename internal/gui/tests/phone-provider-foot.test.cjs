// Run with Node's test runner and Playwright on the module path; see README.md.
// weixinzhuyi (Discord), magpie web on a phone: the foot of a preset
// provider's sheet (Remove, Add another, Duplicate, Cancel, Save) is wider
// than the screen, and Save went to a second line by itself, at the left.
// Cancel and Save go there together, at the right as on one line. A sheet
// whose buttons aren't paired has its last one at the right too. A desktop
// browser keeps one line. Every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const base = {
  icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "glm-5", name: "GLM 5", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", searches: false,
};
const go = { ...base, id: "opencode-go", name: "OpenCode Go", preset: "opencode-go", chat: "https://opencode.example/zen/go/v1" };
const own = { ...base, id: "own", name: "LAN vLLM", chat: "https://192.168.1.20:8443/v1" };

function serve(lang) {
  const providers = {
    providers: [go, own],
    presets: [{ id: "opencode-go", name: "OpenCode Go", kind: "vendor", icon: "generic", chat: go.chat, added: true }],
    excluded: [], gateway: { running: true, window: true },
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// where each button of the foot is: its line, and its sides from the foot's own
const foot = (bar) => bar.evaluate((b) => {
  const o = b.getBoundingClientRect(), cs = getComputedStyle(b);
  const left = o.left + parseFloat(cs.paddingLeft), right = o.right - parseFloat(cs.paddingRight);
  return [...b.querySelectorAll("button")].map((x) => {
    const r = x.getBoundingClientRect();
    return { text: x.textContent, mid: r.top + r.height / 2, fromLeft: r.left - left, fromRight: right - r.right, above: r.top - o.top, below: o.bottom - r.bottom, cut: x.scrollWidth - x.clientWidth };
  });
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 390, 360]) {
      test(`${engine} ${lang} ${width}: Cancel and Save end the foot together`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        await page.route("**/*", serve(lang));
        for (const p of [go, own]) {
          await page.goto("http://magpie.test/?view=providers");
          await page.locator(".row.provider", { hasText: p.name }).first().click();
          const bar = page.locator(".editor > .bar");
          await bar.locator(".primary").waitFor();
          await page.waitForTimeout(100);
          if (process.env.ARTIFACT_DIR) {
            await page.waitForTimeout(600); // the sheet has faded in
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${p.id}-foot.png`) });
          }
          const at = await foot(bar), said = JSON.stringify(at);
          const [cancel, save] = at.slice(-2);
          assert.equal(at.length, p === go ? 5 : 4, said);
          assert.ok(Math.abs(cancel.mid - save.mid) <= 1, "Cancel and Save on one line: " + said);
          assert.ok(Math.abs(save.fromRight) <= 8, "Save at the right: " + said);
          for (const b of at) assert.ok(b.cut <= 0 && b.fromRight >= -8 && b.fromLeft >= -8 && b.above >= 0 && b.below >= 0, b.text + " inside the foot: " + said);
          if (width === 1100) for (const b of at) assert.ok(Math.abs(b.mid - save.mid) <= 1, "one line in a wide window: " + said);
        }
        // a foot with nothing paired, wider than the phone
        if (width === 1100) return;
        const bar = page.locator(".editor > .bar");
        await bar.evaluate((b) => { b.querySelector(".ends")?.replaceWith(...b.querySelector(".ends").childNodes); b.querySelector("button").textContent = "a name as long as a phone's screen is"; });
        const at = await foot(bar);
        assert.ok(at.at(-1).mid > at[0].mid + 1 && Math.abs(at.at(-1).fromRight) <= 8, "the last one at the right of its own line: " + JSON.stringify(at));
      });
    }
  }
}
