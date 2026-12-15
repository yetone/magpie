// Run with Node's test runner and Playwright on the module path; see README.md.
// An account's models picker folds, under Advanced, the model ids the
// account has beyond the provider's list (DD on Discord: Claude Mythos 5.2
// on one setup-token account, which no list names). Folded by default; open
// on an account that has some. Save posts provider/accountadded with the
// ids, trimmed and each once, and none takes them off. The field fits at
// 900px and 420px, in every language, on Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const fresh = () => ({
  id: "claude", name: "Claude", icon: "claude-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "claude-opus-5", name: "", on: true }, { id: "claude-sonnet-5", name: "", on: true }],
  agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: {
    agent: "claude", agentName: "Claude Code", user: "a@example.com", plan: "MAX",
    logins: [
      { user: "a@example.com", plan: "MAX", active: true, on: true },
      { user: "B@Example.com", plan: "MAX", on: true },
    ],
  },
  accountAdded: { "b@example.com": ["claude-mythos-5-2"] },
});

function serve(lang, posts) {
  const p = fresh();
  const providers = { providers: [p], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/provider/accountadded" && route.request().method() === "POST") {
      const body = route.request().postDataJSON();
      posts.push(body);
      const am = { ...(p.accountAdded || {}) };
      if (body.allow.length) am[body.account.toLowerCase()] = body.allow;
      else delete am[body.account.toLowerCase()];
      p.accountAdded = am;
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const keys = [
  "Model ids this account has beyond the list, comma separated",
  "Model ids this key has beyond the list, comma separated",
  "Added model ids",
  "{who} also serves {models}",
  "{who} serves no added models",
];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [900, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    for (const width of widths) {
      test(`${engine} ${lang} ${width}px: an account's added model ids fold under Advanced`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-account-added.png`) });
          }
          await browser.close();
        });
        page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [];
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Claude" }).first().click();
        await page.locator(".editor .accts .acc .amodels").first().waitFor({ state: "attached" });
        await page.waitForFunction(() => typeof window.acctModelsBox == "function");
        const row = (id) => page.locator(`.editor .accts .acc[data-account-id="${id}"]`);
        const reveal = async (id) => {
          if (await row(id).locator(".amodels").isVisible()) return;
          await row(id).hover();
          await row(id).locator(".acc-more").click();
        };

        // A has none: its fold is shut
        await reveal("a@example.com");
        await row("a@example.com").locator(".amodels").click();
        const foldA = row("a@example.com").locator(".acct-models details.acm-added");
        await foldA.waitFor();
        assert.equal(await foldA.evaluate((d) => d.open), false, "a fold with nothing in it opens shut");
        assert.equal(await foldA.locator("summary").textContent(), lang === "en" ? "Advanced" : await page.evaluate((l) => I18N[l].Advanced, lang));
        await foldA.locator("summary").click();
        const inA = foldA.locator("input");
        await inA.waitFor();
        const saveA = foldA.locator("button");
        assert(await saveA.isDisabled(), "Save waits for a change");
        await inA.fill(" claude-x-1, claude-x-1 claude-x-2 ");
        assert(await saveA.isEnabled());
        // the field and its Save fit in the row
        const fit = await foldA.evaluate((d) => {
          const box = d.closest(".acc").getBoundingClientRect();
          return [...d.querySelectorAll("input, button")].every((e) => { const r = e.getBoundingClientRect(); return r.width > 0 && r.left >= box.left - 1 && r.right <= box.right + 1; });
        });
        assert(fit, "the field or its Save sticks out of the row");
        let n = posts.length;
        await saveA.click();
        for (let i = 0; i < 60 && posts.length === n; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts.at(-1), { id: "claude", account: "a@example.com", allow: ["claude-x-1", "claude-x-2"] });

        // B has one: its fold opens on it, and an empty field takes it off
        if (!await row("B@Example.com").locator(".acct-models").count()) {
          await reveal("B@Example.com");
          await row("B@Example.com").locator(".amodels").click();
        }
        const foldB = row("B@Example.com").locator(".acct-models details.acm-added");
        await foldB.waitFor();
        assert.equal(await foldB.evaluate((d) => d.open), true, "a fold with ids in it opens open");
        assert.equal(await foldB.locator("input").inputValue(), "claude-mythos-5-2");
        await foldB.locator("input").fill("");
        n = posts.length;
        await foldB.locator("input").press("Enter");
        for (let i = 0; i < 60 && posts.length === n; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts.at(-1), { id: "claude", account: "B@Example.com", allow: [] });

        if (lang !== "en") {
          const missing = await page.evaluate(([l, ks]) => ks.filter((k) => !I18N[l]?.[k]), [lang, keys]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
