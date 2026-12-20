// #10918: Once magpie is added in Cindy, the Agents page shows the graphical
// model picker on Cindy's row and in its Details panel (reusing
// /api/agent-models/cindy), while keeping the re-import link in Details and
// preserving the "Added · magpie is a provider in Cindy" status line.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function serve(lang, box) {
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") {
      return json({
        agents: [box.agent],
        profiles: [],
        settings: { lang, theme: "light", agentOrder: ["cindy"] },
      });
    }
    if (url.pathname === "/api/agent-models/cindy") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        box.posts.push(body);
        const hid = new Set(body.hidden || []);
        for (const m of box.models) m.hidden = hid.has(m.id);
        const shown = box.models.filter((m) => !m.hidden).length;
        box.agent.models = {
          shown,
          listed: box.models.length,
          by: shown ? [{ name: "OpenAI", icon: "openai", n: shown }] : [],
          names: box.models.filter((m) => !m.hidden).map((m) => m.name),
        };
        return json({ models: box.models, count: box.agent.models, only: false });
      }
      return json({ models: box.models, left: [], ordered: false, only: false, disabledRules: 0, joins: false, own: false, ownHidden: false });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 390]) {
      test(`${engine} ${lang} ${width}px: Cindy shows graphical model picker once added`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const box = {
          posts: [],
          models: [
            { id: "openai/gpt-5", name: "GPT-5", group: "OpenAI", icon: "openai", hidden: false },
            { id: "openai/gpt-5-mini", name: "GPT-5 Mini", group: "OpenAI", icon: "openai", hidden: false },
            { id: "openai/o3", name: "o3", group: "OpenAI", icon: "openai", hidden: true },
          ],
          agent: {
            id: "cindy", name: "Cindy", icon: "cindy",
            website: "https://cindy.app",
            description: "Cindy desktop workspace",
            fields: [], own: [],
            import: "cindy://provider/import?v=1&data=test",
            added: true,
            menu: true,
            models: { shown: 2, listed: 3, by: [{ name: "OpenAI", icon: "openai", n: 2 }], names: ["GPT-5", "GPT-5 Mini"] },
          },
        };
        await page.route("**/*", serve(lang, box));
        await page.goto("http://magpie.test/?view=agents");

        const row = page.locator('#agents .row.agent[data-id="cindy"]');
        const menuBtn = row.locator("button.ag-menu");
        await menuBtn.waitFor();
        const statusBefore = (await row.locator(".ag-st-t").textContent()).trim();
        assert(statusBefore.includes("Cindy"), `expected added status naming Cindy, got ${statusBefore}`);

        // Open graphical picker from row button and hide one model
        await menuBtn.click();
        const pop = page.locator(".am-pop");
        await pop.waitFor();
        await pop.locator(".am-mr", { hasText: "GPT-5 Mini" }).click();
        for (let n = 0; n < 50 && box.posts.length === 0; n++) await new Promise((r) => setTimeout(r, 50));
        assert.equal(box.posts.length, 1);
        assert.deepEqual([...box.posts[0].hidden].sort(), ["openai/gpt-5-mini", "openai/o3"]);
        // Status line must remain "Added · magpie is a provider in Cindy", never overwritten by connectSaid
        assert.equal((await row.locator(".ag-st-t").textContent()).trim(), statusBefore);

        // Close picker and open Details: Model list chips + Pick button + Import link all appear
        await page.keyboard.press("Escape");
        await row.locator("button.ag-link").click();
        const exp = row.locator(".ag-exp");
        await exp.locator(".ag-chips button.ag-quiet").waitFor();
        assert.equal(await exp.locator(".ag-chips .ag-chip").count(), 1);
        assert(await exp.locator("button.field").count() >= 1, "re-import link button kept in Details");
        const wide = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
        assert.equal(wide, false, "no horizontal overflow");
        assert.deepEqual(errors, []);
      });
    }
  }
}
