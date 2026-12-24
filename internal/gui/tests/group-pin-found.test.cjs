// Run with Node's test runner and Playwright on the module path; see README.md.
// An X user: the routing groups magpie found and their own were listed
// mixed together, and none could be pinned, so changing one meant
// scrolling far to find it. The Routing page lists the user's own groups
// first and the ones magpie found after them, folded under one line
// (folded at first, as the reader left it after); a filter or Select holds
// it open. A group of the user's is pinned from its menu (posting
// groups/pin with its id alone), listed at the top with a pin by its name,
// and moves up and down among the pinned ones; one magpie found can't be
// until it is changed, as Share says. The order posted on a move is every
// group's, the found ones where they were: the page's order is all a pin
// changes. The tray panel lists a pinned Manual group first. In every
// language, Chromium and WebKit, down to a narrow window; no click moves
// the page.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "a/m", name: "m", providerName: "A", icon: "generic" },
  { id: "b/m", name: "m", providerName: "B", icon: "generic" },
  { id: "a/x", name: "x", providerName: "A", icon: "generic" },
  { id: "b/x", name: "x", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true }));
const base = {
  "auto-m": { id: "auto-m", name: "Model M", members: ["a/m", "b/m"], auto: true, ready: true, memberInfo: info(["a/m", "b/m"]) },
  one: { id: "one", name: "One", members: ["a/x"], ready: true, memberInfo: info(["a/x"]) },
  "auto-x": { id: "auto-x", name: "Model X", members: ["a/x", "b/x"], auto: true, ready: true, memberInfo: info(["a/x", "b/x"]) },
  two: { id: "two", name: "Two", members: ["a/x", "b/x"], routing: "manual", ready: true, memberInfo: info(["a/x", "b/x"]) },
  four: { id: "four", name: "Four", members: ["a/m", "b/m"], routing: "manual", ready: true, memberInfo: info(["a/m", "b/m"]) },
  three: { id: "three", name: "Three", members: ["b/m"], disabled: true, ready: true, memberInfo: info(["b/m"]) },
  "auto-z": { id: "auto-z", name: "auto-z", members: [], auto: true, hidden: true, memberInfo: [] },
};

function serve(lang, posts) {
  let order = ["auto-m", "one", "auto-x", "two", "four", "three", "auto-z"];
  const pinned = new Set();
  const groups = () => ({ models, pools: [], deciders: [], found: true, groups: order.map((id) => ({ ...base[id], ...(pinned.has(id) ? { pinned: true } : {}) })) });
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, series: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/saved") return json({});
    if (url.pathname === "/api/groups/pin") {
      const body = JSON.parse(r.request().postData() || "{}");
      posts.push({ pin: body });
      if (body.on) pinned.add(body.id); else pinned.delete(body.id);
      return json(groups());
    }
    if (url.pathname === "/api/groups/arrange") {
      const body = JSON.parse(r.request().postData() || "{}");
      posts.push({ order: body.order });
      order = body.order;
      return json(groups());
    }
    if (url.pathname.startsWith("/api/groups/") && r.request().method() === "POST") { posts.push({ wrong: url.pathname }); return json(groups()); }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/window/fit") return r.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? r.fulfill({ body, contentType }) : r.fulfill({ status: 404 }));
  };
}

// until: a condition on what the fake server was sent
async function until(f, ms = 5000) {
  for (const end = Date.now() + ms; !f(); await new Promise((r) => setTimeout(r, 20))) if (Date.now() > end) throw new Error("timed out: " + f);
}
const listed = (page) => page.locator(".rt-groups > .rt-group").evaluateAll((rs) => rs.map((r) => r.dataset.id));
const keys = ["Found by magpie", "Pin to top", "Unpin", "Pinned", "{name} pinned", "{name} unpinned", "Move up", "Move down", "Found by magpie: change it first to make it yours"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: own groups first, found ones folded, one pinned`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
      const page = await ctx.newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-group-pin-found.png`) });
        }
        for (const p of ctx.pages()) await p.unrouteAll({ behavior: "ignoreErrors" });
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      page.on("console", (m) => { if (m.type() === "error" && /said twice/.test(m.text())) errors.push(m.text()); });
      const server = serve(lang, posts); // one, for the page and the tray panel
      await page.route("**/*", server);
      // the one switched off in sight, under its line (group-off-fold)
      await page.addInitScript(() => localStorage.setItem("magpie.routingOffOpen", "1"));
      await page.goto("http://magpie.test/?view=groups");
      await page.locator(".rt-groups > .rt-group").nth(2).waitFor();
      const w = await page.evaluate(([lang, keys]) => Object.fromEntries(keys.map((k) => [k, lang === "en" ? k : I18N[lang]?.[k]])), [lang, keys]);
      assert.deepEqual(Object.entries(w).filter(([, v]) => !v).map(([k]) => k), [], `${lang} has every word`);
      const say = (k, name) => w[k].replace("{name}", name);

      // the user's own first, on then off; the found ones folded under one
      // line that says how many, and no "found by magpie" on a row
      assert.deepEqual(await listed(page), ["one", "two", "four", "three"]);
      const fold = page.locator(".rt-groups > .rt-gfoundfold > button");
      assert.equal(await fold.getAttribute("aria-expanded"), "false");
      assert.deepEqual(await fold.locator("span").allTextContents(), [w["Found by magpie"], "2"]);
      assert.equal(await page.locator(".rt-groups .nm small.auto").count(), 0);
      assert.equal(await page.locator(".rt-ghidden").count(), 0, "the removed found groups' line shows while folded");
      await page.locator(".rt-gsec").evaluate((x) => x.scrollIntoView({ block: "center" })); // as the reader would
      await page.waitForTimeout(200);
      const at = () => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => [e.id || e.className, e.scrollTop]).join(";"));
      const before = await at();

      // unfolded: they follow, in the order they have, with the removed
      // one's line under them; kept so
      await fold.click();
      await page.waitForFunction(() => document.querySelectorAll(".rt-groups > .rt-group").length === 6);
      assert.deepEqual(await listed(page), ["one", "two", "four", "three", "auto-m", "auto-x"]);
      assert.equal(await fold.getAttribute("aria-expanded"), "true");
      assert.equal(await page.locator(".rt-ghidden").count(), 1);
      assert.equal(await page.evaluate(() => localStorage.getItem("magpie.routingFoundOpen")), "1");
      assert.equal(await page.evaluate(() => document.activeElement?.closest(".rt-gfoundfold") != null), true, "the keyboard left the fold");

      // a found one can't be pinned, and says why
      await page.locator(".rt-group[data-id=auto-m] .main").click({ button: "right" });
      const menu = page.locator(".row-menu");
      await menu.waitFor();
      const foundPin = menu.getByRole("menuitem", { name: w["Pin to top"] });
      assert.equal(await foundPin.isDisabled(), true, "a found group pinned");
      assert.equal(await foundPin.getAttribute("title"), w["Found by magpie: change it first to make it yours"]);
      await page.keyboard.press("Escape");
      await menu.waitFor({ state: "detached" });

      // Two pinned: the top, a pin by its name, the id alone posted
      await page.locator(".rt-group[data-id=two] .main").click({ button: "right" });
      await menu.waitFor();
      await menu.getByRole("menuitem", { name: w["Pin to top"] }).click();
      await page.waitForFunction((m) => document.querySelector("#status").textContent.includes(m), say("{name} pinned", "Two"));
      assert.deepEqual(posts, [{ pin: { id: "two", on: true } }]);
      assert.deepEqual(await listed(page), ["two", "one", "four", "three", "auto-m", "auto-x"]);
      const pin = page.locator(".rt-group[data-id=two] .nm .rt-gpin");
      assert.equal(await pin.getAttribute("title"), w.Pinned);
      assert.equal(await page.locator(".rt-gpin").count(), 1);
      assert.equal(await page.locator(".rt-gedit").count(), 0, "the menu opened the editor");

      // moves stay among their own: the first unpinned one can't go up past
      // the pinned, and down it trades with Four; the order posted keeps
      // the found ones where they were
      await page.locator(".rt-group[data-id=one] .main").click({ button: "right" });
      await menu.waitFor();
      assert.equal(await menu.getByRole("menuitem", { name: w["Move up"] }).isDisabled(), true, "Move up past a pinned group");
      await menu.getByRole("menuitem", { name: w["Move down"] }).click();
      await page.waitForFunction(() => [...document.querySelectorAll(".rt-groups > .rt-group")].map((r) => r.dataset.id).join() === "two,four,one,three,auto-m,auto-x");
      await until(() => posts.at(-1)?.order);
      assert.deepEqual(posts.at(-1), { order: ["auto-m", "auto-x", "two", "four", "one", "three", "auto-z"] });
      // the last found one can't go down, nor the first up past the user's
      await page.locator(".rt-group[data-id=auto-m] .rt-ghandle").click();
      await menu.waitFor();
      assert.equal(await menu.getByRole("menuitem", { name: w["Move up"] }).isDisabled(), true, "a found group moved up among the user's");
      await page.keyboard.press("Escape");
      await menu.waitFor({ state: "detached" });

      // a filter holds the section open; let go, it folds as it was
      await fold.click();
      await page.waitForFunction(() => document.querySelectorAll(".rt-groups > .rt-group").length === 4);
      assert.equal(await page.evaluate(() => localStorage.getItem("magpie.routingFoundOpen")), "0");
      await page.locator(".rt-gfilter").fill("model");
      await page.waitForFunction(() => [...document.querySelectorAll(".rt-groups > .rt-group")].map((r) => r.dataset.id).join() === "auto-m,auto-x");
      assert.equal(await fold.isDisabled(), true);
      assert.equal(await fold.getAttribute("aria-expanded"), "true");
      await page.locator(".rt-gfilter").fill("");
      await page.waitForFunction(() => [...document.querySelectorAll(".rt-groups > .rt-group")].map((r) => r.dataset.id).join() === "two,four,one,three");

      // unpinned, it goes back where the user arranged it
      await page.locator(".rt-group[data-id=two] .main").click({ button: "right" });
      await menu.waitFor();
      await menu.getByRole("menuitem", { name: w.Unpin }).click();
      await page.waitForFunction((m) => document.querySelector("#status").textContent.includes(m), say("{name} unpinned", "Two"));
      assert.deepEqual(posts.at(-1), { pin: { id: "two", on: false } });
      assert.deepEqual(await listed(page), ["two", "four", "one", "three"]);
      assert.equal(await page.locator(".rt-gpin").count(), 0);
      assert.equal(await at(), before, "a click moved the page");

      // narrow: the fold line and a pinned name fit in the card
      await page.locator(".rt-group[data-id=four] .main").click({ button: "right" });
      await menu.waitFor();
      await menu.getByRole("menuitem", { name: w["Pin to top"] }).click();
      await page.locator(".rt-group[data-id=four] .rt-gpin").waitFor();
      await page.setViewportSize({ width: 420, height: 800 });
      await page.waitForTimeout(100);
      const fit = await page.evaluate(() => {
        const list = document.querySelector(".rt-groups").getBoundingClientRect(), f = document.querySelector(".rt-gfoundfold > button").getBoundingClientRect();
        const pin = document.querySelector(".rt-gpin").getBoundingClientRect(), nm = document.querySelector(".rt-gpin").closest(".nm").getBoundingClientRect();
        return { fold: f.left >= list.left - 0.5 && f.right <= list.right + 0.5 && f.height < 60, pin: pin.width > 0 && pin.left >= nm.left && pin.right <= nm.right + 0.5,
          sideways: document.documentElement.scrollWidth > innerWidth };
      });
      assert.deepEqual(fit, { fold: true, pin: true, sideways: false });
      assert.deepEqual(errors, []);

      // the tray panel: the pinned Manual group (Four, after Two as arranged) first
      const panel = await ctx.newPage();
      await panel.setViewportSize({ width: 440, height: 520 });
      panel.setDefaultTimeout(5000);
      panel.setDefaultNavigationTimeout(60000);
      panel.on("pageerror", (e) => errors.push(e.message));
      await panel.route("**/*", server); // its state: Four pinned, Two not
      await panel.goto("http://magpie.test/?mode=panel");
      await panel.locator('[data-ptab="routing"]').click();
      await panel.locator(".pr-pick").nth(1).waitFor();
      assert.deepEqual(await panel.locator(".pr-pick").evaluateAll((rs) => rs.map((r) => r.dataset.id)), ["four", "two"]);
      assert.deepEqual(errors, []);
    });
  }
}
