// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Allowances › Alerts in a narrow window (#11536): the fields and
// choices beside a row's name took its room, so "Reset reminder" read as "R…"
// and Bark, Telegram, Pushover and DingTalk lost letters below 480px. Now each
// row's name is whole at 980, 420, 390 and 360px, in all six languages, with
// nothing set and with every channel and alert set: a channel's fields go on
// more lines beside its name, a row's choices on a line of their own under it,
// and only when they don't fit beside it, the highlight on the one picked.
// Nothing runs past its row and the page doesn't scroll sideways. The two
// servers' rows under Advanced are held to the same. Chromium and WebKit; the
// API is faked. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",");
const WIDTHS = [980, 420, 390, 360];
const CHANNELS = ["barkRow", "telegramRow", "discordRow", "pushoverRow", "dingtalkRow", "serverchanRow", "ntfyRow"];
const CHOICES = ["usageAlertRow", "balanceAlertRow", "resetReminderRow", "checkinAlertRow", "turnDoneRow"];
const SERVERS = ["telegramApiRow", "ntfyServerRow"];
const STATES = {
  "nothing set": { usageAlert: 0, balanceAlert: 0, resetReminder: 0, turnDoneAlert: 0 },
  // a reminder and a task length of the user's own are one choice more
  "all set": {
    usageAlert: 80, balanceAlert: 5, resetReminder: 36, turnDoneAlert: 300, barkDaily: "20:00",
    barkKeySet: true, telegramSet: true, discordSet: true, pushoverSet: true, dingtalkSet: true, serverChanSet: true,
    ntfySet: true, ntfyTokenSet: true, ntfyServer: "https://ntfy.example.com",
  },
};

function serve(lang, state) {
  const settings = {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", proxy: "", redact: true, redactWords: [],
    version: "0.1.900", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", proxyNow: "none", proxySource: "none",
    visionModels: [], imageGenModels: [], lanURLs: [], featuresOff: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false }, ...STATES[state],
  };
  return async (route) => {
    const { pathname } = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false,featuresOff:[]};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

// what is wrong with the rows as they are laid out now
const measure = ({ rows, choices }) => {
  const wrong = [];
  for (const id of rows) {
    const row = document.getElementById(id), r = row.getBoundingClientRect(), css = getComputedStyle(row);
    const name = row.querySelector(".name"), box = row.lastElementChild;
    const say = (what) => wrong.push(`${name.textContent}: ${what}`);
    if (!r.width) { say("isn't shown"); continue; }
    if (name.scrollWidth > name.clientWidth + 1) say(`cut to ${name.clientWidth} of ${name.scrollWidth}px`);
    const left = r.left + parseFloat(css.paddingLeft), right = r.right - parseFloat(css.paddingRight);
    for (const e of [name, box, ...box.querySelectorAll("input, button, code, span")]) {
      const b = e.getBoundingClientRect();
      if (b.width && (b.left < left - 1 || b.right > Math.min(right, innerWidth) + 1)) say(`${e.className || e.id} runs past the row`);
    }
    const words = document.createRange();
    words.selectNodeContents(name);
    const n = words.getBoundingClientRect(), b = box.getBoundingClientRect();
    const under = b.top >= n.bottom - 1, room = right - left - Math.ceil(n.width) - parseFloat(css.columnGap);
    if (!under && b.left < n.right) say("what the row holds lies over its name");
    // a strip too long for the row's whole line fills each of its lines, the
    // highlight on the one picked
    for (const s of box.querySelectorAll(".segs")) {
      const k = s.getBoundingClientRect(), ends = new Map();
      for (const o of s.querySelectorAll(":scope > .opt")) { const e = o.getBoundingClientRect(); ends.set(Math.round(e.top), Math.max(ends.get(Math.round(e.top)) || 0, e.right)); }
      for (const e of ends.values()) if (k.right - e > 3) say(`a line of its choices ends ${Math.round(k.right - e)}px short`);
      const on = s.querySelector(":scope > .opt.on").getBoundingClientRect(), th = s.querySelector(":scope > .thumb").getBoundingClientRect();
      if (["left", "top", "width", "height"].some((k) => Math.abs(on[k] - th[k]) > 1)) say("the highlight is off its choice");
    }
    if (!choices.includes(id)) { if (under) say("its fields left its line"); continue; }
    if (under && b.width <= room - 1) say(`its choices went under it with ${Math.round(room)}px beside it for ${Math.round(b.width)}`);
    if (right - b.right > 1) say("its choices aren't at the row's end");
  }
  if (document.documentElement.scrollWidth > innerWidth) wrong.push("the page scrolls sideways");
  return wrong;
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) for (const state of Object.keys(STATES)) {
    test(`${engine} ${lang}, ${state}: the alerts' names are whole in a narrow window`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      // tall enough for the whole list: the page isn't scrolled for it
      const page = await (await browser.newContext({ viewport: { width: 980, height: 2600 }, reducedMotion: "reduce", timezoneId: "Asia/Shanghai" })).newPage();
      page.setDefaultTimeout(20000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, state));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=usage");
      await settingsDrawn(page);
      await page.locator("#barkBox button").first().waitFor();
      if (!await page.locator("#telegramApiRow").isVisible()) await page.locator("#usageMore > summary").click();
      await page.locator("#ntfyServerBox button").first().waitFor();
      const daily = state === "all set" ? ["barkDailyRow"] : [];
      const rows = [...CHOICES, ...CHANNELS, ...daily, ...SERVERS];
      assert.deepEqual(await page.$$eval("#alertList > .row", (l) => l.filter((e) => e.getClientRects().length).map((e) => e.id)), rows.slice(0, -2), "a row this test doesn't know");
      const wrong = [];
      for (const width of WIDTHS) {
        await page.setViewportSize({ width, height: 2600 });
        let got;
        for (let i = 0; i < 20; i++) {
          got = await page.evaluate(measure, { rows, choices: [...CHOICES, ...daily] });
          if (!got.length) break;
          await page.waitForTimeout(50);
        }
        wrong.push(...got.map((g) => `${width}px ${g}`));
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          const name = `${engine}-${lang}-${width}-${state.replace(" ", "-")}`;
          await page.locator("#alertList").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${name}.png`) });
          await page.locator("#usageMore").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${name}-advanced.png`) });
        }
      }
      assert.deepEqual(wrong, []);
      assert.deepEqual(errors, []);
    });
  }
}
