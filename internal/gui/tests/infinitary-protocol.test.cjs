// Run with Node's test runner and Playwright on the module path; see README.md.
// Arobotmaster (#9814; jinpwng on X): one computer's Infinitary passed its
// check on OpenAI Responses, another on Chat Completions, and magpie's
// connection file always said Chat. Infinitary's opened row has the
// Protocol row the others have, picked in the app's menu (never a native
// select), of the three Infinitary's connection file takes: OpenAI Chat
// Completions (unpicked, as before), OpenAI Responses or Anthropic
// Messages. The pick posts infinitary's protocol field. In Chromium and
// WebKit, in every language, at a narrow width. No backend: the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
// as infinitary.go offers them: Chat is "", the one unpicked
const protocols = [
  { value: "", label: "OpenAI Chat Completions", note: "openai-completions" },
  { value: "openai-responses", label: "OpenAI Responses", note: "openai-responses" },
  { value: "anthropic-messages", label: "Anthropic Messages", note: "anthropic-messages" },
];
const inf = (proto) => ({
  id: "infinitary", name: "Infinitary", path: "~/.config/magpie/infinitary/models.json", icon: "infinitary-color", wired: true, menu: true,
  chosenIn: { where: "Settings › Intelligence › Connection file", path: "/Users/u/.config/magpie/infinitary/models.json", key: "local-0123456789abcdef0123456789abcdef0123456789abcdef-infinitary" },
  fields: [
    { key: "provider", label: "provider", value: "magpie", options: [{ value: "magpie", label: "magpie", icon: "magpie", note: "every magpie model in Infinitary, once its connection file is approved there" }] },
    { key: "protocol", label: "protocol", value: proto, options: protocols, quiet: true },
  ],
  models: { shown: 3, listed: 3, by: [{ name: "Relay", n: 3 }], names: [] },
});

function server(lang, proto, sets) {
  let cur = { agents: [inf(proto)], profiles: [] };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ ...cur, settings: { lang, theme: "light", guideHidden: true } });
    if (url.pathname === "/api/set") {
      const body = req.postDataJSON();
      sets.push(body);
      cur = JSON.parse(JSON.stringify(cur));
      cur.agents[0].fields.find((f) => f.key === body.field).value = body.value;
      return json({ ...cur, settings: { lang, theme: "light", guideHidden: true } });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await route.fulfill(body ? { body, contentType } : { status: 404, body: "" });
  };
}

const row = '.row.agent[data-id="infinitary"]';
const shown = { "": "OpenAI Chat Completions", "openai-responses": "OpenAI Responses" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    // unpicked it is Chat, and Responses is picked; picked, Chat again
    for (const [proto, to] of [["", "openai-responses"], ["openai-responses", ""]]) {
      test(`${engine} ${lang}: Infinitary's Protocol row shows ${shown[proto]} and picks ${shown[to]}`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width: 560, height: 800 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], sets = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, proto, sets));
        await page.goto("http://magpie.test/?view=agents");
        await page.locator(row).waitFor();
        const tr = (s) => page.evaluate(([l, s]) => (l === "en" ? s : I18N[l][s]), [lang, s]);
        assert.ok(await tr("Protocol"), `Protocol has no ${lang}`);

        // not a control on the row
        assert.equal(await page.locator(`${row} > * .field[data-key="protocol"]:not(.ag-protocol)`).count(), 0);
        await page.locator(`${row} .ag-link`).click();
        await page.locator(`${row} .ag-exp`).waitFor();
        const kv = page.locator(`${row} .ag-exp .ag-kv`, { has: page.locator(".ag-protocol") });
        assert.equal(await kv.count(), 1, "no Protocol row");
        assert.equal(await kv.locator(".ag-k").textContent(), await tr("Protocol"));
        const b = kv.locator(".ag-protocol");
        assert.equal(await b.locator(".v").textContent(), shown[proto]);

        const y = await page.evaluate(() => scrollY);
        await b.click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        assert.equal(await page.evaluate(() => scrollY), y, "a click scrolled the page");
        const items = page.locator("#pop:not([hidden]) #list li");
        const texts = await items.allTextContents();
        assert.equal(texts.length, 3, texts.join(" | "));
        for (const p of protocols) assert.ok(texts.some((s) => s.includes(p.label)), `${p.label} not offered: ${texts.join(" | ")}`);
        assert.equal(await page.locator("select").count(), 0, "a native select");
        const on = page.locator("#pop:not([hidden]) #list li.cur");
        assert.equal(await on.count(), 1, "one shown as picked");
        assert.ok((await on.textContent()).includes(shown[proto]), await on.textContent());

        await items.filter({ hasText: shown[to] }).click();
        await page.waitForFunction(() => document.querySelector("#status")?.textContent);
        assert.deepEqual(sets, [{ agent: "infinitary", field: "protocol", value: to }]);
        await page.locator(`${row} .ag-protocol .v`, { hasText: shown[to] }).waitFor();
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the Agents view overflows");
        assert.deepEqual(errors, []);
      });
    }
  }
}
