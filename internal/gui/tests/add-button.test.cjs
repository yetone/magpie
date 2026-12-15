// Run with Node's test runner and Playwright on the module path; see README.md.
// The Providers page's "Add provider" is a filled button at the right end of
// the page's head, as Routing's New group is (chen on Discord, the web UI:
// at the list's foot it read as a section heading and wasn't found, and it
// moved with the list's length). It is in the same place with many
// providers, a few and none. Scrolled away beside the sidebar it shows in
// the title bar with the rest of the head's tools, the search, Select and
// Hide accounts (chen again: the row went away under the list); in a
// narrow window the head stays at the top. The sheet
// unrolls under the head, and a click with the head scrolled away takes
// the view back up to it, never down somewhere else. With the sheet open,
// a click puts the focus in its search.
// And a dialog opened and closed over the page keeps every logo it drew (a
// logo made afresh loads again and blinks: 每次打开或者关闭弹窗的时候，
// Provider的logo都会重新刷新一遍). Closed, by its Close or Escape, the sheet
// leaves no blank: the page once kept the sheet's height as empty room
// (#433). It never is a dialog over the list. No backend, the API is faked
// here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const presets = ["anthropic", "openai", "deepseek", "moonshot", "xai", "openrouter", "siliconflow", "groq"]
  .map((id, i) => ({ id, name: id, icon: "openai", kind: i < 5 ? "vendor" : "relay", chat: `https://api.${id}.example.com/v1`, added: false }));
const make = (n) => Array.from({ length: n }, (_, i) => ({
  id: "p" + i, name: "Provider " + i, icon: ["openai", "deepseek", "claude"][i % 3], preset: "", host: "api.example.com",
  models: [], agents: [], key: { set: true, masked: "sk-…ab12" },
}));

function server(lang, providers, web) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers, presets, excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the widths: beside the sidebar, a window without it, a phone's web page
const sizes = [{ width: 1280, web: true, side: true }, { width: 900, web: false, side: false }, { width: 420, web: true, side: false }];

async function open(browser, lang, n, size) {
  const page = await (await browser.newContext({ viewport: { width: size.width, height: 800 } })).newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, make(n), size.web));
  await page.goto("http://magpie.test/?view=providers");
  if (n) await page.locator("#providers .row").first().waitFor();
  else await page.locator("#addSheet .tile").first().waitFor();
  await page.waitForTimeout(400);
  return { page, errors };
}

// where the button is, against the view, and what is around it
const where = (page) => page.evaluate(() => {
  const v = document.querySelector("#view-providers"), vr = v.getBoundingClientRect(), b = document.querySelector("#addProvider");
  const r = b.getBoundingClientRect(), head = document.querySelector("#pvHead").getBoundingClientRect(), sheet = document.querySelector("#addSheet");
  const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
  // the rest of the head's tools, each in sight and on top where it is
  const tools = ["#pvQ", "#pvSelect", "#pvMask"].map((s) => document.querySelector(s)).filter((e) => e.getClientRects().length)
    .map((e) => { const q = e.getBoundingClientRect(), h = document.elementFromPoint(q.left + q.width / 2, q.top + q.height / 2); return { id: e.id, top: Math.round(q.top), seen: !!h && e.contains(h) }; });
  return {
    tools,
    top: v.scrollTop, end: v.scrollHeight - v.clientHeight,
    x: Math.round(r.right - vr.left), y: Math.round(r.top - vr.top), viewTop: vr.top, btnTop: r.top, btnBottom: r.bottom,
    right: vr.right - (v.offsetWidth - v.clientWidth) - parseFloat(getComputedStyle(v).paddingRight) - r.right,
    hit: !!hit && b.contains(hit), filled: getComputedStyle(b).backgroundColor !== "rgba(0, 0, 0, 0)",
    afloat: document.querySelector("#pvActs").classList.contains("afloat"),
    headBottom: head.bottom, sheet: sheet.hidden ? null : sheet.getBoundingClientRect().top,
    sheetH: sheet.hidden ? 0 : sheet.offsetHeight,
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Add provider is at the head's right end, in one place, and its sheet opens under it", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      for (const size of sizes) {
        await t.test(`${lang} ${size.width}`, async () => {
          // many, a few and none: the same place, at the head's right end, a
          // filled button that is not covered
          const at = {};
          for (const n of [22, 3, 0]) {
            const { page, errors } = await open(browser, lang, n, size);
            const s = await where(page);
            assert(s.hit && s.filled, `${n}: the button is a filled button in sight: ${JSON.stringify(s)}`);
            assert(Math.abs(s.right) <= 2, `${n}: at the head's right end (${s.right}px off)`);
            assert(s.y >= 0 && s.y < 80, `${n}: in the page's head (${s.y}px down)`);
            at[n] = [s.x, s.y];
            if (!n) {
              // none: the sheet is open under it; a click puts the focus in its search
              assert(s.sheet !== null && s.sheet >= s.headBottom - 1, "the first sheet under the head");
              await page.locator("#addProvider").click();
              await page.waitForFunction(() => document.activeElement?.matches("#addSheet .find"));
              assert.equal((await where(page)).top, 0, "nothing moved");
            }
            assert.deepEqual(errors, []);
            await page.context().close();
          }
          assert.deepEqual(at[3], at[22], "the same place with 3 providers as with 22");
          assert.deepEqual(at[0], at[22], "the same place with none as with 22");

          const { page, errors } = await open(browser, lang, 22, size);
          const full = await page.evaluate(() => document.querySelector("#view-providers").scrollHeight);
          // the view at its top, the sheet whole and still, just under the head
          const underHead = () => {
            const v = document.querySelector("#view-providers"), sh = document.querySelector("#addSheet"), head = document.querySelector("#pvHead");
            const y = sh.getBoundingClientRect().top - head.getBoundingClientRect().bottom;
            return !sh.hidden && sh.offsetHeight > 200 && v.scrollTop === 0 && y >= 0 && y < 40 && !sh.getAnimations().length;
          };
          const closed = async (how) => {
            await page.locator("#addSheet").waitFor({ state: "hidden" });
            await page.waitForTimeout(400);
            const c = await page.evaluate(() => {
              const v = document.querySelector("#view-providers");
              return { room: !!v.querySelector(".view-room"), height: v.scrollHeight, top: v.scrollTop };
            });
            assert.deepEqual(c, { room: false, height: full, top: 0 }, how + " left a blank or moved the page");
            assert(await page.locator("#addProvider").evaluate((e) => e === document.activeElement), how + ": the focus goes back to Add provider");
          };

          // scrolled to the list's end, the button is still in sight and
          // where it can be clicked: in the title bar beside the sidebar,
          // at the top of a narrow window
          await page.mouse.move(size.width / 2, 500);
          for (let i = 0; i < 12; i++) await page.mouse.wheel(0, 400);
          await page.waitForTimeout(600);
          let s = await where(page);
          assert(s.top >= s.end - 1 && s.end > 300, "scrolled to the end");
          assert(s.hit, "in sight and on top at the end: " + JSON.stringify(s));
          if (size.side) assert(s.afloat && s.btnBottom <= s.viewTop + 1, "in the title bar: " + JSON.stringify(s));
          else assert(!s.afloat && s.btnTop >= s.viewTop - 1 && s.btnTop < s.viewTop + 60, "at the top of the view: " + JSON.stringify(s));
          // and the rest of the row with it: the search, Select and Hide accounts
          assert.deepEqual(s.tools.map((x) => x.id), ["pvQ", "pvSelect", "pvMask"]);
          for (const x of s.tools) {
            assert(x.seen, x.id + " in sight and on top: " + JSON.stringify(s.tools));
            if (size.side) assert(x.top < s.viewTop, x.id + " in the title bar: " + JSON.stringify(s.tools));
            else assert(x.top >= s.viewTop - 1 && x.top < s.viewTop + 100, x.id + " at the top of the view: " + JSON.stringify(s.tools));
          }
          // typed into there, the search still finds, and keeps the focus
          await page.locator("#pvQ").fill("13");
          await page.waitForFunction(() => document.querySelectorAll("#providers .row:not([hidden])").length === 1 && document.activeElement?.id === "pvQ");
          await page.locator("#pvQ").fill("");
          await page.waitForFunction(() => document.querySelectorAll("#providers .row:not([hidden])").length === 22);

          // one click: the view goes up to the head and the sheet unrolls under it
          await page.locator("#addProvider").click();
          await page.waitForFunction(underHead, null, { timeout: 3000 });
          s = await where(page);
          assert(!s.afloat && s.hit, "back in the head: " + JSON.stringify(s));

          // a dialog opened and closed keeps every logo on the page
          await page.evaluate(() => document.querySelectorAll("#providers .ic, #addSheet .ic").forEach((e) => { e.dataset.was = "1"; }));
          const count = await page.locator("#providers .ic, #addSheet .ic").count();
          await page.locator('#addSheet .tile[data-pick="deepseek"]').click();
          await page.locator("#modal .editor").waitFor();
          const fresh = () => page.evaluate(() => [...document.querySelectorAll("#providers .ic:not([data-was]), #addSheet .ic:not([data-was])")].map((e) => (e.closest("[data-id], [data-pick]")?.outerHTML || e.parentElement.outerHTML).slice(0, 120)));
          assert.deepEqual(await fresh(), [], "no logo made afresh as it opened");
          await page.keyboard.press("Escape");
          await page.locator("#modal").waitFor({ state: "hidden" });
          assert.equal(await page.locator("#providers .ic[data-was], #addSheet .ic[data-was]").count(), count, "every logo kept as it closed");
          assert.equal(await page.locator("#providers .ic:not([data-was]), #addSheet .ic:not([data-was])").count(), 0);

          // the sheet open and scrolled past, the button takes the view back
          // to it and puts the focus in its search
          for (let i = 0; i < 12; i++) await page.mouse.wheel(0, 400);
          await page.waitForTimeout(600);
          if (await page.locator("#addProvider").evaluate((b) => { const r = b.getBoundingClientRect(), h = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); return !!h && b.contains(h); })) {
            await page.locator("#addProvider").click();
            await page.waitForFunction(() => document.activeElement?.matches("#addSheet .find") && document.querySelector("#view-providers").scrollTop === 0, null, { timeout: 3000 });
          } else {
            // scrolled past, the head is out of sight with the sheet's own
            // tools in its place (addfloat.js): back up by hand
            for (let i = 0; i < 20; i++) await page.mouse.wheel(0, -400);
            await page.waitForTimeout(500);
          }

          // its Close, twice over, and Escape each close it with no blank left
          await page.locator("#addSheet .row-head button").last().click();
          await closed("Close");
          await page.locator("#addProvider").click();
          await page.waitForFunction(underHead, null, { timeout: 3000 });
          await page.locator("#addSheet .row-head button").last().click();
          await closed("a second Close");
          await page.locator("#addProvider").click();
          await page.waitForFunction(underHead, null, { timeout: 3000 });
          await page.locator("#addSheet .find").focus();
          await page.keyboard.press("Escape");
          await closed("Escape");
          assert.equal(await page.locator("#addBackdrop").count(), 0, "never a dialog over the list");

          // a new partner's dot shows on the filled button, in its words' colour
          const dot = await page.locator("#addProvider").evaluate((b) => {
            b.classList.add("has-new");
            const a = getComputedStyle(b, "::after"), s = getComputedStyle(b);
            const out = { content: a.content, dot: a.backgroundColor, ground: s.backgroundColor, words: s.color };
            b.classList.remove("has-new");
            return out;
          });
          assert(dot.content !== "none" && dot.dot !== dot.ground && dot.dot === dot.words, "the dot is seen on the button: " + JSON.stringify(dot));
          assert.deepEqual(errors, []);
          await page.context().close();
        });
      }
    }
  });
}
