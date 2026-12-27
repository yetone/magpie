// Run with Node's test runner and Playwright on the module path; see README.md.
// KaCli Core H on Discord: a relay switched off for a while, and on again
// by itself. A provider's switch, on its Providers row and in its editor,
// now asks how long from the same app menu as a key's (key-offfor.test.cjs):
// until turned on again, 1 hour, 1 day, 7 days or 30 days, posted as
// hours. Off for a while, its row says when it is back, and its switch
// turns it on at once. Both engines, every language, wide and narrow; the
// click moves nothing.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { intoSight } = require("./reader.cjs");

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const back = new Date(Date.now() + 864e5).toISOString();
const prov = (id, name, more) => ({
  id, name, icon: "generic", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "big", name: "", on: true }], agents: [], fallback: [], headers: {}, routing: "",
  key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "", ...more,
});

function serve(lang, posts) {
  const providers = { providers: [prov("relay", "Relay"), prov("nightly", "Nightly", { off: true, offUntil: back })], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/update/using") return json({});
    if (url.pathname.startsWith("/api/") && route.request().method() === "POST") {
      const body = route.request().postDataJSON();
      posts.push({ action: url.pathname.slice("/api/".length), body });
      // as the server answers: off for a while, its time on the row
      if (url.pathname === "/api/provider/off" && body.id === "relay") {
        return json({ ...providers, providers: providers.providers.map((p) => p.id === "relay" ? { ...p, off: true, ...(body.hours ? { offUntil: back } : {}) } : p) });
      }
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

const choices = [["Until turned on again", 0], ["For 1 hour", 1], ["For 1 day", 24], ["For 7 days", 168], ["For 30 days", 720]];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [900, 420]) {
      const open = async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        // the providers switched off shown, not folded away
        await page.addInitScript(() => localStorage.setItem("magpie.offProvidersOpen", "1"));
        const posts = [];
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Nightly" }).first().waitFor();
        return { page, errors, posts };
      };
      const row = (page, name) => page.locator(".row.provider", { hasText: name }).first();
      const tr = (page, k) => page.evaluate(([l, k]) => (l === "en" ? k : I18N[l][k]), [lang, k]);
      const posted = async (page, posts, n) => {
        for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
        return posts.at(-1);
      };
      const scrolls = (page) => page.evaluate(() => [scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop)].join());

      for (const [where, pick] of [["row", 2], ["row", 0], ["editor", 1]]) {
        test(`${engine} ${lang} ${width}: a provider's switch on its ${where} asks how long (${choices[pick][0]})`, async (t) => {
          const { page, errors, posts } = await open(t);
          let sw = row(page, "Relay").locator(".pswitch");
          if (where === "editor") {
            await row(page, "Relay").click();
            sw = page.locator(".editor .pswitch").first();
            await sw.waitFor();
          }
          await intoSight(sw);
          const before = await scrolls(page);
          const n = posts.length;
          await sw.click();
          const menu = page.locator(".proto-menu.off-for");
          await menu.waitFor();
          assert.equal(await menu.locator(".pm-head").textContent(), await tr(page, "Stop using this provider"));
          const want = [];
          for (const [k] of choices) want.push(await tr(page, k));
          for (const w of want) assert(w, "translated");
          assert.deepEqual(await menu.locator(".pm-name").allTextContents(), want);
          const box = await menu.boundingBox();
          assert(box.x >= 0 && box.x + box.width <= width && box.y >= 0 && box.y + box.height <= 760, JSON.stringify(box));
          assert.equal(await scrolls(page), before, "the click moved the page");
          assert.equal(posts.length, n, "posted before a pick");
          assert.equal(await sw.getAttribute("aria-checked"), "true", "switched off before a pick");
          // pressed again while open, it closes and posts nothing
          await sw.click();
          await page.locator(".proto-menu").waitFor({ state: "detached" });
          assert.equal(posts.length, n, "posted on a close");
          await sw.click();
          await menu.locator(".pm-item").nth(pick).click();
          const p = await posted(page, posts, n);
          assert.equal(p?.action, "provider/off");
          assert.deepEqual(p.body, pick ? { id: "relay", hours: choices[pick][1] } : { id: "relay" });
          assert.equal(await page.locator(".proto-menu").count(), 0, "closed on a pick");
          // its row now says when it is back, or that it is off
          const time = await page.evaluate((at) => restBack(at), back);
          const said = pick ? (await tr(page, "Back at {time}")).replace("{time}", time) : await tr(page, "Switched off");
          await page.waitForFunction(([s]) => [...document.querySelectorAll(".row.provider")].some((r) => r.textContent.includes("Relay") && r.querySelector(".badge.off")?.textContent === s), [said]);
          // and the status line says so: when it is back, for a while
          const line = pick ? (await tr(page, "{name} is off until {time}, then on again by itself")).replace("{name}", "Relay").replace("{time}", time)
            : (await tr(page, "{name} is off: agents no longer get its models")).replace("{name}", "Relay");
          await page.waitForFunction((l) => document.querySelector("#status").textContent.includes(l), line);
          assert.deepEqual(errors, []);
        });
      }

      test(`${engine} ${lang} ${width}: a provider off for a while says when it is back`, async (t) => {
        const { page, errors, posts } = await open(t);
        const nightly = row(page, "Nightly");
        const time = await page.evaluate((at) => restBack(at), back);
        const said = await tr(page, "Back at {time}");
        assert(said, "translated");
        assert.equal(await nightly.locator(".badge.off").first().textContent(), said.replace("{time}", time));
        assert.equal(await row(page, "Relay").locator(".badge.off").count(), 0, "said of a provider on");
        const b = await nightly.locator(".badge.off").first().boundingBox();
        assert(b && b.x >= 0 && b.x + b.width <= width, `past the window: ${JSON.stringify(b)}`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page scrolls sideways");
        // its switch turns it on at once, asking nothing
        const n = posts.length;
        await nightly.locator(".pswitch").click();
        const p = await posted(page, posts, n);
        assert.equal(p?.action, "provider/on");
        assert.deepEqual(p.body, { id: "nightly" });
        assert.equal(await page.locator(".proto-menu").count(), 0, "turning on asks nothing");
        assert.deepEqual(errors, []);
      });
    }
  }
}
