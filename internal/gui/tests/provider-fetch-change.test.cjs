// Run with Node's test runner and Playwright on the module path; see README.md.
// Fetch models says how the vendor's list differs from the one fetched
// before it, not only its count (chen on Discord, v0.1.5636): "2 new
// models", "1 fewer model", both, or "same as last time", and nothing more
// on a first fetch, which has no list before it. Models new to the user
// and not picked are named instead of counted ("New: m4"), each fetch till
// a Save (canlee886 on X); one seen before, gone and back, is counted. The
// line stays a second longer than a line of its length would. Keys whose
// lists weren't read are counted at its end, and the line warns (#9997).
// Every GUI language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const relay = (models, when) => ({
  id: "relay", name: "Relay", icon: "generic", host: "relay.example.com", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: models.map((m) => ({ id: m, name: m, on: m === "m1" })), chosen: ["m1"], fetched: when, agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…aaa" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
});

// what each Fetch models answers, in turn, as /api/provider/models does
const answers = [
  { list: ["m1", "m2", "m3"] },
  { list: ["m1", "m2", "m3"], change: { added: [], removed: [] } },
  { list: ["m1", "m2"], change: { added: [], removed: ["m3"] } },
  { list: ["m1", "m2", "m3"], change: { added: ["m3"], removed: [] } },
  { list: ["m1"], change: { added: [], removed: ["m2", "m3"] } },
  { list: ["m1", "m2", "m3"], change: { added: ["m2", "m3"], removed: [] } },
  { list: ["m1", "m2", "m3", "m4"], change: { added: ["m4"], removed: [] } },
  { list: ["m1", "m2", "m4", "m5"], change: { added: ["m5"], removed: ["m3"] } },
  // three of its five keys refused (#9997)
  { list: ["m1", "m2", "m4", "m5"], change: { added: [], removed: [] }, unread: 3, keys: 5 },
];

function serve(lang, calls) {
  let p = relay(["m1"], "");
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json({ providers: [p], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/provider/models") {
      const a = answers[calls.length];
      calls.push(req.postDataJSON());
      p = relay(a.list, new Date().toISOString());
      return json({ count: a.list.length, ...(a.change ? { change: a.change } : {}), unread: a.unread, keys: a.keys, provider: p });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine} ${lang}: Fetch models says how the list changed since the last fetch`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 900, height: 820 }, reducedMotion: "reduce" })).newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-provider-fetch-change.png`) });
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      // how long the status line is kept: the delay of the timer that clears it
      await page.addInitScript(() => {
        const set = window.setTimeout;
        window.statusKept = [];
        window.setTimeout = function (fn, ms, ...rest) {
          if (typeof fn === "function" && String(fn).includes('className = "status"')) window.statusKept.push(ms);
          return set.call(this, fn, ms, ...rest);
        };
      });
      const calls = [];
      await page.route("**/*", serve(lang, calls));
      await page.goto("http://magpie.test/?view=providers");
      const tr = (s, v = {}) => page.evaluate(([l, s, v]) => {
        const w = l === "en" ? s : I18N[l][s];
        return w && w.replace(/\{(\w+)\}/g, (_, k) => v[k]);
      }, [lang, s, v]);
      const words = {};
      for (const s of ["1 new model", "{n} new models", "1 fewer model", "{n} fewer models", "same as last time", "Fetch models", "Fetch models again", "New: {models}"]) {
        words[s] = await tr(s, { n: "{n}", models: "{models}" });
        assert.ok(words[s], `"${s}" has its ${lang}`);
      }
      const n = (s, k) => words[s].replace("{n}", k);

      const editor = page.locator("#modal:not([hidden]) .editor");
      await page.locator(".row.provider", { hasText: "Relay" }).click();
      await editor.locator(".ehead b", { hasText: "Relay" }).waitFor();
      const status = page.locator("#status");
      const fetchOnce = async (i, want) => {
        const b = editor.locator(".mfoot .fetch-models");
        await b.waitFor();
        await page.evaluate(() => { window.statusKept = []; document.querySelector("#status").textContent = ""; });
        await b.click();
        await page.waitForFunction((k) => document.querySelector("#status").textContent.includes(k), (await tr("{p}: {n} models", { p: "Relay", n: answers[i].list.length })));
        const said = await status.textContent();
        assert.equal(said, [await tr("{p}: {n} models", { p: "Relay", n: answers[i].list.length }), ...want].join(" · "), `fetch ${i + 1}`);
        assert.match(await status.getAttribute("class"), answers[i].unread ? /\bwarn\b/ : /\bok\b/);
        // a second longer than a line of its length, 3.5s at least, is kept
        const kept = await page.evaluate(() => window.statusKept);
        assert.equal(kept[0], Math.max(3500, Math.min(said.length * 80, 15000)) + 1000, `fetch ${i + 1}'s line is kept a second longer`);
        // the editor drawn again with the list fetched, its button ready
        await editor.locator(".mfoot .fetch-models:not(.busy)").waitFor();
      };
      // the first fetch: no list before it, the count alone
      await fetchOnce(0, []);
      await fetchOnce(1, [words["same as last time"]]);
      await fetchOnce(2, [words["1 fewer model"]]);
      // back: seen before, so counted, not named
      await fetchOnce(3, [words["1 new model"]]);
      await fetchOnce(4, [n("{n} fewer models", 2)]);
      await fetchOnce(5, [n("{n} new models", 2)]);
      // new to the user: named, and again on the next fetch
      await fetchOnce(6, [words["New: {models}"].replace("{models}", "m4")]);
      await fetchOnce(7, [words["New: {models}"].replace("{models}", "m4, m5"), words["1 fewer model"]]);
      const unread = await tr("{n} of {m} keys not read", { n: 3, m: 5 });
      assert.ok(unread, `"{n} of {m} keys not read" has its ${lang}`);
      await fetchOnce(8, [words["New: {models}"].replace("{models}", "m4, m5"), unread]);
      assert.equal(calls.length, answers.length);
      assert.deepEqual(errors, []);
    });
  }
}
