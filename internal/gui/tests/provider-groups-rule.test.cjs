// Run with Node's test runner and Playwright on the module path; see README.md.
// KaCli on Discord: a group on the Providers page can collect providers by
// name. ⋯ › Collect by name… takes a regular expression in the header's
// place, refuses one that isn't, and the providers in no group whose name
// or id it finds (any case) are drawn in that group, one added later too.
// A provider put somewhere by hand stays there: Remove from group keeps a
// collected one in Ungrouped through a reload, Move to group puts one in
// another group though the rule finds it, and moved back the rule has it
// again. An empty rule takes it away and the ones it collected go back.
// Only the groups are posted. Every language, Chromium and WebKit, a
// narrow window; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const ASSETS = path.resolve(__dirname, "../assets");
const prov = (id, name, extra = {}) => ({
  id, name, icon: "generic", host: id + ".example.com", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: id + "-chat", name: name + " Chat", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…" + id }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ...extra,
});

// one magpie per language: its groups outlive a page
function server(lang) {
  const providers = {
    providers: [prov("openai", "OpenAI"), prov("relay-a", "Relay A"), prov("anthropic", "Anthropic"), prov("acme", "ACME relay"), prov("relay-b", "Relay B")],
    presets: [], excluded: [], gateway: { running: true, window: true },
  };
  let groups = [{ id: "g-relays", name: "Relays", members: [] }, { id: "g-other", name: "Other", members: ["anthropic"] }];
  const posted = [];
  const list = () => ({ ...providers, providerGroups: groups });
  const route = async (route) => {
    const request = route.request(), url = new URL(request.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (request.method() !== "GET" && url.pathname !== "/api/update/using" && url.pathname !== "/api/page-away") posted.push([url.pathname, request.postDataJSON()]);
    if (url.pathname === "/api/providers/groups") {
      groups = request.postDataJSON().groups;
      return json({ providerGroups: groups });
    }
    if (url.pathname === "/api/providers") return json(list());
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(ASSETS, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
  return { posted, route, groups: () => groups, add: (p) => providers.providers.push(p) };
}

// the rows under each header, Ungrouped's as ""
const shown = (page) => page.evaluate(() => Object.fromEntries([...document.querySelectorAll("#pvGroups > .pv-ghead")].map((h) =>
  [h.dataset.group, [...h.nextElementSibling.children].filter((r) => r.matches(".row.provider") && r.getClientRects().length).map((r) => r.dataset.id)])));
const overflow = (page) => page.evaluate(() => {
  const out = [], v = document.querySelector("#view-providers"), r = v.getBoundingClientRect();
  if (document.documentElement.scrollWidth > document.documentElement.clientWidth) out.push("page");
  for (const e of v.querySelectorAll(".pv-ghead > *")) {
    const b = e.getBoundingClientRect();
    if (b.width && (b.left < r.left - 0.5 || b.right > r.right + 0.5)) out.push(e.className + " " + b.left + "-" + b.right);
  }
  return out;
});

const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a group collects providers by name", { timeout: 300000 }, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      await t.test(lang, async () => {
        const errors = [], s = server(lang);
        const open = async () => {
          const ctx = await browser.newContext({ viewport: { width: 420, height: 900 }, reducedMotion: "reduce" });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          page.on("dialog", (d) => { errors.push("native dialog: " + d.message()); d.dismiss(); });
          await page.route("**/*", s.route);
          await page.goto("http://magpie.test/?view=providers");
          await page.locator("#pvGroups .row.provider").nth(4).waitFor({ state: "attached" });
          return page;
        };
        let page = await open();
        const tr = (k, vars) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
        const menu = () => page.locator(".pop.row-menu");
        const box = () => page.locator(".pv-ghead .rename-in");
        const status = (m) => page.waitForFunction((m) => document.querySelector("#status")?.textContent.includes(m), m);
        assert.deepEqual(await shown(page), { "g-relays": [], "g-other": ["anthropic"], "": ["openai", "relay-a", "acme", "relay-b"] });

        // ⋯ › Collect by name…: a box in the header's place; what isn't a
        // regular expression is refused and the box stays
        const rule = async (v) => {
          await page.locator('.pv-ghead[data-group="g-relays"]').click({ button: "right" });
          await menu().waitFor();
          assert.deepEqual(await menu().locator(".rm-name").allTextContents(), [await tr("Rename"), await tr("Collect by name…"), await tr("Delete")]);
          await menu().locator(".rm-item", { hasText: await tr("Collect by name…") }).click();
          await box().waitFor();
          assert.equal(await box().getAttribute("placeholder"), await tr("Name or id, as a regular expression"));
          assert.deepEqual(await overflow(page), []);
          await box().fill(v);
          await box().press("Enter");
        };
        const posts = s.posted.length;
        await rule("relay(");
        await status(await tr("That isn't a regular expression"));
        assert.equal(await box().getAttribute("aria-invalid"), "true");
        assert.equal(s.posted.length, posts, "a rule that isn't one was posted");
        await box().fill("^relay");
        assert.equal(await box().getAttribute("aria-invalid"), null);
        // by id or by name, any case, found anywhere
        await box().fill("relay");
        await box().press("Enter");
        await page.waitForFunction(() => document.querySelectorAll('.pv-glist[data-group="g-relays"] > .row.provider').length === 3);
        assert.deepEqual(await shown(page), { "g-relays": ["relay-a", "acme", "relay-b"], "g-other": ["anthropic"], "": ["openai"] });
        assert.deepEqual(s.groups(), [{ id: "g-relays", name: "Relays", members: [], match: "relay" }, { id: "g-other", name: "Other", members: ["anthropic"] }]);
        assert.equal(await page.locator('.pv-ghead[data-group="g-relays"] .fold').getAttribute("title"), await tr("Collects providers whose name or id matches {rule}", { rule: "relay" }));
        assert.equal(await page.locator('.pv-ghead[data-group="g-relays"] .note').textContent(), "3");

        // one added later is collected too
        s.add(prov("relay-new", "Relay New"));
        s.add(prov("zhipu", "Zhipu"));
        await page.context().close();
        page = await open();
        await page.locator('.row.provider[data-id="zhipu"]').waitFor({ state: "attached" });
        assert.deepEqual(await shown(page), { "g-relays": ["relay-a", "acme", "relay-b", "relay-new"], "g-other": ["anthropic"], "": ["openai", "zhipu"] });

        // taken out by hand: it stays in Ungrouped, a reload too
        const moveTo = async (id, to) => {
          await page.locator(`#pvGroups .row.provider[data-id="${id}"] .name`).click({ button: "right" });
          await menu().waitFor();
          await menu().locator(".rm-item", { hasText: await tr("Move to group") }).click();
          await menu().waitFor();
          await menu().locator(".rm-item", { hasText: to }).click();
          await menu().waitFor({ state: "detached" });
        };
        await moveTo("relay-b", await tr("Remove from group"));
        await page.waitForFunction(() => document.querySelector('#providers > .row.provider[data-id="relay-b"]'));
        assert.deepEqual(s.groups()[0], { id: "g-relays", name: "Relays", members: [], match: "relay", out: ["relay-b"] });
        await page.context().close();
        page = await open();
        assert.deepEqual(await shown(page), { "g-relays": ["relay-a", "acme", "relay-new"], "g-other": ["anthropic"], "": ["openai", "relay-b", "zhipu"] });
        // moved into another group though the rule finds it: it stays there
        await moveTo("acme", "Other");
        await status(await tr("Moved to {group}", { group: "Other" }));
        assert.deepEqual(await shown(page), { "g-relays": ["relay-a", "relay-new"], "g-other": ["anthropic", "acme"], "": ["openai", "relay-b", "zhipu"] });
        // and moved back, it is the group's own and out of no list
        await moveTo("relay-b", "Relays");
        await status(await tr("Moved to {group}", { group: "Relays" }));
        assert.deepEqual(s.groups(), [{ id: "g-relays", name: "Relays", members: ["relay-b"], match: "relay" }, { id: "g-other", name: "Other", members: ["anthropic", "acme"] }]);
        assert.deepEqual(await shown(page), { "g-relays": ["relay-a", "relay-b", "relay-new"], "g-other": ["anthropic", "acme"], "": ["openai", "zhipu"] });
        assert.deepEqual(await overflow(page), []);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-provider-groups-rule-${lang}.png`) });
        }

        // the rule emptied: the ones it collected go back, the ones put
        // in by hand stay
        await rule("");
        await page.waitForFunction(() => !document.querySelector('.pv-glist > .row.provider[data-id="relay-a"]'));
        assert.deepEqual(s.groups(), [{ id: "g-relays", name: "Relays", members: ["relay-b"] }, { id: "g-other", name: "Other", members: ["anthropic", "acme"] }]);
        assert.deepEqual(await shown(page), { "g-relays": ["relay-b"], "g-other": ["anthropic", "acme"], "": ["openai", "relay-a", "relay-new", "zhipu"] });
        assert.equal(await page.locator('.pv-ghead[data-group="g-relays"] .fold').getAttribute("title"), null);

        assert.deepEqual([...new Set(s.posted.map((p) => p[0]))], ["/api/providers/groups"]);
        if (lang !== "en") for (const k of ["Collect by name…", "Name or id, as a regular expression", "That isn't a regular expression", "Collects providers whose name or id matches {rule}"]) assert.notEqual(await tr(k), k, "no translation of " + k);
        await page.context().close();
        assert.deepEqual(errors, []);
      });
    }
  });
}
