// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider's models picked by a pattern, as a routing group's members
// are (abcd___1 on Discord: "opencode 后续包含 glm 的模型都自动选中"). Under
// Picked only the editor has the routing group's pattern box: each pattern
// with how many of the list it matches now (the gateway's word, asked with
// this provider and its list), the models it matches drawn picked and
// tagged "by pattern", and a click on one of them doesn't unpick it. One
// that matches none is added as the one its writer most likely meant; a
// model's id is refused. A Save sends the patterns as match, beside the
// picks; Usage only sets them aside and Picked only gives them back.
// In every language, Chromium and WebKit, at 1100 and 420 wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const fetched = new Date(Date.now() - 3600e3).toISOString();
const ids = ["glm-5", "kimi-k3", "glm-5-air", "qwen-4"];
const oc = {
  id: "oc", name: "OpenCode Go", icon: "generic", host: "oc.example.com", chat: "https://oc.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: ids.map((id) => ({ id, name: id, on: id !== "kimi-k3" })), chosen: ["qwen-4"], match: ["*glm*"], matched: ["glm-5", "glm-5-air"],
  fetched, agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
};

// groups/patterns as the gateway answers it for a provider's editor
// (provider.ProviderPatternModels): a glob over the ids given, a re: over
// the whole id, the pattern meant offered for one that matches none
function patterns(ask) {
  const glob = (p) => new RegExp("^" + p.split("*").map((s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join(".*") + "$", "i");
  return ask.patterns.map((p) => {
    if (!p.includes("*") && !p.startsWith("re:")) return { pattern: p, refused: "id", error: "a model's id", models: [] };
    const re = p.startsWith("re:") ? new RegExp("^(?:" + p.slice(3) + ")$", "i") : glob(p);
    const models = ask.models.map((m) => m.id).filter((id) => re.test(id) || re.test(ask.provider + "/" + id));
    if (models.length || !p.startsWith("re:")) return { pattern: p, clean: p, models };
    const meant = "re:.*" + p.slice(3) + ".*", mre = new RegExp("^(?:" + meant.slice(3) + ")$", "i");
    return { pattern: p, clean: p, models: [], meant, meantModels: ask.models.map((m) => m.id).filter((id) => mre.test(id)) };
  });
}

function serve(lang, saves, asks) {
  const providers = { providers: [oc], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/provider/save") { saves.push(req.postDataJSON()); return json(providers); }
    if (url.pathname === "/api/groups/patterns") { const a = req.postDataJSON(); asks.push(a); return json({ patterns: patterns(a) }); }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: a provider's models picked by pattern`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-provider-model-patterns.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const saves = [], asks = [];
        await page.route("**/*", serve(lang, saves, asks));
        await page.goto("http://magpie.test/?view=providers");
        // the window's own words, each said in this language
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
        for (const k of ["by pattern", "Add pattern", "matches nothing now", "e.g. *glm* or re:…", "A pattern has a * in it, or starts with re:"]) {
          if (lang !== "en") assert.notEqual(await tr(k), k, `${k} said in ${lang}`);
        }
        const w = { byPat: await tr("by pattern"), add: await tr("Add pattern"), none: await tr("matches nothing now"), two: await tr("{n} models", { n: 2 }), one: await tr("1 model"), remove: await tr("Remove"), save: await tr("Save"), hint: await tr("e.g. *glm* or re:…") };

        await page.locator(".row.provider", { hasText: "OpenCode Go" }).click();
        const editor = page.locator("#modal:not([hidden]) .editor");
        const chip = (id) => editor.locator(`.mchips .mchip[data-model="${id}"]`);
        const state = (id) => chip(id).evaluate((c) => [c.classList.contains("on"), !!c.querySelector(".badge") && [...c.querySelectorAll(".badge")].some((b) => b.textContent === document.documentElement.dataset.byPat)]);
        await page.evaluate((s) => { document.documentElement.dataset.byPat = s; }, w.byPat);
        await chip("glm-5").waitFor();
        const box = editor.locator(".mpats");
        const rows = box.locator(".fbrow");

        // as saved: the pick, and the models the pattern matches, tagged
        await rows.filter({ hasText: "*glm*" }).filter({ hasText: w.two }).waitFor();
        assert.deepEqual(await state("qwen-4"), [true, false]);
        assert.deepEqual(await state("glm-5"), [true, true]);
        assert.deepEqual(await state("glm-5-air"), [true, true]);
        assert.equal(await editor.locator(".mserves .opt.on").getAttribute("data-serves"), "picked");
        assert.equal(await box.locator("input").getAttribute("placeholder"), w.hint);
        // asked with this provider and the list its editor has
        assert.equal(asks[0].provider, "oc");
        assert.deepEqual(asks[0].models.map((m) => m.id), ids);
        // the box fits the editor, at 420 too
        const ed = await editor.boundingBox();
        for (const el of [box.locator("input"), box.getByRole("button", { name: w.add, exact: true })]) {
          const b = await el.boundingBox();
          assert.ok(b && b.x >= ed.x - 1 && b.x + b.width <= ed.x + ed.width + 1, "the pattern box fits");
        }
        // a click on one a pattern picks leaves it picked
        await chip("glm-5").click();
        assert.deepEqual(await state("glm-5"), [true, true]);

        // a model's id is refused, as a group's editor refuses it
        await box.locator("input").fill("kimi-k3");
        await box.getByRole("button", { name: w.add, exact: true }).click();
        await page.locator("#status", { hasText: await tr("A pattern has a * in it, or starts with re:") }).waitFor();
        assert.equal(await rows.count(), 1);
        // one that matches none is added as the one meant
        await box.locator("input").fill("re:kimi");
        await box.locator("input").press("Enter");
        await rows.filter({ hasText: "re:.*kimi.*" }).filter({ hasText: w.one }).waitFor();
        await page.waitForFunction(() => document.querySelector('.mchip[data-model="kimi-k3"]')?.classList.contains("on"));
        assert.deepEqual(await state("kimi-k3"), [true, true]);
        assert.equal(await box.locator("input").inputValue(), "");

        // removed, its models are no longer picked
        await rows.filter({ hasText: "*glm*" }).getByRole("button", { name: w.remove, exact: true }).click();
        await page.waitForFunction(() => !document.querySelector('.mchip[data-model="glm-5"]')?.classList.contains("on"));
        assert.equal(await rows.count(), 1);

        // Usage only sets them aside, Picked only gives them back
        await editor.locator(".mserves .opt[data-serves=none]").click();
        assert.ok(await box.isHidden(), "no patterns under Usage only");
        assert.deepEqual(await state("kimi-k3"), [false, false]);
        await editor.locator(".mserves .opt[data-serves=picked]").click();
        await rows.filter({ hasText: "re:.*kimi.*" }).waitFor();
        await page.waitForFunction(() => document.querySelector('.mchip[data-model="kimi-k3"]')?.classList.contains("on"));

        // a pattern matching none says so
        await box.locator("input").fill("*deepseek*");
        await box.getByRole("button", { name: w.add, exact: true }).click();
        await rows.filter({ hasText: "*deepseek*" }).filter({ hasText: w.none }).waitFor();
        assert.ok(await rows.filter({ hasText: "*deepseek*" }).evaluate((r) => r.classList.contains("none")));

        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-provider-model-patterns-editor.png`) });
        await editor.locator(".bar").getByRole("button", { name: w.save, exact: true }).click();
        for (let i = 0; i < 60 && !saves.length; i++) await page.waitForTimeout(50);
        assert.equal(saves.length, 1, "saved");
        assert.deepEqual(saves[0].match, ["re:.*kimi.*", "*deepseek*"]);
        assert.deepEqual(saves[0].models, ["qwen-4"]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
