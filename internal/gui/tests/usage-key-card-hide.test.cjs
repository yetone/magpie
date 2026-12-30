// Run with Node's test runner and Playwright on the module path; see README.md.
// A card of one of a provider's keys is hidden from Usage → Overview by
// the key's fingerprint (q.key), not by the key's name, which the user can
// change or give two keys alike (ManTouMT, #9103): renamed, it stays
// hidden, and hiding one of two keys named alike leaves the other. One
// hidden by an older magpie, kept by the key's name, still reads as hidden,
// and Unhide has it back. Every language, a wide window and magpie web on
// a phone; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { isDeepStrictEqual } = require("node:util");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const key = (provider, name, user, k, balance) => ({ provider, name, icon: "openrouter", user, key: k, windows: [], balance });
const quotasNamed = (second) => [
  // two keys the user named alike
  key("relay", "Relay", "Main", "aaaaaaaa01", "$4.00"),
  key("relay", "Relay", second, "aaaaaaaa02", "$9.50"),
  // a key hidden by an older magpie, as "relay2|Old|balance"
  key("relay2", "Relay Two", "Old", "bbbbbbbb01", "$1.25"),
  key("relay2", "Relay Two", "Other", "bbbbbbbb02", "$2.75"),
];

function server(lang, web, saved, posts) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const settings = () => ({ lang, theme: "light", usageCardsHidden: saved.hidden });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [], profiles: [], settings: settings(), fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/usage/arrange") {
      const body = JSON.parse(req.postData() || "{}");
      posts.push(body);
      if (body.cardsHidden) saved.hidden = body.cardsHidden;
      return json(settings());
    }
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/usage/quotas") return json(quotasNamed(saved.second));
    if (url.pathname === "/api/usage") return json({ calls: 0, errors: 0, input: 0, output: 0, reasoning: 0, cache_read: 0, cache_write: 0, unpriced: 0, cost: 0, bucket: "day", series: [], path: "~/.config/magpie/usage.jsonl", agents: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const SIZES = [{ width: 1200, web: false }, { width: 390, web: true }];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a key's card is hidden by its fingerprint, not its name", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const { width, web } of SIZES) {
        await t.test(`${lang} ${width}${web ? " web" : ""}`, async () => {
          const errors = [];
          const saved = { hidden: ["relay2|Old|balance"], second: "Main" }, posts = [];
          const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce", hasTouch: web, isMobile: web && engine === "chromium" });
          const open = async () => {
            const p = await ctx.newPage();
            p.setDefaultTimeout(5000);
            p.setDefaultNavigationTimeout(60000);
            p.on("pageerror", (e) => errors.push(e.message));
            await p.route("**/*", server(lang, web, saved, posts));
            await p.goto("http://magpie.test/?view=usage");
            // the first load of the whole app, on a busy machine
            await p.locator("#subscriptionUsage > .subscription-card[data-provider]").first().waitFor({ timeout: 20000 });
            return p;
          };
          const shown = (p) => p.locator("#subscriptionUsage .subscription-account").evaluateAll((rs) => rs.map((r) => r.dataset.card));
          const savedAs = async (want) => {
            for (const end = Date.now() + 5000; !isDeepStrictEqual(saved.hidden, want) && Date.now() < end;) await new Promise((ok) => setTimeout(ok, 20));
            assert.deepEqual(saved.hidden, want);
          };

          // the older magpie's entry, by the key's name, still hides it
          let p = await open();
          assert.deepEqual(await shown(p), ["relay|aaaaaaaa01", "relay|aaaaaaaa02", "relay2|bbbbbbbb02"]);
          const line = p.locator("#quotaHid .us-hidline");
          const n1 = await p.evaluate(() => t("{n} hidden", { n: 1 }));
          assert.equal((await line.textContent()).trim(), n1);

          // and Unhide has it back, the name's entry gone with it
          await line.click();
          const back = p.locator('#quotaHid .row.stat[data-id="relay2|bbbbbbbb01|balance"] .us-unhide');
          await back.click();
          await savedAs([]);
          await p.waitForFunction(() => !!document.querySelector('#subscriptionUsage .subscription-account[data-card="relay2|bbbbbbbb01"]'));

          // of two keys named alike, the second alone is hidden
          const hideOne = await p.evaluate(() => t("Hide this account from Overview"));
          await p.locator('#subscriptionUsage .subscription-account[data-card="relay|aaaaaaaa02"]').click({ button: "right" });
          await p.locator(".row-menu").waitFor();
          await p.locator(".row-menu .rm-item", { hasText: hideOne }).click();
          await savedAs(["relay|aaaaaaaa02|balance"]);
          assert.deepEqual(posts.at(-1), { cardsHidden: ["relay|aaaaaaaa02|balance"] });
          await p.waitForFunction(() => !document.querySelector('#subscriptionUsage .subscription-account[data-card="relay|aaaaaaaa02"]'));
          assert.deepEqual(await shown(p), ["relay|aaaaaaaa01", "relay2|bbbbbbbb01", "relay2|bbbbbbbb02"], "the other key named Main stays");
          await p.close();

          // renamed, it stays hidden
          saved.second = "Build";
          p = await open();
          assert.deepEqual(await shown(p), ["relay|aaaaaaaa01", "relay2|bbbbbbbb01", "relay2|bbbbbbbb02"]);
          assert.equal((await p.locator("#quotaHid .us-hidline").textContent()).trim(), n1);
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
