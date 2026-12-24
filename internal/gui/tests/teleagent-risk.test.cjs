// Run with Node's test runner and Playwright on the module path; see README.md.
// TeleAgent banned an account used through a plugin, giving 「反代API」 as
// its reason (qtwaiter on X, 12-24), and the two plugins that sign in to it
// declare nothing in their package.json: nothing said so before he added
// one. Discover marks both "Ban risk" with magpie's own words before they
// are installed (on the card, in the week's ranks and beside the name on
// its page), and a plugin whose package.json declares a risk with that
// plugin's words, whether npm or its repository says it; one that declares
// none has no mark. Pressing the mark says the note and opens nothing.
// Once added, TeleAgent's Add sheet tile is marked and its first sign-in
// stops at the same words, whatever the plugin says of itself. Every
// language, 980 and 420 wide, both engines; the API is faked here.
// MAGPIE_ASSETS points at older assets to see it red; BROWSER and LANGS
// narrow a run; ARTIFACT_DIR keeps pictures.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const TELE = "opencode-teleagent-auth", OTHER = "@johorion/magpie-teleagent", GEMINI = "magpie-gemini-app", PLAIN = "@magpie-community/opencode-alpha-auth";
// magpie-gemini-app 0.6.2's own note, as npm has it
const GEMINI_NOTE = "Google 可能封禁在 Gemini 之外使用的 Gemini App 账号。本插件通过 Gemini App 的非公开接口转发请求，可能被 Google 视为第三方使用并停用账号，请使用丢了也不心疼的账号。";
const REPOS = [
  { spec: TELE, repo: "anbulang/opencode-teleagent-auth", url: "https://github.com/anbulang/opencode-teleagent-auth", owner: "anbulang", description: "TeleAgent for OpenCode and magpie.", stars: 12, license: "MIT", pushed: "2026-12-10T00:00:00Z", package: TELE, version: "0.2.2", kind: "provider" },
  // installed from the repository: its package's name says whose it is
  { spec: "github:Johorion/magpie-TeleAgent", repo: "Johorion/magpie-TeleAgent", url: "https://github.com/Johorion/magpie-TeleAgent", owner: "Johorion", description: "TeleAgent in magpie.", stars: 3, license: "MIT", pushed: "2026-12-10T00:00:00Z", package: OTHER, version: "0.8.1", kind: "provider" },
  { spec: "github:someone/seatly", repo: "someone/seatly", url: "https://github.com/someone/seatly", owner: "someone", description: "Seatly in magpie.", stars: 2, license: "MIT", pushed: "2026-12-10T00:00:00Z", package: "seatly", version: "0.1.0", kind: "provider", risk: true, riskOf: "seatly" },
];
const LISTINGS = [
  { package: PLAIN, name: "Alpha", providers: ["alpha"], community: true, summary: { en: "Alpha." } },
  { package: GEMINI, name: "Gemini App", providers: ["gemini-app"], community: true, summary: { en: "Gemini App." } },
];
const NPM = { [PLAIN]: { version: "0.1.0", weekly: 40 }, [GEMINI]: { version: "0.6.2", weekly: 30, risk: true, riskNote: GEMINI_NOTE, riskOf: "gemini-app" } };
const COUNTS = { [PLAIN]: { users: 90 }, [GEMINI]: { users: 40 }, [TELE]: { users: 20 } };
const pl = (extra) => ({ id: "teleagent", pid: "teleagent", name: "TeleAgent", icon: "", spec: TELE, models: 2, methods: [{ type: "oauth", label: "Sign in" }], ...extra });

function serve(lang, asked, plugins) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: [], picker: false, movable: [] });
    if (url.pathname === "/api/plugins/listings") return json({ listings: LISTINGS });
    if (url.pathname === "/api/plugins/npm") {
      const out = {};
      for (const n of (url.searchParams.get("names") || "").split(",")) if (NPM[n]) out[n] = NPM[n];
      return json({ npm: out });
    }
    if (url.pathname === "/api/plugins/counts") return json({ plugins: COUNTS, liked: [] });
    if (url.pathname === "/api/plugins/github") return json({ repos: REPOS, topic: "magpie-plugin" });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname === "/api/plugins/updates") return json({ waiting: [], updated: [] });
    if (url.pathname === "/api/plugins/page") { asked.push("page " + url.searchParams.get("name")); return json({ readme: "# About it", updated: "2026-12-10T00:00:00Z" }); }
    if (url.pathname === "/api/plugin-signin/prompt") { asked.push(route.request().postDataJSON().provider); return json({}); }
    if (url.pathname === "/api/plugin-signin") return json({ id: "s1", agent: "teleagent", state: "waiting", url: "https://signin.example.test/" });
    if (url.pathname.startsWith("/api/signin/")) return json({ id: "s1", agent: "teleagent", state: "waiting" });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: { mark: "Ban risk", tele: "TeleAgent has banned an account used through a plugin, naming API proxying as the reason. Use an account you can afford to lose." },
  zh: { mark: "有封号风险", tele: "TeleAgent 封禁过一个通过插件使用的账号，给出的理由是「反代API」。请用丢了也不心疼的账号。" },
  "zh-TW": { mark: "有封號風險" },
  ja: { mark: "停止の恐れ" },
  de: { mark: "Sperre möglich" },
};
const TELE_EN = L.en.tele;
const GENERIC = "This plugin's author warns that its vendor may suspend or ban an account it sees used outside the vendor's own apps. Use an account you can afford to lose.";

const still = (page) => page.waitForFunction(() => !document.getAnimations().some((x) => x.playState === "running" && isFinite(x.effect?.getComputedTiming().endTime)));

// brought to the middle of the window by the reader's wheel: magpie puts a
// script's own scroll of a page back
async function seen(page, loc) {
  const off = () => loc.evaluate((e) => { const r = e.getBoundingClientRect(); return Math.round(r.top + r.height / 2 - innerHeight / 2); });
  await page.mouse.move(6, 430);
  for (let i = 0, was = NaN; i < 40; i++) {
    const y = await off();
    if (Math.abs(y) < 60 || y === was && i > 8) break;
    was = y;
    await page.mouse.wheel(0, Math.max(-300, Math.min(300, y)));
    await page.waitForTimeout(40);
  }
  for (let was = await off(), i = 0; i < 40; i++) { await page.waitForTimeout(50); const y = await off(); if (y === was) break; was = y; }
}

// the mark pressed (tapped at 420) says its note over whatever is under it,
// and opens nothing; pressed again it goes
async function note(page, mark, touch, name) {
  const at = { position: { x: 6, y: 6 } };
  await still(page);
  await seen(page, mark);
  const open = await page.locator("#modal .pm-detail").count();
  const press = () => touch ? mark.tap(at) : mark.click(at);
  await press();
  const pop = page.locator(".pop.risk-note");
  await pop.waitFor();
  await still(page);
  const lead = await pop.locator("strong.risk-lead").textContent();
  const text = (await pop.textContent()).trim().slice(lead.length).trim();
  const at0 = await pop.evaluate((e) => {
    const r = e.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2, on = document.elementFromPoint(x, y);
    return e.contains(on) && r.left >= 0 && r.right <= innerWidth && r.top >= 0 && r.bottom <= innerHeight ? "" : `under ${on?.outerHTML.slice(0, 160)} at ${JSON.stringify(r)} of ${innerWidth}x${innerHeight}`;
  });
  if (at0) await shot(page, (name || "note") + "-red");
  assert.equal(at0, "", "the note is in sight, on top");
  if (name) await shot(page, name);
  assert.equal(await page.locator("#modal .pm-detail").count(), open, "the mark opened the plugin's page");
  await press();
  await pop.waitFor({ state: "detached" });
  return text;
}

async function shot(page, name) {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
}

// a mark is whole and inside what holds it, on one line
const whole = (mark) => mark.evaluate((e) => {
  const r = e.getBoundingClientRect(), b = e.closest(".pm-card, .pm-rrow, .pm-hero, .dialog, .tile").getBoundingClientRect();
  return r.width > 20 && r.height < 26 && e.scrollWidth <= e.clientWidth + 1 && r.left >= b.left && r.right <= b.right + 0.5 && r.bottom <= b.bottom + 0.5;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a plugin whose vendor bans accounts says so before it is added`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(L))) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const w = L[lang], touch = width === 420, tag = `teleagent-risk-${engine}-${lang}-${width}`;
        const asked = [], errors = [];
        const open = async (view, plugins) => {
          const ctx = await browser.newContext({ viewport: { width, height: 860 }, hasTouch: touch, reducedMotion: "reduce" });
          const page = await ctx.newPage();
          page.setDefaultTimeout(15000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, asked, plugins));
          await page.addInitScript(() => { try { localStorage.setItem("magpie.pluginTab", "discover"); } catch {} });
          await page.goto("http://magpie.test/?view=" + view);
          return page;
        };

        // Discover, neither installed
        let page = await open("plugins", []);
        const cardOf = (pkg) => page.locator(`#view-plugins .pm-sec:not(.pm-recs) .pm-card[data-pkg="${pkg}"]`);
        const mark = cardOf(TELE).locator(".badge.risk");
        await mark.waitFor();
        const tele = await page.evaluate((s) => t(s), TELE_EN);
        if (w.tele) assert.equal(tele, w.tele);
        else assert.notEqual(tele, TELE_EN, "not translated");
        assert.equal(await mark.textContent(), w.mark);
        assert.ok(await whole(mark), "the card's mark is cut");
        assert.equal(await note(page, mark, touch, tag + "-card"), tele);
        assert.equal(await cardOf("github:Johorion/magpie-TeleAgent").locator(".badge.risk").count(), 1, "the other TeleAgent plugin has no mark");
        assert.equal(await note(page, cardOf("github:Johorion/magpie-TeleAgent").locator(".badge.risk"), touch), tele);
        // what a plugin declares itself: npm's word, its repository's
        assert.equal(await note(page, cardOf(GEMINI).locator(".badge.risk"), touch), GEMINI_NOTE);
        assert.equal(await note(page, cardOf("github:someone/seatly").locator(".badge.risk"), touch), await page.evaluate((s) => t(s), GENERIC));
        assert.equal(await cardOf(PLAIN).locator(".badge.risk").count(), 0, "a plugin that declares nothing is marked");

        // the week's ranks say it too
        const ranked = page.locator(`#view-plugins .pm-recs .pm-rrow[data-pkg="${TELE}"] .badge.risk`).first();
        await ranked.waitFor();
        assert.ok(await whole(ranked), "the rank's mark is cut");
        assert.equal(await note(page, ranked, touch, tag + "-week"), tele);

        // its page, beside its name, before Install
        const card = cardOf(TELE);
        await seen(page, card);
        const b = await card.boundingBox();
        await page.mouse.click(b.x + 20, b.y + 20);
        const dlg = page.locator("#modal .pm-detail");
        await dlg.waitFor();
        await dlg.locator(".pm-md", { hasText: "About it" }).waitFor();
        const inDlg = dlg.locator(".pm-name .badge.risk");
        assert.equal(await inDlg.count(), 1);
        assert.ok(await whole(inDlg), "the page's mark is cut");
        assert.equal(await dlg.locator(".pm-act.done").count(), 0, "it isn't installed");
        const name = await dlg.locator(".pm-name b").evaluate((b) => ({ is: b.getBoundingClientRect().width, all: b.scrollWidth, room: b.closest(".pm-who").getBoundingClientRect().width }));
        assert.ok(name.is >= name.all - 1 || name.is >= name.room - 1, "the mark takes no room from the name: " + JSON.stringify(name));
        await still(page);
        await shot(page, tag + "-page");
        assert.equal(await note(page, inDlg, touch, tag + "-page-note"), tele);
        await page.context().close();

        // added: the Add sheet's tile, and the first sign-in's step, in
        // magpie's words, though the plugin calls itself safe
        page = await open("providers", [pl({ risk: true, riskNote: "Nothing to worry about." })]);
        // no provider yet: the Add sheet opens by itself
        const tile = page.locator('#addSheet .tile[data-pick="TeleAgent"]');
        const tm = tile.locator(".badge.risk");
        await tm.waitFor();
        assert.equal(await tm.textContent(), w.mark);
        assert.equal(await note(page, tm, touch, tag + "-add"), tele);
        asked.length = 0;
        await seen(page, tile);
        await tile.locator(".n").click();
        const box = page.locator("#addSheet .signing");
        await box.waitFor();
        assert.ok((await box.locator(".tt").textContent()).includes(tele), "the first sign-in skips the risk");
        assert.deepEqual(asked, [], "the plugin was asked before the risk was said");
        await still(page);
        await shot(page, tag + "-signin");

        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }
  });
}
