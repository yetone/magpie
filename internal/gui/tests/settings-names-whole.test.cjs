// Run with Node's test runner and Playwright on the module path; see README.md.
// Every part of Settings in a narrow window (#11605, and #11536 before it for
// the alerts): a row's choices, button or field kept their width and its name
// gave way, so "Long conversations" was cut at 560px and gone at 420. Now each
// name is whole at 980, 560, 420, 390 and 360px, in all six languages, the
// folds under Advanced open. What doesn't fit beside a name goes on a line of
// its own under it, at the row's end; a name longer than the row wraps.
// Nothing runs past its row and no part scrolls sideways. The API is faked.
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, openPart } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",");
const WIDTHS = [980, 560, 420, 390, 360];

function serve(lang) {
  const settings = {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "provider", totalCurrency: "usd", textSize: 100,
    proxy: "", proxyNow: "none", proxySource: "none", redact: true, redactPersonal: true, redactWords: ["magpie"],
    version: "0.1.900", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", lanURLs: [], featuresOff: [], searchVendors: [], searchAPIs: [],
    vision: "", imageGen: "", imageGenAuto: "codex/gpt-image-2",
    visionModels: [{ id: "codex/gpt-5", name: "GPT-5", provider: "codex", providerName: "Codex" }],
    imageGenModels: [{ id: "codex/gpt-image-2", name: "GPT Image", provider: "codex", providerName: "Codex", icon: "openai", vendorPicks: true }],
    usageAlert: 80, balanceAlert: 5, resetReminder: 36, turnDoneAlert: 300,
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
  return async (route) => {
    const { pathname } = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false,featuresOff:[]};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (pathname === "/api/groups") return json({ groups: [], models: [], pools: [] });
    if (pathname === "/api/plugins/builtin") return json([]);
    if (pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: [], picker: false, movable: [] });
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

// what is wrong with the part's rows as they are laid out now, and their names
const measure = (part) => {
  const wrong = [], names = [];
  for (const row of document.querySelectorAll(`#setPage-${part} .row.pref`)) {
    const name = row.querySelector(":scope > .who > .name"), r = row.getBoundingClientRect(), css = getComputedStyle(row);
    if (!name || !r.width || !name.getClientRects().length || !name.textContent.trim()) continue;
    names.push(row.id || name.textContent.trim());
    const say = (what) => wrong.push(`${name.textContent.trim()}: ${what}`);
    if (name.scrollWidth > name.clientWidth + 1) say(`cut to ${name.clientWidth} of ${name.scrollWidth}px`);
    // a name on more lines breaks between its words, not in one
    name.style.overflowWrap = "normal";
    if (name.scrollWidth > name.clientWidth + 1) say("breaks inside a word");
    name.style.overflowWrap = "";
    const right = r.right - parseFloat(css.paddingRight), left = r.left + parseFloat(css.paddingLeft), who = name.parentElement;
    const words = document.createRange();
    words.selectNodeContents(name);
    const n = words.getBoundingClientRect();
    for (const box of row.children) {
      if (box === who || !box.getClientRects().length || /absolute|fixed/.test(getComputedStyle(box).position)) continue;
      const b = box.getBoundingClientRect();
      if (!b.width) continue;
      if (b.left < left - 1 || b.right > Math.min(right, innerWidth) + 1) say(`${box.className || box.id} runs past the row`);
      if (b.top < n.bottom - 1 && b.bottom > n.top + 1 && b.left < n.right && b.right > n.left) say("what the row holds lies over its name");
    }
    // nor does a choice, a field or a button in them
    for (const c of row.querySelectorAll("button, input, select, .opt")) {
      const b = c.getBoundingClientRect();
      if (!b.width || !c.getClientRects().length || c.closest("[hidden]") || /absolute|fixed/.test(getComputedStyle(c).position)) continue;
      // a button's own padding may stand out, a field's edge may not
      const out = c.tagName === "INPUT" ? 1 : 8;
      if (b.left < left - out || b.right > Math.min(right + out, innerWidth)) say(`${c.textContent.trim() || c.placeholder || c.className} runs past the row`);
    }
    // what fits beside the name stays there: a long hint under the name
    // doesn't send it to a line of its own. A row that asks for a wider name
    // (Update channel's 14em) goes under it sooner
    const held = [...row.children].filter((c) => c !== who && c.getClientRects().length && !/absolute|fixed/.test(getComputedStyle(c).position)).map((c) => c.getBoundingClientRect()).filter((b) => b.width);
    const wide = (boxes, gap) => boxes.reduce((w, b) => w + b.width + gap, 0);
    if (getComputedStyle(who).flexBasis === "auto" && held.some((b) => b.top >= who.getBoundingClientRect().bottom)
      && n.right + wide(held, parseFloat(css.columnGap) || 0) < right - 1) say("what fits beside the name is under it");
    // a hint held out of sight takes no room
    const sub = who.querySelector(":scope > .sub");
    if (sub && getComputedStyle(sub).position === "absolute" && sub.getBoundingClientRect().width > 1) say("its hidden hint takes room");
    // the form for a new masking rule is one line where its field keeps 100px
    const form = row.querySelector(":scope > .rule-add"), field = form?.querySelector(":scope > .rule-match");
    if (field?.getClientRects().length) {
      const rest = [...form.children].filter((c) => c !== field && c.getClientRects().length).map((c) => c.getBoundingClientRect()), f = field.getBoundingClientRect();
      if (rest.some((b) => b.top >= f.bottom || b.bottom <= f.top) && 100 + wide(rest, parseFloat(getComputedStyle(form).columnGap) || 0) < form.clientWidth - 1) say("its form takes a second line");
    }
  }
  if (document.documentElement.scrollWidth > innerWidth) wrong.push("the page scrolls sideways");
  return { wrong, names };
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: every name in Settings is whole in a narrow window`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      // tall enough for a whole part: the page isn't scrolled for it
      const page = await (await browser.newContext({ viewport: { width: 980, height: 6000 }, reducedMotion: "reduce", timezoneId: "Asia/Shanghai" })).newPage();
      page.setDefaultTimeout(20000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.addInitScript(() => Object.defineProperty(navigator, "platform", { get: () => "MacIntel" }));
      await page.route("**/*", serve(lang));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=general");
      await settingsDrawn(page);
      const wrong = [], seen = new Set();
      for (const part of await page.$$eval("[id^=setTab-]", (l) => l.filter((b) => !b.hidden).map((b) => b.dataset.set))) {
        await page.setViewportSize({ width: 980, height: 6000 });
        await openPart(page, part);
        await page.locator(`#setPage-${part}`).waitFor();
        await settingsDrawn(page);
        // its folds open
        await page.evaluate((p) => { for (const d of document.querySelectorAll(`#setPage-${p} details`)) d.open = true; }, part);
        await settingsDrawn(page);
        for (const width of WIDTHS) {
          await page.setViewportSize({ width, height: 6000 });
          let got;
          for (let i = 0; i < 10; i++) {
            got = await page.evaluate(measure, part);
            if (!got.wrong.length) break;
            await page.waitForTimeout(50);
          }
          for (const n of got.names) seen.add(n);
          wrong.push(...got.wrong.map((g) => `${part} ${width}px ${g}`));
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.locator(`#setPage-${part}`).screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${part}.png`) });
          }
        }
      }
      if (process.env.SHOW_ROWS) console.log(`ROWS ${lang} ${seen.size}: ${[...seen].join(" | ")}`);
      // the reported rows were among them
      for (const id of ["fullContextRow", "textSizeRow", "trayActivityRow", "openWindowRow", "visionMcpRow", "imageMcpRow", "searcherRow", "retryAfterCapRow", "keepHeldAfterRow", "pluginProxyRow", "syncProxyRow", "gatewayKeepMBRow", "trayCurrencyRow"]) assert.ok(seen.has(id), `${id} wasn't measured`);
      assert.deepEqual(wrong, []);
      assert.deepEqual(errors, []);
    });
  }
}
