// Run with Node's test runner and Playwright on the module path; see README.md.
// Off first, On on the right, in every switch Settings draws (LeiCheng42 on
// X: "开启统一放在最右边"). Gateway read 开启|已暂停 beside rows of
// 关闭|开启, Gateway mode Automatic|On|Off and a Codex account's warm-up
// time Same|Own|Off (that one is in Codex's editor: warm-at-own.test.cjs
// holds its order). Every Settings tab is opened, in the app and in a
// browser (magpie web draws Gateway mode), and every segmented control on
// it is read: one with Off (or Paused, or Hide) has it first, after only an
// Automatic that is the default (Proxy: Auto | Off | Custom), and On (or
// Show) after it. In all five languages, Chromium and WebKit; the API is
// faked. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function server(lang, web) {
  const s = {
    theme: "light", lang, web, tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "/config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false, wsl: true,
    gatewayMode: "", gatewayOn: false, gatewayWhy: "",
    visionModels: [], imageGenModels: [], workbuddyCheckins: [],
    lan: false, lanURLs: [], allowIPs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: s.fx });
    if (url.pathname === "/api/settings") return json(s);
    if (url.pathname === "/api/settings/https") return json({ on: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// every segmented control in Settings: its row's id and its options' words,
// and the ones whose Off comes after an option or whose On comes before Off
const readSegs = (page) => page.evaluate(() => {
  const off = new Set([t("Off"), t("Paused"), t("Hide")]), on = new Set([t("On"), t("Show")]);
  const auto = new Set([t("Auto"), t("Automatic")]); // the default may lead (Proxy, Gateway mode)
  const all = [], wrong = [];
  for (const box of document.querySelectorAll("#view-settings .segs")) {
    const words = [...box.querySelectorAll(".opt")].map((b) => b.textContent.trim());
    const where = (box.closest(".row")?.id || box.id || box.parentElement?.id || "?") + ": " + words.join(" | ");
    const o = words.findIndex((w) => off.has(w)), n = words.findIndex((w) => on.has(w));
    if (o < 0 && n < 0) continue;
    all.push(where);
    const first = auto.has(words[0]) ? 1 : 0;
    if (o > first || (n >= 0 && o >= 0 && n < o) || (n === first && words.length > first + 1)) wrong.push(where);
  }
  return { all, wrong };
});

const LANGS = ["en", "zh", "zh-TW", "ja", "de"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Settings' switches read Off, then On (LeiCheng42)", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const web of [false, true]) {
        await t.test(`${lang}, ${web ? "browser" : "app"}`, async () => {
          const page = await (await browser.newContext({ viewport: { width: 980, height: 760 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => { if (engine === "webkit" && /due to access control checks/.test(e.message)) return; errors.push(e.message); });
          await page.route("**/*", server(lang, web));
          await watchSettingsReads(page);
          await page.goto("http://magpie.test/?view=settings&tab=general");
          await settingsDrawn(page);
          await page.locator("#gatewayPauseSegs .opt").first().waitFor({ state: "attached" });
          if (web) await page.locator("#gatewayModeSegs .opt").first().waitFor({ state: "attached" });
          const seen = new Set(), wrong = new Set();
          const take = async () => { const r = await readSegs(page); r.all.forEach((x) => seen.add(x)); r.wrong.forEach((x) => wrong.add(x)); };
          await take();
          let tabs = 0;
          for (const tab of await page.locator("#view-settings [role=tab]").all()) {
            if (!(await tab.isVisible())) continue;
            tabs++;
            await tab.click();
            await page.waitForTimeout(150);
            await take();
          }
          assert(tabs >= 3, `only ${tabs} Settings tabs`);
          assert.deepEqual([...wrong], [], "Off first, On after it");
          // the reporter's rows were read, and enough of the rest to mean it
          const ids = [...seen].map((x) => x.split(":")[0]);
          for (const id of ["gatewayPauseRow", "colorblindRow", "reduceMotionRow", "loginRow", "quitAskRow", "restoreQuitRow", ...(web ? ["gatewayModeRow"] : [])])
            assert(ids.includes(id), `${id} not read: ${ids.join(", ")}`);
          assert(seen.size >= 20, `only ${seen.size} switches read`);
          assert.deepEqual(errors, []);
          await page.context().close();
        });
      }
    }
  });
}
