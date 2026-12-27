// Run with Node's test runner and Playwright on the module path; see README.md.
// A model kept for the rules is marked by a small icon on the top right corner
// of its chip in a rule, the same place whether the rule names one model or
// five, and after its name on its own row. The mark takes no room: no row's
// height and no other chip's place changes as it comes and goes
// (Yink88564391 on X: the pill of words stood beside a lone model and fell to
// the next line beside several). A right-click of the chip or of the model's
// row, or the keyboard's Shift+F10 on it, opens the app's menu with the choice
// ticked, beside what else is about that one model there. At 1280, 900 and a
// phone's 390 and 320, where a long name fills the line, in Chinese and
// English, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const ids = ["oa/gpt-6.3-astra", "ds/deepseek-v4.1-flash", "go/gemini-3.5-pro-preview-customtools-thinking-long-context-2026-12-24", "zp/glm-5.2", "ms/kimi-k3", "qw/qwen4-coder"];
const [A, B, C, D, E, LAST] = ids;
const nameOf = (id) => id.split("/")[1];
const models = ids.map((id) => ({ id, name: nameOf(id), providerName: id.split("/")[0], icon: "openai", efforts: ["low", "high"] }));
const words = {
  en: { edit: "Edit", only: "Only by rule", none: "No rule names it", off: "Switch off", on: "Switch on", up: "Move up", down: "Move down", remove: "Remove", earlier: "Move earlier", later: "Move later", from: "Remove {name} from this rule" },
  zh: { edit: "编辑", only: "只接规则指定的请求", none: "没有规则指定它", off: "停用", on: "启用", up: "上移", down: "下移", remove: "移除", earlier: "往前移", later: "往后移", from: "从这条规则移除 {name}" },
};

function serve(lang, over) {
  const uses = (list, more) => ({ use: list[0], ...(list.length > 1 ? { more: list.slice(1) } : {}), ...more });
  const group = { id: "work", name: "Work", members: ids, fast: [], off: [], routing: "order", ready: true, ruleOnly: [],
    rules: [uses([A], { effort: "low" }), uses([A, B], { effort: "low" }), uses([A, B, C, D, E], { effort: "low" }), uses([B], { pause: true, time: { from: "09:00", to: "18:00" } })],
    memberInfo: ids.map((id) => ({ id, ready: true })), ...over };
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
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
    if (url.pathname === "/api/groups/plan") return json({ routing: "order", rows: [], out: [] });
    if (url.pathname.startsWith("/api/groups")) return json({ models, pools: [], groups: [group] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404 }); }
  };
}

async function editor(browser, lang, width, over) {
  const w = words[lang], phone = width < 640;
  // tall enough for the whole editor: the page puts a scroll that is no
  // reader's back (backToReader in app.js)
  const context = await browser.newContext({ viewport: { width, height: phone ? 3200 : 1600 }, reducedMotion: "reduce", hasTouch: phone, isMobile: phone });
  const page = await context.newPage();
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, over));
  await page.goto("http://magpie.test/?view=groups");
  await page.locator(".rt-group", { hasText: "Work" }).locator("button", { hasText: w.edit }).first().click();
  const ed = page.locator(".rt-gedit");
  const rule = (i) => ed.locator(".rt-rule").nth(i);
  await rule(3).waitFor();
  return {
    w, page, ed, rule, context, errors, phone,
    chip: (i, k) => rule(i).locator(".rt-uses .rt-model").nth(k),
    row: (id) => ed.locator(".fbrow.rt-mrow", { has: page.locator(".n", { hasText: nameOf(id) }) }),
    item: (words) => page.locator(".row-menu .rm-item", { hasText: words }),
    order: (i) => rule(i).locator(".rt-uses .rt-model").allTextContents(),
    // each item of the open menu: its words, ticked or not, off or not
    menu: () => page.locator(".row-menu .rm-item").evaluateAll((all) => all.map((b) => [b.querySelector(".rm-name").firstChild.textContent, b.getAttribute("aria-checked"), b.disabled])),
  };
}

// where all of a rule and of a model's row stands, from the top left corner
// of its list, the marks and the small notes after a name apart. The pointer
// and the focus are taken off first: a rule shows more while it has them
const places = async (page) => {
  await page.mouse.move(2, 2);
  return page.evaluate(() => {
    document.activeElement?.blur();
    const out = {};
    for (const list of document.querySelectorAll(".rt-gedit .fbl")) {
      const o = list.getBoundingClientRect();
      if (!o.width) continue;
      list.querySelectorAll(":scope > *").forEach((row, i) => {
        const parts = row.matches(".rt-rule") ? row.querySelectorAll(".rt-line, .rt-cond, .rt-arrow, .rt-adduse, .rt-rmore, .rt-rwarn") : row.children;
        [row, ...parts].forEach((e, k) => {
          const b = e.getBoundingClientRect();
          if (b.width) out[`${row.className} ${i}: ${k} ${e.className} ${e.textContent.slice(0, 24)}`] = [b.left - o.left, b.top - o.top, b.width, b.height].map((x) => Math.round(x * 2) / 2).join(" ");
        });
      });
    }
    return out;
  });
};

// what stands elsewhere now
const moved = (was, now) => [...new Set([...Object.keys(was), ...Object.keys(now)])].filter((k) => was[k] !== now[k]).map((k) => `${k}: ${was[k]} -> ${now[k]}`);

// each mark: how far it stands out of its chip in a rule, whether all of it
// is seen, and what a press on it, around it and on the × beside it lands on
const marks = (page) => page.evaluate(() => [...document.querySelectorAll(".rt-gedit .rt-omark")].map((m) => {
  const at = (x, y) => document.elementFromPoint(x, y)?.closest("button");
  // every other pixel of a button's own box, and whose it is under a finger
  const whole = (e) => {
    const b = e.getBoundingClientRect();
    for (let x = b.left + 3; x < b.right - 2; x += 2) for (let y = b.top + 3; y < b.bottom - 2; y += 2) if (at(x, y) !== e) return false;
    return true;
  };
  const b = m.getBoundingClientRect(), mx = (b.left + b.right) / 2, my = (b.top + b.bottom) / 2, chip = m.parentElement.querySelector(".rt-model"), x = m.parentElement.querySelector(".rt-cx");
  const c = chip?.getBoundingClientRect(), xb = x?.getBoundingClientRect(), shown = x && getComputedStyle(x).pointerEvents !== "none";
  return { name: m.getAttribute("aria-label"), out: c ? [b.right - c.right, c.top - b.top] : null, wide: c ? c.width : 0, size: [b.width, b.height], seen: b.right <= document.documentElement.clientWidth && whole(m),
    up: at(mx, my - 13) === m, down: at(mx, my + 13) === m, apart: !x || xb.right <= b.left && (!shown || whole(x)) };
}));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a model kept for the rules is marked on its chip's corner`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(words)) for (const width of [1280, 900, 390, 320]) {
      await t.test(`${lang} ${width}: the mark takes no room, wherever it is`, async () => {
        const { w, page, ed, rule, row, order, context, errors, phone } = await editor(browser, lang, width);
        assert.equal(await ed.locator(".rt-ronly").count(), 0, "nothing is drawn while no model is kept");
        const before = await places(page);
        // the menu of the rule's ⋯, as before: one of the five, then all
        const keep = async (i, k) => { await rule(i).locator(".rt-rmore").click(); await page.locator(".row-menu .rm-item").nth(3 + k).click(); };
        await keep(0, 0);
        assert.equal(await ed.locator(".rt-rule .rt-omark").count(), 3, "on its chip in each rule that names it");
        assert.deepEqual(moved(before, await places(page)), [], "with one model kept, all stands where it did");
        for (const k of [1, 2, 3, 4]) await keep(2, k);
        assert.equal(await ed.locator(".rt-rule .rt-omark").count(), 8);
        assert.deepEqual(moved(before, await places(page)), [], "with five kept, all stands where it did");

        const all = await marks(page), chips = all.filter((m) => m.out);
        assert.deepEqual([all.length, chips.length], [13, 8]);
        for (const m of all) {
          assert(m.size.every((x) => x === 16) && m.seen && m.apart, `whole, and apart from the ×: ${JSON.stringify(m)}`);
          assert(!phone || m.up && m.down, `a finger's room: ${JSON.stringify(m)}`);
        }
        for (const m of chips) assert(m.out.every((x) => Math.abs(x - 5) < 0.6), `on the chip's top right corner: ${JSON.stringify(m)}`);
        if (width === 320) {
          const line = await rule(2).locator(".rt-uses").evaluate((e) => e.getBoundingClientRect().width);
          assert(chips.some((m) => Math.abs(m.wide - line) < 1), `a name fills the line (${line}): ${JSON.stringify(chips.map((m) => m.wide))}`);
        }
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), "nothing makes the page wider");
        // the paused rule sends nothing there, so its chip has none
        assert.equal(await rule(3).locator(".rt-omark").count(), 0);

        // on the model's row, after its name, in the same words
        const m = row(A).locator(".rt-omark");
        assert.equal(await m.getAttribute("aria-label"), `${nameOf(A)}: ${w.only}`);
        assert((await m.getAttribute("title")).startsWith(w.only + "\n"));
        const at = await row(A).evaluate((r) => { const b = (s) => r.querySelector(s).getBoundingClientRect(), n = b(".n > span"), k = b(".rt-omark"); return [k.left - n.right, (k.top + k.bottom - n.top - n.bottom) / 2]; });
        assert(at[0] >= 0 && at[0] < 10 && Math.abs(at[1]) < 2, `right after the name: ${at}`);
        assert.equal(await row(LAST).locator(".rt-ronly").count(), 0);

        // a finger on a mark opens its choice and never takes the model out
        if (phone) {
          const was = await order(1), box = await rule(1).locator(".rt-omark").first().boundingBox();
          await page.touchscreen.tap(box.x + 2, box.y + 8);
          await page.locator("#list li").nth(1).waitFor();
          assert.deepEqual(await order(1), was);
          await page.keyboard.press("Escape");
          await page.locator("#list li").first().waitFor({ state: "hidden" });
        }

        // a click on a mark still changes the choice
        await rule(0).locator(".rt-omark").click();
        await page.locator("#list li").nth(1).click();
        assert.equal(await rule(0).locator(".rt-omark").count(), 0);
        assert.equal(await row(A).locator(".rt-omark").count(), 0);
        assert.deepEqual(moved(before, await places(page)), []);
        assert.deepEqual(errors, []);
        await context.close();
      });
    }

    for (const lang of Object.keys(words)) {
      await t.test(`${lang}: a right-click of a model in a rule`, async () => {
        const { w, page, rule, chip, row, item, order, menu, context, errors } = await editor(browser, lang, 1280);
        // a rule's one model: the choice alone
        await chip(0, 0).click({ button: "right" });
        assert.deepEqual(await menu(), [[w.only, "false", false]]);
        await item(w.only).click();
        assert.equal(await rule(0).locator(".rt-omark").count(), 1);
        await chip(0, 0).click({ button: "right" });
        assert.deepEqual(await menu(), [[w.only, "true", false]]);
        await page.keyboard.press("Escape");

        // one of several: its place and its × too
        const from = (id) => w.from.replace("{name}", nameOf(id));
        await rule(1).locator(".rt-omark").click({ button: "right" });
        assert.deepEqual(await menu(), [[w.only, "true", false], [w.earlier, null, true], [w.later, null, false], [from(A), null, false]]);
        const was = await order(1);
        await item(w.later).click();
        assert.deepEqual(await order(1), was.toReversed());
        assert.equal(await rule(1).locator(".rt-ud").nth(1).locator(".rt-omark").count(), 1, "the mark goes with its model");
        await chip(1, 0).click({ button: "right" });
        await item(from(B)).click();
        assert.equal((await order(1)).length, 1);

        // from the keyboard, which stays on the model
        await chip(2, 1).focus();
        await page.keyboard.press("Shift+F10");
        assert.deepEqual((await menu())[0], [w.only, "false", false]);
        await page.keyboard.press("Enter");
        assert.equal(await row(B).locator(".rt-omark").count(), 1);
        assert(await chip(2, 1).evaluate((b) => b === document.activeElement), "the keyboard is where it was");

        // a pause is of its one model, so there is nothing to choose
        assert.equal(await chip(3, 0).evaluate((b) => b.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }))), true, "the system's own menu is let through");
        assert.equal(await page.locator(".row-menu").count(), 0);
        assert.deepEqual(errors, []);
        await context.close();
      });

      await t.test(`${lang}: a right-click of a model's own row`, async () => {
        const { w, page, ed, rule, row, item, menu, context, errors } = await editor(browser, lang, 1280);
        const right = (id) => row(id).locator(".lg").click({ button: "right" });
        const names = () => ed.locator(".fbrow.rt-mrow .n > span:first-child").allTextContents();
        const first = await names();
        await right(A);
        assert.deepEqual(await menu(), [[w.only, "false", false], [w.off, null, false], [w.up, null, true], [w.down, null, false], [w.remove, null, false]]);
        await item(w.only).click();
        assert.equal(await ed.locator(".rt-rule .rt-omark").count(), 3);
        // the same acts as the row's own switch, handle and Remove
        await right(A);
        await item(w.off).click();
        assert.equal(await row(A).locator(".rt-mon").getAttribute("aria-checked"), "false");
        await right(A);
        assert.deepEqual((await menu()).slice(0, 2), [[w.only, "true", false], [w.on, null, false]]);
        await item(w.on).click();
        assert.equal(await row(A).locator(".rt-mon").getAttribute("aria-checked"), "true");
        await right(A);
        await item(w.down).click();
        assert.deepEqual(await names(), [first[1], first[0], ...first.slice(2)]);
        // one no rule names can't be kept for them, and it says why
        await right(LAST);
        assert.deepEqual((await menu())[0], [w.only, "false", true]);
        assert.equal(await item(w.only).locator(".rm-why").textContent(), w.none);
        await item(w.remove).click();
        assert.deepEqual((await names()).length, ids.length - 1);

        // by hand the rules wait: nothing is marked and nothing offers it
        // (a pause's chip has no mark either, above)
        const hand = await editor(browser, lang, 1280, { routing: "manual", ruleOnly: [A, B] });
        assert.equal(await hand.ed.locator(".rt-ronly").count(), 0);
        await hand.row(A).locator(".lg").click({ button: "right" });
        assert.deepEqual((await hand.menu())[0], [w.off, null, false]);
        await hand.page.keyboard.press("Escape");
        await hand.chip(1, 0).click({ button: "right" });
        assert.deepEqual((await hand.menu())[0], [w.earlier, null, true]);
        assert.deepEqual(hand.errors, []);
        await hand.context.close();

        // words selected before the right-click keep the system's Copy
        const name = row(C).locator(".n > span").first();
        await name.evaluate((e) => getSelection().selectAllChildren(e));
        const own = await page.evaluateHandle(() => { const o = {}; addEventListener("contextmenu", (e) => { o.stopped = e.defaultPrevented; e.preventDefault(); }); return o; });
        await name.click({ button: "right" });
        assert.deepEqual([await own.evaluate((o) => o.stopped), await page.locator(".row-menu").count()], [false, 0]);
        await page.evaluate(() => getSelection().removeAllRanges());
        await name.click({ button: "right" });
        assert.equal(await page.locator(".row-menu").count(), 1);
        assert.deepEqual(errors, []);
        await context.close();
      });
    }
  });
}
