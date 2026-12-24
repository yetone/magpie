// Run with Node's test runner and Playwright on the module path; see README.md.
// Discover's strip of kinds held at the top of the page (chen on Discord,
// 2026-12-24, B009: 在这几个按钮中切换的时候, 内容会上下来回抖动, 甚至会把
// 这行按钮顶出页面). Whatever is picked next, a long kind after a short one,
// a short one after a long one, All, or an origin with few plugins, the strip
// stays where it is in every frame and the new list starts right under it:
// the page never jumps down to the install bar, never falls to its top, and
// never keeps a shelf of the kind just left. Picks close together too. Every
// frame's scroll and strip are read; both engines, wide and narrow, with and
// without reduced motion. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
// chen's own counts, the long ones cut
const N = { "": 260, middleware: 60, privacy: 1, agent: 80, tools: 27 };
const blurb = "Signs in to the plan and serves its models, with every account pooled, usage windows read and the daily check-in done by itself.";
const listings = [], npm = {}, counts = {};
for (const [kind, n] of Object.entries(N)) for (let i = 0; i < n; i++) {
  const p = `opencode-${kind || "plan"}-${i}`;
  // four of the plans are magpie-community's own: a short origin
  listings.push({ package: p, name: p, ...(kind ? { kind } : { providers: ["plan" + i] }), community: !kind && i < 4, summary: { en: blurb.slice(0, 20 + (i * 37) % 100) } });
  npm[p] = { version: "0.1." + i, weekly: (n - i) * 100 };
  counts[p] = { users: (n - i) * 10, likes: n - i };
}
const state = { bun: true, bunVersion: "1.5.0", plugins: [] };

async function serve(route) {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"zh",theme:"dark",web:true};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: "zh", theme: "dark" } });
  if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
  if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
  if (url.pathname === "/api/plugins") return json(state);
  if (url.pathname === "/api/plugins/listings") return json({ listings });
  if (url.pathname === "/api/plugins/market") return json({ listings, state });
  if (url.pathname === "/api/plugins/counts") return json({ plugins: counts, liked: [] });
  if (url.pathname === "/api/plugins/npm") {
    const out = {};
    for (const n of (url.searchParams.get("names") || "").split(",")) if (npm[n]) out[n] = npm[n];
    return json({ npm: out });
  }
  if (url.pathname === "/api/plugins/github") return json({ repos: [], topic: "magpie-plugin" });
  if (url.pathname === "/api/plugins/search") return json({ hits: [] });
  if (url.pathname.startsWith("/api/")) return json({});
  if (url.hostname !== "magpie.test") return route.fulfill({ status: 404, body: "" });
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the held strip of kinds never moves as a kind or an origin is picked", { timeout: 180000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [width, motion] of [[1280, "no-preference"], [420, "no-preference"], [1280, "reduce"]]) {
      const open = async (t) => {
        const ctx = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: motion });
        t.after(() => ctx.close());
        const page = await ctx.newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        page.errors = [];
        page.on("pageerror", (e) => page.errors.push(e.message));
        await page.route("**/*", serve);
        await page.goto("http://magpie.test/?view=plugins");
        const view = page.locator("#view-plugins");
        await view.locator(".pm-recs .pm-hero").waitFor();
        await view.locator(".pm-sec[data-kind] .pm-card").first().waitFor();
        await page.waitForTimeout(400);
        await page.mouse.move(width - 160, 600);
        // scrolled until the strip is held
        for (let i = 0; i < 60 && !(await view.evaluate((v) => v.classList.contains("pm-barheld"))); i++) {
          await page.mouse.wheel(0, 200);
          await page.waitForTimeout(30);
        }
        await page.waitForTimeout(200);
        return { page, view };
      };
      // one press where the option is, and every frame until it is quiet:
      // [the page's scroll, the strip against where it was, the kind drawn first]
      const press = async (page, view, sel, wait) => {
        const p = await view.evaluate((v, sel) => {
          const o = document.querySelector(sel);
          o.closest(".pm-kinds")?.scrollTo({ left: Math.max(0, o.offsetLeft - 8) });
          const r = o.getBoundingClientRect(), y0 = v.querySelector(".pm-bar").getBoundingClientRect().top;
          const film = window.film = [];
          const tick = () => {
            film.push([Math.round(v.scrollTop), Math.round(v.querySelector(".pm-bar").getBoundingClientRect().top - y0)]);
            if (film === window.film) requestAnimationFrame(tick);
          };
          requestAnimationFrame(tick);
          return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
        }, sel);
        await page.mouse.click(p.x, p.y);
        await page.waitForTimeout(wait);
        const got = await view.evaluate((v) => {
          const film = window.film, bar = v.querySelector(".pm-bar").getBoundingClientRect(), first = v.querySelector(".pm-sec[data-kind]");
          return { film, gap: first ? Math.round(first.getBoundingClientRect().top - bar.bottom) : null, on: v.querySelector(".pm-kinds .opt.on")?.dataset.seg };
        });
        got.off = [...new Set(got.film.map((f) => f[1]))].filter((y) => Math.abs(y) > 1);
        got.path = [...new Set(got.film.map((f) => f[0]))];
        return got;
      };
      const name = `${width}${motion === "reduce" ? " reduced motion" : ""}`;
      const kind = (k) => `#view-plugins .pm-kinds .opt[data-seg="${k}"]`;

      for (const [how, wait] of [["one after another", 700], ["close together", 60]]) await t.test(`${name}: kinds ${how}`, async (t) => {
        const { page, view } = await open(t);
        await press(page, view, kind("tl"), 700); // to the list's start
        const start = await view.evaluate((v) => v.scrollTop);
        for (const k of ["pm", "tl", "", "pm", "", "ag", "pm", "mw", "tl", "pv", ""]) {
          const got = await press(page, view, kind(k), wait);
          assert.equal(got.on, k);
          assert.deepEqual(got.off, [], `to ${k || "All"}: the strip moved by ${got.off}`);
          assert(got.path.every((y) => Math.abs(y - start) <= 1), `to ${k || "All"}: the page went ${got.path}, from ${start}`);
          assert(got.gap !== null && got.gap >= 0 && got.gap < 80, `to ${k || "All"}: the list starts ${got.gap}px under the strip`);
        }
        assert.deepEqual(page.errors, []);
      });

      await t.test(`${name}: a kind picked far down a long one`, async (t) => {
        const { page, view } = await open(t);
        await press(page, view, kind("pv"), 700);
        const start = await view.evaluate((v) => v.scrollTop);
        for (const k of ["pm", "ag", "tl", ""]) {
          await press(page, view, kind("pv"), 700);
          await page.mouse.move(width - 160, 600);
          for (let i = 0; i < 4; i++) await page.mouse.wheel(0, 300);
          await page.waitForTimeout(300);
          const deep = await view.evaluate((v) => v.scrollTop);
          assert(deep > start + 500, `scrolled down to ${deep}`);
          const got = await press(page, view, kind(k), 700);
          assert.deepEqual(got.off, [], `to ${k || "All"}: the strip moved by ${got.off}`);
          assert(got.path.every((y) => Math.abs(y - deep) <= 1 || Math.abs(y - start) <= 1), `to ${k || "All"}: the page went ${got.path}, from ${deep} to ${start}`);
          assert(Math.abs(got.path.at(-1) - start) <= 1, `to ${k || "All"}: ended at ${got.path.at(-1)}`);
        }
        assert.deepEqual(page.errors, []);
      });

      await t.test(`${name}: an origin with few plugins, and All origins again`, async (t) => {
        const { page, view } = await open(t);
        await press(page, view, kind("pv"), 700);
        const start = await view.evaluate((v) => v.scrollTop);
        for (const origin of ["ours", ""]) {
          await page.mouse.move(width - 160, 600);
          for (let i = 0; i < 3; i++) await page.mouse.wheel(0, 300);
          await page.waitForTimeout(300);
          const from = await view.evaluate((v) => v.scrollTop);
          const btn = view.locator(".pm-bar button", { hasText: "来源" }).first();
          const b = await btn.boundingBox();
          await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
          await page.locator(".pm-srcmenu .pm-item").first().waitFor();
          await page.waitForTimeout(300);
          const nth = await page.locator(".pm-srcmenu .pm-item").evaluateAll((a, want) => a.findIndex((x) => want ? /magpie/i.test(x.textContent) : a.indexOf(x) === 0) + 1, origin);
          assert(nth > 0, "the origin is in the menu");
          await page.evaluate((n) => document.querySelectorAll(".pm-srcmenu .pm-item")[n - 1].id = "origin-pick", nth);
          const got = await press(page, view, "#origin-pick", 700);
          assert.deepEqual(got.off, [], `origin ${origin || "All"}: the strip moved by ${got.off}`);
          assert(got.path.every((y) => Math.abs(y - from) <= 1 || Math.abs(y - start) <= 1), `origin ${origin || "All"}: the page went ${got.path}, from ${from} to ${start}`);
        }
        assert.deepEqual(page.errors, []);
      });
    }
  });
}
