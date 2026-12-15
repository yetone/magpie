// Run with Node's test runner and Playwright on the module path; see README.md.
// ⌘F (Ctrl+F off the Mac) finds in the app, which a browser's find doesn't
// reach (yrmkejun on X: pages have many settings and ⌘F did nothing). On a
// page with a search of its own in sight (Providers) it is that search,
// focused with its words selected; on one without (Agents) it is Settings'
// search, which finds a setting on every page. Over a dialog it leaves the
// page alone. In magpie web it is the browser's own find, so the page
// takes nothing.
// The search finds what magpie's own words set on an agent by its choices
// too: "Always magpie" (始终 magpie), Codex's sign-in that v0.1.5715 named,
// which nothing found before. Open goes to Agents, lights Codex's sign-in
// square and opens its choices, Always magpie among them; nothing is
// posted until one is picked. Every language, Chromium and WebKit, at
// 1100px and 440px; no backend, the API is faked here. ARTIFACT_DIR gets
// screenshots; MAGPIE_ASSETS runs older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { provPrefsProviders, recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const models = [{ value: "gpt-5.5", label: "GPT-5.5", ref: "openai/gpt-5.5" }];
// as internal/agent/codex.go has them
const ways = [
  { value: "", label: "ChatGPT", note: "magpie's models join Codex's own, and Codex stays signed in to ChatGPT, its allowance used up too: magpie says so and never switches it. The Codex app may then send nothing till the account has room; Codex CLI goes on through magpie" },
  { value: "switch", label: "ChatGPT, magpie at the limit", note: "as ChatGPT, but while the Codex app blocks its account (out of allowance, no credits left) magpie is Codex's provider, so the app still sends; back on ChatGPT once the account has room" },
  { value: "api", label: "magpie API", note: "magpie is Codex's provider, with magpie's models only; the Codex app keeps its ChatGPT account (its chats, projects and Chrome control) while the account has room" },
  { value: "gateway", label: "Always magpie", note: "magpie is Codex's provider for good, with magpie's models only: nothing switches at the limit or the reset. The Codex app signs in through magpie's gateway too, and ChatGPT accounts added in magpie serve it through magpie's models and routing groups. The app has none of its ChatGPT chats, projects or Chrome control" },
];

function server(lang, posts, web, wired = true) {
  const state = {
    agents: [{
      id: "codex", name: "Codex", path: "/test/config.toml", icon: "codex-color", wired,
      fields: [
        { key: "model", label: "model", value: "gpt-5.5", options: models },
        { key: "login", label: "sign-in", value: "", options: ways },
      ],
    }],
    profiles: [], settings: { lang, theme: "light", textSize: 100 },
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (req.method() !== "GET" && !["/api/update/using", "/api/page-away", "/api/egress/check", "/api/window/fit"].includes(url.pathname)) posts.push(url.pathname);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web},textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json({ theme: "light", lang, textSize: 100, version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", proxyNow: "none", proxySource: "none", lanURLs: [], redactWords: [], fx: { rate: 7.2, at: new Date().toISOString(), stale: false } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(provPrefsProviders(["codex"], { codex: "ChatGPT" }));
    if (url.pathname === "/api/groups") return json({ models: [], pools: [], groups: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const found = (page) => page.evaluate(() => [...document.querySelectorAll("#setElse .find-page")].filter((s) => s.getClientRects().length)
  .map((s) => [s.dataset.part, [...s.querySelectorAll(".find-row")].map((r) => [r.querySelector(".name").textContent, r.querySelector(".sub")?.textContent || ""])]));
const viewIs = (page, v) => page.waitForFunction((v) => !document.querySelector("#view-" + v).hidden, v);
const focused = (page) => page.evaluate(() => document.activeElement?.id || "");
const overflow = (page) => page.evaluate(() => {
  const de = document.documentElement, out = [];
  if (de.scrollWidth > de.clientWidth) out.push("page " + de.scrollWidth + ">" + de.clientWidth);
  for (const v of document.querySelectorAll(".view:not([hidden])")) if (v.scrollWidth > v.clientWidth + 0.5) out.push(v.id + " " + v.scrollWidth + ">" + v.clientWidth);
  return out;
});

const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const WIDTHS = (process.env.WIDTHS || "1100,440").split(",").map(Number);
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": ⌘F finds in the app, and Settings' search finds Codex's Always magpie", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const shots = [];
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        for (const [name, buf] of shots) await fs.writeFile(path.join(process.env.ARTIFACT_DIR, `${engine}-find-here-${name}.png`), buf);
      }
      await browser.close();
    });
    const open = async (lang, posts, { width, web = false, wired = true, at = "agents" }) => {
      const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.errors = [];
      // a goto in WebKit can cut off a fetch (#1350)
      recordNavigationErrors(page, engine, page.errors, (e) => {
        if (/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) return;
        page.errors.push(e.message);
      });
      await page.route("**/*", server(lang, posts, web, wired));
      await page.goto("http://magpie.test/?view=" + at);
      await viewIs(page, at);
      await page.locator('.row.agent[data-id="codex"]').waitFor({ timeout: 30000 });
      return page;
    };

    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(`${lang} ${width}`, async () => {
        const posts = [];
        const page = await open(lang, posts, { width });
        const tr = (s) => page.evaluate((s) => t(s), s);
        const mac = await page.evaluate(() => /^Mac/.test(navigator.platform));
        const findKey = mac ? "Meta+f" : "Control+f";

        // Agents has no search of its own: ⌘F is Settings' search, focused
        await page.keyboard.press(findKey);
        await viewIs(page, "settings");
        assert.equal(await focused(page), "setQ");

        // "Always magpie" in the page's language, and in English in every
        // language: Codex's sign-in, under Agents
        const agents = await tr("Agents"), signIn = [[await tr("sign-in"), "Codex"]];
        for (const q of [await tr("Always magpie"), "always magpie"]) {
          await page.locator("#setQ").fill(q);
          await page.waitForFunction(() => document.querySelector("#setElse .find-row"));
          assert.deepEqual((await found(page)).find(([p]) => p === agents), [agents, signIn], q);
        }
        assert.deepEqual(await overflow(page), []);
        shots.push([`${lang}-${width}-found`, await page.screenshot()]);
        // Codex's name alone finds the row, not each of its settings
        await page.locator("#setQ").fill("codex");
        await page.waitForFunction(() => document.querySelector("#setElse .find-row"));
        assert.deepEqual((await found(page)).find(([p]) => p === agents), [agents, [["Codex", ""]]]);

        // Open: Agents, the sign-in square lit and its choices open
        await page.locator("#setQ").fill(await tr("Always magpie"));
        await page.waitForFunction(() => document.querySelector('#setElse .find-row[data-key="a:codex:login"]'));
        await page.locator('#setElse .find-row[data-key="a:codex:login"] button').click();
        await viewIs(page, "agents");
        const sq = page.locator('.row.agent[data-id="codex"] .field[data-key="login"]');
        await page.waitForFunction(() => document.querySelector('.row.agent[data-id="codex"] .field[data-key="login"]')?.classList.contains("find-lit"));
        await page.locator("#pop").waitFor({ state: "visible" });
        assert(await sq.evaluate((b) => b.classList.contains("open")), "the square's choices are open");
        assert((await page.locator("#pop").textContent()).includes(await tr("Always magpie")), "Always magpie is one of them");
        shots.push([`${lang}-${width}-open`, await page.screenshot()]);
        await page.keyboard.press("Escape");
        await page.locator("#pop").waitFor({ state: "hidden" });

        // Providers has its own search: ⌘F focuses it, its words selected,
        // from a text box too; the page stays
        await page.evaluate(() => show("providers"));
        await viewIs(page, "providers");
        await page.locator("#pvQ").waitFor({ state: "visible" });
        await page.locator("#pvQ").fill("chat");
        await page.locator("#pvQ").blur();
        await page.keyboard.press(findKey);
        assert.equal(await focused(page), "pvQ");
        assert.equal(await page.evaluate(() => [document.activeElement.selectionStart, document.activeElement.selectionEnd].join()), "0,4");
        assert.equal(await page.locator("#view-providers").isVisible(), true);

        // over a dialog the page is left alone
        await page.evaluate(() => { document.querySelector("#pvQ").blur(); $("#modal").hidden = false; });
        await page.keyboard.press(findKey);
        assert.equal(await page.locator("#view-providers").isVisible(), true);
        assert.notEqual(await focused(page), "setQ");
        await page.evaluate(() => { $("#modal").hidden = true; });

        assert.deepEqual(posts, []);
        assert.deepEqual(page.errors, []);
        await page.context().close();
      });
    }

    // a Codex not connected shows no sign-in square (only its switch), so
    // the search doesn't offer one Open can't reach
    await t.test("not connected: no sign-in place", async () => {
      const posts = [];
      const page = await open("en", posts, { width: 1100, wired: false });
      await page.evaluate(() => findAnywhere());
      await page.locator("#setQ").fill("codex");
      await page.waitForFunction(() => document.querySelector("#setElse .find-row"));
      await page.locator("#setQ").fill("always magpie");
      await page.waitForFunction(() => !document.querySelector('#setElse .find-row[data-key^="a:codex"]'));
      assert.deepEqual(posts, []);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("magpie web: the browser's own find", async () => {
      const posts = [];
      const page = await open("en", posts, { width: 1100, web: true });
      const mac = await page.evaluate(() => /^Mac/.test(navigator.platform));
      await page.evaluate(() => addEventListener("keydown", (e) => { window.fTaken = e.defaultPrevented; }, { once: true }));
      await page.keyboard.press(mac ? "Meta+f" : "Control+f");
      await page.waitForFunction(() => window.fTaken !== undefined);
      assert.equal(await page.evaluate(() => window.fTaken), false, "the page doesn't take ⌘F");
      assert.equal(await page.locator("#view-agents").isVisible(), true);
      assert.deepEqual(posts, []);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });
  });
}
