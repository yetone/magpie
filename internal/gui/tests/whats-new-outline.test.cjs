// Run with Node's test runner and Playwright on the module path; see README.md.
// What's new's outline (tw2k on X: 153 releases' notes, 新功能 29 with
// 路由, Agent, 供应商, 插件, 资源库 under it, and nothing said which group
// was being read). Long notes get an outline beside them: each kind, and
// indented under it its areas, in the notes' order; a click (or Enter on
// it) scrolls the notes to that group and never the page; the group being
// read is marked as the notes scroll, its kind with it. A sheet too narrow
// for it has no outline: the group being read is pinned at the notes' top
// instead. Short notes get neither. Merged releases, one release, and the
// ask before an update; every language, wide and narrow, Chromium and
// WebKit; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

// a kind, its areas and how many lines each has; the release notes name
// them in English, or in Chinese for zh, as usemagpie.ai sends them
const SHAPE = [
  ["Features", [["Routing", 4], ["Agents", 3], ["Providers", 4], ["Plugins", 3], ["Library", 3]]],
  ["Improvements", [["Routing", 3], ["Usage", 3]]],
  ["Bug Fixes", [["Providers", 4], ["Interface", 3]]],
];
const ZH = { Features: "新功能", Improvements: "改进", "Bug Fixes": "错误修复", Routing: "路由", Agents: "Agent", Providers: "供应商", Plugins: "插件", Library: "资源库", Usage: "用量", Interface: "界面" };
// the GUI's words for each (i18n.js)
const WORDS = {
  en: { Features: "Features", Improvements: "Improvements", "Bug Fixes": "Bug Fixes", Routing: "Routing", Agents: "Agents", Providers: "Providers", Plugins: "Plugins", Library: "Library", Usage: "Usage", Interface: "Interface" },
  zh: ZH,
  "zh-TW": null, ja: null, de: null, // read from the page's own t()
};
// notes of the shape, the lines split over two releases (k: 0 or 1)
const notes = (lang, k) => SHAPE.map(([kind, areas]) => [
  `## ${lang === "zh" ? ZH[kind] : kind}`,
  ...areas.flatMap(([area, n]) => [`### ${lang === "zh" ? ZH[area] : area}`, ...Array.from({ length: n }, (_, i) => i).filter((i) => i % 2 === k).map((i) => `- ${kind} ${area} change ${i + 1}: a line long enough to wrap once or twice in a narrow sheet, as real notes do.`)]),
  "",
].join("\n")).join("\n");
const SHORT = "## Features\n### Routing\n- Groups fall back to the next model.\n### Interface\n- Kiro's usage shows in the tray.\n\n## Bug Fixes\n### Providers\n- DeepSeek keys are checked once.";

function serve(lang, ctl) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light"};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", agentOrder: [] } });
    if (url.pathname === "/api/providers") return json({});
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/update") return json({ state: "latest", current: "0.1.700" });
    if (url.pathname === "/api/update/notes") return json({ latest: "0.1.702", releases: ctl.releases });
    if (url.pathname === "/api/whatsnew") return json({ show: true, current: ctl.releases[0].version, releases: ctl.releases });
    if (url.pathname === "/api/whatsnew/seen") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the outline's items: [level, name], level 2 indented under a 1
const items = (sheet) => sheet.evaluate((ed) => [...ed.querySelectorAll(".wn-toc .wn-toc-i")].map((b) => [b.classList.contains("wn-toc-sub") ? 2 : 1, b.querySelector(".wn-toc-t").textContent]));
// the notes' own headings, outside the Other changes fold
const heads = (sheet) => sheet.evaluate((ed) => [...ed.querySelectorAll(".wn-rel > .wn-notes > .wn-h")].map((h) => [h.classList.contains("wn-area") ? 2 : 1, [...h.childNodes].filter((c) => !c.classList?.contains("wn-n")).map((c) => c.textContent).join("").trim()]));
// the item marked, and the kind marked as holding it
const marked = (sheet) => sheet.evaluate((ed) => [ed.querySelector(".wn-toc-i[aria-current=location] .wn-toc-t")?.textContent ?? null, ed.querySelector(".wn-toc-i.wn-in .wn-toc-t")?.textContent ?? null, ed.querySelectorAll(".wn-toc-i[aria-current]").length]);
// the n-th notes heading's top, from the notes' scrolled box's top
const headTop = (sheet, n) => sheet.evaluate((ed, n) => {
  const b = ed.querySelector(":scope > .ebody"), h = ed.querySelectorAll(".wn-rel > .wn-notes > .wn-h")[n];
  return h.getBoundingClientRect().top - b.getBoundingClientRect().top;
}, n);
// scrolled as a reader does: a wheel over the notes, then the notes put
// where the test wants them (the n-th heading off at the top by `by`)
async function readTo(page, sheet, n, by) {
  const box = await sheet.locator(":scope > .ebody").boundingBox();
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.wheel(0, 4);
  await sheet.evaluate((ed, [n, by]) => {
    const b = ed.querySelector(":scope > .ebody"), h = ed.querySelectorAll(".wn-rel > .wn-notes > .wn-h")[n];
    b.scrollTop += h.getBoundingClientRect().top - b.getBoundingClientRect().top - by;
  }, [n, by]);
}
const pageScrolls = (page) => page.evaluate(() => [window.scrollY, document.scrollingElement.scrollTop, ...[...document.querySelectorAll(".view")].map((v) => v.scrollTop)].join(","));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [900, 420]) {
    for (const lang of Object.keys(WORDS)) {
      test(`${engine} ${width}px ${lang}: long notes have an outline, or a pinned heading when narrow`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "reduce" });
        t.after(async () => browser.close());
        const open = async (ctl) => {
          const page = await context.newPage();
          page.setDefaultTimeout(8000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          // WebKit's notice when a layout outruns its observers, not a fault (#4726)
          page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
          await page.route("**/*", serve(lang, ctl));
          await page.goto("http://magpie.test/");
          const sheet = page.locator("#modal .editor.whatsnew");
          await sheet.waitFor();
          return { page, errors, sheet };
        };
        const shot = async (page, name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `outline-${engine}-${width}-${lang}-${name}.png`) });
        };
        const wide = width > 600;
        const long = [{ version: "0.1.702", notes: notes(lang, 0) }, { version: "0.1.701", notes: notes(lang, 1) }];

        {
          const { page, errors, sheet } = await open({ releases: long });
          const w = WORDS[lang] || await page.evaluate((ks) => Object.fromEntries(ks.map((k) => [k, t(k)])), Object.keys(ZH));
          const want = SHAPE.flatMap(([kind, areas]) => [[1, w[kind]], ...areas.map(([a]) => [2, w[a]])]);
          assert.deepEqual(await heads(sheet), want, "the notes' kinds and areas");
          const spills = () => sheet.evaluate((ed) => [ed, ed.querySelector(":scope > .ebody"), document.querySelector("#modal .dialog")].filter((x) => x.scrollWidth > x.clientWidth + 1).map((x) => x.className));
          assert.deepEqual(await spills(), [], "nothing spills sideways");
          const toc = sheet.locator(":scope > .wn-toc"), pin = sheet.locator(".wn-pin > div");
          if (wide) {
            // the outline beside the notes: every kind, its areas indented
            await toc.waitFor({ state: "visible" });
            assert.deepEqual(await items(sheet), want);
            const [tb, nb] = await Promise.all([toc.boundingBox(), sheet.locator(":scope > .ebody").boundingBox()]);
            assert.ok(tb.x + tb.width <= nb.x + 1 && tb.y < nb.y + nb.height && nb.y < tb.y + tb.height, `outline ${JSON.stringify(tb)} beside the notes ${JSON.stringify(nb)}`);
            const xs = await sheet.evaluate((ed) => [...ed.querySelectorAll(".wn-toc-i .wn-toc-t")].map((s) => Math.round(s.getBoundingClientRect().left)));
            const lv = want.map(([l]) => l);
            const x1 = xs.filter((_, i) => lv[i] === 1), x2 = xs.filter((_, i) => lv[i] === 2);
            assert.ok(new Set(x1).size === 1 && new Set(x2).size === 1 && x2[0] >= x1[0] + 8, `areas indented under their kind: ${xs}`);
            assert.equal(await pin.isVisible(), false, "no pinned heading beside an outline");
            // at the top the first group is the one being read
            assert.deepEqual(await marked(sheet), [w.Features, null, 1]);
            await shot(page, "top");

            // a click scrolls the notes to its group, the page not at all
            const before = await pageScrolls(page);
            const i = want.findIndex(([l, n], k) => l === 2 && n === w.Usage && k > 6); // Improvements › Usage
            await sheet.locator(".wn-toc-i").nth(i).click();
            await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
            const y = await headTop(sheet, i);
            assert.ok(y >= 0 && y <= 16, `Usage's heading at the notes' top, ${y}px down`);
            assert.deepEqual(await marked(sheet), [w.Usage, w.Improvements, 1]);
            assert.equal(await pageScrolls(page), before, "the page didn't move");
            await shot(page, "clicked");

            // the keyboard reaches it: Tab onto the next, Enter goes there
            await sheet.locator(".wn-toc-i").nth(0).focus();
            // WebKit on a Mac moves past buttons on Alt+Tab, as Safari does
            await page.keyboard.press(engine === "webkit" && process.platform === "darwin" ? "Alt+Tab" : "Tab");
            assert.equal(await page.evaluate(() => document.activeElement.querySelector(".wn-toc-t")?.textContent), w.Routing);
            await page.keyboard.press("Enter");
            await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
            const y1 = await headTop(sheet, 1);
            assert.ok(y1 >= 0 && y1 <= 16, `Routing's heading at the notes' top, ${y1}px down`);
            assert.deepEqual(await marked(sheet), [w.Routing, w.Features, 1]);

            // the mark follows the reader's scroll: into Features › Plugins,
            // Improvements' own heading, and the end
            await readTo(page, sheet, 4, -30);
                        await sheet.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
            assert.deepEqual(await marked(sheet), [w.Plugins, w.Features, 1]);
            const im = want.findIndex(([l, n]) => l === 1 && n === w.Improvements);
            await readTo(page, sheet, im, -10);
            await sheet.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
            assert.deepEqual(await marked(sheet), [w.Routing, w.Improvements, 1]);
            await sheet.evaluate((ed) => { const b = ed.querySelector(":scope > .ebody"); b.scrollTop = b.scrollHeight; });
            await sheet.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
            assert.deepEqual(await marked(sheet), [w.Interface, w["Bug Fixes"], 1]);
            await shot(page, "end");
          } else {
            // narrow: no outline; the group being read pinned at the top
            assert.equal(await toc.isVisible(), false, "no outline in a narrow sheet");
            assert.equal(await pin.isVisible(), false, "nothing pinned at the top");
            const us = want.findIndex(([l, n], k) => l === 2 && n === w.Usage && k > 6); // Improvements › Usage
            await readTo(page, sheet, us, -40);
            await page.waitForFunction(() => getComputedStyle(document.querySelector(".wn-pin > div")).visibility === "visible");
            assert.deepEqual(await sheet.evaluate((ed) => [...ed.querySelectorAll(".wn-pin > div > span")].map((s) => s.textContent)), [w.Improvements, w.Usage]);
            const [pb, bb, cw] = await Promise.all([pin.boundingBox(), sheet.locator(":scope > .ebody").boundingBox(), sheet.evaluate((ed) => ed.querySelector(":scope > .ebody").clientWidth)]);
            assert.ok(Math.abs(pb.y - bb.y) <= 1 && Math.abs(pb.x - bb.x) <= 1 && Math.abs(pb.width - cw) <= 1, `pinned at the notes' top, across them: ${JSON.stringify(pb)} in ${JSON.stringify(bb)}`);
            // what is at its place is the pin, over the lines scrolled under it
            assert.equal(await page.evaluate(([x, y]) => { const p = document.querySelector(".wn-pin > div"); p.style.pointerEvents = "auto"; const hit = document.elementFromPoint(x, y); p.style.pointerEvents = ""; return !!hit?.closest(".wn-pin"); }, [bb.x + 30, bb.y + pb.height / 2]), true, "the pin lies over the notes");
            assert.deepEqual(await spills(), [], "the pin spills nothing sideways");
            await shot(page, "pinned");
            // into another kind: the pin follows, an area-less spot shows the kind alone
            await readTo(page, sheet, 1, -40);
            await sheet.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
            assert.deepEqual(await sheet.evaluate((ed) => [...ed.querySelectorAll(".wn-pin > div > span")].map((s) => s.textContent)), [w.Features, w.Routing]);
            await sheet.evaluate((ed) => { ed.querySelector(":scope > .ebody").scrollTop = 0; });
            await page.waitForFunction(() => getComputedStyle(document.querySelector(".wn-pin > div")).visibility === "hidden");
          }
          assert.deepEqual(errors, []);
          await page.close();
        }

        // one release, long: the same, from its own headings
        {
          const { page, errors, sheet } = await open({ releases: [{ version: "0.1.702", notes: notes(lang, 0) + "\n" + notes(lang, 1).replace(/^##.*$/gm, "") }] });
          const n = (await heads(sheet)).length;
          assert.ok(n >= 6, `${n} headings`);
          assert.equal(await sheet.locator(":scope > .wn-toc").isVisible(), wide);
          if (wide) assert.deepEqual(await items(sheet), await heads(sheet));
          assert.deepEqual(errors, []);
          await page.close();
        }

        // short notes: neither an outline nor a pin, the sheet as wide as before
        {
          const { page, errors, sheet } = await open({ releases: [{ version: "0.1.702", notes: SHORT }, { version: "0.1.701", notes: "## Bug Fixes\n- The window remembers its size." }] });
          assert.equal(await sheet.evaluate((ed) => [ed.classList.contains("wn-outlined"), !!ed.querySelector(".wn-toc, .wn-pin")].join()), "false,false");
          if (wide) assert.equal(Math.round((await page.locator("#modal .dialog").boundingBox()).width), 600);
          assert.deepEqual(errors, []);
          await page.close();
        }

        // the ask before an update shows the same notes, with the same outline
        if (wide && (lang === "en" || lang === "zh")) {
          const { page, errors } = await open({ releases: long });
          await page.locator("#modal .editor.whatsnew .bar button.primary").click();
          await page.waitForFunction(() => document.querySelector("#modal").hidden);
          await page.evaluate(() => window.wnConfirm({ latest: "0.1.702", current: "0.1.700" }, () => {}));
          const ask = page.locator("#modal .editor.update-ask");
          await ask.waitFor();
          await ask.locator(":scope > .wn-toc").waitFor({ state: "visible" });
          assert.deepEqual(await items(ask), await heads(ask));
          const i = (await items(ask)).length - 1;
          await ask.locator(".wn-toc-i").nth(i).click();
          await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
          assert.equal((await marked(ask))[0], (await items(ask))[i][1]);
          assert.deepEqual(errors, []);
          await page.close();
        }
      });
    }
  }
}
