// A long provider name keeps its count inside the agent's Model list
// (#8641, Tsonglew), with several badges and Pick still usable (star-736).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const providers = ["OpenAI", "Anthropic", "Google AI Studio", "DeepSeek", "OpenRouter", "GitHub Copilot", "DeepSeekV41FlashProductionWestEuropeTeamDeploymentPrimaryFallback"];
const models = providers.flatMap((name, i) => Array.from({ length: i === 6 ? 12 : 1 }, (_, j) => ({ id: `provider-${i}/model-${j}`, name: `Model ${i + 1}-${j + 1}`, group: name, icon: "generic", inUse: i === 0 })));

function serve(lang) {
  const state = {
    agents: [{
      id: "pi", name: "Pi", path: "~/.pi/agent/settings.json", icon: "generic", wired: true,
      telemetry: { file: "~/.pi/agent/settings.json" },
      fields: [{ key: "model", label: "model", value: "magpie/provider-0/model-0", options: models.map((m) => ({ value: "magpie/" + m.id, label: m.name, ref: m.id, group: m.group })) }],
      models: { shown: models.length, listed: models.length, by: providers.map((name, i) => ({ name, icon: "generic", n: i === 6 ? 12 : 1 })) },
    }],
    profiles: [], settings: { lang, theme: "light", textSize: 100 },
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: false, textSize: 100 })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(state.settings);
    if (url.pathname === "/api/agents/preview/pi") return json({ changes: [{ path: "~/.pi/agent/settings.json", lines: [] }, { path: "~/.pi/agent/models.json", lines: [] }] });
    if (url.pathname === "/api/agent-models/pi") return json({ models });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",")) {
    test(`${engine} ${lang}: provider badges and counts fit with a usable model-list Pick`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await browser.newPage({ viewport: { width: 420, height: 900 }, reducedMotion: "reduce" });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=agents");
      const row = page.locator('.row.agent[data-id="pi"]');
      await row.locator(".ag-link").click();
      const pick = row.locator(".ag-chips .ag-quiet");
      await pick.waitFor();
      await row.locator(".ag-foot .ag-quiet:not(.red)").waitFor();
      for (const width of [420, 560, 600, 601, 868, 1100]) await t.test(`${width}px`, async (st) => {
        st.after(async () => {
          const pop = page.locator(".am-pop:not(.leaving)");
          if (await pop.count()) {
            await page.keyboard.press("Escape");
            await pop.waitFor({ state: "detached" });
          }
        });
        await page.setViewportSize({ width, height: 900 });
        await page.waitForFunction(() => document.getAnimations().length === 0);
        const bounds = await pick.evaluate((button) => {
          const box = (e) => { const r = e.getBoundingClientRect(); return { left: r.left, right: r.right, top: r.top, bottom: r.bottom }; };
          return {
            pick: box(button), row: box(button.closest(".row.agent")),
            chips: [...button.parentElement.querySelectorAll(".ag-chip")].map((c) => {
              const count = c.querySelector(".n"), text = document.createRange();
              text.selectNodeContents(count);
              return { ...box(c), count: box(count), countLines: text.getClientRects().length, fits: c.scrollWidth <= c.clientWidth + 1 && c.scrollHeight <= c.clientHeight + 1 };
            }),
          };
        });
        const where = `${engine} ${lang} ${width}px: ${JSON.stringify(bounds)}`;
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-model-badges.png`) });
        }
        assert(bounds.pick.left >= bounds.row.left && bounds.pick.right <= bounds.row.right - 8 && bounds.pick.right <= width, `Pick must stay inside the agent card: ${where}`);
        assert.equal(bounds.chips.length, 7);
        for (const chip of bounds.chips) {
          assert(chip.left >= bounds.row.left && chip.right <= bounds.row.right - 8, `provider badge must stay inside the agent card: ${where}`);
          assert(chip.fits && chip.count.right <= chip.right && chip.count.left >= chip.left && chip.countLines === 1, `the full provider name and count must fit the badge: ${where}`);
        }
        // Pick takes the pointer at its middle (the trial is Playwright's hit
        // test), and opens on its click. In WebKit at 868px a real press
        // sometimes moves Pick 32-56px between mousedown and mouseup, as the
        // focus goes from Pick to the view, so the click lands on the card:
        // that is the page's own bug (#9510), not the badges'
        await pick.click({ trial: true });
        await pick.dispatchEvent("click");
        const pop = page.locator(".am-pop:not(.leaving)");
        await pop.locator(".am-mr").last().waitFor();
        for (const fold of await pop.locator('.am-fold[aria-expanded="false"]').all()) await fold.click();
        assert.equal(await pop.locator(".am-mr").count(), 18, `Pick opens all providers' models: ${where}`);
        assert.deepEqual(errors, []);
      });
    });
  }
}
