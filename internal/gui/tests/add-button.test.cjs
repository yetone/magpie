// Run with Node's test runner and Playwright on the module path; see README.md.
// Plan A on the Providers page: "Add provider" sits at the top-right of #pvHead
// in the theme accent color, and clicking it swaps the view in place (.pv-adding)
// to the Add catalog (#addSheet) with a "Back to added" button (#pvBack) at the
// leading edge — never showing two search boxes on screen at once. Leaving via
// #pvBack, Escape, or the Providers nav tab restores the list's scroll position
// and returns focus to #addProvider with no blank room left under the list.
// Also verifies: first-use (0 providers) opens Add mode directly with no #pvBack;
// a 0-match #pvQ search carries into #addSheet .find; removing the last provider
// enters first-use Add mode cleanly; opening/closing an editor keeps every logo
// intact; and a new partner's dot shows in the accent button's text color.
// No backend, the API is faked here.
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

function server(lang, listRef, web) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: listRef.list, presets, excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/provider/delete") {
      const { id } = route.request().postDataJSON();
      listRef.list = listRef.list.filter((p) => p.id !== id);
      return json({ providers: listRef.list, presets, excluded: [], gateway: { running: true, window: true } });
    }
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const sizes = [{ width: 1280, web: true }, { width: 900, web: false }, { width: 420, web: true }];

const visibleSearches = (page) => page.evaluate(() =>
  [...document.querySelectorAll("#view-providers input[type=search], #view-providers .find")]
    .filter((e) => e.getClientRects().length).length
);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Add provider at top-right swaps in place with one search box and Back to added", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      for (const size of sizes) {
        await t.test(`${lang} ${size.width}`, async () => {
          // 1. First use (0 providers): Add sheet opens directly with 1 search box and no Back button
          {
            const page = await (await browser.newContext({ viewport: { width: size.width, height: 800 } })).newPage();
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", server(lang, { list: [] }, size.web));
            await page.goto("http://magpie.test/?view=providers");
            await page.locator("#addSheet .tile").first().waitFor();
            const empty = await page.evaluate(() => ({
              pvHeadHidden: document.querySelector("#pvHead").hidden,
              adding: document.querySelector("#view-providers").classList.contains("pv-adding"),
              hasBack: !!document.querySelector("#pvBack"),
              finds: [...document.querySelectorAll("#view-providers input[type=search], #view-providers .find")].filter((e) => e.getClientRects().length).length,
            }));
            assert.deepEqual(empty, { pvHeadHidden: true, adding: true, hasBack: false, finds: 1 }, "first use has only the add sheet's search and no back button");
            assert.deepEqual(errors, []);
            await page.context().close();
          }

          // 2. With 22 providers: top-right accent Add provider, in-place swap, single search, Back restores scroll
          const listRef = { list: make(22) };
          const page = await (await browser.newContext({ viewport: { width: size.width, height: 800 } })).newPage();
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, listRef, size.web));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator("#providers .row").first().waitFor();
          await page.waitForTimeout(300);

          const inspect = () => page.evaluate(() => {
            const v = document.querySelector("#view-providers"), vr = v.getBoundingClientRect();
            const head = document.querySelector("#pvHead"), b = document.querySelector("#addProvider"), sheet = document.querySelector("#addSheet");
            const probe = document.createElement("span");
            probe.style.cssText = "position:absolute;visibility:hidden;background:var(--accent);color:var(--accent-fg)";
            document.body.append(probe);
            const ps = getComputedStyle(probe), bs = getComputedStyle(b);
            const accent = { bg: ps.backgroundColor, fg: ps.color }, btn = { bg: bs.backgroundColor, fg: bs.color };
            probe.remove();
            const br = b.getBoundingClientRect(), hr = head.getBoundingClientRect();
            const pvQ = document.querySelector("#pvQ").getBoundingClientRect();
            const find = sheet.querySelector(".find")?.getBoundingClientRect();
            const back = document.querySelector("#pvBack");
            return {
              inHead: head.contains(b),
              inFoot: !!v.querySelector(".after-list")?.contains(b),
              footHidden: v.querySelector(".after-list")?.hidden ?? true,
              rightAligned: Math.abs(hr.right - br.right) <= 2,
              accent, btn,
              adding: v.classList.contains("pv-adding"),
              listVisible: document.querySelector("#providers").getClientRects().length > 0,
              sheetHidden: sheet.hidden,
              sheetTop: sheet.hidden ? null : Math.round(sheet.getBoundingClientRect().top - vr.top),
              top: v.scrollTop,
              end: v.scrollHeight - v.clientHeight,
              pvQInView: pvQ.height > 0 && pvQ.bottom > vr.top && pvQ.top < vr.bottom,
              findInView: !!find && find.height > 0 && find.bottom > vr.top && find.top < vr.bottom,
              backText: back ? back.textContent.trim() : "",
              backCount: back?.querySelector(".pv-back-cnt")?.textContent || "",
              overflowX: v.scrollWidth > v.clientWidth + 1,
            };
          });

          let s = await inspect();
          assert(s.inHead && !s.inFoot && s.footHidden, "Add provider sits in #pvHead, not sticky foot: " + JSON.stringify(s));
          assert(s.rightAligned, "Add provider is at the right edge of #pvHead: " + JSON.stringify(s));
          assert.deepEqual(s.btn, s.accent, "Add provider uses the theme accent color");
          assert.equal(s.overflowX, false, "no horizontal overflow in list mode");
          assert.equal(await visibleSearches(page), 1, "exactly 1 search box in list mode");
          assert(s.pvQInView && !s.findInView, "only #pvQ is in view in list mode");
          const full = await page.evaluate(() => document.querySelector("#view-providers").scrollHeight);

          // Scroll down the list, then open Add mode via #addProvider (scrolled back into view or invoked)
          await page.mouse.move(size.width / 2, 400);
          for (let i = 0; i < 4; i++) await page.mouse.wheel(0, 120);
          await page.waitForTimeout(250);
          const savedScroll = await page.evaluate(() => document.querySelector("#view-providers").scrollTop);
          assert(savedScroll > 40, "list scrolled down before entering Add mode: " + savedScroll);
          // Invoke openAddSheet from scrolled position (e.g. Agents link or keyboard) and verify scroll restoration
          await page.evaluate(() => document.querySelector("#addProvider").click());
          await page.locator("#addSheet .tile").first().waitFor();
          await page.locator("#addSheet").evaluate((el) => Promise.all(el.getAnimations().map((a) => a.finished.catch(() => {}))));

          s = await inspect();
          assert(s.adding && !s.listVisible && !s.sheetHidden, "Add mode swapped the list out in place: " + JSON.stringify(s));
          assert.equal(s.top, 0, "Add catalog opens at top of view");
          assert(s.sheetTop !== null && s.sheetTop <= 8, "Add sheet starts right at top of view: " + s.sheetTop);
          assert.equal(await visibleSearches(page), 1, "NEVER two search boxes in Add mode");
          assert(s.findInView && !s.pvQInView, "only Add sheet search is in view");
          assert.equal(s.backCount, "22", "Back to added shows provider count");
          assert.equal(s.overflowX, false, "no horizontal overflow in Add mode");

          // Dialog opened and closed over Add sheet keeps every logo intact
          await page.evaluate(() => document.querySelectorAll("#addSheet .ic").forEach((e) => { e.dataset.was = "1"; }));
          const count = await page.locator("#addSheet .ic").count();
          await page.locator('#addSheet .tile[data-pick="deepseek"]').click();
          await page.locator("#modal .editor").waitFor();
          assert.equal(await page.locator("#addSheet .ic:not([data-was])").count(), 0, "no logo made afresh on open");
          await page.keyboard.press("Escape");
          await page.locator("#modal").waitFor({ state: "hidden" });
          assert.equal(await page.locator("#addSheet .ic[data-was]").count(), count, "every logo kept on close");

          // Clicking #pvBack returns to the list, restores saved scroll, leaves no blank room, focuses #addProvider
          await page.locator("#pvBack").click();
          await page.locator("#addSheet").waitFor({ state: "hidden" });
          const afterBack = await page.evaluate(() => {
            const v = document.querySelector("#view-providers");
            return {
              adding: v.classList.contains("pv-adding"),
              room: !!v.querySelector(".view-room"),
              height: v.scrollHeight,
              top: v.scrollTop,
              focusedAdd: document.activeElement?.id === "addProvider",
            };
          });
          assert.equal(afterBack.adding, false);
          assert.equal(afterBack.room, false, "no blank room left under the list");
          assert.equal(afterBack.height, full, "list height restored");
          assert(Math.abs(afterBack.top - savedScroll) <= 2, `saved scroll restored: got ${afterBack.top}, want ${savedScroll}`);
          assert.equal(afterBack.focusedAdd, true, "focus returns to #addProvider");
          assert.equal(await visibleSearches(page), 1, "still 1 search box back in list mode");

          // Scroll back to top and click #addProvider with a real pointer click, then close via Escape
          for (let i = 0; i < 6; i++) await page.mouse.wheel(0, -150);
          await page.waitForTimeout(250);
          await page.locator("#addProvider").click();
          await page.locator("#addSheet .tile").first().waitFor();
          assert.equal(await visibleSearches(page), 1, "1 search box on pointer click");
          await page.locator("#addSheet .find").focus();
          await page.keyboard.press("Escape");
          await page.locator("#addSheet").waitFor({ state: "hidden" });
          assert.equal(await page.locator("#addBackdrop").count(), 0);

          // 0-match list search carries into Add catalog search when clicking Add provider
          await page.locator("#pvQ").fill("deepseek");
          await page.locator("#pvNone").waitFor({ state: "visible" });
          await page.locator("#addProvider").click();
          await page.locator("#addSheet .tile").first().waitFor();
          assert.equal(await page.locator("#addSheet .find").inputValue(), "deepseek", "0-match query carried into Add catalog");
          assert.equal(await visibleSearches(page), 1, "still 1 search box with carried query");
          await page.locator("#pvBack").click();
          await page.locator("#addSheet").waitFor({ state: "hidden" });
          await page.locator("#pvQ").fill("");

          // A new partner's dot shows on the filled accent button in its text color
          const dot = await page.locator("#addProvider").evaluate((b) => {
            b.classList.add("has-new");
            const a = getComputedStyle(b, "::after"), st = getComputedStyle(b);
            const out = { content: a.content, dot: a.backgroundColor, ground: st.backgroundColor, words: st.color };
            b.classList.remove("has-new");
            return out;
          });
          assert(dot.content !== "none" && dot.dot !== dot.ground && dot.dot === dot.words, "partner dot visible on accent button: " + JSON.stringify(dot));

          // Removing the last remaining provider transitions cleanly to first-use Add mode (no blank screen)
          listRef.list = make(1);
          await page.evaluate(() => loadProviders());
          await page.locator('#providers .row[data-id="p0"]').waitFor();
          await page.locator('#providers .row[data-id="p0"]').click();
          await page.locator("#modal .editor .bar button.danger").click();
          await page.locator("dialog.action-confirm button.danger-fill").click();
          await page.locator("#addSheet .tile").first().waitFor();
          assert.equal(await page.locator("#pvBack").count(), 0, "no Back button once 0 providers remain");
          assert.equal(await visibleSearches(page), 1, "1 search box after removing last provider");

          assert.deepEqual(errors, []);
          await page.context().close();
        });
      }
    }
  });
}
