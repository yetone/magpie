// Run with Node's test runner and Playwright on the module path; see README.md.
// 星驰 (Xingchi)'s own notice advises against connecting through a local
// gateway and names magpie, and says cross-protocol requests, key rotation
// and stripped session ids get an account banned automatically; a dozen
// plugins sign in to it, and none says so in its package.json (chen on
// Discord, 12-26: "not one of them, all of them"). Discover marks every one
// "Ban risk" with magpie's words before it is installed, by its package's or
// its repository's name, and the four packages whose names don't say it;
// another plugin has no mark. Once added, the Add sheet's tile is marked
// whatever the plugin calls its provider (xingchi, xingchiapi, xingchi-pro)
// and its first sign-in stops at the same words, though the plugin calls
// itself safe, a key's (type "api") as well as a page's. Every language, 980
// and 420 wide, both engines; the API is faked here. MAGPIE_ASSETS points at
// older assets to see it red; BROWSER and LANGS narrow a run; ARTIFACT_DIR
// keeps pictures.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const repo = (full, pkg, summary) => ({ spec: "github:" + full, repo: full, url: "https://github.com/" + full, owner: full.split("/")[0], description: summary, stars: 5, license: "MIT", pushed: "2026-12-20T00:00:00Z", package: pkg, version: "0.2.0", kind: "provider" });
// as the magpie-plugin topic has them: named after it, a repository named
// after it whose package isn't, and one neither of whose names says it
const MARKED = [
  repo("kaipol/magpie-plugin-xingchi", "magpie-plugin-xingchi", "Xingchi for magpie."),
  repo("someone/magpie-XingChi-freegg", "magpie-plugin-anything", "Free ones."),
  repo("kaipol/magpie-plugin-gateways", "magpie-plugin-gateways", "Several gateways."),
];
const PLAIN = repo("someone/magpie-plugin-omni", "magpie-plugin-omni", "Another vendor.");
const REPOS = [...MARKED, PLAIN];
const pl = (id, name, type, extra) => ({ id, pid: id, name, icon: "", spec: "github:x/" + id, models: 2, methods: [{ type, label: type === "api" ? "API key" : "Sign in" }], ...extra });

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
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins/counts") return json({ plugins: {}, liked: [] });
    if (url.pathname === "/api/plugins/github") return json({ repos: REPOS, topic: "magpie-plugin" });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname === "/api/plugins/updates") return json({ waiting: [], updated: [] });
    if (url.pathname === "/api/plugins/page") { asked.push("page " + url.searchParams.get("name")); return json({ readme: "# About it", updated: "2026-12-10T00:00:00Z" }); }
    if (url.pathname === "/api/plugin-signin/prompt") { asked.push(route.request().postDataJSON().provider); return json({}); }
    if (url.pathname === "/api/plugin-signin") return json({ id: "s1", agent: "xingchi", state: "waiting", url: "https://signin.example.test/" });
    if (url.pathname.startsWith("/api/signin/")) return json({ id: "s1", agent: "xingchi", state: "waiting" });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: { mark: "Ban risk", says: "Xingchi's own notice advises against connecting through a local gateway such as magpie, and says converting between protocols, rotating keys or leaving out session ids gets an account banned automatically. Use an account you can afford to lose." },
  zh: { mark: "有封号风险", says: "星驰的公告不建议通过 magpie 这类本地代理连接，并说明跨协议转换、多密钥轮询或去掉会话标识会触发自动封禁。请勿使用重要账号。" },
  "zh-TW": { mark: "有封號風險" },
  ja: { mark: "停止の恐れ" },
  de: { mark: "Sperre möglich" },
};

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
  test(`${engine}: every Xingchi plugin says its ban risk before it is added`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(L))) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const w = L[lang], touch = width === 420, tag = `xingchi-risk-${engine}-${lang}-${width}`;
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

        // Discover, none installed
        let page = await open("plugins", []);
        const cardOf = (r) => page.locator(`#view-plugins .pm-sec:not(.pm-recs) .pm-card[data-pkg="${r.spec}"]`);
        await cardOf(PLAIN).waitFor();
        const says = await page.evaluate((s) => t(s), L.en.says);
        if (w.says) assert.equal(says, w.says);
        else assert.notEqual(says, L.en.says, "not translated");
        for (const r of MARKED) {
          const mark = cardOf(r).locator(".badge.risk");
          assert.equal(await mark.count(), 1, `${r.repo} has no mark`);
          assert.equal(await mark.textContent(), w.mark);
          assert.ok(await whole(mark), "the card's mark is cut");
          assert.equal(await note(page, mark, touch, r === MARKED[0] ? tag + "-card" : ""), says, r.repo);
        }
        assert.equal(await cardOf(PLAIN).locator(".badge.risk").count(), 0, "another vendor's plugin is marked");
        await page.context().close();

        // added: each plugin's own id for it, the first sign-in's step, a
        // page's and a key's
        // risk: true is the Go side's (provider.PluginProviderRisk)
        const told = { risk: true };
        const safe = { ...told, riskNote: "Nothing to worry about." };
        page = await open("providers", [pl("xingchi", "Xingchi", "oauth", safe), pl("xingchiapi", "Xingchi API", "api", told), pl("xingchi-pro", "Xingchi Pro", "api", safe), pl("omniai", "OmniAI", "api")]);
        // no provider yet: the Add sheet opens by itself
        const tileOf = (name) => page.locator(`#addSheet .tile[data-pick="${name}"]`);
        await tileOf("OmniAI").waitFor();
        for (const name of ["Xingchi", "Xingchi API", "Xingchi Pro"]) {
          const tm = tileOf(name).locator(".badge.risk");
          assert.equal(await tm.count(), 1, `${name}'s tile has no mark`);
          assert.equal(await tm.textContent(), w.mark);
          assert.equal(await note(page, tm, touch, name === "Xingchi" ? tag + "-add" : ""), says, name);
        }
        assert.equal(await tileOf("OmniAI").locator(".badge.risk").count(), 0, "another vendor's tile is marked");
        for (const name of ["Xingchi", "Xingchi API"]) {
          asked.length = 0;
          await seen(page, tileOf(name));
          await tileOf(name).locator(".n").click();
          const box = page.locator("#addSheet .signing");
          await box.waitFor();
          assert.ok((await box.locator(".tt").textContent()).includes(says), `${name}'s first sign-in skips the risk`);
          assert.deepEqual(asked, [], "the plugin was asked before the risk was said");
          await still(page);
          await shot(page, tag + (name === "Xingchi" ? "-signin" : "-key"));
          if (name === "Xingchi") {
            await page.context().close();
            page = await open("providers", [pl("xingchiapi", "Xingchi API", "api", told)]);
            await tileOf(name + " API").waitFor();
          }
        }

        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }
  });
}
