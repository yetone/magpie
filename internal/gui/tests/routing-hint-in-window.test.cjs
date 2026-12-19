// Run with Node's test runner and Playwright on the module path; see README.md.
// LShayc1owN on X: on the Routing page, in Chinese, the card that says what
// a routing does (Use before expiry's long words) was drawn over the
// options it was about, and ran out of the window. A picker that wraps to
// several lines had the card under the line pointed at, over the rest of
// it; a window too short for the card on either side held it at the top,
// over the picker. Pointing at each routing in a provider's editor and on
// the Routing page's row for its accounts, in short and narrow windows:
// - the card says that routing's words, whole: none cut by its box;
// - it is inside the window;
// - it covers none of the picker's options; where the window has no room
//   for it over or under the whole picker (a picker of many lines, long
//   words), not the one pointed at; and where it has none beside that
//   either, it is still inside the window, its words whole.
// Both engines, every language; MAGPIE_ASSETS selects older assets to see
// it fail, BROWSER, LANGS and SIZES narrow a run, ARTIFACT_DIR keeps a
// screenshot of each failure.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const base = { icon: "generic", catalog: "", models: [{ id: "gpt-5.5", name: "GPT-5.5", on: true }], agents: [], fallback: [], headers: {}, affinity: "", ready: true };
const codex = {
  ...base, id: "codex", name: "Codex", routing: "", chat: "", responses: "", anthropic: "", keyList: [],
  account: {
    agent: "codex", agentName: "Codex", user: "one@example.test", plan: "Plus",
    logins: ["one", "two", "three"].map((n, i) => ({ user: `${n}@example.test`, plan: "Plus", active: i === 0, on: true })),
  },
};
const pools = [{ provider: "codex", name: "Codex", icon: "generic", kind: "account", who: ["one@example.test", "two@example.test", "three@example.test"], routing: "", affinity: "", sink: false }];

function serve(lang) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "dark", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "dark" }, jsRoutings: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools, jsRoutings: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json({ providers: [codex], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? r.fulfill({ body, contentType }) : r.fulfill({ status: 404, body: "" }));
  };
}

// width, height, text size (Settings' Text size, %). At 150% a picker
// wraps to three lines or more.
const SIZES = process.env.SIZES ? JSON.parse(process.env.SIZES) : [[1100, 800, 100], [760, 420, 100], [420, 640, 100], [640, 1000, 150], [640, 700, 150], [480, 700, 150]];
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];

// where to wheel to bring the picker to the middle of the window, and by
// how much: magpie puts back a scroll no one asked for (scrollOnPurpose),
// so the test scrolls as a person does
const toCentre = (p) => {
  const b = p.getBoundingClientRect();
  let s = p.parentElement;
  while (s && !(s.scrollHeight > s.clientHeight + 1 && /auto|scroll/.test(getComputedStyle(s).overflowY))) s = s.parentElement;
  const v = s ? s.getBoundingClientRect() : { left: 0, top: 0, right: innerWidth, bottom: innerHeight };
  const mid = (Math.max(v.top, 0) + Math.min(v.bottom, innerHeight)) / 2;
  return { x: (v.left + v.right) / 2, y: mid, d: b.top + b.height / 2 - innerHeight / 2 };
};
async function centre(page, picker) {
  for (let i = 0; i < 8; i++) {
    const { x, y, d } = await picker.evaluate(toCentre);
    if (Math.abs(d) < 24) return;
    await page.mouse.move(x, y);
    await page.mouse.wheel(0, d);
    await page.waitForTimeout(200);
  }
}

const measure = (o) => {
  const c = document.querySelector(".set-hint"), p = o.closest(".segs");
  const rect = (e) => { const b = e.getBoundingClientRect(); return { l: b.left, t: b.top, r: b.right, b: b.bottom }; };
  // the room over and under a box, as the card has it: under the window's
  // own chrome (popTop), 4px from the box and 8px from the window's edges
  const head = typeof popTop === "function" ? popTop(8) : 8;
  const room = (e) => { const b = e.getBoundingClientRect(); return Math.max(b.top - 4 - head, innerHeight - 8 - (b.bottom + 4)); };
  return {
    vw: innerWidth, vh: innerHeight, card: rect(c), picker: rect(p), opt: rect(o),
    beside: c.offsetHeight <= room(p) ? "picker" : c.offsetHeight <= room(o) ? "option" : "",
    cut: c.scrollHeight > c.clientHeight + 1 || c.scrollWidth > c.clientWidth + 1 || [...c.children].some((x) => x.scrollWidth > x.clientWidth + 1),
    says: c.textContent.includes(o.dataset.say),
  };
};
const meets = (a, b) => a.l < b.r - 0.5 && b.l < a.r - 0.5 && a.t < b.b - 0.5 && b.t < a.b - 0.5;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: a routing's card stays in the window, clear of the options`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
      t.after(() => browser.close());
      const bad = [];
      for (const [width, height, size] of SIZES) for (const where of ["editor", "routing"]) {
        const ctx = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(20000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.addInitScript((n) => localStorage.setItem("magpie.textSize", String(n)), size);
        await page.route("**/*", serve(lang));
        let picker;
        if (where === "editor") {
          await page.goto("http://magpie.test/?view=providers");
          await page.locator(".row.provider", { hasText: "Codex" }).first().click();
          await page.locator(".editor .accts").first().waitFor();
          const adv = page.locator(".editor details.advanced");
          if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
          picker = page.locator(".editor .route-pick .segs").first();
        } else {
          await page.goto("http://magpie.test/?view=groups");
          picker = page.locator('.rt-pool[data-provider="codex"] .segs').first();
        }
        await picker.waitFor();
        await centre(page, picker);
        const opts = await picker.locator(".opt[data-say]").all();
        assert.ok(opts.length >= 9, `${where}: every routing is offered`);
        await page.mouse.move(1, 1);
        await page.locator(".set-hint").waitFor({ state: "hidden" });
        for (const o of opts) {
          const id = await o.getAttribute("data-seg"), at = `${where} ${width}x${height}@${size}% ${JSON.stringify(id)}`;
          await o.hover();
          await page.waitForFunction((o) => {
            const c = document.querySelector(".set-hint.on:not([hidden])");
            return c && c.textContent.includes(o.dataset.say);
          }, await o.elementHandle()).catch(() => {});
          const m = await o.evaluate(measure);
          const why = [];
          if (!m.says) why.push("doesn't say the routing pointed at");
          if (m.cut) why.push("its words are cut");
          if (m.card.l < 0 || m.card.t < 0 || m.card.r > m.vw || m.card.b > m.vh) why.push("runs out of the window");
          if (m.beside && meets(m.card, m.beside === "picker" ? m.picker : m.opt)) why.push(m.beside === "picker" ? "covers the options" : "covers the option pointed at");
          if (why.length) {
            bad.push(`${at}: ${why.join(", ")} ${JSON.stringify(m)}`);
            if (process.env.ARTIFACT_DIR) {
              await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
              await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${where}-${width}x${height}-${size}-${id || "quota"}.png`) });
            }
          }
        }
        assert.deepEqual(errors, [], `${where} ${width}x${height}`);
        await ctx.close();
      }
      assert.deepEqual(bad, []);
    });
  }
}
