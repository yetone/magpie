// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin whose registry sends nothing holds up its own button alone
// (#11353: every other Install on the page was held for the five minutes it
// waited): another installs beside it and is there at once, and one more is
// typed in the field at the page's end. After a while the waiting one's
// card says whom it waits for in place of its summary, whole and no taller
// for it, and its own page under its name; then the page says which host
// didn't answer and what to try. In Update all it is the waiting
// plugin's own row that says so, and what did go through shows as it is
// now. Every language, both engines, wide and narrow; the API is faked.
// With ARTIFACT_DIR, pictures of each in light and dark.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOST = "registry.npmjs.org";
// api.go's noAnswerSaid
const SAID = "{names} couldn't be downloaded: {host} didn't answer. Check the network or proxy, or change the npm registry under Discover, then try again.";
const listing = (pkg, name, icon, provider) => ({ package: pkg, name, icon, providers: [provider],
  summary: { en: `Your ${name} plan.`, zh: `你的 ${name} 套餐。` }, npm: { version: "1.4.0", weekly: 900, publisher: "someone" } });
const listings = [
  listing("opencode-copilot-auth", "GitHub Copilot", "githubcopilot", "github-copilot"),
  listing("opencode-gemini-auth", "Gemini", "gemini-color", "google"),
  listing("opencode-a-auth", "Alpha", "openai", "a"),
];

function server(lang, theme, run) {
  const { installed } = run;
  const state = () => ({ bun: true, bunVersion: "1.5.0", plugins: installed, movable: [] });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data, status = 200) => route.fulfill({ json: data, status });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins/updates") return json({ checked: "2026-12-06T00:00:00Z", waiting: [], updated: [] });
    if (url.pathname === "/api/plugins") {
      // as it was when asked, one held till the test lets it be
      const was = structuredClone(state()), wait = run.late;
      run.late = null;
      if (wait) await wait.over;
      return json(was);
    }
    if (url.pathname === "/api/plugins/listings") return json({ listings });
    if (url.pathname === "/api/plugins/market") return json({ listings, state: state() });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins/progress") { run.asked++; return json(run.progress); }
    const op = url.pathname.match(/^\/api\/plugins\/(add|update)$/)?.[1];
    if (op) {
      const spec = op === "add" ? route.request().postDataJSON().spec : "*";
      run.ops.push(op + " " + spec);
      // a held one is answered when the test lets it be, as magpie does
      // once the registry was silent too long
      if (run.held[spec]) return json({ error: "x", code: "no_answer", lines: JSON.stringify([{ said: SAID, names: await run.held[spec].over, host: HOST }]) }, 400);
      installed.push({ spec, version: "1.4.0", latest: "1.4.0", providers: ["X"], named: true });
      return json(state());
    }
    if (url.pathname === "/api/plugins/page") return json({ readme: "# GitHub Copilot\n\nHow to use it.", updated: "2026-09-01T00:00:00Z" });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: { installed: "Installed", installing: "Installing…", waiting: `Waiting for ${HOST}…`,
    failed: (n) => `${n} couldn't be downloaded: ${HOST} didn't answer. Check the network or proxy, or change the npm registry under Discover, then try again.` },
  zh: { installed: "已安装", installing: "安装中…", waiting: `正在等待 ${HOST}…`,
    failed: (n) => `${n} 下载失败：${HOST} 没有响应。请检查网络或代理，或在「发现」页更换 npm 源后重试。` },
  "zh-TW": { installed: "已安裝", installing: "安裝中…", waiting: `正在等待 ${HOST}…`,
    failed: (n) => `${n} 下載失敗：${HOST} 沒有回應。請檢查網路或代理，或在「發現」頁更換 npm 來源後重試。` },
  ja: { installed: "インストール済み", installing: "インストール中…", waiting: `${HOST} の応答待ち…`,
    failed: (n) => `${n} をダウンロードできませんでした。${HOST} から応答がありません。ネットワークまたはプロキシを確認するか、「発見」で npm レジストリを変更して、もう一度お試しください。` },
  de: { installed: "Installiert", installing: "Wird installiert…", waiting: `Warten auf ${HOST}…`,
    failed: (n) => `${n} konnte nicht heruntergeladen werden: ${HOST} antwortet nicht. Prüfen Sie Netzwerk oder Proxy, oder ändern Sie unter „Entdecken“ die npm-Registry, und versuchen Sie es erneut.` },
};

const shots = process.env.ARTIFACT_DIR;
const until = async (what, ok) => {
  for (let i = 0; i < 400; i++) { if (await ok()) return; await new Promise((r) => setTimeout(r, 25)); }
  assert.fail("never came: " + what);
};
// a request the test answers, when it calls fail: an install or update with
// the registry's silence for names, a list as it was
const held = () => { const h = {}; h.over = new Promise((r) => { h.fail = r; }); return h; };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a plugin waiting for its registry holds up its own button alone", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) for (const width of [980, 420]) for (const theme of shots ? ["light", "dark"] : ["light"]) {
      await t.test(`${lang} ${width} ${theme}`, async (st) => {
        const w = L[lang];
        const run = { ops: [], asked: 0, progress: { done: 0, total: 0 }, held: { "opencode-copilot-auth": held(), "npm:typed": held(), "*": held() },
          installed: [
            { spec: "opencode-b-auth", providers: ["B"], version: "2.0.0", latest: "2.1.0", named: true },
            { spec: "opencode-c-auth", providers: ["C"], version: "0.3.0", latest: "0.4.0", named: true },
            { spec: "opencode-off-auth", providers: ["O"], version: "0.1.0", latest: "0.1.0", off: true, named: true },
          ] };
        const ctx = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce", colorScheme: theme });
        const page = await ctx.newPage();
        st.after(() => ctx.close());
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.addInitScript(() => { try { localStorage.setItem("magpie.pluginTab", "discover"); } catch {} });
        await page.route("**/*", server(lang, theme, run));
        await page.goto("http://magpie.test/?view=plugins");
        const view = page.locator("#view-plugins"), status = page.locator("#status");
        // a picture once what moves has stopped; without the toast, where the
        // one before still shows over what the picture is of
        const shot = async (name, style = "#status { visibility: hidden }") => {
          if (!shots || !["en", "zh"].includes(lang)) return;
          await page.evaluate(() => new Promise((r) => requestAnimationFrame(r)).then(() => Promise.allSettled(document.getAnimations().filter((a) => a.effect.getComputedTiming().endTime < Infinity).map((a) => a.finished))));
          await page.screenshot({ path: path.join(shots, `${name}-${lang}-${width}-${theme}-${engine}.png`), style });
        };
        const card = (pkg) => view.locator(`.pm-card[data-pkg="${pkg}"]`).first();
        const waiting = card("opencode-copilot-auth"), other = card("opencode-gemini-auth"), third = card("opencode-a-auth");

        await waiting.locator(".pm-act.get").click();
        const btn = waiting.locator(".pm-act.busy");
        await btn.waitFor();
        assert.equal((await btn.innerText()).trim(), w.installing);
        // beside it: two more installed, and there at once; the first's list,
        // read before the second was in, comes last and takes neither back
        const late = run.late = held();
        await other.locator(".pm-act.get").click();
        await until("the first's list is read", () => !run.late);
        await third.locator(".pm-act.get").click();
        for (const c of [other, third]) await c.locator(":is(.pm-act.get, .pm-act.busy)").waitFor({ state: "detached" });
        const read = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/plugins");
        late.fail();
        await (await read).finished();
        await page.evaluate(() => new Promise((r) => setTimeout(r, 100)));
        for (const c of [other, third]) assert.equal(await c.locator(":is(.pm-act.get, .pm-act.busy)").count(), 0, "installed, whatever an earlier list says");
        assert.deepEqual(run.ops, ["add opencode-copilot-auth", "add opencode-gemini-auth", "add opencode-a-auth"]);
        assert.equal((await btn.innerText()).trim(), w.installing, "the first still waits");
        // a while later it says whom for in its summary's place, all of it to
        // be read, its name and the card's height as they were
        const words = () => waiting.evaluate((c) => [...c.querySelectorAll(".pm-sum")].filter((p) => p.checkVisibility()).map((p) => p.textContent));
        const about = await words(), tall = await waiting.evaluate((c) => c.offsetHeight);
        assert.equal(about.length, 1);
        run.progress = { done: 0, total: 0, waiting: { "opencode-copilot-auth": HOST } };
        await until("whom it waits for", async () => (await words()).join() === w.waiting);
        assert.equal((await btn.innerText()).trim(), w.installing);
        const fits = await waiting.evaluate((c) => {
          const cut = (n) => n.scrollWidth > n.clientWidth || n.scrollHeight > n.clientHeight;
          return { words: cut(c.querySelector(".pm-hang")), name: cut(c.querySelector(".pm-name b")), tall: c.offsetHeight, wide: document.documentElement.scrollWidth - innerWidth };
        });
        assert.deepEqual(fits, { words: false, name: false, tall, wide: 0 });
        await waiting.evaluate((c) => c.scrollIntoView({ block: "center" }));
        await shot("card");
        // the field at the page's end takes another, and says the same
        const field = view.locator(".pm-manual .pm-minput"), go = view.locator(".pm-manual button[type=submit]");
        await field.scrollIntoViewIfNeeded();
        assert.equal(await go.isDisabled(), false, "another can be typed beside it");
        await field.fill("npm:typed");
        await go.click();
        run.progress = { done: 0, total: 0, waiting: { "opencode-copilot-auth": HOST, "npm:typed": HOST } };
        const label = view.locator(".pm-manual .pm-mlabel");
        await until("whom the typed one waits for", async () => (await label.innerText()).trim() === w.waiting);
        assert.equal((await go.innerText()).trim(), w.installing);
        assert.ok(await field.evaluate((n) => n.scrollWidth <= n.clientWidth), "what was typed can be read");
        await shot("field");
        run.held["npm:typed"].fail("typed");
        await until("the typed one's failure", async () => (await status.textContent()) === w.failed("typed"));
        assert.equal(await go.isDisabled(), false);
        assert.equal(await field.inputValue(), "npm:typed", "kept, to try again");
        assert.notEqual((await label.innerText()).trim(), w.waiting);
        // its own page says whom for under its name, till it is given up
        await waiting.locator(".pm-name").click();
        const by = async () => (await page.locator(".pm-detail .pm-who .pm-by:visible").allInnerTexts()).join();
        await until("whom its page says", async () => await by() === w.waiting);
        assert.ok(await page.locator(".pm-detail .pm-hang").evaluate((n) => n.scrollWidth <= n.clientWidth && n.scrollHeight <= n.clientHeight), "all of it to be read");
        await shot("page");
        run.progress = { done: 0, total: 0 };
        run.held["opencode-copilot-auth"].fail("opencode-copilot-auth");
        await until("whose it is again", async () => (await by()).includes("opencode-copilot-auth"));
        await page.keyboard.press("Escape");
        await page.locator("#modal .pm-detail").waitFor({ state: "detached" });
        // and why, and its Install back
        await waiting.locator(".pm-act.get").waitFor();
        await until("the failure", async () => (await status.textContent()) === w.failed("opencode-copilot-auth"));
        assert.deepEqual(await words(), about, "its summary again");
        await waiting.evaluate((c) => c.scrollIntoView({ block: "center" }));
        await shot("failed", "");
        // no more asking once nothing is downloaded
        await page.waitForTimeout(700);
        const asked = run.asked;
        await page.waitForTimeout(1100);
        assert.equal(run.asked, asked, "no asking once done");

        // Update all: the row that waits says whom for, and no other
        await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: w.installed }).first().click();
        const bar = view.locator(".pm-updates");
        await bar.waitFor();
        await bar.locator(".pm-up").click();
        run.progress = { done: 1, total: 3, waiting: { "opencode-b-auth": HOST } };
        const ups = view.locator(".pm-row .pm-up");
        await until("a row that says whom it waits for", async () => (await ups.allInnerTexts()).some((s) => s.trim() === w.waiting));
        const rows = await view.locator(".pm-row").evaluateAll((rs, host) => rs.map((r) => ({ over: r.scrollWidth - r.clientWidth, host: r.textContent.includes(host) })), HOST);
        assert.equal(rows.filter((r) => r.host).length, 1, JSON.stringify(rows));
        assert.ok(rows.every((r) => r.over <= 0), "inside its row: " + JSON.stringify(rows));
        await shot("update");
        run.installed.find((e) => e.spec === "opencode-c-auth").version = "0.4.0";
        run.progress = { done: 0, total: 0 };
        run.held["*"].fail("opencode-b-auth");
        await until("the update's failure", async () => (await status.textContent()) === w.failed("opencode-b-auth"));
        assert.equal(await ups.count(), 1, "the one that went through shows as it is now");
        assert.deepEqual(errors, []);
      });
    }
  });
}
