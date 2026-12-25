// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider row's agents, each a logo in a chip of its own, are drawn at one
// size (skingstyle48487 on X, QingLong-C on GitHub): the window's row icons
// overrode the chip's 16px, and a tile logo (Codex) is drawn at 82% of its
// box in a list, so Codex was 18px beside Antigravity's 22px in chips of 26.
// The same for a routing group's overlapping discs.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const ICONS = ["codex-color", "antigravity-color", "claudecode-color", "opencode", "generic"];
const providers = ["Relay", "Other"].map((name) => ({
  id: name.toLowerCase(), name, icon: "generic", host: name.toLowerCase() + ".test", chat: `https://${name.toLowerCase()}.test/v1`, responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6-sol", name: "gpt-6-sol", on: true }], fallback: [], headers: {}, keyList: [], proxy: "", ready: true, key: { set: true, masked: "sk-9…0525" },
  agents: ICONS.map((icon) => ({ id: icon, name: icon, current: true, model: "gpt-6-sol", icon })),
}));

async function serve(route, theme) {
  const url = new URL(route.request().url()), json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"zh",theme:"${theme}",web:true};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: "zh", theme } });
  if (url.pathname === "/api/providers") return json({ providers, presets: [], excluded: [], gateway: { running: true, window: true } });
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname === "/api/usage/quotas") return json([]);
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  const body = await fs.readFile(file).catch(() => null);
  await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [theme, width] of [["dark", 980], ["light", 980], ["dark", 420], ["light", 390]]) {
    test(`${engine} ${theme} ${width}: a provider row's agents have logos of one size`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 700 }, colorScheme: theme, reducedMotion: "reduce", deviceScaleFactor: 2, hasTouch: width === 390 })).newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", (r) => serve(r, theme));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider .uses .use").nth(ICONS.length * 2 - 1).waitFor({ timeout: 60000 });
      if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, `uses-${engine}-${theme}-${width}.png`) });
      // where each logo is drawn in its box, and how far off its middle
      const drawn = (sel) => page.evaluate((sel) => [...document.querySelectorAll(sel)].map((box) => {
        const b = box.getBoundingClientRect(), i = box.querySelector(".ic > *").getBoundingClientRect();
        return { box: b.width, w: i.width, h: i.height, off: Math.max(Math.abs(i.left + i.right - b.left - b.right), Math.abs(i.top + i.bottom - b.top - b.bottom)) / 2 };
      }), sel);
      const uses = await drawn(".row.provider .uses .use");
      if (process.env.SHOTS) console.log(engine, theme, width, JSON.stringify(uses.slice(0, ICONS.length)));
      for (const [i, u] of uses.entries()) {
        const said = `${ICONS[i % ICONS.length]}: ${JSON.stringify(u)}`;
        assert(Math.abs(u.w - 16) < 0.1 && Math.abs(u.h - 16) < 0.1, "16px in its chip, " + said);
        assert(u.off <= 0.5, "in the middle of its chip, " + said);
      }
      // a routing group's providers, each logo in a disc
      await page.evaluate((icons) => {
        const s = document.body.appendChild(el("span", "ic-stack"));
        s.id = "stack";
        for (const n of icons) { const d = el("span", "disc"); d.append(icon(n)); s.append(d); }
      }, ICONS.slice(0, 3));
      const discs = await drawn("#stack .disc");
      assert.equal(new Set(discs.map((d) => d.w.toFixed(1))).size, 1, "one size in a group's discs: " + JSON.stringify(discs));
      assert.deepEqual(errors, []);
    });
  }
}
