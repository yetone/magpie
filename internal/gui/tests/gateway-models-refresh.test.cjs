// Run with Node's test runner and Playwright on the module path; see README.md.
// Viewing the Gateway page's models, then changing a provider's ticked chat or
// media models (or switching the provider off) on the Providers page, or
// changing an agent's picked model on Agents, updates the Gateway page as soon
// as the reader switches back to it — without having to click a kind tab to
// force a redraw. Meanwhile, a background /api/providers read on Gateway where
// only seen timestamps moved still leaves the model rows in place. A language
// changed elsewhere while the page is open draws it again in that language.
// Chromium and WebKit, every language, wide (1100px) and narrow (420px);
// BROWSER, LANGS and WIDTHS narrow a run, MAGPIE_ASSETS selects older assets.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];

const MARVIS_MODELS = [
  { id: "deepseek-v4-pro-external", name: "deepseek-v4-pro-external", context: 1000000 },
  { id: "deepseek-v4.1-flash-official", name: "deepseek-v4.1-flash-official", context: 1000000 },
  { id: "deepseek-v4-flash-official", name: "deepseek-v4-flash-official", context: 1000000 },
  { id: "deepseek-v4-pro-official", name: "deepseek-v4-pro-official", context: 1000000 },
];
const DRAW_IDS = ["img-1", "img-2"];

function buildProviders(st) {
  const chosenSet = new Set(st.chosen);
  const hiddenSet = new Set(st.hiddenDrawers);
  const marvisModels = MARVIS_MODELS.map((m) => ({ ...m, on: chosenSet.has(m.id) }));
  const codex = {
    id: "codex", name: "ChatGPT", icon: "codex", host: "", chat: "", responses: "", anthropic: "", catalog: "",
    models: [{ id: "gpt-6-luna", name: "GPT-6 Luna", on: true, context: 272000 }],
    chosen: [], fetched: st.fetched, agents: [], fallback: [], headers: {},
    key: { set: false, masked: "", optional: true }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true,
    account: { agent: "codex", agentName: "Codex", agentIcon: "codex", user: "dev@example.com", logins: [{ user: "dev@example.com", active: true, on: true, seen: st.seen }] },
  };
  const marvis = {
    id: "marvis", name: "腾讯 Marvis TENCENT", icon: "generic", host: "api.marvis.test", chat: "https://api.marvis.test/v1", responses: "", anthropic: "", catalog: "",
    off: st.marvisOff,
    models: marvisModels, chosen: st.chosen, fetched: st.fetched, agents: [], fallback: [], headers: {},
    key: { set: true, masked: "sk-…mv", optional: false }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true,
    draws: DRAW_IDS.length, drawIds: DRAW_IDS, hiddenDrawers: st.hiddenDrawers,
  };
  const chatCount = 1 + (st.marvisOff ? 0 : marvisModels.filter((m) => m.on).length);
  const media = [
    ...(st.marvisOff ? [] : DRAW_IDS.filter((id) => !hiddenSet.has(id)).map((id) => ({
      kind: "image", id: `marvis/${id}`, name: id, provider: "marvis", path: "/v1/images/generations",
    }))),
    { kind: "transcription", id: "codex/whisper-1", name: "Whisper", provider: "codex", path: "/v1/audio/transcriptions" },
  ];
  return {
    providers: [codex, marvis],
    presets: [],
    excluded: [],
    deciders: [],
    plugins: [],
    gateway: {
      running: true, window: true, mine: true, url: "http://127.0.0.1:3999",
      models: chatCount, calls: [], groups: [], decisionGroups: [], media,
    },
  };
}

function serve(lang, st) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: st.lang || lang, theme: "light", textSize: 100 } });
    if (url.pathname === "/api/settings") return json({ lang, theme: "light", textSize: 100, lanURLs: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(buildProviders(st));
    if (url.pathname === "/api/provider/save") {
      const body = req.postDataJSON();
      if (Array.isArray(body.models)) st.chosen = body.models;
      if (Array.isArray(body.hiddenDrawers)) st.hiddenDrawers = body.hiddenDrawers;
      return json(buildProviders(st));
    }
    if (url.pathname === "/api/provider/off") {
      st.marvisOff = true;
      return json(buildProviders(st));
    }
    if (url.pathname === "/api/agents-off") return json({ off: [], keep: st.keep });
    if (url.pathname === "/api/caller-keys") return json({ keys: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [], models: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

async function openView(page, v) {
  const b = page.locator(`#nav button[data-view="${v}"]`);
  if (!(await page.evaluate(() => document.body.classList.contains("side-nav")) && (await b.isVisible()))) {
    await page.locator("#sideToggle").click();
  }
  await b.click();
  await page.waitForFunction((v) => !document.getElementById("view-" + v).hidden, v);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Gateway models refresh when returning from Providers or Agents`, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const width of WIDTHS) {
        await t.test(`${lang} ${width}px`, async (stTest) => {
          const st = {
            fetched: new Date(Date.now() - 3600e3).toISOString(),
            seen: "2026-12-25T10:00:00Z",
            chosen: MARVIS_MODELS.map((m) => m.id),
            hiddenDrawers: [],
            marvisOff: false,
            keep: {},
          };
          const context = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" });
          stTest.after(() => context.close());
          const page = await context.newPage();
          page.setDefaultTimeout(6000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.route("**/*", serve(lang, st));

          await page.goto("http://magpie.test/?view=gateway");
          await page.locator("#gwModels .row.model .gw-agents").first().waitFor();
          assert.equal(await page.locator("#modelsCount").textContent(), "8");
          assert.deepEqual(await page.locator("#gwKinds .opt em").allTextContents(), ["8", "5", "2", "1"]);
          assert.deepEqual(await page.locator("#gwModels .row.model .name").allTextContents(), [
            "codex/gpt-6-luna",
            "marvis/deepseek-v4-pro-external",
            "marvis/deepseek-v4.1-flash-official",
            "marvis/deepseek-v4-flash-official",
            "marvis/deepseek-v4-pro-official",
          ]);
          assert.deepEqual(await page.locator("#gwKind-image .row.model .name").allTextContents(), ["marvis/img-1", "marvis/img-2"]);

          // Staying on Gateway, a poll where only an account's seen timestamp
          // changed keeps the rendered model rows untouched.
          await page.evaluate(() => { document.querySelector("#gwModels .row.model").__kept = true; });
          st.seen = "2026-12-25T10:05:00Z";
          // The two lists are gone through, not both written out as text.
          await page.evaluate(() => {
            const was = JSON.stringify;
            window.__written = 0;
            JSON.stringify = (...x) => { if (x[0]?.providers || x[0]?.[0]?.model) __written++; return was(...x); };
          });
          await page.evaluate(() => loadProviders());
          assert.equal(await page.evaluate(() => !!document.querySelector("#gwModels .row.model")?.__kept), true, "seen-only poll kept model rows");
          assert.equal(await page.evaluate(() => __written), 0, "no list written out to compare it");

          // Edit marvis on Providers: untick two chat models and one image model, then save.
          await openView(page, "providers");
          const editor = page.locator("#modal:not([hidden]) .editor");
          await page.locator('.row.provider[data-id="marvis"]').click();
          await editor.locator(".mchips .mchip").first().waitFor();
          const chatChip = (id) => editor.locator(".mchips:not(.drawers) .mchip", { has: page.locator(`span:text-is("${id}")`) });
          await chatChip("deepseek-v4-pro-external").click();
          await chatChip("deepseek-v4-pro-official").click();
          await editor.locator(".mchips.drawers .mchip", { has: page.locator('span:text-is("img-2")') }).click();
          await editor.locator("button.primary").click();
          await editor.waitFor({ state: "detached" });

          // Switch back to Gateway without touching any kind chip: counts, chat
          // rows, media rows and the status card all show the saved list.
          await openView(page, "gateway");
          assert.equal(await page.locator("#modelsCount").textContent(), "5");
          assert.deepEqual(await page.locator("#gwKinds .opt em").allTextContents(), ["5", "3", "1", "1"]);
          assert.deepEqual(await page.locator("#gwModels .row.model .name").allTextContents(), [
            "codex/gpt-6-luna",
            "marvis/deepseek-v4.1-flash-official",
            "marvis/deepseek-v4-flash-official",
          ]);
          assert.deepEqual(await page.locator("#gwKind-image .row.model .name").allTextContents(), ["marvis/img-1"]);
          const expectedSub = await page.evaluate(() => t("{n} models", { n: 3 }));
          assert((await page.locator("#gateway .sub").textContent()).includes(expectedSub), "gateway status card model count refreshed");

          // Switch marvis off on Providers, then return to Gateway.
          await openView(page, "providers");
          await page.locator('.row.provider[data-id="marvis"] .pswitch').click();
          await page.locator(".proto-menu.off-for .pm-item").first().click();
          await page.waitForFunction(() => !!document.querySelector('#offProviders .row.provider[data-id="marvis"], .row.provider.off[data-id="marvis"]'));
          await openView(page, "gateway");
          assert.equal(await page.locator("#modelsCount").textContent(), "2");
          assert.deepEqual(await page.locator("#gwModels .row.model .name").allTextContents(), ["codex/gpt-6-luna"]);
          assert.equal(await page.locator("#gwKind-image").count(), 0);

          // An agent pick change on Agents (updating /api/agents-off keep while
          // /api/providers stays the same) refreshes the switch lock on return.
          await openView(page, "agents");
          st.keep = { "codex/gpt-6-luna": "Claude Code" };
          await openView(page, "gateway");
          await page.waitForFunction(() => document.querySelector("#gwModels .row.model .gw-agents")?.getAttribute("aria-disabled") === "true");

          // The language is changed in another window: the kinds over the
          // list are said in the new one.
          const kinds = () => page.locator("#gwKinds .opt").allTextContents();
          const before = await kinds();
          st.lang = lang === "de" ? "ja" : "de";
          await page.evaluate(() => load());
          await page.waitForFunction((l) => locale.startsWith(l), st.lang);
          assert.notDeepEqual(await kinds(), before, "drawn again in " + st.lang);

          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
