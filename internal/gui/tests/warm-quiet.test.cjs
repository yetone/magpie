// Run with Node's test runner and Playwright on the module path; see README.md.
// fysly on X: a warm-up on reset has hours in which it starts nothing, so a
// window that runs out at three in the morning isn't started again until
// six. The row stands under Warm up on reset, only while that is on, each
// agent's its own; On starts at 01:00 to 06:00, a field changed posts the
// hours alone, hours that would end as they begin go back to what they
// were, Off posts none. The app's own controls, nothing runs off the side
// at 440px, a click never moves the page. en, zh, ja, de; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, provPrefsProviders, openProvPrefs, inEditor, recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function serve(lang, posts) {
  let settings = { theme: "light", lang, currency: "usd", codexWarmup: "", claudeWarmup: "week", codexWarmAt: "", claudeWarmAt: "", codexUsers: ["a@example.com"] };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        posts.push(body);
        settings = { ...settings, ...body };
      }
      return json(settings);
    }
    if (url.pathname === "/api/providers") return json(provPrefsProviders(["codex", "claude"], { codex: "Codex", claude: "Claude" }));
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const W = {
  en: { name: "Quiet hours", sub: "A window that resets then starts when they end", from: "from", to: "to" },
  zh: { name: "不预热的时段", sub: "这段时间里重置的窗口，等时段结束再预热", from: "从", to: "到" },
  ja: { name: "ウォームアップしない時間帯", sub: "この時間帯にリセットされた枠は、時間帯が終わってから開始します", from: "から", to: "まで" },
  de: { name: "Ruhezeit", sub: "Ein Zeitfenster, das in dieser Zeit zurückgesetzt wird, startet an ihrem Ende", from: "von", to: "bis" },
};

// WebKit draws a time field in the locale's clock, not the machine's
const LOCALE = { en: "en-US", zh: "zh-CN", ja: "ja-JP", de: "de-DE" };

// what of the row runs off its side, or is squeezed or cut off
const sideways = (page, id) => page.evaluate((id) => {
  const out = [], de = document.documentElement, v = document.querySelector(".editor .ebody") || document.querySelector(".editor");
  if (de.scrollWidth > de.clientWidth) out.push("page");
  if (v.scrollWidth > v.clientWidth) out.push("view");
  const row = document.getElementById(id), rr = row.getBoundingClientRect();
  for (const e of row.querySelectorAll(".name, .sub, .segs, input, button")) {
    if (getComputedStyle(e).getPropertyValue("--hint").trim() === "1") continue; // shown in a card under the pointer, not here
    const b = e.getBoundingClientRect();
    if (b.right > rr.right + 0.5 || b.left < rr.left - 0.5) out.push(e.className || e.tagName);
    if (e.scrollWidth > e.clientWidth + 1 && e.tagName !== "INPUT") out.push(`${e.className} cut off`);
  }
  const [a, b] = row.querySelectorAll("input");
  if (a && Math.abs(a.getBoundingClientRect().top - b.getBoundingClientRect().top) > 1) out.push("from and to on two lines");
  if (row.querySelector(".name").getBoundingClientRect().width < 40) out.push("name squeezed");
  return out;
}, id);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "ja", "de"]) {
    const w = W[lang];
    for (const width of [900, 440]) {
      test(`${engine} ${lang} ${width}px: hours without a warm-up on reset`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, locale: LOCALE[lang], timezoneId: "Asia/Tokyo" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        recordNavigationErrors(page, engine, errors); // a goto in WebKit can cut off a fetch (#1350)
        await page.route("**/*", serve(lang, posts));
        await watchSettingsReads(page);
        await openProvPrefs(page, "codex");
        await settingsDrawn(page);
        const row = page.locator("#warmQuietRow"), fields = row.locator("input.at"), segs = row.locator(".segs button");
        const times = () => fields.evaluateAll((is) => is.map((i) => i.value));
        const posted = async (n, want) => {
          for (let i = 0; i < 50 && posts.length < n; i++) await page.waitForTimeout(40);
          assert.equal(posts.length, n, "posts");
          for (const [k, v] of Object.entries(want)) assert.equal(posts.at(-1)[k], v, k);
          assert.equal(posts.at(-1).claudeWarmQuiet || "", "", "Claude's hours stay unset"); // a save carries every setting
        };
        // nothing is started on a reset yet: no hours to ask about
        assert.equal(await row.isVisible(), false, "the row while the warm-up is off");
        await inEditor(page, page.locator("#warmSegs .segs"));
        await page.locator("#warmSegs .segs button").last().click();
        await posted(1, { codexWarmup: "all" });
        await row.waitFor();
        assert.equal((await row.locator(".name").textContent()).trim(), w.name);
        assert.equal((await row.locator(".sub").textContent()).trim(), w.sub);
        assert.equal(await fields.count(), 0, "off: no times");
        assert.deepEqual(await sideways(page, "warmQuietRow"), []);

        await inEditor(page, row);
        // the pressed choice stays under the pointer: the editor scrolls to
        // hold a row that grows or shrinks as it is drawn again (modalHold)
        const press = async (loc) => {
          const b = await loc.boundingBox(), vh = page.viewportSize().height;
          assert(b && b.y >= 0 && b.y + b.height <= vh, `in sight: ${JSON.stringify(b)}`);
          await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
          await page.waitForTimeout(200);
          const now = (await loc.boundingBox()).y;
          assert(Math.abs(now - b.y) <= 1, `the pressed choice moved from ${b.y} to ${now}`);
        };
        await press(segs.last());
        await posted(2, { codexWarmQuiet: "01:00-06:00", clockZone: "Asia/Tokyo" });
        await fields.first().waitFor();
        assert.deepEqual(await times(), ["01:00", "06:00"]);
        assert.deepEqual(await fields.evaluateAll((is) => is.map((i) => i.getAttribute("aria-label"))), [w.from, w.to]);
        assert.deepEqual(await sideways(page, "warmQuietRow"), []);
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `warm-quiet-${engine}-${lang}-${width}.png`) });

        const set = (i, v) => fields.nth(i).evaluate((e, v) => { e.value = v; e.dispatchEvent(new Event("change", { bubbles: true })); }, v);
        await set(0, "23:30");
        await posted(3, { codexWarmQuiet: "23:30-06:00" });
        await page.waitForFunction(() => document.querySelector("#warmQuietRow input.at").value === "23:30");
        await set(1, "07:15");
        await posted(4, { codexWarmQuiet: "23:30-07:15" });
        await page.waitForFunction(() => document.querySelectorAll("#warmQuietRow input.at")[1].value === "07:15");
        // ending as they begin, or emptied: back to what they were, no post
        for (const v of ["23:30", ""]) {
          await set(1, v);
          assert.deepEqual(await times(), ["23:30", "07:15"]);
        }
        await page.waitForTimeout(150);
        assert.equal(posts.length, 4, "a time put back is not sent");

        await inEditor(page, row);
        await press(segs.first());
        await posted(5, { codexWarmQuiet: "" });
        await page.waitForFunction(() => !document.querySelector("#warmQuietRow input.at"));

        // Claude's own row, its warm-up on from the start
        await openProvPrefs(page, "claude");
        await settingsDrawn(page);
        assert.equal(await page.locator("#claudeWarmQuietRow").isVisible(), true, "Claude's row");
        assert.equal(await page.locator("#claudeWarmQuietRow input.at").count(), 0, "off for Claude");
        assert.deepEqual(errors, []);
      });
    }
  }
}
