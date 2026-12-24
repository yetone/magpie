// Run with Node's test runner and Playwright on the module path; see README.md.
// While a field is typed in, an editor's fields are held where the reader
// left them (modalPin; modal-field-holds.test.cjs), and a scroll that isn't
// the reader's is put back. The reader's own must never be: a field typed
// in, the fields wheeled, then a press at once or a while later lands on the
// control under the pointer, and the fields stay where they were wheeled to.
// Also where the frame after the wheel takes 900ms, past the 600ms a wheel
// has (WebKitGTK drawing a long editor on Linux, a busy machine): the
// wheel's scroll is heard only then, and it was put back. view-slow-frames
// is the pages' own.
// The Mac's WebKit also brought the focused field back to the middle at a
// later layout, a pointer passing over a row enough for it: wheeled away from
// it to look at the rows above, the fields jumped back down. They stay now,
// till the reader types. The jump is also made by hand here, at rest and
// just after a wheel, since an engine makes it only at times. A trackpad's
// coast, scrolls with no wheel after the first, runs to its end.
// Every language, the window's size and a phone's browser, Chromium and
// WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

// MAGPIE_GUI_ASSETS: an older assets folder, to see the test fail on it
const assets = path.resolve(process.env.MAGPIE_GUI_ASSETS || path.resolve(__dirname, "../assets"));
const copilot = {
  id: "copilot", name: "Copilot", icon: "githubcopilot", chat: "", responses: "", anthropic: "", catalog: "", host: "github.com",
  models: [{ id: "gpt-5", name: "GPT-5", on: true }, { id: "claude-sonnet-4.5", name: "Claude Sonnet 4.5", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "copilot", agentName: "Copilot", user: "octo", plan: "PRO", logins: [{ user: "octo", plan: "PRO", active: true, on: true }] },
  proxy: "http://10.0.20.1:7890", takesLimitRestOff: true, takesPassErrors: true,
};
const serve = (lang, web) => async (route) => {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${web}};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
  if (url.pathname === "/api/providers") return json({ providers: [copilot], presets: [], excluded: [], gateway: { running: true, window: true } });
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
};
const sizes = [[false, 655, 500], [true, 390, 500]];
const langs = (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",");
const SLOW_MS = 900;

for (const [engine, browserType] of [["chromium", chromium], ["webkit", webkit]]) {
  if (process.env.BROWSER && process.env.BROWSER !== engine) continue;
  test(engine + ": a press after the reader's own scroll lands on what is under the pointer", { timeout: 1800000 }, async (t) => {
    const browser = await browserType.launch();
    t.after(() => browser.close());
    for (const [web, width, height] of sizes) for (const lang of langs) await t.test(`${lang} ${web ? "web " : ""}${width}x${height}`, async () => {
      const context = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(30000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.message); });
      // the frame after a wheel is slow: the page's own listeners (at
      // capture) have heard the wheel, its scroll is heard after the block
      await page.addInitScript((ms) => {
        window.__wheels = 0;
        // __lateBy: the page is told of a wheel that much after its scroll
        const add = EventTarget.prototype.addEventListener;
        EventTarget.prototype.addEventListener = function (type, fn, o) {
          const on = this || window;
          if (type !== "wheel" || (on !== window && on.id !== "modal")) return add.call(on, type, fn, o);
          return add.call(on, type, (e) => (window.__lateBy ? setTimeout(() => fn.call(on, e), window.__lateBy) : fn.call(on, e)), o);
        };
        add.call(window, "wheel", () => {
          window.__wheels++;
          if (!window.__slow) return;
          const t0 = performance.now();
          while (performance.now() - t0 < ms);
        }, { passive: true });
      }, SLOW_MS);
      await page.route("**/*", serve(lang, web));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Copilot" }).first().click();
      const body = page.locator("#modal .editor .ebody");
      const adv = page.locator("#modal .editor details.advanced");
      const summary = adv.locator(":scope > summary");
      const field = page.locator("#modal input.proxy-url");
      await body.waitFor();
      // where the reader sees Advanced's row: its middle. A line that comes in
      // above it late moves the scroll and not what they look at
      const place = () => summary.evaluate((s) => { const r = s.getBoundingClientRect(); return r.top + r.height / 2; });
      const seenAt = (y) => page.waitForFunction((y) => {
        const r = document.querySelector("#modal details.advanced > summary").getBoundingClientRect();
        return Math.abs(r.top + r.height / 2 - y) <= 1;
      }, y, { timeout: 5000 });
      const still = async () => {
        for (let last = NaN, same = 0; same < 3;) {
          const y = await body.evaluate((b) => b.scrollTop + b.scrollHeight / 1e6);
          same = y === last ? same + 1 : 0;
          last = y;
          await page.waitForTimeout(80);
        }
      };
      const bb = await body.boundingBox();
      const wheel = async (x, y, dy) => {
        const n = await page.evaluate(() => window.__wheels);
        await page.mouse.move(x, y);
        await page.mouse.wheel(0, dy);
        await page.waitForFunction((n) => window.__wheels > n, n);
      };
      const mid = bb.x + bb.width / 2;
      // Advanced open, the proxy field typed in at the foot
      const typedIn = async (at) => {
        if (!(await adv.evaluate((d) => d.open))) {
          for (let i = 0; i < 20 && !(await summary.evaluate((s) => { const r = s.getBoundingClientRect(), b = s.closest(".ebody").getBoundingClientRect(); return r.top >= b.top && r.bottom <= b.bottom; })); i++) { await wheel(mid, bb.y + bb.height / 2, 80); await still(); }
          await summary.click();
          await page.waitForFunction(() => document.querySelector("#modal details.advanced").open);
          await still();
        }
        for (let i = 0; i < 40; i++) {
          const f = await field.boundingBox(), up = f.y < bb.y + 8;
          if (!up && f.y + f.height < bb.y + bb.height - 8) break;
          await wheel(mid, bb.y + bb.height / 2, up ? -80 : 80);
          await still();
        }
        const f = await field.boundingBox();
        assert.ok(f.y > bb.y && f.y + f.height < bb.y + bb.height, `${at}: the field is in sight`);
        await page.mouse.click(f.x + f.width - 10, f.y + f.height / 2);
        // no End to put the caret last: on a Mac it scrolls, and WebKit's page
        // is not told of its first frames, 12 to 31px, till the next wheel
        await page.keyboard.type("1");
        await page.waitForTimeout(900); // the press's own time over
        await still();
      };

      for (const slow of [false, true]) for (const wait of [0, 1100]) {
        const at = `${slow ? "a slow frame" : "a quick one"}, pressed ${wait ? wait + "ms later" : "at once"}`;
        await typedIn(at);

        // the reader wheels Advanced's row under the pointer and presses it
        const s = await summary.boundingBox();
        const to = Math.round(bb.y + bb.height * 0.6), by = Math.round(to - (s.y + s.height / 2));
        const from = await body.evaluate((b) => b.scrollTop);
        assert.ok(by > 60 && from > by, `${at}: there is a way to wheel (${by} of ${from})`);
        await page.evaluate((on) => { window.__slow = on; }, slow);
        await wheel(s.x + 10, to, -by); // its name: a note may stand after it
        await page.evaluate(() => { window.__slow = false; });
        await seenAt(to).catch(async () => assert.fail(`${at}: the wheel's scroll stood: Advanced wheeled down by ${by} to ${to}, seen at ${await place()}`));
        if (wait) await page.waitForTimeout(wait);
        assert.ok(Math.abs(await place() - to) <= 1, `${at}: the fields stayed where they were wheeled to: Advanced at ${to}, seen at ${await place()}`);
        assert.equal(await page.evaluate(() => document.activeElement?.matches("input.proxy-url")), true, `${at}: the field is still typed in`);
        await page.mouse.down();
        await page.mouse.up();
        await page.waitForFunction(() => !document.querySelector("#modal details.advanced").open, null, { timeout: 5000 })
          .catch(() => assert.fail(`${at}: the press landed on Advanced's row, under the pointer`));
        await still();
      }

      const center = () => field.evaluate((f) => {
        const b = f.closest(".ebody"), r = f.getBoundingClientRect(), o = b.getBoundingClientRect();
        b.scrollTop += r.top + r.height / 2 - (o.top + b.clientTop + b.clientHeight / 2);
      });
      const inSight = () => field.evaluate((f) => { const r = f.getBoundingClientRect(), o = f.closest(".ebody").getBoundingClientRect(); return r.top >= o.top - 1 && r.bottom <= o.bottom + 1; });
      const away = async (at) => {
        await typedIn(at);
        const s = await summary.boundingBox();
        const to = Math.round(bb.y + bb.height * 0.6), by = Math.round(to - (s.y + s.height / 2));
        await wheel(mid, to, -by);
        await seenAt(to);
        assert.equal(await inSight(), false, `${at}: the field is out of sight`);
        return to;
      };
      const stays = async (at, y) => {
        await page.waitForTimeout(400);
        assert.ok(Math.abs(await place() - y) <= 1, `${at}: the fields stayed where they were wheeled to: Advanced at ${y}, seen at ${await place()}`);
      };

      // looked at from afar: the pointer passes over the rows and the head
      let y = await away("the pointer over the rows");
      await page.waitForTimeout(1100);
      const sw = await page.locator("#modal .pswitch").first().boundingBox();
      await page.mouse.move(sw.x + sw.width / 2, sw.y + sw.height / 2, { steps: 6 });
      await stays("the pointer over the rows", y);
      await center();
      await stays("brought back at rest", y);
      // typed in again, the field comes into sight and stays there
      await page.keyboard.type("2");
      if (!(await inSight())) await center(); // the engine's own reveal, where it makes none
      await page.waitForTimeout(400);
      assert.equal(await inSight(), true, "typed in again: the field came back into sight");

      y = await away("just after a wheel");
      await page.waitForTimeout(120);
      await center();
      await stays("brought back just after a wheel", y);

      // the same in every language: once a size
      const once = lang === langs[0];

      // a browser may scroll before it tells the page of the wheel: heard at
      // rest, with the field in sight and out of it, the scroll is put back
      // and the wheel gives it back; a scroll by code from before a wheel is
      // not the wheel's. The pointer is there already: WebKit's own to the
      // middle, at its move, takes a wheel of the same frame with it
      const top = () => body.evaluate((b) => b.scrollTop);
      for (const sight of once ? ["in sight", "out of sight"] : []) {
        const at = `a wheel heard after its scroll, the field ${sight}`;
        await (sight === "in sight" ? typedIn(at) : away(at));
        await page.mouse.move(mid, bb.y + bb.height / 2);
        await page.waitForTimeout(1100);
        let was = await top();
        assert.ok(was > 100, `${at}: there is a way to wheel (${was})`);
        await body.evaluate((b) => { b.scrollTop -= 50; });
        await page.waitForTimeout(200);
        assert.equal(await top(), was, `${at}: a scroll by code is put back`);
        for (const by of [20, 40]) {
          await page.evaluate(() => { window.__lateBy = 60; });
          await page.mouse.wheel(0, -by);
          await page.waitForTimeout(400);
          await page.evaluate(() => { window.__lateBy = 0; });
          assert.ok(Math.abs(await top() - (was - by)) <= 1, `${at}: the wheel's scroll stood, from ${was} to ${was - by}, went to ${await top()}`);
          await page.waitForTimeout(1100);
          was = await top();
        }
      }

      // a finger's drag from the field itself, its pointer canceled as it
      // starts to scroll: on past the time a press has, a rest halfway
      if (once && engine === "chromium") {
        const at = "a finger's drag from the field";
        await typedIn(at);
        const cdp = await context.newCDPSession(page), was = await top(), f = await field.boundingBox();
        assert.ok(await body.evaluate((b) => b.scrollHeight - b.clientHeight - b.scrollTop) > 130, `${at}: there is a way to drag`);
        await cdp.send("Emulation.setTouchEmulationEnabled", { enabled: true });
        let y = f.y + f.height / 2;
        const touch = (type) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x: f.x + 30, y }] });
        const drag = async (n) => { for (let i = 0; i < n; i++) { y -= 10; await touch("touchMove"); await page.waitForTimeout(40); } };
        await body.evaluate((b) => { const seen = window.__seen = [b.scrollTop]; b.addEventListener("scroll", () => seen.push(b.scrollTop)); });
        await touch("touchStart");
        await drag(6);
        await page.waitForTimeout(700);
        const half = await top();
        assert.ok(half > was + 20, `${at}: the fields went with it, from ${was}, went to ${half}`);
        await drag(6);
        await page.waitForTimeout(200);
        assert.ok(Math.abs(await top() - (half + 60)) <= 2, `${at}: they went on with it after a rest, from ${half} to ${half + 60}, went to ${await top()}`);
        const seen = await page.evaluate(() => window.__seen);
        assert.ok(seen.every((y, i) => !i || y >= seen[i - 1]), `${at}: the fields never went against it: ${seen}`);
        await touch("touchEnd");
        await still();
        assert.ok(await top() >= half + 58, `${at}: they stay where it left them, ${half + 60}, went to ${await top()}`);
        await cdp.send("Emulation.setTouchEmulationEnabled", { enabled: false });
        await cdp.detach();
      }

      // Home and End scroll from a field too on a Mac, and go all the way;
      // elsewhere they move the caret, and the fields stay
      for (const key of once ? ["End", "Home"] : []) {
        await typedIn(key);
        const [was, foot] = await body.evaluate((b) => [b.scrollTop, b.scrollHeight - b.clientHeight]);
        await page.keyboard.press(key, { delay: 90 });
        await page.waitForTimeout(1500);
        await still();
        const went = await body.evaluate((b) => b.scrollTop), want = process.platform !== "darwin" ? was : key === "End" ? foot : 0;
        assert.ok(Math.abs(went - want) <= 1, `${key} in the field: from ${was} to ${want} of ${foot}, went to ${went}`);
        await page.mouse.move(mid, bb.y + bb.height / 2);
        await page.waitForTimeout(200);
        if (went !== was) { await page.mouse.wheel(0, was - went); await still(); }
      }

      // a coast: one wheel, then the scrolls it goes on with. The page starts
      // them as it hears the wheel: a trip through this process between the two
      // can outlast the time a wheel has
      await typedIn("a coast");
      const from = await place(), room = await body.evaluate((b) => b.scrollHeight - b.clientHeight - b.scrollTop);
      await body.evaluate((b) => {
        window.__coast = new Promise((done) => b.addEventListener("wheel", () => {
          const t0 = performance.now();
          let n = 0;
          const step = () => { b.scrollTop += 2; n += 2; if (performance.now() - t0 > 1500 || n >= 90) done(n); else setTimeout(step, 30); };
          setTimeout(step, 60);
        }, { once: true, passive: true }));
      });
      await wheel(mid, bb.y + bb.height / 2, 10);
      const went = await page.evaluate(() => window.__coast);
      await page.waitForTimeout(700);
      const ran = Math.min(room, 10 + went);
      assert.ok(Math.abs(await place() - (from - ran)) <= 2, `a coast ran to its end: Advanced at ${from} up by ${ran}, seen at ${await place()}`);
      assert.deepEqual(errors, [], "page errors");
      await context.close();
    });
  });
}
