// Run with Node's test runner and Playwright on the module path; see README.md.
// sppp on Discord: magpie web on a server, opened before DeepSeek Harness
// was installed there, was in gateway mode (no agents here) and stayed in
// it with dsh installed: the terminal opened after listed dsh, the page
// listed no agent until it was reloaded. Only Settings' read said gateway
// mode had turned. Every state read says it now (gatewayMode, and why), so
// the page back in front (a focus) leaves gateway mode once an agent is
// found, staying on the page it is on, and goes back to it once the last
// is gone, the Agents page staying to say how to install one (WaiooT on
// X). A state read that doesn't say (the app's window, a page another
// magpie serves) changes nothing. English and Chinese, at 1100px and 420px;
// no backend, the API is faked here. MAGPIE_ASSETS selects older assets to
// see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { agentRow } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

// here: what the fake magpie finds now; says: whether its state read
// carries gatewayMode (magpie web's own page) or not (the app's window)
function server(lang, here, { web = true, says = true } = {}) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const gw = !here.agents;
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}${web && gw ? ',gateway:true,gatewayWhy:"no-agents"' : ""}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") {
      if (req.url().includes("last=1")) return json(null);
      return json({ agents: here.agents ? [agentRow("dsh", "DeepSeek Harness")] : [], profiles: [], settings: { lang, theme: "light" }, fx: { rate: 7.2 }, ...(says ? { gatewayMode: gw, ...(gw ? { gatewayWhy: "no-agents" } : {}) } : {}) });
    }
    if (url.pathname === "/api/settings") return json({ lang, theme: "light", web, gatewayMode: "", gatewayOn: web && says && gw, gatewayWhy: web && says && gw ? "no-agents" : "", fx: { rate: 7.2 } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const agentsTab = (page) => page.evaluate(() => !document.querySelector('#nav button[data-view="agents"]').hidden);
const viewShown = (page) => page.evaluate(() => [...document.querySelectorAll("main.view")].filter((v) => !v.hidden).map((v) => v.id));
// the page back in front, as after running magpie tui in a terminal
async function back(page) {
  const asked = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/state");
  await page.evaluate(() => dispatchEvent(new Event("focus")));
  await asked;
  await page.waitForTimeout(300);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: gateway mode follows the agents found`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      for (const width of [1100, 420]) {
        const where = `${engine} ${lang} ${width}px`;
        const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const here = { agents: false };
        await page.route("**/*", server(lang, here));
        await page.goto("http://magpie.test/");
        await page.waitForSelector("#nav button.on");
        assert.equal(await page.evaluate(() => document.body.classList.contains("gateway-mode")), true, where);
        assert.equal(await agentsTab(page), true, `${where}: no agents, the Agents tab to install one from`);
        assert.deepEqual(await viewShown(page), ["view-providers"], `${where}: opens on Providers`);

        // dsh installed: gateway mode ends, the page stays where it is
        here.agents = true;
        await back(page);
        await page.waitForFunction(() => !document.body.classList.contains("gateway-mode"));
        assert.equal(await agentsTab(page), true, where);
        assert.deepEqual(await viewShown(page), ["view-providers"], `${where}: stays on Providers`);

        // and the Agents page lists it
        await page.evaluate(() => document.querySelector('#nav button[data-view="agents"]').click());
        await page.locator('.row.agent[data-id="dsh"]').waitFor();
        assert.deepEqual(await viewShown(page), ["view-agents"], `${where}: Agents opens`);

        // the last agent gone: gateway mode again, the Agents page staying,
        // saying none is found
        here.agents = false;
        await back(page);
        await page.waitForFunction(() => document.body.classList.contains("gateway-mode"));
        await page.locator("#agents .empty-state").waitFor();
        assert.equal(await agentsTab(page), true, where);
        assert.deepEqual(await viewShown(page), ["view-agents"], `${where}: Agents stays`);
        assert.deepEqual(errors, [], where);
        await context.close();
      }
    }

    // a state read that doesn't say leaves the page as it is
    for (const [web, name] of [[true, "page another magpie serves"], [false, "window"]]) {
      const where = `${engine} ${name}`;
      const context = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const here = { agents: true };
      await page.route("**/*", server("en", here, { web, says: false }));
      await page.goto("http://magpie.test/");
      await page.waitForSelector("#nav button.on");
      assert.equal(await agentsTab(page), true, where);
      here.agents = false;
      await back(page);
      assert.equal(await agentsTab(page), true, `${where}: unchanged`);
      assert.deepEqual(errors, [], where);
      await context.close();
    }
  });
}
