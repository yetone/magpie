// Run with Node's test runner and Playwright on the module path; see README.md.
// A usage cap takes one decimal place (dzxx on Discord: 99.5, 99.9), the
// account's and a window's own alike. Other… takes 99.9 typed in place (a
// comma for the decimal point too), posts it as 99.9, and the pill, the
// meter and its mark say 99.9, never 99 or 99.0; 99.95, 100 and 0.05 are
// refused with the range in the status line, and nothing is posted. A
// whole cap still reads as before: "Cap 70%". Narrow and wide, in every
// language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const inHours = (h) => new Date(Date.now() + h * 3600e3 + 60e3).toISOString();
const win = (name, used, h) => ({ name, capId: name.toLowerCase(), used, resetsAt: inHours(h), capped: true });
const fresh = () => ({
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "", on: true }],
  agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: {
    agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS",
    logins: [
      { user: "me@example.com", plan: "PLUS", active: true, on: true },
      { user: "Spare@Example.com", plan: "PLUS", on: true },
    ],
  },
  // the spare at 99.95% of its week under a 99.9% cap: held
  accountCaps: { "me@example.com": 70, "spare@example.com": 99.9 },
});
const usage = () => ({
  "me@example.com": { provider: "codex", windows: [win("5 hours", 10, 4), win("Weekly", 20, 100)] },
  "Spare@Example.com": { provider: "codex", windows: [win("5 hours", 10, 4), win("Weekly", 99.95, 3)] },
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
    if (url.pathname === "/api/login/usage") return json(url.searchParams.get("agent") === "codex" ? usage() : {});
    if (url.pathname === "/api/provider/accountcap" && route.request().method() === "POST") {
      const body = route.request().postDataJSON();
      posts.push(body);
      const caps = { ...(p.accountCaps || {}) };
      if (body.cap) caps[body.account.toLowerCase()] = body.cap;
      else delete caps[body.account.toLowerCase()];
      p.accountCaps = caps;
      return json(providers);
    }
    if (url.pathname === "/api/provider/windowcap" && route.request().method() === "POST") {
      const body = route.request().postDataJSON();
      posts.push(body);
      const all = structuredClone(p.accountWindowCaps || {}), k = body.account.toLowerCase();
      const caps = all[k] || {};
      if (body.cap) caps[body.window] = body.cap;
      else delete caps[body.window];
      if (Object.keys(caps).length) all[k] = caps; else delete all[k];
      p.accountWindowCaps = all;
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const NEW = ["A share of your own, 0.1–99.9%", "A cap is a share from 0.1% to 99.9%, one decimal place at most"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [420, 1100]) {
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      const label = `${engine} ${width} ${lang}`;
      test(`${label}: 99.9 typed as an account's cap and a window's own is posted and shown as 99.9`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-cap-decimal.png`) });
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
        await page.locator(".row.provider", { hasText: "Codex" }).first().click();
        await page.locator(".editor .accts .acc .aq-w").first().waitFor();
        const row = (id) => page.locator(`.editor .accts .acc[data-account-id="${id}"]`);
        const pill = (id) => row(id).locator(".acap");
        const menu = page.locator(".proto-menu");
        const capText = (n) => page.evaluate((n) => t("Cap {n}%", { n }), n);
        const posted = async (n) => {
          for (let i = 0; i < 60 && posts.length === n; i++) await new Promise((r) => setTimeout(r, 50));
          return posts.at(-1);
        };
        // the menu's Other… (the row Stops is under it); and its note, the range
        const other = async (opener) => {
          await opener.scrollIntoViewIfNeeded();
          await opener.click();
          await menu.waitFor();
          return menu.locator(".pm-item", { has: page.getByText(await page.evaluate(() => t("Other…")), { exact: true }) });
        };

        // the spare's 99.9 from the file: its pill, its mark, and held at it
        assert.equal(await pill("Spare@Example.com").textContent(), await capText(99.9));
        assert.deepEqual(await row("Spare@Example.com").locator(".aq-cap").evaluateAll((ms) => ms.map((m) => m.style.left)), ["99.9%", "99.9%"]);
        assert.equal(await row("Spare@Example.com").locator(".acap-held").count(), 1);
        assert.match(await pill("Spare@Example.com").getAttribute("title"), /99\.9/);
        assert.doesNotMatch(await pill("Spare@Example.com").getAttribute("title"), /99\.0|\b99%/);
        // a whole cap reads as it did
        assert.equal(await pill("me@example.com").textContent(), await capText(70));

        // me's account cap: Other…, a bad share refused, then 99.9
        let item = await other(pill("me@example.com"));
        assert.match(await item.textContent(), /0\.1–99\.9%|0,1–99,9/);
        await item.click();
        let typed = row("me@example.com").locator("input.acap-in");
        await typed.waitFor();
        assert.equal(await typed.getAttribute("placeholder"), "0.1–99.9");
        assert.equal(await typed.getAttribute("inputmode"), "decimal");
        const bad = await page.evaluate(() => t("A cap is a share from 0.1% to 99.9%, one decimal place at most"));
        let n = posts.length;
        await typed.fill("99.95");
        await typed.press("Enter");
        await page.waitForFunction((w) => document.querySelector("#status")?.textContent === w, bad);
        await page.waitForTimeout(150);
        assert.equal(posts.length, n, "99.95 posted");
        assert.equal(await page.locator(".proto-menu").count(), 0, "Enter opened the cap's menu again");
        for (const no of ["100", "0.05"]) {
          await (await other(pill("me@example.com"))).click();
          typed = row("me@example.com").locator("input.acap-in");
          await typed.waitFor();
          await typed.fill(no);
          await typed.press("Enter");
          await page.waitForTimeout(150);
          assert.equal(posts.length, n, `${no} posted`);
        }
        await (await other(pill("me@example.com"))).click();
        typed = row("me@example.com").locator("input.acap-in");
        await typed.waitFor();
        await typed.fill("99.9");
        await typed.press("Enter");
        assert.deepEqual(await posted(n), { id: "codex", account: "me@example.com", cap: 99.9 });
        const want = await capText(99.9);
        await page.waitForFunction((want) => document.querySelector('.editor .acc[data-account-id="me@example.com"] .acap')?.textContent === want, want);
        assert.deepEqual(await row("me@example.com").locator(".aq-cap").evaluateAll((ms) => ms.map((m) => m.style.left)), ["99.9%", "99.9%"]);
        // the menu lists it beside the shares it has, as set
        await pill("me@example.com").click();
        await menu.waitFor();
        assert.ok((await menu.locator(".pm-name").allTextContents()).includes("99.9%"));
        await page.keyboard.press("Escape");

        // a comma is a decimal point: 99,5
        await (await other(pill("me@example.com"))).click();
        typed = row("me@example.com").locator("input.acap-in");
        await typed.waitFor();
        assert.equal(await typed.inputValue(), "99.9");
        n = posts.length;
        await typed.fill("99,5");
        await typed.press("Enter");
        assert.deepEqual(await posted(n), { id: "codex", account: "me@example.com", cap: 99.5 });
        const want5 = await capText(99.5);
        await page.waitForFunction((want) => document.querySelector('.editor .acc[data-account-id="me@example.com"] .acap')?.textContent === want, want5);

        // me's week: its meter's Other…, 99.9
        const meter = row("me@example.com").locator('.aq-set[role="button"]').nth(1);
        await (await other(meter)).click();
        typed = row("me@example.com").locator("input.acap-in");
        await typed.waitFor();
        assert.equal(await typed.getAttribute("placeholder"), "0.1–99.9");
        n = posts.length;
        await typed.fill("99.9");
        await typed.press("Enter");
        assert.deepEqual(await posted(n), { id: "codex", account: "me@example.com", window: "weekly", cap: 99.9 });
        await page.waitForFunction((want) => [...document.querySelectorAll('.editor .acc[data-account-id="me@example.com"] .aq-own')].some((e) => e.textContent === want), want);
        assert.match(await row("me@example.com").locator('.aq-set[role="button"]').nth(1).getAttribute("title"), /99\.9/);

        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), "no page scroll sideways");
        if (lang !== "en") {
          const missing = await page.evaluate(([l, keys]) => keys.filter((k) => !I18N[l][k]), [lang, NEW]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
