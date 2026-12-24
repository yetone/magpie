// magpie's own plugins that sign in to a subscription magpie warns about
// (ZCode, WorkBuddy, Qoder, …) carry the "Ban risk" mark on Discover, on
// its week's picks and on their page before they are installed, with the
// note their sign-in says; one whose subscription has no note has no mark.
// On a card, a rank, today's pick and the plugin's page alike, the mark says
// its note to a pointer, a finger and the keyboard, and does nothing else.
//
//   NODE_PATH=<dir with playwright> node --test internal/gui/tests/own-plugin-risk.test.cjs
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const own = (id) => `@magpie-community/opencode-${id}-auth`;
// what each says, by a word of its note no other has
const MARKED = {
  "agy-tui": ["Antigravity", "Google"], "agy-cli": ["Antigravity (local agy CLI)", "Google"], commandcode: ["Command Code", "Command Code"], factory: ["Factory", "Droid"], mimo: ["Xiaomi MiMo", "MiMo"],
  qoder: ["Qoder", "Qoder"], workbuddy: ["WorkBuddy", "WorkBuddy AI"], zcode: ["ZCode", "3012"], zed: ["Zed", "Zed"],
};
const PLAIN = { grok: "Grok", kiro: "Kiro", cursor: "Cursor", devin: "Devin" };
const NAMES = { ...Object.fromEntries(Object.entries(MARKED).map(([id, [name]]) => [id, name])), ...PLAIN };
const LISTINGS = Object.entries(NAMES).map(([id, name]) => ({ package: own(id), name, providers: [id], community: true, summary: { en: name + "." } }));
const COUNTS = Object.fromEntries(LISTINGS.map((l, i) => [l.package, { users: 100 - i }]));

// counts: who uses what; sent gets what the page asks to change of plugins
function serve(lang, counts = COUNTS, sent = []) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname.startsWith("/api/plugin") && route.request().method() !== "GET") sent.push(url.pathname);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: [], picker: false, movable: [] });
    if (url.pathname === "/api/plugins/listings") return json({ listings: LISTINGS });
    if (url.pathname === "/api/plugins/npm") return json({ npm: Object.fromEntries(LISTINGS.map((l) => [l.package, { version: "0.2.0", weekly: 40 }])) });
    if (url.pathname === "/api/plugins/counts") return json({ plugins: counts, liked: [] });
    if (url.pathname === "/api/plugins/github") return json({ repos: [], topic: "magpie-plugin" });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname === "/api/plugins/updates") return json({ waiting: [], updated: [] });
    if (url.pathname === "/api/plugins/page") return json({ readme: "# About it", updated: "2026-12-10T00:00:00Z" });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function shot(page, name) {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
}

const still = (page) => page.waitForFunction(() => !document.getAnimations().some((x) => x.playState === "running" && isFinite(x.effect?.getComputedTiming().endTime)));

// brought to the middle of the window by the reader's wheel: magpie puts a
// script's own scroll of a page back
async function seen(page, loc) {
  const off = () => loc.evaluate((e) => { const r = e.getBoundingClientRect(); return Math.round(r.top + r.height / 2 - innerHeight / 2); });
  await page.mouse.move(6, 430);
  for (let i = 0, was = NaN; i < 40; i++) {
    const y = await off();
    if (Math.abs(y) < 60 || y === was && i > 8) break;
    was = y;
    await page.mouse.wheel(0, Math.max(-300, Math.min(300, y)));
    await page.waitForTimeout(40);
  }
  for (let was = await off(), i = 0; i < 40; i++) { await page.waitForTimeout(50); const y = await off(); if (y === was) break; was = y; }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: magpie's own plugins say a ban risk before they are added`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, word] of [["en", "Ban risk"], ["zh", "有封号风险"]]) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const errors = [], tag = `own-plugin-risk-${engine}-${lang}-${width}`;
        const page = await browser.newPage({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.addInitScript(() => { try { localStorage.setItem("magpie.pluginTab", "discover"); } catch {} });
        await page.goto("http://magpie.test/?view=plugins");
        const cardOf = (id) => page.locator(`#view-plugins .pm-sec:not(.pm-recs) .pm-card[data-pkg="${own(id)}"]`);
        // the week's picks, and the first few of the section
        await cardOf("agy-tui").locator(".badge.risk").waitFor();
        await page.locator(`#view-plugins .pm-recs .pm-rrow[data-pkg="${own("agy-tui")}"] .badge.risk`).first().waitFor();
        await shot(page, tag);
        // the rest are behind its "See all"
        await page.locator('#view-plugins .pm-sec[data-kind]:has(.pm-card[data-pkg="' + own("agy-tui") + '"]) .pm-more').click();
        for (const id of Object.keys(NAMES)) await cardOf(id).waitFor();
        await cardOf("zcode").locator(".badge.risk").waitFor();
        await shot(page, tag + "-all");
        for (const [id, [, says]] of Object.entries(MARKED)) {
          const mark = cardOf(id).locator(".badge.risk");
          assert.equal(await mark.count(), 1, `${id} has no mark`);
          assert.equal(await mark.textContent(), word);
          assert.ok(await mark.evaluate((e) => {
            const r = e.getBoundingClientRect(), b = e.closest(".pm-card").getBoundingClientRect();
            return r.width > 20 && r.height < 26 && e.scrollWidth <= e.clientWidth + 1 && r.left >= b.left && r.right <= b.right + 0.5 && r.bottom <= b.bottom + 0.5;
          }), `${id}'s mark is cut`);
          // the note its sign-in says, in the reader's language
          // pressed where it is: teleagent-risk.test.cjs has the reader's own press
          await mark.evaluate((e) => e.click());
          const pop = page.locator(".pop.risk-note");
          await pop.waitFor();
          const text = await pop.textContent();
          const note = await page.evaluate((id) => riskNoteOf(id), { commandcode: "commandcode-plan", mimo: "mimo-app" }[id] || id);
          assert.ok(text.endsWith(note), `${id} says ${text}, its sign-in ${note}`);
          assert.ok(note.includes(says), `${id}: ${note}`);
          if (lang === "zh") assert.match(note, /[一-鿿]/, "not translated");
          await mark.evaluate((e) => e.click());
          await pop.waitFor({ state: "detached" });
        }
        for (const id of Object.keys(PLAIN)) assert.equal(await cardOf(id).locator(".badge.risk").count(), 0, `${id} is marked`);
        // its page, before Install
        await cardOf("zcode").evaluate((e) => e.click());
        await page.locator("#modal .pm-detail .pm-name .badge.risk").waitFor();
        await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {}))));
        await shot(page, tag + "-page");
        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }
    // ZCode the only one anybody uses, so it is today's pick as well as the
    // first rank and a card
    for (const [lang, width, hands] of [["zh", 980, ["mouse", "keys"]], ["zh", 420, ["finger", "keys"]]]) {
      await t.test(`the note from each place, ${width}: ${hands.join(", ")}`, async () => {
        const errors = [], sent = [], tag = `own-plugin-risk-${engine}-${lang}-${width}`;
        const ctx = await browser.newContext({ viewport: { width, height: 860 }, hasTouch: hands.includes("finger"), reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, { [own("zcode")]: { users: 7 } }, sent));
        await page.addInitScript(() => { try { localStorage.setItem("magpie.pluginTab", "discover"); } catch {} });
        await page.goto("http://magpie.test/?view=plugins");
        const at = `[data-pkg="${own("zcode")}"]`, dlg = page.locator("#modal .pm-detail"), pop = page.locator(".pop.risk-note");
        const places = {
          pick: page.locator(`#view-plugins .pm-hero${at}`),
          rank: page.locator(`#view-plugins .pm-recs .pm-rrow${at}`),
          card: page.locator(`#view-plugins .pm-sec:not(.pm-recs) .pm-card${at}`),
          page: dlg,
        };
        const said = async (where, pages) => {
          await pop.waitFor();
          await still(page);
          assert.ok((await pop.textContent()).endsWith(await page.evaluate(() => riskNoteOf("zcode"))), where + " says another note");
          assert.equal(await pop.evaluate((e) => {
            const r = e.getBoundingClientRect(), on = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
            return e.contains(on) && r.left >= 0 && r.right <= innerWidth && r.top >= 0 && r.bottom <= innerHeight;
          }), true, where + ": the note isn't in sight, on top");
          assert.equal(await dlg.count(), pages, where + ": the mark opened the plugin's page, or closed it");
        };
        for (const [place, box] of Object.entries(places)) {
          const pages = place === "page" ? 1 : 0;
          if (pages) { // the pick itself, pressed beside its mark, opens the page
            await seen(page, places.pick);
            await places.pick.locator(".pm-eyebrow").click();
            await dlg.waitFor();
          }
          const mark = box.locator(".badge.risk");
          await mark.waitFor();
          assert.equal(await mark.count(), 1, place);
          if (!pages) await seen(page, box);
          await still(page);
          assert.ok(await mark.evaluate((e, b) => {
            const r = e.getBoundingClientRect(), o = b.getBoundingClientRect();
            return r.width > 20 && r.height < 26 && e.scrollWidth <= e.clientWidth + 1 && r.left >= o.left && r.right <= o.right + 0.5;
          }, await box.elementHandle()), place + "'s mark is cut");
          for (const hand of hands) {
            const where = `${place}, ${hand}`;
            if (hand === "keys") {
              // Tab from what holds the mark, as a reader without a pointer
              await box.evaluate((e) => (e.closest(".dialog") || e).focus());
              for (let i = 0; i < 8 && !await mark.evaluate((e) => e === document.activeElement); i++) await page.keyboard.press("Tab");
              assert.ok(await mark.evaluate((e) => e === document.activeElement), where + ": Tab doesn't reach the mark");
              await page.keyboard.press("Enter");
              await said(where, pages);
              await page.keyboard.press("Escape"); // the note alone goes
              await pop.waitFor({ state: "detached" });
              assert.equal(await dlg.count(), pages, where + ": Escape closed the page under the note");
              assert.ok(await mark.evaluate((e) => e === document.activeElement), where + ": the mark lost the focus");
              await page.keyboard.press("Space");
              await said(where, pages);
              await page.keyboard.press("Space");
            } else {
              const press = () => hand === "finger" ? mark.tap() : mark.click();
              await press();
              await said(where, pages);
              if (place === "pick") await shot(page, tag + "-pick");
              await press();
            }
            await pop.waitFor({ state: "detached" });
            assert.equal(await dlg.count(), pages, where + ": the page came or went with the note");
            assert.deepEqual(sent, [], where + ": the mark changed a plugin");
          }
        }
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
