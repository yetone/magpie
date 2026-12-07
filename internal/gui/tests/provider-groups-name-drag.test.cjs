// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord: a group on the Providers page could be dragged only by
// its grip, a few pixels in the margin before its name. Its name drags it
// too now, Ungrouped's as well, once the mouse has moved: a click on the
// name still folds and opens it and saves nothing else, the click that
// ends a drag folds nothing, Escape puts the group back, and the name
// shows the grabbing hand while it is held. A finger on the name, the
// name while picking or searching, and the rename box take nothing up.
// In all five languages at 1100px and 420px on Chromium and WebKit;
// MAGPIE_ASSETS selects older assets to see it fail, BROWSER, LANGS and
// WIDTHS narrow a run.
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
  const providers = {
    providers: [prov("openai", "OpenAI"), prov("relay-a", "Relay A"), prov("anthropic", "Anthropic"), prov("relay-b", "Relay B"),
      prov("deepseek", "DeepSeek"), prov("relay-d", "Relay D"), prov("spare", "Spare")],
    presets: [], excluded: [], gateway: { running: true, window: true },
  };
  let groups = [
    { id: "g-relays", name: "Relays", members: ["relay-a", "relay-b"] },
    { id: "g-official", name: "Official", members: ["openai", "anthropic"] },
    { id: "g-folded", name: "Folded", members: ["relay-d"], folded: true },
  ];
  let at = null, unfolded = false;
  const posted = [];
  const putAt = (a, n) => (a == null || a < 0 || a >= n ? null : a);
  const list = () => ({ ...providers, providerGroups: groups, providerUngroupedAt: at, providerUngroupedFolded: unfolded });
  const route = async (route) => {
    const request = route.request(), url = new URL(request.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (request.method() !== "GET" && url.pathname !== "/api/update/using" && url.pathname !== "/api/page-away") posted.push([url.pathname, request.postDataJSON()]);
    // as provgroups.go
    if (url.pathname === "/api/providers/groups/fold") {
      const b = request.postDataJSON();
      if (b.ungrouped) unfolded = b.folded;
      else groups = groups.map((g) => (g.id === b.id ? { ...g, folded: b.folded } : g));
      return json({});
    }
    if (url.pathname === "/api/providers/groups") {
      const body = request.postDataJSON();
      groups = body.groups.map((g) => ({ ...g, folded: groups.find((x) => x.id === g.id)?.folded || false }));
      if ("ungroupedAt" in body) at = putAt(body.ungroupedAt, groups.length);
      return json({ providerGroups: groups, providerUngroupedAt: at });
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
  return { posted, route, groups: () => groups.map((g) => [g.name, !!g.folded]), at: () => at };
}

// the headers from the top, Ungrouped as ""
const heads = (page) => page.evaluate(() => [...document.querySelectorAll("#pvGroups > .pv-ghead")]
  .filter((h) => h.getClientRects().length).map((h) => (h.dataset.group ? h.querySelector(".label").textContent : "")));

const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a Providers group is dragged by its name, and a click on it still folds it", { timeout: 600000 }, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(lang + " " + width + "px", async () => {
        const errors = [], s = server(lang);
        const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("dialog", (d) => { errors.push("native dialog: " + d.message()); d.dismiss(); });
        await page.route("**/*", s.route);
        await page.goto("http://magpie.test/?view=providers");
        await page.locator("#pvGroups > .pv-ghead").nth(3).waitFor();
        await page.evaluate(() => document.fonts.ready);
        const settled = async (get, want, msg) => {
          for (const end = Date.now() + 5000; Date.now() < end; await new Promise((r) => setTimeout(r, 20))) {
            try { return assert.deepEqual(get(), want); } catch {}
          }
          assert.deepEqual(get(), want, msg);
        };
        const head = (id) => `#pvGroups > .pv-ghead[data-group="${id}"]`, label = (id) => head(id) + " .fold .label";
        const box = async (sel) => { const b = await page.locator(sel).boundingBox(); return { x: b.x + b.width / 2, y: b.y + b.height / 2, top: b.y }; };
        const open = (id) => page.locator(head(id) + " + .list").isVisible();
        const scroll = () => page.evaluate(() => document.querySelector("#view-providers").scrollTop);
        const groupsPosts = () => s.posted.filter((p) => p[0] === "/api/providers/groups").length;
        assert.deepEqual(await heads(page), ["Relays", "Official", "Folded", ""]);

        // a click on the name folds the group and opens it again, and
        // saves only the fold
        const top0 = await scroll();
        await page.locator(label("g-official")).click();
        await page.waitForFunction((sel) => document.querySelector(sel + " + .list").hidden, head("g-official"));
        await settled(() => s.groups()[1], ["Official", true], "a click on the name didn't fold the group");
        await page.locator(label("g-official")).click();
        await page.waitForFunction((sel) => !document.querySelector(sel + " + .list").hidden, head("g-official"));
        await settled(() => s.groups()[1], ["Official", false]);
        assert.equal(groupsPosts(), 0, "a click on the name saved the groups");
        assert.equal(await scroll(), top0, "a click on the name moved the page");
        assert.equal(await page.locator(".pv-ghead.dragging").count(), 0);

        // pressed on the name and moved up over the first group: it goes
        // first, saved, and stays open (the click after letting go folds
        // nothing); the name shows the grabbing hand while held
        let from = await box(label("g-official")), to = await box(head("g-relays"));
        await page.mouse.move(from.x, from.y);
        await page.mouse.down();
        await page.mouse.move(from.x, from.y - 6, { steps: 3 });
        await page.locator(".pv-ghead.dragging").waitFor().catch(() => assert.fail("pressing on the name and moving didn't take the group up"));
        assert.equal(await page.locator(head("g-official") + " + .list").isHidden(), true, "a held group's rows show");
        const hand = await page.evaluate(() => [getComputedStyle(document.querySelector(".pv-ghead.dragging .fold")).cursor, getComputedStyle(document.querySelector(".pv-ghead.dragging .pv-ggrip")).cursor]);
        assert.equal(hand[0], hand[1], "the held name's pointer isn't the grip's grabbing hand");
        await page.mouse.move(from.x, to.top + 2, { steps: 8 });
        await page.mouse.up();
        await page.waitForFunction(() => document.querySelector("#pvGroups > .pv-ghead .label").textContent === "Official");
        await settled(() => s.groups(), [["Official", false], ["Relays", false], ["Folded", true]]);
        await page.waitForTimeout(50);
        assert.equal(await open("g-official"), true, "letting go of the name folded the group");
        assert.equal(await page.locator(".pv-ghead.dragging, .pv-slot").count(), 0);

        // Escape while held puts it back, and the click after letting go
        // folds nothing
        let posts = s.posted.length;
        from = await box(label("g-folded"));
        to = await box(head("g-official"));
        await page.mouse.move(from.x, from.y);
        await page.mouse.down();
        await page.mouse.move(from.x, from.y - 6, { steps: 3 });
        await page.locator(".pv-ghead.dragging").waitFor();
        await page.mouse.move(from.x, to.top + 2, { steps: 8 });
        await page.keyboard.press("Escape");
        await page.locator(".pv-ghead.dragging").waitFor({ state: "detached" });
        await page.mouse.up();
        await page.waitForTimeout(150);
        assert.deepEqual(await heads(page), ["Official", "Relays", "Folded", ""]);
        assert.equal(s.posted.length, posts, "Escape, or the click after it, saved something");

        // Ungrouped is dragged by its name too, to the top
        from = await box(label(""));
        to = await box(head("g-official"));
        await page.mouse.move(from.x, from.y);
        await page.mouse.down();
        await page.mouse.move(from.x, from.y - 6, { steps: 3 });
        await page.locator(".pv-ghead.dragging").waitFor();
        await page.mouse.move(from.x, to.top + 2, { steps: 10 });
        await page.mouse.up();
        await page.waitForFunction(() => document.querySelector("#pvGroups > .pv-ghead").dataset.group === "");
        await settled(() => s.at(), 0, "Ungrouped's place wasn't saved at the top");
        assert.equal(await open(""), true, "letting go of Ungrouped's name folded it");

        // a finger on the name scrolls, as it did: nothing is taken up
        posts = s.posted.length;
        const lifted = await page.evaluate((sel) => {
          const b = document.querySelector(sel), r = b.getBoundingClientRect(), x = r.left + 10, y = r.top + r.height / 2;
          const at = (type, dy) => ({ pointerId: 7, pointerType: "touch", isPrimary: true, button: type === "pointermove" ? -1 : 0, buttons: 1, clientX: x, clientY: y + dy, bubbles: true, cancelable: true });
          b.dispatchEvent(new PointerEvent("pointerdown", at("pointerdown", 0)));
          document.dispatchEvent(new PointerEvent("pointermove", at("pointermove", 30)));
          const up = !!document.querySelector(".pv-ghead.dragging");
          document.dispatchEvent(new PointerEvent("pointerup", at("pointerup", 30)));
          return up;
        }, head("g-relays") + " .fold");
        assert.equal(lifted, false, "a finger on the name took the group up");

        // while picking, the name takes nothing up (the grip is hidden)
        const pressMove = async (sel) => {
          const f = await box(sel);
          await page.mouse.move(f.x, f.y);
          await page.mouse.down();
          await page.mouse.move(f.x, f.y + 30, { steps: 5 });
          const up = await page.locator(".pv-ghead.dragging").count();
          await page.mouse.up();
          return up;
        };
        await page.locator("#pvSelect").click();
        await page.locator("#view-providers.pv-picking").waitFor();
        assert.equal(await pressMove(label("g-relays")), 0, "the name took the group up while picking");
        await page.keyboard.press("Escape");
        await page.locator("#view-providers.pv-picking").waitFor({ state: "detached" });
        // while searching (the fold is off), neither
        await page.locator("#pvQ").fill("relay");
        await page.waitForFunction((sel) => document.querySelector(sel).disabled, head("g-relays") + " .fold");
        assert.equal(await pressMove(label("g-relays")), 0, "the name took the group up while searching");
        await page.locator("#pvQ").fill("");
        await page.waitForFunction((sel) => !document.querySelector(sel).disabled, head("g-relays") + " .fold");
        assert.equal(groupsPosts(), 2, "picking, searching or a finger saved the groups");
        assert.deepEqual(s.posted.slice(posts).filter((p) => p[0].startsWith("/api/providers/groups")), []);

        // Rename still opens its box, which takes nothing up either
        await page.locator(head("g-relays")).click({ button: "right" });
        const menu = page.locator(".pop.row-menu");
        await menu.waitFor();
        await menu.locator(".rm-item", { hasText: await page.evaluate(() => t("Rename")) }).click();
        const name = page.locator(head("g-relays") + " .rename-in");
        await name.waitFor();
        assert.equal(await pressMove(head("g-relays") + " .rename-in"), 0, "the rename box took the group up");
        await name.fill("Relays 2");
        await name.press("Enter");
        await page.waitForFunction((sel) => document.querySelector(sel)?.textContent === "Relays 2", label("g-relays"));
        await settled(() => s.groups().map((g) => g[0]), ["Official", "Relays 2", "Folded"]);

        await ctx.close();
        assert.deepEqual(errors, []);
      });
    }
  });
}
