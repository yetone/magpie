// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord: a provider switched off couldn't be dragged, so one in a
// group could be put nowhere else with the mouse. Its logo is its handle
// now, as one on has: it goes into a group (after the ones on there, where
// the ones off are), among the ones off in it, and out of it under Turned
// off, never under Ungrouped. The order of the ones on isn't touched. At
// 1100px and 420px on Chromium and WebKit, in English and Chinese;
// MAGPIE_ASSETS selects older assets to see it fail, BROWSER, LANGS and
// WIDTHS narrow a run, and ARTIFACT_DIR keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const ASSETS = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const prov = (id, name, extra = {}) => ({
  id, name, icon: "generic", host: id + ".example.com", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: id + "-chat", name: name + " Chat", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…" + id }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ...extra,
});

function server(lang) {
  const off = { off: true };
  const providers = {
    providers: [prov("one", "One"), prov("two", "Two"), prov("three", "Three"), prov("off-a", "Off A", off), prov("off-b", "Off B", off), prov("off-c", "Off C", off)],
    presets: [], excluded: [], gateway: { running: true, window: true },
  };
  let groups = [{ id: "g-work", name: "Work", members: ["one", "off-a", "off-b"] }, { id: "g-home", name: "Home", members: ["two"] }];
  const route = async (route) => {
    const request = route.request(), url = new URL(request.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers/groups") {
      groups = request.postDataJSON().groups;
      return json({ providerGroups: groups, providerUngroupedAt: null });
    }
    if (url.pathname === "/api/providers/arrange") providers.providers = request.postDataJSON().order.map((id) => providers.providers.find((p) => p.id === id));
    if (url.pathname.startsWith("/api/providers")) return json({ ...providers, providerGroups: groups, providerUngroupedAt: null });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(ASSETS, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
  return { route, groups: () => groups.map((g) => g.members), order: () => providers.providers.map((p) => p.id) };
}

const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a provider switched off is dragged into, in and out of a group", { timeout: 300000 }, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(lang + " " + width + "px", async () => {
        const errors = [], s = server(lang);
        // tall enough that nothing scrolls while a row is held
        const ctx = await browser.newContext({ viewport: { width, height: 1100 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", s.route);
        await page.goto("http://magpie.test/?view=providers");
        await page.locator('.pv-glist[data-group="g-home"] > .row').waitFor();
        await page.evaluate(() => document.fonts.ready);

        // what each list on the page holds, and what the fake server does
        const lists = () => page.evaluate(() => Object.fromEntries([["work", '.pv-glist[data-group="g-work"]'], ["home", '.pv-glist[data-group="g-home"]'], ["none", "#providers"], ["off", "#offProviders"]]
          .map(([k, sel]) => [k, [...document.querySelectorAll(sel + " > .row.provider")].map((r) => r.dataset.id).join()])));
        const became = async (get, want, msg) => {
          let got;
          for (const end = Date.now() + 10000; Date.now() < end; await new Promise((r) => setTimeout(r, 20))) {
            got = await get();
            try { return assert.deepEqual(got, want); } catch {}
          }
          assert.deepEqual(got, want, msg);
        };
        const box = async (sel) => { const b = await page.locator(sel).boundingBox(); return { x: b.x + b.width / 2, y: b.y + b.height / 2, top: b.y, bottom: b.y + b.height }; };
        const row = (id) => `.row.provider[data-id="${id}"]`;
        const hold = async (id) => {
          assert.equal(await page.locator(row(id) + " .pv-handle").count(), 1, id + " is switched off and has no handle");
          const from = await box(row(id) + " .pv-handle");
          await page.mouse.move(from.x, from.y);
          await page.mouse.down();
          await page.mouse.move(from.x, from.y - 6, { steps: 3 });
          await page.locator(row(id) + ".dragging").waitFor();
          return from.x;
        };
        const shot = async (name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-provider-off-${name}-${lang}-${width}.png`) });
        };
        assert.deepEqual(await lists(), { work: "one,off-a,off-b", home: "two", none: "three", off: "off-c" });

        // among the ones off in its group: held over the one on there, it
        // still goes after it
        let x = await hold("off-b"), to = await box(row("one"));
        await page.mouse.move(x, to.top + 2, { steps: 10 });
        await page.waitForFunction(() => document.querySelector(".pv-slot")?.previousElementSibling?.dataset.id === "one");
        await shot("held");
        await page.mouse.up();
        await became(lists, { work: "one,off-b,off-a", home: "two", none: "three", off: "off-c" });
        await became(s.order, ["one", "two", "three", "off-b", "off-a", "off-c"]);
        assert.deepEqual(s.groups(), [["one", "off-a", "off-b"], ["two"]], "a move in a group changed who is in it");

        // from Turned off into another group
        await page.locator("#foldOff").click();
        await page.locator("#offProviders > .row").waitFor();
        x = await hold("off-c");
        to = await box(row("two"));
        await page.mouse.move(x, to.top + 2, { steps: 10 });
        await page.waitForFunction(() => document.querySelector(".pv-slot")?.parentElement.dataset.group === "g-home");
        await page.mouse.up();
        await became(lists, { work: "one,off-b,off-a", home: "two,off-c", none: "three", off: "" });
        await became(s.groups, [["one", "off-a", "off-b"], ["two", "off-c"]]);
        assert.equal(await page.locator("#offHead").isHidden(), true, "Turned off shows with nobody in it");

        // out of its group: past Ungrouped's rows, under Turned off, which is
        // drawn while the row is held
        x = await hold("off-a");
        await page.locator("#offHead").waitFor();
        to = await box("#offHead");
        await page.mouse.move(x, to.bottom + 6, { steps: 10 });
        await page.waitForFunction(() => document.querySelector(".pv-slot")?.parentElement.id === "offProviders");
        await shot("out");
        await page.mouse.up();
        await became(lists, { work: "one,off-b", home: "two,off-c", none: "three", off: "off-a" });
        await became(s.groups, [["one", "off-b"], ["two", "off-c"]]);
        assert.deepEqual((await s.order()).slice(0, 3), ["one", "two", "three"], "the order of the ones on moved");

        // Turned off folded: let go on its header, marked, it goes in
        await page.locator("#foldOff").click();
        await page.waitForFunction(() => document.querySelector("#offProviders").hidden);
        x = await hold("off-b");
        to = await box("#offHead");
        await page.mouse.move(x, to.y, { steps: 10 });
        await page.locator("#offHead.pv-drop").waitFor();
        await page.mouse.up();
        await became(s.groups, [["one"], ["two", "off-c"]]);
        assert.equal(await page.locator("#offProviders").isHidden(), true, "Turned off opened");

        // one on let go down there is still in no group, under Ungrouped
        x = await hold("one");
        await page.mouse.move(x, to.bottom + 30, { steps: 10 });
        await page.mouse.up();
        await became(s.groups, [[], ["two", "off-c"]]);
        assert.equal((await lists()).none, "three,one");
        assert.equal(await page.locator(".pv-drop, .pv-slot, .dragging").count(), 0);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
