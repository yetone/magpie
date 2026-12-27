// Run with Node's test runner and Playwright on the module path; see README.md.
// The catalog of what can be added is under the Providers page's own list
// too, reached by scrolling on past the last provider, not only behind Add
// provider (yetone: 在供应商页面直接往下滑动就能够看到的，而不是必须要点击一下
// 右上角的添加供应商). The same sections and tiles as the add sheet, Partners
// first, under a small "Add a provider" with Custom provider and Import…,
// and no second search: the page's own narrows it with the list. A partner is
// counted as shown when its tile is scrolled to, once a visit to the page,
// and not before. Its tiles open what the sheet's do, and closing one leaves
// the page where it was, the focus on the tile. With the sheet open, while
// selecting, and with no provider added, it isn't there. Every language,
// at 1280px, 900px and 420px; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const partner = (id, name, extra = {}) => ({ id, name, icon: "generic", kind: "partner", sponsored: true, chat: `https://api.${id}.example.com/v1`, notes: { en: "Fast relay", zh: "快速中转" }, ...extra });
const partners = [partner("acme", "Acme AI", { new: true }), partner("beta", "Beta Relay"), partner("cobalt", "Cobalt")];
const presets = [
  { id: "openai", name: "OpenAI", icon: "openai", kind: "vendor", chat: "https://api.openai.example.com/v1" },
  { id: "deepseek", name: "DeepSeek", icon: "deepseek", kind: "vendor", chat: "https://api.deepseek.example.com/v1" },
  { id: "openrouter", name: "OpenRouter", icon: "openrouter", kind: "relay", chat: "https://openrouter.example.com/v1" },
];
const many = Array.from({ length: 24 }, (_, i) => ({ id: "p" + i, name: "Provider " + i, icon: "generic", chat: `https://p${i}.example.com/v1`, models: [], agents: [], key: { set: true, masked: "sk-…ab12" } }));

function server(lang, list, counted) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/api/partner") { counted?.push(route.request().postDataJSON()); return route.fulfill({ status: 204, body: "" }); }
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    const shown = new Set((counted || []).filter((c) => c.what === "shown").flatMap((c) => c.ids));
    if (url.pathname === "/api/providers") return json({ providers: list, presets: [...partners.map((p) => (shown.has(p.id) ? { ...p, new: false } : p)), ...presets], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: ["Add a provider", "Partners", "Subscriptions"],
  zh: ["添加供应商", "合作伙伴", "订阅"],
  "zh-TW": ["新增供應商", "合作夥伴", "訂閱"],
  ja: ["プロバイダを追加", "パートナー", "サブスクリプション"],
  de: ["Anbieter hinzufügen", "Partner", "Abos"],
  ko: ["Provider 추가", "파트너", "구독"],
};

const settled = (page) => page.evaluate(async () => {
  await Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {})));
  await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
});
// the reader's own wheel until el is where they would stop, a third down the
// page: the page puts back a scroll no one made (scrollOnPurpose)
async function wheelTo(page, el) {
  const view = await page.locator("#view-providers").boundingBox();
  await page.mouse.move(view.x + view.width / 2, view.y + view.height / 2);
  for (let i = 0; i < 20; i++) {
    const [by, at] = await el.evaluate((e) => {
      const v = document.querySelector("#view-providers"), want = e.getBoundingClientRect().top - v.getBoundingClientRect().top - v.clientHeight / 3;
      return [Math.max(-v.scrollTop, Math.min(want, v.scrollHeight - v.clientHeight - v.scrollTop)), v.scrollTop];
    });
    if (Math.abs(by) < 2) break;
    await page.mouse.wheel(0, by);
    await page.waitForFunction((at) => document.querySelector("#view-providers").scrollTop !== at, at);
    await settled(page);
  }
}
const partnersOf = (counted) => counted.filter((c) => c.what === "shown").map((c) => [...c.ids].sort());

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": what can be added is under the Providers list", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, width, list = many, height = 760) => {
      const page = await (await browser.newContext({ viewport: { width, height } })).newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], counted = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, list, counted));
      await page.goto("http://magpie.test/?view=providers");
      // a row of the list's own: the placeholders before it have no id
      await page.locator("#providers .row.provider[data-id]").first().waitFor();
      await settled(page);
      return { page, errors, counted, below: page.locator("#pvBelow"), done: async () => { assert.deepEqual(errors, []); await page.context().close(); } };
    };

    for (const lang of Object.keys(L)) for (const width of [1280, 900, 420]) await t.test(lang + " " + width, async () => {
      const { page, counted, below, done } = await open(lang, width);
      assert.equal(await below.isVisible(), true, "the catalog is under the list");
      const [head, first, second] = L[lang];
      const got = await below.evaluate((b) => {
        const r = (e) => e.getBoundingClientRect(), list = r(document.querySelector("#providers")), me = r(b), view = document.querySelector("#view-providers");
        const label = b.querySelector(".row-head .label"), tools = b.querySelector(".add-tools");
        return {
          label: label.textContent, kinds: [...b.querySelectorAll(".kind b")].map((x) => x.textContent), names: [...b.querySelectorAll(".kind-row + .grid .n")].map((x) => x.textContent),
          gap: me.top - list.bottom, left: r(label).left - list.left, over: view.scrollWidth - view.clientWidth,
          searches: b.querySelectorAll("input").length,
          tools: [...tools.children].map((x) => x.dataset.pick || x.className), toolsIn: r(tools).right <= me.right + 1 && r(tools).left >= me.left - 1,
          cut: [...b.querySelectorAll(".row-head .label, .add-tools button, .kind b, .sponsor-me")].filter((x) => x.scrollWidth > x.clientWidth + 1 && getComputedStyle(x).overflow !== "visible").map((x) => x.textContent),
        };
      });
      assert.deepEqual([got.label, ...got.kinds.slice(0, 2)], [head, first, second]);
      assert.deepEqual(got.names, ["Acme AI", "Beta Relay", "Cobalt"]);
      assert(got.gap >= 16, `${got.gap}px under the list`);
      assert(got.over <= 0, "the page doesn't scroll sideways: " + got.over);
      assert.deepEqual([got.searches, got.toolsIn, got.cut], [0, true, []]);
      assert.equal(got.tools[0], "custom");
      assert.equal(got.tools.length, 2);

      // nothing is counted while the partners are below the fold; scrolled
      // to, each once, and its news is over
      assert.deepEqual(partnersOf(counted), []);
      assert.equal(await page.locator("#addProvider").evaluate((b) => b.classList.contains("has-new")), true);
      await wheelTo(page, below.locator(".kind-row"));
      await page.waitForFunction(() => !document.querySelector("#addProvider").classList.contains("has-new"));
      await settled(page);
      assert.deepEqual(partnersOf(counted).flat().sort(), ["acme", "beta", "cobalt"]);
      // the new one's tile says which it is
      assert.deepEqual(await below.locator(".tile:has(.new-dot)").evaluateAll((ts) => ts.map((x) => x.dataset.pick)), ["Acme AI"]);
      // scrolled away and back, or drawn again, counts nothing more
      await wheelTo(page, page.locator("#providers"));
      await page.evaluate(() => renderProviders());
      await wheelTo(page, below.locator(".kind-row"));
      await settled(page);
      assert.equal(partnersOf(counted).flat().length, 3);
      await done();
    });

    await t.test("another visit counts again", async () => {
      const { page, counted, below, done } = await open("en", 1280);
      const reach = async (n) => {
        await wheelTo(page, below.locator(".kind-row"));
        for (let i = 0; i < 100 && partnersOf(counted).flat().length < n; i++) await page.waitForTimeout(50);
        assert.equal(partnersOf(counted).flat().length, n);
      };
      await reach(3);
      await page.locator('#nav button[data-view="agents"]').click();
      await page.locator("#view-providers").waitFor({ state: "hidden" });
      await page.locator('#nav button[data-view="providers"]').click();
      await page.locator("#providers .row.provider[data-id]").first().waitFor();
      await reach(6);
      await done();
    });

    await t.test("a tile opens its editor and the page stays", async () => {
      const { page, counted, below, done } = await open("en", 1280);
      const tile = below.locator('.tile[data-pick="Beta Relay"]');
      await wheelTo(page, tile);
      const at = () => page.locator("#view-providers").evaluate((v) => v.scrollTop);
      const before = await at();
      await tile.click();
      await page.locator("#modal .editor").waitFor();
      assert.deepEqual(counted.filter((c) => c.what === "opened"), [{ what: "opened", ids: ["beta"] }]);
      assert.equal(await page.locator("#addSheet").isVisible(), false);
      assert(Math.abs(await at() - before) <= 1, "the page moved");
      await page.keyboard.press("Escape");
      await page.locator("#modal .editor").waitFor({ state: "detached" });
      await settled(page);
      assert(Math.abs(await at() - before) <= 1, "the page moved back");
      assert.equal(await page.evaluate(() => document.activeElement.closest("#pvBelow [data-pick]")?.dataset.pick), "Beta Relay");
      await below.locator('[data-pick="custom"]').click();
      await page.locator("#modal .editor").waitFor();
      await done();
    });

    await t.test("the page's search narrows it, and it goes with nothing found", async () => {
      const { page, below, done } = await open("en", 1280);
      const names = () => below.locator(".tile .n").allTextContents();
      await page.locator("#pvQ").fill("deepseek");
      await page.waitForFunction(() => document.querySelectorAll("#pvBelow .tile").length === 1);
      assert.deepEqual(await names(), ["DeepSeek"]);
      await page.locator("#pvQ").fill("no such provider");
      await below.waitFor({ state: "hidden" });
      await page.locator("#pvQ").fill("");
      await below.waitFor();
      assert((await names()).length > 5);
      await done();
    });

    await t.test("not there with the sheet open, while selecting, or with no provider", async () => {
      const { page, below, done } = await open("en", 1280);
      await openAdd(page);
      await page.locator("#addSheet .tile").first().waitFor();
      assert.equal(await below.isVisible(), false);
      await page.keyboard.press("Escape");
      await page.locator("#addSheet").waitFor({ state: "hidden" });
      await below.waitFor();
      await page.locator("#view-providers").evaluate((v) => v.classList.add("pv-picking"));
      assert.equal(await below.isVisible(), false);
      await done();

      const none = await (await browser.newContext({ viewport: { width: 1280, height: 760 } })).newPage();
      await none.route("**/*", server("en", []));
      await none.goto("http://magpie.test/?view=providers");
      await none.locator("#addSheet .tile").first().waitFor();
      assert.equal(await none.locator("#pvBelow").isVisible(), false);
      await none.context().close();
    });
  });
}
