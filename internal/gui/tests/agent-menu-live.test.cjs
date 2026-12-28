// Pi Roam reads its models file as it runs (agent.MenuLive), so its opened
// row says where the models picked show and leaves out "quit and reopen it",
// which an agent that reads its list as it starts still says; a window set
// for it is saved, not said to wait for its next start. Its provider field
// only connects it (agent.Field.Wire): what a new session starts on is Pi
// Roam's own, so there is no New sessions row. Every language, both widths.
// No backend: faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { agentRow, pickItem } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const models = { shown: 2, listed: 2, by: [{ name: "Relay", icon: "generic", n: 2 }], names: ["m1", "m2"] };
const on = { key: "provider", label: "provider", wire: true, value: "magpie", options: [{ value: "magpie", label: "magpie", icon: "magpie" }] };
const sub = { key: "subagent", label: "subagent model", value: "", options: [{ value: "relay/m1", label: "m1", ref: "relay/m1" }] };
const agents = [
  { ...agentRow("pi-roam", "Pi Roam"), icon: "pi-roam-color", menuLive: true, menu: true, models, fields: [on] },
  { ...agentRow("zcode", "ZCode"), menu: true, models, fields: [on, sub] },
];
// what each language says of a restart
const AGAIN = { en: /quit and reopen/i, zh: /重开/, "zh-TW": /重開/, ja: /再起動|開き直/, de: /neu (öffnen|starten)/i, ko: /다시/ };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(AGAIN)) for (const width of [1100, 420]) {
    test(`${engine} ${lang} ${width}px: only an agent that reads its list as it starts is said to need reopening`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await browser.newPage({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      let settings = { lang, theme: "light", visionModels: [], imageGenModels: [] };
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", async (route) => {
        const url = new URL(route.request().url()), json = (data) => route.fulfill({ json: data });
        if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
        if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
        if (url.pathname === "/api/state") return json({ agents, profiles: [], settings: { lang, theme: "light" } });
        if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
        if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
        if (url.pathname === "/api/settings/agent-contexts") {
          const { agent, contexts } = route.request().postDataJSON();
          posts.push([agent, contexts]);
          return json(settings = { ...settings, agentContexts: { ...settings.agentContexts, [agent]: contexts } });
        }
        if (url.pathname === "/api/settings") return json(settings);
        if (url.pathname === "/api/plugins") return json({ plugins: [] });
        if (url.pathname === "/api/usage/quotas") return json([]);
        if (url.pathname.startsWith("/api/")) return json({});
        const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
        const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
        try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
      });
      await page.goto("http://magpie.test/?view=agents");
      const says = async (id) => {
        const row = page.locator(`.row.agent[data-id="${id}"]`);
        await row.locator(".ag-link").click();
        const label = await page.evaluate((agent) => t("In {agent}", { agent }), agents.find((a) => a.id === id).name);
        await row.locator(".ag-exp").getByText(label, { exact: true }).waitFor();
        return (await row.locator(".ag-exp").innerText()).replace(/\s+/g, " ");
      };
      const roam = await says("pi-roam");
      assert.ok(!AGAIN[lang].test(roam), roam);
      const own = await page.evaluate(() => t("The models picked here show in {agent}'s model menu; switch among them there.", { agent: "Pi Roam" }));
      assert.ok(roam.includes(own), roam);
      const starts = await page.evaluate(() => t("New sessions"));
      const has = (id) => page.locator(`.row.agent[data-id="${id}"] .ag-exp`).getByText(starts, { exact: true }).count();
      assert.equal(await has("pi-roam"), 0, roam);
      // a window set for it: saved, said once and with no restart to wait for
      const set = async (id) => {
        const b = page.locator(`.row.agent[data-id="${id}"] .agent-window .window-all`);
        await b.click();
        await pickItem(page, page.locator(".sess-menu .pm-item", { hasText: /^\s*128K\s*$/ }));
        await page.waitForFunction((id) => document.querySelector(`.row.agent[data-id="${id}"] .agent-window .window-all`)?.textContent.includes("128K"), id);
      };
      const later = (name) => page.evaluate((agent) => t("Takes effect when {agent} next starts", { agent }), name);
      const saved = await page.evaluate(() => t("Saved"));
      await set("pi-roam");
      await page.getByText(saved, { exact: true }).first().waitFor();
      assert.equal(await page.getByText(await later("Pi Roam")).count(), 0);
      const zcode = await says("zcode");
      assert.match(zcode, AGAIN[lang]);
      assert.equal(await has("zcode"), 1, zcode);
      const picks = page.locator('.row.agent[data-id="zcode"] .ag-exp .fields .field');
      assert.deepEqual(await picks.evaluateAll((bs) => bs.map((b) => b.dataset.key)), ["subagent"]);
      await set("zcode");
      await page.getByText(await later("ZCode")).first().waitFor();
      assert.deepEqual(posts, [["pi-roam", { "*": 128000 }], ["zcode", { "*": 128000 }]]);
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the page scrolls sideways");
      assert.deepEqual(errors, []);
    });
  }
}
