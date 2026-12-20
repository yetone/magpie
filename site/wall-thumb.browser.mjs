// The contributors page's scroll bar thumb stays under the pointer while it
// is dragged (chen on Discord: 右侧的竖直滚动条拖动时不跟手). The wall is a
// virtualized list whose height is estimated until rows are measured; when
// rows measured during a drag grew or shrank the page, the thumb drifted
// off the pointer. Held, the page keeps its height and no row is anchored;
// let go, the list's own height comes back below the screen, the rows on
// it unmoved. Chromium drags a real (classic, styled) scroll bar thumb;
// WebKit tells the page nothing of a press on its scroll bar, so there the
// drag is the scrolls it makes. A wheel scroll still anchors the rows on
// screen. zh, en; 1280 and 390 wide. Not a *.test.mjs (no browsers in CI):
//   node site/wall-thumb.browser.mjs [screenshot-dir]
// WALL_JS names an older public/wall.js to see it fail.
import { createServer } from "node:http";
import { readFile, mkdir } from "node:fs/promises";
import { createRequire } from "node:module";
import assert from "node:assert/strict";
import { renderWallHead, wallData } from "./credits.mjs";

const { chromium, webkit } = createRequire(import.meta.url)("playwright");
const pub = new URL("./public/", import.meta.url);
const shots = process.argv[2];
if (shots) await mkdir(shots, { recursive: true });

// 3,000 people whose rows are taller or shorter than the wall's estimate:
// some changes have long lines that wrap, so measuring rows moves the page
let seed = 7;
const rnd = () => ((seed = (seed * 1103515245 + 12345) % 2147483648) / 2147483648);
const people = Array.from({ length: 3000 }, (_, i) => {
  const n = 1 + Math.floor(rnd() * rnd() * 14);
  const what = Array.from({ length: n }, (_, j) => (j % 3 === 0 ? "a change that says a lot about what it fixed and why, ".repeat(1 + Math.floor(rnd() * 4)) : "a fix") + ` ${i}.${j}`);
  return { name: `Person ${i}`, github: `person${i}`, releases: [{ v: "0.1." + (100 + (i % 50)), what }] };
});
const data = { people };
const wallJson = Buffer.from(JSON.stringify(wallData(data)));
const heads = Object.fromEntries(["en", "zh"].map((l) => [l, renderWallHead(data, l)]));
const wallJs = process.env.WALL_JS ? await readFile(process.env.WALL_JS) : null;

const types = { html: "text/html; charset=utf-8", js: "text/javascript; charset=utf-8", css: "text/css; charset=utf-8", json: "application/json", svg: "image/svg+xml", png: "image/png" };
const server = createServer(async (req, res) => {
  const u = new URL(req.url, "http://x");
  let p = decodeURIComponent(u.pathname).replace(/^\/+/, "");
  if (p === "contributors/wall.json") { res.writeHead(200, { "content-type": types.json }); res.end(wallJson); return; }
  if (p === "wall.js" && wallJs) { res.writeHead(200, { "content-type": types.js }); res.end(wallJs); return; }
  if (!/\.\w+$/.test(p)) p += ".html";
  try {
    let body = await readFile(new URL(p, pub));
    const m = p.match(/^docs\/(?:(zh)\/)?contributors\.html$/);
    if (m) body = String(body).replace(/<div id="wall">[\s\S]*?<\/div>/, () => `<div id="wall">${heads[m[1] || "en"]}</div>`);
    res.writeHead(200, { "content-type": types[p.split(".").pop()] || "application/octet-stream" });
    res.end(body);
  } catch {
    res.writeHead(404);
    res.end();
  }
});
await new Promise((ok) => server.listen(0, "127.0.0.1", ok));
const base = `http://127.0.0.1:${server.address().port}`;

const state = (page) => page.evaluate(() => ({ y: scrollY, sh: document.documentElement.scrollHeight, ch: document.documentElement.clientHeight }));
// the first row on screen under the sticky bar, and where it is
const topRow = (page) => page.evaluate(() => {
  const pad = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0;
  for (const tr of document.querySelectorAll("table.cw tbody tr")) {
    const r = tr.getBoundingClientRect();
    if (r.bottom > pad + 1) return { id: tr.id, top: Math.round(r.top) };
  }
  return null;
});

let fails = 0, runs = 0;
for (const [ename, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  // headless Chromium hides scroll bars unless asked
  const browser = await engine.launch(ename === "chromium" ? { ignoreDefaultArgs: ["--hide-scrollbars"] } : {});
  for (const width of [1280, 390]) for (const [lang, dir] of [["zh", "/docs/zh/"], ["en", "/docs/"]]) {
    const name = `${ename} ${width} ${lang}`;
    runs++;
    const ctx = await browser.newContext({ viewport: { width, height: 800 }, colorScheme: lang === "zh" ? "dark" : "light" });
    const page = await ctx.newPage();
    try {
      await page.goto(base + dir + "contributors", { waitUntil: "load" });
      await page.waitForSelector(".cw-virt");
      // a classic scroll bar Chromium draws and lets a mouse drag (headless
      // has overlay ones, which a mouse can't take)
      await page.addStyleTag({ content: "::-webkit-scrollbar{width:14px;background:#ddd}::-webkit-scrollbar-thumb{background:#777;min-height:24px}" });
      await page.waitForTimeout(300);
      const s0 = await state(page);
      assert.ok(s0.sh > 100000, `the wall is only ${s0.sh}px`);
      const drift = [];
      if (ename === "chromium") {
        const cw = await page.evaluate(() => document.documentElement.clientWidth);
        assert.ok(cw < width, "no classic scroll bar to drag");
        // where the thumb's middle is drawn, from the scroll position
        const thumbAt = (s) => { const th = Math.max(24, s.ch * s.ch / s.sh); return th / 2 + (s.y / (s.sh - s.ch)) * (s.ch - th); };
        const x = cw + 7, y0 = thumbAt(s0);
        await page.mouse.move(x, y0);
        await page.mouse.down();
        // a sweep down a third of the track, including a 350ms mid-drag pause
        // while still holding the thumb (B19-4: must not drop height lock),
        // then slowly, half a pixel at a time, as a hand looking for a name does
        const path = [...Array.from({ length: 12 }, (_, i) => y0 + (s0.ch / 3) * (i + 1) / 12), ...Array.from({ length: 40 }, (_, i) => y0 + s0.ch / 3 + (i + 1) / 2)];
        for (const [i, py] of path.entries()) {
          await page.mouse.move(x, py);
          await page.waitForTimeout(i === 12 ? 350 : 32);
          const s = await state(page);
          drift.push({ i, sh: s.sh - s0.sh, at: +(thumbAt(s) - py).toFixed(1) });
        }
        const before = await topRow(page);
        await page.mouse.up();
        await page.waitForTimeout(100);
        // let go: the list's own height, below the screen; the rows on it stay
        assert.deepEqual(await topRow(page), before, `${name}: the rows moved when the thumb was let go`);
      } else {
        // WebKit (and macOS overlay scrollbar): wheel first to reveal bar,
        // then drag immediately (<100ms) with a 350ms pause mid-drag
        await page.mouse.move(width / 2, 300);
        await page.mouse.wheel(0, 40);
        await page.waitForTimeout(60);
        const sw = await state(page);
        for (let i = 1; i <= 30; i++) {
          await page.evaluate((f) => scrollTo(0, Math.round(f * (document.documentElement.scrollHeight - innerHeight))), i / 31);
          await page.waitForTimeout(i === 15 ? 350 : 40);
          const s = await state(page);
          drift.push({ i, sh: s.sh - sw.sh, at: 0 });
        }
        const before = await topRow(page);
        await page.mouse.move(width / 2 + 12, 312);
        await page.waitForTimeout(100);
        assert.deepEqual(await topRow(page), before, `${name}: the rows moved when the scrolling stopped`);
      }
      // a few pixels of rounding over 400,000; the thumb within 3px of the pointer
      const moved = drift.filter((d) => Math.abs(d.sh) > 8 || Math.abs(d.at) > 3);
      assert.equal(moved.length, 0, `${name}: the page's height changed under the held thumb, or the thumb left the pointer: ${JSON.stringify(moved.slice(0, 6))}`);
      if (shots) await page.screenshot({ path: `${shots}/thumb-${ename}-${width}-${lang}.png` });

      // a wheel scrolling up through rows not yet measured keeps the row on screen still
      await page.evaluate(() => scrollTo(0, Math.round(document.documentElement.scrollHeight * 0.6)));
      await page.waitForTimeout(500);
      const anchored = await topRow(page);
      await page.mouse.move(width / 2, 400);
      for (let i = 0; i < 3; i++) { await page.mouse.wheel(0, -120); await page.waitForTimeout(60); }
      await page.waitForTimeout(500);
      const after = await page.evaluate((id) => { const e = document.getElementById(id); return e ? Math.round(e.getBoundingClientRect().top) : null; }, anchored.id);
      // the row moved by the wheel's 360px, not by rows measured above it
      assert.ok(after !== null && Math.abs(after - anchored.top - 360) <= 2, `${name}: the wheel moved the row on screen by ${after === null ? "?" : after - anchored.top}px, not 360`);
      console.log(`ok   ${name}`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message.split("\n").slice(0, 8).join("\n")}`);
    }
    await ctx.close();
  }
  await browser.close();
}
server.close();
console.log(`${runs - fails}/${runs} passed`);
process.exit(fails ? 1 : 0);
