// Run with Node's test runner and Playwright on the module path; see README.md.
// With an accent picked, the dark theme's segmented strips sit on its own
// dark track (CNYellowMaster on X, 「深色模式下这里的配色是不是没适配啊」):
// the accent's light rule tinted --seg-track on :root for both themes and
// the dark rules left it, so Sessions' agent tabs (omp, Pi,
// RikkaHub-Android…) sat on the light theme's pale grey strip, and so did
// the Agents manager's switches (.am-seg, .am-by). In both engines, every
// language, light and dark, wide (the tabs) and narrow (the menu button):
// - the strip's ground, over the page, is as dark as the page in the dark
//   theme and as light as it in the light one;
// - an unselected tab's words, and a hovered one's, read on it at 4.5:1;
// - the Agents manager's switch track is drawn the same way.
// The look is appearance.go's own stylesheet for teal (#0d9488, the
// reporter's), from tests/fixtures/look-accents.json.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LOOK = require(process.env.LOOK_FIXTURE || "./fixtures/look-accents.json");
const ACCENT = "#0d9488";
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
// the reporter's agents, the long name among them
const agents = [
  ["omp", "omp", "generic", 1345], ["pi", "Pi", "pi", 13], ["rikkahub", "RikkaHub-Android", "generic", 12],
  ["bun", "Bun", "generic", 6], ["deepseek", "DeepSeek Harness", "generic", 4], ["urllib", "Python-urllib", "generic", 2],
].map(([agent, name, icon, count]) => ({ agent, name, icon, count, deletable: true }));

function serve(lang, theme) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    const look = ACCENT + ",";
    const css = LOOK[ACCENT];
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme, web: false, look })};(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(css)};document.head.appendChild(e)})();` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme, accent: ACCENT } });
    if (url.pathname === "/api/settings") return json({ lang, theme, accent: ACCENT });
    if (url.pathname === "/api/appearance/css") return json({ css, key: look });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions/manage") {
      const agent = url.searchParams.get("agent") || agents[0].agent;
      const count = Math.min(120, agents.find((a) => a.agent === agent).count);
      const sessions = Array.from({ length: count }, (_, i) => ({
        agent, id: `${agent}-${i}`, cwd: "/work/app", title: `Session ${i + 1}`,
        start: new Date(Date.now() - (i + 2) * 60e3).toISOString(), last: new Date(Date.now() - (i + 1) * 60e3).toISOString(),
        models: [], messages: 6, files: 1, size: 4096, deletable: true, resume: `${agent} --resume ${agent}-${i}`,
      }));
      return json({ agents, agent, sessions, trash: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

// in the page: a strip's ground over the page, its options' words, and
// how they read on it
function measure(sel) {
  const rgba = (s) => {
    const c = document.createElement("canvas").getContext("2d");
    c.fillStyle = "#000";
    c.fillStyle = s;
    c.fillRect(0, 0, 1, 1);
    const d = c.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2], d[3] / 255];
  };
  // the colour under e: its own and its parents' backgrounds, laid over each other
  const ground = (e) => {
    const layers = [];
    for (let n = e; n; n = n.parentElement) {
      const c = rgba(getComputedStyle(n).backgroundColor);
      if (c[3] > 0) layers.push(c);
      if (c[3] >= 1) break;
    }
    let out = rgba(getComputedStyle(document.documentElement).getPropertyValue("--bg").trim());
    for (const c of layers.reverse()) out = out.map((v, i) => (i < 3 ? v * (1 - c[3]) + c[i] * c[3] : 1));
    return out;
  };
  const lum = ([r, g, b]) => {
    const ch = (v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
    return 0.2126 * ch(r) + 0.7152 * ch(g) + 0.0722 * ch(b);
  };
  const ratio = (a, b) => {
    const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
    return (x + 0.05) / (y + 0.05);
  };
  const strip = document.querySelector(sel);
  const g = ground(strip);
  const page = rgba(getComputedStyle(document.documentElement).getPropertyValue("--bg").trim());
  const words = [...strip.querySelectorAll(":scope > .opt:not(.on), :scope > button:not(.on)")].map((o) => ratio(rgba(getComputedStyle(o).color), g));
  return { ground: g.slice(0, 3).map(Math.round), track: getComputedStyle(strip).backgroundColor, lum: lum(g), page: lum(page), words };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    test(`${engine} ${lang}: an accent's dark theme draws segmented strips on its own dark track`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch());
      t.after(() => browser.close());
      for (const theme of (process.env.THEME ? [process.env.THEME] : ["dark", "light"])) {
        const context = await browser.newContext({ viewport: { width: 1800, height: 640 }, reducedMotion: "reduce", colorScheme: theme });
        const page = await context.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, theme));
        await page.goto("http://magpie.test/");
        assert.equal(await page.evaluate(() => document.documentElement.dataset.theme), theme);
        await page.locator('#nav [data-view="sessions"]').click();
        const view = page.locator("#view-sessions");
        const tabs = view.locator(".sm-agents");
        await view.locator(".sm-agent-pick").waitFor({ state: "attached" });
        await page.waitForLoadState("networkidle");
        await tabs.waitFor();
        assert.equal(await tabs.locator(".opt").count(), agents.length + 1, "every agent, and all of them");
        assert((await tabs.locator(".on").textContent()).includes("omp"));
        assert((await tabs.textContent()).includes("RikkaHub-Android"));
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${theme}-1800-seg-track.png`), clip: { x: 0, y: 0, width: 1800, height: 160 } });
        }
        const dark = theme === "dark";
        const check = (m, what) => {
          // the ground is the theme's: as dark as the page in the dark theme
          // (the old pale strip was ~0.75), as light in the light one
          if (dark) assert(m.lum < m.page + 0.03, `${what}: the ${theme} track ${m.track} lays ${JSON.stringify(m.ground)} (luminance ${m.lum.toFixed(3)}) over a page of ${m.page.toFixed(3)}`);
          else assert(m.lum > 0.6, `${what}: the ${theme} track lays ${JSON.stringify(m.ground)} (luminance ${m.lum.toFixed(3)})`);
          assert(m.words.length > 0, `${what}: unselected options found`);
          assert(m.words.every((r) => r >= 4.5), `${what}: unselected words read at ${m.words.map((r) => r.toFixed(2))} on ${JSON.stringify(m.ground)}`);
        };
        check(await page.evaluate(measure, "#view-sessions .sm-agents"), `${theme} Sessions' agent tabs`);
        // a hovered tab's words read on the same ground
        const rikka = tabs.locator(".opt", { hasText: "RikkaHub-Android" });
        await rikka.hover();
        const hovered = await page.evaluate(measure, "#view-sessions .sm-agents");
        check(hovered, `${theme} Sessions' tabs with RikkaHub-Android hovered`);
        await page.mouse.move(0, 0);
        // the Agents manager's switches use the same track
        await page.evaluate(() => {
          const pop = document.createElement("div");
          pop.className = "pop am-pop";
          pop.id = "segProbe";
          pop.innerHTML = '<div class="am-seg"><button class="on">A</button><button>Bb</button><button>Cc</button></div><div class="am-by"><button class="on">A</button><button>Bb</button></div>';
          document.body.append(pop);
        });
        check(await page.evaluate(measure, "#segProbe .am-seg"), `${theme} the Agents manager's .am-seg`);
        check(await page.evaluate(measure, "#segProbe .am-by"), `${theme} the Agents manager's .am-by`);
        await page.evaluate(() => document.getElementById("segProbe").remove());
        // narrow: the menu button stands in for the tabs, on the theme's own ground
        await page.setViewportSize({ width: 360, height: 640 });
        await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
        const pick = view.locator(".sm-agent-pick");
        await pick.waitFor();
        assert(await tabs.isHidden(), "a narrow window gives the tabs' place to the menu");
        const box = await pick.boundingBox();
        assert(box.x >= 0 && box.x + box.width <= 360, `the menu button fits 360px: ${JSON.stringify(box)}`);
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${theme}-360-seg-track.png`), clip: { x: 0, y: 0, width: 360, height: 200 } });
        assert.deepEqual(errors, []);
        await context.close();
      }
    });
  }
}
