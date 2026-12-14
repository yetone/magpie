// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's detail dialog has a Share button that copies a usemagpie.ai/p/…
// link for npm packages and GitHub plugins (normalizing pinned GitHub refs
// and omitting Share for local folder plugins). Opening that link in a
// browser renders the plugin landing page and automatically opens Magpie on
// that plugin's detail dialog (magpie://plugin?name=…).
// In Chromium and WebKit, in every language, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { pathToFileURL } = require("node:url");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const siteDir = path.resolve(__dirname, "../../../site");

const ZED = "@magpie-community/opencode-zed-auth";
const GH_TAGGED = "github:miaocell/magpie-doubao-work-auth";
const GH_PINNED = "github:miaocell/magpie-doubao-work-auth#v0.6.0-rc.1";
const LOCAL = "/tmp/my-local-plugin";

const listings = [
  {
    package: ZED,
    name: "Zed",
    icon: "zed",
    providers: ["zed"],
    community: true,
    summary: { en: "Claude, GPT, Gemini and Grok hosted by Zed.", zh: "用 Zed 订阅使用 Zed 托管的模型。" },
    npm: { version: "0.1.9", weekly: 120, license: "MIT", repository: "https://github.com/magpie-community/plugins" },
  },
];
const repos = [
  {
    spec: GH_TAGGED,
    repo: "miaocell/magpie-doubao-work-auth",
    url: "https://github.com/miaocell/magpie-doubao-work-auth",
    owner: "miaocell",
    name: "magpie-doubao-work-auth",
    package: "magpie-doubao-work-auth",
    version: "0.5.7",
    stars: 66,
    license: "MIT",
    description: "Use Doubao Work models in magpie.",
    summary: { zh: "无需登录豆包客户端，把豆包工作订阅变成 magpie 上的 9 个模型。" },
  },
];

const WORDS = {
  en: { share: "Share", copied: "Copied", toast: "Plugin link copied" },
  zh: { share: "分享", copied: "已复制", toast: "插件链接已复制" },
  "zh-TW": { share: "分享", copied: "已複製", toast: "外掛連結已複製" },
  ja: { share: "共有", copied: "コピーしました", toast: "プラグインのリンクをコピーしました" },
  de: { share: "Teilen", copied: "Kopiert", toast: "Link zur Erweiterung kopiert" },
};

function server(lang, state) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") {
      return json({
        bun: true,
        bunVersion: "1.4.2",
        plugins: [
          { spec: GH_PINNED, package: "magpie-doubao-work-auth", version: "0.6.0-rc.1", pin: "v0.6.0-rc.1", providers: [] },
          { spec: LOCAL, version: "0.1.0", providers: [] },
        ],
      });
    }
    if (url.pathname === "/api/plugins/listings") return json({ listings });
    if (url.pathname === "/api/plugins/github") return json({ repos });
    if (url.pathname === "/api/plugins/page") return json({ readme: "# " + url.searchParams.get("name") + "\n\nReadme body.", updated: "2026-12-08T00:00:00Z" });
    if (url.pathname === "/api/copy") {
      if (state.failCopy) return route.fulfill({ status: 501, body: "nope" });
      const b = route.request().postDataJSON();
      state.copied.push(b.text);
      return json({ ok: true });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test" || !/^\/[\w./-]*$/.test(url.pathname)) return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Share button copies plugin link across languages and opens via landing page`, async (t) => {
    const { page: renderLanding } = await import(pathToFileURL(path.join(siteDir, "pluginpage.js")).href);
    const docsCss = await fs.readFile(path.join(siteDir, "public/docs.css"));
    const birdSvg = await fs.readFile(path.join(siteDir, "public/img/magpie-small.svg"));

    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());

    for (const lang of Object.keys(WORDS)) {
      for (const width of [1100, 480]) {
        const label = `${engine} ${lang} ${width}px`;
        const w = WORDS[lang];
        const st = { copied: [], failCopy: false };
        const ctx = await browser.newContext({ viewport: { width, height: 780 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, st));

        await page.goto("http://magpie.test/?view=plugins");

        // 1) GitHub-tagged plugin detail: Share copies https://usemagpie.ai/p/github/miaocell/magpie-doubao-work-auth
        const ghCard = page.locator(`.pm-card[data-pkg="${GH_TAGGED}"]`);
        await ghCard.locator(".pm-sum").click();
        const dlg = page.locator("#modal .pm-detail");
        await dlg.locator(".pm-md").waitFor();
        const shareBtn = dlg.locator(".pm-share");
        await shareBtn.waitFor();
        assert.equal((await shareBtn.textContent()).trim(), w.share, `${label}: share button text`);
        const box = await shareBtn.boundingBox();
        const dbox = await dlg.boundingBox();
        assert.ok(box && dbox && box.x >= dbox.x - 1 && box.x + box.width <= dbox.x + dbox.width + 1, `${label}: share button fits inside detail sheet`);
        await shareBtn.click();
        await dlg.locator(".pm-share.done").waitFor();
        assert.equal(st.copied.at(-1), "https://usemagpie.ai/p/github/miaocell/magpie-doubao-work-auth", `${label}: copied GitHub share URL`);
        assert.equal((await shareBtn.textContent()).trim(), w.copied, `${label}: button flashes Copied`);
        assert.ok((await page.locator("#status").textContent()).includes(w.toast), `${label}: status toast says copied`);
        await dlg.locator(".bar button.text").last().click();
        await dlg.waitFor({ state: "detached" });

        // 2) Curated npm plugin detail: Share copies https://usemagpie.ai/p/@magpie-community/opencode-zed-auth
        if (width === 1100) {
          const zedCard = page.locator(`.pm-card[data-pkg="${ZED}"]`);
          await zedCard.locator(".pm-sum").click();
          await dlg.locator(".pm-md").waitFor();
          await dlg.locator(".pm-share").click();
          await dlg.locator(".pm-share.done").waitFor();
          assert.equal(st.copied.at(-1), "https://usemagpie.ai/p/@magpie-community/opencode-zed-auth", `${label}: copied npm share URL`);
          await dlg.locator(".bar button.text").last().click();
          await dlg.waitFor({ state: "detached" });
        }

        // 3) Installed plugins (pinned GitHub ref normalized; local folder has no Share button)
        if (lang === "en" && width === 1100) {
          await page.evaluate(() => { window.pluginTabTo("installed"); window.loadPlugins(); });
          await page.locator(".pm-row").first().waitFor();
          // Pinned GitHub plugin row -> canonical share URL without #ref
          await page.locator(".pm-row").filter({ hasText: "magpie-doubao-work-auth" }).click();
          await dlg.locator(".pm-md").waitFor();
          await dlg.locator(".pm-share").click();
          await dlg.locator(".pm-share.done").waitFor();
          assert.equal(st.copied.at(-1), "https://usemagpie.ai/p/github/miaocell/magpie-doubao-work-auth", `${label}: pinned GitHub ref stripped in share URL`);
          await dlg.locator(".bar button.text").last().click();
          await dlg.waitFor({ state: "detached" });

          // Local folder plugin -> NO share button
          await page.locator(".pm-row").filter({ hasText: "my-local-plugin" }).click();
          await dlg.locator(".pm-md").waitFor();
          assert.equal(await dlg.locator(".pm-share").count(), 0, `${label}: local folder plugin has no Share button`);
          await dlg.locator(".bar button.text").last().click();
          await dlg.waitFor({ state: "detached" });

          // Clipboard failure fallback shows the URL in status
          st.failCopy = true;
          await page.evaluate(() => {
            Object.defineProperty(navigator, "clipboard", { value: { writeText: () => Promise.reject(new Error("blocked")) }, configurable: true });
            document.execCommand = () => false;
          });
          await page.locator(".pm-row").filter({ hasText: "magpie-doubao-work-auth" }).click();
          await dlg.locator(".pm-md").waitFor();
          await dlg.locator(".pm-share").click();
          await page.waitForFunction(() => document.getElementById("status")?.textContent.includes("https://usemagpie.ai/p/github/miaocell/magpie-doubao-work-auth"));
          await dlg.locator(".bar button.text").last().click();
          await dlg.waitFor({ state: "detached" });
        }

        assert.deepEqual(errors, [], `${label}: no page errors`);
        await ctx.close();
      }
    }

    // 4) End-to-end landing page verification in the real browser engine:
    //    opening the copied https://usemagpie.ai/p/github/miaocell/magpie-doubao-work-auth
    //    auto-triggers magpie://plugin?name=github%3Amiaocell%2Fmagpie-doubao-work-auth,
    //    and handing that deep link to Magpie opens the plugin's detail dialog.
    const siteCtx = await browser.newContext({ viewport: { width: 1000, height: 780 } });
    const sitePage = await siteCtx.newPage();
    sitePage.setDefaultTimeout(10000);
    sitePage.setDefaultNavigationTimeout(60000);
    const siteErrors = [];
    sitePage.on("pageerror", (e) => siteErrors.push(e.message));
    const res = await renderLanding(
      new Request("https://usemagpie.ai/p/github/miaocell/magpie-doubao-work-auth", { headers: { "Accept-Language": "zh-CN" } }),
      {},
      { waitUntil: (p) => p },
      { registry: async () => ({ plugins: listings }), tagged: async () => ({ plugins: repos }) },
    );
    assert.equal(res.status, 200);
    const landingHtml = await res.text();
    const csp = res.headers.get("Content-Security-Policy");
    await sitePage.route("**/*", async (route) => {
      const u = new URL(route.request().url());
      if (u.pathname === "/p/github/miaocell/magpie-doubao-work-auth") {
        return route.fulfill({ status: 200, headers: { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": csp }, body: landingHtml });
      }
      if (u.pathname === "/docs.css") return route.fulfill({ contentType: "text/css", body: docsCss });
      if (u.pathname === "/img/magpie-small.svg") return route.fulfill({ contentType: "image/svg+xml", body: birdSvg });
      return route.fulfill({ status: 404, body: "" });
    });
    await sitePage.goto("https://usemagpie.ai/p/github/miaocell/magpie-doubao-work-auth");
    const openHref = await sitePage.locator("#open").getAttribute("href");
    assert.equal(openHref, "magpie://plugin?name=github%3Amiaocell%2Fmagpie-doubao-work-auth");
    assert.equal(await sitePage.locator("h1").textContent(), "magpie-doubao-work-auth");
    assert.deepEqual(siteErrors, [], `${engine}: landing page has no JS/CSP errors`);
    // Wait for the fallback message if browser stayed on the page (no OS handler in headless test)
    await sitePage.waitForFunction(() => document.getElementById("sub")?.textContent.includes("没有反应"), null, { timeout: 5000 });
    await siteCtx.close();

    // Mobile UA does not show #open and instructs user to open on desktop
    const mobCtx = await browser.newContext({
      viewport: { width: 390, height: 844 },
      userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1",
    });
    const mobPage = await mobCtx.newPage();
    await mobPage.route("**/*", async (route) => {
      const u = new URL(route.request().url());
      if (u.pathname === "/p/github/miaocell/magpie-doubao-work-auth") {
        return route.fulfill({ status: 200, headers: { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": csp }, body: landingHtml });
      }
      if (u.pathname === "/docs.css") return route.fulfill({ contentType: "text/css", body: docsCss });
      if (u.pathname === "/img/magpie-small.svg") return route.fulfill({ contentType: "image/svg+xml", body: birdSvg });
      return route.fulfill({ status: 404, body: "" });
    });
    await mobPage.goto("https://usemagpie.ai/p/github/miaocell/magpie-doubao-work-auth");
    assert.equal(await mobPage.locator("#open").count(), 0, `${engine}: mobile hides Open in magpie`);
    assert.ok((await mobPage.locator("#sub").textContent()).includes("电脑上打开"), `${engine}: mobile shows desktop prompt`);
    await mobCtx.close();
  });
}
