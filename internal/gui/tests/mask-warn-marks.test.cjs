// Run with Node's test runner and Playwright on the module path; see README.md.
// Insights › Masking, a request opened: a value of a kind set to warn went
// to the vendor as written, and is marked where it stands in the request
// as a masked one is (Mahiro on Discord: under warn the page couldn't show
// where in the text a value was found). It is marked in both columns, as
// the same text, a message holding only it isn't folded as unchanged,
// picking it lights its places, and its card says where it was. A value
// magpie no longer knows (after a restart) marks nothing, and the masked
// value beside it is marked as before. Every language, Chromium and
// WebKit, 1100 and 640px; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const KEY = "{{API_KEY_aaaa1111}}", MAILP = "{{EMAIL_cccc3333}}";
const SECRET = "sk-proj-abcdEFGH1234ijkl", MAIL = "told.only@vexmarrow.io";
const K = "1792987654321000003";
const ago = (ms) => new Date(Date.now() - ms).toISOString();
const SENT = JSON.stringify({ model: "claude-opus-4-1", messages: [
  { role: "user", content: [{ type: "text", text: `export OPENAI_API_KEY=${KEY}` }] },
  { role: "assistant", content: [{ type: "text", text: "done" }] },
  { role: "user", content: [{ type: "text", text: `write to ${MAIL} about it` }] },
] });
const record = { key: K, t: ago(120e3), route: "messages", what: "chat", agent: "claude", provider: "anthropic", model: "claude-opus-4-1", n: 1, took: 1800,
  values: [{ p: KEY, k: "API_KEY", b: "rule", h: "sk-p", l: 24, n: 1, known: true }, { p: MAILP, k: "EMAIL", b: "rule", h: "t", l: MAIL.length, n: 1, a: "warn", known: true }],
  snips: { [KEY]: `export OPENAI_API_KEY=${KEY}` } };

function serve(lang, known) {
  const settings = { theme: "light", lang, tray: "panel", currency: "usd", redact: true, redactPersonal: true, redactActions: { EMAIL: "warn" } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", fields: [] }], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, mine: true, url: "http://127.0.0.1:3999", models: 0, groups: [], calls: [] } });
    if (url.pathname === "/api/masking/summary") return json({ days: [], requests: 1, n: 1, distinct: 2, blocked: 0, hours: [], kinds: [{ name: "API_KEY", n: 1, distinct: 1 }], by: { rule: 2 }, agents: [], providers: [], values: [], since: ago(7 * 86400e3) });
    if (url.pathname === "/api/masking/records") return json({ records: [record], more: false });
    if (url.pathname === "/api/masking/record") return json(record);
    if (url.pathname === "/api/masking/sent") return json({ body: SENT });
    if (url.pathname === "/api/masking/values") {
      const ps = JSON.parse(req.postData()).ps;
      return json({ values: Object.fromEntries(ps.filter((p) => known[p]).map((p) => [p, known[p]])) });
    }
    if (url.pathname === "/api/masking/value") {
      const v = known[url.searchParams.get("p")];
      return v ? json({ value: v }) : route.fulfill({ status: 404, body: "404 page not found" });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const wide = (page) => page.evaluate(() => {
  const over = [...document.querySelectorAll("#view-masking *")].filter((n) => n.getClientRects().length && n.getBoundingClientRect().right > innerWidth + 1 && !n.closest(".msk-text, .msk-same")).map((n) => n.className?.baseVal ?? n.className);
  return { page: document.documentElement.scrollWidth > document.documentElement.clientWidth, over };
});

async function open(browser, lang, width, known) {
  const page = await (await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, known));
  await page.goto("http://magpie.test/?view=masking");
  await page.locator("#maskList .msk-row").first().waitFor();
  await page.locator("#maskList .msk-row").first().click();
  const one = page.locator("#maskOne");
  await one.locator(".msk-msg .msk-text mark").first().waitFor();
  return { page, one, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 640]) {
      test(`${engine} ${lang} ${width}px: a value sent as written is marked where it stands`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const { page, one, errors } = await open(browser, lang, width, { [KEY]: SECRET, [MAILP]: MAIL });
        const warned = one.locator(`.msk-msg mark[data-p="${MAILP}"]`);
        await warned.first().waitFor();
        assert.equal(await one.locator(".msk-msg").count(), 2, "the message holding only the warned value isn't folded");
        assert.equal(await warned.count(), 2, "marked in both columns");
        // as written in both; Privacy hides an address on screen as it
        // does a masked one's (masking-records), the address kept in .pii
        assert.deepEqual(await warned.evaluateAll((ms) => ms.map((m) => m.querySelector(".pii")?.dataset.raw ?? m.textContent)), [MAIL, MAIL], "as written in both");
        assert.equal(await one.locator(`.msk-msg mark[data-p="${MAILP}"] .pii`).count(), 2, "the address hidden in both");
        assert.equal(await one.locator(".msk-msg mark.warned").count(), 2);
        // the vendor's column: the warned value as written, the key as its placeholder
        const vendor = one.locator(".msk-msg .msk-text").nth(1);
        assert.equal(await vendor.locator(`mark[data-p="${KEY}"]`).innerText(), KEY);
        assert.equal(await one.locator(`.msk-msg mark[data-p="${KEY}"]`).count(), 2, "the masked key is marked as before");
        // its card says where it was, and picking it lights its places
        const card = one.locator(`.msk-val[data-p="${MAILP}"]`);
        assert.match(await card.locator(".msk-vmeta").innerText(), /messages\[2\]/);
        await card.click();
        await page.waitForFunction((p) => [...document.querySelectorAll(`#maskOne mark[data-p="${p}"]`)].every((m) => m.classList.contains("lit")), MAILP);
        assert.equal(await one.locator(`mark.lit[data-p="${KEY}"]`).count(), 0);
        assert.deepEqual(await wide(page), { page: false, over: [] });
        assert.deepEqual(errors, []);
      });
    }
  }
  test(`${engine}: a warned value magpie no longer knows marks nothing`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const { one, errors } = await open(browser, "en", 1100, { [KEY]: SECRET });
    await one.locator(`.msk-msg mark[data-p="${KEY}"]`).first().waitFor();
    assert.equal(await one.locator(`mark[data-p="${MAILP}"]`).count(), 0);
    assert.equal(await one.locator(".msk-msg").count(), 1, "the unknown value's message stays folded");
    assert.deepEqual(errors, []);
  });
}
