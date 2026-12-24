// Run with Node's test runner and Playwright on the module path; see README.md.
// An update refused because the malware advisories couldn't be read
// (Wayne90760587 on X: Factory v0.1.69 → v0.1.74) says what came of asking
// each of npm and GitHub, and the way they were asked, in the reader's
// language, and Update can be pressed again. The reply is what api.go's
// fail sends (reasons is plugin.AdvisoryReason's JSON); the API is faked
// and no request leaves the page.
// All six languages, 980px and 420px, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const PKG = "@magpie-community/opencode-factory-auth";
const said = "Couldn't check {name} v{v} against the malware advisories, so it wasn't installed. Try again when npm or GitHub can be reached ({detail})";
const detail = "registry.npmjs.org: no answer in 10s (with no proxy); api.github.com: dial tcp 20.205.243.168:443: connect: connection refused (with no proxy)";
const via = "http://127.0.0.1:7890";
const TRIES = [
  // asked the same way: the way is said once, after both
  { reasons: [{ source: "npm", why: "no answer", proxy: "direct" }, { source: "GitHub", why: "connection refused", proxy: "direct" }],
    words: (t, of) => [of("npm", t("no answer")), of("GitHub", t("connection refused")), t("Through no proxy")] },
  { reasons: [{ source: "npm", why: "can't reach", proxy: "direct" }, { source: "GitHub", why: "proxy not reachable", proxy: via }],
    words: (t, of) => [of("npm", t("can't reach")), t("Through no proxy"), of("GitHub", t("proxy not reachable")), t("Proxy: {proxy}").replace("{proxy}", via)] },
  // reached: no way said; GitHub's limit names GitHub itself
  { reasons: [{ source: "npm.corp.example", why: "HTTP 503", proxy: "" }, { source: "npm", why: "bad reply", proxy: "" }, { source: "", why: "GitHub is turning requests away for now", proxy: "" }],
    words: (t, of) => [of("npm.corp.example", "HTTP 503"), of("npm", t("bad reply")), t("GitHub is turning requests away for now")] },
];
const KEYS = [said, "no answer", "connection refused", "can't reach", "proxy not reachable", "bad reply", "GitHub is turning requests away for now", "Through no proxy", "Proxy: {proxy}"];

function server(lang, seen) {
  const installed = [{ spec: PKG, providers: ["Factory"], version: "0.1.69", latest: "0.1.74" }];
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins/updates") return json({ checked: "2026-12-24T00:00:00Z", waiting: [{ spec: PKG, package: PKG, version: "0.1.69", latest: "0.1.74" }], updated: [] });
    if (url.pathname === "/api/plugins/listings") return json({ listings: [{ package: PKG, name: "Factory", icon: "factory", providers: ["factory"], community: true, summary: { en: "Factory" }, npm: { version: "0.1.74" } }] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: installed, picker: false, movable: [] });
    if (url.pathname === "/api/plugins/upgrade") {
      const { reasons } = TRIES[seen.asked++];
      return json({ error: `couldn't check ${PKG} 0.1.74 against the malware advisories (${detail})`, code: "advisory_unknown", said, name: PKG, v: "0.1.74", detail, reasons: JSON.stringify(reasons) }, 500);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test" || !/^\/[\w./-]*$/.test(url.pathname)) return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an update that couldn't be checked says why, in the reader's language", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 820 } });
        const page = await ctx.newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], seen = { asked: 0 };
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, seen));
        try {
          await page.goto("http://magpie.test/?view=plugins");
          const up = page.locator(`#view-plugins .pm-card[data-pkg="${PKG}"] button.pm-act.pm-up`).first();
          await up.waitFor();
          const dict = await page.evaluate((keys) => Object.fromEntries(keys.map((k) => [k, t(k)])), KEYS);
          // German's word for a proxy is Proxy
          if (lang !== "en") for (const k of KEYS) if (lang !== "de" || k !== "Proxy: {proxy}") assert.notEqual(dict[k], k, `${k} in ${lang}`);
          for (const [i, c] of TRIES.entries()) {
            await up.click(); // pressed again after each refusal
            // Chinese and Japanese write the colon full width
            const of = (who, why) => who + (/^(zh|ja)/.test(lang) ? "：" : ": ") + why;
            const words = c.words((k) => dict[k], of).join(" · ");
            const want = dict[said].replace("{name}", PKG).replace("{v}", "0.1.74").replace("{detail}", words);
            // the wait is only for the words to be there; what they are is
            // the assert's, which prints both
            await page.waitForFunction((w) => document.querySelector("#status").textContent.includes(w), words).catch(() => {});
            const got = await page.locator("#status").innerText();
            assert.ok(got.includes(want), `said:\n${got}\nwant:\n${want}`);
            assert.ok(!got.includes("no answer in") && !got.includes("dial tcp"), "the server's English is left out: " + got);
            assert.equal(seen.asked, i + 1);
            await up.waitFor();
            assert.equal(await up.isDisabled(), false, "Update can be pressed again");
            const box = await page.locator("#status").boundingBox();
            assert.ok(box.x >= 0 && box.x + box.width <= width + 0.5, `the words fit the window: ${JSON.stringify(box)}`);
            if (process.env.ARTIFACT_DIR && i === 0) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `plugin-unchecked-${engine}-${lang}-${width}.png`) });
          }
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
