// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Sync's Backup folder in iCloud Drive (iTialx on X: 配置备份能
// 支持 iCloud 吗). On a Mac with iCloud Drive on, Change… opens the app's
// own menu (no <select>) with iCloud Drive and Choose a folder…: iCloud
// Drive posts set {icloud: true}, Choose a folder… posts choose. A folder
// in iCloud Drive is named as Finder names it, "iCloud Drive › magpie ›
// <computer>", ticked in the menu, and backups iCloud hasn't brought down
// yet are counted beside the versions, never "None yet". Without iCloud
// Drive, Change… goes straight to the picker. In all five languages, at
// 1100 and 420px, Chromium and WebKit. The API is faked; nothing is
// backed up and nothing reaches iCloud.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart } = require("./reader.cjs");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const tr = (lang, k, vars = {}) => {
  const s = lang === "en" ? k : I18N[lang][k];
  assert.equal(typeof s, "string", `${lang} has ${JSON.stringify(k)}`);
  return s.replace(/\{(\w+)\}/g, (_, v) => vars[v]);
};

const icloudDir = "/Users/me/Library/Mobile Documents/com~apple~CloudDocs/magpie/Studio";
const backup = { name: "magpie-20261102-010000-auto.json", made: new Date(Date.now() - 3600e3).toISOString(), reason: "auto", providers: 3, size: 900 };

function serve(lang, posts, icloud) {
  const settings = {
    theme: "light", lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  let view = { on: true, hours: 24, keep: 7, dir: "/Users/me/Library/Application Support/magpie/auto-backups", inside: true, icloud, backups: [] };
  return async (route) => {
    const request = route.request();
    const pathname = new URL(request.url()).pathname;
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/davsync") return json({ on: false });
    if (pathname === "/api/autobackup") return json(view);
    if (pathname.startsWith("/api/autobackup/")) {
      const action = pathname.slice("/api/autobackup/".length);
      posts.push({ action, body: request.postDataJSON() });
      // iCloud Drive picked: the folder for this computer, one backup read
      // and two not brought down yet
      if (action === "set" && request.postDataJSON().icloud) view = { ...view, dir: icloudDir, custom: true, inside: false, icloudPath: "magpie/Studio", backups: [backup], unread: 2 };
      return json(view);
    }
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, width, lang, icloud) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, posts, icloud));
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-${icloud ? "icloud" : "none"}-auto-backup-icloud.png`), fullPage: true });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  await page.goto("http://magpie.test/");
  await page.locator("#prefs").click();
  await openPart(page, "sync");
  const w = (k, vars) => tr(lang, k, vars);
  const exact = (s) => new RegExp("^" + s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$");
  const rowNamed = (name) => page.locator("#syncList .row.pref").filter({ has: page.locator(".name", { hasText: exact(name) }) });
  await rowNamed(w("Backup folder")).waitFor({ state: "visible" });
  return { page, errors, posts, w, rowNamed };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      test(`${engine} ${width}px ${lang}: iCloud Drive is offered as the backup folder, and named as Finder names it`, async (t) => {
        const { page, errors, posts, w, rowNamed } = await open(t, engine, width, lang, true);
        const sub = (r) => r.locator(".who > .sub").first().textContent();
        const folder = () => rowNamed(w("Backup folder"));
        const menu = page.locator(".pop.proto-menu");
        const items = () => menu.locator(".pm-item .pm-name").allTextContents();

        await folder().locator("button", { hasText: w("Change…") }).click();
        await menu.waitFor({ state: "visible" });
        assert.deepEqual(await items(), [w("iCloud Drive"), w("Choose a folder…")]);
        assert.equal(await menu.locator(".pm-item.on").count(), 0, "nothing ticked: the folder isn't in iCloud Drive");
        assert.equal(await page.locator("select").count(), 0, "no native select");
        const box = await menu.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width + 0.5, `the menu is in the window: ${JSON.stringify(box)}`);
        await menu.locator(".pm-item", { hasText: w("iCloud Drive") }).click();
        await page.waitForFunction((s) => [...document.querySelectorAll("#syncList .auto-backup-dir")].some((x) => x.textContent === s), [w("iCloud Drive"), "magpie", "Studio"].join(" › "));
        assert.deepEqual(posts.at(-1), { action: "set", body: { icloud: true } });
        assert.equal(await page.locator("#syncList .auto-backup-inside").count(), 0, "iCloud Drive isn't magpie's own folder");

        // the backups iCloud hasn't brought down are counted beside the rest
        const versions = rowNamed(w("Versions"));
        const said = await sub(versions);
        assert.ok(said.endsWith(" · " + w("{n} not downloaded yet", { n: 2 })), said);
        assert.ok(said.startsWith(w("{n} backups · newest {when}", { n: 1, when: "" }).trim()), said);

        // in iCloud Drive: ticked; Choose a folder… goes to the picker
        await folder().locator("button", { hasText: w("Change…") }).click();
        await menu.waitFor({ state: "visible" });
        assert.deepEqual(await menu.locator(".pm-item.on .pm-name").allTextContents(), [w("iCloud Drive")]);
        await menu.locator(".pm-item", { hasText: w("Choose a folder…") }).click();
        for (let i = 0; i < 250 && posts.at(-1)?.action !== "choose"; i++) await page.waitForTimeout(20);
        assert.deepEqual(posts.at(-1), { action: "choose", body: {} });

        const wide = await page.evaluate(() => {
          const out = [];
          if (document.scrollingElement.scrollWidth > innerWidth) out.push("page " + document.scrollingElement.scrollWidth);
          for (const r of document.querySelectorAll("#syncList .row.pref")) {
            const b = r.getBoundingClientRect();
            if (b.right > innerWidth + 0.5 || r.scrollWidth > r.clientWidth + 1) out.push(r.querySelector(".name")?.textContent + " " + b.right + "/" + r.scrollWidth + ">" + r.clientWidth);
          }
          return out;
        });
        assert.deepEqual(wide, [], "rows wider than the window");
        assert.deepEqual(errors, []);
      });
    }
  }
  test(`${engine}: without iCloud Drive Change… opens the picker at once`, async (t) => {
    const { page, errors, posts, w, rowNamed } = await open(t, engine, 900, "en", false);
    await rowNamed(w("Backup folder")).locator("button", { hasText: w("Change…") }).click();
    for (let i = 0; i < 250 && !posts.length; i++) await page.waitForTimeout(20);
    assert.deepEqual(posts, [{ action: "choose", body: {} }]);
    assert.equal(await page.locator(".pop.proto-menu").count(), 0, "no menu");
    assert.deepEqual(errors, []);
  });
}
