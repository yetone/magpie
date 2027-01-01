// Run with Node's test runner and Playwright on the module path; see README.md.
// Projects not masked (#10565), by Never mask on Settings › Privacy &
// Security: the folders whose requests go to vendors as written while masking
// is on. With masking off it isn't there, with none it says None. A folder is
// typed in a browser, picked in the app's own dialog, or taken from the
// Library's projects; one turned away is said in the page's language and
// stays in its box; × takes one out. In Usage a request sent as written for
// its project says so in its details, and no other does: one with no such
// route, one whose route is gone, or another computer's. English and Chinese
// at 1280, 980 and 420px, the other languages at 980px, Chromium and WebKit.
// The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const now = new Date();
const at = (s) => new Date(now.getTime() - s * 1e3).toISOString();

const ACME = "/Users/dev/code/acme", SITE = "/Users/dev/work/a-long-folder-name/site";
const KNOWN = { "~/code/acme": ACME, [ACME]: ACME, [SITE]: SITE };
const PROJECTS = [{ dir: ACME, name: "acme" }, { dir: SITE, name: "site" }, { dir: "/Users/dev/gone", name: "gone", missing: true }];

const W = {
  en: { name: "Projects not masked", sub: "Vendors get these projects' text as it is", none: "None", gone: "There is no folder /Users/dev/nope on this computer", home: "Your home folder can't go unmasked: choose a project's folder in it", part: "code/acme isn't a whole path: give the folder's path from the top of its drive", masking: "Masking", off: "Off for the project code/acme" },
  zh: { name: "不脱敏的项目", sub: "这些项目的内容会原样发给厂商", none: "无", gone: "这台电脑上没有文件夹 /Users/dev/nope", masking: "脱敏", off: "项目 code/acme 不脱敏" },
  "zh-TW": { name: "不脫敏的專案" },
  ja: { name: "マスクしないプロジェクト" },
  de: { name: "Nicht maskierte Projekte" },
  ko: { name: "마스킹하지 않을 프로젝트" },
};
// English a translated page must not show
const english = ["Projects not masked", "Vendors get", "From the Library", "Choose a folder", "There is no folder", "whole path", "home folder"];
const cases = [];
for (const lang of Object.keys(W)) for (const width of W[lang].none ? [1280, 980, 420] : [980]) cases.push({ lang, width });

const rowOf = (o) => ({ t: at(60), agent: "opencode", agentName: "OpenCode", icon: "generic", provider: "acme", providerName: "Acme", req: "acme/m1", model: "m1", served: "m1", in: 300, out: 40, ms: 3000, status: 200, ep: "/v1/chat/completions", cost: 0, priced: false, ...o });
const ROWS = [
  rowOf({ route_id: "401", rid: "r-project" }),
  rowOf({ t: at(120), route_id: "402", rid: "r-masked" }),
  rowOf({ t: at(180), route_id: "404", rid: "r-gone" }),
  rowOf({ t: at(240), route_id: "401", rid: "r-remote", computer: "c1", computerName: "Studio" }),
];
const routeOf = (id, unmasked) => ({ id, seq: id, time: at(60), agent: "opencode", model: "acme/m1", provider: "acme", tries: [{ id: "acme", model: "m1", start: at(59), done: true, status: 200, ms: 3000 }], done: true, status: 200, ms: 3000, unmasked });
const ROUTES = { 401: routeOf(401, "code/acme"), 402: routeOf(402, undefined) };

function serve(lang, web, box) {
  box.settings = { theme: "light", lang, tray: "panel", redact: true, ...box.settings };
  box.posted = [];
  box.asked = [];
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const no = (why) => route.fulfill({ status: 400, json: { error: why } });
    switch (url.pathname) {
      case "/boot.js": return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
      case "/wails/runtime.js": return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
      case "/api/state": return json({ agents: [], profiles: [], settings: box.settings });
      case "/api/settings": return json(box.settings);
      case "/api/providers": return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
      case "/api/groups": return json({ groups: [], models: [] });
      case "/api/library": return json({ skills: [], servers: [], projects: PROJECTS });
      case "/api/library/projects/choose": box.posted.push(["choose"]); return json({ dir: box.picks.shift() });
      case "/api/settings/unmasked-projects": {
        const b = req.postDataJSON(), had = box.settings.unmaskedProjects || [];
        box.posted.push(["projects", b]);
        if (b.add === "~/nope") return no("there is no folder /Users/dev/nope on this computer");
        if (b.add === "~") return no("your home folder can't go unmasked: choose a project's folder in it");
        if (b.add && !b.add.startsWith("/") && !b.add.startsWith("~")) return no(b.add + " isn't a whole path: give the folder's path from the top of its drive");
        if (b.add && !KNOWN[b.add]) return no("unexpected " + b.add);
        box.settings = { ...box.settings, unmaskedProjects: b.add ? [...had, KNOWN[b.add]] : had.filter((d) => d !== b.remove) };
        return json(box.settings);
      }
      case "/api/plugins": return json({ plugins: [] });
      case "/api/gateway/trace":
        if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
        return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
      case "/api/gateway/route": {
        const id = url.searchParams.get("id");
        box.asked.push(id);
        return ROUTES[id] ? json(ROUTES[id]) : route.fulfill({ status: 404, body: "route history is no longer available" });
      }
      case "/api/gateway/history": return json({ cut: false, days: [], routes: [] });
      case "/api/usage/requests": return json({ period: url.searchParams.get("period"), rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0, input: 1200, output: 160, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, unpriced: 0, agents: [{ id: "opencode", name: "OpenCode", icon: "generic" }] });
      case "/api/usage/quotas": return json([]);
      case "/api/usage": return json({ calls: 4, errors: 0, input: 1200, output: 160, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
      case "/api/sessions": return json({ sessions: [], dirs: [] });
      case "/api/sessions/stats": return json({ from: "", to: "", days: [], agents: {} });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(t, engine, lang, width, web, box, query) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  box.errors = [];
  page.on("pageerror", (e) => box.errors.push(e.message));
  await page.route("**/*", serve(lang, web, box));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/" + query);
  return page;
}
const shot = async (page, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
};
const until = async (page, what, said) => {
  for (let i = 0; i < 150; i++) {
    if (await what()) return;
    await page.waitForTimeout(40);
  }
  assert.fail(said);
};
const PRIVACY = "?view=settings&tab=privacy";

for (const engine of engines) {
  for (const { lang, width } of cases) {
    const w = W[lang];
    test(`${engine} ${lang} ${width}px: projects not masked are listed, added and taken out`, async (t) => {
      const box = {}, page = await open(t, engine, lang, width, true, box, PRIVACY);
      await settingsDrawn(page);
      const row = page.locator("#unmaskedProjectsRow"), fold = row.locator(".word-fold"), add = row.locator("input.word-add");
      const projects = () => box.posted.filter(([k]) => k === "projects").map(([, b]) => b);
      const dirs = () => row.locator(".project-dir").allTextContents();

      // right by Never mask, closed, and says that it is none
      assert.equal(await row.locator(".name").textContent(), w.name);
      if (w.sub) assert.ok((await row.locator(".sub").textContent()).startsWith(w.sub));
      if (w.none) assert.equal((await fold.textContent()).trim(), w.none);
      assert.equal(await row.evaluate((r) => !!r.previousElementSibling?.querySelector('[data-list="allow"]')), true, "by Never mask");
      assert.equal(await fold.getAttribute("aria-expanded"), "false");
      assert.equal(await row.locator(".word-list").isVisible(), false);
      await reach(page, fold);
      await fold.click();
      assert.equal(await fold.getAttribute("aria-expanded"), "true");

      // one turned away is said, and stays in its box to be put right
      const status = page.locator("#status");
      for (const [typed, said] of [["~/nope", w.gone], ["~", w.home], ["code/acme", w.part]]) {
        await reach(page, add);
        await add.fill(typed);
        await add.press("Enter");
        await until(page, async () => projects().at(-1)?.add === typed && await status.evaluate((s) => s.classList.contains("err") && !!s.textContent), typed + " said");
        if (said) assert.equal(await status.textContent(), said);
        if (lang !== "en") for (const e of english) assert(!(await status.textContent()).includes(e), `${e} left in English`);
        assert.equal(await add.inputValue(), typed, "kept in its box");
        await status.evaluate((s) => { s.className = "status"; s.textContent = ""; });
      }
      assert.equal(await row.locator(".project-dir").count(), 0);

      // one typed: listed by its whole path, its name on the button, the box
      // empty and typed in again at once
      await add.fill("~/code/acme");
      await add.press("Enter");
      await row.locator(".project-dir").waitFor();
      assert.deepEqual(await dirs(), [ACME]);
      assert.equal((await fold.textContent()).trim(), "acme");
      assert.equal(await add.inputValue(), "");
      assert.equal(await add.evaluate((i) => i === document.activeElement), true, "the box keeps the keyboard");

      // the Library's projects, but for one listed and one that is gone
      const lib = row.locator(".project-lib");
      await reach(page, lib);
      assert.equal(await lib.count(), 1);
      await lib.click();
      const items = page.locator(".proto-menu .pm-item");
      assert.deepEqual(await items.locator(".pm-name").allTextContents(), ["site"]);
      assert.deepEqual(await items.locator(".pm-note").allTextContents(), [SITE]);
      await items.first().click();
      await until(page, async () => (await dirs()).length === 2, "the Library's project listed");
      assert.deepEqual(projects().at(-1), { add: SITE });
      assert.equal((await fold.textContent()).trim(), "acme, site");
      assert.equal(await lib.count(), 0, "nothing more to take from the Library");
      if (process.env.ARTIFACT_DIR) await status.evaluate((s) => { s.className = "status"; s.textContent = ""; });
      await reach(page, add);
      await shot(page, `${engine}-${lang}-${width}-projects-not-masked`);
      await reach(page, fold);

      // nothing drawn past the window, and nothing left in English
      const over = await page.evaluate(() => ({
        page: document.documentElement.scrollWidth > document.documentElement.clientWidth,
        parts: [...document.querySelectorAll("#unmaskedProjectsRow, #unmaskedProjectsRow *")].filter((n) => n.getClientRects().length && n.getBoundingClientRect().right > innerWidth + 1).map((n) => n.className?.baseVal ?? n.className),
      }));
      assert.deepEqual(over, { page: false, parts: [] });
      if (lang !== "en") for (const e of english) assert(!(await row.innerText()).includes(e), `${e} left in English`);

      // × takes one out
      const x = row.locator(".word-line", { hasText: ACME }).locator(".word-x");
      await reach(page, x);
      await x.click();
      await until(page, async () => (await dirs()).length === 1, "one taken out");
      assert.deepEqual(projects().at(-1), { remove: ACME });
      assert.deepEqual(await dirs(), [SITE]);
      assert.equal((await fold.textContent()).trim(), "site");

      await reach(page, fold);
      await fold.click();
      assert.equal(await row.locator(".word-list").isVisible(), false);
      assert.deepEqual(box.errors, []);
    });

    if (w.masking) test(`${engine} ${lang} ${width}px: a request sent as written for its project says so`, async (t) => {
      const box = {}, page = await open(t, engine, lang, width, width < 900, box, "?view=usage");
      await page.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
      const rows = page.locator(".led tbody tr.led-row"), dl = page.locator("#ledReqPane .led-dl");
      await rows.first().waitFor({ timeout: 15000 });
      assert.equal(await rows.count(), ROWS.length);
      const said = () => dl.evaluate((d) => [...d.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling.textContent]));
      const back = async () => {
        await page.locator("#ledReqPane .led-req-back").click();
        await rows.first().waitFor();
      };
      await rows.nth(0).click();
      await page.locator("#ledReqPane dd.led-unmasked").waitFor();
      assert.deepEqual((await said()).filter(([k]) => k === w.masking), [[w.masking, w.off]]);
      const at = await page.locator("#ledReqPane dd.led-unmasked").boundingBox();
      assert(at.width > 0 && at.x + at.width <= width + 0.5, "in sight");
      await shot(page, `${engine}-${lang}-${width}-request-not-masked`);
      await back();
      // the routes are asked for one after another, so the next one's answer
      // is in before the page is read
      for (const [n, asks] of [[1, 2], [2, 3], [3, 3]]) {
        await rows.nth(n).click();
        await dl.waitFor();
        await until(page, () => box.asked.length >= asks, "route asked for");
        await page.waitForTimeout(200);
        assert.equal((await said()).some(([k]) => k === w.masking), false, ROWS[n].rid);
        await back();
      }
      assert.deepEqual(box.asked, ["401", "402", "404"], "none for another computer's row");
      assert.deepEqual(box.errors, []);
    });
  }

  for (const lang of ["en", "zh"]) test(`${engine} ${lang}: in the app a project's folder is picked`, async (t) => {
    const box = { picks: ["", ACME] }, page = await open(t, engine, lang, 980, false, box, PRIVACY);
    await settingsDrawn(page);
    const row = page.locator("#unmaskedProjectsRow"), fold = row.locator(".word-fold");
    await reach(page, fold);
    await fold.click();
    assert.equal(await row.locator("input").count(), 0);
    const pick = row.locator(".word-new button").first();
    await reach(page, pick);
    await pick.click(); // closed with no folder picked
    await until(page, () => box.posted.length === 1, "the dialog asked for");
    await page.waitForTimeout(200);
    assert.deepEqual(box.posted, [["choose"]], "no folder picked, nothing saved");
    await pick.click();
    await row.locator(".project-dir").waitFor();
    assert.deepEqual(box.posted, [["choose"], ["choose"], ["projects", { add: ACME }]]);
    assert.equal((await fold.textContent()).trim(), "acme");
    assert.deepEqual(box.errors, []);
  });

  for (const [why, settings] of [["masking off as a whole", { maskingOff: true, unmaskedProjects: [ACME] }], ["nothing chosen to mask", { redact: false, unmaskedProjects: [ACME] }]]) {
    test(`${engine}: with ${why} the list isn't there`, async (t) => {
      const box = { settings }, page = await open(t, engine, "en", 980, true, box, PRIVACY);
      await settingsDrawn(page);
      await page.locator("#redactList .row").first().waitFor({ state: "attached" });
      assert.equal(await page.locator("#unmaskedProjectsRow").count(), 0);
      assert.deepEqual(box.errors, []);
    });
  }
}
