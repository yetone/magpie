// Run with Node's test runner and Playwright on the module path; see README.md.
// big_yooooo on X: in the dark theme Settings › Privacy & Security's Off / On controls
// didn't say which side was chosen. The chosen option's thumb was --card
// (#232327) on the --pill track (#2d2d33): darker than the option beside
// it, 1.14:1, so the chosen side read as a hole and the other as the lit
// one. The thumb now takes the header switch's raised fill and edge
// (--seg-thumb, --seg-edge), lighter than the track in dark and the white
// it was in light. Every .segs drawn on Privacy is read, in the light theme,
// the dark one and dark by the system's choice, English and Chinese,
// Chromium and WebKit, from the colours the browser computed, each
// background laid over the ones under it; and so are the two strips drawn
// the same way outside .segs, the context card's look buttons and the
// import sheet's app tabs. The API is faked; MAGPIE_ASSETS selects older
// assets to see it fail, and ARTIFACT_DIR keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function serve(lang, theme) {
  const settings = { lang, theme, tray: "panel", currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// each strip's chosen ground against its track, and each option's text on
// its own ground, worked out in the page from computed colours
const measure = (page) => page.evaluate(() => {
  const rgba = (s) => {
    const m = s.match(/rgba?\(([^)]+)\)/);
    if (!m) throw new Error("not a colour: " + s);
    const [r, g, b, a = 1] = m[1].split(/[ ,/]+/).filter(Boolean).map(Number);
    return [r, g, b, a];
  };
  const over = (top, under) => [0, 1, 2].map((i) => top[i] * top[3] + under[i] * (1 - top[3])).concat(1);
  // what is under el: its ancestors' backgrounds laid down from the first
  // opaque one, and own's on top
  const behind = (el, own) => {
    const layers = [];
    for (let e = el; e; e = e.parentElement) layers.push(rgba(getComputedStyle(e).backgroundColor));
    if (own) layers.unshift(rgba(getComputedStyle(own).backgroundColor));
    let i = layers.findIndex((c) => c[3] >= 1);
    if (i < 0) { i = layers.length; layers.push([255, 255, 255, 1]); }
    let c = layers[i];
    for (let j = i - 1; j >= 0; j--) c = over(layers[j], c);
    return c;
  };
  const lum = (c) => {
    const [r, g, b] = c.slice(0, 3).map((v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const ratio = (x, y) => { const a = lum(x), b = lum(y); return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05); };
  const text = (el, bg) => ratio(over(rgba(getComputedStyle(el).color), bg), bg);
  const read = (name, track, chosen, onGround, others, edge) => ({
    name,
    raised: lum(onGround) > lum(track),
    ground: ratio(onGround, track),
    chosenText: text(chosen, onGround),
    otherText: Math.min(...others.map((b) => text(b, track))),
    edge,
  });

  const out = [];
  const view = document.querySelector("#view-settings");
  for (const box of view.querySelectorAll(".segs")) {
    const th = box.querySelector(":scope > .thumb"), on = box.querySelector(":scope > .opt.on");
    if (!th || !on || !box.getClientRects().length) continue;
    const name = (box.closest(".row")?.querySelector(".name")?.textContent || box.closest("[id]").id) + " [" + box.dataset.kind + "]";
    const track = behind(box);
    out.push(read(name, track, on, behind(box, th), [...box.querySelectorAll(":scope > .opt:not(.on)")], getComputedStyle(th).boxShadow));
  }
  // the same kind of strip outside .segs, its chosen button its own thumb
  const host = document.createElement("div");
  host.className = "card";
  host.innerHTML = '<span class="ctx-look"><button class="ctx-look-b on">A</button><button class="ctx-look-b">B</button></span>' +
    '<div class="editor importapps"><div class="apptabs"><button class="apptab on">A</button><button class="apptab">B</button></div></div>';
  view.append(host);
  for (const [strip, chosen] of [[".ctx-look", ".ctx-look-b.on"], [".apptabs", ".apptab.on"]]) {
    const box = host.querySelector(strip), on = host.querySelector(chosen);
    out.push(read(strip, behind(box), on, behind(box, on), [...box.querySelectorAll("button:not(.on)")], getComputedStyle(on).boxShadow));
  }
  host.remove();
  return out;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an Off / On control's chosen side stands off the other, light and dark", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) for (const [theme, scheme] of [["light", "light"], ["dark", "light"], ["system", "dark"]]) {
      await t.test(`${lang}, ${theme}${theme === "system" ? " (" + scheme + ")" : ""}`, async () => {
        const ctx = await browser.newContext({ viewport: { width: 1100, height: 760 }, colorScheme: scheme, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, theme));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=settings&tab=privacy");
        await settingsDrawn(page);
        await page.waitForFunction(() => {
          const shown = [...document.querySelectorAll("#view-settings .segs")].filter((b) => b.getClientRects().length);
          return shown.length >= 3 && shown.every((b) => b.querySelector(":scope > .thumb")?.getBoundingClientRect().width > 0);
        });
        // what is drawn once it has settled, not a colour on its way
        await page.evaluate(() => Promise.all(document.getAnimations().map((a) => a.finished.catch(() => {}))));
        if (process.env.ARTIFACT_DIR) {
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `segs-contrast-${engine}-${lang}-${theme}-${scheme}.png`) });
        }
        const got = await measure(page), at = JSON.stringify(got.map((r) => ({ ...r, ground: +r.ground.toFixed(2), chosenText: +r.chosenText.toFixed(2), otherText: +r.otherText.toFixed(2) })));
        console.log(`${engine} ${lang} ${theme}/${scheme}: ${at}`);
        assert(got.length >= 5, `too few strips read: ${at}`);
        const dark = theme === "dark" || scheme === "dark";
        for (const r of got) {
          // before: 1.14:1 in dark with the chosen side the darker
          if (dark) {
            assert(r.raised, `${r.name}: the chosen side is darker than the track, read as the other one; ${at}`);
            assert(r.ground >= 1.5, `${r.name}: the chosen side stands off the track at ${r.ground.toFixed(2)}:1; ${at}`);
          } else {
            assert(r.ground >= 1.05, `${r.name}: the chosen side stands off the track at ${r.ground.toFixed(2)}:1; ${at}`);
          }
          assert.notEqual(r.edge, "none", `${r.name}: the chosen side has no edge`);
          assert(r.chosenText >= 4.5, `${r.name}: the chosen word reads at ${r.chosenText.toFixed(2)}:1; ${at}`);
          assert(r.chosenText > r.otherText, `${r.name}: the chosen word reads no stronger than the other; ${at}`);
        }
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
