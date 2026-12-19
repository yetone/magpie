// Run with Node's test runner and Playwright on the module path; see README.md.
// The routing groups page's toolbar follows the reader down (chen on
// Discord: 隐藏套餐, 模板, 路由组市场, 导入, 智能创建, 选择 and + 新建组
// scrolled away with a long list). Beside the sidebar, once the toolbar's
// row is out of sight its buttons show in the title bar's empty room,
// between the page's name and the bar's icons, overlapping neither, and go
// back into their row when it shows again. They are the same buttons, so
// Hide plans and Select work from the bar as from the row: Select's bar
// (Remove, Done) stays in sight over the groups, and nothing scrolls on
// the click. A narrow window has no room in its bar, so the toolbar is
// held at the top of the page. Moving in, the buttons fade and rise a few
// pixels, 200ms, out in 150ms; reduced motion keeps the fade only. The
// filter goes up with them, first (the owner, 12-19: the search should
// float at the top too): typed into there, the groups that match show
// from the first and the filter stays up, or comes back down into its
// row when they are few, keeping the focus and what is typed. Every
// language, both engines, wide and narrow; no backend, the API is faked.
// LANGS, WIDTHS and BROWSER narrow a run; MAGPIE_ASSETS selects older
// assets to see it fail; ARTIFACT_DIR keeps screenshots of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[0].toUpperCase() }));
const models = [
  { id: "a/m", name: "m", providerName: "A", icon: "generic" },
  { id: "b/m", name: "m", providerName: "B", icon: "generic" },
];
// enough groups that the page runs far past the window
const groups = Array.from({ length: 30 }, (_, i) => ({ id: "g" + i, name: "Group " + i, members: ["a/m", "b/m"], ready: true, memberInfo: info(["a/m", "b/m"]) }));
const templates = [{ kind: "fast", group: { id: "fastest-first", name: "Fastest first", members: ["a/m", "b/m"], routing: "fast" } }];
const quotas = ["a", "b"].map((provider) => ({
  provider, name: provider.toUpperCase(), kind: "subscription", icon: "generic", plan: "Pro", user: "1@example.com", readAt: new Date().toISOString(),
  windows: [{ name: "Credits", amount: 400, limit: 500, unit: "credits", used: 20, resetsAt: new Date(Date.now() + 9 * 864e5).toISOString() }],
}));
const words = {
  en: { show: "Show plans" },
  zh: { show: "显示套餐" },
  "zh-TW": { show: "顯示套餐" },
  ja: { show: "プランを表示" },
  de: { show: "Tarife zeigen" },
};

function serve(lang, web) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// a wheel step over the view, landed before the next look
async function wheel(page, dy) {
  const was = await page.evaluate(() => document.getElementById("view-groups").scrollTop);
  const v = await page.locator("#view-groups").boundingBox();
  await page.mouse.move(v.x + v.width / 2, v.y + v.height / 2);
  await page.mouse.wheel(0, dy);
  return page.waitForFunction((was) => document.getElementById("view-groups").scrollTop !== was, was, { timeout: 1000 }).then(() => true, () => false);
}

// where the toolbar's buttons are, and what is under each one's middle
const where = (page) => page.evaluate(() => {
  const r = (e) => e.getBoundingClientRect().toJSON();
  const head = document.querySelector("#view-groups .rt-gsec > .row-head:first-child"), view = document.getElementById("view-groups");
  const sel = ".rt-gplans, .rt-gtplbtn, .rt-togallery, .rt-gimportbtn, .rt-gsmartbtn, .rt-gselect, .rt-gnew";
  const bs = [...document.querySelectorAll("#view-groups " + sel.split(", ").join(", #view-groups "))].filter((b) => b.getClientRects().length);
  const crumb = [...document.getElementById("crumb").children].filter((e) => e.getClientRects().length);
  return {
    head: r(head), view: r(view), top: r(document.querySelector(".top")), actions: r(document.querySelector(".actions")),
    crumbRight: Math.max(...crumb.map((e) => e.getBoundingClientRect().right)),
    buttons: bs.map((b) => {
      const x = b.getBoundingClientRect(), hit = document.elementFromPoint(x.left + x.width / 2, x.top + x.height / 2);
      return { cls: b.className, box: x.toJSON(), clear: !!hit && (hit === b || b.contains(hit)) };
    }),
    scroll: view.scrollTop, over: document.documentElement.scrollWidth - innerWidth,
  };
});

const boot = 15000;
// LANGS and WIDTHS narrow a run
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
const cases = [];
for (const lang of langs) for (const width of widths) cases.push({ lang, width, motion: "no-preference" });
if (langs.includes("en")) for (const width of widths) cases.push({ lang: "en", width, motion: "reduce" });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the routing groups' toolbar follows the reader down", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const { lang, width, motion } of cases) {
      await t.test(`${lang} ${width}px ${motion}`, async (st) => {
        const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: motion });
        const page = await context.newPage();
        st.after(() => context.close());
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        // each move of the toolbar's buttons (its first one's animation):
        // how long, and whether it moves
        await page.addInitScript(() => {
          window.dockMoves = [];
          const animate = Element.prototype.animate;
          Element.prototype.animate = function (frames, o) {
            if (this.parentElement?.classList.contains("rt-gacts") && this === this.parentElement.firstElementChild) window.dockMoves.push({ ms: typeof o === "number" ? o : o?.duration, moves: JSON.stringify(frames).includes("translate"), easing: o?.easing });
            return animate.call(this, frames, o);
          };
        });
        await page.route("**/*", serve(lang, width < 1024));
        await page.goto("http://magpie.test/?view=groups");
        const view = page.locator("#view-groups");
        await view.locator(".rt-group .rt-gquota").first().waitFor({ timeout: boot });
        await view.evaluate((el) => Promise.all(el.getAnimations({ subtree: true }).map((a) => a.finished.catch(() => {}))));
        const side = await page.evaluate(() => document.body.classList.contains("side-nav"));
        assert.equal(side, width >= 1024, "the layout");

        const shot = async (at) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${motion}-${at}.png`) });
        };
        await shot("top");
        // in sight: every button in the toolbar's row
        let w = await where(page);
        assert.equal(w.buttons.length, 7, "Hide plans, Templates, gallery, Import, Smart create, Select, New group: " + w.buttons.map((b) => b.cls));
        for (const b of w.buttons) assert(b.box.top >= w.head.top - 1 && b.box.bottom <= w.head.bottom + 1, "in the row: " + JSON.stringify([b, w.head]));
        assert.equal(await page.evaluate(() => window.dockMoves.length), 0, "nothing moves on arrival");

        assert.equal(await view.locator(".rt-gfilter").evaluate((q) => !!q.closest(".row-head") && !q.closest(".rt-gacts")), true, "the filter in its row");
        // down with the wheel till the row is out of sight
        const goDown = async () => { for (let i = 0; i < 60; i++) {
          const h = await page.evaluate(() => {
            const head = document.querySelector("#view-groups .rt-gsec > .row-head:first-child"), v = document.getElementById("view-groups");
            return v.scrollTop - head.offsetHeight - 120;
          });
          if (h > 0) break;
          if (!(await wheel(page, 100))) break;
        }
        await page.waitForTimeout(300); };
        await goDown();
        await shot("down");
        w = await where(page);
        assert(w.scroll > 0, "scrolled");
        assert.equal(w.buttons.length, 7, "every button still there, once");
        for (const b of w.buttons) assert(b.clear, "clear to press: " + JSON.stringify(b));
        assert(w.over <= 0, `no sideways scroll (${w.over}px)`);
        if (side) {
          for (const b of w.buttons) {
            assert(b.box.top >= w.top.top - 1 && b.box.bottom <= w.top.bottom + 1, "in the title bar: " + JSON.stringify([b, w.top]));
            assert(b.box.right <= w.actions.left + 0.5, "left of the bar's icons: " + JSON.stringify([b, w.actions]));
            assert(b.box.left >= w.crumbRight, "right of the page's name: " + JSON.stringify([b, w.crumbRight]));
          }
          const moves = await page.evaluate(() => window.dockMoves);
          assert.equal(moves.length, 1, "one entrance: " + JSON.stringify(moves));
          assert.equal(moves[0].ms, 200, JSON.stringify(moves));
          assert.equal(moves[0].easing, "cubic-bezier(.23, 1, .32, 1)");
          assert.equal(moves[0].moves, motion !== "reduce", "reduced motion keeps the fade only");
        } else {
          assert(Math.abs(w.head.top - w.view.top) <= 4, "the toolbar held at the page's top: " + JSON.stringify([w.head, w.view]));
          for (const b of w.buttons) assert(b.box.top >= w.head.top - 1 && b.box.bottom <= w.head.bottom + 1, "in the held row: " + JSON.stringify([b, w.head]));
          assert.equal(await page.locator("#view-groups .rt-gsec > .row-head:first-child").evaluate((h) => h.classList.contains("stuck")), true, "frosted over the groups");
        }

        // Hide plans from there: the plans fold, nothing scrolls
        const before = w.scroll;
        await view.locator(".rt-gplans").click();
        assert.equal((await view.locator(".rt-gplans").textContent()).trim(), words[lang].show);
        assert.equal(await view.locator(".rt-group .rt-gquota").first().isVisible(), false, "the plans folded");
        // the rows shrank (Chromium keeps the group being read in place,
        // WebKit the offset): no jump back to the top
        const stays = async (what) => {
          const s = await page.evaluate(() => document.getElementById("view-groups").scrollTop);
          assert(s > before / 2, `${what}: no scroll to the top (${before} then ${s})`);
        };
        await stays("Hide plans");
        w = await where(page);
        if (side) for (const b of w.buttons) assert(b.box.top >= w.top.top - 1 && b.box.bottom <= w.top.bottom + 1, "still in the title bar: " + JSON.stringify(b));

        // Select from there: the groups get their ticks, and Select's bar
        // (Remove, Done) is in sight, under the held toolbar when narrow
        await view.locator(".rt-gselect").click();
        const bar = view.locator(".rt-gsel");
        await bar.waitFor();
        await page.waitForTimeout(100);
        await stays("Select");
        const sb = await bar.boundingBox(), vb = await view.boundingBox();
        assert(sb.y >= vb.y - 1 && sb.y + sb.height <= vb.y + vb.height, "Select's bar in sight: " + JSON.stringify([sb, vb]));
        if (!side) {
          const hb = await page.locator("#view-groups .rt-gsec > .row-head:first-child").boundingBox();
          assert(sb.y >= hb.y + hb.height - 1, "under the held toolbar: " + JSON.stringify([sb, hb]));
        }
        const rm = bar.locator(".rt-gremove"), mid = await rm.boundingBox();
        const hit = await page.evaluate(({ x, y }) => !!document.elementFromPoint(x, y)?.closest(".rt-gsel"), { x: mid.x + mid.width / 2, y: mid.y + mid.height / 2 });
        assert(hit, "Remove clear to press");
        await view.locator(".rt-group").nth(12).click();
        assert.equal(await view.locator(".rt-group.on").count(), 1, "a group picked from down the page");
        await bar.locator("button:not(.rt-gremove)").last().click();
        await bar.waitFor({ state: "detached" });
        w = await where(page);
        assert.equal(w.buttons.length, 7, "the buttons back after Done");
        if (side) for (const b of w.buttons) assert(b.box.top >= w.top.top - 1 && b.box.bottom <= w.top.bottom + 1, "still in the title bar: " + JSON.stringify(b));

        // Smart create from there: its box opens at the list's top, which
        // the page goes up to, the words' field taking the keys
        await view.locator(".rt-gsmartbtn").click();
        await page.waitForFunction(() => document.getElementById("view-groups").scrollTop === 0, null, { timeout: 3000 });
        const smart = view.locator(".rt-gsmart");
        await smart.waitFor();
        const mb = await smart.boundingBox(), vb2 = await view.boundingBox();
        assert(mb.y >= vb2.y && mb.y < vb2.y + vb2.height / 2, "Smart create's box in sight: " + JSON.stringify([mb, vb2]));
        assert.equal(await page.evaluate(() => !!document.activeElement?.closest(".rt-gsmart")), true, "its field has the focus");
        await view.locator(".rt-gsmartbtn").click();
        await smart.waitFor({ state: "detached" }).catch(() => {});

        // the filter: up in the title bar with the buttons, at their left,
        // or held at the top of a narrow page
        await goDown();
        const q = view.locator(".rt-gfilter");
        const qAt = () => page.evaluate(() => {
          const q = document.querySelector("#view-groups .rt-gfilter"), x = q.getBoundingClientRect(), hit = document.elementFromPoint(x.left + x.width / 2, x.top + x.height / 2);
          const firstBtn = document.querySelector("#view-groups .rt-gplans");
          return { box: x.toJSON(), up: !!q.closest(".rt-gacts.afloat"), clear: hit === q, focus: document.activeElement === q, value: q.value, btnLeft: firstBtn?.getBoundingClientRect().left };
        });
        w = await where(page);
        let qa = await qAt();
        assert(qa.clear, "the filter clear to press: " + JSON.stringify(qa));
        if (side) {
          assert(qa.up, "the filter up with the buttons");
          assert(qa.box.top >= w.top.top - 1 && qa.box.bottom <= w.top.bottom + 1, "in the title bar: " + JSON.stringify([qa, w.top]));
          assert(qa.box.left >= w.crumbRight && qa.box.right <= qa.btnLeft, "between the page's name and the buttons: " + JSON.stringify([qa, w.crumbRight]));
          assert(qa.box.width >= 100, "wide enough to read: " + qa.box.width);
        } else {
          assert(qa.box.top >= w.head.top - 1 && qa.box.bottom <= w.head.bottom + 1, "in the held row: " + JSON.stringify([qa, w.head]));
        }
        await q.click();
        // many match: shown from the first, the filter still up there
        await page.keyboard.type("Group 1");
        const names = () => view.locator(".rt-group .nm b").allTextContents();
        await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group").length === 12).catch(async (e) => { throw new Error(e.message + " " + JSON.stringify(await names()) + " " + JSON.stringify(await qAt())); });
        await page.waitForTimeout(100);
        qa = await qAt();
        assert(qa.focus && qa.value === "Group 1", "the focus and the words kept: " + JSON.stringify(qa));
        if (side) assert(qa.up, "still up while the matches run past the window");
        // the first match right under the title bar, or the held toolbar
        const firstAt = async (name) => {
          const first = await view.locator(".rt-group").first().boundingBox();
          const under = side ? (await view.boundingBox()).y : await page.locator("#view-groups .rt-gsec > .row-head:first-child").boundingBox().then((b) => b.y + b.height);
          assert.equal((await view.locator(".rt-group").first().locator(".nm b").textContent()).trim(), name);
          assert(first.y >= under - 1 && first.y < under + 40, "the first match at the top: " + JSON.stringify([first, under]));
        };
        await firstAt("Group 1");
        await shot("filtered");
        // one matches: the same, typed on into it
        await page.keyboard.type("7");
        await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group").length === 1);
        await page.waitForTimeout(100);
        qa = await qAt();
        assert(qa.focus && qa.value === "Group 17", "the focus and the words kept: " + JSON.stringify(qa));
        // too few to scroll past: the page at its top, the filter in its
        // row again, the focus with it; else still up
        const still = await page.evaluate(() => { const v = document.getElementById("view-groups"); return v.scrollHeight > v.clientHeight + 1; });
        if (side) assert.equal(qa.up, still, "up while the page still scrolls: " + JSON.stringify([qa, still]));
        if (side && !qa.up) {
          const first = await view.locator(".rt-group").first().boundingBox(), hd = await page.locator("#view-groups .rt-gsec > .row-head:first-child").boundingBox();
          assert(first.y >= hd.y + hd.height - 1 && first.y < hd.y + hd.height + 40, "the match under its row: " + JSON.stringify([first, hd]));
          await page.waitForTimeout(300);
          assert.equal((await qAt()).up, false, "and stays down");
        } else await firstAt("Group 17");
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group").length === 30);
        assert.equal((await qAt()).focus, true, "the focus kept as the filter is emptied");

        // back up: in their row again
        for (let i = 0; i < 80 && (await page.evaluate(() => document.getElementById("view-groups").scrollTop)) > 0; i++) {
          if (!(await wheel(page, -300))) break;
        }
        await page.waitForTimeout(300);
        w = await where(page);
        for (const b of w.buttons) assert(b.box.top >= w.head.top - 1 && b.box.bottom <= w.head.bottom + 1, "back in the row: " + JSON.stringify([b, w.head]));
        // the filter back in its row, still taking the keys
        qa = await qAt();
        assert(!qa.up && qa.focus, "the filter back in its row, the focus kept: " + JSON.stringify(qa));
        w = await where(page);
        assert(qa.box.top >= w.head.top - 1 && qa.box.bottom <= w.head.bottom + 1, "in its row: " + JSON.stringify([qa, w.head]));
        await page.keyboard.type("Group 2");
        await page.waitForFunction(() => document.querySelector("#view-groups .rt-gfilter").value === "Group 2");
        if (side) {
          const moves = await page.evaluate(() => window.dockMoves);
          // in and out once for the buttons, once more for the filter
          assert.equal(moves.length, 4, "in, out, in, out: " + JSON.stringify(moves));
          assert(moves[1].ms < moves[0].ms, "out faster than in");
          assert.equal(moves[1].moves, motion !== "reduce");
        }
        assert.deepEqual(errors, []);
      });
    }
  });
}
