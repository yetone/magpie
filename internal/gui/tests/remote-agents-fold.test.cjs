// Run with Node's test runner and Playwright on the module path; see README.md.
// tmr11235 on X: the Gateway page's Other computers section (a gateway
// that hides the Agents page lists other computers' agents there,
// remoteagents.js) can't be folded, and runs long with many computers.
// Its head folds it as Connect and Models do: a button reached with the
// keyboard, aria-expanded, how many computers beside its name while
// folded. The fold stays through the 30s repaint (with the focus on the
// head kept) and a reload, and opens again. The chevron turns in under
// 200ms on the strong ease-out curve, and not at all with Reduce motion.
// zh and en, Chromium and WebKit, 1180 and 390 wide. No backend, the API
// is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const ago = (m) => new Date(now - m * 60e3).toISOString();
const call = (device, agent, m) => ({ addr: device, device, agent, name: agent, keyId: "k1", keyName: "team", last: ago(m), model: "m-1", provider: "office", calls: 1 });
const THREE = { agents: [call("10.0.0.1", "claude", 1), call("10.0.0.2", "codex", 2), call("10.0.0.3", "opencode", 3)] };
const FOUR = { agents: [...THREE.agents, call("10.0.0.4", "pi", 4)] };

function server(lang) {
  const s = { remote: THREE };
  s.handler = async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,gateway:true,gatewayWhy:"container"};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", guideHidden: true } });
    if (url.pathname === "/api/agents/remote") return json(s.remote);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", calls: [] } });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
  return s;
}

const SEC = "#gatewayKeysBlock + .remote-agents";
const FOLD = SEC + " > .row-head > button.fold";

// what the section shows: its head's words, the fold's state and how many
// computers can be seen
const look = (page) => page.evaluate((SEC) => {
  const sec = document.querySelector(SEC), fold = sec?.querySelector(":scope > .row-head > button.fold");
  const seen = (e) => !!e?.getClientRects().length;
  const list = fold && document.getElementById(fold.getAttribute("aria-controls"));
  return {
    shown: seen(sec),
    fold: !!fold && seen(fold),
    label: fold?.querySelector(".label")?.textContent.trim(),
    count: fold?.querySelector(".note")?.textContent.trim(),
    expanded: fold?.getAttribute("aria-expanded"),
    controls: !!list && sec.contains(list),
    listShown: seen(list),
    devices: [...(sec?.querySelectorAll(".ra-device") || [])].filter(seen).length,
    wide: document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
    headInside: fold ? fold.getBoundingClientRect().right <= sec.getBoundingClientRect().right + 1 : false,
  };
}, SEC);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Gateway page's Other computers fold away", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["zh", "en"])) {
      for (const width of [1180, 390]) {
        await t.test(`${lang} ${width}px`, async () => {
          const s = server(lang);
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          const page = await ctx.newPage();
          page.setDefaultTimeout(8000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", s.handler);
          try {
            await page.goto("http://magpie.test/?view=gateway");
            await page.locator(SEC + " .ra-row").first().waitFor();
            const name = await page.evaluate(() => t("Other computers"));
            if (lang === "zh") assert.equal(name, "其他电脑");
            let got = await look(page);
            assert.ok(got.fold, "the section's head is a fold button: " + JSON.stringify(got));
            assert.deepEqual([got.label, got.count, got.expanded, got.controls, got.listShown, got.devices], [name, "3", "true", true, true, 3], "open at first, as before");
            assert.ok(!got.wide && got.headInside, "nothing runs off the side: " + JSON.stringify(got));

            // reached with the keyboard: a button in the tab order, Enter folds it
            const fold = page.locator(FOLD);
            assert.ok(await fold.evaluate((b) => b.tabIndex >= 0 && !b.disabled));
            await fold.focus();
            await page.keyboard.press("Enter");
            got = await look(page);
            assert.deepEqual([got.fold, got.label, got.count, got.expanded, got.listShown, got.devices], [true, name, "3", "false", false, 0], "folded: the head and how many, no computers");
            // with Reduce motion the chevron turns at once
            // (none, or a global Reduce motion rule's 0.01ms)
            const still = await fold.locator("svg").evaluate((e) => { const cs = getComputedStyle(e); return [cs.transitionProperty, cs.transitionDuration]; });
            assert.ok(still[0] === "none" || still[1].split(",").every((d) => parseFloat(d) < 0.001), "no turn with Reduce motion: " + still);

            // the 30s repaint, with a fourth computer: still folded, the
            // count follows, and the head keeps the focus
            await fold.evaluate((b) => { b._mine = true; });
            s.remote = FOUR;
            await page.evaluate(() => {
              const real = Date.now;
              Date.now = () => real() + 31e3;
              remoteAgents(document.getElementById("gatewayKeysBlock"));
            });
            await page.waitForFunction((FOLD) => document.querySelector(FOLD)?.querySelector(".note")?.textContent === "4", FOLD);
            got = await look(page);
            assert.deepEqual([got.expanded, got.listShown, got.devices], ["false", false, 0], "a repaint leaves it folded");
            assert.ok(await page.evaluate((FOLD) => document.activeElement === document.querySelector(FOLD) && document.activeElement._mine, FOLD), "the head isn't drawn again: it keeps the focus");

            // a reload: folded still
            await page.reload();
            await page.waitForFunction((SEC) => document.querySelector(SEC)?._said, SEC);
            got = await look(page);
            assert.deepEqual([got.fold, got.label, got.count, got.expanded, got.listShown, got.devices], [true, name, "4", "false", false, 0], "remembered after a reload");

            // opened again with a click, and that's remembered too
            await page.locator(FOLD).click();
            got = await look(page);
            assert.deepEqual([got.expanded, got.listShown, got.devices], ["true", true, 4], "opens again");
            await page.reload();
            await page.locator(SEC + " .ra-row").first().waitFor();
            got = await look(page);
            assert.deepEqual([got.expanded, got.listShown, got.devices], ["true", true, 4], "open after a reload");
            assert.ok(!got.wide && got.headInside, "nothing runs off the side: " + JSON.stringify(got));
            assert.deepEqual(errors, []);
          } finally { await ctx.close(); }
        });
      }
    }

    // without Reduce motion the chevron turns in under 200ms, on the
    // strong ease-out curve
    await t.test("the chevron's turn", async () => {
      const s = server("en");
      const ctx = await browser.newContext({ viewport: { width: 1180, height: 900 }, reducedMotion: "no-preference" });
      const page = await ctx.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", s.handler);
      try {
        await page.goto("http://magpie.test/?view=gateway");
        await page.locator(SEC + " .ra-row").first().waitFor();
        const turn = await page.locator(FOLD + " svg").evaluate((e) => {
          const cs = getComputedStyle(e), props = cs.transitionProperty.split(", "), i = props.indexOf("transform");
          const at = (list) => { const l = list.split(/,\s*(?![^()]*\))/); return l[i % l.length]; };
          return i < 0 ? null : { duration: parseFloat(at(cs.transitionDuration)), easing: at(cs.transitionTimingFunction) };
        });
        assert.ok(turn, "the chevron turns");
        assert.ok(turn.duration > 0 && turn.duration < 0.2, "under 200ms: " + JSON.stringify(turn));
        assert.equal(turn.easing.replace(/\s/g, ""), "cubic-bezier(0.23,1,0.32,1)", "the strong ease-out curve");
      } finally { await ctx.close(); }
    });
  });
}
