// Run with Node's test runner and Playwright on the module path; see README.md.
// Jiabubu on Discord, on Routing's groups:
// - A group's switch, clicked, left the page where it was no longer: the
//   group went to the ones off (or on) further down, and the page followed
//   it there, so the reader lost the row they had clicked. Now the group
//   stays in its place under the pointer, nothing scrolls, and on again it
//   is still there. Only the editor folding on its Save brings a row back
//   into sight (group-switch-add-many.test.cjs has the order once the
//   reader leaves the page and comes back).
// - Picking groups (Select), a group switched off and one with no member
//   ready were both the same grey. Picking, each looks as on its card: the
//   one off keeps its words and greys its logos, says "switched off"; the
//   one with none ready is dimmed and says "no member ready". A narrow
//   list keeps a picked row's words by its logos.
// All five languages at 1100px and 420px on Chromium and WebKit;
// MAGPIE_ASSETS selects older assets to see it fail, BROWSER, LANGS and
// WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/one", name: "one", providerName: "A", icon: "generic" },
  { id: "b/two", name: "two", providerName: "B", icon: "generic" },
];

const words = {
  en: { select: "Select", off: "switched off", bad: "no member ready" },
  zh: { select: "选择", off: "已关闭", bad: "没有可用成员" },
  "zh-TW": { select: "選擇", off: "已關閉", bad: "沒有可用成員" },
  ja: { select: "選択", off: "オフ", bad: "準備できたメンバーがありません" },
  de: { select: "Auswählen", off: "ausgeschaltet", bad: "kein Mitglied bereit" },
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];

function serve(lang) {
  const off = new Set(["off1"]);
  const own = Array.from({ length: 24 }, (_, i) => `g${String(i + 1).padStart(2, "0")}`);
  const groups = () => ({
    models, pools: [],
    groups: [
      ...own.map((id) => ({ id, name: id.toUpperCase(), members: ["a/one"], off: [], routing: "order", ready: !off.has(id), disabled: off.has(id), memberInfo: [{ id: "a/one", ready: true }] })),
      { id: "dead", name: "Dead", members: ["b/two"], off: [], routing: "order", ready: false, memberInfo: [{ id: "b/two", ready: false }] },
      { id: "off1", name: "Off one", members: ["a/one"], off: [], routing: "order", ready: false, disabled: off.has("off1"), memberInfo: [{ id: "a/one", ready: true }] },
    ],
  });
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
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/switch") {
      const body = JSON.parse(r.request().postData() || "{}");
      if (body.on) off.delete(body.id); else off.add(body.id);
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a group switched stays under the pointer, and picking tells off from not ready`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const width of widths) {
        await t.test(`${lang} at ${width}px`, async () => {
          const w = words[lang];
          const ctx = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang));
            // the ones switched off in sight, under their line (group-off-fold)
            await page.addInitScript(() => localStorage.setItem("magpie.routingOffOpen", "1"));
            await page.goto("http://magpie.test/?view=groups");
            const card = (id) => page.locator(`.rt-group[data-id="${id}"]`);
            await card("g08").waitFor();
            // where one is, found and measured in one step: a card drawn anew
            // between the two has no box (boundingBox is null)
            const boxOf = (sel) => page.waitForFunction((q) => {
              const r = document.querySelector(q)?.getBoundingClientRect();
              return r?.height ? { x: r.x, y: r.y, width: r.width, height: r.height } : null;
            }, `.rt-group[data-id="g08"]${sel}`).then((h) => h.jsonValue());
            // the reader scrolls the list down to G08, with their own wheel
            const box = await boxOf("");
            await page.mouse.move(width / 2, 350);
            await page.mouse.wheel(0, box.y - 300);
            await page.waitForFunction(() => {
              const r = document.querySelector('.rt-group[data-id="g08"]').getBoundingClientRect();
              return r.top > 100 && r.bottom < 650;
            });
            await page.waitForTimeout(300);
            const at = () => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => [e.id || e.className, e.scrollTop]).join(";"));
            const before = await at();
            assert.notEqual(before, "", "the list didn't scroll");

            for (const [i, on] of [[1, "false"], [2, "true"]]) {
              const sb = await boxOf(" button.rt-gon");
              const x = sb.x + sb.width / 2, y = sb.y + sb.height / 2;
              await page.mouse.click(x, y);
              await page.waitForFunction(([v]) => document.querySelector('.rt-group[data-id="g08"] button.rt-gon')?.getAttribute("aria-checked") === v, [on]);
              await page.waitForTimeout(400); // past readerScrolls and any scroll it lets in
              assert.equal(await at(), before, `switch ${i} moved the page`);
              const nb = await boxOf(" button.rt-gon");
              assert(Math.abs(nb.y - sb.y) < 1, `switch ${i}: the switch moved from ${sb.y} to ${nb.y}`);
              const under = await page.evaluate(([px, py]) => document.elementFromPoint(px, py)?.closest(".rt-group")?.dataset.id, [x, y]);
              assert.equal(under, "g08", `switch ${i}: the row under the pointer is ${under}`);
            }

            // picking: the one off and the one with none ready, each as on its card
            const look = (id) => card(id).evaluate((r) => ({
              cls: r.className,
              opacity: getComputedStyle(r).opacity,
              logos: getComputedStyle(r.querySelector(":scope > .ics")).filter,
              tag: r.querySelector(".tags .tag")?.textContent || "",
              // the words by the logos, not pushed to the row's far side
              wordsLeft: r.querySelector(".main").getBoundingClientRect().left - r.querySelector(":scope > .ics").getBoundingClientRect().right < 40,
              tagIn: (() => { const t = r.querySelector(".tags .tag"); if (!t) return false; const a = t.getBoundingClientRect(), b = r.getBoundingClientRect(); return a.width > 0 && a.left >= b.left - 0.5 && a.right <= b.right + 0.5 && a.bottom <= b.bottom + 0.5; })(),
            }));
            await page.locator("button.rt-gselect").click();
            await card("off1").locator("input[type=checkbox]").waitFor();
            const o = await look("off1"), d = await look("dead"), g = await look("g01");
            assert.match(o.cls, /\brt-gpick\b/);
            assert.match(o.cls, /\bdisabled\b/, "picking, the group off isn't marked off");
            assert.deepEqual([o.opacity, o.logos, o.tag], ["1", "grayscale(1)", w.off], "picking, the group off isn't shown as on its card");
            assert.doesNotMatch(d.cls, /\bdisabled\b/);
            assert.deepEqual([d.opacity, d.logos, d.tag], ["0.6", "none", w.bad], "picking, the group with none ready isn't shown as on its card");
            assert.deepEqual([g.opacity, g.logos, g.tag], ["1", "none", ""], "picking, a group on and ready says something");
            assert(o.tagIn && d.tagIn, "a tag is cut or out of its row");
            assert(o.wordsLeft && d.wordsLeft && g.wordsLeft, "picking, a row's words are pushed away from its logos");
            if (process.env.ARTIFACT_DIR) {
              await card("off1").evaluate((r) => r.scrollIntoView({ block: "center" }));
              await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-switch-stays-pick-${engine}-${lang}-${width}.png`) });
            }
            // the same tags as their cards say
            await page.locator(".rt-gsel > button:not(.rt-gremove)").click(); // Done
            await card("off1").locator("button.rt-gon").waitFor();
            assert.equal(await card("off1").locator(".tags .tag.idle").textContent(), w.off);
            assert.equal(await card("dead").locator(".tags .tag.bad").textContent(), w.bad);
            if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-switch-stays-${engine}-${lang}-${width}.png`) });
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
