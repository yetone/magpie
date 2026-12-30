// Run with Node's test runner and Playwright on the module path; see README.md.
// magpie web's header on a phone while an update is on its way (rigentei on
// X: "正在下载… 16% · 94 KB/s" pushed Settings past an iPhone's edge).
// Whatever stands in the header, the Update pill in each of its states, a
// plugin's page at work, the Back of a settings link, every button is whole
// inside the window, touches no other and takes its tap. At work the pill is
// a ring with the percent; the pill's whole words stay its name for a screen
// reader. At 320 to 430px and at 768, in every language, light and dark, and
// in light with phonetop.js not loaded. Its number stays inside the ring up to 100%, and
// nothing moves as the speed goes from KB to MB. MAGPIE_ASSETS selects older
// assets to see it fail, BROWSER and LANGS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { loopNoticeCounts } = require("./page-loops.cjs");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",");
const WIDTHS = [320, 360, 390, 430, 768];

const base = { current: "0.1.400", latest: "0.1.401" };
const down = { ...base, state: "downloading", updating: true, total: 1e8 };
const STATES = {
  ready: { ...base, state: "ready" },
  failed: { ...base, state: "ready", error: "the swap failed" },
  "download failed": { ...base, state: "error", retry: true, error: "timed out" },
  waiting: { ...base, state: "ready", waiting: true, busy: { requests: 2 } },
  started: { ...down },
  "at 16%": { ...down, done: 16e6, speed: 94e3 },
  "at 99%": { ...down, done: 999e5, speed: 123.4e6 },
  reconnecting: { ...down, done: 5e7, step: "retry", speed: 999e3 },
  "of no known size": { ...down, total: 0, speed: 94e3 },
  verifying: { ...down, done: 1e8, step: "verify" },
  "checking the signature": { ...down, done: 1e8, step: "signature" },
  updating: { ...base, state: "ready", updating: true },
  checking: { ...base, state: "checking", updating: true },
};

function serve(lang, ctl) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"${ctl.theme || "light"}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/phonetop.js" && ctl.without) return route.fulfill({ status: 404, body: "" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: ctl.theme || "light", redact: true } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/settings") return json({ lang, theme: ctl.theme || "light", web: true });
    if (url.pathname === "/api/update") return json({ ...ctl.update });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, lang, ctl, width = 390) {
  const context = await browser.newContext({ viewport: { width, height: 780 }, deviceScaleFactor: 2, hasTouch: true, isMobile: browser.browserType().name() === "chromium", reducedMotion: ctl.moves ? "no-preference" : "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  page.errors = [];
  // a phone's header fits itself without WebKit's observer loop; above 760px
  // it is app.js' fitTop
  loopNoticeCounts(page);
  page.on("pageerror", (e) => { if (page.viewportSize().width < 761 || !/^ResizeObserver loop/.test(e.message)) page.errors.push(e.message); });
  await page.route("**/*", serve(lang, ctl));
  await page.goto("http://magpie.test/");
  await page.waitForSelector("#update", { state: "visible" });
  if (!ctl.without) await page.waitForSelector("#update .up-ring", { state: "attached" }).catch(() => {});
  await page.evaluate(() => import("/pagebusy.js"));
  return page;
}

// what else stands in the header: Back, and a plugin's page at work, whose
// pill keeps its room until it has faded out
const beside = async (page, on) => {
  await page.evaluate((on) => {
    backTo = on ? { view: "settings" } : null;
    renderBack();
    pageBusy(new Map(on ? [["x", { busy: true, shown: false, frame: document.body, entry: {} }]] : []), () => "Weather in Donaudampfschifffahrt");
  }, on);
  if (!on) await page.waitForFunction(() => document.querySelector("#pageBusy").hidden);
};

// the pill drawn for ctl.update, its opening and a settled layout behind it
async function drawn(page) {
  await page.evaluate(async () => {
    await renderUpdateBadge();
    for (const a of document.getAnimations()) if (a.effect.getComputedTiming().iterations !== Infinity) a.finish();
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
  });
}

// every control of the header, with what is wrong with where it stands
// (width: innerWidth grows with what is past the edge on a phone's Chromium)
const faults = (page, width) => page.evaluate((width) => {
  const out = [], seen = (e) => { const r = e.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(e).visibility !== "hidden"; };
  const all = [...document.querySelectorAll(".top button, .top .brand")].filter((e) => !e.closest("#nav") && e.id !== "updateHide" && seen(e));
  const box = new Map(all.map((e) => [e, e.getBoundingClientRect()])), name = (e) => e.id || e.className;
  for (const [e, r] of box) {
    if (r.left < -0.5 || r.right > width + 0.5) out.push(`${name(e)} is past the window's edge: ${r.left.toFixed(1)} to ${r.right.toFixed(1)} of ${width}`);
    for (const [o, q] of box) if (o !== e && r.left < q.right - 0.5 && q.left < r.right - 0.5 && r.top < q.bottom - 0.5 && q.top < r.bottom - 0.5) out.push(`${name(e)} is over ${name(o)}`);
    // the pill at work takes no tap (app.css .busy)
    if (e.matches("button") && getComputedStyle(e).pointerEvents !== "none") {
      const at = document.elementFromPoint((r.left + r.right) / 2, (r.top + r.bottom) / 2);
      if (!at || !e.contains(at)) out.push(`${name(e)} doesn't take its tap: ${at ? name(at) || at.tagName : "nothing"}`);
    }
  }
  if (!box.has(document.querySelector("#prefs")) && !document.body.classList.contains("side-nav")) out.push("Settings isn't there");
  if (document.documentElement.scrollWidth > width) out.push("the page scrolls sideways");
  return [...new Set(out)];
}, width);

const PHONES = WIDTHS.filter((w) => w < 761);
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the header keeps its buttons in the window", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const [theme, without] of [["light", false], ["dark", false], ["light", true]]) {
        await t.test(`${lang}, ${theme}${without ? ", phonetop.js not loaded" : ""}`, async () => {
          const ctl = { update: STATES.ready, theme, without }, page = await open(browser, lang, ctl), bad = [];
          assert.equal(await page.evaluate(() => document.documentElement.dataset.theme), theme);
          for (const width of WIDTHS) {
            await page.setViewportSize({ width, height: 780 });
            for (const more of [false, true]) {
              await beside(page, more);
              for (const [state, u] of Object.entries(STATES)) {
                ctl.update = u;
                await drawn(page);
                const at = `${width}px, ${state}${more ? ", with Back and a page at work" : ""}: `;
                bad.push(...(await faults(page, width)).map((f) => at + f));
                if (without || width > 760) continue;
                // what shows is whole: nothing cut short, no word half out
                const cut = await page.evaluate(() => [...document.querySelectorAll(".top .update > *, .top .page-busy > span")].filter((e) => {
                  const s = getComputedStyle(e), r = e.getBoundingClientRect(), p = e.parentElement.getBoundingClientRect();
                  return s.clipPath === "none" && r.width > 0 && (r.right > p.right + 0.5 || r.left < p.left - 0.5);
                }).map((e) => e.className || e.tagName));
                if (cut.length) bad.push(at + "cut short: " + cut);
              }
            }
          }
          assert.deepEqual(bad, []);
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });
      }
    }
  });

  test(engine + ": the pill at work is a ring with the percent", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const look = (page) => page.evaluate(() => {
      const b = document.querySelector("#update"), ring = b.querySelector(".up-ring"), say = b.querySelector(".up-say"), arc = b.querySelector(".up-arc");
      const vis = (e) => !!e && e.getBoundingClientRect().width > 0 && getComputedStyle(e).clipPath === "none";
      return { ring: vis(ring), num: ring?.textContent, arrow: vis(ring?.querySelector("b svg")), say: vis(say) ? say.textContent : "", dash: arc && getComputedStyle(arc).strokeDasharray.replace(/px/g, ""),
        turns: arc && getComputedStyle(arc).animationName !== "none", name: b.querySelector("span").textContent, words: vis(b.querySelector("span")), brand: vis(document.querySelector(".brand > span:not(.logo)")) };
    });
    for (const lang of LANGS) {
      await t.test(lang, async () => {
        const ctl = { update: STATES.ready }, page = await open(browser, lang, ctl);
        const see = async (u) => { ctl.update = u; await drawn(page); return look(page); };
        for (const width of PHONES) {
          await page.setViewportSize({ width, height: 780 });
          const s = await see(STATES["at 16%"]);
          assert.equal(s.ring, true, `${width}px: a ring`);
          assert.equal(s.num, "16%");
          assert.match(s.dash, /^16[, ]+100$/, "the ring is filled as far as the percent: " + s.dash);
          assert.match(s.name, /16 ?%.* · 94 ?KB\/s$/, "the words stay its name");
          assert.equal(s.words, false, "the words aren't drawn beside the ring");
          assert.equal(s.brand, true, "the name stays while the pill's words change");
          if (width >= 360) assert.match(s.say, /^94 ?KB\/s$/, `${width}px has room for the speed`);
        }
        await page.setViewportSize({ width: 390, height: 780 });
        let s = await see(STATES.verifying);
        assert.deepEqual([s.ring, s.num.trim(), s.arrow, s.turns], [true, "", true, false], "no percent: the arrow, and no motion when less is asked for");
        s = await see(STATES.reconnecting);
        assert.equal(s.num, "50%", "how far it is stays while it reconnects");
        s = await see(STATES.ready);
        assert.deepEqual([s.ring, s.say, s.words], [false, "", true], "ready: its own words, no ring");
        // the window made wide: the pill's words, as in any window
        await see(STATES["at 16%"]);
        await page.setViewportSize({ width: 768, height: 780 });
        await drawn(page);
        s = await look(page);
        assert.deepEqual([s.ring, s.words], [false, true]);
        assert.deepEqual(page.errors, []);
        await page.context().close();
      });
    }
    await t.test("the header holds still as the percent and the speed change", async () => {
      for (const lang of LANGS) {
        const ctl = { update: STATES["at 16%"] }, page = await open(browser, lang, ctl);
        for (const width of PHONES) for (const more of [false, true]) {
          await page.setViewportSize({ width, height: 780 });
          await beside(page, more);
          let first;
          for (const [done, speed] of [[9e6, 900], [9e6, 9e3], [10e6, 94e3], [10e6, 999e3], [50e6, 999.9e3], [50e6, 1.2e6], [99e6, 88.8e6], [100e6, 123.4e6], [100e6, 94e3]]) {
            ctl.update = { ...down, done, speed };
            await drawn(page);
            const at = `${lang}, ${width}px, ${done / 1e6}% at ${speed}${more ? ", with Back and a page at work" : ""}`;
            const s = await page.evaluate(() => {
              const num = document.querySelector("#update .up-ring > b"), ring = document.querySelector("#update .up-ring svg").getBoundingClientRect(), r = document.createRange();
              r.selectNodeContents(num);
              const n = r.getBoundingClientRect(), say = document.querySelector("#update .up-say");
              return { text: num.textContent, wide: n.width / ring.width, off: Math.abs(n.left + n.right - ring.left - ring.right) / 2, saying: say.getBoundingClientRect().width > 0 && say.scrollWidth <= say.clientWidth + 1 ? say.textContent : "",
                stands: [...document.querySelectorAll(".top button, .top .brand")].filter((e) => !e.closest("#nav")).map((e) => { const q = e.getBoundingClientRect(); return `${e.id || e.className} ${q.left.toFixed(1)} ${q.right.toFixed(1)}`; }) };
            });
            assert.equal(s.text, done / 1e6 + "%");
            // the ring is 32 wide and its line's inside 27; a digit is some 7 high
            assert.ok(s.wide <= 25.5 / 32 && s.off < 1, `${at}: the number is inside the ring: ${(s.wide * 32).toFixed(1)} of 27, ${s.off.toFixed(1)} off its middle`);
            if (width >= 360 && !more) assert.match(s.saying, /^(\d{1,3}|\d\.\d) ?[KM]B\/s$/, at);
            first ||= s.stands;
            assert.deepEqual(s.stands, first, at + ": everything stands where it stood");
            // what isn't drawn is still said
            const name = await page.evaluate((u) => downloadingText(u), ctl.update);
            assert.match(name, new RegExp(done / 1e6 + " ?%.*B/s"));
            await page.getByRole("button", { name, exact: true }).waitFor();
          }
          for (const state of ["ready", "verifying", "checking the signature", "updating", "checking"]) {
            ctl.update = STATES[state];
            await drawn(page);
            const name = await page.evaluate(() => document.querySelector("#update > span").textContent);
            assert.ok(name.length > 1);
            await page.getByRole("button", { name, exact: true }).waitFor();
          }
        }
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
    });
    await t.test("the ring turns while there is no percent, and only then", async () => {
      const ctl = { update: STATES.verifying, moves: true }, page = await open(browser, "en", ctl);
      await drawn(page);
      assert.equal((await look(page)).turns, true);
      // the arc turns on its track, round the ring's own middle: Chromium
      // took it up to 6px off while the circle itself held a start angle
      const off = await page.evaluate(() => {
        const arc = document.querySelector("#update .up-arc"), track = arc.previousElementSibling, spin = arc.getAnimations().find((a) => a.animationName === "spin");
        const mid = (e) => { const r = e.getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; };
        spin.pause();
        return [0, 130, 300, 450, 610, 800].map((at) => { spin.currentTime = at; const [a, b] = [mid(arc), mid(track)]; return Math.hypot(a[0] - b[0], a[1] - b[1]); });
      });
      assert.ok(off.every((d) => d < 0.6), "the arc leaves its track: " + off.map((d) => d.toFixed(1)));
      ctl.update = STATES["at 16%"];
      await drawn(page);
      assert.equal((await look(page)).turns, false);
      const from = await page.evaluate(() => {
        const arc = document.querySelector("#update .up-arc"), m = arc.getScreenCTM(), r = arc.previousElementSibling.getBoundingClientRect();
        const p = new DOMPoint(16 + 14.5, 16).matrixTransform(m);
        return [p.x - r.left - r.width / 2, p.y - r.top];
      });
      assert.ok(Math.abs(from[0]) < 1.5 && Math.abs(from[1]) < 2.5, "the percent fills from the top: " + from.map((d) => d.toFixed(1)));
      await page.context().close();
    });
  });
}
