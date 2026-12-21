// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (B18, Docker v0.1.6977): when the Routing page has an
// account, a sub-model or a provider group pinned first in a group of the
// user's (Group.First), the Routing groups page shows it too: a hollow pin
// right after the group's name, in ink (black in the light theme, light in
// the dark one, a wallpaper's included), its tooltip saying what is pinned
// and that a click unpins. The click unpins (POST /api/groups/first with
// ""), opens no editor, and the Routing page's circles follow; the foot of
// the window says 「已解锁固定路由」 for five seconds with an underlined
// Undo, which puts the same pin back. A group with nothing pinned, and one
// magpie found, have no such pin. The note comes in on
// cubic-bezier(.23, 1, .32, 1) in under 250ms and goes at once.
// English and Chinese, Chromium and WebKit; no backend, the API is faked
// here. MAGPIE_ASSETS points the page at an older asset tree, BROWSER
// narrows a run, and ARTIFACT_DIR keeps screenshots (light, and dark over
// a wallpaper).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const WALL = require("./fixtures/look-wallpaper.json");
const PIC = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#0b0d14"/><circle cx="32" cy="32" r="22" fill="#1d2540"/></svg>`;

function fixture(lang, theme = "light", wall = false) {
  const base = { icon: "generic", chat: "https://example.invalid/v1", models: [{ id: "m", on: true }], agents: [], fallback: [], headers: {}, routing: "ordered" };
  const key = (id, name) => ({ id, name, masked: id, active: true, on: true });
  const providers = { providers: [
    { ...base, id: "alpha", name: "Alpha", key: { set: true, masked: "ka" }, keyList: [key("ka", "Alpha key")] },
    { ...base, id: "beta", name: "Beta", key: { set: true, masked: "kb" }, keyList: [key("kb", "Beta key")] },
  ], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } };
  const seat = (p, k, rank) => ({ id: p, provider: p, name: p[0].toUpperCase() + p.slice(1), who: k.name, kind: "key", model: "m", routing: "ordered", rank, accountId: k.id });
  const order = [seat("alpha", key("ka", "Alpha key"), 0), seat("beta", key("kb", "Beta key"), 1)];
  const t0 = Date.now() - 2000;
  const route = { id: 100, seq: 1, time: new Date(t0).toISOString(), agent: "claude", model: "group/mine", provider: "alpha",
    group: { id: "mine", name: "Mine", routing: "ordered", affinity: "", members: ["alpha/m", "beta/m"] }, order,
    tries: [{ id: "alpha", model: "m", start: new Date(t0 + 10).toISOString(), done: true, status: 200, ms: 300 }], done: true, status: 200, ms: 320, tokens: 100 };
  const info = [{ id: "alpha/m", ready: true }, { id: "beta/m", ready: true }];
  // mine: an account pinned; folded: a provider group pinned; plain:
  // nothing pinned; found: magpie's, which can't be pinned on the stage
  const firsts = { mine: "beta/kb", folded: "member:beta/m", plain: "", "auto-m": "beta/kb" };
  const groups = () => ({
    models: [{ id: "alpha/m", name: "m", provider: "alpha", providerName: "Alpha", icon: "generic" }, { id: "beta/m", name: "m", provider: "beta", providerName: "Beta", icon: "generic" }],
    groups: [
      { id: "mine", name: "Mine", members: ["alpha/m", "beta/m"], routing: "ordered", first: firsts.mine, ready: true, memberInfo: info },
      { id: "folded", name: "Folded", members: ["alpha/m", "beta/m"], routing: "ordered", first: firsts.folded, ready: true, memberInfo: info },
      { id: "plain", name: "Plain", members: ["alpha/m", "beta/m"], routing: "ordered", first: firsts.plain, ready: true, memberInfo: info },
      { id: "auto-m", name: "Found", members: ["alpha/m", "beta/m"], routing: "ordered", auto: true, first: firsts["auto-m"], ready: true, memberInfo: info },
    ], pools: [], deciders: [], found: true, links: {}, from: {},
  });
  const css = wall ? WALL[32] : "";
  const settings = { lang, theme, wallpaper: wall ? 1 : 0, wallpaperShow: wall ? 32 : 0, contrast: "normal" };
  const f = { wait: [], sent: [], firsts };
  f.route = async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") {
      return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs=${JSON.stringify({ lang, theme, web: true, look: wall ? ",1" : "" })};`
        + (css ? `(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(css)};document.head.appendChild(e)})();` : "") });
    }
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude", icon: "generic", path: "/fixture", fields: [] }], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/appearance/css") return json({ css, key: wall ? ",1" : "" });
    if (url.pathname === "/api/appearance/wallpaper") return r.fulfill({ contentType: "image/svg+xml", body: PIC });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/gateway/trace") {
      const out = (routes) => json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes });
      if (!url.searchParams.get("wait")) return out([route]);
      return new Promise((res) => f.wait.push(() => res(out([]))));
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/draft" && req.method() === "GET") return r.fulfill({ status: 204 });
    if (req.method() === "POST" && url.pathname === "/api/groups/first") {
      const body = req.postDataJSON();
      f.sent.push(body);
      firsts[body.id] = body.first;
      return json(groups());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return r.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
  return f;
}

const said = {
  en: { acct: "An account in this group is pinned on Routing and used first. Click to unpin", group: "A provider group in this group is pinned on Routing and used first. Click to unpin", toast: "Pinned route unlocked", undo: "Undo" },
  zh: { acct: "这个组里有账号在路由页已固定，优先使用。点击取消固定", group: "这个路由组里已在路由页固定了一个父模型组，优先在其组内路由。点击取消固定", toast: "已解锁固定路由", undo: "撤销" },
};
// the muted control colour (--ctl-fg, matching the Show plans button) in the theme it shows
const ctlColour = (page) => page.evaluate(() => { const d = document.createElement("i"); d.style.color = "var(--ctl-fg)"; document.body.append(d); const c = getComputedStyle(d).color; d.remove(); return c; });
const rgb = (c) => (c.match(/[\d.]+/g) || []).slice(0, 3).map(Number);
const lum = ([r, g, b]) => (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const open = async (t, lang, view, o = {}) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 760 }, colorScheme: o.theme || "light", reducedMotion: o.motion ? "no-preference" : "reduce" })).newPage();
    const f = fixture(lang, o.theme, o.wall), errors = [];
    t.after(async () => { for (const w of f.wait) w(); await browser.close(); });
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.message); });
    // how long the status line is kept: the delay of the timer that clears it
    await page.addInitScript(() => {
      const set = window.setTimeout;
      window.statusKept = [];
      window.setTimeout = function (fn, ms, ...rest) {
        if (typeof fn === "function" && String(fn).includes('className = "status"')) window.statusKept.push(ms);
        return set.call(this, fn, ms, ...rest);
      };
    });
    await page.route("**/*", f.route);
    await page.goto("http://magpie.test/?view=" + view);
    return { page, f, errors };
  };
  const card = (page, id) => page.locator(`.rt-group[data-id="${id}"]`);

  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a group pinned on Routing shows a hollow pin by its name, and its click unpins with Undo`, { timeout: 90000 }, async (t) => {
      const { page, f, errors } = await open(t, lang, "groups", { motion: true });
      const w = said[lang];
      const mine = card(page, "mine"), pin = mine.locator(".nm > .rt-gfirst");
      await pin.waitFor();
      // right after the name, before the group's id
      assert.deepEqual(await mine.locator(".nm > *").evaluateAll((es) => es.map((e) => e.tagName.toLowerCase() + (e.className && typeof e.className === "string" ? "." + e.className : ""))).then((x) => x.slice(0, 3)), ["b", "button.rt-gfirst", "code.mdl"]);
      assert.equal(await pin.getAttribute("title"), w.acct);
      assert.equal(await pin.getAttribute("aria-label"), w.acct);
      assert.equal(await card(page, "folded").locator(".rt-gfirst").getAttribute("title"), w.group, "a provider group pinned says so");
      assert.equal(await card(page, "plain").locator(".rt-gfirst").count(), 0, "nothing pinned, no pin");
      assert.equal(await page.locator('.rt-group[data-id="auto-m"] .rt-gfirst').count(), 0, "a group magpie found has none");
      // hollow, muted gray matching Show plans (--ctl-fg) in both light and dark themes
      const look = () => pin.locator("svg path").evaluate((p) => ({ fill: getComputedStyle(p).fill, stroke: getComputedStyle(p).stroke }));
      const light = await look();
      assert.equal(light.fill, "none", "the pin is hollow");
      assert.equal(light.stroke, await ctlColour(page));
      assert.ok(lum(rgb(light.stroke)) > 0.25 && lum(rgb(light.stroke)) < 0.55, `soft gray in the light theme: ${light.stroke}`);
      await page.evaluate(() => { document.documentElement.dataset.theme = "dark"; });
      const dark = await look();
      assert.equal(dark.stroke, await ctlColour(page));
      assert.ok(lum(rgb(dark.stroke)) > 0.5 && lum(rgb(dark.stroke)) < 0.78, `soft gray in the dark theme: ${dark.stroke}`);
      await page.evaluate(() => { document.documentElement.dataset.theme = "light"; });

      // the click unpins and opens no editor
      await page.evaluate(() => { window.statusKept = []; });
      await pin.click();
      await page.waitForFunction(() => !document.querySelector('.rt-group[data-id="mine"] .rt-gfirst'));
      assert.deepEqual(f.sent, [{ id: "mine", first: "" }]);
      assert.equal(await page.locator(".rt-gedit").count(), 0, "no editor opened");
      // the note at the window's foot, with an underlined Undo, kept 5s
      const status = page.locator("#status");
      const undo = status.locator("button.status-act");
      await undo.waitFor();
      assert.equal((await status.evaluate((s) => s.firstChild.textContent)).trim(), w.toast);
      assert.equal((await undo.textContent()).trim(), w.undo);
      assert.match(await undo.evaluate((b) => getComputedStyle(b).textDecorationLine), /underline/);
      assert.deepEqual(await page.evaluate(() => window.statusKept), [5000], "kept five seconds");
      const sb = await status.boundingBox(), vh = page.viewportSize().height;
      assert.ok(sb.y > vh / 2, `at the window's foot: ${JSON.stringify(sb)}`);
      // it comes in on the strong ease-out, in under 250ms
      const anim = await status.evaluate((s) => ({ fn: getComputedStyle(s).animationTimingFunction, d: parseFloat(getComputedStyle(s).animationDuration) }));
      assert.equal(anim.fn, "cubic-bezier(0.23, 1, 0.32, 1)");
      assert.ok(anim.d > 0 && anim.d < 0.25, JSON.stringify(anim));
      // the other cards keep theirs
      assert.equal(await card(page, "folded").locator(".rt-gfirst").count(), 1);

      // Undo puts the same pin back, and the note goes
      await undo.click();
      await page.waitForFunction(() => document.querySelector('.rt-group[data-id="mine"] .rt-gfirst'));
      assert.deepEqual(f.sent, [{ id: "mine", first: "" }, { id: "mine", first: "beta/kb" }]);
      assert.equal(await status.textContent(), "");

      // unpinned again and left alone: gone at its five seconds
      await pin.click();
      await undo.waitFor();
      await page.waitForFunction(() => document.querySelector("#status").textContent === "", null, { timeout: 7000 });
      assert.equal(f.firsts.mine, "", "left unpinned");
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: a pin made on the Routing stage shows on the groups page, and unpinned there the stage follows`, { timeout: 90000 }, async (t) => {
    const { page, f, errors } = await open(t, "en", "routing");
    f.firsts.mine = "";
    // the stage's row for Beta key, under the request to Mine
    const beta = page.locator(".rt-accts > li[title]:not(.rt-fold):not(.rt-sub)").filter({ has: page.locator(".who", { hasText: "Beta key" }) });
    await beta.waitFor();
    await page.waitForFunction(() => document.querySelectorAll(".rt-accts .dot.pin").length === 2);
    // the groups were read with mine pinned; read again, it isn't
    await page.evaluate(() => window.show("groups"));
    await card(page, "mine").waitFor();
    await page.evaluate(() => window.show("routing"));
    await beta.locator(":scope > .dot").click();
    await page.waitForFunction(() => document.querySelectorAll(".rt-accts .dot.pinned").length === 1);
    assert.deepEqual(f.sent.at(-1), { id: "mine", first: "beta/kb" });
    // the groups page shows it, without a reload
    await page.evaluate(() => window.show("groups"));
    const pin = card(page, "mine").locator(".nm > .rt-gfirst");
    await pin.waitFor();
    await pin.click();
    await page.waitForFunction(() => !document.querySelector('.rt-group[data-id="mine"] .rt-gfirst'));
    assert.deepEqual(f.sent.at(-1), { id: "mine", first: "" });
    // the stage's circle is unpinned with it
    await page.waitForFunction(() => !document.querySelector("#view-routing .rt-accts .dot.pinned"));
    assert.equal(await page.locator("#view-routing .rt-what .rt-pinned").count(), 0);
    // and Undo pins it there again
    await page.locator("#status button.status-act").click();
    await page.waitForFunction(() => document.querySelectorAll("#view-routing .rt-accts .dot.pinned").length === 1);
    await page.evaluate(() => window.show("routing"));
    assert.equal(await beta.locator(":scope > .dot").getAttribute("aria-pressed"), "true");
    assert.deepEqual(errors, []);
  });

  // over a wallpaper the pin stays muted gray (--ctl-fg) in both themes
  for (const [theme, wall] of [["light", false], ["light", true], ["dark", true]]) {
    const look = theme + (wall ? "-wall" : "");
    test(`${engine} ${theme}${wall ? " + wallpaper" : ""}: the pin is muted gray`, { timeout: 90000 }, async (t) => {
      const { page, errors } = await open(t, "zh", "groups", { theme, wall });
      const pin = card(page, "mine").locator(".nm > .rt-gfirst");
      await pin.waitFor();
      assert.equal(await page.evaluate(() => !!document.getElementById("lookCSS")?.textContent.includes("wall")), wall, "the wallpaper's look");
      const stroke = await pin.locator("svg path").evaluate((p) => getComputedStyle(p).stroke);
      assert.equal(stroke, await ctlColour(page));
      if (theme === "dark") assert.ok(lum(rgb(stroke)) > 0.5 && lum(rgb(stroke)) < 0.78, `soft gray over the dark wallpaper: ${stroke}`);
      else assert.ok(lum(rgb(stroke)) > 0.25 && lum(rgb(stroke)) < 0.55, `soft gray in the light theme: ${stroke}`);
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await pin.hover();
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${look}-groups-pin.png`) });
        await pin.click();
        await page.locator("#status button.status-act").waitFor();
        await page.mouse.move(10, 10);
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${look}-groups-unpinned-toast.png`) });
      }
      assert.deepEqual(errors, []);
    });
  }
}
