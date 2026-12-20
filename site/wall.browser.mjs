// The contributors page's virtualized table, finder, row links and replay
// in real browsers: Chromium and WebKit, each language, 1280 and 390 wide,
// and with script off (?all=1 full static fallback too). Not a *.test.mjs,
// so CI's `node --test site/*.test.mjs` (no browsers there) leaves it out;
// run it by hand where Playwright is on NODE_PATH, after
// `node site/credits-cli.mjs wall` has built public/contributors.json (or
// with WALL_JSON naming such a file, and REPLAY_JSON the replay's
// public/contributors/replay.json):
//   node site/wall.browser.mjs [screenshot-dir]
// The server puts each language's lean head (renderWallHead) into #wall by
// default and full static table (renderWall) on ?all=1, plus wall.json and
// c/<id>.json, matching worker.js withWall + credits-cli.mjs in production.
import { createServer } from "node:http";
import { readFile, mkdir } from "node:fs/promises";
import { createRequire } from "node:module";
import assert from "node:assert/strict";
import { renderWall, renderWallHead, wallData, cards } from "./credits.mjs";

const { chromium, webkit } = createRequire(import.meta.url)("playwright");
const pub = new URL("./public/", import.meta.url);
const shots = process.argv[2];
if (shots) await mkdir(shots, { recursive: true });
const data = JSON.parse(await readFile(process.env.WALL_JSON || new URL("contributors.json", pub), "utf8"));
const replay = await readFile(process.env.REPLAY_JSON || new URL("contributors/replay.json", pub)).catch(() => null);
if (!replay) console.log("no replay.json: the replay's checks are left out");
const replayObj = replay ? JSON.parse(replay.toString("utf8")) : null;
const times = replayObj ? Object.fromEntries(replayObj.v.map((v, i) => [v, replayObj.t0 + replayObj.t[i] * 60])) : {};
const heads = Object.fromEntries(["en", "zh", "ja"].map((l) => [l, renderWallHead(data, l)]));
const fulls = Object.fromEntries(["en", "zh", "ja"].map((l) => [l, renderWall(data, l)]));
const wd = wallData(data);
const wallJson = Buffer.from(JSON.stringify(wd));
const cardMap = new Map(cards(data.people, times, data.plugins).map((c) => [c.id, JSON.stringify(c)]));

// Find a contributor deeply down the list (lijiho96940561 or the row that claims it)
const rowEntry = wd.r.find((r) => r[0] === "lijiho96940561" || r[8].split(" ").includes("lijiho96940561")) || wd.r[Math.floor(wd.r.length * 0.5)];
const ROW = rowEntry[0];
const ROW_ALIAS = rowEntry[8].split(" ").includes("lijiho96940561") ? "lijiho96940561" : ROW;

const types = { html: "text/html; charset=utf-8", js: "text/javascript; charset=utf-8", css: "text/css; charset=utf-8", json: "application/json", svg: "image/svg+xml", png: "image/png", txt: "text/plain" };
const server = createServer(async (req, res) => {
  const u = new URL(req.url, "http://x");
  let p = decodeURIComponent(u.pathname).replace(/^\/+/, "");
  if (p === "contributors/replay.json" && replay) { res.writeHead(200, { "content-type": types.json }); res.end(replay); return; }
  if (p === "contributors/wall.json") { res.writeHead(200, { "content-type": types.json }); res.end(wallJson); return; }
  const cm = p.match(/^contributors\/c\/([^/]+)\.json$/);
  if (cm && cardMap.has(cm[1])) { res.writeHead(200, { "content-type": types.json }); res.end(cardMap.get(cm[1])); return; }
  if (!/\.\w+$/.test(p)) p += ".html";
  try {
    let body = await readFile(new URL(p, pub));
    const m = p.match(/^docs\/(?:(zh|ja)\/)?contributors\.html$/);
    if (m) {
      const lang = m[1] || "en";
      const table = u.searchParams.get("all") === "1" ? fulls[lang] : heads[lang];
      body = String(body).replace(/<div id="wall">[\s\S]*?<\/div>/, () => `<div id="wall">${table}</div>`);
    }
    res.writeHead(200, { "content-type": types[p.split(".").pop()] || "application/octet-stream" });
    res.end(body);
  } catch {
    res.writeHead(404);
    res.end();
  }
});
await new Promise((ok) => server.listen(0, "127.0.0.1", ok));
const base = `http://127.0.0.1:${server.address().port}`;

const langs = { en: ["/docs/", "1 person", "Find a name"], zh: ["/docs/zh/", "1 人", "查找名字"], ja: ["/docs/ja/", "1 人", "名前で探す"] };
let fails = 0, runs = 0;

const visible = (page, sel) => page.$eval(sel, (el) => {
  const r = el.getBoundingClientRect();
  const pad = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0;
  return { top: r.top, bottom: r.bottom, pad, h: innerHeight };
});

for (const [ename, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  const browser = await engine.launch();
  for (const width of [1280, 390]) {
    for (const [lang, [dir, one, ph]] of Object.entries(langs)) {
      const name = `${ename} ${width} ${lang}`;
      runs++;
      // zh in dark, ja with reduced motion (the found face's glow is steady)
      const ctx = await browser.newContext({ viewport: { width, height: 800 }, colorScheme: lang === "zh" ? "dark" : "light", reducedMotion: lang === "ja" ? "reduce" : "no-preference" });
      const page = await ctx.newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(String(e)));
      try {
        // a link to the row (or its claimed alias) lands on it, under the sticky bar, highlighted
        await page.goto(base + dir + "contributors#" + ROW_ALIAS, { waitUntil: "load" });
        await page.waitForSelector(".cw-virt");
        await page.waitForFunction((id) => location.hash === "#" + id && !!document.getElementById(id), ROW);
        await page.waitForTimeout(100);
        let r = await visible(page, "#" + ROW);
        assert.ok(r.top >= r.pad - 2 && r.top < r.h / 2, `the linked row isn't in view: ${JSON.stringify(r)}`);
        assert.equal(await page.$eval("#" + ROW, (el) => el.matches(":target")), true, "not the target");
        const bg = await page.$eval(`#${ROW} > td`, (td) => getComputedStyle(td).backgroundColor);
        const plain = await page.$eval("table.cw tbody tr:not(:target) > td", (td) => getComputedStyle(td).backgroundColor);
        assert.notEqual(bg, plain, "the linked row isn't highlighted");
        if (shots) await page.screenshot({ path: `${shots}/${ename}-${width}-${lang}-anchor.png` });

        // virtualized DOM budget: >2000 total contributors, but only the visible window is in DOM
        const input = page.locator("#cw-q");
        assert.equal(await input.isVisible(), true, "the field is hidden");
        assert.equal(await input.getAttribute("placeholder"), ph);
        const total = Number(await page.locator(".cw-wrap").getAttribute("data-total"));
        assert.ok(total > 2000, `only ${total} total rows`);
        const mounted = await page.locator("table.cw tbody tr").count();
        assert.ok(mounted > 0 && mounted < 80, `expected virtualized window, got ${mounted} mounted rows`);
        const domNodes = await page.evaluate(() => document.getElementsByTagName("*").length);
        assert.ok(domNodes < 2500, `DOM node budget blown: ${domNodes}`);
        assert.equal(await page.locator(".cw-n").textContent(), "");
        const fb = await input.boundingBox();
        assert.ok(fb.x >= 0 && fb.x + fb.width <= width, `field off screen: ${JSON.stringify(fb)}`);

        // typing the alias/name leaves that row, and says how many
        await page.evaluate(() => scrollTo({ top: document.querySelector("#list").offsetTop - 84, behavior: "instant" }));
        await input.fill(ROW_ALIAS);
        const shown = await page.locator("table.cw tbody tr:visible").evaluateAll((rs) => rs.map((el) => el.id));
        assert.deepEqual(shown, [ROW]);
        assert.equal(await page.locator(".cw-n").textContent(), one);
        assert.equal(await page.$eval(`#${ROW} > td`, (td) => getComputedStyle(td).borderBottomWidth), "0px");
        // any case, a leading @
        await input.fill("@" + ROW_ALIAS.toUpperCase());
        assert.deepEqual(await page.locator("table.cw tbody tr:visible").evaluateAll((rs) => rs.map((el) => el.id)), [ROW]);
        assert.ok((await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)) <= 0, "the page scrolls sideways");
        if (shots) await page.screenshot({ path: `${shots}/${ename}-${width}-${lang}-find.png` });
        // nobody: the table goes, the count says 0
        await input.fill("zzqqxx-nobody");
        assert.equal(await page.locator(".cw-wrap").isVisible(), false);
        assert.match(await page.locator(".cw-n").textContent(), /^0\b/);
        // Escape gives the whole virtualized list back
        await page.keyboard.press("Escape");
        assert.equal(await input.inputValue(), "");
        assert.equal(await page.locator(".cw-wrap").isVisible(), true);
        // lazy <details> expands on demand from /contributors/c/<id>.json
        await page.evaluate(() => scrollTo({ top: document.querySelector("#list").offsetTop - 84, behavior: "instant" }));
        await page.waitForTimeout(100);
        const det = page.locator("table.cw tbody tr details").first();
        await det.locator("summary").click();
        await page.waitForFunction(() => document.querySelectorAll("table.cw tbody tr details[open] ul li").length > 0);
        await det.locator("summary").click();
        // scrolling to the bottom mounts the last row with no bottom border
        await page.evaluate(() => scrollTo({ top: document.documentElement.scrollHeight, behavior: "instant" }));
        await page.waitForFunction(() => !!document.querySelector(".cw-list tr.cw-last"));
        assert.equal(await page.$eval(".cw-list tr.cw-last > td", (td) => getComputedStyle(td).borderBottomWidth), "0px");

        // scrollbar-thumb style upward scroll (no wheel/touch/key gesture) is
        // never fought by window.scrollBy and keeps visible rows mounted
        const dragCheck = await page.evaluate(async () => {
          const sh = document.documentElement.scrollHeight;
          scrollTo({ top: Math.round(sh * 0.65), behavior: "instant" });
          await new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok)));
          let maxFight = 0;
          for (let i = 0; i < 4; i++) {
            const want = Math.max(0, scrollY - 350);
            scrollTo({ top: want, behavior: "instant" });
            await new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok)));
            maxFight = Math.max(maxFight, Math.abs(scrollY - want));
          }
          const vis = [...document.querySelectorAll(".cw-list tbody tr")].some((tr) => {
            const r = tr.getBoundingClientRect();
            return r.bottom > 0 && r.top < innerHeight;
          });
          return { maxFight, vis };
        });
        assert.equal(dragCheck.maxFight, 0, `scrollbar drag fought by ${dragCheck.maxFight}px`);
        assert.equal(dragCheck.vis, true, "no rows mounted in viewport after scrollbar drag");

        // a link to a row the filter hid brings the list back and lands on it
        await input.fill("zzqqxx-nobody");
        await page.evaluate(() => { location.hash = ""; });
        await page.evaluate((id) => { location.hash = id; }, ROW);
        await page.waitForFunction((id) => !!document.getElementById(id), ROW);
        r = await visible(page, "#" + ROW);
        assert.ok(r.top >= r.pad - 2 && r.top < r.h / 2, `the hidden row wasn't brought into view: ${JSON.stringify(r)}`);
        assert.equal(await input.inputValue(), "");

        // the replay fills the browser window and gives the page back as it was
        if (replay) {
          await page.waitForSelector("#replay .rp-full");
          await page.evaluate(() => scrollTo({ top: document.getElementById("replay").offsetTop - 120, behavior: "instant" }));
          const before = await page.evaluate(() => ({ y: scrollY, h: document.getElementById("replay").getBoundingClientRect().height, top: document.getElementById("list").getBoundingClientRect().top }));
          await page.click("#replay .rp-full");
          await page.waitForTimeout(400);
          const big = await page.evaluate(() => {
            const b = document.getElementById("replay").getBoundingClientRect(), st = document.querySelector("#replay .rp-stage"), bar = document.querySelector("#replay .rp-bar").getBoundingClientRect();
            return { x: b.left, y: b.top, w: b.width, h: b.height, vw: innerWidth, vh: innerHeight, cv: st.querySelector("canvas").width / Math.min(2, devicePixelRatio || 1), sw: st.clientWidth, barBottom: bar.bottom, pressed: document.querySelector("#replay .rp-full").getAttribute("aria-pressed"), list: document.getElementById("list").getBoundingClientRect().top, sy: scrollY, ov: getComputedStyle(document.documentElement).overflow };
          });
          assert.ok(Math.abs(big.x) < 1 && Math.abs(big.y) < 1 && Math.abs(big.w - big.vw) < 1 && Math.abs(big.h - big.vh) < 1, `not the whole window: ${JSON.stringify(big)}`);
          assert.ok(Math.abs(big.barBottom - big.vh) < 1, `the bar isn't at the bottom: ${JSON.stringify(big)}`);
          assert.ok(Math.abs(big.cv - big.sw) < 2, `the picture wasn't drawn at the new size: ${JSON.stringify(big)}`);
          assert.equal(big.pressed, "true");
          assert.equal(big.ov, "hidden", "the page behind still scrolls");
          assert.ok(Math.abs(big.sy - before.y) < 1 && Math.abs(big.list - before.top) < 1, `the page behind moved: ${JSON.stringify([before, big])}`);
          if (shots) await page.screenshot({ path: `${shots}/${ename}-${width}-${lang}-full.png` });
          await page.keyboard.press("Escape");
          const back = await page.evaluate(() => ({ y: scrollY, h: document.getElementById("replay").getBoundingClientRect().height, big: document.getElementById("replay").classList.contains("rp-big"), focus: document.activeElement.className, top: document.getElementById("list").getBoundingClientRect().top }));
          assert.ok(!back.big && Math.abs(back.h - before.h) < 1 && Math.abs(back.y - before.y) < 1 && Math.abs(back.top - before.top) < 1, `not given back as it was: ${JSON.stringify([before, back])}`);
          assert.match(back.focus, /rp-full/);
        }

        // a row the search narrowed to has "In the bird": the replay jumps to
        // the bird and that face glows blue, with its name beside it
        if (replay) {
          const who = replayObj.p.find((p) => p[2] === ROW);
          // pixels of the find colour (docs.css --find) on the stage, near a
          // place on it and away from it: read from a screenshot, since the
          // pictures make the canvases unreadable
          const blue = async (at) => {
            const box = await page.locator("#replay .rp-stage").boundingBox();
            const png = (await page.screenshot({ clip: box })).toString("base64");
            return page.evaluate(async ([png, at]) => {
              const im = new Image();
              im.src = "data:image/png;base64," + png;
              await im.decode();
              const cv = document.createElement("canvas");
              cv.width = im.naturalWidth; cv.height = im.naturalHeight;
              const g = cv.getContext("2d");
              g.drawImage(im, 0, 0);
              const k = cv.width / document.querySelector("#replay .rp-stage").clientWidth;
              const want = getComputedStyle(document.documentElement).getPropertyValue("--find").trim().match(/[0-9a-f]{2}/gi).map((h) => parseInt(h, 16));
              const { data } = g.getImageData(0, 0, cv.width, cv.height);
              let near = 0, far = 0;
              for (let y = 0; y < cv.height; y++) for (let x = 0; x < cv.width; x++) {
                const i = (y * cv.width + x) * 4;
                if (Math.abs(data[i] - want[0]) + Math.abs(data[i + 1] - want[1]) + Math.abs(data[i + 2] - want[2]) > 60) continue;
                if (at && Math.hypot(x / k - at.x, y / k - at.y) < 40) near++; else far++;
              }
              return { near, far };
            }, [png, at]);
          };
          await page.evaluate(() => scrollTo({ top: document.querySelector("#list").offsetTop - 84, behavior: "instant" }));
          await input.fill(ROW_ALIAS);
          await page.waitForSelector(`[id="${ROW}"] .cw-bird`);
          await page.click(`[id="${ROW}"] .cw-bird`);
          await page.waitForFunction(() => { const w = window.magpieBird.where(); return w && w.at > 0; });
          await page.waitForTimeout(lang === "ja" ? 300 : 2500);
          const stage = await page.$eval("#replay .rp-stage", (el) => { const b = el.getBoundingClientRect(); return { left: b.left, top: b.top, bottom: b.bottom, h: innerHeight }; });
          assert.ok(stage.top >= -1 && stage.bottom <= stage.h + 1, `the bird isn't in view: ${JSON.stringify(stage)}`);
          const at = await page.evaluate(() => window.magpieBird.where());
          if (shots) await page.screenshot({ path: `${shots}/${ename}-${width}-${lang}-bird.png` });
          let g = await blue(at);
          assert.ok(g.near > 20 && g.near > 5 * g.far, `the face doesn't glow where it is: ${JSON.stringify([at, g])}`);
          assert.equal(await page.locator("#replay .rp-tip.on b").textContent(), who[0]);
          // a click on the stage's empty space lets it go
          await page.mouse.click(stage.left + 6, stage.top + 6);
          await page.waitForTimeout(100);
          g = await blue(at);
          assert.ok(g.near < 5 && !(await page.evaluate(() => window.magpieBird.where())), `still glowing: ${JSON.stringify(g)}`);
          // a click on the found row's empty space shows it again
          await page.evaluate((id) => document.getElementById(id).scrollIntoView({ block: "center", behavior: "instant" }), ROW);
          const tb = await page.locator(`[id="${ROW}"] > td`).first().boundingBox();
          await page.mouse.click(tb.x + tb.width - 4, tb.y + tb.height - 4);
          await page.waitForFunction(() => { const w = window.magpieBird.where(); return w && w.at > 0; });
          await page.waitForTimeout(300);
          g = await blue(await page.evaluate(() => window.magpieBird.where()));
          assert.ok(g.near > 20, `a click on the row's empty space didn't show it: ${JSON.stringify(g)}`);
          await input.fill("");
        }

        // another case lands on the row's own id
        await page.goto(base + dir + "contributors#" + ROW.toUpperCase(), { waitUntil: "load" });
        await page.waitForFunction((id) => location.hash === "#" + id, ROW);
        assert.equal(errors.length, 0, errors.join("\n"));
      } catch (e) {
        fails++;
        console.log(`FAIL ${name}: ${e.message}`);
      }
      await ctx.close();

      // no script: lean page shows top rows + link to ?all=1, and ?all=1 holds the whole list
      runs++;
      const off = await browser.newContext({ viewport: { width, height: 800 }, javaScriptEnabled: false });
      const p2 = await off.newPage();
      try {
        await p2.goto(base + dir + "contributors", { waitUntil: "load" });
        assert.equal(await p2.locator(".cw-find").isVisible(), false, "the field shows without script");
        assert.equal(await p2.locator("table.cw tbody tr:visible").count(), 30, "lean SSR rows missing without script");
        assert.equal(await p2.locator(".cw-all a").getAttribute("href"), "?all=1");
        await p2.goto(base + dir + "contributors?all=1#" + ROW, { waitUntil: "load" });
        assert.equal(await p2.locator(".cw-find").isVisible(), false, "the field shows on ?all=1 without script");
        assert.ok((await p2.locator("table.cw tbody tr:visible").count()) > 2000, "rows missing on ?all=1 without script");
        const r = await visible(p2, "#" + ROW);
        assert.ok(r.top >= 0 && r.top < r.h, `the linked row isn't in view on ?all=1 without script: ${JSON.stringify(r)}`);
        if (shots) await p2.screenshot({ path: `${shots}/${ename}-${width}-${lang}-noscript.png` });
      } catch (e) {
        fails++;
        console.log(`FAIL ${name} no script: ${e.message}`);
      }
      await off.close();
    }
  }
  await browser.close();
}
server.close();
console.log(`${runs - fails}/${runs} ok`);
process.exit(fails ? 1 : 0);
