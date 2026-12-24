// Run with Node's test runner and Playwright on the module path; see README.md.
// zoomq on X (#11386): of 40-odd routing groups a dozen are switched off for
// a while, a quota spent or a vendor down, and stood among the ones in use.
// The user's own groups switched off, pinned ones too, fold under one line
// after their ones on ("Switched off", with how many) and before the ones
// magpie found; folded at first, then as the reader left it. A filter,
// Select or one of them being edited holds it open, and a jump to one opens
// it. A group switched keeps its place until the reader leaves the page, and
// one alone folds as ten do. The order saved is never the page's: folding
// and switching post no order, and a move posts everyone in the order they
// had. In every language, Chromium and WebKit, down to 420px; no click moves
// the page.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const models = ["a/m", "b/m", "a/x"].map((id) => ({ id, name: id.slice(2), providerName: id[0].toUpperCase(), icon: "generic" }));
const grp = (id, name, more = {}) => ({ id, name, members: ["a/m", "b/m"], routing: "order", ready: true, memberInfo: ["a/m", "b/m"].map((id) => ({ id, ready: true })), ...more });
// as the user arranged them, on and off mixed
const GROUPS = [
  grp("auto-m", "Model M", { auto: true }),
  grp("night", "Night", { disabled: true }),
  grp("one", "One"),
  grp("held", "Held", { disabled: true, pinned: true }),
  grp("two", "Two", { pinned: true }),
  grp("spare", "Spare", { disabled: true }),
  grp("four", "Four"),
];

function serve(lang, posts, own = GROUPS, asked = "night") {
  let groups = own.map((g) => ({ ...g }));
  const route = { id: "r1", seq: 1, at: new Date().toISOString(), agent: "claude", asked: "group/" + asked, model: "a/m", provider: "a", status: 200, ms: 900, ttft: 300, in: 100, out: 20, done: true, group: { id: asked, name: GROUPS.find((g) => g.id === asked).name } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    const all = () => json({ models, pools: [], deciders: [], found: true, groups });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, series: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return all();
    if (url.pathname === "/api/groups/saved") return json({});
    if (url.pathname.startsWith("/api/groups/") && r.request().method() === "POST") {
      const what = url.pathname.slice("/api/groups/".length), body = JSON.parse(r.request().postData() || "{}");
      posts.push({ [what]: body });
      if (what === "switch") groups = groups.map((g) => g.id === body.id ? { ...g, disabled: !body.on } : g);
      if (what === "arrange") groups = body.order.map((id) => groups.find((g) => g.id === id));
      return all();
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/window/fit") return r.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? r.fulfill({ body, contentType }) : r.fulfill({ status: 404 }));
  };
}

async function open(browser, lang, { url = "http://magpie.test/?view=groups", groups, asked, width = 1100 } = {}) {
  const ctx = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
  const page = await ctx.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, posts, groups, asked));
  await page.goto(url);
  // the list as it is read down the page: a group's id, or a line's words
  // and count
  const list = () => page.locator(".rt-groups > *").evaluateAll((rs) => rs.map((r) => r.dataset.id || [...r.querySelectorAll(":scope > button > span")].map((s) => s.textContent).join(" ")));
  const reads = async (want, why) => {
    await page.waitForFunction((n) => document.querySelectorAll(".rt-groups > *").length === n, want.length).catch(() => {});
    assert.deepEqual(await list(), want, why);
  };
  const say = (k) => page.evaluate(([lang, k]) => lang === "en" ? k : I18N[lang]?.[k], [lang, k]);
  const row = (id) => page.locator(`.rt-groups > .rt-group[data-id="${id}"]`);
  const at = () => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => [e.id || e.className, e.scrollTop]).join(";"));
  return { ctx, page, errors, posts, reads, say, row, at, fold: page.locator(".rt-groups > .rt-gofffold > button") };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the user's groups switched off fold under one line`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      await t.test(lang, async () => {
        const { ctx, page, errors, posts, reads, say, row, at, fold } = await open(browser, lang);
        try {
          await row("one").waitFor();
          const off = await say("Switched off"), found = await say("Found by magpie");
          assert.ok(off && found, `${lang} has the words`);

          // folded at first: on (the pinned first), the off line, the found
          await reads(["two", "one", "four", `${off} 3`, `${found} 1`]);
          assert.equal(await fold.getAttribute("aria-expanded"), "false");
          assert.match(await page.locator(".rt-gcount").textContent(), /7.*4|4.*7/, "the page's count leaves out the folded ones");
          const before = await at();

          // opened: the pinned first, then as arranged; kept so, the
          // keyboard on the line, and nothing scrolled
          await fold.click();
          const opened = ["two", "one", "four", `${off} 3`, "held", "night", "spare", `${found} 1`];
          await reads(opened);
          assert.equal(await fold.getAttribute("aria-expanded"), "true");
          assert.equal(await page.evaluate(() => document.activeElement?.closest(".rt-gofffold") != null), true, "the keyboard left the line");
          await page.reload();
          await row("one").waitFor();
          await reads(opened, "opened isn't kept");

          // the menu and the switch are there as on every group; one moves
          // among the ones off alone, everyone else where they were saved
          await row("night").locator(".main").click({ button: "right" });
          const menu = page.locator(".row-menu");
          await menu.waitFor();
          assert.equal(await menu.getByRole("menuitem", { name: await say("Move up") }).isDisabled(), true, "Move up past the pinned one");
          await menu.getByRole("menuitem", { name: await say("Move down") }).click();
          await reads(["two", "one", "four", `${off} 3`, "held", "spare", "night", `${found} 1`]);
          await page.waitForFunction((s) => document.querySelector("#status").textContent.includes(s), await say("Group order saved"));
          assert.deepEqual(posts, [{ arrange: { order: ["auto-m", "one", "held", "two", "spare", "night", "four"] } }]);

          // switched on, it stays in its place under the pointer, and so
          // does one switched off, until the reader leaves the page
          await row("spare").locator("button.rt-gon").click();
          await page.waitForFunction(() => document.querySelector('.rt-group[data-id="spare"] button.rt-gon')?.getAttribute("aria-checked") === "true");
          await row("one").locator("button.rt-gon").click();
          await page.waitForFunction(() => document.querySelector('.rt-group[data-id="one"] button.rt-gon')?.getAttribute("aria-checked") === "false");
          await reads(["two", "one", "four", `${off} 3`, "held", "spare", "night", `${found} 1`], "a switch moved a row");
          assert.equal(await at(), before, "a click moved the page");
          await page.evaluate(() => window.show("routing"));
          await page.locator("#view-groups").waitFor({ state: "hidden" });
          await page.evaluate(() => window.show("groups"));
          await reads(["two", "spare", "four", `${off} 3`, "held", "one", "night", `${found} 1`], "back on the page");

          // folded again, kept so too; a filter and Select hold it open
          await fold.click();
          const shut = ["two", "spare", "four", `${off} 3`, `${found} 1`];
          await reads(shut);
          await page.locator(".rt-gfilter").fill("night");
          await reads([`${off} 1`, "night"], "a filter doesn't find one switched off");
          assert.equal(await fold.isDisabled(), true);
          await page.locator(".rt-gfilter").fill("");
          await reads(shut);
          await page.locator("button.rt-gselect").click();
          await row("night").locator("input[type=checkbox]").waitFor();
          assert.equal(await fold.isDisabled(), true);
          await page.locator(".rt-gsel > button:not(.rt-gremove)").click(); // Done
          await reads(shut);

          // found by name (the finder): its editor opens, held in sight, and
          // the reader's own fold is as they left it the next time
          await page.evaluate(() => window.routingOpenGroup("night"));
          await page.locator(".rt-groups > .rt-gedit").waitFor();
          assert.equal(await fold.isDisabled(), true, "the line folds away an open editor");
          assert.equal(await fold.getAttribute("aria-expanded"), "true");
          await page.reload();
          await row("two").waitFor();
          await reads(shut, "a jump is kept as the reader's own unfolding");

          // folding and switching sent no order: the only one is the move's
          assert.deepEqual(posts.map((p) => Object.keys(p)[0]), ["arrange", "switch", "switch"]);
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }

        // narrow: the line fits, as the found one does, and looks the same
        const n = await open(browser, lang, { width: 420 });
        try {
          await n.fold.waitFor();
          const look = (cls) => n.page.locator(`.rt-groups > .${cls} > button`).evaluate((b) => {
            const l = b.closest(".rt-groups").getBoundingClientRect(), r = b.getBoundingClientRect(), s = getComputedStyle(b);
            return { fits: r.left >= l.left - 0.5 && r.right <= l.right + 0.5, height: r.height, font: s.fontSize, color: s.color, chevron: getComputedStyle(b, "::after").width, sideways: document.documentElement.scrollWidth > innerWidth };
          });
          const a = await look("rt-gofffold"), b = await look("rt-gfoundfold");
          assert.deepEqual(a, b);
          assert.deepEqual([a.fits, a.sideways], [true, false]);
          assert.ok(a.height < 50, `the line is ${a.height}px high`);
          await n.fold.click();
          await n.row("held").waitFor();
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await n.page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-off-fold-${engine}-${lang}-420.png`) });
          }
          assert.deepEqual(n.errors, []);
        } finally {
          await n.ctx.close();
        }
      });
    }

    // a request names its group, folded away: switched off since, or found
    for (const [asked, key] of [["night", "magpie.routingOffOpen"], ["auto-m", "magpie.routingFoundOpen"]]) {
      await t.test(`a click on a request's group goes to ${asked}, folded away`, async () => {
        const { ctx, page, errors, row, posts } = await open(browser, "en", { url: "http://magpie.test/?view=routing", asked });
        try {
          await page.locator(`#view-routing .rt-go[data-go="group:${asked}"]`).first().click();
          await row(asked).waitFor();
          assert.equal(await page.locator("#view-groups").isVisible(), true);
          assert.equal(await row(asked).evaluate((r) => { const b = r.getBoundingClientRect(); return b.top >= 0 && b.bottom <= innerHeight; }), true, "the row is out of sight");
          assert.equal(await page.evaluate((k) => localStorage.getItem(k), key), null, "a jump is kept as the reader's own unfolding");
          assert.deepEqual([posts, errors], [[], []]);
        } finally {
          await ctx.close();
        }
      });
    }

    await t.test("one alone folds too; with none on they are the list", async () => {
      const one = await open(browser, "en", { groups: GROUPS.filter((g) => ["one", "night"].includes(g.id)) });
      try {
        await one.row("one").waitFor();
        await one.reads(["one", "Switched off 1"]);
        // the last one on, switched off: it stays, and with none on the
        // next time there is no line over the whole list
        await one.row("one").locator("button.rt-gon").click();
        await one.page.waitForFunction(() => document.querySelector('.rt-group[data-id="one"].disabled'));
        await one.reads(["one", "Switched off 1"]);
        await one.page.reload();
        await one.row("one").waitFor();
        await one.reads(["night", "one"]);
        assert.deepEqual(one.errors, []);
      } finally {
        await one.ctx.close();
      }
    });
  });
}
