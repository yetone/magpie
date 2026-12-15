// Run with Node's test runner and Playwright on the module path; see README.md.
// Hide accounts is one switch for every page (paultian in #feedback: the
// Providers page had a switch of its own, so Providers could be hidden
// while Routing wasn't). Routing's, Usage's and Providers' buttons are the
// same switch: turned on any page, every page is hidden and every button
// says so, live in another window and the tray panel too. What an earlier
// version stored for either page is folded into it: hidden on either then
// is hidden everywhere now. Every language, wide and narrow; no backend.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const MAIL = "dev.one@example.com";
// as provider.Mask shows a key: its first four and last four (#8165)
const KEY_VALUES = ["sk-T…7a2f", "sk-u…91c0", "sk-s…e3d4", "sk-h…b8a6"];
// a provider with one key and no Accounts list: its key box's placeholder
// names the key ("sk-…abcd · paste a new key to replace it")
const SOLO_KEY = "sk-Q…5e0f";
const KEY_COPIES = { a: "sk-test-copy-team", b: "sk-test-copy-unnamed", c: "sk-test-copy-spare" };

function serve(lang, panel, asked, copied) {
  const base = { icon: "generic", chat: "", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], proxy: "" };
  const providers = { providers: [
    { ...base, id: "codex", name: "Codex", icon: "codex-color", models: [{ id: "gpt-6", name: "GPT-6", on: true }], account: { agent: "codex", agentName: "Codex", user: MAIL, plan: "PLUS", logins: [{ agent: "codex", user: MAIL, plan: "PLUS", active: true, on: true }] } },
    { ...base, id: "relay", name: "Relay", icon: "generic", models: [{ id: "m", name: "M", on: true }], key: { set: true, masked: KEY_VALUES[3] }, keyList: [
      { id: "a", name: "Team", masked: KEY_VALUES[0], on: false, active: false },
      { id: "b", name: "", masked: KEY_VALUES[1], on: true },
      { id: "c", name: "Spare", masked: KEY_VALUES[2], on: false, active: false },
    ] },
    { ...base, id: "solo", name: "Solo", icon: "generic", models: [{ id: "s", name: "S", on: true }], key: { set: true, masked: SOLO_KEY } },
  ], presets: [], excluded: [], gateway: { running: true, window: true } };
  const quotas = [{ provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: MAIL, windows: [{ name: "5 hours", used: 20 }] }];
  const settings = { lang, theme: "light", tray: "panel", quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${!panel}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/provider/key") {
      const body = route.request().postDataJSON();
      asked.push(body);
      return json({ key: KEY_COPIES[body.account] });
    }
    if (url.pathname === "/api/copy") { copied.push(route.request().postDataJSON().text); return json({}); }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const KEYS = ["Hide accounts", "Accounts hidden", "Mask the accounts on every page — email addresses, account names, and the addresses you gave providers — for a screenshot to share", "Accounts are masked for a screenshot — click to show them", "Email addresses, account names, and the addresses you gave providers are blurred on every page, for a screenshot to share"];
const BTNS = { routing: "#rtMask", usage: "#usageMask", providers: "#pvMask" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1000, 420]) {
      // stored: what an earlier version left, [maskEmails, maskProviders]
      const launch = async (t, stored = [null, null]) => {
        const asked = [], copied = [];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        await context.addInitScript((v) => { try { if (!localStorage.getItem("seeded")) { if (v[0] !== null) localStorage.setItem("magpie.maskEmails", v[0]); if (v[1] !== null) localStorage.setItem("magpie.maskProviders", v[1]); localStorage.setItem("seeded", "1"); } } catch {} }, stored);
        const errors = [];
        const open = async (url) => {
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, url.includes("mode=panel"), asked, copied));
          await page.goto(url);
          return page;
        };
        return { open, errors, asked, copied };
      };
      const provText = (page) => page.evaluate(() => document.querySelector("#providers").innerText);
      const listed = (page) => page.waitForFunction(() => document.querySelector("#providers")?.innerText.includes("Codex"));
      // every page's button says the one state, in its words and its tooltip
      const says = async (page, on, where) => {
        for (const [view, sel] of Object.entries(BTNS)) {
          const b = page.locator(sel);
          if (!(await b.count())) continue;
          assert.equal(await b.getAttribute("aria-pressed"), String(on), `${view}'s button ${where}`);
          assert.equal(await b.locator("[data-t]").textContent(), await page.evaluate((k) => t(k), KEYS[on ? 1 : 0]), `${view}'s words ${where}`);
          assert.equal(await b.getAttribute("title"), await page.evaluate((k) => t(k), KEYS[on ? 3 : 2]), `${view}'s tooltip ${where}`);
        }
      };

      test(`${engine} ${lang} ${width}: Hide accounts is one switch on every page`, async (t) => {
        const { open, errors } = await launch(t);
        const page = await open("http://magpie.test/?view=routing");
        await page.locator("#rtMask").waitFor();
        await page.evaluate((m) => { const d = document.createElement("div"); d.id = "sample"; d.textContent = "Codex as " + m; document.querySelector("#view-routing").append(d); }, MAIL);
        // a second window on the same storage, on Providers, and the panel
        const other = await open("http://magpie.test/?view=providers");
        await listed(other);
        const panel = await open("http://magpie.test/?mode=panel");
        await panel.evaluate(() => setPanelTab("usage"));
        await panel.waitForFunction((m) => document.querySelector("#panelQuota")?.innerText.includes(m), MAIL);

        // turned on Routing: Routing hidden, every button on
        await page.locator("#rtMask").click();
        await page.waitForFunction(() => document.querySelector("#sample .pii"));
        await says(page, true, "after Routing's was turned on");

        // and Providers hidden too, its own button saying so
        await page.evaluate(() => show("providers"));
        await listed(page);
        await page.waitForFunction(() => document.querySelector("#view-providers .pii"));
        assert.ok(!(await provText(page)).includes(MAIL), "Providers shows the account while Routing's switch is on");
        await says(page, true, "on Providers");

        // and Usage
        await page.evaluate(() => show("usage"));
        await page.locator("#usageMask").waitFor();
        await page.waitForFunction((m) => { const u = document.querySelector("#view-usage .subscription-account .user"); return u && u.querySelector(".pii") && !u.textContent.includes(m); }, MAIL);
        await says(page, true, "on Usage");

        // live in the other window and the panel
        await other.waitForFunction(() => document.querySelector("#view-providers .pii"));
        assert.ok(!(await provText(other)).includes(MAIL));
        await says(other, true, "in another window");
        await panel.waitForFunction((m) => !document.querySelector("#panelQuota").innerText.includes(m), MAIL);

        // turned off from Providers, in the other window: every page back
        await other.locator("#pvMask").click();
        await other.waitForFunction(() => !document.querySelector(".pii"));
        assert.ok((await provText(other)).includes(MAIL));
        await says(other, false, "after Providers' was turned off");
        await page.waitForFunction(() => !document.querySelector(".pii"));
        await says(page, false, "in the first window, after the other turned it off");
        await page.evaluate(() => show("routing"));
        assert.equal(await page.locator("#sample").textContent(), "Codex as " + MAIL);
        await panel.waitForFunction((m) => document.querySelector("#panelQuota").innerText.includes(m), MAIL);

        // turned on from Usage: Providers hidden again, after a reload too
        await page.evaluate(() => show("usage"));
        await page.locator("#usageMask").click();
        await page.waitForFunction(() => document.querySelector("#view-usage .pii"));
        await page.reload();
        await page.evaluate(() => show("providers"));
        await listed(page);
        await page.waitForFunction(() => document.querySelector("#view-providers .pii"));
        await says(page, true, "after a reload");
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.maskEmails")), "1");
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.maskProviders")), null);

        // placed as Routing's: in the page's head row, after the search,
        // with Add provider last; in a narrow window the tools are a row
        // and the search a line of its own under them, across the page
        // (German's "Konten verborgen" leaves Add provider a line of its
        // own, under the rest, at the right)
        const box = await page.locator("#pvMask").boundingBox(), q = await page.locator("#pvQ").boundingBox();
        const add = await page.locator("#addProvider").boundingBox();
        const row = Math.abs((box.y + box.height / 2) - (add.y + add.height / 2)) < 4;
        if (width > 900 || lang !== "de") assert.ok(row, `beside Add provider: ${JSON.stringify([box, add])}`);
        if (row) assert.ok(box.x + box.width <= add.x + 1, `before Add provider: ${JSON.stringify([box, add])}`);
        else assert.ok(add.y >= box.y + box.height - 1 && add.x + add.width >= width - 24, `Add provider under it, at the right: ${JSON.stringify([box, add])}`);
        if (width > 900) {
          assert.ok(Math.abs((box.y + box.height / 2) - (q.y + q.height / 2)) < 4, `beside the search box: ${JSON.stringify([box, q])}`);
          assert.ok(box.x >= q.x + q.width - 1, `after the search box: ${JSON.stringify([box, q])}`);
        } else assert.ok(q.y >= Math.max(box.y + box.height, add.y + add.height) - 1, `the search under the tools: ${JSON.stringify([box, add, q])}`);
        assert.ok(add.x + add.width <= width, "inside the window");

        assert.equal(await page.locator("select").count(), 0, "no native select");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `no sideways scroll at ${width}px`);
        const missing = await page.evaluate(([keys, lang]) => lang === "en" ? [] : keys.filter((k) => !I18N[lang]?.[k]), [KEYS, lang]);
        assert.deepEqual(missing, [], `every string has its ${lang}`);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: Hide accounts masks every API key while keeping key labels`, async (t) => {
        const { open, errors, asked, copied } = await launch(t);
        const page = await open("http://magpie.test/?view=providers");
        await listed(page);
        const header = page.locator(".row.provider", { hasText: "Relay" }).first().locator(".key");
        const readKeys = () => page.evaluate(() => document.body.innerText + "\n" + [...document.querySelectorAll("[title]")].map((e) => e.title).join("\n"));
        assert.ok((await readKeys()).includes(KEY_VALUES[3]), `${KEY_VALUES[3]} should be visible before masking`);

        await page.locator("#pvMask").click();
        await page.waitForFunction(() => document.querySelector("#pvMask")?.getAttribute("aria-pressed") === "true");
        await page.waitForFunction(() => document.querySelector(".row.provider .key .pii"));
        assert.ok(!(await readKeys()).includes(KEY_VALUES[3]), "provider header key is masked");
        assert.ok((await header.getAttribute("title")).includes("•"), "provider header tooltip is masked");

        await page.locator(".row.provider", { hasText: "Relay" }).first().click();
        await page.locator(".accts.keys").waitFor();
        assert.ok((await page.locator('.accts.keys .acc[data-account-id="a"]').innerText()).includes("Team"));
        assert.ok((await page.locator('.accts.keys .acc[data-account-id="c"]').innerText()).includes("Spare"));
        await page.waitForFunction((want) => {
          const raws = [...document.querySelectorAll(".accts.keys .pii")].map((e) => e.dataset.raw);
          return want.slice(0, 3).every((value) => raws.includes(value));
        }, KEY_VALUES);
        const masked = await readKeys();
        const raws = await page.locator(".accts.keys .pii").evaluateAll((els) => els.map((e) => e.dataset.raw));
        for (const value of KEY_VALUES.slice(0, 3)) {
          assert.ok(raws.includes(value), `${value} has no masked span`);
          assert.ok(!masked.includes(value), `${value} remains visible after masking`);
        }
        assert.ok(await header.evaluate((e, want) => e.dataset.piiTitle?.includes(want), KEY_VALUES[3]), "provider key tooltip is preserved for unmasking");
        assert.ok((await page.locator('.accts.keys .acc[data-account-id="a"]').innerText()).includes("Team"));
        assert.ok((await page.locator('.accts.keys .acc[data-account-id="c"]').innerText()).includes("Spare"));
        // any answer's masked key is one to hide: a search vendor's, a
        // group's, magpie's own, listed wherever it is drawn
        await page.evaluate(() => { noteAccounts({ keys: [{ masked: "tvly-…a1b2" }] }); const c = document.createElement("code"); c.textContent = "tvly-…a1b2"; document.querySelector(".editor").append(c); });
        await page.waitForFunction(() => [...document.querySelectorAll(".editor .pii")].some((e) => e.dataset.raw === "tvly-…a1b2"));

        await page.locator('.accts.keys .acc[data-account-id="a"] button.copy').click();
        await page.locator('.accts.keys .acc[data-account-id="a"] button.copy.done').waitFor();
        assert.deepEqual(asked, [{ id: "relay", account: "a" }], "Copy still asks for the selected key id");
        assert.deepEqual(copied, [KEY_COPIES.a], "Copy sends the full key returned by the API, not its masked display value");

        await page.keyboard.press("Escape");
        await page.locator(".editor").waitFor({ state: "detached" });
        // a provider with one key: its key box's placeholder names the key
        // (the editor's late fields drawn before it is closed: one drawn
        // as it closes reads a draft gone, #7390)
        const drawn = () => page.evaluate(() => Promise.all(["./keyrates.js", "./moreurls.js"].map((m) => import(m).catch(() => {}))));
        const placeholders = () => page.evaluate(() => [...document.querySelectorAll("[placeholder]")].map((e) => e.placeholder).join("\n"));
        await page.locator(".row.provider", { hasText: "Solo" }).first().click();
        await page.locator(".editor input[type=password]").first().waitFor();
        await page.waitForFunction((want) => [...document.querySelectorAll(".editor [data-pii-placeholder]")].some((e) => e.dataset.piiPlaceholder.includes(want)), SOLO_KEY);
        for (const value of [...KEY_VALUES, SOLO_KEY]) assert.ok(!(await placeholders()).includes(value), `${value} in a placeholder`);
        await drawn();
        await page.keyboard.press("Escape");
        await page.locator(".editor").waitFor({ state: "detached" });
        await page.locator("#pvMask").click();
        await page.waitForFunction(() => document.querySelector("#pvMask")?.getAttribute("aria-pressed") === "false");
        const restored = await readKeys();
        assert.ok(restored.includes(KEY_VALUES[3]), `${KEY_VALUES[3]} was not restored when masking turned off`);
        assert.ok((await header.getAttribute("title")).includes(KEY_VALUES[3]), "provider key tooltip is restored");
        await page.locator(".row.provider", { hasText: "Relay" }).first().click();
        await page.locator(".accts.keys").waitFor();
        const restoredEditor = await readKeys();
        for (const value of KEY_VALUES) assert.ok(restoredEditor.includes(value), `${value} was not restored when masking turned off`);
        assert.equal(await page.locator(".accts.keys .pii").count(), 0);
        await page.keyboard.press("Escape");
        await page.locator(".editor").waitFor({ state: "detached" });
        await page.locator(".row.provider", { hasText: "Solo" }).first().click();
        await page.locator(".editor input[type=password]").first().waitFor();
        assert.ok((await placeholders()).includes(SOLO_KEY), "the key box's placeholder is back");

        assert.deepEqual(errors, []);
      });

      // what an earlier version stored for Routing (maskEmails) and for
      // Providers (maskProviders): hidden on either is hidden everywhere
      for (const [stored, on] of [[[null, "1"], true], [["0", "1"], true], [["1", "0"], true], [["1", null], true], [["0", "0"], false], [["0", null], false]]) {
        test(`${engine} ${lang} ${width}: stored ${JSON.stringify(stored)} before the update is ${on ? "hidden" : "shown"} on every page`, async (t) => {
          const { open, errors } = await launch(t, stored);
          const page = await open("http://magpie.test/?view=providers");
          await listed(page);
          await page.locator("#pvMask").waitFor();
          if (on) await page.waitForFunction(() => document.querySelector("#view-providers .pii"));
          assert.equal(await page.locator("#view-providers .pii").count() > 0, on);
          assert.equal((await provText(page)).includes(MAIL), !on);
          await says(page, on, "on Providers");
          await page.evaluate(() => show("routing"));
          await says(page, on, "on Routing");
          assert.equal(await page.evaluate(() => localStorage.getItem("magpie.maskEmails")), on ? "1" : "0");
          assert.equal(await page.evaluate(() => localStorage.getItem("magpie.maskProviders")), null);
          await page.evaluate((v) => hideAccounts.follow(v), !on);
          await says(page, on, "after Mask personal data changed: a default never turns the user's choice");
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
