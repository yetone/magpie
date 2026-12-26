// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord: with Hide accounts on, the people named in a plugin's
// Changelog were blurred, since one of the user's accounts has the same
// name. The words come out of the plugins' public repository, so hiding them
// there hides nothing. A published plugin's What's new, Changelog, README,
// summary and author, and magpie's own release notes, are never blurred.
// The account itself still is, and so are the words of a plugin in a folder
// or at a git address, which may be the user's own.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { click } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const WALL = "@magpie-community/page-contributors", MATE = "opencode-mate-auth", FOLDER = "/Users/me/plugins/opencode-mine", GIT = "git+https://git.example.com/me/opencode-hidden.git";
// the account, and who the notes name
const ACCOUNT = "chen";

const CHANGES = { [WALL]: [
  { version: "0.1.26", date: "2026-12-26", text: "changing to Binder no longer has cards burst through the one carried over (chen, C001)" },
  { version: "0.1.25", date: "2026-12-25", text: "whose contributions are on screen stays said (chen)" },
] };
const LISTINGS = [
  { package: WALL, name: "Contributors Wall", summary: { en: "The wall chen asked for" }, community: true, npm: { version: "0.1.26", weekly: 9 } },
  { package: MATE, name: "Mate", summary: { en: "Signs in to Mate, by chen" }, providers: ["Mate"], npm: { version: "1.0.0", weekly: 5, publisher: "chen" } },
];

function serve(lang) {
  const settings = { lang, theme: "light" };
  const installed = [
    { spec: WALL, providers: [], version: "0.1.25", latest: "0.1.26", moved: [] },
    { spec: MATE, providers: ["Mate"], version: "1.0.0", latest: "1.0.0", moved: [] },
    { spec: FOLDER, ownName: "Mine", providers: ["Mine"], version: "1.0.0", moved: [] },
    { spec: GIT, ownName: "Hidden", providers: ["Hidden"], version: "1.0.0", moved: [] },
  ];
  const codex = { id: "codex", name: "Codex", icon: "openai", models: [], agents: [], key: {}, account: { agent: "codex", agentName: "Codex", agentIcon: "openai", user: ACCOUNT, logins: [{ user: ACCOUNT, active: true }] } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/providers") return json({ providers: [codex], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins/updates") return json({ checked: "2026-12-26T00:00:00Z", waiting: [], updated: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.5.0", plugins: installed, movable: [] });
    if (url.pathname === "/api/plugins/listings") return json({ listings: LISTINGS });
    if (url.pathname === "/api/plugins/page") return json({ readme: "# README\n\nThanks to chen for the report.", updated: "2026-12-26T00:00:00Z" });
    if (url.pathname === "/api/plugins/changes") {
      const names = (url.searchParams.get("names") || "").split(",").filter((n) => CHANGES[n]);
      return json({ changes: Object.fromEntries(names.map((n) => [n, CHANGES[n]])) });
    }
        if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine} ${lang}: with Hide accounts on, the people a plugin's public notes name stay in sight`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [980, 390]) {
        const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        await context.addInitScript(() => { try { localStorage.setItem("magpie.maskEmails", "1"); } catch {} });
        const page = await context.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
        await page.route("**/*", serve(lang));
        // what is drawn is blurred a frame later, if at all
        const settled = () => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(r)))));
        const clear = async (box, words, what) => {
          await box.first().waitFor({ state: "attached" });
          await settled();
          assert.ok((await box.allTextContents()).join("\n").includes(words), `${width} ${what}: says ${words}`);
          assert.equal(await box.locator(".pii").count(), 0, `${width} ${what}: a name in public words is blurred`);
        };
        const hidden = async (box, what) => {
          await box.first().waitFor({ state: "attached" });
          const seen = await box.locator(".pii").first().waitFor({ state: "attached" }).then(() => true, () => false);
          assert.ok(seen, `${width} ${what}: the account's name is in sight`);
        };

        await page.goto("http://magpie.test/?view=providers");
        await hidden(page.locator(".row.provider"), "Providers");

        await page.goto("http://magpie.test/?view=plugins");
        const view = page.locator("#view-plugins");
        const card = (pkg) => view.locator(`.pm-card[data-pkg="${pkg}"]`);
        await clear(card(MATE).locator(".pm-by"), "chen", "a card's author");
        await clear(card(MATE).locator(".pm-sum"), "by chen", "a card's summary");

        await click(page, page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: { en: "Installed", zh: "已安装", "zh-TW": "已安裝", ja: "インストール済み", de: "Installiert", ko: "설치됨" }[lang] }).first());
        const row = (name) => view.locator(".pm-row").filter({ has: page.locator(".name", { hasText: name }) });
        const fold = row("Contributors Wall").locator("details.pm-chgs");
        await click(page, fold.locator("summary"));
        await clear(fold.locator(".pm-chg"), "(chen, C001)", "What's new");

        const detail = page.locator(".pm-detail");
        const close = async () => { await page.keyboard.press("Escape"); await detail.waitFor({ state: "detached" }); };
        await click(page, row("Contributors Wall").locator(".name span").first());
        const hist = detail.locator("details.pm-chgs");
        await click(page, hist.locator("summary"));
        await clear(hist.locator(".pm-chg"), "stays said (chen)", "Changelog");
        await clear(detail.locator(".pm-dsum"), "chen asked", "a page's summary");
        await clear(detail.locator(".pm-readme"), "Thanks to chen", "README");
        if (process.env.SHOTS && lang === "zh") await page.screenshot({ path: path.join(process.env.SHOTS, `notes-unmasked-${engine}-${width}.png`) });
        await close();
        await click(page, row("Mate").locator(".name span").first());
        await clear(detail.locator(".pm-by"), "chen", "a page's author");
        await close();

        // the user's own: hidden as anywhere else
        for (const own of ["Mine", "Hidden"]) {
          await click(page, row(own).locator(".name span").first());
          await hidden(detail.locator(".pm-readme"), own + "'s README");
          await close();
        }

        // magpie's own release notes, one release and several merged
        for (const n of [2, 1]) {
          await page.evaluate(async (n) => {
            await import("./whatsnew.js");
            window.wnShow(["0.1.2", "0.1.1"].slice(0, n).map((version) => ({ version, notes: "## Bug Fixes\n\n- The deck no longer drops a card (chen on Discord)" })), true, {});
          }, n);
          await clear(page.locator("#modal .wn-notes"), "(chen on Discord)", `release notes of ${n}`);
          await page.keyboard.press("Escape");
          await page.locator("#modal").waitFor({ state: "hidden" });
        }

        assert.deepEqual(errors, []);
        await context.close();
      }
    });
  }
}
