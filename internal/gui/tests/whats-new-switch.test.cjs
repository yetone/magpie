// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings → Show what's new after updates (Alex on Discord): on by
// default, under the What's new row. Off is saved as noWhatsNew, and the
// app then answers the start's ask with show false, so no dialog opens;
// the What's new row still opens the notes. On again saves it back. A
// click moves nothing. English and Chinese, Chromium and WebKit; the API
// is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

const words = {
  en: { name: "Show what's new after updates", off: "Off", on: "On", open: "Open", title: "What's new in v0.1.604" },
  zh: { name: "更新后显示更新内容", off: "关闭", on: "开启", open: "打开", title: "v0.1.604 更新内容" },
};

function settingsPayload(lang, ctl) {
  return {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd",
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    ...(ctl.off ? { noWhatsNew: true } : {}),
    version: "0.1.604", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
}

// ctl: off, the switch as saved; the app's whatsnew answers as whatsNew.get
// does, after an update not yet seen
function serve(lang, ctl) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settingsPayload(lang, ctl), fx: settingsPayload(lang, ctl).fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        ctl.off = !!body.noWhatsNew;
        ctl.saves.push(body);
      }
      return json(settingsPayload(lang, ctl));
    }
    if (url.pathname === "/api/update") return json({ state: "latest", current: "0.1.604" });
    if (url.pathname === "/api/whatsnew") {
      const all = url.searchParams.has("all");
      ctl.asked.push(all ? "all" : "start");
      const show = !all && !ctl.off && !ctl.seen;
      return json({ show, current: "0.1.604", releases: show || all ? [{ version: "0.1.604", notes: "- Four." }] : [] });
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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": what's new can be kept from opening after updates", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      const w = words[lang];
      await t.test(lang, async () => {
        const ctl = { off: false, seen: 0, asked: [], saves: [] };
        const page = await (await browser.newContext({ viewport: { width: 900, height: 600 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
        await page.route("**/*", serve(lang, ctl));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=settings&tab=about");
        await settingsDrawn(page); // rows found are the ones that stay (#1659)
        const dialog = page.locator("#modal .editor.whatsnew");
        // on by default: the update's notes open by themselves, once
        await dialog.waitFor();
        assert.equal(ctl.seen, 1);
        await page.keyboard.press("Escape");
        await page.locator("#modal").waitFor({ state: "hidden" });

        const row = page.locator("#about .row.pref.whatsnew-auto-row");
        assert.equal(await row.locator(".name").textContent(), w.name);
        assert.equal(await row.locator(".sub").count(), 0, "no line under it");
        // right under the What's new row
        assert.equal(await row.evaluate((r) => r.previousElementSibling.classList.contains("whatsnew-row")), true);
        assert.equal(await row.locator(".segs .opt.on").textContent(), w.on);
        await showRow(page, row);
        const before = await scrolls(page);
        await row.getByRole("button", { name: w.off, exact: true }).click();
        for (let i = 0; i < 40 && !ctl.saves.length; i++) await page.waitForTimeout(25);
        assert.equal(ctl.saves.at(-1).noWhatsNew, true);
        assert.equal(await scrolls(page), before, "the click must not scroll the page");

        // off: a newer version's first start opens nothing by itself...
        ctl.seen = 0;
        ctl.asked = [];
        await page.reload();
        await settingsDrawn(page);
        for (let i = 0; i < 40 && !ctl.asked.includes("start"); i++) await page.waitForTimeout(25);
        await page.waitForTimeout(400);
        assert.deepEqual(ctl.asked, ["start"]);
        assert.equal(await dialog.count(), 0, "the notes opened with the switch off");
        assert.equal(ctl.seen, 0);
        assert.equal(await page.locator("#about .row.pref.whatsnew-auto-row .segs .opt.on").textContent(), w.off, "drawn off after a reload");
        // ...and the What's new row still opens them
        const notes = page.locator("#about .row.pref.whatsnew-row").getByRole("button", { name: w.open, exact: true });
        await showRow(page, notes);
        await notes.click();
        await dialog.waitFor();
        assert.equal(await dialog.locator(".ehead b").textContent(), w.title);
        await page.keyboard.press("Escape");
        await page.locator("#modal").waitFor({ state: "hidden" });

        // on again
        const again = page.locator("#about .row.pref.whatsnew-auto-row");
        await showRow(page, again);
        await again.getByRole("button", { name: w.on, exact: true }).click();
        for (let i = 0; i < 40 && ctl.saves.at(-1).noWhatsNew !== false; i++) await page.waitForTimeout(25);
        assert.equal(ctl.saves.at(-1).noWhatsNew, false);
        assert.deepEqual(errors, []);
        await page.close();
      });
    }
  });
}
