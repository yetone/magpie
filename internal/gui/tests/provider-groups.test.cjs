// Run with Node's test runner and Playwright on the module path; see README.md.
// #7230 (a Discord user with 30+ providers): the Providers page has the
// user's own groups. A row's right-click and Select's bar move providers
// into a group (a new one named where its header goes) and out of one;
// each group folds on its own, and the fold is kept by magpie, so a reload
// and another browser find it as it was left; ⋯ renames or deletes it,
// and deleting puts its providers back in the list. A provider switched
// off stays in its group, dimmed, after the ones on; Turned off lists the
// ones off in no group. The search finds providers in a folded group and
// leaves its fold as it was. A row moves among its own group's rows. Only
// the groups are posted; the order changes only as a move asks. The
// providers in no group show under Ungrouped while there are groups
// (provider-groups-ungrouped.test.cjs has the rest). With no
// groups the page is what it was: nothing added, pvgroups.js not loaded
// until a right-click, and loading it changes no pixel past antialiasing; with
// PVG_BASE_ASSETS (an older assets folder) the page is compared with that
// one's, pixel for pixel. Every language, Chromium and WebKit, a narrow
// window; no backend, the API is faked here.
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

// one magpie per language: its groups outlive a page and a browser
function server(lang) {
  const providers = {
    providers: [
      prov("openai", "OpenAI"),
      prov("relay-a", "Relay A"),
      prov("anthropic", "Anthropic"),
      prov("relay-b", "Relay B"),
      prov("deepseek", "DeepSeek"),
      prov("relay-c", "Relay C"),
      prov("relay-off", "Relay Off", { off: true }),
      prov("old-off", "Old Off", { off: true }),
    ],
    presets: [], excluded: [], gateway: { running: true, window: true },
  };
  let groups = [];
  const posted = [];
  const list = () => ({ ...providers, ...(groups.length ? { providerGroups: groups } : {}) });
  const route = (assets, loaded) => async (route) => {
    const request = route.request(), url = new URL(request.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname.endsWith(".js")) loaded?.push(url.pathname);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (request.method() !== "GET" && url.pathname !== "/api/update/using" && url.pathname !== "/api/page-away") posted.push([url.pathname, request.postDataJSON()]);
    if (url.pathname === "/api/providers/groups") {
      // as provgroups.go: a group's fold is the fold route's
      groups = request.postDataJSON().groups.map((g) => ({ ...g, folded: groups.find((x) => x.id === g.id)?.folded || false }));
      return json({ providerGroups: groups });
    }
    if (url.pathname === "/api/providers/groups/fold") {
      const { id, folded } = request.postDataJSON(), g = groups.find((x) => x.id === id);
      if (!g) return json({ error: "no such group" }, 404);
      g.folded = folded;
      return json({ providerGroups: groups });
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
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
  return { posted, route, groups: () => groups, order: () => providers.providers.map((p) => p.id) };
}

// what shows: the ungrouped rows, each group's (with its header, count and
// fold) and the turned-off ones
const shown = (page) => page.evaluate(() => {
  const vis = (e) => !!e && e.getClientRects().length > 0;
  const ids = (l) => [...(l?.children || [])].filter(vis).map((r) => r.dataset.id);
  return {
    list: ids(document.querySelector("#providers")),
    groups: [...document.querySelectorAll("#pvGroups > .pv-ghead:not(.pv-gnone)")].filter(vis).map((h) => {
      const l = h.nextElementSibling, b = h.querySelector(".fold");
      return { name: b.querySelector(".label").textContent, n: b.querySelector(".note").textContent, open: b.getAttribute("aria-expanded"), rows: ids(l) };
    }),
    off: ids(document.querySelector("#offProviders")),
  };
});
const overflow = (page) => page.evaluate(() => {
  const out = [], v = document.querySelector("#view-providers"), r = v.getBoundingClientRect();
  if (document.documentElement.scrollWidth > document.documentElement.clientWidth) out.push("page");
  if (v.scrollWidth > v.clientWidth) out.push("view " + v.scrollWidth + ">" + v.clientWidth);
  for (const e of v.querySelectorAll(".pv-ghead > *, .pv-sel > *")) {
    const b = e.getBoundingClientRect();
    if (b.width && (b.left < r.left - 0.5 || b.right > r.right + 0.5)) out.push(e.className + " " + b.left + "-" + b.right);
  }
  return out;
});
// the gap between each card shown and the next thing under it
const gaps = (page) => page.evaluate(() => {
  const vis = (e) => e.getClientRects().length > 0;
  const boxes = [...document.querySelectorAll("#providers, #pvGroups > *, #offHead, #offProviders")].filter(vis);
  const out = [];
  for (let i = 0; i + 1 < boxes.length; i++) {
    if (!boxes[i].classList.contains("list")) continue;
    out.push(Math.round(boxes[i + 1].getBoundingClientRect().top - boxes[i].getBoundingClientRect().bottom));
  }
  return out;
});

// how many pixels of two screenshots differ by more than antialiasing
// does: a rounded corner drawn on another layer is a level or three off
// (Chromium on Linux, #9179), which no one can see
const differ = (page, a, b) => page.evaluate(async ([a, b]) => {
  const px = async (png) => {
    const img = new Image();
    img.src = "data:image/png;base64," + png;
    await img.decode();
    const c = document.createElement("canvas");
    c.width = img.width; c.height = img.height;
    const x = c.getContext("2d");
    x.drawImage(img, 0, 0);
    return x.getImageData(0, 0, c.width, c.height);
  };
  const [p, q] = [await px(a), await px(b)];
  if (p.width !== q.width || p.height !== q.height) return Infinity;
  let n = 0;
  for (let i = 0; i < p.data.length; i += 4) if (Math.max(...[0, 1, 2].map((k) => Math.abs(p.data[i + k] - q.data[i + k]))) > 16) n++;
  return n;
}, [a.toString("base64"), b.toString("base64")]);

const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const VIEWPORT = { width: 420, height: 900 };
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Providers page's own groups", { timeout: 300000 }, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      await t.test(lang, async () => {
        const errors = [], s = server(lang);
        const open = async (assets = ASSETS, loaded) => {
          const ctx = await browser.newContext({ viewport: VIEWPORT, reducedMotion: "reduce" });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          page.on("dialog", (d) => { errors.push("native dialog: " + d.message()); d.dismiss(); });
          await page.route("**/*", s.route(assets, loaded));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator("#view-providers .row.provider").nth(7).waitFor({ state: "attached" });
          await page.evaluate(() => document.fonts.ready);
          return page;
        };
        const still = async (page) => {
          await page.mouse.move(0, 0);
          await page.waitForTimeout(150);
          return page.locator("#view-providers").screenshot({ animations: "disabled", caret: "hide" });
        };

        // no groups: the page as it was. Nothing added, pvgroups.js not
        // loaded; a right-click loads it, and the list drawn again after
        // is the same, pixel for pixel
        const loaded = [];
        let page = await open(ASSETS, loaded);
        const tr = (k, vars) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
        assert.equal(await page.locator("#pvGroups, .pv-ghead, .pv-glist").count(), 0, "a page with no groups has a group's parts");
        assert(!loaded.includes("/pvgroups.js"), "pvgroups.js loaded with no groups");
        const before = await still(page);
        if (process.env.PVG_BASE_ASSETS) {
          const base = await open(path.resolve(process.env.PVG_BASE_ASSETS));
          assert.equal(await differ(page, before, await still(base)), 0, "the page with no groups differs from " + process.env.PVG_BASE_ASSETS);
          await base.context().close();
        }
        await page.locator('#providers > .row.provider[data-id="relay-a"] .name').click({ button: "right" });
        let menu = page.locator(".pop.row-menu");
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".rm-name").allTextContents(), await Promise.all(["Move to top", "Move up", "Move down", "Move to bottom", "Move to group", "Use first", "Never a fallback", "Only on this device", "Remove"].map((k) => tr(k))));
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });
        await page.locator("#pvQ").fill("relay");
        await page.locator("#pvQ").fill("");
        await page.evaluate(() => { document.activeElement.blur(); renderProviders(); });
        assert.equal(await page.locator("#pvGroups").count(), 0);
        assert.equal(await differ(page, before, await still(page)), 0, "loading pvgroups.js changed the page with no groups");
        assert.deepEqual(s.posted, [], "nothing posted");

        // a row's right-click: Move to group › Add a group…, named in place
        await page.locator('#providers > .row.provider[data-id="relay-a"] .name').click({ button: "right" });
        await menu.waitFor();
        await menu.locator(".rm-item", { hasText: await tr("Move to group") }).click();
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".rm-name").allTextContents(), [await tr("Add a group…")]);
        await menu.locator(".rm-item").click();
        let name = page.locator(".pv-ghead .rename-in");
        await name.waitFor();
        assert.equal(await name.getAttribute("placeholder"), await tr("Name the group"));
        assert.deepEqual(await overflow(page), []);
        await name.fill("Relays");
        await name.press("Enter");
        await page.waitForFunction(() => document.querySelector('.pv-glist > .row.provider[data-id="relay-a"]'));
        await page.waitForFunction((s) => document.querySelector("#status")?.textContent.includes(s), await tr("Moved to {group}", { group: "Relays" }));
        assert.deepEqual(s.groups().map((g) => [g.name, g.members]), [["Relays", ["relay-a"]]]);
        const gid = s.groups()[0].id;
        assert.deepEqual(await shown(page), { list: ["openai", "anthropic", "relay-b", "deepseek", "relay-c"], groups: [{ name: "Relays", n: "1", open: "true", rows: ["relay-a"] }], off: [] });
        // the rest under Ungrouped, after the group, with how many
        assert.deepEqual(await page.locator("#pvGroups > *").evaluateAll((xs) => xs.map((x) => x.id || x.className)), ["row-head off-head pv-ghead", "list pv-glist", "row-head off-head pv-ghead pv-gnone", "providers"]);
        assert.deepEqual(await page.locator(".pv-gnone .fold").evaluate((b) => [b.querySelector(".label").textContent, b.querySelector(".note").textContent]), [await tr("Ungrouped"), "5"]);

        // Select: two picked, moved at once, the picks cleared after
        await page.locator("#pvSelect").click();
        const bar = page.locator("#pvSel");
        await bar.waitFor();
        const mv = bar.locator(".pv-move");
        assert.equal((await mv.textContent()).trim(), await tr("Move to group"));
        assert.equal(await mv.isDisabled(), true, "nothing picked, nothing to move");
        await page.locator('#providers > .row.pv-pick[data-id="relay-b"]').click();
        await page.locator('#providers > .row.pv-pick[data-id="relay-c"]').click();
        assert.deepEqual(await overflow(page), []);
        await mv.click();
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".rm-name").allTextContents(), ["Relays", await tr("Add a group…")]);
        await menu.locator(".rm-item").first().click();
        await page.waitForFunction(() => document.querySelectorAll(".pv-glist > .row.pv-pick").length === 3);
        assert.equal(await page.locator("#view-providers .row.pv-pick.picked").count(), 0, "the picks stayed after the move");
        assert.equal(await mv.isDisabled(), true);
        await bar.locator(".pv-done").click();
        await bar.waitFor({ state: "hidden" });
        assert.deepEqual(s.groups()[0].members, ["relay-a", "relay-b", "relay-c"]);

        // one switched off: its menu is Move to group and Remove; in the group
        // it is dimmed, after the ones on, and gone from Turned off
        await page.locator("#foldOff").click();
        await page.locator('#offProviders > .row.provider[data-id="relay-off"] .name').click({ button: "right" });
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".rm-name").allTextContents(), [await tr("Move to group"), await tr("Remove")]);
        await menu.locator(".rm-item").first().click();
        await menu.waitFor();
        await menu.locator(".rm-item", { hasText: "Relays" }).click();
        await page.waitForFunction(() => document.querySelector('.pv-glist > .row.provider.off[data-id="relay-off"]'));
        assert.deepEqual(await shown(page), { list: ["openai", "anthropic", "deepseek"], groups: [{ name: "Relays", n: "4", open: "true", rows: ["relay-a", "relay-b", "relay-c", "relay-off"] }], off: ["old-off"] });
        assert.equal(await page.locator('.pv-glist > .row[data-id="relay-off"] .badge.off').count(), 1, "the one off isn't marked");
        assert.equal(await page.locator("#offCount").textContent(), "1");
        // in a group already: checked, and Remove from group offered
        await page.locator('.pv-glist > .row.provider[data-id="relay-b"] .name').click({ button: "right" });
        await menu.waitFor();
        await menu.locator(".rm-item", { hasText: await tr("Move to group") }).click();
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".rm-name").allTextContents(), ["Relays", await tr("Add a group…"), await tr("Remove from group")]);
        assert.deepEqual(await menu.locator(".rm-item").evaluateAll((bs) => bs.map((b) => b.disabled)), [true, false, false]);
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });
        // each card 10px or more from what is under it, nothing off the side
        for (const g of await gaps(page)) assert(g >= 10, "cards " + g + "px apart: " + (await gaps(page)));
        assert.deepEqual(await overflow(page), []);

        // a row moves among its group's: Move up is off on the first, Alt+↑
        // and a drag go past the group's rows only, in the one order
        await page.locator('.pv-glist > .row.provider[data-id="relay-a"] .name').click({ button: "right" });
        await menu.waitFor();
        assert.deepEqual((await menu.locator(".rm-item").evaluateAll((bs) => bs.map((b) => b.disabled))).slice(0, 4), [false, true, false, false]);
        await page.keyboard.press("Escape");
        // the order saved: the status is said in the task that draws it again
        const saved = async () => {
          await page.waitForFunction((s) => document.querySelector("#status")?.textContent.includes(s), await tr("Provider order saved"));
          await page.evaluate(() => (document.querySelector("#status").textContent = ""));
        };
        await page.locator('.pv-glist > .row.provider[data-id="relay-c"] .pv-handle').focus();
        await page.keyboard.press("Alt+ArrowUp");
        await saved();
        await page.waitForFunction(() => [...document.querySelectorAll(".pv-glist > .row.provider")].map((r) => r.dataset.id).join() === "relay-a,relay-c,relay-b,relay-off");
        assert.deepEqual(s.order(), ["openai", "relay-a", "anthropic", "relay-c", "relay-b", "deepseek", "relay-off", "old-off"]);
        const handle = (id) => page.locator(`.pv-glist > .row.provider[data-id="${id}"] .pv-handle`).boundingBox();
        const from = await handle("relay-b"), to = await handle("relay-a");
        await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
        await page.mouse.down();
        await page.mouse.move(from.x + from.width / 2, to.y - 10, { steps: 12 });
        await page.locator(".pv-glist > .row.dragging").waitFor();
        await page.mouse.up();
        await saved();
        await page.waitForFunction(() => [...document.querySelectorAll(".pv-glist > .row.provider")].map((r) => r.dataset.id).join() === "relay-b,relay-a,relay-c,relay-off");
        // relay-b takes relay-a's place in the one order, relay-a after it
        assert.deepEqual(s.order(), ["openai", "relay-b", "relay-a", "anthropic", "relay-c", "deepseek", "relay-off", "old-off"]);
        assert.deepEqual(s.groups()[0].members, ["relay-a", "relay-b", "relay-c", "relay-off"], "a move changed the group");

        // folded: kept by magpie, so a reload and another browser have it
        const head = page.locator(`.pv-ghead[data-group="${gid}"]`);
        await head.locator(".fold").click();
        await page.waitForFunction(() => document.querySelector(".pv-glist").hidden);
        assert.deepEqual(s.posted.at(-1), ["/api/providers/groups/fold", { id: gid, folded: true }]);
        assert.equal(await head.locator(".fold").getAttribute("aria-expanded"), "false");
        await page.context().close();
        page = await open();
        menu = page.locator(".pop.row-menu");
        name = page.locator(".pv-ghead .rename-in");
        assert.deepEqual((await shown(page)).groups, [{ name: "Relays", n: "4", open: "false", rows: [] }], "the fold wasn't kept");

        // the search finds the ones in a folded group, and leaves the fold
        const posts = s.posted.length;
        await page.locator("#pvQ").fill("relay b");
        await page.waitForFunction(() => !document.querySelector(".pv-glist").hidden);
        assert.deepEqual(await shown(page), { list: [], groups: [{ name: "Relays", n: "1", open: "true", rows: ["relay-b"] }], off: [] });
        assert.equal(await page.locator(".pv-ghead:not(.pv-gnone) .fold").isDisabled(), true);
        await page.locator("#pvQ").fill("deepseek");
        assert.deepEqual(await shown(page), { list: ["deepseek"], groups: [], off: [] }, "a header over no match");
        await page.locator("#pvQ").press("Escape");
        await page.waitForFunction(() => document.querySelector(".pv-glist").hidden);
        assert.equal(await page.locator(".pv-ghead:not(.pv-gnone) .fold").isDisabled(), false);
        assert.equal(s.posted.length, posts, "the search posted something");
        await page.locator(".pv-ghead:not(.pv-gnone) .fold").click();
        await page.waitForFunction(() => !document.querySelector(".pv-glist").hidden);

        // ⋯: Rename, in place, and Delete, which puts them back
        const more = page.locator(".pv-ghead .pv-gmore");
        assert.equal(await more.getAttribute("aria-label"), await tr("Rename or delete {name}", { name: "Relays" }));
        await page.locator(".pv-ghead:not(.pv-gnone)").hover();
        await more.click();
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".rm-name").allTextContents(), [await tr("Rename"), await tr("Collect by name…"), await tr("Delete")]);
        await menu.locator(".rm-item").first().click();
        await name.waitFor();
        assert.equal(await name.inputValue(), "Relays");
        await name.fill("中转站 · Official relays for every agent we run");
        assert.deepEqual(await overflow(page), []);
        await name.press("Enter");
        await page.waitForFunction(() => document.querySelector(".pv-ghead .label")?.textContent.startsWith("中转站"));
        assert.equal(s.groups()[0].name, "中转站 · Official relays for every agent we run");
        assert.deepEqual(await overflow(page), [], "a long name runs off the side");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-provider-groups-${lang}.png`) });
        }
        await page.locator(".pv-ghead:not(.pv-gnone)").click({ button: "right" });
        await menu.waitFor();
        await menu.locator(".rm-item", { hasText: await tr("Delete") }).click();
        await page.locator("#pvGroups").waitFor({ state: "detached" });
        await page.waitForFunction((s) => document.querySelector("#status")?.textContent.includes(s), await tr("Deleted group {name}", { name: "中转站 · Official relays for every agent we run" }));
        assert.deepEqual(s.groups(), []);
        assert.deepEqual(await shown(page), { list: ["openai", "relay-b", "relay-a", "anthropic", "relay-c", "deepseek"], groups: [], off: [] });
        assert.equal(await page.locator("#offCount").textContent(), "2", "the one off went back to Turned off");

        // only the groups, the fold and the moves asked for were posted
        assert.deepEqual([...new Set(s.posted.map((p) => p[0]))].sort(), ["/api/providers/arrange", "/api/providers/groups", "/api/providers/groups/fold"]);
        if (lang !== "en") for (const k of ["Move to group", "Add a group…", "Remove from group", "Name the group", "Deleted group {name}", "Moved to {group}", "Rename or delete {name}", "Ungrouped", "{name} is the name of the list of providers in no group"]) assert.notEqual(await tr(k), k, "no translation of " + k);
        await page.context().close();
        assert.deepEqual(errors, []);
      });
    }
  });
}
