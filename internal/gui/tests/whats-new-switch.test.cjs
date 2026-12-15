// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings → When to show what's new (humorce on Discord; Alex on Discord
// before): a menu under the What's new row, Off, Before updating (the
// default) and After updating, saved as whatsNew.
//   - Before updating: Restart to update asks first, with the notes; the
//     restart's first start opens nothing by itself.
//   - After updating: Restart to update restarts at once; the new version's
//     first start opens the notes, once.
//   - Off: Restart to update restarts at once, and nothing opens by itself.
//   - The old switch turned off (noWhatsNew, no whatsNew) reads as Off.
//   - The What's new row's Open opens the notes on each of them.
// A pick moves nothing on the page. Every language, Chromium and WebKit,
// wide and narrow; the API is faked, answering /api/whatsnew as
// whatsNew.get does.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

// the row's words in every language, written out so a lost key shows
const words = {
  en: { name: "When to show what's new", off: "Off", before: "Before updating", after: "After updating" },
  zh: { name: "何时显示更新内容", off: "关闭", before: "更新前", after: "更新后" },
  "zh-TW": { name: "何時顯示更新內容", off: "關閉", before: "更新前", after: "更新後" },
  ja: { name: "新機能を表示するタイミング", off: "オフ", before: "アップデート前", after: "アップデート後" },
  de: { name: "Neuigkeiten anzeigen", off: "Aus", before: "Vor dem Update", after: "Nach dem Update" },
};

// as Settings.WhatsNewWhen
const when = (s) => ["off", "before", "after"].includes(s.whatsNew) ? s.whatsNew : s.noWhatsNew ? "off" : "before";

// ctl.cur: the saved settings; ctl.inApp: the version running came by
// Restart to update (whatsNew.get's updated-in-app marker); ctl.seen: the
// notes popped up on this version already
function serve(lang, ctl) {
  const payload = () => ({
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd",
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    ...ctl.cur,
    version: ctl.current, dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: payload(), fx: payload().fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        ctl.saves.push(body);
        // as settingsapi.Merge: the one changed decides, the other follows
        const next = { ...ctl.cur, ...body };
        if ((body.whatsNew ?? ctl.cur.whatsNew ?? "") !== (ctl.cur.whatsNew ?? "")) next.noWhatsNew = next.whatsNew === "off";
        ctl.cur = next;
      }
      return json(payload());
    }
    if (url.pathname === "/api/update") return json({ state: "ready", current: ctl.current, latest: "0.1.605", notes: "- Five.", url: "https://example.invalid/r" });
    if (url.pathname === "/api/update/notes") return json({ latest: "0.1.605", releases: [{ version: "0.1.605", notes: "- Five." }] });
    if (url.pathname === "/api/update/install") {
      ctl.installs++;
      return json({});
    }
    if (url.pathname === "/api/whatsnew") {
      const all = url.searchParams.has("all"), w = when(ctl.cur);
      ctl.asked.push(all ? "all" : "start");
      const show = !all && !ctl.seen && w !== "off" && (!ctl.inApp || w === "after");
      return json({ show, current: ctl.current, releases: show || all ? [{ version: ctl.current, notes: "- Four." }] : [] });
    }
    if (url.pathname === "/api/whatsnew/seen") { ctl.seen++; return route.fulfill({ status: 204 }); }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// wheel a row into sight, as a user would; a click must then not move the page
async function showRow(page, row) {
  await page.locator("#view-settings").hover();
  for (let i = 0; i < 60; i++) {
    const box = await row.boundingBox();
    const view = await page.locator("#view-settings").boundingBox();
    if (box && view && box.y >= view.y + 4 && box.y + box.height <= view.y + view.height - 4) break;
    await page.mouse.wheel(0, 180);
    await page.waitForTimeout(16);
  }
  await page.waitForTimeout(250);
}
const scrolls = (page) => page.evaluate(() => [window.scrollY, document.scrollingElement.scrollTop, ...[...document.querySelectorAll(".view")].map((v) => v.scrollTop)].join(","));
const until = async (page, ok, what) => {
  for (let i = 0; i < 80 && !ok(); i++) await page.waitForTimeout(25);
  assert(ok(), what);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    for (const width of [900, 420]) {
      test(`${engine} ${lang} ${width}px: when what's new shows is picked in Settings`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const open = async (ctl) => {
          const page = await (await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
          await page.route("**/*", serve(lang, ctl));
          await watchSettingsReads(page);
          await page.goto("http://magpie.test/?view=settings&tab=about");
          await settingsDrawn(page); // rows found are the ones that stay (#1659)
          const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
          return { page, errors, tr };
        };
        const dialog = (page) => page.locator("#modal .editor.whatsnew:not(.update-ask)");
        const shut = async (page) => {
          await page.keyboard.press("Escape");
          await page.locator("#modal").waitFor({ state: "hidden" });
        };
        // a start: the notes open by themselves or not, asked once
        const started = async (page, ctl, shows, what, seen = shows ? 1 : 0) => {
          await until(page, () => ctl.asked.includes("start"), "the start's ask");
          if (shows) {
            await dialog(page).waitFor();
            assert.equal(ctl.seen, seen, what + ": shown once");
            await shut(page);
          } else {
            await page.waitForTimeout(400);
            assert.equal(await dialog(page).count(), 0, what + ": the notes opened by themselves");
            assert.equal(ctl.seen, seen, what);
          }
        };
        const pickBtn = (page) => page.locator("#about .row.pref.whatsnew-auto-row button.pref-pick");
        const drawn = async (page, name, v) => {
          const pick = pickBtn(page);
          // whatsnew.js fills it in once it is in, after the page's first draw
          await page.waitForFunction((n) => document.querySelector("#about .whatsnew-auto-row button.pref-pick span")?.textContent === n, name).catch(() => {});
          assert.equal(await pick.locator("span").textContent(), name);
          assert.equal(await pick.getAttribute("data-value"), v);
          // the name isn't clipped
          const m = await pick.evaluate((b) => ({ span: b.querySelector("span").getBoundingClientRect().width, text: b.querySelector("span").scrollWidth }));
          assert(m.text <= Math.ceil(m.span) + 1, `${name} is clipped (${m.text}px in ${m.span}px)`);
        };
        const choose = async (page, ctl, name, v) => {
          const pick = pickBtn(page);
          await showRow(page, pick);
          const before = await scrolls(page), n = ctl.saves.length;
          await pick.click();
          await page.locator(".proto-menu").waitFor();
          assert.deepEqual(await page.locator(".proto-menu .pm-item").allTextContents(), [w.off, w.before, w.after], "Off first");
          await page.locator(".proto-menu").getByRole("menuitemradio", { name, exact: true }).click();
          await until(page, () => ctl.saves.length === n + 1, "saved once");
          assert.equal(ctl.saves.at(-1).whatsNew, v);
          await page.waitForFunction((n) => document.querySelector("#about .whatsnew-auto-row button.pref-pick span")?.textContent === n, name);
          assert.equal(await scrolls(page), before, "the pick must not scroll the page");
        };
        // About's Restart to update: asks first with the notes, or restarts
        const restart = async (page, ctl, asks, what) => {
          const b = page.locator("#about").getByRole("button", { name: await page.evaluate(() => t("Restart to update")), exact: true });
          await showRow(page, b);
          const n = ctl.installs;
          await b.click();
          const ask = page.locator("#modal .update-ask");
          if (asks) {
            await ask.waitFor();
            assert.equal(await ask.locator(".ehead b").textContent(), await page.evaluate(() => t("Update to {v}", { v: "v0.1.605" })));
            assert.equal(ctl.installs, n, what + ": restarted before the ask was answered");
            await ask.getByRole("button", { name: await page.evaluate(() => t("Later")), exact: true }).click();
            await page.locator("#modal").waitFor({ state: "hidden" });
          } else {
            await until(page, () => ctl.installs === n + 1, what + ": didn't restart at once");
            assert.equal(await ask.count(), 0, what + ": asked first");
          }
        };
        // the What's new row's Open opens the notes, whatever is picked
        const notesOpen = async (page, what) => {
          const b = page.locator("#about .row.pref.whatsnew-row").getByRole("button", { name: await page.evaluate(() => t("Open")), exact: true });
          await showRow(page, b);
          await b.click();
          await dialog(page).waitFor();
          assert.equal(await dialog(page).locator(".ehead b").textContent(), await page.evaluate(() => t("What's new in {v}", { v: "v0.1.604" })), what);
          await shut(page);
        };

        // never chosen: Before updating, today's way
        {
          const ctl = { cur: {}, current: "0.1.604", inApp: false, seen: 0, installs: 0, asked: [], saves: [] };
          const { page, errors } = await open(ctl);
          // an update put in outside magpie had no ask: shown on its first start
          await started(page, ctl, true, "Before, updated outside magpie");
          const row = page.locator("#about .row.pref.whatsnew-auto-row");
          assert.equal(await row.locator(".name").textContent(), w.name);
          assert.equal(await row.locator(".sub").count(), 0, "no line under it");
          assert.equal(await row.locator("select").count(), 0, "the app's menu, not a native one");
          assert.equal(await row.evaluate((r) => r.previousElementSibling.classList.contains("whatsnew-row")), true, "right under the What's new row");
          await drawn(page, w.before, "before");
          await restart(page, ctl, true, "Before");
          await notesOpen(page, "Before");
          assert.deepEqual(errors, []);

          // After updating: Restart to update restarts at once, and the
          // new version's first start shows the notes, once
          await choose(page, ctl, w.after, "after");
          assert.equal(ctl.saves.at(-1).noWhatsNew, false, "the old switch is sent as it was");
          await restart(page, ctl, false, "After");
          Object.assign(ctl, { current: "0.1.605", inApp: true, seen: 0, asked: [] });
          await page.reload();
          await settingsDrawn(page);
          await started(page, ctl, true, "After, after a restart to update");
          await drawn(page, w.after, "after");
          ctl.asked = [];
          await page.reload();
          await settingsDrawn(page);
          await started(page, ctl, false, "After, a second start", 1);
          ctl.seen = 0;
          ctl.current = "0.1.604";
          await notesOpen(page, "After");

          // Off: no ask, nothing by itself, Open still opens them
          await choose(page, ctl, w.off, "off");
          await restart(page, ctl, false, "Off");
          Object.assign(ctl, { inApp: false, seen: 0, asked: [] });
          await page.reload();
          await settingsDrawn(page);
          await started(page, ctl, false, "Off, updated outside magpie");
          await drawn(page, w.off, "off");
          await notesOpen(page, "Off");
          // the menu ticks the one chosen
          await pickBtn(page).click();
          assert.equal(await page.locator(".proto-menu .pm-item.on").textContent(), w.off);
          await page.keyboard.press("Escape");

          // Before again: asks again, and the restart's start keeps quiet
          await choose(page, ctl, w.before, "before");
          await restart(page, ctl, true, "Before again");
          Object.assign(ctl, { inApp: true, seen: 0, asked: [] });
          await page.reload();
          await settingsDrawn(page);
          await started(page, ctl, false, "Before, after a restart to update");
          const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          assert(over <= 0, `the page scrolls sideways by ${over}px`);
          assert.deepEqual(errors, []);
          await page.close();
        }

        // the old switch turned off, from before the menu: Off, never asked
        // over, the restart at once
        {
          const ctl = { cur: { noWhatsNew: true }, current: "0.1.604", inApp: false, seen: 0, installs: 0, asked: [], saves: [] };
          const { page, errors } = await open(ctl);
          await started(page, ctl, false, "the old switch off");
          await drawn(page, w.off, "off");
          await restart(page, ctl, false, "the old switch off");
          await notesOpen(page, "the old switch off");
          assert.equal(ctl.saves.length, 0, "nothing saved by itself");
          assert.deepEqual(errors, []);
          await page.close();
        }
      });
    }
  }
}
