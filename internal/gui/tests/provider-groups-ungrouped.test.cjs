// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord: once the Providers page has a group of the user's own,
// the providers in no group show under an Ungrouped header (未分类) of
// their own, last at first. It folds like a group, and the fold is kept
// by magpie; its grip drags it, or Alt+↑/↓ moves it, among the groups, and
// its place is kept by magpie too, so a reload has both. A row let go in
// it leaves its group. It is no group: no ⋯, no menu, and no group can be
// named or renamed to it, in the language shown or English, any case (the
// box stays open and says why; a blur keeps the old name). A group saved
// with that name before keeps it. With nobody in it, its header isn't
// drawn, until a row is held, to be let go there; with no groups, there is
// no header at all. Every language, Chromium and WebKit, 1100px and 420px;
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

// one magpie: its groups, Ungrouped's place and fold outlive a page
function server(lang, ps, groups) {
  const providers = { providers: ps, presets: [], excluded: [], gateway: { running: true, window: true } };
  const posted = [];
  // as provgroups.go: where the providers in none go, null for last
  let at = null, folded = false;
  const putAt = (a, n) => (a == null || a < 0 || a >= n ? null : a);
  const list = () => ({ ...providers, ...(groups.length ? { providerGroups: groups } : {}), providerUngroupedAt: at, providerUngroupedFolded: folded });
  const answer = () => ({ providerGroups: groups, providerUngroupedAt: at, providerUngroupedFolded: folded });
  const route = async (route) => {
    const request = route.request(), url = new URL(request.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (request.method() !== "GET" && url.pathname !== "/api/update/using" && url.pathname !== "/api/page-away") posted.push([url.pathname, request.postDataJSON()]);
    if (url.pathname === "/api/providers/groups") {
      const body = request.postDataJSON(), was = groups;
      groups = body.groups.map((g) => ({ ...g, folded: groups.find((x) => x.id === g.id)?.folded || false }));
      if ("ungroupedAt" in body) at = putAt(body.ungroupedAt, groups.length);
      else if (at != null) { const above = new Set(was.slice(0, at).map((g) => g.id)); at = putAt(groups.filter((g) => above.has(g.id)).length, groups.length); }
      return json(answer());
    }
    if (url.pathname === "/api/providers/groups/fold") {
      const b = request.postDataJSON();
      if (b.ungrouped) folded = b.folded;
      else { const g = groups.find((x) => x.id === b.id); if (!g) return json({ error: "no such group" }, 404); g.folded = b.folded; }
      return json(answer());
    }
    if (url.pathname === "/api/providers/arrange") {
      const { order } = request.postDataJSON();
      providers.providers = order.map((id) => providers.providers.find((p) => p.id === id));
      return json(list());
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
  return { posted, route, groups: () => groups.map((g) => [g.name, g.members]), at: () => at, folded: () => folded };
}

// the headers shown from the top, "" for Ungrouped, each with its rows
const heads = (page) => page.evaluate(() => {
  const vis = (e) => !!e && e.getClientRects().length > 0;
  return [...document.querySelectorAll("#pvGroups > .pv-ghead")].filter(vis).map((h) => [
    h.matches(".pv-gnone") ? "" : h.querySelector(".label").textContent,
    [...h.nextElementSibling.children].filter((r) => vis(r) && r.matches(".provider")).map((r) => r.dataset.id),
  ]);
});
const overflow = (page) => page.evaluate(() => {
  const out = [], v = document.querySelector("#view-providers"), r = v.getBoundingClientRect();
  if (document.documentElement.scrollWidth > document.documentElement.clientWidth) out.push("page");
  if (v.scrollWidth > v.clientWidth) out.push("view " + v.scrollWidth + ">" + v.clientWidth);
  for (const e of v.querySelectorAll(".pv-ghead > *")) {
    const b = e.getBoundingClientRect();
    if (b.width && (b.left < r.left - 0.5 || b.right > r.right + 0.5)) out.push(e.className + " " + b.left + "-" + b.right);
  }
  return out;
});

const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Providers page's providers in no group under Ungrouped", { timeout: 600000 }, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(lang + " " + width + "px", async () => {
        const errors = [];
        const ps = () => [prov("openai", "OpenAI"), prov("relay-a", "Relay A"), prov("anthropic", "Anthropic"), prov("relay-b", "Relay B"),
          prov("deepseek", "DeepSeek"), prov("qwen", "Qwen"), prov("old-off", "Old Off", { off: true })];
        // a group saved as Ungrouped before the name was the list's keeps it
        let s = server(lang, ps(), [
          { id: "g-relays", name: "Relays", members: ["relay-a", "relay-b"] },
          { id: "g-old", name: "Ungrouped", members: ["deepseek"] },
        ]);
        const open = async (srv = s) => {
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          page.on("dialog", (d) => { errors.push("native dialog: " + d.message()); d.dismiss(); });
          await page.route("**/*", srv.route);
          await page.goto("http://magpie.test/?view=providers");
          await page.locator("#view-providers .row.provider").nth(6).waitFor({ state: "attached" });
          await page.evaluate(() => document.fonts.ready);
          return page;
        };
        let page = await open();
        const tr = (k, vars) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
        const U = await tr("Ungrouped"), why = await tr("{name} is the name of the list of providers in no group", { name: U });
        const said = async (text) => {
          await page.waitForFunction((s) => document.querySelector("#status")?.textContent.includes(s), text);
          await page.evaluate(() => (document.querySelector("#status").textContent = ""));
        };
        const settled = async (get, want, msg) => {
          for (const end = Date.now() + 5000; Date.now() < end; await new Promise((r) => setTimeout(r, 20))) {
            try { return assert.deepEqual(get(), want); } catch {}
          }
          assert.deepEqual(get(), want, msg);
        };
        const box = async (sel) => { const b = await page.locator(sel).boundingBox(); return { x: b.x + b.width / 2, y: b.y + b.height / 2, top: b.y, bottom: b.y + b.height }; };
        const drag = async (from, y) => {
          await page.mouse.move(from.x, from.y);
          await page.mouse.down();
          await page.mouse.move(from.x, from.y + (y < from.y ? -6 : 6), { steps: 3 });
          await page.locator(".dragging").waitFor();
          await page.mouse.move(from.x, y, { steps: 12 });
          await page.mouse.up();
        };
        const none = ".pv-ghead.pv-gnone", menu = () => page.locator(".pop.row-menu"), name = () => page.locator(".pv-ghead .rename-in");

        // Ungrouped, last, over the ones on in no group; the group named
        // Ungrouped before is a group as it was, with its ⋯
        assert.deepEqual(await heads(page), [["Relays", ["relay-a", "relay-b"]], ["Ungrouped", ["deepseek"]], ["", ["openai", "anthropic", "qwen"]]]);
        assert.deepEqual(await page.locator(none + " .fold").evaluate((b) => [b.querySelector(".label").textContent, b.querySelector(".note").textContent, b.getAttribute("aria-expanded")]), [U, "3", "true"]);
        assert.equal(await page.locator(none).evaluate((h) => h.nextElementSibling.id), "providers");
        assert.equal(await page.locator(none + " .pv-gmore").count(), 0, "Ungrouped has a ⋯");
        assert.equal(await page.locator('.pv-ghead[data-group="g-old"] .pv-gmore').count(), 1);
        assert.equal(await page.locator(none + " .pv-ggrip").getAttribute("aria-label"), await tr("Arrange {agent}", { agent: U }));
        assert.deepEqual(await overflow(page), []);
        // no menu of its own
        await page.locator(none + " .fold").click({ button: "right" });
        await page.waitForTimeout(150);
        assert.equal(await menu().count(), 0, "Ungrouped has a menu");

        // folded, and magpie keeps it
        await page.locator(none + " .fold").click();
        await page.waitForFunction(() => document.querySelector("#providers").hidden);
        await settled(() => s.folded(), true);
        assert.deepEqual(s.posted.at(-1), ["/api/providers/groups/fold", { ungrouped: true, folded: true }]);
        await page.context().close();
        page = await open();
        assert.equal(await page.locator(none + " .fold").getAttribute("aria-expanded"), "false", "the fold wasn't kept");
        assert.deepEqual((await heads(page)).at(-1), ["", []]);
        // a search shows its matches whatever the fold says
        await page.locator("#pvQ").fill("qwen");
        assert.deepEqual(await heads(page), [["", ["qwen"]]]);
        await page.locator("#pvQ").press("Escape");
        await page.locator(none + " .fold").click();
        await page.waitForFunction(() => !document.querySelector("#providers").hidden);
        await settled(() => s.folded(), false);

        // Alt+↑ on its grip: over the group above, kept
        await page.locator(none + " .pv-ggrip").focus();
        await page.keyboard.press("Alt+ArrowUp");
        await page.waitForFunction(() => document.querySelectorAll("#pvGroups > .pv-ghead")[1]?.matches(".pv-gnone"));
        await settled(() => s.at(), 1);
        assert.equal(await page.evaluate(() => document.activeElement?.closest(".pv-ghead")?.matches(".pv-gnone")), true, "the grip lost the focus");
        await page.context().close();
        page = await open();
        assert.deepEqual((await heads(page)).map((h) => h[0]), ["Relays", "", "Ungrouped"], "its place wasn't kept");

        // a row from a group let go in Ungrouped leaves the group
        let from = await box('.pv-glist > .row[data-id="relay-b"] .pv-handle'), to = await box('#providers > .row[data-id="anthropic"]');
        await drag(from, to.top + 4);
        await page.waitForFunction(() => document.querySelector('#providers > .row[data-id="relay-b"]'));
        await settled(() => s.groups(), [["Relays", ["relay-a"]], ["Ungrouped", ["deepseek"]]]);
        await said(await tr("Provider order saved"));
        assert.deepEqual(await heads(page), [["Relays", ["relay-a"]], ["", ["openai", "relay-b", "anthropic", "qwen"]], ["Ungrouped", ["deepseek"]]]);
        // every row has its logo: none is shared with another row
        assert.deepEqual(await page.$$eval("#pvGroups .row.provider .pv-handle", (hs) => hs.filter((h) => !h.querySelector(".ic")).map((h) => h.closest(".row").dataset.id)), []);
        // dragged by its grip over the first group: first, kept
        from = await box(none + " .pv-ggrip");
        to = await box('.pv-ghead[data-group="g-relays"]');
        await drag(from, to.top + 2);
        await settled(() => s.at(), 0);
        assert.deepEqual((await heads(page)).map((h) => h[0]), ["", "Relays", "Ungrouped"]);
        assert.equal(await page.locator(".pv-slot, .dragging").count(), 0);
        assert.equal(s.posted.filter((p) => p[0] === "/api/providers/groups").at(-1)[1].ungroupedAt, 0);

        // no group takes its name: the box stays open and says why, in
        // the language shown or English, any case
        await page.locator('#providers > .row[data-id="qwen"] .name').click({ button: "right" });
        await menu().waitFor();
        await menu().locator(".rm-item", { hasText: await tr("Move to group") }).click();
        await menu().waitFor();
        await menu().locator(".rm-item", { hasText: await tr("Add a group…") }).click();
        await name().waitFor();
        const posts = s.posted.length;
        for (const v of [U, " " + U.toLowerCase() + " ", "UNGROUPED"]) {
          await name().fill(v);
          await name().press("Enter");
          await said(why);
          assert.equal(await name().getAttribute("aria-invalid"), "true", v + " was taken");
          assert(await name().evaluate((i) => i === document.activeElement), "the box lost the focus");
        }
        assert.deepEqual(await overflow(page), []);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-provider-groups-ungrouped-${lang}-${width}.png`) });
        }
        await name().fill("Ungrouped models");
        assert.equal(await name().getAttribute("aria-invalid"), null, "typing left it marked");
        await name().press("Escape");
        await name().waitFor({ state: "detached" });
        // renamed to it and left: the old name stays
        await page.locator('.pv-ghead[data-group="g-relays"]').hover();
        await page.locator('.pv-ghead[data-group="g-relays"] .pv-gmore').click();
        await menu().waitFor();
        await menu().locator(".rm-item").first().click();
        await name().waitFor();
        await name().fill(U);
        await name().evaluate((i) => i.blur());
        await said(why);
        await name().waitFor({ state: "detached" });
        assert.equal(await page.locator('.pv-ghead[data-group="g-relays"] .label').textContent(), "Relays");
        assert.equal(s.posted.length, posts, "a group was saved with Ungrouped's name");
        // the group with that name already keeps it
        await page.locator('.pv-ghead[data-group="g-old"]').click({ button: "right" });
        await menu().waitFor();
        await menu().locator(".rm-item").first().click();
        await name().waitFor();
        assert.equal(await name().inputValue(), "Ungrouped");
        await name().press("Enter");
        await name().waitFor({ state: "detached" });
        assert.equal(await page.locator('.pv-ghead[data-group="g-old"] .label').textContent(), "Ungrouped");
        assert.deepEqual(s.groups(), [["Relays", ["relay-a"]], ["Ungrouped", ["deepseek"]]]);

        // every group deleted: no header, the list as it was
        for (const id of ["g-relays", "g-old"]) {
          await page.locator(`.pv-ghead[data-group="${id}"]`).click({ button: "right" });
          await menu().waitFor();
          await menu().locator(".rm-item").last().click();
          await page.locator(`.pv-ghead[data-group="${id}"]`).waitFor({ state: "detached" });
        }
        await page.locator("#pvGroups").waitFor({ state: "detached" });
        assert.equal(await page.locator(".pv-ghead").count(), 0);
        assert.deepEqual(await page.evaluate(() => [...document.querySelector("#view-providers").children].map((x) => x.id).filter((id) => ["pvNone", "providers", "offHead"].includes(id))), ["pvNone", "providers", "offHead"]);
        await page.context().close();

        // with every provider on in a group, no Ungrouped header, until a
        // row is held: let go there, it leaves its group
        s = server(lang, ps(), [{ id: "g-all", name: "All", members: ["openai", "relay-a", "anthropic", "relay-b", "deepseek", "qwen"] }]);
        page = await open();
        assert.deepEqual(await heads(page), [["All", ["openai", "relay-a", "anthropic", "relay-b", "deepseek", "qwen"]]]);
        assert.equal(await page.locator(none).isHidden(), true, "Ungrouped with nobody is drawn");
        // held and put back: Ungrouped with nobody shows while it is held
        from = await box('.pv-glist > .row[data-id="deepseek"] .pv-handle');
        await page.mouse.move(from.x, from.y);
        await page.mouse.down();
        await page.mouse.move(from.x, from.y + 6, { steps: 3 });
        await page.locator(".row.provider.dragging").waitFor();
        await page.locator(none).waitFor();
        await page.keyboard.press("Escape");
        await page.mouse.up();
        await page.locator(none).waitFor({ state: "hidden" });
        assert.equal(await page.locator(".pv-slot, .dragging").count(), 0);
        from = await box('.pv-glist > .row[data-id="qwen"] .pv-handle');
        await page.mouse.move(from.x, from.y);
        await page.mouse.down();
        await page.mouse.move(from.x, from.y + 6, { steps: 3 });
        await page.locator(".row.provider.dragging").waitFor();
        await page.locator(none).waitFor();
        to = await box(none);
        await page.mouse.move(from.x, to.bottom + 20, { steps: 12 });
        await page.waitForFunction(() => document.querySelector(".pv-slot")?.parentElement.id === "providers");
        await page.mouse.up();
        await settled(() => s.groups(), [["All", ["openai", "relay-a", "anthropic", "relay-b", "deepseek"]]]);
        await page.waitForFunction(() => document.querySelector('#providers > .row[data-id="qwen"]'));
        assert.deepEqual((await heads(page)).at(-1), ["", ["qwen"]]);
        assert.equal(await page.locator(".pv-slot, .dragging").count(), 0);
        await page.context().close();

        // no groups: no header at all
        s = server(lang, ps(), []);
        page = await open();
        assert.equal(await page.locator("#pvGroups, .pv-ghead").count(), 0, "a page with no groups has Ungrouped");
        await page.context().close();
        if (lang !== "en") assert.notEqual(U, "Ungrouped", "no translation of Ungrouped");
        assert.deepEqual(errors, []);
      });
    }
  });
}
