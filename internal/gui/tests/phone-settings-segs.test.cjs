// Run with Node's test runner and Playwright on the module path; see README.md.
// The strips of choices on Settings' rows, on magpie web's phone page. Held to
// 60% of its row, 检查更新间隔 (About) left 24 小时 alone on a second line, with
// an empty half of the strip beside it (rigentei on X), and so did longer
// strips that had the whole line. Every tab of Settings, its folds open, in
// all six languages at 320, 360, 375, 390 and 430px: a strip that fits its
// row's line is on one line, a longer one fills each of its lines, every label
// is read whole, the highlight sits on the picked choice, and neither a strip
// nor what is typed beside it runs past the row. About's four choices, the
// text sizes and the day's hours are on one line at every width. The page is
// turned from width to width, as a phone is. Chromium and WebKit; the API is
// faked. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart, settingsDrawn, watchSettingsReads } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",");
const WIDTHS = [390, 320, 375, 430, 360];
// how many strips a tab has at least, so one that didn't draw is no pass
const TABS = { general: 10, usage: 3, network: 3, models: 6, privacy: 5, otel: 1, sync: 5, about: 1 };
// split evenly on purpose where they don't fit in most languages
const EVEN = { busyLoadRow: "3+3", "sync-auto-row": "4+3" };
const minAgo = new Date(Date.now() - 60000).toISOString();

function serve(lang) {
  const model = { id: "codex/gpt-5", name: "GPT-5", provider: "codex", providerName: "Codex" };
  const settings = {
    theme: "light", lang, tray: "panel", currency: "usd", textSize: 100, version: "test", dir: "/tmp/magpie", gateway: "http://127.0.0.1:3425",
    proxy: "socks5://127.0.0.1:7890", proxyNow: "none", proxySource: "none", pluginProxy: "socks5://127.0.0.1:7890", updateEvery: 360,
    redact: true, redactPersonal: true, redactWords: ["acme"], redactRules: [{ name: "key", prefix: "oc_sk_" }],
    usageAlert: 80, balanceAlert: 5, resetReminder: 24, turnDoneAlert: 60, lanURLs: [], searchVendors: [], searchAPIs: [],
    visionModels: [model], imageGenModels: [{ id: "codex/gpt-image-2", name: "GPT Image", provider: "codex", providerName: "Codex", vendorPicks: true }],
    fx: { rate: 7.2, at: minAgo, stale: false }, otel: { on: true, endpoint: "https://otel.example.invalid", sessions: true },
  };
  const sync = { on: true, kind: "s3", url: "s3://backups/magpie", endpoint: "https://s3.example.invalid", region: "us-east-1", user: "AK", passwordSet: true, passphraseSet: true,
    keys: true, agents: true, library: true, memory: true, drive: true, auto: 3, last: minAgo };
  const backup = { on: true, hours: 24, keep: 7, folder: "/tmp/magpie/Backups", last: minAgo, signIns: false, library: "both", dir: "/tmp/magpie/Backups", backups: [] };
  return async (route) => {
    const { pathname } = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (pathname === "/api/groups") return json({ groups: [], models: [], pools: [] });
    if (pathname === "/api/plugins") return json({ plugins: [], movable: [] });
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/davsync") return json(sync);
    if (pathname === "/api/autobackup") return json(backup);
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

// measure reads the open tab's strips: what is wrong with each, and how many
// there are
const measure = ({ tab, EVEN }) => {
  const wrong = [];
  const strips = [...document.querySelectorAll(`#setPage-${tab} .row.pref .segs`)].filter((s) => s.getClientRects().length);
  for (const s of strips) {
    const row = s.closest(".row.pref"), css = getComputedStyle(row), r = row.getBoundingClientRect(), b = s.getBoundingClientRect();
    const left = r.left + parseFloat(css.paddingLeft), right = r.right - parseFloat(css.paddingRight);
    const opts = [...s.querySelectorAll(":scope > .opt")];
    const say = (what) => wrong.push(`${row.querySelector(".name")?.textContent} [${opts.map((o) => o.textContent).join(" | ")}]: ${what}`);
    const lines = new Map();
    let need = 4; // the strip's own padding
    for (const o of opts) {
      const k = o.getBoundingClientRect(), top = Math.round(k.top), line = lines.get(top) || { n: 0, left: Infinity, right: -Infinity };
      lines.set(top, { n: line.n + 1, left: Math.min(line.left, k.left), right: Math.max(line.right, k.right) });
      const words = document.createRange(), p = getComputedStyle(o);
      words.selectNodeContents(o);
      const w = words.getBoundingClientRect();
      need += w.width + parseFloat(p.paddingLeft) + parseFloat(p.paddingRight);
      if (w.left < k.left - 0.5 || w.right > k.right + 0.5) say(`${o.textContent} is cut off`);
    }
    const shape = [...lines.values()].map((l) => l.n).join("+");
    const even = Object.entries(EVEN).find(([k]) => row.id === k || row.classList.contains(k))?.[1];
    if (lines.size > 1 && shape !== even && need <= right - left - 1) say(`on ${lines.size} lines (${shape}) with room for one`);
    if (even && lines.size > 1 && innerWidth <= 390 && shape !== even) say(`split ${shape}, not ${even}`);
    if (lines.size > 1 && (row.classList.contains("update-every-row") || /^(textSize|dayStart)Segs$/.test(s.parentElement.id))) say(`on ${lines.size} lines (${shape})`);
    for (const l of lines.values()) if (b.right - l.right > 3 || l.left - b.left > 3) say(`a line ends ${Math.round(Math.max(b.right - l.right, l.left - b.left))}px short (${shape})`);
    if (b.left < left - 0.5 || b.right > right + 0.5) say("runs past its row");
    for (const f of row.querySelectorAll("input, button")) {
      const k = f.getBoundingClientRect();
      if (k.width && !f.matches(".opt") && k.right > right + 0.5) say(`${f.placeholder || f.textContent} beside it runs past the row`);
    }
    const on = s.querySelector(":scope > .opt.on")?.getBoundingClientRect(), th = s.querySelector(":scope > .thumb")?.getBoundingClientRect();
    if (on && !th) say("no highlight");
    else if (on && Math.max(...["left", "top", "width", "height"].map((k) => Math.abs(on[k] - th[k]))) > 1) say("the highlight is off its choice");
  }
  if (document.documentElement.scrollWidth > innerWidth) wrong.push("the page scrolls sideways");
  return { wrong, count: strips.length };
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Settings' strips of choices on a phone", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) await t.test(lang, async (st) => {
      const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, reducedMotion: "reduce" });
      st.after(() => ctx.close());
      const page = await ctx.newPage(), errors = [];
      page.setDefaultTimeout(20000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await watchSettingsReads(page);
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=settings&tab=general");
      await settingsDrawn(page);
      const wrong = [];
      for (const [tab, least] of Object.entries(TABS)) {
        await openPart(page, tab);
        await page.waitForFunction(([tab, least]) => {
          for (const d of document.querySelectorAll(`#setPage-${tab} details`)) d.open = true;
          return [...document.querySelectorAll(`#setPage-${tab} .row.pref .segs`)].filter((s) => s.getClientRects().length).length >= least;
        }, [tab, least]).catch(() => wrong.push(`${tab}: fewer than ${least} strips`));
        for (const width of WIDTHS) {
          await page.setViewportSize({ width, height: 844 });
          // a turn moves the highlights once the page has been laid out
          let got;
          for (let i = 0; i < 20; i++) {
            got = await page.evaluate(measure, { tab, EVEN });
            if (!got.wrong.some((w) => w.includes("highlight"))) break;
            await page.waitForTimeout(100);
          }
          wrong.push(...got.wrong.map((w) => `${tab} ${width}px: ${w}`));
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `phone-settings-segs-${engine}-${lang}-${tab}-${width}.png`), fullPage: true });
          }
        }
        await page.setViewportSize({ width: 390, height: 844 });
      }
      assert.deepEqual([...wrong, ...errors], []);
    });
  });
}
