// Run with Node's test runner and Playwright on the module path; see README.md.
// magpie's folder on NFS, SMB or another network filesystem (kitemoon_X on
// X: /config on an NFS-backed Kubernetes volume, its SQLite files
// corrupted): /api/state's netfs names it, and the page tells the user
// once which folder, on what, and to keep it on a local disk or block
// storage. A later load doesn't tell it again, and a local disk tells
// nothing. In every language, Chromium and WebKit, at a narrow width; the
// API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function serve(lang, ctl) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light"};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") {
      ctl.states++;
      return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, netfs: ctl.netfs });
    }
    if (url.pathname === "/api/whatsnew") return json({ show: false, releases: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// what each language says: the folder on its filesystem, and what to do
const words = {
  en: ["/config/magpie is on NFS", "block storage"],
  zh: ["/config/magpie 在 NFS 上", "块存储"],
  "zh-TW": ["/config/magpie 在 NFS 上", "區塊儲存"],
  ja: ["/config/magpie は NFS", "ブロックストレージ"],
  de: ["/config/magpie liegt auf NFS", "Blockspeicher"],
  ko: ["/config/magpie이(가) 네트워크 파일 시스템인 NFS", "블록 스토리지"],
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, [where, todo]] of Object.entries(words)) {
    test(`${engine} ${lang}: magpie's folder on NFS is told once`, async () => {
      const browser = await { chromium, webkit }[engine].launch();
      try {
        const page = await browser.newPage({ viewport: { width: 420, height: 760 } });
        const ctl = { states: 0, netfs: [{ dir: "/config/magpie", fs: "NFS" }] };
        await page.route("**/*", serve(lang, ctl));
        await page.goto("http://magpie.test/");
        const st = page.locator("#status");
        await st.filter({ hasText: where }).waitFor({ timeout: 10000 });
        const said = await st.textContent();
        assert.ok(said.includes(todo), said);
        assert.ok(said.includes("ReadWriteOnce"), said);
        // a warning (a long line also floats wrapped, "lift", #4320)
        assert.ok((await st.getAttribute("class")).split(" ").includes("warn"));
        // narrow: the pill stays in the window
        const box = await st.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= 420 + 1, JSON.stringify(box));

        // loaded again: not told again
        await page.evaluate(() => { const s = document.querySelector("#status"); s.textContent = ""; s.className = "status"; });
        const before = ctl.states;
        await page.evaluate(() => load());
        assert.ok(ctl.states > before);
        assert.equal(await st.textContent(), "");
      } finally {
        await browser.close();
      }
    });

    test(`${engine} ${lang}: a local disk tells nothing`, async () => {
      const browser = await { chromium, webkit }[engine].launch();
      try {
        const page = await browser.newPage({ viewport: { width: 420, height: 760 } });
        const ctl = { states: 0, netfs: undefined };
        await page.route("**/*", serve(lang, ctl));
        await page.goto("http://magpie.test/");
        await page.waitForFunction(() => typeof state !== "undefined" && state && Array.isArray(state.agents), null, { timeout: 10000 });
        await page.evaluate(() => load());
        const said = await page.locator("#status").textContent();
        assert.ok(!said.includes("/config/magpie"), said);
      } finally {
        await browser.close();
      }
    });
  }
}
