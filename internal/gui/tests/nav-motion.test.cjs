// Run with Node's test runner and Playwright on the module path; see README.md.
// The sidebar's icons play once on hover (navmotion.js, navmotion.css):
// - every part an icon names (index.html's page icons and Settings' gear,
//   navicons.js NAV_SUB_IC's sub-list parts) has a rule in navmotion.css,
//   each keyframe it names is there, no part runs past 450ms with its
//   delay, and none eases in;
// - the pointer coming onto a row plays its icon (a page's, Settings'
//   gear, every sub-list row of Library, Usage, Plugins and Settings), and
//   once it is done the icon is at rest again: no class left on it, every
//   part untransformed, a part shown only in play hidden again, a drawn
//   line whole;
// - the Agents page is a bot, not a command prompt;
// - the Library, Artifacts and Sessions read as a book, a window with < >
//   and a speech bubble while they are at rest, wherever they are drawn:
//   the sidebar, Usage's Sessions row and the Library's part bars;
// - with reduced motion, the system's or Settings' own, nothing plays.
// Both engines, every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},web:false,sideGateway:{url:"http://127.0.0.1:3425",running:true}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang } });
    if (url.pathname === "/api/settings") return json({ lang, tray: "panel", version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", lanURLs: [], visionModels: [], imageGenModels: [], workbuddyCheckins: [], redactWords: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

test("every part an icon names moves, within 450ms, never easing in", async () => {
  const css = await fs.readFile(path.join(assets, "navmotion.css"), "utf8");
  const html = await fs.readFile(path.join(assets, "index.html"), "utf8");
  const icons = await fs.readFile(path.join(assets, "navicons.js"), "utf8");
  // the page icons and Settings' gear (the sidebar's other marks, a pin
  // or a chevron, don't play)
  const marks = [...html.matchAll(/<svg class="nav-ic"[\s\S]*?<\/svg>/g), ...html.matchAll(/<svg\b[^>]*>(?:(?!<\/svg>)[\s\S])*class="st-g"[\s\S]*?<\/svg>/g)].map((m) => m[0]);
  assert.ok(marks.length >= 10, `${marks.length} page icons and the gear`);
  const named = new Set();
  for (const m of marks.join("").matchAll(/<(?:path|g|circle|rect)\b[^>]*\bclass="([^"]+)"/g)) for (const c of m[1].split(/\s+/)) named.add(c);
  const subs = icons.slice(icons.indexOf("window.NAV_SUB_IC"));
  for (const m of subs.matchAll(/\["([\w -]*)", "M/g)) for (const c of m[1].split(/\s+/).filter(Boolean)) named.add(c);
  named.delete("nav-ic");
  assert.ok(named.size > 60, `the icons' parts: ${[...named]}`);
  // a class only marking a part to be drawn, or one of a family whose rule
  // is the family's, needs no rule of its own
  const shared = new Set(["dr", "a-sig", "a-head", "gw-pk"]);
  for (const c of named) if (!shared.has(c)) assert.match(css, new RegExp(`\\.${c}\\b[^{]*\\{`), `navmotion.css has a rule for .${c}`);
  const frames = new Set([...css.matchAll(/@keyframes ([\w-]+)/g)].map((m) => m[1]));
  const ms = (v) => (v.endsWith("ms") ? parseFloat(v) : parseFloat(v) * 1000);
  for (const [, body] of css.matchAll(/\{([^{}]*)\}/g)) for (const [, decl] of body.matchAll(/animation:\s*([^;]+)/g)) for (const one of decl.split(",")) {
    const words = one.trim().split(/\s+/);
    if (words[0] === "none") continue;
    assert.ok(frames.has(words[0]), `@keyframes ${words[0]} is in navmotion.css`);
    const times = words.filter((w) => /^[\d.]+m?s$/.test(w)).map(ms);
    assert.ok(times.length >= 1 && times[0] + (times[1] || 0) <= 450, `${one.trim()}: done within 450ms`);
    assert.ok(!words.some((w) => /^ease-in$|^ease-in-out$/.test(w)), `${one.trim()}: no browser ease-in`);
  }
  for (const [, body] of css.matchAll(/animation-delay:\s*([\d.]+ms)/g)) assert.ok(parseFloat(body) <= 300, `a delay of ${body}`);
});

// every icon in the sidebar acts something out on hover, and one added
// later does too: a page's icon, and each row of every sub-list, glyph or
// agent logo, is drawn in parts and at least one of them has an animation
// (Agents' This computer and Other computers sat still, the owner noticed)
test("every icon in the sidebar has a part that moves", async () => {
  const css = await fs.readFile(path.join(assets, "navmotion.css"), "utf8");
  const html = await fs.readFile(path.join(assets, "index.html"), "utf8");
  const icons = await fs.readFile(path.join(assets, "navicons.js"), "utf8");
  const moves = (cls) => cls.split(/\s+/).filter(Boolean).some((c) => new RegExp(`\\.${c}\\b[^{]*\\{[^}]*\\banimation:`).test(css));
  const still = [];
  const pages = [...html.matchAll(/<button[^>]*data-view="([\w-]+)"[^>]*>\s*<svg class="nav-ic"([\s\S]*?)<\/svg>/g)];
  assert.ok(pages.length >= 8, `the page icons: ${pages.length}`);
  for (const [, v, body] of pages) {
    const classes = [...body.matchAll(/\bclass="([^"]+)"/g)].map((m) => m[1]);
    // a page icon may play as a whole, its svg's rule naming the view
    if (!classes.some(moves) && !new RegExp(`data-view="${v}"\\][^{]*\\{[^}]*\\banimation:`).test(css)) still.push(`page ${v}`);
  }
  const at = icons.indexOf("window.NAV_SUB_IC = {"), end = icons.indexOf("\n};", at);
  const subs = Function(`return ${icons.slice(icons.indexOf("{", at), end + 2)}`)();
  let n = 0;
  for (const [view, rows] of Object.entries(subs)) for (const [row, ic] of Object.entries(rows)) {
    n++;
    const parts = Array.isArray(ic) ? ic : ic?.parts;
    if (!Array.isArray(parts)) { still.push(`${view}.${row}: not drawn in parts`); continue; }
    if (!parts.some(([cls]) => moves(cls))) still.push(`${view}.${row}: no part moves`);
  }
  assert.ok(n > 30, `the sub-list rows: ${n}`);
  assert.deepEqual(still, [], "every sidebar icon plays on hover");
});

// a row's icon at rest: nothing on it plays or is moved, what shows only in
// play is hidden, a drawn line is whole
const atRest = (ic) => {
  const off = [];
  if (ic.classList.contains("nav-play")) off.push("still .nav-play");
  // a colour easing back after the hover is a transition, not the play
  if (ic.getAnimations({ subtree: true }).some((a) => a.animationName)) off.push("still animating");
  for (const e of [ic, ...ic.querySelectorAll("*")]) {
    const cs = getComputedStyle(e), name = e.getAttribute("class") || e.tagName;
    if (cs.transform !== "none") off.push(`${name} moved: ${cs.transform}`);
    if (e.getAttribute("opacity") === "0" ? cs.opacity !== "0" : e !== ic && cs.opacity !== "1") off.push(`${name} opacity ${cs.opacity}`);
    if (e.hasAttribute("pathLength") && e.getAttribute("opacity") !== "0" && cs.strokeDasharray !== "none") off.push(`${name} dashed ${cs.strokeDasharray}`);
  }
  return off;
};

// the three drawings wherever they are, each part as [class, path or rect,
// shown at rest]: the sidebar's (index.html), the sub-list's (navicons.js)
// and the Library's part bars' (its client.js)
async function drawings() {
  const read = (f) => fs.readFile(path.join(assets, f), "utf8");
  const literal = (src, from, end) => Function(`return ${src.slice(src.indexOf("{", src.indexOf(from)), src.indexOf(end, src.indexOf(from)) + end.length - 1)}`)();
  const html = await read("index.html");
  const page = (v) => {
    const [, svg] = html.match(new RegExp(`data-view="${v}"[^>]*>\\s*(<svg class="nav-ic"[\\s\\S]*?</svg>)`));
    return { svg, stroke: Number(svg.match(/stroke-width="([\d.]+)"/)[1]) };
  };
  const drawn = (box, stroke, parts) => ({ stroke, svg: `<svg viewBox="${box}" fill="none" stroke="currentColor" stroke-width="${stroke}" stroke-linecap="round" stroke-linejoin="round">${parts.map(([c, d, shown]) => `<path class="${c}" d="${d}"${shown === 0 ? ' opacity="0"' : ""}/>`).join("")}</svg>` });
  const subs = literal(await read("navicons.js"), "window.NAV_SUB_IC = {", "\n};");
  const parts = literal(await read("plugins/library/client.js"), "const PART_IC = {", "\n  };");
  const usage = subs.usage.sessions;
  return {
    book: { "the sidebar": page("library"), "the Library's part bar": drawn(...parts.library) },
    window: { "the sidebar": page("artifacts") },
    bubble: { "the sidebar": page("sessions"), "Usage › Sessions": drawn("0 0 16 16", usage.stroke || 1.4, Array.isArray(usage) ? usage : usage.parts) },
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  // at 16px a drawing is read by its outline: kolapapa2021 on X took the
  // Library, open along its spine, Artifacts, its < > filled in by their
  // own lines, and Sessions, its tail a step in from its box, for broken
  test(`${engine}: the Library is a book, Artifacts a window with < >, Sessions a bubble`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await browser.newPage();
    const css = await fs.readFile(path.join(assets, "navmotion.css"), "utf8");
    // measured in the drawing's own units, with its line's width
    const measure = async ({ svg }) => {
      await page.setContent(`<style>${css}</style>${svg}`);
      return page.evaluate(() => {
        const svg = document.querySelector("svg");
        const box = (e) => { const b = e.getBBox(); return { l: b.x, t: b.y, r: b.x + b.width, b: b.y + b.height }; };
        const all = [...svg.querySelectorAll("path, rect")];
        const rest = all.filter((e) => e.getAttribute("opacity") !== "0");
        const outer = rest.map(box).reduce((a, b) => ({ l: Math.min(a.l, b.l), t: Math.min(a.t, b.t), r: Math.max(a.r, b.r), b: Math.max(a.b, b.b) }));
        // how much of the left edge, the round corners left out, has a line on it
        const at = (x, y) => { const p = svg.createSVGPoint(); p.x = x; p.y = y; return rest.some((e) => e.isPointInStroke(p)); };
        const edge = (from, to) => { let n = 0; for (let i = 0; i <= 40; i++) n += at(outer.l, outer.t + (outer.b - outer.t) * (from + (to - from) * i / 40)); return n / 41; };
        // where each part is furthest out while it plays
        svg.classList.add("nav-play");
        const played = {};
        for (const e of svg.querySelectorAll(".ar-l, .ar-r")) {
          const a = e.getAnimations()[0];
          a.pause();
          a.currentTime = a.effect.getComputedTiming().duration / 2;
          played[e.getAttribute("class")] = new DOMMatrix(getComputedStyle(e).transform).e;
        }
        return { outer, spine: edge(0.2, 0.8), tail: edge(0.2, 1), played, parts: Object.fromEntries(all.map((e) => [e.getAttribute("class") || e.tagName, box(e)])) };
      });
    };
    const near = (a, b) => Math.abs(a - b) < 0.05;
    const { book, window: win, bubble } = await drawings();
    for (const [where, ic] of Object.entries(book)) await t.test(`the Library in ${where}`, async () => {
      const m = await measure(ic);
      assert.equal(m.spine, 1, `${where}: the book is closed along its spine`);
      for (const leaf of ["l-pg", "l-pg l-pg2"]) {
        const p = m.parts[leaf];
        assert.ok(near(p.l, m.outer.l) && near(p.r, m.outer.r) && near(p.t, m.outer.t), `${where}: a page turns from the spine, over the cover: ${JSON.stringify([p, m.outer])}`);
      }
    });
    for (const [where, ic] of Object.entries(win)) await t.test(`Artifacts in ${where}`, async () => {
      const m = await measure(ic), { rect: frame, "ar-l": left, "ar-r": right, "ar-s": slash } = m.parts, line = ic.stroke;
      for (const [side, b] of [["<", left], [">", right]]) assert.ok(b.b - b.t > 2 * line && b.r - b.l > line, `${where}: ${side} is open, not a solid wedge: ${JSON.stringify(b)}`);
      assert.ok(slash.l >= left.l && slash.r <= right.r && slash.t >= left.t && slash.b <= left.b, `${where}: the slash lands between them: ${JSON.stringify(slash)}`);
      assert.ok(m.played["ar-l"] < 0 && m.played["ar-r"] > 0, `${where}: they part: ${JSON.stringify(m.played)}`);
      assert.ok(left.l + m.played["ar-l"] - line > frame.l && right.r + m.played["ar-r"] + line < frame.r, `${where}: parted, they keep off the frame`);
    });
    for (const [where, ic] of Object.entries(bubble)) await t.test(`Sessions in ${where}`, async () => {
      const m = await measure(ic);
      assert.equal(m.tail, 1, `${where}: the bubble's left edge runs down to its tail's tip in one line`);
    });
  });

  test(`${engine}: a sidebar row's icon plays once on hover and comes to rest`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
    for (const lang of langs) {
      await t.test(lang, async () => {
        const context = await browser.newContext({ viewport: { width: 1100, height: 900 } });
        t.after(() => context.close());
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        let played = 0;
        for (const view of ["library", "usage", "plugins", "settings"]) {
          await page.goto(`http://magpie.test/?view=${view}`);
          await page.waitForSelector(`body.side-nav .nav-sub[data-view="${view}"]:not(.leaving) > .nav-s + .nav-s`);
          await page.mouse.move(40, 880);
          await page.waitForTimeout(500); // the list's own unrolling
          if (view === "library") {
            // the bot: a head with two eyes, an antenna and its ball
            const bot = await page.$eval('#nav > button[data-view="agents"] > .nav-ic', (s) => [s.querySelectorAll(".a-eye").length, !!s.querySelector(".a-head rect"), !!s.querySelector("circle.a-ball"), s.innerHTML.includes("M4 6l4 4-4 4")]);
            assert.deepEqual(bot, [2, true, true, false], "Agents is a bot, not a prompt");
          }
          // each row by its place. The list is drawn anew whenever a count or
          // an icon comes in late, new rows for the old, so a new one is
          // marked as it lands; drawn anew here once, as a busy machine does
          const rows = await page.evaluate((all) => {
            const mark = () => [...document.querySelectorAll(all)].filter((b) => b.querySelector(":scope > :is(svg, .nav-s-ic)") && b.getClientRects().length).map((b, i) => (b.dataset.motionTest = `${i}`));
            window.motionMarks = new MutationObserver(mark);
            window.motionMarks.observe(document.querySelector("header"), { childList: true, subtree: true });
            const at = mark();
            navSubsAt = "";
            navSubs();
            return at;
          }, `.nav-sub[data-view="${view}"]:not(.leaving) > .nav-s, #nav > button[data-view], #prefs`);
          // a part's animation starting is its icon's play: noted as it
          // starts, since a play can be over before a poll comes round
          await page.evaluate(() => {
            window.motionPlayed = new Set();
            if (!window.motionHeard) document.addEventListener("animationstart", (e) => {
              const row = e.animationName.startsWith("nm-") && e.target.closest("[data-motion-test]");
              if (row && e.target.closest(".nav-play")) window.motionPlayed.add(row.dataset.motionTest);
            }, true);
            window.motionHeard = true;
          });
          for (const n of rows) {
            const row = `[data-motion-test="${n}"]`;
            await page.hover(row, { position: { x: 8, y: 6 } });
            await page.waitForFunction((k) => window.motionPlayed.has(k), n);
            played++;
          }
          // off the rows, and each comes to rest
          await page.mouse.move(700, 880);
          for (const n of rows) {
            const ic = `[data-motion-test="${n}"] > :is(svg, .nav-s-ic)`;
            await page.waitForFunction((s) => !document.querySelector(s).classList.contains("nav-play"), ic, { timeout: 2000 });
            const off = await page.$eval(ic, atRest);
            assert.deepEqual(off, [], `${view} row ${n} (${await page.$eval(`[data-motion-test="${n}"]`, (b) => b.dataset.seg || b.dataset.set || b.dataset.view || b.id)}) at rest`);
          }
          await page.evaluate(() => { window.motionMarks.disconnect(); for (const b of document.querySelectorAll("[data-motion-test]")) delete b.dataset.motionTest; });
        }
        assert.ok(played >= 30, `${played} icons played`);

        // hovered again after it is done, a row plays again; moved about
        // inside it, it doesn't start over
        const gear = "#prefs > svg";
        await page.mouse.move(700, 880);
        await page.$eval(gear, (s) => {
          window.gearPlays = 0;
          new MutationObserver(() => { if (s.classList.contains("nav-play") && !s.dataset.was) window.gearPlays++; s.dataset.was = s.classList.contains("nav-play") ? "1" : ""; }).observe(s, { attributes: true, attributeFilter: ["class"] });
        });
        await page.hover("#prefs", { position: { x: 8, y: 6 } });
        await page.hover("#prefs", { position: { x: 30, y: 8 } });
        await page.hover("#prefs", { position: { x: 10, y: 9 } });
        await page.waitForFunction((s) => !document.querySelector(s).classList.contains("nav-play") && window.gearPlays === 1, gear, { timeout: 2000 });
        await page.mouse.move(700, 880);
        await page.hover("#prefs", { position: { x: 8, y: 6 } });
        await page.waitForFunction(() => window.gearPlays === 2, null, { timeout: 2000 });
        await page.waitForFunction((s) => !document.querySelector(s).classList.contains("nav-play"), gear, { timeout: 2000 });

        // Settings' Reduce motion: nothing plays
        await page.mouse.move(700, 880);
        await page.evaluate(() => window.holdStill(true));
        await page.hover("#prefs", { position: { x: 8, y: 6 } });
        await page.waitForTimeout(150);
        assert.deepEqual(await page.$eval(gear, atRest), [], "Settings' Reduce motion: the gear stays still");
        await page.evaluate(() => window.holdStill(false));
        assert.deepEqual(errors, []);
      });
    }
  });

  // the system's reduced motion, and Settings' Reduce motion turned on
  // before the sidebar's motion loads (as it is when magpie starts with it)
  for (const [mode, still] of [["the system's reduced motion", { reducedMotion: "reduce" }], ["Settings' Reduce motion from the start", null]]) {
    test(`${engine}: with ${mode} nothing plays`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const context = await browser.newContext({ viewport: { width: 1100, height: 900 }, ...still });
      t.after(() => context.close());
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", serve("en"));
      await page.goto("http://magpie.test/?view=settings");
      await page.waitForSelector('body.side-nav .nav-sub[data-view="settings"]:not(.leaving) > .nav-s + .nav-s');
      if (!still) {
        assert.equal(await page.evaluate(() => document.documentElement.classList.contains("navlamp")), false, "the motion isn't in yet");
        await page.evaluate(() => window.holdStill(true));
      }
      await page.mouse.move(40, 880);
      await page.waitForFunction(() => document.documentElement.classList.contains("navlamp"));
      await page.waitForFunction(() => [...document.styleSheets].some((s) => /navmotion\.css$/.test(s.href || "")));
      for (const row of ['#nav > button[data-view="routing"]', ".nav-sub > .nav-s:nth-of-type(2)", "#prefs"]) {
        await page.hover(row, { position: { x: 8, y: 6 } });
        await page.waitForTimeout(120);
        assert.deepEqual(await page.$eval(`${row} > :is(svg, .nav-s-ic)`, atRest), [], `${row} stays still`);
      }
    });
  }
}
