// First Details must measure the settings it will show, every row a lazy
// script draws included. Hold each read rather than racing a wall-clock
// delay; sample the sheet's last animation frame and its natural height, that
// once every such script has run, so a row that comes late has come.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { agentRow } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const languages = ["en", "zh", "zh-TW", "ja", "de"];
const row = (id) => `.row.agent[data-id="${id}"]`;
// the scripts that draw a row of an agent's Details (agentrows.js)
const ROWS = ["actioncheck", "agentabout", "agentcompact", "agentmask", "agentspeed", "agentsuffix", "agentwindow", "hermesrows", "kimisub", "menucap", "ompadvisor"];
const models = [{ value: "magpie/relay/m1", label: "m1", ref: "relay/m1" }, { value: "magpie/relay/m2", label: "m2", ref: "relay/m2" }];
const own = (key, value = "", ...values) => ({ key, label: key.replace(/_/g, " "), value, options: values.length ? values.map((v) => ({ value: v })) : models });
// agents with rows of their own: omp's Advisor and what its model menu
// leaves out, Kimi Code's Subagents, Hermes' side tasks, a model with a fast
// tier, and an agent with no model to set
const OWN = [
  { ...agentRow("omp", "omp"), models: { shown: 3, listed: 3, menu: 2, by: [{ name: "Relay", icon: "generic", n: 3 }] },
    fields: [own("model", "magpie/relay/m1"), own("advisor", "magpie/relay/m2"), own("advisor_review", "turn", "off", "turn", "agent-end"), own("advisor_interval", "", "1", "2", "3", "5", "10"), own("advisor_wait", "", "off", "1", "strict"), own("advisor_wake", "", "nit", "concern", "blocker")] },
  { ...agentRow("kimi", "Kimi Code"), fields: [own("model", "magpie/relay/m1"), own("subagent_model"), own("subagent_pool"), own("subagent_effort", "", "", "off", "high")] },
  { ...agentRow("hermes", "Hermes"), fields: [own("model", "magpie/relay/m1"), ...["vision", "review", "memory"].map((k) => ({ ...own("aux:" + k), label: k, quiet: true }))] },
  { ...agentRow("opencode", "OpenCode"), fields: [{ ...own("model", "magpie/relay/m1"), options: [{ ...models[0], fastFor: "opencode", ultraOk: true }, models[1]] }] },
  { ...agentRow("aider", "Aider"), fields: [], models: { shown: 1, listed: 1, by: [{ name: "Relay", icon: "generic", n: 1 }] } },
];
const link = (page, id) => page.locator(row(id) + " .ag-link");
function held() {
  let release;
  const promise = new Promise((r) => { release = r; });
  return { promise, release };
}

// late: a script held till it is let go
async function openPage(t, engine, lang = "en", width = 1180, reducedMotion = "no-preference", { late = "", query = "" } = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await browser.newPage({ viewport: { width, height: 1000 }, reducedMotion });
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], settingsAsked = held(), settings = held(), compactAsked = held(), compact = held(), lateAsked = held(), script = held();
  t.after(async () => { settings.release(); compact.release(); script.release(); await browser.close(); });
  let reads = 0, fail = false;
  page.on("pageerror", (e) => errors.push(e.message));
  await page.addInitScript(() => {
    const animate = Element.prototype.animate;
    window.detailSlides = [];
    Element.prototype.animate = function (...args) {
      const run = animate.apply(this, args);
      if (this.classList.contains("ag-exp")) {
        run.pause();
        window.detailSlides.push(run);
      }
      return run;
    };
  });
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url()), json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [agentRow("codex", "Codex"), agentRow("claude", "Claude Code"), agentRow("grok", "Grok Build"), agentRow("goose", "Goose"), ...OWN], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/settings") {
      reads++;
      settingsAsked.release();
      await settings.promise;
      if (fail) return route.fulfill({ status: 500, body: "settings unavailable" });
      return json({ lang, theme: "light", tray: "panel", compactAt: 200000, codexAgentsV1: true, visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [], titleModels: [], redactWords: [] });
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.pathname === "/agentcompact.js") { compactAsked.release(); await compact.promise; }
    if (late && url.pathname === `/${late}.js`) { lateAsked.release(); await script.promise; }
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  });
  await page.goto("http://magpie.test/?view=agents" + query);
  // the menu bar panel's rows have no Details, only their menu
  await page.locator(row("codex") + (query ? " .ag-handle" : " .ag-link")).waitFor();
  return { page, errors, settingsAsked, settings, compactAsked, compact, lateAsked, script, reads: () => reads, fail: (v) => { fail = v; } };
}

async function slideEndsWhole(page, id) {
  await page.waitForFunction(() => detailSlides.length > 0);
  const heights = await page.evaluate(async ([selector, rows]) => {
    await Promise.all(rows.map((m) => import(`/${m}.js`)));
    const run = detailSlides.at(-1), box = document.querySelector(selector);
    await run.ready;
    run.currentTime = run.effect.getTiming().duration - 1;
    const before = box.getBoundingClientRect().height;
    run.finish();
    await run.finished;
    await new Promise(requestAnimationFrame);
    return [before, box.getBoundingClientRect().height];
  }, [row(id), ROWS]);
  assert(Math.abs(heights[1] - heights[0]) < 1, `Details must end without a height jump: ${heights.join(" -> ")}`);
  return heights[1];
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of languages) for (const width of [1180, 560]) {
    test(`${engine} ${lang} ${width}: first Details waits for settings and ends at its full height`, async (t) => {
      const f = await openPage(t, engine, lang, width), { page } = f;
      const shut = await page.locator(row("codex")).boundingBox();
      await link(page, "codex").click();
      await f.settingsAsked.promise;
      assert.equal(await page.locator(row("codex") + " .ag-exp").count(), 0, "no partial Details while settings are unread");
      assert.equal(await link(page, "codex").getAttribute("aria-busy"), "true", "the read has immediate feedback");
      f.settings.release();
      await f.compactAsked.promise;
      assert.equal(await page.locator(row("codex") + " .ag-exp").count(), 0, "no partial Details while its last settings row loads");
      f.compact.release();
      await page.locator(row("codex") + " .ag-prefs .agent-compact").waitFor();
      const full = await slideEndsWhole(page, "codex");
      assert(full > shut.height + 100, "the whole settings list is present");
      assert.equal(await page.locator("#view-agents").evaluate((v) => v.scrollTop), 0, "opening never scrolls the page");
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "no horizontal overflow");
      await link(page, "codex").click();
      await page.evaluate(async () => { const run = detailSlides.at(-1); run.finish(); await run.finished; });
      await page.locator(row("codex") + " .ag-exp").waitFor({ state: "detached" });
      await link(page, "codex").click();
      assert.equal(await slideEndsWhole(page, "codex"), full, "warm Details opens to the same full height");
      assert.equal(f.reads(), 1, "warm opening reuses the settings");
      assert.deepEqual(f.errors, []);
      if (process.env.ARTIFACT_DIR && lang === "zh" && width === 1180) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.locator(row("codex") + " .ag-exp").evaluate((b) => b.getAnimations({ subtree: true }).forEach((a) => a.finish()));
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `details-${engine}.png`) });
      }
    });
  }

  for (const id of ["claude", "grok"]) test(`${engine}: ${id} first Details prepares its settings too`, async (t) => {
    const f = await openPage(t, engine), { page } = f;
    await link(page, id).click();
    await f.settingsAsked.promise;
    assert.equal(await page.locator(row(id) + " .ag-exp").count(), 0);
    f.settings.release(); f.compact.release();
    await page.locator(row(id) + " .agent-compact").waitFor();
    await slideEndsWhole(page, id);
    assert.deepEqual(f.errors, []);
  });

  test(`${engine}: the first animation ends at the natural height after both reads answer`, async (t) => {
    const f = await openPage(t, engine), { page } = f;
    await link(page, "codex").click();
    await f.settingsAsked.promise;
    f.settings.release(); f.compact.release();
    await page.locator(row("codex") + " .ag-prefs .agent-compact").waitFor();
    await slideEndsWhole(page, "codex");
    assert.deepEqual(f.errors, []);
  });

  test(`${engine}: settings already read still waits for the first controls import`, async (t) => {
    const f = await openPage(t, engine), { page } = f;
    f.settings.release();
    await page.locator("#prefs").click();
    await page.locator("#view-settings").waitFor();
    await page.waitForFunction(() => document.querySelector("#fullContextSegs .opt"));
    await page.locator('#nav button[data-view="agents"]').click();
    await link(page, "codex").click();
    await f.compactAsked.promise;
    assert.equal(await page.locator(row("codex") + " .ag-exp").count(), 0, "a cold controls module still delays measurement");
    f.compact.release();
    await page.locator(row("codex") + " .agent-compact").waitFor();
    await slideEndsWhole(page, "codex");
    assert.equal(f.reads(), 1);
    assert.deepEqual(f.errors, []);
  });

  test(`${engine}: a failed settings read leaves Details closed and retryable`, async (t) => {
    const f = await openPage(t, engine), { page } = f;
    f.fail(true); f.compact.release();
    await link(page, "codex").click();
    await f.settingsAsked.promise;
    f.settings.release();
    await page.waitForFunction(() => !document.querySelector('.row.agent[data-id="codex"] .ag-link').disabled);
    assert.equal(await page.locator(row("codex") + " .ag-exp").count(), 0, "failure never shows guessed defaults");
    assert.match(await page.locator("#status").textContent(), /settings unavailable/);
    f.fail(false);
    await link(page, "codex").click();
    await page.locator(row("codex") + " .agent-compact").waitFor();
    await slideEndsWhole(page, "codex");
    assert.equal(f.reads(), 2);
    assert.deepEqual(f.errors, []);
  });

  // what each agent has of its own, there before its sheet is measured
  const more = { omp: [".ag-advisor", ".ag-menu-cap", ".agent-window"], kimi: ['[data-key="subagent_pool"]', ".agent-window"], hermes: ['[data-key^="aux:"]', ".agent-window"], opencode: [".agent-window"], goose: [".agent-window"] };
  for (const [id, rows] of Object.entries(more)) test(`${engine}: ${id}'s first Details has its own rows and ends at its full height`, async (t) => {
    const f = await openPage(t, engine), { page } = f;
    f.settings.release(); f.compact.release();
    await link(page, id).click();
    await page.waitForFunction(() => detailSlides.length > 0);
    for (const r of rows) assert(await page.locator(`${row(id)} .ag-exp ${r}`).count() > 0, `${r} as the sheet opens`);
    const full = await slideEndsWhole(page, id);
    await link(page, id).click();
    await page.evaluate(async () => { const run = detailSlides.at(-1); run.finish(); await run.finished; });
    await page.locator(row(id) + " .ag-exp").waitFor({ state: "detached" });
    await link(page, id).click();
    assert.equal(await slideEndsWhole(page, id), full, "warm Details opens to the same full height");
    assert.deepEqual(f.errors, []);
  });

  // the script of a row, and an agent that has the row: held, nothing opens
  for (const [late, id] of [["agentwindow", "goose"], ["ompadvisor", "omp"], ["menucap", "omp"], ["agentsuffix", "omp"], ["kimisub", "kimi"], ["hermesrows", "hermes"], ["agentspeed", "opencode"]]) {
    test(`${engine}: ${id}'s first Details waits for ${late}.js`, async (t) => {
      const f = await openPage(t, engine, "en", 1180, "no-preference", { late }), { page } = f;
      f.settings.release(); f.compact.release();
      await link(page, id).click();
      await f.lateAsked.promise;
      await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
      assert.equal(await page.locator(row(id) + " .ag-exp").count(), 0, "no Details short of a row");
      f.script.release();
      await slideEndsWhole(page, id);
      assert.deepEqual(f.errors, []);
    });
  }

  test(`${engine}: an agent's settings sheet opens whole, its Context window last`, async (t) => {
    const f = await openPage(t, engine, "en", 420, "reduce", { late: "ompadvisor", query: "&mode=panel" }), { page } = f;
    const sheet = page.locator("#modal .editor.agent-prefs");
    const open = async () => {
      await page.locator(row("omp") + " .ag-handle").click();
      await page.getByRole("menuitem", { name: "omp settings" }).click();
    };
    f.settings.release(); f.compact.release();
    await open();
    await f.lateAsked.promise;
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    assert.equal(await sheet.count(), 0, "no sheet short of a row");
    f.script.release();
    for (const how of ["cold", "warm"]) {
      if (how === "warm") await open();
      await sheet.waitFor();
      const [names, before, after] = await sheet.evaluate(async (e, rows) => {
        const names = [...e.querySelector(".list").children].filter((r) => r.matches(".row")).map((r) => r.classList[2] || r.id), before = e.getBoundingClientRect().height;
        await Promise.all(rows.map((m) => import(`/${m}.js`)));
        await new Promise(requestAnimationFrame);
        return [names, before, e.getBoundingClientRect().height];
      }, ROWS);
      assert.equal(names.filter((n) => n === "ag-advisor").length, 4, `${how}: ${names}`);
      assert.equal(names.at(-1), "agent-window", `${how}: ${names}`);
      assert.equal(after, before, `${how}: the sheet grows once open`);
      await page.keyboard.press("Escape");
      await page.locator("#modal").waitFor({ state: "hidden" });
    }
    assert.deepEqual(f.errors, []);
  });

  // Goose has a Context window, so its Details waits for the settings too
  // (#6369); Aider has no model to set, and opens while they are read
  for (const next of ["goose", "aider"]) test(`${engine}: a late settings read cannot replace ${next}, clicked next`, async (t) => {
    const f = await openPage(t, engine), { page } = f, waits = next === "goose";
    f.compact.release();
    await link(page, "codex").click();
    await f.settingsAsked.promise;
    await link(page, next).click();
    if (waits) {
      await page.locator(row(next) + ' .ag-link[aria-busy="true"]').waitFor();
      assert.equal(await page.locator(".row.agent .ag-exp").count(), 0, "nothing opens short of its settings");
    } else await slideEndsWhole(page, next);
    const answered = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/settings");
    f.settings.release();
    await answered;
    await page.waitForFunction(() => !document.querySelector(".row.agent .ag-link[aria-busy]"));
    if (waits) await slideEndsWhole(page, next);
    assert.equal(await page.locator(row("codex") + " .ag-exp").count(), 0);
    assert.equal(await link(page, "codex").getAttribute("aria-expanded"), "false");
    assert.equal(await link(page, next).getAttribute("aria-expanded"), "true");
    assert.deepEqual(f.errors, []);
  });

  test(`${engine}: reduced motion waits for real settings, then opens at once`, async (t) => {
    const f = await openPage(t, engine, "en", 1180, "reduce"), { page } = f;
    await link(page, "codex").click();
    await f.settingsAsked.promise;
    assert.equal(await page.locator(row("codex") + " .ag-exp").count(), 0);
    f.settings.release(); f.compact.release();
    await page.locator(row("codex") + " .agent-compact").waitFor();
    assert.equal(await page.evaluate(() => detailSlides.length), 0, "no sheet animation with reduced motion");
    assert.deepEqual(f.errors, []);
  });

  test(`${engine}: leaving Agents while settings load does not open a hidden row`, async (t) => {
    const f = await openPage(t, engine), { page } = f;
    await link(page, "codex").click();
    await f.settingsAsked.promise;
    await page.locator('#nav button[data-view="providers"]').click();
    await page.locator("#view-providers").waitFor();
    f.settings.release(); f.compact.release();
    await page.waitForFunction(() => !document.querySelector('.row.agent[data-id="codex"] .ag-link').hasAttribute("aria-busy"));
    assert.equal(await page.locator(row("codex") + " .ag-exp").count(), 0);
    assert.deepEqual(f.errors, []);
  });
}
