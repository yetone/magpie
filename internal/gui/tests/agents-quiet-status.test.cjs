// Run with Node's test runner and Playwright on the module path; see README.md.
// keshen754041 on X, on Work › Agents: the words under a connected agent's
// name began "Connected ·" (已接入) beside a switch that already says so,
// those under one not set up began "Not connected ·", and a line over the list
// explained the switch to someone who had connected an agent already.
// - A connected row says only what the switch doesn't: how many models are
//   in Codex's /model, which tiers Claude Code switches, and so on.
// - One not set up says what it is on now, with no "Not connected".
// - A row with something wrong keeps its words (a changed config), and one
//   waiting on a restart says so.
// - The line over the list shows only while no agent is connected (then
//   as the welcome); with one connected it is gone.
// - The agent's logo and its model's stay as they were, the same logo
//   twice included: the reporter wants that pair kept.
// All six languages at 980px and 420px on Chromium and WebKit;
// MAGPIE_ASSETS selects older assets to see it fail, BROWSER, LANGS and
// WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [980, 420];

const relay = { value: "relay/m1", label: "m1", ref: "relay/m1", icon: "openai", note: "Relay · via magpie" };
const agents = (anyOn) => [
  // on a model of the ChatGPT subscription, whose logo is Codex's too
  { id: "codex", name: "Codex", icon: "codex-color", path: "/fixture/codex", wired: anyOn, models: { shown: 13, listed: 13 },
    fields: [{ key: "model", label: "model", value: anyOn ? "codex/gpt-5.5" : "", options: [{ value: "codex/gpt-5.5", label: "GPT-5.5", ref: "codex/gpt-5.5", icon: "codex-color" }, relay] }] },
  // on a Claude model: Claude's logo, not Claude Code's
  { id: "claude", name: "Claude Code", icon: "claudecode-color", path: "/fixture/claude", wired: anyOn,
    fields: [{ key: "model", label: "model", value: anyOn ? "claude/opus" : "", options: [{ value: "claude/opus", label: "Opus", ref: "claude/opus", icon: "claude-color" }, relay] }] },
  // its config changed outside magpie: an error, said in words
  { id: "gemini", name: "Gemini CLI", icon: "gemini-color", path: "/fixture/gemini", wired: anyOn, drift: anyOn ? { kind: "unwired", want: "", detail: "" } : undefined,
    fields: [{ key: "model", label: "model", value: "relay/m1", options: [relay] }] },
  // not set up, on a key of its own
  { id: "opencode", name: "OpenCode", icon: "generic", path: "/fixture/opencode", source: "key",
    fields: [{ key: "model", label: "model", value: "", options: [relay] }] },
];

function server(lang, cur) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"dark",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: agents(cur.anyOn), profiles: [], settings: { lang, theme: "dark", guideHidden: true } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

// the words a switch already says, in every language
const SAID_BY_SWITCH = /^(Connected|Not connected|已接入|未接入|接続済み|未接続|Verbunden|Nicht verbunden)\b|^(已接入|未接入|接続済み|未接続|연결됨|연결 안 됨)/;
const row = (id) => `.row.agent[data-id="${id}"]`;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    for (const width of widths) {
      test(`${engine} ${lang} ${width}px: an agent's line says what its switch doesn't`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const cur = { anyOn: true };
        await page.route("**/*", server(lang, cur));
        await page.goto("http://magpie.test/?view=agents");
        await page.locator(`${row("codex")} .ag-st`).waitFor();
        const said = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
        const line = async (id) => (await page.locator(`${row(id)} .ag-st .ag-st-t`).textContent()).trim();

        // connected: the detail alone
        const codex = await line("codex");
        assert.doesNotMatch(codex, SAID_BY_SWITCH, "Codex's line repeats its switch");
        assert.equal(codex, await said("{n} models in {agent}'s {cmd}", { n: 13, agent: "Codex", cmd: "/model" }));
        const claude = await line("claude");
        assert.doesNotMatch(claude, SAID_BY_SWITCH, "Claude Code's line repeats its switch");
        assert.equal(claude, await said("Switch the opus · sonnet · haiku tiers in /model"));
        assert.equal(await page.locator(`${row("codex")} .ag-conn`).getAttribute("aria-checked"), "true");

        // an error keeps its words (and its Reconnect beside them)
        const gemini = page.locator(`${row("gemini")} .ag-st`);
        assert.equal(await line("gemini"), await said("{agent} no longer goes through magpie — its config was changed", { agent: "Gemini CLI" }));
        assert.match(await gemini.getAttribute("class"), /\bbad\b/);

        // not set up: what it is on now, no "Not connected"
        const own = await line("opencode");
        assert.doesNotMatch(own, SAID_BY_SWITCH, "OpenCode's line repeats its switch");
        assert.equal(own, await said("Now on an API key of its own"));

        // the switch is explained only before any agent is connected
        assert.equal(await page.locator("#agentsLead").isVisible(), false, "the line over the list is gone with an agent connected");

        // the logos stay: the agent's, and its model's in the chip beside it
        const codexStart = page.locator(`${row("codex")} > .field.ag-start`);
        assert.match(await codexStart.textContent(), /GPT-5\.5/);
        assert.equal(await codexStart.locator('.ic[data-icon="codex-color"]').count(), 1, "the model's logo is kept");
        assert.equal(await page.locator(`${row("codex")} .ag-handle .ic[data-icon="codex-color"]`).count(), 1);

        // nothing cut or spilling at this width
        const spill = await page.evaluate(() => document.scrollingElement.scrollWidth - innerWidth);
        assert.ok(spill <= 0, `the page scrolls sideways by ${spill}px`);
        for (const id of ["codex", "claude", "gemini", "opencode"]) {
          const box = await page.locator(`${row(id)} .ag-st`).boundingBox(), r = await page.locator(row(id)).boundingBox();
          assert.ok(box.width > 0 && box.x >= r.x - 0.5 && box.x + box.width <= r.x + r.width + 0.5, `${id}'s line is outside its row`);
        }

        // none connected: the welcome explains the switch
        cur.anyOn = false;
        await page.reload();
        await page.locator(`${row("codex")} .ag-st`).waitFor();
        assert.equal(await page.locator("#agentsLead").isVisible(), true, "no welcome with no agent connected");
        assert.match(await page.locator("#agentsLead").getAttribute("class"), /\bwelcome\b/);
        assert.doesNotMatch(await line("codex"), SAID_BY_SWITCH);
        assert.deepEqual(errors, []);
      });
    }
  }
}
