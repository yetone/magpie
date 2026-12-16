// Run with Node's test runner and Playwright on the module path; see README.md.
// The Providers page's "Add provider" (Image #28: 添加供应商要固定在底栏底部，
// 然后点击的时候要自动滚动到供应商列表。现在只有第二次点击的时候才会滚到
// 供应商列表; restored with the theme accent fill so it stands out without
// stacking two search boxes over each other when the add sheet opens): the
// button sits at the view's foot over a long list, styled in the theme accent,
// one click with the list scrolled to its end opens the sheet below the list
// and takes the view down to it (WebKit clamped the view as the sheet began
// at no height and the unroll took that for the reader), the button steps
// aside while the sheet's head is in sight and, scrolled back up, takes the
// view down to it again.
// And a dialog opened and closed over the page keeps every logo it drew (a
// logo made afresh loads again and blinks: 每次打开或者关闭弹窗的时候，
// Provider的logo都会重新刷新一遍). Closed, by its Close or Escape, the sheet
// leaves no blank under the list: the page held on to the Close clicked and
// kept the sheet's height as empty room (#433, which made the sheet a dialog
// over the list instead; the owner wants it unrolling under the list, a
// dialog over it being a second layer under the editor's). No backend, the
// API is faked here.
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

const sizes = [{ width: 1280, web: true }, { width: 900, web: false }, { width: 420, web: true }];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Add provider stays at the foot in the theme accent and takes the view to the sheet", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      for (const size of sizes) {
        await t.test(`${lang} ${size.width}`, async () => {
          // with no providers, only the Add sheet opens (no head search, no
          // floating add button above it)
          {
            const page = await (await browser.newContext({ viewport: { width: size.width, height: 800 } })).newPage();
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", server(lang, [], size.web));
            await page.goto("http://magpie.test/?view=providers");
            await page.locator("#addSheet .tile").first().waitFor();
            const empty = await page.evaluate(() => ({
              pvHeadHidden: document.querySelector("#pvHead").hidden,
              addHidden: document.querySelector("#addProvider").closest(".after-list")?.hidden ?? false,
              finds: [...document.querySelectorAll("#view-providers input[type=search], #view-providers .find")].filter((e) => e.getClientRects().length).length,
            }));
            assert.deepEqual(empty, { pvHeadHidden: true, addHidden: true, finds: 1 }, "first use has only the add sheet's search");
            assert.deepEqual(errors, []);
            await page.context().close();
          }

          const page = await (await browser.newContext({ viewport: { width: size.width, height: 800 } })).newPage();
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, make(22), size.web));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator("#providers .row").first().waitFor();
          await page.waitForTimeout(400);
          const at = () => page.evaluate(() => {
            const v = document.querySelector("#view-providers"), vr = v.getBoundingClientRect();
            const bar = v.querySelector(".after-list"), b = document.querySelector("#addProvider"), sheet = document.querySelector("#addSheet");
            const pvQ = document.querySelector("#pvQ").getBoundingClientRect(), find = sheet.querySelector(".find")?.getBoundingClientRect();
            const probe = document.createElement("span");
            probe.style.cssText = "position:absolute;visibility:hidden;background:var(--accent);color:var(--accent-fg)";
            document.body.append(probe);
            const ps = getComputedStyle(probe), bs = getComputedStyle(b);
            const accent = { bg: ps.backgroundColor, fg: ps.color }, btn = { bg: bs.backgroundColor, fg: bs.color };
            probe.remove();
            return {
              inFoot: !!bar && bar.contains(b), inHead: !!document.querySelector("#pvHead")?.contains(b),
              afterList: !!(document.querySelector("#providers").compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING),
              sheetAfterList: !!(document.querySelector("#providers").compareDocumentPosition(sheet) & Node.DOCUMENT_POSITION_FOLLOWING),
              accent, btn,
              top: v.scrollTop, end: v.scrollHeight - v.clientHeight,
              bar: vr.bottom - bar.getBoundingClientRect().bottom, away: getComputedStyle(bar).visibility === "hidden",
              sheet: sheet.hidden ? null : sheet.getBoundingClientRect().top - vr.top,
              pvQInView: pvQ.height > 0 && pvQ.bottom > vr.top && pvQ.top < vr.bottom,
              findInView: !!find && find.height > 0 && find.bottom > vr.top && find.top < vr.bottom,
            };
          });

          // the sheet's head 12px under the view's top, or as near as the view goes
          const reached = () => {
            const v = document.querySelector("#view-providers"), sh = document.querySelector("#addSheet");
            const y = sh.getBoundingClientRect().top - v.getBoundingClientRect().top;
            return !sh.hidden && sh.offsetHeight > 300 && (Math.abs(y - 12) <= 2 || (v.scrollTop >= v.scrollHeight - v.clientHeight - 1 && y >= 0 && y + sh.offsetHeight <= v.clientHeight + 12));
          };

          // at the top of a long list the button is at the view's foot, filled
          // in the theme accent, never in the head
          let s = await at();
          assert(s.inFoot && !s.inHead && s.afterList && s.sheetAfterList, "Add provider and sheet live at the foot of the list: " + JSON.stringify(s));
          assert.deepEqual(s.btn, s.accent, "Add provider uses the theme accent color");
          assert(s.end > 200, "the list is longer than the view");
          const barTol = size.web && size.width <= 760 ? 5 : 1;
          assert(Math.abs(s.bar) <= barTol, "the bar sits on the view's foot: " + s.bar);
          assert(!s.away);
          assert(await page.locator("#addProvider").isVisible());
          // and at the end, where it is, not a pixel off
          await page.mouse.move(size.width / 2, 400);
          for (let i = 0; i < 12; i++) await page.mouse.wheel(0, 400);
          await page.waitForTimeout(500);
          s = await at();
          assert(s.top >= s.end - 1, "scrolled to the end");
          assert(Math.abs(s.bar) <= barTol, "the bar at the end: " + s.bar);
          const full = await page.evaluate(() => document.querySelector("#view-providers").scrollHeight);
          // closed, the list ends at the view's foot as it did: no room kept
          const closed = async (how) => {
            await page.locator("#addSheet").waitFor({ state: "hidden" });
            await page.waitForTimeout(500);
            const c = await page.evaluate(() => {
              const v = document.querySelector("#view-providers");
              return { room: !!v.querySelector(".view-room"), height: v.scrollHeight, top: v.scrollTop, end: v.scrollHeight - v.clientHeight };
            });
            assert.deepEqual(c, { room: false, height: full, top: c.end, end: c.end }, how + " left a blank under the list");
          };

          // one click: the sheet opens below the list and the view goes down to it,
          // with only the sheet's search in view (never two search boxes stacked)
          await page.locator("#addProvider").click();
          await page.waitForFunction(reached, null, { timeout: 3000 });
          await page.waitForTimeout(300);
          s = await at();
          assert(s.away, "the button steps aside while the sheet's head is in sight");
          assert(s.findInView && !s.pvQInView, "only the add sheet search is in view: " + JSON.stringify({ pvQInView: s.pvQInView, findInView: s.findInView }));

          // scrolled back up, the button is there again and takes the view to the sheet
          for (let i = 0; i < 12; i++) await page.mouse.wheel(0, -400);
          await page.waitForTimeout(500);
          s = await at();
          assert(s.top < 5 && s.sheet > 700 && !s.away, JSON.stringify(s));
          await page.locator("#addProvider").click();
          await page.waitForFunction(reached, null, { timeout: 3000 });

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

          // its Close, twice over, and Escape each close it with no blank left
          await page.locator("#addSheet .row-head button").last().click();
          await closed("Close");
          assert(await page.locator("#addProvider").evaluate((e) => e === document.activeElement), "the focus goes back to Add provider");
          await page.locator("#addProvider").click();
          await page.waitForFunction(reached, null, { timeout: 3000 });
          await page.locator("#addSheet .row-head button").last().click();
          await closed("a second Close");
          await page.locator("#addProvider").click();
          await page.waitForFunction(reached, null, { timeout: 3000 });
          await page.locator("#addSheet .find").focus();
          await page.keyboard.press("Escape");
          await closed("Escape");
          // it never was a dialog over the list
          assert.equal(await page.locator("#addBackdrop").count(), 0);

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
