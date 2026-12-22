// Run with Node's test runner and Playwright on the module path; see README.md.
// A Claude account's model with a fast mode (k0255947 on X: Opus 5.5 on a
// Claude subscription) is switched fast as any is, and every place it is
// says what Anthropic bills it to: the bolt in Claude Code's picker, off
// and on ("quicker, at a higher price, billed by Anthropic as extra
// usage"), and a routing group's member, its Fast row in the speed menu
// and its button's title once Fast. An Anthropic key's model beside it
// keeps the plain words, which say nothing of extra usage. Window and
// 440px tray panel, en zh zh-TW ja de ko, Chromium and WebKit;
// MAGPIE_ASSETS selects older assets to see it fail, BROWSER narrows a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");

const options = [
  { value: "magpie/claude/claude-opus-5-5", ref: "claude/claude-opus-5-5", label: "Opus 5.5", group: "Claude", fastFor: "claude", fastExtra: true },
  { value: "magpie/an/claude-opus-5-5", ref: "an/claude-opus-5-5", label: "Opus 5.5 (key)", group: "Anthropic", fastFor: "claude" },
  { value: "magpie/claude/claude-sonnet-5-5", ref: "claude/claude-sonnet-5-5", label: "Sonnet 5.5", group: "Claude" },
];
const models = [
  { id: "claude/claude-opus-5-5", name: "claude-opus-5-5", providerName: "Claude", icon: "generic", canFast: true, fastExtra: true },
  { id: "an/claude-fable-5-2", name: "claude-fable-5-2", providerName: "Anthropic", icon: "generic", canFast: true },
];
const members = models.map((m) => m.id);
const groups = () => ({
  models, pools: [],
  groups: [{ id: "opus", name: "Opus", members, fast: [], routing: "order", ready: true,
    memberInfo: models.map((m) => ({ id: m.id, ready: true, canFast: true, fastExtra: !!m.fastExtra })) }],
});

function serve(lang, posts) {
  const agents = [{ id: "claude", name: "Claude Code", path: "/test/claude", wired: true, fields: [{ key: "model", label: "model", value: options[0].value, options }] }];
  const providers = { providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } };
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/update/using") return json({});
    if (url.pathname === "/api/agent-fast") {
      posts.push({ path: url.pathname, body: req.postDataJSON() });
      return json({ fast: req.postDataJSON().fast });
    }
    if (req.method() === "POST" && url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(req.postData() || "{}") });
      return json(groups());
    }
    if (url.pathname === "/api/state") return json({ agents, profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const EXTRA = {
  off: "Send {model} fast for {agent}: quicker, at a higher price, billed by Anthropic as extra usage",
  on: "{model} is sent fast for {agent}: quicker, at a higher price, billed by Anthropic as extra usage. Click to send it at the usual speed",
  note: "quicker, at a higher price, billed by Anthropic as extra usage",
  member: "Sent in its vendor's fast mode whatever the agent asks: quicker, at a higher price, billed by Anthropic as extra usage",
  speed: "Sent at this speed with every request for {id} from an agent with no fast pick of its own. Fast is quicker, at a higher price, billed by Anthropic as extra usage",
};
const PLAIN = {
  off: "Send {model} fast for {agent}: quicker, at a higher price",
  note: "quicker, at a higher price",
  member: "Sent in its vendor's fast mode whatever the agent asks: quicker, at a higher price",
};
// the words in the page's language, with English kept where untranslated
const wordsIn = (page, lang) => page.evaluate(([lang, extra, plain]) => {
  const T = (k, v = {}) => Object.entries(v).reduce((s, [a, b]) => s.replaceAll("{" + a + "}", b), (lang === "en" ? k : I18N[lang]?.[k]) || k);
  const ag = { model: "Opus 5.5", agent: "Claude Code" };
  const missing = lang === "en" ? [] : Object.values(extra).filter((k) => !I18N[lang]?.[k]);
  return {
    missing, fast: T("Fast"), std: T("Standard speed"), edit: T("Edit"),
    off: T(extra.off, ag), on: T(extra.on, ag), note: T(extra.note), member: T(extra.member),
    keyOff: T(plain.off, { model: "Opus 5.5 (key)", agent: "Claude Code" }), plainNote: T(plain.note), plainMember: T(plain.member),
  };
}, [lang, EXTRA, PLAIN]);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a Claude account's fast mode says it is billed as extra usage", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const panel of [false, true]) {
      await t.test(`${lang} ${panel ? "tray panel 440px" : "window"}`, async () => {
        const posts = [];
        const page = await (await browser.newContext({ viewport: panel ? { width: 440, height: 560 } : { width: 1100, height: 1000 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/" + (panel ? "?mode=panel" : "?view=agents"));
        const row = '.row.agent[data-id="claude"]';
        await page.locator(row).waitFor();
        const w = await wordsIn(page, lang);
        assert.deepEqual(w.missing, [], `every string has its ${lang}`);

        // Claude Code's picker: the bolt on the Claude account's Opus 5.5
        const field = panel ? `${row} .ag-open .field[data-key="model"]` : `${row} > .field.ag-start[data-key="model"]`;
        if (panel && !(await page.locator(field).isVisible())) {
          await page.locator(`${row} .ag-sum`).click();
          await page.locator(field).waitFor({ state: "visible" });
        }
        await page.locator(field).click();
        const pop = "#pop:not([hidden]) #list li";
        await page.locator(pop).first().waitFor();
        const sub = page.locator(pop).filter({ hasText: /^Opus 5\.5$|Opus 5\.5(?! \(key\))/ }).first();
        const bolt = sub.locator("button.fast");
        await page.mouse.move(2, 2);
        assert(await bolt.isVisible(), "the account's Opus 5.5 has its bolt");
        assert.equal(await bolt.getAttribute("title"), w.off);
        const key = page.locator(pop).filter({ hasText: "Opus 5.5 (key)" }).first();
        await key.hover();
        assert.equal(await key.locator("button.fast").getAttribute("title"), w.keyOff, "an Anthropic key's stays plain");
        assert.equal(await page.locator(pop).filter({ hasText: "Sonnet 5.5" }).locator("button.fast").count(), 0, "no fast mode: no bolt");
        await bolt.click();
        // waits on the state, not a duration
        await page.waitForFunction(() => document.querySelector("#pop:not([hidden]) #list li button.fast.on"));
        assert.deepEqual(posts.filter((p) => p.path === "/api/agent-fast").map((p) => p.body), [{ for: "claude", ref: "claude/claude-opus-5-5", fast: true }]);
        assert.equal(await bolt.getAttribute("aria-pressed"), "true");
        assert.equal(await bolt.getAttribute("title"), w.on);
        await page.keyboard.press("Escape");
        if (panel) return page.context().close();

        // a routing group's member: the Fast row and the button's title
        await page.goto("http://magpie.test/?view=groups");
        const card = page.locator('.rt-group[data-id="opus"]');
        await card.waitFor();
        await card.locator("button", { hasText: w.edit }).click();
        const ed = page.locator(".rt-gedit");
        const fast = (name) => ed.locator(".fbrow", { has: page.locator(".n", { hasText: name }) }).locator("button.rt-fast");
        const option = (text) => page.locator("#pop:not([hidden]) #list li:not(.group)", { has: page.locator(".v", { hasText: new RegExp("^" + text + "$") }) });
        const fastRow = async (name) => {
          await fast(name).click();
          await option(w.std).waitFor();
          return option(w.fast).textContent();
        };
        const keyRow = await fastRow("claude-fable-5-2");
        assert(keyRow.includes(w.plainNote) && !keyRow.includes(w.note), `an Anthropic key's Fast row stays plain: ${keyRow}`);
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => document.querySelector("#pop").hidden);
        const subRow = await fastRow("claude-opus-5-5");
        assert(subRow.includes(w.note), `the account's Fast row says extra usage: ${subRow}`);
        await option(w.fast).click();
        await page.waitForFunction(() => document.querySelector("#pop").hidden);
        assert.equal(await fast("claude-opus-5-5").textContent(), w.fast);
        assert.equal(await fast("claude-opus-5-5").getAttribute("title"), w.member);
        await page.context().close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
