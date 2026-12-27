// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's provider whose package.json declares that its vendor may ban
// an account used through magpie (magpie.providers.<id>.risk, #9171:
// Floatboat; "Seatly" is invented, as magpie has words of its own for
// TeleAgent, teleagent-risk.test.cjs) is marked and warned of as magpie's own
// subscriptions are: "Ban risk" on its Add sheet tile and its Providers
// row, its note in the mark's popover, and its first sign-in stops at the
// risk step before the plugin is asked anything. A string is the plugin's
// own note, shown as text whatever it holds and never translated; true is
// magpie's words, in each language. A provider that declares nothing is
// marked nowhere and signs in at once, and a plugin can't put its words
// over magpie's own warning (agy-tui's). Every language, 900 and 420 wide,
// both engines; the API is faked here. MAGPIE_ASSETS points at older assets
// to see it red; BROWSER and LANGS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const FB_NOTE = "Floatboat bans accounts it sees used outside its desktop app.";
const MARKUP = '<img src=x onerror="window.__ran=1"> <b>Bold</b> bans accounts';
const spec = "@floatboat/magpie-plugin@1.0.0";
const pl = (id, name, extra) => ({ id, pid: id, name, icon: "", spec, models: 2, methods: [{ type: "oauth", label: "Sign in" }], ...extra });
const plugins = [
  pl("fb", "Floatboat", { risk: true, riskNote: FB_NOTE, signedIn: true }),
  pl("seatly", "Seatly", { risk: true }),
  pl("markup", "Markup Cloud", { risk: true, riskNote: MARKUP }),
  pl("plain", "Plain Cloud"),
  pl("plainseat", "Plain Seat", { signedIn: true }),
  // magpie warns of agy-tui itself; its plugin's own words don't replace it
  pl("agy-tui", "Antigravity (agy TUI)", { risk: true, riskNote: "Nothing to worry about." }),
];
const row = (id, name) => ({ id, name, icon: "", chat: `plugin://${id}/v1`, models: [{ id: "m", name: "M", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {},
  account: { agent: id, agentName: name, user: "ada@example.com", logins: [{ user: "ada@example.com", active: true, on: true }] } });

function serve(lang, asked) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") {
      return json({ providers: [row("fb", "Floatboat"), row("plainseat", "Plain Seat")], presets: [], excluded: [], gateway: { running: true, window: true }, plugins });
    }
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugin-signin/prompt") { asked.push(route.request().postDataJSON().provider); return json({}); }
    if (url.pathname === "/api/plugin-signin") return json({ id: "s1", agent: "seatly", state: "waiting", url: "https://signin.example.test/" });
    if (url.pathname.startsWith("/api/signin/")) return json({ id: "s1", agent: "seatly", state: "waiting" });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the mark, and magpie's own words for a plain true, in each language
const L = {
  en: { mark: "Ban risk", generic: "This plugin's author warns that its vendor may suspend or ban an account it sees used outside the vendor's own apps. Use an account you can afford to lose." },
  zh: { mark: "有封号风险", generic: "该插件的作者提醒：其供应商可能封禁在官方应用之外使用的账号。请勿使用重要账号。" },
  "zh-TW": { mark: "有封號風險", generic: "該外掛的作者提醒：其供應商可能停權在官方應用之外使用的帳號。請勿使用重要帳號。" },
  ja: { mark: "停止の恐れ", generic: "このプラグインの作者によると、提供元は公式アプリ以外から使われているアカウントを停止またはBANすることがあります。失っても困らないアカウントを使ってください。" },
  de: { mark: "Sperre möglich", generic: "Der Autor dieser Erweiterung warnt: Der Anbieter kann ein Konto sperren, wenn es außerhalb seiner eigenen Apps verwendet wird. Verwenden Sie ein Konto, auf das Sie verzichten können." },
};
const AGY = /Antigravity/;

const launch = (engine) => engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" });
const tr = (page, s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]);

// the mark pressed (tapped at 420) shows its note in the app's popover;
// pressed again it goes
async function note(page, mark, touch) {
  const at = { position: { x: 6, y: 6 } };
  await page.waitForFunction(() => !document.getAnimations().some((x) => x.playState === "running" && isFinite(x.effect?.getComputedTiming().endTime)));
  await mark.evaluate((e) => e.scrollIntoView({ block: "center", behavior: "instant" }));
  const press = () => touch ? mark.tap(at) : mark.click(at);
  await press();
  const pop = page.locator(".pop.risk-note");
  await pop.waitFor();
  const lead = await pop.locator("strong.risk-lead").textContent();
  assert.ok(lead && lead.length > 0, "risk-note carries Reminder lead");
  const text = (await pop.textContent()).trim().slice(lead.length).trim();
  assert.equal(await pop.locator("img, b").count(), 0, "the note's markup was drawn");
  await press();
  await pop.waitFor({ state: "detached" });
  return text;
}

// with no provider the Add sheet is open from the start; otherwise it
// opens it
async function addSheet(page) {
  await page.waitForFunction(() => typeof providers === "object" && providers);
  if (await page.locator("#addSheet").isHidden()) await openAdd(page);
  const sheet = page.locator("#addSheet");
  await sheet.locator('.tile[data-pick="Seatly"]').waitFor();
  return sheet;
}

// a first sign-in from the Add sheet's tile, or the Plugins page's Sign
// in: the risk step's words, or null when it goes straight to the plugin
async function firstSignIn(page, sheet, name, id, asked, fromPlugins) {
  if (fromPlugins) await page.evaluate((id) => pluginSignIn(id), id);
  else {
    const tile = sheet.locator(`.tile[data-pick="${name}"]`);
    await tile.evaluate((e) => e.scrollIntoView({ block: "center", behavior: "instant" }));
    await tile.locator(".n").click();
  }
  const box = page.locator("#addSheet .signing");
  for (let i = 0; i < 300 && !asked.length && !(await box.count()); i++) await page.waitForTimeout(50);
  if (asked.length) return null;
  await box.waitFor();
  const words = await box.locator(".tt").textContent();
  assert.equal((await box.locator(".n").textContent()).trim(), await tr(page, "{name} accounts can be suspended", { name }));
  assert.deepEqual(asked, [], "the plugin was asked before the risk was said");
  assert.equal(await box.locator(".tt img, .tt b").count(), 0, "the note's markup was drawn");
  await box.locator("button", { hasText: await tr(page, "Cancel") }).click();
  await box.waitFor({ state: "detached" });
  return words;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a plugin's provider that declares a ban risk is marked and warned of`, async (t) => {
    const browser = await launch(engine);
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(L))) for (const width of [900, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const w = L[lang];
        const touch = width === 420;
        const ctx = await browser.newContext({ viewport: { width, height: 800 }, hasTouch: touch, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const asked = [];
        await page.route("**/*", serve(lang, asked));
        await page.goto("http://magpie.test/?view=providers");

        // the Providers list: Floatboat's row is marked with its own note,
        // Plain Seat's isn't
        const fbRow = page.locator('.row.provider[data-id="fb"]');
        const mark = fbRow.locator(".name .badge.risk");
        await mark.waitFor({ timeout: 60000 });
        assert.equal(await mark.textContent(), w.mark);
        assert.equal(await note(page, mark, touch), FB_NOTE);
        await page.locator('.row.provider[data-id="plainseat"]').waitFor();
        assert.equal(await page.locator('.row.provider[data-id="plainseat"] .badge.risk').count(), 0, "Plain Seat declares no risk, so no mark");

        // the Add sheet: each tile that declares a risk is marked with its
        // note, magpie's words for a plain true; the plain one isn't
        const sheet = await addSheet(page);
        const tileMark = (name) => sheet.locator(`.tile[data-pick="${name}"] .badge.risk`);
        assert.equal(await tileMark("Seatly").textContent(), w.mark);
        assert.equal(await note(page, tileMark("Seatly"), touch), w.generic);
        assert.equal(await note(page, tileMark("Markup Cloud"), touch), MARKUP);
        assert.equal(await tileMark("Plain Cloud").count(), 0, "Plain Cloud's tile marked");
        const agy = (await page.evaluate(() => riskNoteOf("agy-tui")));
        assert.match(agy, AGY, "agy-tui's own warning was put aside");
        assert.doesNotMatch(agy, /Nothing to worry/);

        // the first sign-in says it before the plugin is asked, from the
        // tile and from the Plugins page
        const seat = await firstSignIn(page, sheet, "Seatly", "seatly", asked, false);
        assert.ok(seat?.includes(w.generic), `Seatly's sign-in skips the risk: ${seat}`);
        const markup = await firstSignIn(page, sheet, "Markup Cloud", "markup", asked, true);
        assert.ok(markup?.includes(MARKUP), `Markup Cloud's note isn't said as text: ${markup}`);
        assert.equal(await page.evaluate(() => window.__ran), undefined, "the note's markup ran");

        // Sign in anyway goes on to the plugin's sign-in
        await page.evaluate(() => pluginSignIn("seatly"));
        await page.locator("#addSheet .signing button", { hasText: await tr(page, "Sign in anyway") }).click();
        for (let i = 0; i < 300 && !asked.length; i++) await page.waitForTimeout(50);
        assert.deepEqual(asked, ["seatly"]);
        await page.evaluate(() => cancelSignIn());

        // a provider that declares nothing is asked at once
        asked.length = 0;
        assert.equal(await firstSignIn(page, sheet, "Plain Cloud", "plain", asked, true), null, "Plain Cloud stopped at a risk step");
        assert.deepEqual(asked, ["plain"]);

        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
