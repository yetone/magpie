// Run with Node's test runner and Playwright on the module path; see README.md.
// A model billed double in its peak hours says whether now is in them
// (yapechan on Discord: 希望针对DeepSeek模型增加闲时和忙时的标记。不同供应商闲时
// 忙时对应的北京时间是不同的). The provider editor's model chips carry a small
// grey tag, Peak or Off-peak, its title saying when that changes and the
// vendor's peak hours in the user's own time (Beijing's here: DeepSeek's
// 01:00–04:00 and 06:00–10:00 UTC are 09:00–12:00 and 14:00–18:00). The
// tag changes as the time passes, on the 30s timer, past the times
// /api/providers gave, holidays counted there. A model at one price all
// day has none. Grey as the context badge, no stripe, within a narrow
// window. Every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const utc = (s) => Date.parse(s + ":00Z");
// Thursday 2026-10-29, 10:30 in Beijing: in the morning's peak hours
const start = utc("2026-10-29T02:30");
const list = { input: 0.14, output: 0.28, cache_read: 0.028, cache_write: 0, peak: "deepseek" };
const peakHours = {
  now: true,
  changes: ["2026-10-29T04:00", "2026-10-29T06:00", "2026-10-29T10:00", "2026-10-30T01:00", "2026-10-30T04:00", "2026-10-30T06:00", "2026-10-30T10:00", "2026-11-02T01:00"].map(utc),
  hours: [[1, 4], [6, 10]],
};
const wbPeakHours = { ...peakHours, credits: true };
const deepseek = {
  id: "deepseek", name: "DeepSeek", icon: "generic", host: "api.deepseek.com", chat: "https://api.deepseek.com/v1", responses: "", anthropic: "", catalog: "",
  models: [
    { id: "deepseek-v4-flash", name: "DeepSeek V4 Flash", on: false, list, peakHours },
    { id: "plain", name: "Plain", on: false, list: { input: 1, output: 2, cache_read: 0, cache_write: 0 } },
  ],
  chosen: [], fetched: new Date(start - 3600e3).toISOString(), agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
};
const workbuddy = {
  id: "workbuddy", name: "WorkBuddy", icon: "workbuddy-color", host: "", chat: "plugin://workbuddy/v1", responses: "", anthropic: "", catalog: "",
  models: [
    { id: "deepseek-v4.1-flash", name: "Deepseek-V4.1-Flash", on: false, rate: 0.11, list: { input: 0.15, output: 0.6, cache_read: 0.003, cache_write: 0 }, peakHours: wbPeakHours },
    { id: "deepseek-v4-pro", name: "Deepseek-V4-Pro", on: false, rate: 0.51, list: { input: 0.4, output: 1.2, cache_read: 0.04, cache_write: 0 }, peakHours: wbPeakHours },
    { id: "glm-5.3", name: "GLM-5.3", on: false, rate: 0.79 },
  ],
  chosen: [], fetched: new Date(start - 3600e3).toISOString(), agents: [], fallback: [], headers: {},
  key: { set: false, masked: "" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
};

function serve(lang) {
  const providers = { providers: [deepseek, workbuddy], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// each language's tag, and the holiday words its hours end with
const words = {
  en: { peak: "Peak", off: "Off-peak", holiday: "except on Chinese public holidays" },
  zh: { peak: "高峰", off: "闲时", holiday: "中国法定节假日除外" },
  "zh-TW": { peak: "尖峰", off: "離峰", holiday: "中國法定節假日除外" },
  ja: { peak: "ピーク", off: "オフピーク", holiday: "中国の法定休日を除く" },
  de: { peak: "Spitzenzeit", off: "Nebenzeit", holiday: "außer an chinesischen Feiertagen" },
  ko: { peak: "혼잡", off: "비혼잡", holiday: "중국 공휴일 제외" },
};
const keys = ["Peak", "Off-peak", "Peak hours now: billed at {n}× its list price till {time}", "Off-peak now: its list price till {time}",
  "Peak hours now: full credits ({rate}) till {time}", "Off-peak now: half credits ({rate}) till {time}",
  "Peak hours now: full credits till {time}", "Off-peak now: half credits till {time}",
  "Peak hours, in your time: {hours}",
  "{hours}, Monday to Friday", "{hours}, Sunday to Thursday", "{hours}, Tuesday to Saturday", "{hours}, except on Chinese public holidays",
  "Off-peak price, the list's or one set here: the Usage page doubles it in the peak hours, in your time {hours}"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: a DeepSeek model says whether it is in its peak hours now`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const context = await browser.newContext({ viewport: { width: 480, height: 800 }, reducedMotion: "reduce", timezoneId: "Asia/Shanghai" });
      await context.clock.install({ time: start });
      const page = await context.newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-model-peak-tag.png`) });
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));

      await page.goto("http://magpie.test/?view=providers");
      const editor = page.locator("#modal:not([hidden]) .editor");
      await page.locator(".row.provider", { hasText: "DeepSeek" }).click();
      const tag = editor.locator(".mchips .mchip .badge.peak");
      const tags = () => editor.locator(".mchips .mchip").evaluateAll((cs) => cs.map((c) => [c.dataset.model, c.querySelector(".badge.peak")?.textContent ?? null]));
      await page.waitForFunction(() => document.querySelector(".mchip .badge.peak")?.textContent);

      // 10:30 in Beijing: peak till 12:00; the plain model has no tag
      assert.deepEqual(await tags(), [["deepseek-v4-flash", w.peak], ["plain", null]]);
      let title = await tag.getAttribute("title");
      assert.match(title, /12:00/, "when it ends, in Beijing's time");
      assert.match(title, /09:00–12:00/);
      assert.match(title, /14:00–18:00/);
      assert.ok(title.includes(w.holiday), title);
      assert.doesNotMatch(title, /UTC|01:00|06:00/, "never UTC");
      if (lang === "en") assert.equal(title, "Peak hours now: billed at 2× its list price till 12:00\nPeak hours, in your time: 09:00–12:00 and 14:00–18:00, Monday to Friday, except on Chinese public holidays");
      if (lang === "zh") assert.equal(title, "现为高峰时段：按官方价格的 2 倍计费，至 12:00\n高峰时段（你的时间）：周一至周五 09:00–12:00 和 14:00–18:00（中国法定节假日除外）");

      // grey and small as the context badge, not uppercased, no stripe, and
      // within the chip at a narrow width
      const look = await tag.evaluate((b) => {
        const s = getComputedStyle(b), ctx = document.createElement("span");
        ctx.className = "badge ctx";
        b.parentNode.append(ctx);
        const c = getComputedStyle(ctx), out = { color: s.color, bg: s.backgroundColor, ctxColor: c.color, ctxBg: c.backgroundColor, size: s.fontSize, upper: s.textTransform, image: s.backgroundImage };
        ctx.remove();
        const chip = b.closest(".mchip").getBoundingClientRect(), box = b.closest(".mchips").getBoundingClientRect(), r = b.getBoundingClientRect();
        out.inside = r.right <= chip.right + 0.5 && chip.right <= box.right + 0.5 && r.height < 20;
        return out;
      });
      assert.equal(look.color, look.ctxColor, "grey as the context badge");
      assert.equal(look.bg, look.ctxBg);
      assert.equal(look.image, "none", "no gradient");
      assert.equal(look.size, "9px");
      assert.equal(look.upper, "none");
      assert.ok(look.inside, "the tag fits its chip");
      const border = await page.evaluate(() => [...document.querySelectorAll(".mchip, .mchip *")].map((e) => getComputedStyle(e).borderLeftWidth).filter((b) => parseFloat(b) > 1));
      assert.deepEqual(border, [], "no border stripes");

      // 12:00:30 in Beijing: the lunch hours, off-peak till 14:00, drawn by
      // the 30s timer without the list asked again
      await page.clock.setSystemTime(utc("2026-10-29T04:00") + 30e3);
      await page.clock.runFor(30e3);
      await page.waitForFunction((off) => document.querySelector(".mchip .badge.peak")?.textContent === off, w.off);
      title = await tag.getAttribute("title");
      assert.match(title, /14:00/);
      if (lang === "en") assert.match(title, /^Off-peak now: its list price till 14:00\n/);
      if (lang === "zh") assert.match(title, /^现为闲时：按官方价格计费，至 14:00\n/);

      // Friday 19:00 in Beijing: off-peak over the weekend, till Monday
      // 09:00, its day said (WebKit's English puts "at" before the hour)
      await page.clock.setSystemTime(utc("2026-10-30T11:00"));
      await page.clock.runFor(30e3);
      await page.waitForFunction(() => /09:00/.test(document.querySelector(".mchip .badge.peak")?.title.split("\n")[0]));
      assert.equal(await tag.textContent(), w.off);
      if (lang === "en") assert.match(await tag.getAttribute("title"), /^Off-peak now: its list price till Mon, Nov 2(,| at) 09:00\n/);

      // WorkBuddy China's DeepSeek models: credit peak hours (0.11× / 0.055×,
      // 0.51× / 0.255×, Mon-Fri 09:00-12:00 & 14:00-18:00, no holiday clause)
      await page.clock.setSystemTime(start);
      await page.locator("#modal .eback").click();
      await page.locator("#modal").waitFor({ state: "hidden" });
      await page.locator(".row.provider", { hasText: "WorkBuddy" }).click();
      await page.waitForFunction(() => document.querySelectorAll(".mchip .badge.peak").length === 2);
      assert.deepEqual(await tags(), [["deepseek-v4.1-flash", w.peak], ["deepseek-v4-pro", w.peak], ["glm-5.3", null]]);
      const wbFlash = editor.locator('.mchips .mchip[data-model="deepseek-v4.1-flash"] .badge.peak');
      const wbPro = editor.locator('.mchips .mchip[data-model="deepseek-v4-pro"] .badge.peak');
      const wbPeakTitle = await wbFlash.getAttribute("title");
      assert.match(wbPeakTitle, /0\.11×/);
      assert.match(wbPeakTitle, /12:00/);
      assert.match(wbPeakTitle, /09:00–12:00/);
      assert.match(wbPeakTitle, /14:00–18:00/);
      assert.ok(!wbPeakTitle.includes(w.holiday), wbPeakTitle);
      assert.match(await wbPro.getAttribute("title"), /0\.51×/);
      if (lang === "en") assert.equal(wbPeakTitle, "Peak hours now: full credits (0.11×) till 12:00\nPeak hours, in your time: 09:00–12:00 and 14:00–18:00, Monday to Friday");
      if (lang === "zh") assert.equal(wbPeakTitle, "现为高峰时段：按原价积分（0.11×）计费，至 12:00\n高峰时段（你的时间）：周一至周五 09:00–12:00 和 14:00–18:00");

      await page.clock.setSystemTime(utc("2026-10-29T04:00") + 30e3);
      await page.clock.runFor(30e3);
      await page.waitForFunction((off) => document.querySelector('.mchip[data-model="deepseek-v4.1-flash"] .badge.peak')?.textContent === off, w.off);
      const wbOffTitle = await wbFlash.getAttribute("title");
      assert.match(wbOffTitle, /0\.055×/);
      assert.match(wbOffTitle, /14:00/);
      assert.match(await wbPro.getAttribute("title"), /0\.255×/);
      if (lang === "en") assert.match(wbOffTitle, /^Off-peak now: half credits \(0\.055×\) till 14:00\n/);
      if (lang === "zh") assert.match(wbOffTitle, /^现为闲时：积分 5 折（0\.055×），至 14:00\n/);

      const missing = await page.evaluate(([ks, l]) => l === "en" ? [] : ks.filter((k) => !I18N[l][k]), [keys, lang]);
      assert.deepEqual(missing, [], "every string in this language");
      assert.deepEqual(errors, []);
    });
  }
}
