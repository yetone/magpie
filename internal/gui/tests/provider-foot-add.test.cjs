// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › General › Advanced's "Add button under the provider list"
// (chen on Discord, 12-16, who added in place at the list's end): off, as
// it starts, Providers has only the head's Add provider; on, the list's
// foot has its own as well, which unrolls the Add sheet there, under the
// list, the view going down with it (pvfootadd.js), and Close gives it the
// focus back. The head's button stays either way. The switch posts
// settings/providers-foot-add, and boot.js keeps it across a reload. No
// backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const presets = ["anthropic", "openai", "deepseek"].map((id) => ({ id, name: id, icon: "openai", kind: "vendor", chat: `https://api.${id}.example.com/v1`, added: false }));
const providers = Array.from({ length: 14 }, (_, i) => ({
  id: "p" + i, name: "Provider " + i, icon: "openai", preset: "", host: "api.example.com", chat: "https://api.example.com/v1",
  models: [{ id: "m", name: "", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: { set: true, masked: "sk-…ab12" },
}));
const words = {
  en: { row: "Add button under the provider list", add: "Add provider" },
  zh: { row: "供应商列表底部的添加按钮", add: "添加供应商" },
  "zh-TW": { row: "供應商列表底部的新增按鈕", add: "新增供應商" },
  ja: { row: "プロバイダ一覧の下の追加ボタン", add: "プロバイダを追加" },
  de: { row: "Hinzufügen-Knopf unter der Anbieterliste", add: "Anbieter hinzufügen" },
};

// st: the saved settings, as api.go's settings/providers-foot-add keeps
// them; log: what was posted to it
function serve(lang, st, log) {
  const settings = () => ({ lang, theme: "light", quotaLeft: true, searchVendors: [], searchAPIs: [], ...st });
  const bootPrefs = () => ({ lang, theme: "light", web: true, ...(st.providersFootAdd ? { providersFootAdd: true } : {}) });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    const posted = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify(bootPrefs())};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        const { providersFootAdd: _, ...rest } = posted();
        Object.assign(st, rest);
      }
      return json(settings());
    }
    if (url.pathname === "/api/settings/providers-foot-add") {
      const b = posted();
      log.push(b);
      st.providersFootAdd = !!b.on;
      return json(settings());
    }
    if (url.pathname === "/api/providers") return json({ providers, presets, excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

const boot = 15000;
// shown: the box takes room on the page
const shown = (page, q) => page.evaluate((q) => [...document.querySelectorAll(q)].some((e) => e.getClientRects().length > 0), q);
const still = (page) => page.waitForFunction(() => !document.querySelector("#addSheet").getAnimations().length && !document.querySelector("#view-providers").getAnimations().length);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Settings › General › Advanced puts an Add button under the provider list, which adds there`, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, w] of Object.entries(words)) for (const width of [1280, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 800 } });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], log = [], st = {};
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, st, log));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator("#providers .row").first().waitFor({ timeout: boot });

          // off, as it starts: the head's button alone
          await page.locator("#addProvider").waitFor({ timeout: boot });
          assert.equal(await shown(page, "#addProviderFoot"), false, "no foot button while it is off");

          // Settings › General › Advanced: Off, and On posts it
          await page.evaluate(() => window.show("settings"));
          const pref = page.locator("#pvFootAddRow");
          await pref.locator(".segs").waitFor({ state: "attached", timeout: boot });
          await page.locator("#generalMore").evaluate((d) => { d.open = true; });
          await pref.locator(".segs").waitFor();
          assert.equal((await pref.locator(".name").textContent()).trim(), w.row);
          assert.equal(await pref.locator(".desc, .sub, .hint").count(), 0, "no description line");
          assert.match(await pref.locator(".opt").nth(0).getAttribute("class"), /\bon\b/, "Off");
          await pref.locator(".opt").nth(1).click();
          await page.waitForFunction(() => document.querySelectorAll("#pvFootAddRow .opt")[1]?.classList.contains("on"));
          assert.deepEqual(log, [{ on: true }]);

          // on: the foot has its button, and the head keeps its own
          await page.evaluate(() => window.show("providers"));
          await page.locator("#addProviderFoot").waitFor({ timeout: boot });
          assert.equal((await page.locator("#addProviderFoot").textContent()).trim(), w.add);
          assert.equal(await shown(page, "#addProvider"), true, "the head's button stays");
          // after the list, and held at the view's foot over a long one, as it was
          const foot = await page.evaluate(() => {
            const b = document.querySelector("#addProviderFoot"), q = b.getBoundingClientRect(), v = document.querySelector("#view-providers").getBoundingClientRect();
            return { after: !!(document.querySelector("#providers").compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING), top: q.top, bottom: q.bottom, viewBottom: v.bottom };
          });
          assert(foot.after && foot.bottom <= foot.viewBottom + 1 && foot.top > foot.viewBottom - 120, "at the list's foot, in sight: " + JSON.stringify(foot));

          // it unrolls the sheet there, under the list, and the view goes down to it
          await page.locator("#addProviderFoot").click();
          await page.locator("#addSheet .tile").first().waitFor();
          await still(page);
          const s = await page.evaluate(() => {
            const sheet = document.querySelector("#addSheet"), v = document.querySelector("#view-providers").getBoundingClientRect();
            const rows = document.querySelectorAll("#providers .row"), q = sheet.getBoundingClientRect();
            return { after: sheet.previousElementSibling?.id, top: q.top, last: rows[rows.length - 1].getBoundingClientRect().bottom, viewTop: v.top, viewBottom: v.bottom };
          });
          assert.equal(s.after, "pvEnd", "at the list's foot: " + JSON.stringify(s));
          assert(s.top >= s.last - 1, "under the last row: " + JSON.stringify(s));
          assert(s.top >= s.viewTop - 1 && s.top < s.viewBottom - 40, "in sight: " + JSON.stringify(s));
          assert.equal(await shown(page, "#addProvider"), true, "the head's button stays");

          // Close: the focus back on the foot's button
          await page.locator("#addSheet .row-head button").last().click();
          await page.waitForFunction(() => document.querySelector("#addSheet").hidden && !document.querySelector("#addSheet").getAnimations().length);
          await page.waitForFunction(() => document.activeElement?.id === "addProviderFoot");

          // the head's button still opens the sheet under the head
          await page.locator("#addProvider").click();
          await page.locator("#addSheet .tile").first().waitFor();
          assert(await page.evaluate(() => !!(document.querySelector("#addSheet").compareDocumentPosition(document.querySelector("#providers")) & Node.DOCUMENT_POSITION_FOLLOWING)), "over the list, under the head");
          await page.locator("#addSheet .row-head button").last().click();
          await page.waitForFunction(() => document.querySelector("#addSheet").hidden && !document.querySelector("#addSheet").getAnimations().length);
          if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `provider-foot-add-${engine}-${lang}-${width}.png`) });

          // a reload (boot.js) keeps it
          await page.reload();
          await page.locator("#providers .row").first().waitFor({ timeout: boot });
          await page.locator("#addProviderFoot").waitFor({ timeout: boot });

          // Off takes it away again, Advanced open while it is on
          await page.evaluate(() => window.show("settings"));
          await pref.locator(".segs").waitFor({ timeout: boot });
          assert.equal(await page.locator("#generalMore").evaluate((d) => d.open), true, "Advanced open while it is on");
          assert.match(await pref.locator(".opt").nth(1).getAttribute("class"), /\bon\b/, "On");
          await pref.locator(".opt").nth(0).click();
          await page.waitForFunction(() => document.querySelectorAll("#pvFootAddRow .opt")[0]?.classList.contains("on"));
          assert.deepEqual(log.at(-1), { on: false });
          await page.evaluate(() => window.show("providers"));
          await page.locator("#providers .row").first().waitFor({ timeout: boot });
          await page.locator("#addProvider").waitFor();
          assert.equal(await shown(page, "#addProviderFoot"), false, "gone once it is off");
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
