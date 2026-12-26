// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Sync's rows in a phone-wide window. In German at 390px the
// title of the sync row was cut ("S3-Synchronisier…"), what the server
// answered was squeezed to a word a line beside "Jetzt synchronisieren" and
// "Bearbeiten", which ran past the card's padding, and This computer's two
// choices were cut off at the right. A row's words keep 180px or the row's
// own width, its title is read whole, and its buttons and choices are inside
// the row, under the words where both don't fit; at 980px they are beside
// them. With sync on and refused, on with a change replaced here and one to
// undo, following the server, with usage shared and how much of it the
// server keeps, and off. In all six languages at 360, 390, 420
// and 980px, Chromium and WebKit. The API is faked; nothing is synced.
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const minAgo = new Date(Date.now() - 60000).toISOString();
const on = { on: true, kind: "s3", url: "s3://backups/magpie", endpoint: "https://s3.example.invalid", region: "us-east-1", user: "AKIAEXAMPLE", pathStyle: true,
  passwordSet: true, passphraseSet: true, keys: true, agents: true, library: true, memory: true, drive: true, auto: 3 };
const states = {
  refused: { ...on, error: "this server takes an access key only from the app it was made for: put that app's name (for Rclone, rclone/v1.71.0) in User-Agent, under Advanced in the sync settings" },
  replaced: { ...on, last: minAgo, applied: { at: minAgo, parts: ["providers", "settings"] }, undo: true,
    own: [{ agent: "Claude Code", field: "model" }], notice: { at: minAgo, here: ["providers", "settings"], restored: true, saved: "/tmp/magpie/sync" } },
  follows: { ...on, kind: "webdav", url: "https://dav.example.invalid/dav/", endpoint: "", last: minAgo, followServer: true },
  usage: { ...on, last: minAgo, usage: true, usageDays: 90 },
  usageAll: { ...on, last: minAgo, usage: true, usageDays: -1 },
  off: { drive: true },
};

function serve(lang, sync) {
  const settings = {
    theme: "light", lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  return async (route) => {
    const pathname = new URL(route.request().url()).pathname;
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [] });
    if (pathname === "/api/davsync") return json(sync);
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Sync's rows are read whole in a phone-wide window", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const width of [360, 390, 420, 980]) {
      await t.test(`${lang} ${width}px`, async (st) => {
        const wrong = [];
        for (const [state, sync] of Object.entries(states)) {
          const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
          st.after(() => ctx.close());
          const page = await ctx.newPage();
          page.setDefaultTimeout(10000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, sync));
          await page.goto("http://magpie.test/");
          await page.locator("#prefs").click();
          await openPart(page, "sync");
          await page.locator("#syncList .row.pref").first().waitFor();
          if (sync.on) await page.locator("#syncList .sync-auto-row").waitFor();
          if (sync.on) assert.equal(await page.locator("#syncList .row.pref > .who > .sync-follows").count(), 1, "This computer's row");
          if (state === "replaced") await page.locator("#syncList .sync-undo-row").waitFor();
          if (sync.usage) await page.locator("#syncList .sync-usage-days-row").waitFor();
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.locator("#syncList").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `sync-rows-${engine}-${lang}-${width}-${state}.png`) });
          }
          wrong.push(...(await page.evaluate((width) => {
            const out = [], px = (v) => parseFloat(v) || 0;
            const rows = [...document.querySelectorAll("#syncList .row.pref:not(.auto-backup)")].filter((r) => r.getClientRects().length);
            if (rows.length < 3) out.push(`${rows.length} rows`);
            // a line between every two, the ones in askPreviewRows' box too
            const drawn = [...document.querySelectorAll("#syncList .row")].filter((r) => r.getClientRects().length);
            for (const r of drawn.slice(1)) if (px(getComputedStyle(r).borderTopWidth) !== 1) out.push(`${r.textContent.slice(0, 30)}: no line over it`);
            for (const r of rows) {
              const who = r.querySelector(":scope > .who"), val = r.querySelector(":scope > .val"), name = who.querySelector(".name");
              const what = (name || who).textContent.slice(0, 40), s = getComputedStyle(r), b = r.getBoundingClientRect();
              const left = b.left + px(s.borderLeftWidth) + px(s.paddingLeft), right = b.right - px(s.borderRightWidth) - px(s.paddingRight);
              const w = who.getBoundingClientRect(), v = val.getBoundingClientRect();
              if (b.right > innerWidth + 0.5) out.push(`${what}: the row is ${b.right - innerWidth}px past the window`);
              if (name && name.scrollWidth > name.clientWidth + 1) out.push(`${what}: its title is cut off`);
              // a line held out of sight (its hint) needs no width of its own
              const sub = [...who.querySelectorAll(":scope > .sub")].some((e) => e.textContent && getComputedStyle(e).position !== "absolute" && e.getClientRects().length);
              const need = sub ? 180 : 110;
              if (w.width < Math.min(need, right - left) - 0.5) out.push(`${what}: its words have ${Math.round(w.width)}px`);
              if (who.querySelector(":scope > .sync-follows") && v.top >= w.bottom && need + v.width + px(s.columnGap) <= right - left) out.push(`${what}: its choices are under it with room beside it`);
              for (const c of val.querySelectorAll("button, .segs, .opt")) {
                const k = c.getBoundingClientRect(), say = `${what}: ${JSON.stringify(c.textContent.slice(0, 30))}`;
                if (!k.width) continue;
                if (k.left < left - 0.5 || k.right > right + 0.5) out.push(`${say} at ${Math.round(k.left)} to ${Math.round(k.right)}, the row's inside ${Math.round(left)} to ${Math.round(right)}`);
                if (c.scrollWidth > c.clientWidth + 1) out.push(`${say} is cut off`);
              }
              if (v.width && v.top < w.bottom && v.left < w.right - 0.5) out.push(`${what}: its words run into its buttons`);
              if (width === 980 && v.width && v.top >= w.bottom) out.push(`${what}: its buttons are under its words in a wide window`);
            }
            return out;
          }, width)).map((e) => state + ": " + e), ...errors);
          await ctx.close();
        }
        assert.deepEqual(wrong, []);
      });
    }
  });
}
