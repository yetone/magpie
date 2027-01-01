// Run with Node's test runner and Playwright on the module path; see README.md.
// The tray panel's Routing stage put its agents against magpie, on the
// right of their column, so in a 440px panel Codex began 78px and Claude
// Code 42px into the stage while the window's Routing page starts its
// agents at its left edge (Will, #feedback, on v0.1.5586; first on 11-12).
// The narrower the panel, the more of it that space took. Now every agent
// starts at the stage's inner edge, and the room beside a short name goes
// to its wire. The window's stage is unchanged. Same requests as panel-routing.test.cjs, at
// 380, 440 and 520px, in every language, in both engines. No backend: the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = new Date();
const at = (min) => new Date(now.getTime() - min * 60e3).toISOString();
const relay = { id: "relay:team", provider: "relay", name: "Relay", kind: "key", who: "team", model: "gpt-6-sol" };
const claude = { id: "claude:a", provider: "claude", name: "Claude", kind: "account", who: "ann@example.com", model: "claude-opus-5" };
const ok = (w, min, extra = {}) => ({ id: w.id, model: w.model, start: at(min), done: true, status: 200, ms: 1500, ...extra });
const routes = [
  { id: 101, seq: 101, time: at(6), agent: "codex", model: "relay/gpt-6-sol", provider: "relay", order: [relay],
    tries: [{ id: relay.id, model: "gpt-6-sol", start: at(6), done: true, status: 429, ms: 300, fail: "rate" }], done: true, status: 429, ms: 300 },
  { id: 103, seq: 103, time: at(1), agent: "codex", model: "relay/gpt-6-sol", provider: "relay", order: [relay],
    tries: [ok(relay, 1, { served: "gpt-6-luna", swapped: true })], done: true, status: 200, ms: 1500, tokens: 12400, served: "gpt-6-luna", swapped: true, out: 2000, ttft: 300 },
  { id: 100, seq: 100, time: at(9), agent: "claude", model: "claude/claude-opus-5", provider: "claude", order: [claude],
    tries: [ok(claude, 9, { served: "claude-opus-5-20260901" })], done: true, status: 200, ms: 1500, tokens: 800 },
  { id: 102, seq: 102, time: at(3), agent: "claude", model: "claude/claude-opus-5", provider: "claude", order: [claude],
    tries: [ok(claude, 3)], done: true, status: 200, ms: 1500, tokens: 3000 },
];

function serve(lang) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }, { id: "claude", name: "Claude Code", path: "/test/settings.json", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 103, totals: { requests: 4, rerouted: 0, errors: 1 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/window/")) return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType }).catch(() => {});
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: the tray panel's agents start at the stage's left edge`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const errors = [], pages = [];
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          for (const [name, p] of pages) if (!p.isClosed()) await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${name}.png`) }).catch(() => {});
        }
        await browser.close();
      });
      const open = async (url, viewport, name) => {
        const page = await (await browser.newContext({ viewport, reducedMotion: "reduce" })).newPage();
        pages.push([name, page]);
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto(url);
        return page;
      };

      for (const width of [380, 440, 520]) {
        const page = await open("http://magpie.test/?mode=panel", { width, height: 640 }, `panel-${width}`);
        await page.locator('[data-ptab="routing"]').click();
        await page.locator(".pr-stage .ps-ag").nth(1).waitFor();
        await page.locator(".pr-stage .ps-dst").nth(1).waitFor();
        // the wires are drawn once the nodes are placed
        await page.waitForFunction(() => [...document.querySelectorAll(".pr-stage .ps-wire")].filter((w) => (w.getAttribute("d") || "").startsWith("M")).length === 4);
        const got = await page.locator(".pr-stage").evaluate((s) => {
          const b = s.getBoundingClientRect(), pad = parseFloat(getComputedStyle(s).paddingLeft);
          const box = (n) => { const r = n.getBoundingClientRect(); return { name: n.querySelector(".ps-name").firstChild.textContent, left: r.left - b.left, right: b.right - r.right, mid: r.right - b.left }; };
          const ag = [...s.querySelectorAll(".ps-ag")].map(box), dst = [...s.querySelectorAll(".ps-dst")].map(box);
          // where each agent's wire begins: just past its node's right edge
          const starts = [...s.querySelectorAll(".ps-wire:not(.ps-out)")].map((w) => Number(/^M([\d.]+)/.exec(w.getAttribute("d"))[1]));
          return { pad, ag, dst, starts };
        });
        const what = `${width}px ${JSON.stringify(got)}`;
        assert.deepEqual(got.ag.map((a) => a.name), ["Codex", "Claude Code"], what);
        // every agent starts at the stage's inner edge, Codex as Claude Code
        for (const a of got.ag) assert(Math.abs(a.left - got.pad) <= 1, `${a.name} starts ${a.left.toFixed(1)}px in, not at ${got.pad}px: ${what}`);
        // the accounts still start together, after magpie
        assert(Math.abs(got.dst[0].left - got.dst[1].left) <= 1, what);
        // the wires come from where the agents now end
        assert.deepEqual(got.starts.map((x) => Math.round(x)).sort((a, b) => a - b), got.ag.map((a) => Math.round(a.mid + 3)).sort((a, b) => a - b), what);
      }

      // the window's Routing page is as it was: its agent at its stage's edge
      const win = await open("http://magpie.test/?view=routing", { width: 1100, height: 760 }, "window");
      await win.locator(".rt-stage .rt-src").first().waitFor();
      const left = await win.locator(".rt-stage").evaluate((s) => s.querySelector(".rt-src").getBoundingClientRect().left - s.getBoundingClientRect().left);
      assert(Math.abs(left - 2) <= 1, `the window's agent starts ${left}px in`);
      assert.deepEqual(errors, []);
    });
  }
}
