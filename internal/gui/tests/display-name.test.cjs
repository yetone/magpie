// Run with Node's test runner and Playwright on the module path; see README.md.
// VIDDsys39 on X: a subscription's vendor name is long beside a model in an
// agent's list. Its settings take a Display name under Advanced: empty shows
// the vendor's name in grey, a save sends what was typed and leaves it out
// when it wasn't touched, a name another provider goes by says so, and a
// provider of keys, which has a Name of its own, has no such row. Every
// language, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const base = { chat: "", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], proxy: "" };
const sub = (id, agentName, more) => ({
  ...base, id, name: agentName, icon: id + "-color", models: [{ id: "m-" + id, name: "M " + id, on: true }],
  account: { agent: id, agentName, user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] }, ...more,
});
const codex = sub("codex", "Codex");
const claude = sub("claude", "claude", { name: "CC", displayName: "CC", vendorName: "Claude Code" });
const relay = {
  ...base, id: "relay", name: "Relay Hub", icon: "generic", host: "relay.example", chat: "https://relay.example/v1",
  models: [{ id: "gpt-6", name: "gpt-6", on: true }], key: { set: true, masked: "sk-…one" }, balanceToken: { takes: false, set: false },
};

function serve(lang, theme, posts) {
  const providers = { providers: [codex, claude, relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/provider/") && route.request().method() === "POST") {
      const body = route.request().postDataJSON();
      posts.push({ action: url.pathname.slice("/api/provider/".length), body });
      if (body.displayName === "Relay Hub") return route.fulfill({ status: 400, json: { error: "That name is taken" } });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const HINT = "Shown in place of {name}, beside its models too";
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [980, 420]) {
      const open = async (t, name, theme = "light") => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, theme, posts));
        await page.goto("http://magpie.test/?view=providers");
        const w = await page.evaluate(([lang, ks]) => Object.fromEntries(ks.map((k) => [k, (I18N[lang] || {})[k] || (lang === "en" ? k : "")])), [lang, ["Display name", HINT, "That name is taken", "Save"]]);
        await page.locator(".row.provider", { hasText: name }).click();
        await page.locator(".editor .bar").waitFor();
        const adv = page.locator(".editor details.advanced");
        await adv.waitFor({ state: "attached" });
        return { page, errors, posts, w, adv, row: page.locator(".editor details.advanced input.display-name") };
      };
      const save = async (page, posts, w) => {
        const n = posts.length;
        await page.locator(".editor .bar").getByRole("button", { name: w.Save, exact: true }).click();
        for (let i = 0; i < 100 && posts.length === n; i++) await page.waitForTimeout(50);
        assert.equal(posts.length, n + 1, "one save");
        return posts.at(-1);
      };

      test(`${engine} ${lang} ${width}: a subscription takes a display name under Advanced`, async (t) => {
        const { page, errors, posts, w, adv, row } = await open(t, "Codex");
        for (const [k, v] of Object.entries(w)) assert.ok(v, `${k} has its ${lang}`);
        await row.waitFor({ state: "attached" });
        assert.equal(await adv.evaluate((d) => d.open), false, "Advanced stays shut while none is given");
        await adv.locator(":scope > summary").click();
        await row.waitFor({ state: "visible" });
        assert.equal(await row.inputValue(), "");
        assert.equal(await row.getAttribute("placeholder"), "Codex", "the vendor's name in grey");
        const text = await adv.innerText();
        assert.ok(text.includes(w["Display name"]), "the row is named");
        assert.ok(text.includes(w[HINT].replace("{name}", "Codex")), "what it does is said");
        assert.equal(await row.evaluate((i) => (i.getAttribute("aria-describedby") || "").split(" ").map((id) => document.getElementById(id)?.textContent.trim()).join(" ")), w[HINT].replace("{name}", "Codex"), "and read out with the field");
        const r = await row.boundingBox();
        assert.ok(r.width > 60 && r.x >= 0 && r.x + r.width <= width, `the field fits: ${JSON.stringify(r)}`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no sideways scroll");
        await row.fill("  CX ");
        const sent = await save(page, posts, w);
        assert.equal(sent.action, "save");
        assert.equal(sent.body.id, "codex");
        assert.equal(sent.body.displayName, "CX");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: one given opens Advanced, is kept, and is cleared`, async (t) => {
        const { page, errors, posts, w, adv, row } = await open(t, "CC");
        await row.waitFor({ state: "visible" });
        assert.equal(await adv.evaluate((d) => d.open), true, "Advanced opens with one given");
        assert.equal(await row.inputValue(), "CC");
        assert.equal(await row.getAttribute("placeholder"), "Claude Code");
        const kept = await save(page, posts, w);
        assert.equal("displayName" in kept.body, false, "left out when it wasn't touched, so it is kept");
        await page.locator(".editor .bar").waitFor({ state: "detached" });
        await page.locator(".row.provider", { hasText: "CC" }).click();
        await row.waitFor({ state: "visible" });
        await row.fill("");
        assert.equal((await save(page, posts, w)).body.displayName, "", "cleared");
        await page.locator(".editor .bar").waitFor({ state: "detached" });
        await page.locator("#pvQ").fill("claude code");
        await page.locator(".row.provider", { hasText: "Codex" }).waitFor({ state: "hidden" });
        assert.equal(await page.locator(".row.provider", { hasText: "CC" }).isVisible(), true, "found by its vendor's name too");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: a name taken is said, and a provider of keys has no such row`, async (t) => {
        const { page, errors, posts, w, adv, row } = await open(t, "Codex");
        await adv.locator(":scope > summary").click();
        await row.fill("Relay Hub");
        await save(page, posts, w);
        await page.getByText(w["That name is taken"]).first().waitFor({ state: "visible" });
        assert.equal(await row.inputValue(), "Relay Hub", "what was typed is still there");
        assert.deepEqual(errors, []);
        const keyed = await open(t, "Relay Hub");
        await keyed.adv.locator("*").first().waitFor({ state: "attached" });
        await keyed.page.waitForLoadState("networkidle");
        assert.equal(await keyed.row.count(), 0);
        assert.deepEqual(keyed.errors, []);
      });
    }
  }

  if (process.env.ARTIFACT_DIR) for (const theme of ["light", "dark"]) for (const width of [980, 420])
    test(`${engine} ${theme} ${width}: picture`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 900 }, deviceScaleFactor: 2, reducedMotion: "reduce" })).newPage();
      page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", serve("zh", theme, []));
      await page.goto("http://magpie.test/?view=providers");
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.locator(".row.provider", { hasText: "CC" }).waitFor();
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `list-${theme}-${width}.png`) });
      await page.locator(".row.provider", { hasText: "CC" }).click();
      const row = page.locator(".editor input.display-name");
      await row.waitFor({ state: "visible" });
      await row.scrollIntoViewIfNeeded();
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `editor-${theme}-${width}.png`) });
    });
}
