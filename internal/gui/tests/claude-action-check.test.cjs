// Run with Node's test runner and Playwright on the module path; see README.md.
// Claude Code's questions in Manual mode checked first by the auto mode
// model (actioncheck.js; HSILIN9527 on X): one switch at the foot of that
// model's picker, nowhere else. With no model that can check picked it is
// drawn disabled and says what to pick; off, it says what turning it on
// does; pressed, it posts action_check and the line in Details says so;
// refused, it goes back and the picker stays. No other picker has it. In
// every language, at a normal and a narrow width. No backend: the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = ["glm-5", "glm-5-air", "kimi-k3", "qwen4-max", "minimax-m3", "doubao-seed-2"].map((m) => ({ value: `magpie/v/${m}`, label: m, ref: `v/${m}` }));
const PICK_FIRST = "Pick the auto mode model first: one provider's model, not a routing group or a Claude model.";
const BESIDE = "Your settings.json has a permission hook of its own. The tools it covers aren't checked by magpie.";
const claude = () => ({
  id: "claude", name: "Claude Code", path: "/test/settings.json", icon: "claudecode-color", wired: true,
  fields: [
    { key: "model", label: "model", value: "magpie/v/glm-5", options: models },
    ...["opus", "sonnet", "haiku", "fable"].map((tier) => ({ key: tier, label: tier, value: "", options: models })),
    { key: "subagent", label: "subagents", value: "", options: models },
    { key: "auto_mode", label: "auto mode", value: "", options: models },
  ],
  own: [{ key: "action_check", label: "action check", value: "", quiet: true, options: [{ value: "", note: PICK_FIRST }] }],
});

function server(lang, sets, now) {
  let cur = { agents: [claude()], profiles: [] };
  const state = () => ({ ...cur, settings: { lang, theme: "light" } });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: state() });
    if (url.pathname === "/api/set") {
      const body = req.postDataJSON();
      sets.push(body);
      if (now.refuse) return route.fulfill({ status: 400, json: { error: now.refuse } });
      cur = JSON.parse(JSON.stringify(cur));
      const a = cur.agents.find((a) => a.id === body.agent), check = a.own[0];
      [...a.fields, ...a.own].find((f) => f.key === body.field).value = body.value;
      if (body.field === "auto_mode") check.options = body.value ? [{ value: "on" }] : [{ value: "", note: PICK_FIRST }];
      if (body.field === "action_check") check.options = [{ value: "on", ...(now.beside && { note: BESIDE }) }];
      return route.fulfill({ json: state() });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/agents/cli") return route.fulfill({ json: { agents: {}, pending: false } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const cc = '.row.agent[data-id="claude"]', square = `${cc} .ag-exp .field.ag-pick[data-key="auto_mode"]`, foot = "#pop:not([hidden]) > .check-foot";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [980, 390]) {
      test(`${engine} ${lang} ${width}px: the auto mode model checks actions in Manual mode, by a switch in its picker`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await browser.newPage({ viewport: { width, height: 800 } });
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], sets = [], now = {};
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, sets, now));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-claude-action-check.png`) });
          }
          await browser.close();
        });
        await page.goto("http://magpie.test/");
        const say = (s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]);
        await page.locator(`${cc} .ag-link`).click();
        await page.locator(square).waitFor();
        // the switch is in the picker alone, not a line of Details too
        assert.equal(await page.locator(`${cc} [data-key="action_check"]`).count(), 0);
        const open = async () => { await page.locator(square).click(); await page.locator(foot).waitFor(); };
        const press = page.locator(`${foot} .lib-switch`), says = page.locator(`${foot} .sub`);
        // every word of the foot is there to read, and the models still are
        const fits = async (what) => {
          const f = await page.evaluate(() => {
            const pop = document.querySelector("#pop"), foot = pop.querySelector(".check-foot"), r = foot.getBoundingClientRect(), p = pop.getBoundingClientRect();
            return { cut: foot.scrollHeight > foot.clientHeight + 1 || foot.scrollWidth > foot.clientWidth + 1, out: r.bottom > p.bottom + 1 || r.right > p.right + 1 || p.right > innerWidth || p.bottom > innerHeight,
              list: document.querySelector("#list").clientHeight, page: document.documentElement.scrollWidth > innerWidth };
          });
          assert.deepEqual({ cut: f.cut, out: f.out, page: f.page }, { cut: false, out: false, page: false }, what);
          assert.ok(f.list >= 100, `${what}: ${f.list}px left for the models`);
        };

        // no model picked: what to do first, and nothing to press
        await open();
        const pickFirst = await say(PICK_FIRST);
        if (lang !== "en") assert.notEqual(pickFirst, PICK_FIRST);
        assert.deepEqual(await says.allTextContents(), [pickFirst]);
        assert.equal(await press.isDisabled(), true);
        await fits("no model picked");

        // a model picked: what turning it on does, in the reader's language
        await page.locator("#pop #list li", { hasText: "glm-5-air" }).first().click();
        await page.waitForFunction((s) => document.querySelector(s + " .v:not(.empty)"), square);
        assert.equal(await page.locator("#pop .check-foot").count(), 0, "the switch outlives its picker");
        await open();
        assert.equal(await press.getAttribute("aria-checked"), "false");
        const words = (await says.allTextContents()).join("\n");
        assert.ok(words.includes("Claude Code") && words.includes("Anthropic"), words);
        if (lang !== "en") assert.ok(!words.includes("runs in"), words);
        await fits("off");

        // refused, it is off again, says why, and the picker stays
        now.refuse = "{file} turns Claude Code's hooks off ({key}), so magpie can't check its actions.".replace("{file}", "/test/settings.json").replace("{key}", "disableAllHooks");
        await press.click();
        await page.waitForFunction(() => document.querySelector("#status").classList.contains("err"));
        assert.equal(await press.getAttribute("aria-checked"), "false");
        assert.equal(await press.isDisabled(), false);
        const why = await page.locator("#status").textContent();
        assert.ok(why.includes("disableAllHooks") && (lang === "en" || !why.includes("turns Claude Code's")), why);
        now.refuse = "";

        // on: posted, the picker closes, and Details says what the model does
        now.beside = true;
        await press.click();
        await page.waitForFunction(() => document.querySelector("#pop").hidden);
        assert.deepEqual(sets.at(-1), { agent: "claude", field: "action_check", value: "on" });
        const hint = page.locator(square).locator("xpath=..").locator(".ag-hint");
        assert.equal(await hint.textContent(), await say("checks what Claude Code would ask you, in Manual mode"));
        await open();
        assert.equal(await press.getAttribute("aria-checked"), "true");
        assert.equal((await says.allTextContents()).at(-1), await say(BESIDE));
        await fits("on");
        await press.click();
        await page.waitForFunction(() => document.querySelector("#pop").hidden);
        assert.deepEqual(sets.at(-1), { agent: "claude", field: "action_check", value: "" });
        assert.equal(await hint.textContent(), await say("the model that checks each action in auto mode"));

        // the next picker, of another model, has none
        await page.locator(`${cc} .ag-exp .field.ag-pick[data-key="subagent"]`).click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        assert.equal(await page.locator("#pop .check-foot").count(), 0);
        assert.deepEqual(errors, []);
      });
    }
  }
}
