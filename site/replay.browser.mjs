// The contributors replay's camera in the reader's hands, in real browsers
// (Chromium and WebKit): the wheel zooms about the cursor over the box (a
// wheel still scrolling the page past it goes on scrolling it), a middle
// or left drag pans and is never a click, a found face is centred in the
// reader's view, and a double-click or 0 gives the camera back (at once
// with reduced motion, through a short glide without).
// Not a *.test.mjs, so CI's `node --test site/*.test.mjs` (no browsers
// there) leaves it out; run it by hand where Playwright is on NODE_PATH:
//   node site/replay.browser.mjs [screenshot-dir]
// The replay's data is made up here (900 people with no pictures, 90
// releases), so it needs no build of the wall and reaches no network.
import { createServer } from "node:http";
import { readFile, mkdir } from "node:fs/promises";
import { createRequire } from "node:module";
import assert from "node:assert/strict";

const { chromium, webkit } = createRequire(import.meta.url)("playwright");
const pub = new URL("./public/", import.meta.url);
const shots = process.argv[2];
if (shots) await mkdir(shots, { recursive: true });

const N = 900, V = 90;
// p5 is among the first faces, drawn large (?s=96); p55 and p895 are of the
// small ones (?s=48), p895 of the outermost ring
const AV = [5, 55, 895];
const replay = JSON.stringify({
  t0: 1750000000,
  v: Array.from({ length: V }, (_, i) => `0.1.${i + 1}`),
  t: Array.from({ length: V }, (_, i) => i * 600),
  p: Array.from({ length: N }, (_, i) => [`Person ${i}`, AV.includes(i) ? `https://avatars.githubusercontent.com/p${i}?s=96` : "", `p${i}`]),
  e: Array.from({ length: V }, (_, vi) => [vi, ...Array.from({ length: 10 }, (_, k) => vi * 10 + k), ...(vi > 3 ? [(vi * 7) % (vi * 10)] : [])]),
});
const AV_SVG = `<svg xmlns="http://www.w3.org/2000/svg" width="240" height="240"><rect width="240" height="240" fill="#4f46e5"/><circle cx="120" cy="120" r="80" fill="#ffffff"/></svg>`;

const types = { html: "text/html; charset=utf-8", js: "text/javascript", css: "text/css", json: "application/json", svg: "image/svg+xml", png: "image/png", txt: "text/plain" };
const server = createServer(async (req, res) => {
  let p = decodeURIComponent(new URL(req.url, "http://x").pathname).replace(/^\/+/, "");
  if (p === "contributors/replay.json") { res.writeHead(200, { "content-type": types.json }); res.end(replay); return; }
  if (!/\.\w+$/.test(p)) p += ".html";
  try {
    const body = await readFile(new URL(p, pub));
    res.writeHead(200, { "content-type": types[p.split(".").pop()] || "application/octet-stream" });
    res.end(body);
  } catch {
    res.writeHead(404);
    res.end();
  }
});
await new Promise((ok) => server.listen(0, "127.0.0.1", ok));
const base = `http://127.0.0.1:${server.address().port}`;

const ID = "p5"; // by the eye, at the bird's edge
const near = (a, b, d = 1.5) => Math.abs(a.x - b.x) <= d && Math.abs(a.y - b.y) <= d;
let fails = 0, runs = 0;

for (const [ename, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  const browser = await engine.launch();
  for (const motion of ["reduce", "no-preference"]) {
    const name = `${ename} ${motion}`;
    runs++;
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, reducedMotion: motion });
    const page = await ctx.newPage();
    const errors = [];
    const avatarReqs = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    await page.route("https://avatars.githubusercontent.com/**", (route) => {
      avatarReqs.push(route.request().url());
      return route.fulfill({ status: 200, contentType: "image/svg+xml", body: AV_SVG });
    });
    const frames = () => page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(ok)))));
    // each avatar asked for, "p5 96"
    const asked = () => avatarReqs.map((u) => u.replace(/^.*\/(p\d+)\?s=(\d+)$/, "$1 $2"));
    // the found face's place on the stage, once the camera has come to rest
    const where = async () => {
      let a = null;
      for (let k = 0; k < 40; k++) {
        await frames();
        const b = await page.evaluate(() => window.magpieBird.where());
        if (a && b && near(a, b, .05)) return b;
        a = b;
        await page.waitForTimeout(30);
      }
      return a;
    };
    const box = () => page.locator("#replay .rp-stage").boundingBox();
    const view = () => page.evaluate(() => window.magpieBird.view());
    const layerTf = () => page.$eval("#replay canvas.rp-layer", (c) => c.style.transform);
    try {
      await page.goto(base + "/docs/contributors", { waitUntil: "load" });
      await page.waitForFunction(() => window.magpieBird && !document.getElementById("replay").hidden);
      // every face is asked for as the bird starts, the outermost ring's too,
      // and at the size it is drawn (chen on Discord: the ring stayed letters)
      await page.locator("#replay .rp-stage").scrollIntoViewIfNeeded();
      for (let k = 0; k < 60 && asked().length < AV.length; k++) await page.waitForTimeout(50);
      assert.deepEqual(asked().sort(), ["p5 96", "p55 48", "p895 48"], `asked for within three seconds of the start: ${asked().join(", ") || "none"}`);
      await page.evaluate((id) => window.magpieBird.show(id), ID);
      await page.waitForFunction(() => { const w = window.magpieBird.where(); return w && w.at > 0; });
      let st = await box();
      const f0 = await where();
      assert.ok(f0.x > 0 && f0.y > 0 && f0.x < st.width && f0.y < st.height, `the face isn't on the stage: ${JSON.stringify([f0, st])}`);

      // on the page a wheel beside the box scrolls the page and leaves the bird alone
      const settle = async () => { for (let y = -1, k = 0; k < 40; k++) { const z = await page.evaluate(() => scrollY); if (z === y) break; y = z; await page.waitForTimeout(80); } };
      await settle();
      st = await box();
      await page.mouse.move(Math.max(4, st.x - 40), st.y + st.height / 2);
      let y0 = await page.evaluate(() => scrollY);
      await page.mouse.wheel(0, 120);
      await page.waitForFunction((y) => scrollY !== y, y0, { timeout: 2000 }).catch(() => {});
      let y1 = await page.evaluate(() => scrollY);
      assert.ok(y1 > y0, `a wheel beside the box didn't scroll the page: ${y0} -> ${y1}`);
      // the same scroll going on over the box keeps scrolling the page
      st = await box();
      await page.mouse.move(st.x + st.width / 2, st.y + st.height / 2);
      y0 = await page.evaluate(() => scrollY);
      await page.mouse.wheel(0, 120);
      await page.waitForFunction((y) => scrollY !== y, y0, { timeout: 2000 }).catch(() => {});
      y1 = await page.evaluate(() => scrollY);
      assert.ok(y1 > y0, `a page scroll passing over the box stopped: ${y0} -> ${y1}`);
      assert.ok(!(await view()).own, "a page scroll passing over the box zoomed the bird");
      // once the page is still, a plain wheel over the box zooms about the cursor
      await page.evaluate(() => document.querySelector("#replay .rp-stage").scrollIntoView({ block: "center", behavior: "instant" }));
      await settle();
      await page.waitForTimeout(500);
      st = await box();
      const fs = await where();
      const ps = { x: fs.x - 60, y: fs.y - 40 };
      await page.mouse.move(st.x + ps.x, st.y + ps.y);
      y0 = await page.evaluate(() => scrollY);
      await page.mouse.wheel(0, -100);
      const fw = await where();
      assert.ok(Math.hypot(fw.x - ps.x, fw.y - ps.y) > Math.hypot(fs.x - ps.x, fs.y - ps.y) * 1.1, `a wheel over the box didn't zoom: ${JSON.stringify([fs, fw])}`);
      assert.equal(await page.evaluate(() => scrollY), y0, "a wheel over the box scrolled the page");
      await page.keyboard.press("0");
      await page.waitForTimeout(motion === "reduce" ? 0 : 400);
      assert.ok(near(await where(), fs), "0 didn't give the camera back after the wheel");
      y1 = await page.evaluate(() => scrollY);
      // ctrl and the wheel zoom it there, and 0 gives the camera back
      st = await box();
      const p0 = { x: f0.x - 60, y: f0.y - 40 };
      await page.mouse.move(st.x + p0.x, st.y + p0.y);
      await page.keyboard.down("Control");
      await page.mouse.wheel(0, -40);
      await page.keyboard.up("Control");
      const fz = await where();
      assert.ok(Math.hypot(fz.x - p0.x, fz.y - p0.y) > Math.hypot(f0.x - p0.x, f0.y - p0.y) * 1.1, `ctrl and the wheel didn't zoom: ${JSON.stringify([f0, fz])}`);
      assert.equal(await page.evaluate(() => scrollY), y1, "ctrl and the wheel scrolled the page");
      await page.keyboard.press("0");
      await page.waitForTimeout(motion === "reduce" ? 0 : 400);
      assert.ok(near(await where(), f0), "0 didn't give the camera back on the page");

      // the full window: the wheel zooms about the cursor
      await page.click("#replay .rp-full");
      await page.waitForTimeout(400);
      st = await box();
      const f1 = await where();
      const v1 = await view();
      assert.equal(v1.own, false);
      const p = { x: f1.x - 120, y: f1.y - 80 };
      await page.mouse.move(st.x + p.x, st.y + p.y);
      // At default fitted zoom (~14px/face), only the small avatars load — no ?s=240 HD fetches yet.
      assert.ok(!avatarReqs.some((u) => u.includes("s=240")), `HD avatars loaded before zoom: ${JSON.stringify(avatarReqs)}`);
      // a small pinch (ctrl+wheel): the layer itself scales about the cursor,
      // by its transform alone (under the 2% that redraws it)
      const tf0 = await layerTf();
      await page.keyboard.down("Control");
      await page.mouse.wheel(0, -1.5);
      await page.keyboard.up("Control");
      await frames();
      const tf1 = await layerTf();
      const [a0, a1] = [tf0, tf1].map((t) => { const m = t.match(/translate3d\(([-\d.]+)px, ([-\d.]+)px, 0px?\) scale\(([\d.]+)\)/); return m && { x: +m[1], y: +m[2], z: +m[3] }; });
      assert.ok(a0 && a1, `the layer has no transform: ${tf0} / ${tf1}`);
      const lp = { x: (p.x - a0.x) / a0.z, y: (p.y - a0.y) / a0.z };
      assert.ok(a1.z / a0.z > 1.005 && a1.z / a0.z < 1.02 && near({ x: a1.x + a1.z * lp.x, y: a1.y + a1.z * lp.y }, p, 1), `the layer didn't scale about the cursor: ${JSON.stringify({ tf0, tf1, p })}`);
      await page.waitForTimeout(250);
      await page.keyboard.press("0");
      assert.ok(near(await where(), f1), "0 didn't give the camera back after the small turn");
      await page.mouse.wheel(0, -100);
      const f2 = await where();
      const k = Math.hypot(f2.x - p.x, f2.y - p.y) / Math.hypot(f1.x - p.x, f1.y - p.y);
      const cross = ((f1.x - p.x) * (f2.y - p.y) - (f1.y - p.y) * (f2.x - p.x)) / Math.hypot(f1.x - p.x, f1.y - p.y);
      assert.ok(k > 1.1 && Math.abs(cross) < 2, `not a zoom about the cursor: ${JSON.stringify({ f1, f2, p, k, cross })}`);
      for (let n = 0; n < 4; n++) await page.mouse.wheel(0, -100);
      const f3 = await where();
      const k3 = Math.hypot(f3.x - p.x, f3.y - p.y) / Math.hypot(f1.x - p.x, f1.y - p.y);
      assert.ok(k3 > 1.6, `five wheels zoomed only ${k3}x`);
      if (shots) await page.screenshot({ path: `${shots}/${ename}-${motion}-zoomed.png` });
      // Zoomed past SPRITE (48px), visible faces upgrade on demand to ?s=240 HD portraits (chen on Discord, B4)
      await page.mouse.move(st.x + f3.x, st.y + f3.y);
      await page.keyboard.down("Control");
      for (let k = 0; k < 6; k++) await page.mouse.wheel(0, -120);
      await page.keyboard.up("Control");
      await page.waitForTimeout(300);
      assert.ok(avatarReqs.some((u) => u.includes("s=240")), `zoomed-in face did not request ?s=240 HD avatar: ${JSON.stringify(avatarReqs)}`);
      // Return to f3 zoom level for the subsequent pan checks
      await page.evaluate((id) => window.magpieBird.show(id), ID);
      await where();
      await page.mouse.move(st.x + p.x, st.y + p.y);
      for (let k = 0; k < 5; k++) await page.mouse.wheel(0, -120);
      const f3b = await where();
      assert.ok(f3b, "re-zoomed f3 missing");
      f3.x = f3b.x; f3.y = f3b.y;

      // two-finger trackpad slide (smooth pixel deltaX/deltaY without ctrl)
      // pans freely in 2D without changing zoom (chen on Discord, 2026-12-21-B4)
      await page.waitForTimeout(320); // past wheel zoomLock
      const vBeforePan = await view();
      await page.mouse.wheel(30, 20);
      await page.mouse.wheel(0, 18);
      const fPan = await where();
      const vAfterPan = await view();
      assert.ok(Math.abs(vAfterPan.s / vBeforePan.s - 1) < 0.01, `trackpad two-finger slide zoomed instead of panning: ${JSON.stringify([vBeforePan, vAfterPan])}`);
      assert.ok(near(fPan, { x: f3.x - 30, y: f3.y - 38 }, 2.5), `trackpad two-finger slide didn't pan 2D: ${JSON.stringify([f3, fPan])}`);

      // a middle drag pans by the hand's own distance
      await page.mouse.move(st.x + p.x, st.y + p.y);
      await page.mouse.down({ button: "middle" });
      await page.mouse.move(st.x + p.x + 60, st.y + p.y + 40, { steps: 6 });
      await page.mouse.up({ button: "middle" });
      const f4 = await where();
      assert.ok(near(f4, { x: fPan.x + 60, y: fPan.y + 40 }), `a middle drag didn't pan: ${JSON.stringify([fPan, f4])}`);

      // a left drag from the face pans too, and is not a click on it
      const h0 = await page.evaluate(() => location.hash);
      await page.mouse.move(st.x + f4.x, st.y + f4.y);
      await page.mouse.down();
      await page.mouse.move(st.x + f4.x - 50, st.y + f4.y + 30, { steps: 6 });
      await page.mouse.up();
      const f5 = await where();
      assert.ok(near(f5, { x: f4.x - 50, y: f4.y + 30 }), `a left drag didn't pan: ${JSON.stringify([f4, f5])}`);
      await page.waitForTimeout(50);
      assert.equal(await page.evaluate(() => location.hash), h0, "a drag counted as a click on the face");

      // a found face is centred in the reader's view, at their zoom
      await page.mouse.move(st.x + f5.x, st.y + f5.y);
      await page.mouse.down({ button: "middle" });
      await page.mouse.move(st.x + st.width - 80, st.y + st.height - 80, { steps: 8 });
      await page.mouse.up({ button: "middle" });
      const f6 = await where(), v6 = await view();
      const mid = { x: st.width / 2, y: st.height / 2 + 12 };
      await page.evaluate((id) => window.magpieBird.show(id), ID);
      await page.waitForTimeout(motion === "reduce" ? 0 : 400);
      const f7 = await where(), v7 = await view();
      assert.ok(v7.own && Math.abs(v7.s / v6.s - 1) < .01, `the reader's zoom wasn't kept: ${JSON.stringify([v6, v7])}`);
      assert.ok(Math.hypot(f7.x - mid.x, f7.y - mid.y) < Math.max(20, Math.hypot(f6.x - mid.x, f6.y - mid.y) - 50), `the found face wasn't brought to the middle: ${JSON.stringify({ f6, f7, mid })}`);
      assert.ok(f7.x > 0 && f7.y > 0 && f7.x < st.width && f7.y < st.height, `the found face is off the stage: ${JSON.stringify(f7)}`);

      // a click on the face still goes to its row, and a double-click there
      // gives the camera back to the fitted bird
      await page.mouse.click(st.x + f7.x, st.y + f7.y);
      await page.waitForFunction((id) => location.hash === "#" + id, ID, { timeout: 2000 });
      const t0 = Date.now();
      await page.mouse.dblclick(st.x + f7.x, st.y + f7.y);
      if (motion === "reduce") await frames();
      else await page.waitForFunction((f) => { const w = window.magpieBird.where(); return w && Math.abs(w.x - f.x) <= 1.5 && Math.abs(w.y - f.y) <= 1.5; }, f1, { timeout: 1500 });
      const took = Date.now() - t0;
      assert.ok(near(await where(), f1), `a double-click didn't give the camera back: ${JSON.stringify([f1, await where()])}`);
      const vb = await view();
      assert.ok(!vb.own && Math.abs(vb.s / v1.s - 1) < .01, `not the fitted bird after a double-click: ${JSON.stringify([v1, vb])}`);
      if (shots) await page.screenshot({ path: `${shots}/${ename}-${motion}-back.png` });

      // 0 does the same in the full window; Esc leaves it
      await page.mouse.move(st.x + p.x, st.y + p.y);
      await page.mouse.wheel(0, -200);
      assert.ok(!near(await where(), f1), "the wheel didn't zoom again");
      await page.keyboard.press("0");
      await page.waitForTimeout(motion === "reduce" ? 0 : 400);
      assert.ok(near(await where(), f1), "0 didn't give the camera back");
      // while it plays, the reader's view holds (the bird grows, the camera
      // stays), and playing it again from the end gives the camera back
      if (motion !== "reduce") {
        await page.click("#replay .rp-play");
        await page.waitForTimeout(300);
        await page.mouse.move(st.x + st.width / 2, st.y + st.height / 2);
        await page.mouse.wheel(0, -100);
        await frames();
        const a = await view();
        await page.waitForTimeout(800);
        const b = await view();
        assert.ok(a.own && b.own && a.s === b.s && a.x === b.x && a.y === b.y, `the camera followed the bird: ${JSON.stringify([a, b])}`);
        await page.click("#replay .rp-play"); // pause
        await page.$eval("#replay .rp-hist", (el) => el.focus());
        await page.keyboard.press("End");
        await page.click("#replay .rp-play"); // from the start again
        await frames();
        assert.equal((await view()).own, false, "playing again didn't give the camera back");
      }
      await page.keyboard.press("Escape");
      assert.equal(await page.evaluate(() => document.getElementById("replay").classList.contains("rp-big")), false, "Esc didn't leave the full window");
      assert.equal(errors.length, 0, errors.join("\n"));
      console.log(`ok ${name} (double-click back in ${took}ms)`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message}`);
      if (shots) await page.screenshot({ path: `${shots}/${ename}-${motion}-fail.png` }).catch(() => {});
    }
    await ctx.close();
  }
  await browser.close();
}
server.close();
console.log(`${runs - fails}/${runs} ok`);
process.exit(fails ? 1 : 0);
