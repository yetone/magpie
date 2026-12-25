// windy on Discord: each Details or Collapse on Nowledge Mem's row said
// "Nowledge Mem was switched off … outside magpie". Opening Details asks
// for the disconnect preview, and the preview's process took magpie out of
// the user's running Mem (fixed in internal/agent: the preview reaches no
// running agent, TestPreviewLeavesARunningMem). Here the page side: opening
// and closing Details sends nothing that writes an agent's config, the row
// stays connected when nothing changed outside magpie, and a switch made in
// Mem itself is still told on the next drift read. Every language, a wide
// window and a narrow one, Chromium and WebKit. No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { agentRow } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const languages = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const ID = "nowledge-mem", MODEL = "relay/m1";
const row = `.row.agent[data-id="${ID}"]`;
const replaced = { kind: "replaced", field: "model", now: "qwen3", want: MODEL, detail: "Nowledge Mem's config was changed outside magpie: model is qwen3, not relay/m1 as magpie set it." };

async function openPage(t, engine, lang, width) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], sent = [], f = { drift: {}, previews: 0, driftReads: 0 };
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("request", (r) => { if (r.method() !== "GET") sent.push(r.method() + " " + new URL(r.url()).pathname); });
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url()), json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [agentRow("codex", "Codex"), { ...agentRow(ID, "Nowledge Mem"), drift: f.drift[ID] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/drift") { f.driftReads++; return json(f.drift); }
    if (url.pathname === `/api/agents/preview/${ID}`) {
      f.previews++;
      return json({ revision: "r1", changes: [{ path: "~/Library/Application Support/Nowledge Mem/remote_llm.json", lines: [{ op: "-", text: '"active_provider": "magpie"' }, { op: "+", text: '"active_provider": "openai_compatible"' }] }] });
    }
    if (url.pathname === "/api/settings") return json({ lang, theme: "light", tray: "panel", compactAt: 200000, visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [], titleModels: [], redactWords: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  });
  await page.clock.install();
  await page.goto("http://magpie.test/?view=agents");
  await page.locator(row + " .ag-link").waitFor();
  return { page, errors, sent, f };
}

// the next drift read the page makes on its own (every 15s)
async function readDrift(page, f) {
  const before = f.driftReads;
  await page.clock.fastForward(16000);
  for (let i = 0; i < 50 && f.driftReads === before; i++) await page.waitForTimeout(20);
  assert(f.driftReads > before, "the page read drift again");
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of languages) for (const width of [1180, 560]) {
    test(`${engine} ${lang} ${width}: Details and Collapse on Nowledge Mem leave it connected, and a switch in Mem is told`, async (t) => {
      const { page, errors, sent, f } = await openPage(t, engine, lang, width);
      const link = page.locator(row + " .ag-link"), line = page.locator(row + " .ag-st").first();
      const connected = await line.textContent();
      assert.equal(await line.evaluate((l) => l.classList.contains("bad")), false, "connected to begin with");
      for (let i = 0; i < 3; i++) {
        await link.click();
        await page.locator(row + " .ag-exp").waitFor();
        await page.waitForFunction(() => document.querySelector('.row.agent[data-id="nowledge-mem"] .ag-diff'));
        await link.click();
        await page.locator(row + " .ag-exp").waitFor({ state: "detached" });
      }
      assert(f.previews >= 1, "Details asked for the disconnect preview");
      await readDrift(page, f);
      const line2 = page.locator(row + " .ag-st").first();
      assert.equal(await line2.evaluate((l) => l.classList.contains("bad")), false, "no drift notice when nothing changed outside magpie");
      assert.equal(await line2.textContent(), connected);
      assert.deepEqual(sent.filter((s) => /^\w+ \/api\/(set|agents\/)/.test(s)), [], "opening Details writes no agent's config");

      // the user picks their own provider again in Mem itself
      f.drift = { [ID]: replaced };
      await readDrift(page, f);
      const bad = page.locator(row + " .ag-st.bad");
      await bad.waitFor();
      const said = await bad.textContent();
      assert(said.includes("Nowledge Mem") && said.includes(MODEL), `the switch is told: ${said}`);
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "no horizontal overflow");
      assert.deepEqual(errors, []);
    });
  }
}
