// Run with Node's test runner and Playwright on the module path; see README.md.
// Work › Artifacts › Earlier versions: each version's line says who made it,
// when, and last how big it is, the page and its files together as the store
// counts them (skingstyle48487 on X). A version without a recorded size says
// nothing about it, never "0 B". A label and an author as long as the store
// keeps them stay inside the menu, and the menu inside the window. In every
// language, both engines, at 980 and 420. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const ID = "a".repeat(26);
const url = (n) => `http://127.0.0.1:3425/a/${ID}${n ? "@" + n : ""}/`;
const now = Date.now();
const ago = (h) => new Date(now - h * 36e5).toISOString();
// as long as the store keeps them (store.go: 60 and 64), with no space to
// break at
const LABEL = "quarterly_totals_".repeat(4).slice(0, 60), AUTHOR = "an-agent-magpie-does-not-know-".repeat(3).slice(0, 64);
const versions = [
  { n: 6, at: ago(1), label: "new chart", agent: "page", files: 3, size: 2.5 * 1048576, url: url(6) },
  { n: 5, at: ago(2), label: LABEL, agent: AUTHOR, files: 2, size: 46080, url: url(5) },
  { n: 4, at: ago(3), agent: "codex", agentName: "Codex", files: 1, size: 900, url: url(4) },
  { n: 3, at: ago(4), agent: "codex", agentName: "Codex", files: 1, size: 0, url: url(3) },
  { n: 2, at: ago(5), agent: "codex", agentName: "Codex", files: 1, url: url(2) },
  { n: 1, at: ago(6), agent: "codex", agentName: "Codex", files: 1, size: 1024, url: url(1) },
];
const items = [{ id: ID, title: "Quarterly report", created: ago(6), updated: ago(1), url: url(), versions }];
const earlier = { en: "Earlier versions", zh: "之前的版本", "zh-TW": "之前的版本", ja: "以前のバージョン", de: "Frühere Versionen", ko: "이전 버전" };

function serve(lang, theme) {
  return async (route) => {
    const u = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (u.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme, web: true, featuresOff: [] })};` });
    if (u.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (u.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", fields: [] }], profiles: [], settings: { lang, theme } });
    if (u.pathname === "/api/plugins") return json({ plugins: [] });
    if (u.pathname === "/api/artifacts") return json({ artifacts: items });
    if (u.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (u.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, u.pathname === "/" ? "index.html" : u.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: an earlier version says its size, last on its line`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(earlier)) for (const width of [980, 420]) {
      await t.test(`${lang} at ${width}`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
        try {
          const page = await context.newPage();
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          page.on("console", (m) => { if (m.type() === "error") errors.push(m.text()); });
          await page.route("**/*", serve(lang, "light"));
          await page.goto("http://magpie.test/?view=artifacts");
          await page.locator("#view-artifacts .art-more").first().click();
          await page.locator(".row-menu .rm-item", { hasText: earlier[lang] }).click();
          const menu = page.locator(".proto-menu");
          await menu.waitFor();
          // measured and pictured once it has grown to its size and faded in
          await menu.evaluate((m) => new Promise((done) => requestAnimationFrame(() => done(Promise.all(m.getAnimations().map((a) => a.finished.catch(() => {})))))));
          assert.equal(await menu.evaluate((m) => getComputedStyle(m).opacity), "1", "the menu is open");
          if (process.env.PICS && (lang === "zh" || lang === "en")) {
            await fs.mkdir(process.env.PICS, { recursive: true });
            await page.screenshot({ path: path.join(process.env.PICS, `art-size-${engine}-${lang}-${width}.png`) });
          }
          const got = await menu.evaluate((m, lang) => {
            // as this browser writes a unit: Node's own Japanese is "45 KB",
            // WebKit's "45 kB"
            const size = (n, unit) => new Intl.NumberFormat(lang, { style: "unit", unit, unitDisplay: "short", maximumFractionDigits: 1 }).format(n);
            const box = (e) => { const r = document.createRange(); r.selectNodeContents(e); const b = r.getBoundingClientRect(); return { left: b.left, right: b.right }; };
            const mb = m.getBoundingClientRect();
            return {
              want: [size(2.5, "megabyte"), size(45, "kilobyte"), size(900, "byte"), "", "", size(1, "kilobyte")],
              notes: [...m.querySelectorAll(".pm-note")].map((e) => e.textContent),
              menu: { left: mb.left, right: mb.right, top: mb.top, bottom: mb.bottom },
              sideways: m.scrollWidth - m.clientWidth,
              lines: [...m.querySelectorAll(".pm-name, .pm-note")].map((e) => ({ text: e.textContent, ...box(e) })),
              page: document.documentElement.scrollWidth - innerWidth, h: innerHeight, w: innerWidth,
            };
          }, lang);
          assert.equal(got.notes.length, versions.length);
          const { want } = got;
          got.notes.forEach((note, i) => {
            const parts = note.split(" · ");
            if (want[i]) {
              assert.equal(parts.length, 3, `v${versions[i].n}: who, when and size in ${note}`);
              assert.equal(parts[2], want[i], `v${versions[i].n}: ${note}`);
            } else assert.equal(parts.length, 2, `v${versions[i].n} has no size to say: ${note}`);
            assert.ok(parts.every(Boolean), note);
          });
          for (const l of got.lines) assert.ok(l.left >= got.menu.left && l.right <= got.menu.right, `runs off the menu: ${JSON.stringify({ l, menu: got.menu })}`);
          assert.ok(got.sideways <= 0, `the menu scrolls sideways by ${got.sideways}`);
          assert.ok(got.page <= 0, `the page scrolls sideways by ${got.page}`);
          assert.ok(got.menu.left >= 0 && got.menu.right <= got.w && got.menu.top >= 0 && got.menu.bottom <= got.h, JSON.stringify(got.menu));
          assert.deepEqual(errors, []);
        } finally { await context.close(); }
      });
    }
  });
}
