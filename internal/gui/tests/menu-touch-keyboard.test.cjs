// Run with Node's test runner and Playwright on the module path; see README.md.
// magpie web on a phone, saved to the home screen (yanghonghang on X: 请求页
// 的下拉框，点击会唤起键盘，然后又马上关上键盘，导致没办法触发出下拉框选择).
// A tap on a Requests filter opened its menu with the focus in the menu's
// search, so the phone's keyboard came up; the keyboard resized the window
// and scrolled the page to show the field, and the menu closed on either,
// taking the keyboard with it before anything could be picked.
//
// Now a menu opened on a touch screen leaves its search alone until it is
// tapped, as the agent picker's filter does, and the keyboard coming or
// going places the menu again rather than closing it. Every app menu that
// has a field: Requests' Agent (openSessCombo) and Provider (provPop), the
// day range's hours (openRangeMenu), a searched app menu (openProtoMenu)
// and an agent's model list (openAgentModels). The keyboard is played here
// as a phone plays it: while a text field has the focus the window is the
// height over the keyboard, and the page is scrolled to show the field. In
// every language, at 390px and 320px, Chromium and WebKit, with touch.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const KEYBOARD = 336; // an iPhone's keyboard, in CSS pixels
const now = new Date();
const ROW = { t: now.toISOString(), agent: "codex", agentName: "Codex", icon: "codex-color", provider: "openai", providerName: "OpenAI", req: "gpt-5.5", model: "gpt-5.5", in: 2, out: 600, cache_write: 0, cache_read: 3900, ms: 2380, status: 200, cost: 0.08, priced: true };
const ROWS = [ROW, { ...ROW, t: new Date(now - 60000).toISOString(), agent: "claude", agentName: "Claude Code", provider: "zhipu", providerName: "Zhipu", req: "glm-5", model: "glm-5" }];
const AGENTS = [{ id: "codex", name: "Codex", icon: "codex-color" }, { id: "claude", name: "Claude Code", icon: "claudecode-color" }, { id: "gemini", name: "Gemini CLI", icon: "gemini-color" }];
const PROVIDERS = [{ id: "openai", name: "OpenAI", icon: "openai" }, { id: "zhipu", name: "Zhipu", icon: "zhipu-color" }, { id: "deepseek", name: "DeepSeek", icon: "deepseek-color" }];
const MODELS = Array.from({ length: 12 }, (_, i) => ({ id: "p/m" + i, name: "m" + i, group: "P", icon: "generic" }));

function serve(lang, asked) {
  const state = {
    agents: [{ id: "zcode", name: "ZCode", path: "~/.zcode/v2/config.json", icon: "zcode", wired: true, menu: true,
      fields: [{ key: "provider", label: "provider", value: "magpie", options: [{ value: "magpie", label: "magpie", icon: "magpie", note: "" }] }],
      models: { shown: MODELS.length, listed: MODELS.length, by: [], names: [] } }],
    profiles: [], settings: { lang, theme: "light" }, fx: { rate: 7.2, at: now.toISOString() },
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/usage/requests") {
      asked.push(url.search);
      return json({
        period: url.searchParams.get("period") || "today", rows: ROWS, offset: 0, total: ROWS.length, calls: 2, errors: 0, input: 4, output: 1200, cache_write: 0, cache_read: 7800, cost: 0.16, reasoning: 0, unpriced: 0,
        bucket: "hour", series: [], by: { provider: [], agent: [], model: [{ id: "gpt-5.5", calls: 1, input: 2, output: 600 }, { id: "glm-5", calls: 1, input: 2, output: 600 }] },
        agents: AGENTS, providers: PROVIDERS,
      });
    }
    if (url.pathname === "/api/agent-models/zcode") return json({ models: MODELS });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 1, errors: 0, input: 1, output: 1, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 1, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await route.fulfill(body ? { body, contentType } : { status: 404, body: "" });
  };
}

const frames = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
// keyboard plays a phone's keyboard: up while a text field has the focus,
// the window then the height over it and the page scrolled to show the
// field; down, the window whole again. It says whether it is up.
async function keyboard(page, size) {
  const up = await page.evaluate(() => !!document.activeElement?.matches?.("input:not([type=checkbox]):not([type=radio]):not([type=range]), textarea, [contenteditable]"));
  const height = up ? size.height - KEYBOARD : size.height;
  if (page.viewportSize().height !== height) await page.setViewportSize({ width: size.width, height });
  if (up) await page.evaluate(() => document.dispatchEvent(new Event("scroll")));
  await frames(page);
  await frames(page);
  return up;
}
// open says the menu is on the page, and inside the window over the keyboard
async function inSight(page, sel, what) {
  const box = await page.locator(sel).evaluateAll((es) => es.map((e) => { const r = e.getBoundingClientRect(); return { top: r.top, bottom: r.bottom, h: innerHeight }; }));
  assert.equal(box.length, 1, what + ": the menu is still open");
  assert.ok(box[0].top >= -0.5 && box[0].bottom <= box[0].h + 0.5, what + ": the menu is inside the window over the keyboard: " + JSON.stringify(box[0]));
}

// pickThrough opens a menu by a tap, has the keyboard come up for its field
// only once the field is tapped, types into it, and picks by a tap
async function pickThrough(page, size, o) {
  await o.open();
  await page.locator(o.menu).waitFor({ state: "visible" });
  // a tap that opens a list brings up no keyboard; one that did closed it
  const up = await keyboard(page, size);
  await inSight(page, o.menu, o.what + " opened");
  assert.equal(up, false, o.what + ": opening the menu leaves the keyboard down");
  // the reader taps the field to type: the keyboard comes up, the menu stays
  await page.locator(o.field).tap();
  assert.equal(await keyboard(page, size), true, o.what + ": the field takes the focus");
  await inSight(page, o.menu, o.what + " with the keyboard up");
  await page.keyboard.type(o.type);
  await frames(page);
  await inSight(page, o.menu, o.what + " typed into");
  await o.pick();
  // a filter that picks several stays open for more, till it is closed
  if (o.close) await o.close();
  await keyboard(page, size);
  assert.equal(await page.locator(o.menu).count(), 0, o.what + ": the pick closes the menu");
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: a phone's keyboard doesn't close the menu it came up for`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [390, 320]) {
        await t.test(`${width}px`, async () => {
          const size = { width, height: 844 };
          const context = await browser.newContext({ viewport: size, deviceScaleFactor: 2, hasTouch: true, isMobile: engine === "chromium", reducedMotion: "reduce" });
          const page = await context.newPage();
          page.setDefaultTimeout(8000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          const asked = [];
          await page.route("**/*", serve(lang, asked));
          await page.goto("http://magpie.test/?view=usage&tab=requests");
          await page.locator("table.led tbody tr.led-row").nth(1).waitFor();
          await page.locator("#ledAgent").waitFor({ state: "visible" });
          const last = () => new URLSearchParams(asked[asked.length - 1]);

          // Requests' Agent: the menu of what there is, its search over it
          await pickThrough(page, size, {
            what: "Agent", menu: ".pop.sess-menu", field: ".pop.sess-menu .sc-q", type: "gem",
            open: () => page.locator("#ledAgent").tap(),
            pick: () => page.locator('.pop.sess-menu .pm-item[title="gemini"]').tap(),
            close: () => page.keyboard.press("Escape"),
          });
          await page.waitForFunction(() => document.querySelector("#ledAgent")?.textContent.includes("Gemini CLI"));
          for (let i = 0; i < 50 && last().get("agent") !== "gemini"; i++) await frames(page);
          assert.equal(last().get("agent"), "gemini", "the Agent pick reaches the list");

          // Requests' Provider: the provider combo box
          await pickThrough(page, size, {
            what: "Provider", menu: ".pop.pc-pop", field: ".pop.pc-pop .pc-in", type: "zhi",
            open: () => page.locator("#ledProvider").tap(),
            pick: () => page.locator('.pop.pc-pop li.pc-opt[title="zhipu"]').tap(),
            close: () => page.keyboard.press("Escape"),
          });
          for (let i = 0; i < 50 && last().get("provider") !== "zhipu"; i++) await frames(page);
          assert.equal(last().get("provider"), "zhipu", "the Provider pick reaches the list");

          // the day range's last N hours, typed in: Time range › Custom
          await page.locator("#usageRangeMenu").tap();
          await page.locator(".pop.sess-menu .pm-item").last().tap();
          await page.locator(".pop.range-menu").waitFor({ state: "visible" });
          assert.equal(await keyboard(page, size), false, "the range opens with the keyboard down");
          await page.locator(".pop.range-menu .rm-hours input").tap();
          assert.equal(await keyboard(page, size), true, "the hours field takes the focus");
          await inSight(page, ".pop.range-menu", "the day range with the keyboard up");
          await page.keyboard.press("Control+A");
          await page.keyboard.type("6");
          await page.keyboard.press("Enter");
          await keyboard(page, size);
          for (let i = 0; i < 50 && last().get("period") !== "last:6h"; i++) await frames(page);
          assert.equal(last().get("period"), "last:6h", "the hours typed reach the list");

          // an app menu with a search (openProtoMenu's search), as a tap opens it
          await page.evaluate(() => {
            const b = el("button", "sess-pick");
            b.id = "kbdMenu";
            b.type = "button";
            b.textContent = "Agents";
            document.querySelector("#ledgerPane .sess-tools").prepend(b);
            b.onclick = (e) => {
              e.stopPropagation();
              openProtoMenu(b, Array.from({ length: 12 }, (_, i) => ({ v: "a" + i, name: "Agent " + i, literalName: true, note: "" })), "", (v) => { window.__picked = v; }, "Which agent", "sess-menu", "left", false, "Search agents");
            };
          });
          await pickThrough(page, size, {
            what: "A searched app menu", menu: ".pop.proto-menu", field: ".pop.proto-menu .sc-q", type: "11",
            open: () => page.locator("#kbdMenu").tap(),
            pick: () => page.locator(".pop.proto-menu .pm-item:not([hidden])", { hasText: "Agent 11" }).tap(),
          });
          assert.equal(await page.evaluate(() => window.__picked), "a11");

          // an agent's model list, with its search
          await page.goto("http://magpie.test/?view=agents");
          const row = '.row.agent[data-id="zcode"]';
          await page.locator(row).waitFor();
          await page.waitForFunction(() => document.getAnimations().length === 0);
          const opener = page.locator(`${row} .ag-menu`).filter({ visible: true }).first();
          await opener.tap();
          const am = ".am-pop:not(.leaving)";
          await page.locator(am).waitFor({ state: "visible" });
          assert.equal(await keyboard(page, size), false, "the model list opens with the keyboard down");
          await inSight(page, am, "the model list opened");
          await page.locator(`${am} input`).first().tap();
          assert.equal(await keyboard(page, size), true, "the model list's search takes the focus");
          await inSight(page, am, "the model list with the keyboard up");
          await page.keyboard.type("m1");
          await frames(page);
          await inSight(page, am, "the model list typed into");
          assert.deepEqual(errors, []);
          await context.close();
        });
      }
    });
  }
}
