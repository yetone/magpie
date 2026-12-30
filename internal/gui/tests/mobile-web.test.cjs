// Run with Node's test runner and Playwright on the module path; see README.md.
// Phone navigation and content stay usable in both languages (#391). The
// desktop screenshots match BASE_REF within a small rendering tolerance
// (origin/main by default), but for the Agents page while BASE_REF hasn't its
// 「接入」 rows yet. Until BASE_REF has the visibility manager, its new footer
// alone is excluded; agent-bulk-visibility and agent-grip cover that footer's
// layout and controls. Its height is rounded only for the pixel comparison,
// so unchanged text below keeps the baseline's subpixel antialiasing. API
// boundaries are faked; the page's scrolling helpers are left intact.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { execFileSync } = require("node:child_process");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, openPage } = require("./reader.cjs");
const { PNG } = require("playwright-core/lib/utilsBundle");

const assets = path.resolve(__dirname, "../assets");
const base = process.env.BASE_REF || "origin/main";
const baseline = new Map();
const at = "2026-09-30T12:00:00.000Z";
const groups = [{ name: "Claude Code", icon: "claudecode-color", calls: 123, errors: 2,
  input: 123456, output: 67890, cache_read: 543210, cache_write: 1234, reasoning: 12345, cost: 12.34, unpriced: 0 }];
const usage = { ...groups[0], path: "/test/usage.jsonl", bucket: "day", agents: groups,
  models: [{ ...groups[0], name: "a-model-with-a-long-name" }],
  series: Array.from({ length: 30 }, (_, i) => ({ ...groups[0], label: "09-" + String(i + 1).padStart(2, "0") })) };
// Populated rows are essential: an empty Agents list cannot expose clipped
// model/effort controls or make the desktop comparison cover those rows.
// Connected, so each opens on its pickers.
const modelOptions = [{ value: "claude-sonnet-4.5", label: "Claude Sonnet 4.5", icon: "claude-color", ref: "claude/claude-sonnet-4.5" },
  { value: "gpt-6.1-sol", label: "GPT-6.1-Sol", icon: "openai", ref: "openai/gpt-6.1-sol" }];
const modelField = (key, label, value = "") => ({ key, label, value, options: modelOptions });
const agentRows = [
  { id: "claude", name: "Claude Code", path: "/test/claude.json", icon: "claudecode-color", wired: true, fields: [
    modelField("model", "model", "claude-sonnet-4.5"),
    { key: "effort", label: "thinking", value: "high", options: [{ value: "high", label: "High" }] },
  ] },
  { id: "codex", name: "Codex", path: "/test/codex.toml", icon: "codex-color", wired: true, fields: [
    modelField("model", "model", "gpt-6.1-sol"),
    { key: "effort", label: "effort", value: "high", options: [{ value: "high", label: "High" }] },
    modelField("subagent", "subagents"),
    { key: "signin", label: "sign-in", value: "magpie", options: [{ value: "magpie", label: "magpie" }, { value: "chatgpt", label: "ChatGPT" }] },
  ] },
  { id: "omp", name: "omp", path: "/test/omp.json", icon: "omp", wired: true, fields: [
    modelField("model", "model", "gpt-6.1-sol"), modelField("subagent", "subagents"),
    modelField("small", "smol"), modelField("slow", "slow"),
  ] },
];
// the labels app.js groups into omp's roles square (OMP_ROLES)
const OMP_ROLES = ["subagents", "smol", "slow", "plan", "vision", "advisor"];
const views = ["agents", "providers", "gateway", "routing", "usage", "library", "plugins", "settings"];

// BASE_REF's assets, all read in one git call the first time one is asked
// for. A git show per file blocked the fake server for each of the ~100
// the original page loads: under load its goto passed the 5s timeout, or
// its icons came after the screenshot (WebKit, the two OpenAI marks on
// Providers, 338 pixels).
function baselineFile(file) {
  if (!baseline.size) {
    const root = path.resolve(assets, "../../.."), dir = "internal/gui/assets/";
    const names = execFileSync("git", ["ls-tree", "-r", "--name-only", base, dir], { cwd: root }).toString().split("\n").filter(Boolean);
    const out = execFileSync("git", ["cat-file", "--batch"], { cwd: root, input: names.map((n) => `${base}:${n}\n`).join(""), maxBuffer: 256 * 1024 * 1024 });
    let at = 0;
    for (const name of names) {
      const nl = out.indexOf(10, at);
      const size = Number(out.subarray(at, nl).toString().split(" ")[2]);
      baseline.set(name.slice(dir.length), out.subarray(nl + 1, nl + 1 + size));
      at = nl + 1 + size + 1;
    }
  }
  if (!baseline.has(file)) throw new Error(`${file} isn't in ${base}`);
  return baseline.get(file);
}

// the files being served now: a picture still on its way (an icon's mask is
// fetched by the page itself, apart from any preload) isn't drawn yet
let serving = 0;

function server(lang, original = false, opened = []) {
  return async route => {
    const url = new URL(route.request().url());
    const json = data => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: agentRows, profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, calls: [], groups: [] } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [], models: [] });
    // renderUsage leaves #quotaHead to the allowances. Answer immediately:
    // holding a route until other requests paint can outlive it in Playwright.
    // go() waits for the totals and the hidden empty heading on both pages.
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json(usage);
    if (url.pathname === "/api/gateway/trace") return json({ mine: true, now: at, seq: 0, routes: [], totals: { requests: 0, rerouted: 0, errors: 0 } });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/library") return json({ dir: "/test/library", home: "/test", agents: [], instructions: { agents: [], sets: [] }, servers: [], skills: [], projects: [], foundServers: [], foundSkills: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, plugins: [], movable: [] });
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins/market") return json({ listings: [], state: { bun: true, plugins: [] } });
    if (url.pathname === "/api/library/reveal") { opened.push(route.request().postDataJSON()); return json({}); }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = url.pathname === "/" ? "index.html" : url.pathname.slice(1);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    serving++;
    try {
      let body;
      if (original) body = baselineFile(file);
      else body = await fs.readFile(path.join(assets, file));
      await route.fulfill({ body, contentType });
    } catch { await route.fulfill({ status: 404 }); } finally { serving--; }
  };
}

async function open(browser, lang, width, { original = false, touch = true, opened = [] } = {}) {
  const page = await browser.newPage({ viewport: { width, height: 900 }, hasTouch: touch, reducedMotion: "reduce", colorScheme: "light" });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  await page.addInitScript(at => {
    const RealDate = Date;
    window.Date = class extends RealDate {
      constructor(...args) { super(...(args.length ? args : [at])); }
      static now() { return new RealDate(at).getTime(); }
    };
  }, at);
  await page.route("http://magpie.test/**", server(lang, original, opened));
  await page.goto("http://magpie.test/");
  // Group-fold buttons can be present but hidden on phones.
  await page.locator("#nav button[data-view]:visible").first().waitFor();
  return page;
}

async function go(page, view) {
  // the page's tab, or on a phone's tab bar More and its row for a page
  // past the fifth (phonetabs.js)
  if (view === "settings") await page.locator("#prefs").click();
  await (view === "settings" ? page.locator(`#view-${view}`).waitFor() : openPage(page, view));
  if (view === "library") await page.locator("#view-library .lib-more:not(:disabled)").waitFor();
  if (view === "plugins") await page.locator("#view-plugins .pm-find").waitFor();
  if (view === "usage") {
    await page.locator("#usageAgents .row.stat").waitFor();
    await page.locator("#quotaHead").waitFor({ state: "hidden" });
  }
  await page.evaluate(() => document.fonts.ready);
  // every icon drawn: a mask's picture paints once it has come, which the
  // 800ms below doesn't promise on a loaded machine (nothing served for a
  // while, then a frame)
  for (let quiet = 0; quiet < 3; quiet = serving ? 0 : quiet + 1) await page.waitForTimeout(50);
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  await page.waitForTimeout(800); // let the tab's spring and content entrance settle
}

// a screenshot once two in a row are the same: WebKit fetches a mask's
// picture first when it paints it, which a screenshot can be the first to do
// (an icon still on its way when the page was drawn), so the screenshot
// waits for what it asked for and is taken again
async function still(page) {
  let last;
  for (let i = 0; i < 10; i++) {
    const png = await page.screenshot({ animations: "disabled" });
    if (last && png.equals(last)) break;
    last = png;
    for (let quiet = 0; quiet < 3; quiet = serving ? 0 : quiet + 1) await page.waitForTimeout(50);
  }
  return last;
}

async function save(page, name) {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png"), animations: "disabled" });
}

async function fits(page, view) {
  const dimensions = await page.locator(`#view-${view}`).evaluate(v => ({
    view: [v.scrollWidth, v.clientWidth], body: [document.body.scrollWidth, innerWidth],
    document: [document.documentElement.scrollWidth, innerWidth],
  }));
  for (const [name, [actual, available]] of Object.entries(dimensions)) assert(actual <= available + 1, `${view}: ${name} scrolls sideways (${actual} > ${available})`);
}

async function agentsFit(page) {
  for (const agent of agentRows) {
    const row = page.locator(`.row.agent[data-id="${agent.id}"]`);
    await row.waitFor();
    // opened, its pickers in the row; the last row opened can push this one
    // out of sight, so it is wheeled to once that one has slid open
    await page.waitForFunction(() => !document.getAnimations().length);
    await reach(page, row.locator(".ag-link"));
    await row.locator(".ag-link").click();
    await row.locator(".ag-exp").waitFor();
    const bad = await row.evaluate(row => {
      const box = row.getBoundingClientRect(), bad = [];
      for (const field of row.querySelectorAll(".field")) {
        const b = field.getBoundingClientRect();
        if (b.left < box.left - 1 || b.right > box.right + 1 || b.top < box.top - 1 || b.bottom > box.bottom + 1) bad.push("field cropped: " + field.dataset.key);
      }
      const model = row.querySelector('.field[data-key="model"] .v');
      if (!model?.textContent || model.scrollWidth > model.clientWidth + 1) bad.push("model name cropped");
      return bad;
    });
    assert.deepEqual(bad, [], agent.name + ": every control and model name must be visible");
    // omp's subagents, smol and slow roles share one square, as Claude
    // Code's tiers do (#1397, fc5dfa3c): it opens their menu
    const keys = [...new Set(agent.fields.map((f) => agent.id === "omp" && OMP_ROLES.includes(f.label) ? "tiers" : f.key))];
    for (const key of keys) {
      try {
        const field = row.locator(`.field[data-key="${key}"]`);
        await page.waitForFunction(() => !document.getAnimations().length);
        await reach(page, field);
        await field.click();
        await page.locator("#pop").waitFor();
      } catch (e) { throw new Error(`${agent.id} ${key} open: ${e.message.split("\n")[0]}`); }
      assert.equal(await page.locator("#pop").isVisible(), true, agent.name + ": " + key + " opens");
      // Shut by a tap on the brand in the header or sidebar: a picker opened low in a tall
      // row (Codex's holds its own settings) can cover the phone's tab bar,
      // and the page's lead line can be scrolled under the header's tabs
      await page.locator(":is(header.top, .side-top) .brand:visible").click();
      try { await page.locator("#pop").waitFor({ state: "hidden" }); }
      catch (e) { throw new Error(`${agent.id} ${key} shut: ${e.message.split("\n")[0]}`); }
    }
  }
}

async function usageFits(page) {
  const bad = await page.evaluate(() => {
    const bad = [];
    const year = document.querySelector("#usageYear").getBoundingClientRect();
    for (const id of ["usageStory", "usageRecap", "usageYearFold"]) {
      const button = document.getElementById(id), r = button.getBoundingClientRect();
      if (!r.width || !r.height || r.left < year.left - 1 || r.right > year.right + 1 || button.scrollWidth > button.clientWidth + 1) {
        bad.push(id + " is not whole in the year entry");
      }
    }
    for (const r of document.querySelectorAll(".row.stat")) {
      const box = r.getBoundingClientRect();
      for (const e of r.querySelectorAll(".num, .cost")) {
        const b = e.getBoundingClientRect();
        if (b.left < box.left || b.right > box.right + 1 || e.scrollWidth > e.clientWidth + 1) bad.push("tokens or cost cropped: " + e.textContent);
      }
    }
    for (const e of document.querySelectorAll("#stats small")) if (e.scrollWidth > e.clientWidth + 1) bad.push("stat explanation cropped: " + e.textContent);
    let last;
    const dates = [];
    for (const e of document.querySelectorAll("#chart .labels span")) {
      if (!e.textContent || getComputedStyle(e).visibility === "hidden") continue;
      dates.push(e.textContent);
      const text = document.createRange(); text.selectNodeContents(e);
      const b = text.getBoundingClientRect();
      if (last && b.left < last.right + 2) bad.push("date labels overlap");
      const box = e.parentElement.getBoundingClientRect();
      if (b.left < box.left - 1 || b.right > box.right + 1) bad.push("date label outside chart");
      last = b;
    }
    if (dates.length < 3 || dates[0] !== "09-01" || dates[dates.length - 1] !== "09-30") bad.push("chart must retain its endpoints and intermediate dates");
    return bad;
  });
  assert.deepEqual(bad, []);
  for (const selector of ["#usageAgents .cost", "#usageModels .cost"]) assert.match(await page.locator(selector).first().textContent(), /^\$12\.34$/);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": magpie web on phones", async t => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      for (const width of [360, 390, 430, 820]) {
        await t.test(`${lang} ${width}: every tab and page fits`, async () => {
          const opened = [], errors = [], failures = [], page = await open(browser, lang, width, { opened });
          page.on("pageerror", e => errors.push(e.message));
          try {
            for (const view of views) {
              try {
              await go(page, view);
              await save(page, `${engine}-${lang}-${width}-${view}`);
              await fits(page, view);
              assert.equal(await page.locator(`#view-${view}`).isVisible(), true);
              if (view === "agents") await agentsFit(page);
              if (view === "usage") await usageFits(page);
              if (view === "library") {
                await Promise.all([
                  page.waitForResponse(r => new URL(r.url()).pathname === "/api/library/reveal"),
                  page.getByRole("button", { name: lang === "en" ? "Library folder" : "资源库文件夹", exact: true }).click(),
                ]);
                assert.deepEqual(opened, [{ path: "/test/library" }], "Library folder must be reachable");
              }
              } catch (e) { failures.push(view + ": " + e.message); }
            }
            assert.deepEqual(errors, []);
            assert.deepEqual(failures, []);
          } finally { await page.close(); }
        });
      }
      await t.test(lang + ": idle scripts cannot scroll, touch momentum can, then protection returns", async () => {
        const page = await open(browser, lang, 390);
        try {
          // Settings now has separate parts. Its Usage part in a short phone
          // viewport has real content to scroll; General fits without scrolling.
          await page.setViewportSize({ width: 390, height: 600 });
          await page.goto("http://magpie.test/?view=settings&tab=usage");
          await go(page, "settings");
          await page.waitForTimeout(500);
          const view = page.locator("#view-settings");
          assert(await view.evaluate(v => v.scrollHeight > v.clientHeight + 400));
          await view.evaluate(v => { v.scrollTop = 300; });
          await page.waitForTimeout(100);
          assert.equal(await view.evaluate(v => v.scrollTop), 0, "idle code cannot move a phone page");
          await view.evaluate(async v => {
            for (const [name, touches] of [["touchstart", [{ clientY: 400 }]], ["touchmove", [{ clientY: 380 }]], ["touchend", []]]) v.dispatchEvent(Object.assign(new Event(name, { bubbles: true }), { touches }));
            // OS momentum outlasts the original 250ms input window; the scroll
            // events arrive 60ms apart, as they do while a finger's fling slows.
            for (let i = 1; i <= 10; i++) {
              await new Promise(r => setTimeout(r, 60));
              v.scrollTop = i * 30;
            }
          });
          await page.waitForTimeout(100);
          assert.equal(await view.evaluate(v => v.scrollTop), 300, "continuous momentum must not be pulled back");
          await page.waitForTimeout(350);
          await view.evaluate(v => { v.scrollTop = 450; });
          await page.waitForTimeout(100);
          assert.equal(await view.evaluate(v => v.scrollTop), 300, "protection returns after momentum stops");
        } finally { await page.close(); }
      });
      for (const width of [900, 1280]) {
        await t.test(`${lang} ${width}: desktop matches ${base}`, async () => {
          const current = await open(browser, lang, width, { touch: false });
          const original = await open(browser, lang, width, { touch: false, original: true });
          try {
            for (const view of views) {
              if (view === "agents" && !baselineFile("app.js").includes("function connectPanel")) continue;
              await go(current, view); await go(original, view);
              await current.mouse.move(0, 0); await original.mouse.move(0, 0);
              // Removing hover can repaint the tab's shadow in a later frame.
              await current.waitForTimeout(350); await original.waitForTimeout(350);
              // The new management footer intentionally differs from main.
              // Compare the rest at its new position: the footer also moves
              // Profiles down. Compare the footer too once main contains it.
              // Do not skip the Agents page or increase the pixel tolerance.
              let addedFooter = view === "agents" && !baselineFile("app.js").includes("function agentsManageButton")
                ? await current.locator("#agentsManage").boundingBox() : null;
              if (addedFooter) {
                // A fractional new height changes text antialiasing below it,
                // even after translating the screenshot back. Normalize only
                // that new height; the footer's real layout is tested separately.
                await current.locator("#agentsManage").evaluate((bar, height) => {
                  bar.style.boxSizing = "border-box";
                  bar.style.height = Math.ceil(height) + "px";
                }, addedFooter.height);
                addedFooter = await current.locator("#agentsManage").boundingBox();
              }
              // Plugins' Built-in tab is new: until BASE_REF has it, the
              // page is compared with that tab taken out of its strip (the
              // sidebar's list follows the strip); builtins.test.cjs covers
              // the tab and its list.
              if (view === "plugins" && !baselineFile("plugins.js").includes("function drawBuiltin")) {
                await current.locator("#view-plugins .lib-tabs .opt").first().evaluate((b) => b.remove());
                await current.waitForTimeout(350);
              }
              // The recap moved from the scope line to the year strip.
              // Until BASE_REF has the strip, compare the year's label and
              // the rest of Overview without either entry. usage-annual
              // and usage-recap exercise both actions in the strip.
              if (view === "usage" && !baselineFile("plugins/usage/client.js").includes('id="usageStory"')) {
                const old = original.locator("#usageRecap");
                await current.locator("#usageYear").waitFor();
                if (await old.count()) {
                  assert.equal(await current.locator("#usageStory b").innerText(), await old.innerText());
                  await old.evaluate(b => { b.hidden = true; });
                }
                await current.locator("#usageYear").evaluate(b => { b.hidden = true; });
              }
              // Usage's lists fold under their headings and the tokens tile's
              // label is a pop-up (#2378): until BASE_REF has them, each is
              // put back to the plain label it was, and the rest of the page
              // is compared as ever; usage-overview-fold.test.cjs covers them.
              if (view === "usage" && !baselineFile("plugins/usage/page.js").toString().includes("function mountUsageFolds")) {
                await current.evaluate(() => {
                  for (const b of document.querySelectorAll("#usagePane .row-head .fold, #stats .kpi-pick")) b.replaceWith(b.querySelector(".label, span"));
                });
                await current.waitForTimeout(350);
              }
              // Usage's lists' order picks are new (onducoder on X): until
              // BASE_REF has them, they are taken out; usage-sort.test.cjs
              // covers them.
              if (view === "usage" && !baselineFile("plugins/usage/page.js").toString().includes("function usageSortPick")) {
                await current.evaluate(() => { for (const b of document.querySelectorAll("#usagePane .row-head .us-sort, #usagePane .row-head .us-sort-gap")) b.remove(); });
                await current.waitForTimeout(350);
              }
              // Replies' Short Claude system prompt row is new: until BASE_REF
              // has it, the page is compared with the row taken out;
              // claude-lean-prompt-setting.test.cjs covers the row.
              if (view === "settings" && !baselineFile("app.js").includes("claudeLeanRow")) {
                await current.locator("#claudeLeanRow").evaluate((r) => r.remove());
                await current.waitForTimeout(350);
              }
              // The Routing page's Settings › button is new: until BASE_REF
              // has it, the page is compared with the button taken out;
              // settings-places.test.cjs covers it.
              if (view === "routing" && !baselineFile("plugins/routing/client.js").toString().includes("rtToSet")) {
                await current.locator("#rtToSet").evaluate((b) => b.remove());
                await current.waitForTimeout(350);
              }
              // So is the Usage page's, in the allowances' head.
              if (view === "usage" && !baselineFile("plugins/usage/client.js").toString().includes("usageToSet")) {
                await current.locator("#usageToSet").evaluateAll((bs) => bs.forEach((b) => b.remove()));
                await current.waitForTimeout(350);
              }
              // A setting row's line wraps whole (arculongus on Discord):
              // until BASE_REF has that, the page is compared with the lines
              // held to one line as they were; settings-lines-wrap.test.cjs
              // covers the wrapping.
              if (view === "settings" && !baselineFile("app.css").includes("arculongus")) {
                await current.addStyleTag({ content: ".row.pref .sub { white-space: nowrap; overflow-wrap: normal; }" });
                await current.waitForTimeout(350);
              }
              // The sidebar's button sits ahead of the magpie in both layouts
              // (ztf4080 on X), so the header beside the sidebar no longer
              // starts with it: until BASE_REF has it, the button, the magpie
              // and the header beside the sidebar are left out of both pictures and the rest
              // compared as ever; side-toggle.test.cjs covers where they are.
              if (!baselineFile("app.js").includes("append(btn, brand)")) {
                for (const p of [current, original]) await p.addStyleTag({ content: "#sideToggle, .brand, body.side-nav .top { visibility: hidden !important; }" });
                await current.waitForTimeout(350);
              }
              const before = PNG.sync.read(await still(original));
              const after = PNG.sync.read(await still(current));
              const sameSize = before.width === after.width && before.height === after.height;
              let changedPixels = 0;
              // Chromium can repaint antialiased edges differently even when
              // comparing HEAD with itself. Count a pixel once only when one
              // of its channels changes by more than 48; size changes always fail.
              const scale = before.width / width;
              if (sameSize) for (let i = 0; i < before.data.length; i += 4) {
                const row = Math.floor(i / 4 / before.width), col = (i / 4) % before.width;
                // Only the footer's own column moves: the sidebar beside the
                // list (at 1280) stays where it was.
                const shifted = addedFooter && row >= Math.floor(addedFooter.y * scale)
                  && col >= Math.floor(addedFooter.x * scale) && col < Math.ceil((addedFooter.x + addedFooter.width) * scale)
                  ? Math.round(addedFooter.height * scale) : 0;
                // Both images retain their real viewport size. The added
                // footer pushes this last slice below the current viewport.
                if (row + shifted >= after.height) continue;
                const j = i + shifted * after.width * 4;
                for (let channel = 0; channel < 4; channel++) {
                  if (Math.abs(before.data[i + channel] - after.data[j + channel]) > 48) {
                    changedPixels++;
                    break;
                  }
                }
              }
              const same = sameSize && changedPixels <= 300;
              if (!same) {
                await save(original, `${engine}-${lang}-${width}-${view}-desktop-before`);
                await save(current, `${engine}-${lang}-${width}-${view}-desktop-after`);
              }
              assert(same, `${view}: desktop screenshot changed (${sameSize ? changedPixels + " pixels differ by more than 48; limit 300" : "dimensions differ"})`);
            }
          } finally { await current.close(); await original.close(); }
        });
      }
    }
  });
}
