// Run with Node's test runner and Playwright on the module path; see README.md.
// #8403: the Usage page's default chart palette made adjacent windows hard
// to tell apart, most visibly the first two blue lines in dark mode. It also
// put several light-mode lines below 3:1 against a white card. Every adjacent
// default color is now a different enough hue, every line is visible on its
// card, and the curve's SVG and legend use those same colors. The Context
// tab's good grade and tools, which take a palette entry as a colour, stay
// apart from fair's amber and results' orange. Light and dark, two
// languages, Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();
const LANGS = ["en", "zh"];

function data(now) {
  const reset = now + 2 * H, weekReset = now + 3 * 24 * H;
  const five = [];
  for (let m = 0; m <= 180; m += 30) five.push({ at: iso(now - 3 * H + m * 60e3), left: 100 - m / 3, start: iso(reset - 5 * H), resetsAt: iso(reset) });
  const week = [];
  for (let h = 90; h >= 0; h -= 6) week.push({ at: iso(now - h * H), left: 70 + h / 9, start: iso(weekReset - 168 * H), resetsAt: iso(weekReset) });
  return {
    quotas: [{ provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: "a@x.com", readAt: iso(now), windows: [
      { name: "5 hours", used: 40, resetsAt: iso(reset) },
      { name: "Weekly", used: 30, resetsAt: iso(weekReset) },
    ] }],
    history: [{ provider: "codex", user: "a@x.com", lines: [{ name: "5 hours", points: five }, { name: "Weekly", points: week }] }],
  };
}

function serve(lang, theme) {
  const settings = { theme, lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const d = data(Date.now());
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(d.quotas);
    if (url.pathname === "/api/usage/quotas/history/holds") return json([]);
    if (url.pathname === "/api/usage/quotas/history") return json(d.history);
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cost: 0, agents: [], accounts: [], models: [], series: [], days: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

function rgb(value) {
  const hex = value.trim().match(/^#([\da-f]{6})$/i);
  if (hex) return [0, 2, 4].map((i) => parseInt(hex[1].slice(i, i + 2), 16));
  const nums = value.match(/[\d.]+/g)?.map(Number) || [];
  assert(nums.length >= 3, `not a color: ${value}`);
  return nums.slice(0, 3);
}
const linear = (c) => {
  c /= 255;
  return c <= .04045 ? c / 12.92 : ((c + .055) / 1.055) ** 2.4;
};
const luminance = (value) => {
  const [r, g, b] = rgb(value).map(linear);
  return .2126 * r + .7152 * g + .0722 * b;
};
const contrast = (a, b) => {
  const x = luminance(a), y = luminance(b);
  return (Math.max(x, y) + .05) / (Math.min(x, y) + .05);
};
const lab = (value) => {
  const [r, g, b] = rgb(value).map(linear);
  const x = (r * .4124 + g * .3576 + b * .1805) / .95047;
  const y = r * .2126 + g * .7152 + b * .0722;
  const z = (r * .0193 + g * .1192 + b * .9505) / 1.08883;
  const f = (v) => v > .008856 ? Math.cbrt(v) : 7.787 * v + 16 / 116;
  return [116 * f(y) - 16, 500 * (f(x) - f(y)), 200 * (f(y) - f(z))];
};
const distance = (a, b) => {
  const x = lab(a), y = lab(b);
  return Math.hypot(x[0] - y[0], x[1] - y[1], x[2] - y[2]);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: default quota curves keep adjacent series apart in both themes`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const theme of ["light", "dark"]) {
        for (const width of [900, 420]) {
          const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce", colorScheme: theme });
          const page = await context.newPage();
          page.setDefaultTimeout(8000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, theme));
          await page.goto("http://magpie.test/?view=usage");
          await page.locator(".subscription-card .quota-curve").first().waitFor();
          await page.waitForFunction(() => document.querySelectorAll(".subscription-card .qc-key").length === 2);
          const got = await page.evaluate(() => {
            const root = getComputedStyle(document.documentElement);
            const palette = Array.from({ length: 7 }, (_, i) => root.getPropertyValue(`--c${i + 1}`).trim());
            const card = document.querySelector(".subscription-card");
            return {
              palette,
              card: getComputedStyle(card).backgroundColor,
              legend: [...document.querySelectorAll(".subscription-card .qc-key > i")].slice(0, 2).map((e) => getComputedStyle(e).backgroundColor),
              lines: [...document.querySelectorAll(".subscription-card .qc-line")].slice(0, 2).map((e) => getComputedStyle(e).stroke),
              // the Context tab's colours that take a palette entry as a colour
              ctx: Object.fromEntries([["good", "ctx-grade-word good"], ["fair", "ctx-grade-word fair"], ["tools", "k-tools"], ["results", "k-results"]].map(([k, cls]) => {
                const e = document.createElement("span");
                e.className = cls;
                if (cls.startsWith("k-")) e.style.color = "var(--k)";
                document.body.append(e);
                const c = getComputedStyle(e).color;
                e.remove();
                return [k, c];
              })),
            };
          });
          const where = `${theme} ${lang} ${width}`;
          assert.equal(new Set(got.palette).size, 7, `${where}: the seven defaults are distinct`);
          for (let i = 1; i < got.palette.length; i++) {
            const d = distance(got.palette[i - 1], got.palette[i]);
            assert(d >= 40, `${where}: c${i} and c${i + 1} differ by ΔE ${d.toFixed(1)}`);
          }
          for (let i = 0; i < got.palette.length; i++) {
            const ratio = contrast(got.palette[i], got.card);
            assert(ratio >= 3, `${where}: c${i + 1} reads at ${ratio.toFixed(2)}:1 on its card`);
          }
          assert.deepEqual(got.legend.map(rgb), got.palette.slice(0, 2).map(rgb), `${where}: legend uses the default colors`);
          assert.deepEqual(got.lines.map(rgb), got.palette.slice(0, 2).map(rgb), `${where}: curve uses the default colors`);
          // Context's good grade isn't fair's amber, nor its tools results' orange
          assert(distance(got.ctx.good, got.ctx.fair) >= 40, `${where}: good ${got.ctx.good} reads as fair ${got.ctx.fair}`);
          assert(distance(got.ctx.tools, got.ctx.results) >= 40, `${where}: tools ${got.ctx.tools} reads as results ${got.ctx.results}`);
          assert.deepEqual(errors, [], where);
          await context.close();
        }
      }
    });
  }
}
