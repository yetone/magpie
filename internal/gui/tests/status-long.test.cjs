// Run with Node's test runner and Playwright on the module path; see README.md.
// The status pill says a long outcome whole (littleHong on Discord): Test
// models in OfficeAce's editor failed on every model, and the red pill was
// one line ending in "…", so the part saying what to do was lost. A line
// longer than its place floats over the window wrapped, up to ten lines,
// the rest scrolled to; it stays while the pointer is on it and as long as
// it takes to read; its text can be selected; a short one stays in the
// footer as it was. In every language, light and dark, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
// the reporter's error, as the OfficeAce plugin words it
const said = "OfficeAce 账号已登录，但还没有接入华为云 MaaS（凭据里没有 modelAppKey）。请在 OfficeAce 客户端完成「接入华为云 MaaS 模型」后重试；额度与签到不受影响，已经可以正常使用。";
// #8115's response excerpt, extended with accounts so its end needs scrolling
const capped = 'luo: usage cap reached: every account that serves "group/6.2-astra" is held at the usage cap set on it in magpie, or held as its usage can\'t be told right now — ' +
  Array.from({ length: 12 }, (_, i) => `Codex (<account-${i + 1}>) is held, as its usage couldn't be read and its provider is set to check usage near the cap`).join("; ");
const models = ["glm-5.3", "glm-5.3-flash", "deepseek-v4", "deepseek-v4-flash", "kimi-k3", "qwen4-coder", "qwen4-max", "minimax-m3", "glm-5.2", "deepseek-r3"];
const provider = {
  id: "officeace", name: "OfficeAce", icon: "generic", chat: "https://officeace.example/v2", responses: "", anthropic: "", catalog: "",
  agents: [], fallback: [], headers: {}, keyList: [], proxy: "", key: { set: true, masked: "sk-…one" },
  models: models.map((id) => ({ id, name: "", on: true })),
};

function serve(lang, theme, error = said) {
  const list = { providers: [error === capped ? { ...provider, id: "luo", name: "luo", chat: "", responses: "https://luo.example/v1", models: [{ id: "group/6.2-astra", name: "", on: true }] } : provider], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(list);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/provider/test") {
      const body = route.request().postDataJSON();
      return json({ results: (body.test || []).map((model) => ({ ok: false, model, status: error === capped ? 429 : 400, error })) });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// how the pill is drawn: whether it is cut, and where it is
const look = (page) => page.locator("#status").evaluate((e) => {
  const cs = getComputedStyle(e), r = e.getBoundingClientRect();
  return {
    text: e.textContent, lift: e.classList.contains("lift"),
    cutAcross: e.scrollWidth > e.clientWidth + 1, cutDown: e.scrollHeight > e.clientHeight + 1,
    height: r.height, left: r.left, right: r.right, top: r.top, bottom: r.bottom, vw: innerWidth, vh: innerHeight,
    overflowY: cs.overflowY, select: cs.userSelect || cs.webkitUserSelect, borderLeft: parseFloat(cs.borderLeftWidth) || 0,
    lineHeight: parseFloat(cs.lineHeight),
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const launch = () => engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" });
  const open = async (t, lang, theme, width, name, clock = false, error = said) => {
    const browser = await launch();
    const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${theme}-${width}-${name}-status-long.png`) });
      }
      await browser.close();
    });
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    if (clock) await page.clock.install();
    await page.route("**/*", serve(lang, theme, error));
    await page.goto("http://magpie.test/?view=providers");
    return { page, errors };
  };

  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a model failure scrolls over an editor whose other background stays inert`, async (t) => {
      const { page, errors } = await open(t, lang, "dark", 390, "model-scroll", false, capped);
      await page.locator(".row.provider[data-id]").first().click();
      await page.locator(".editor .mchips .mchip").first().waitFor();
      const name = await page.evaluate(() => t("Test models"));
      await page.locator(".editor .mfoot").getByRole("button", { name, exact: true }).click();
      await page.waitForFunction((s) => document.querySelector("#status").textContent.includes(s), capped);
      const s = page.locator("#status");
      const before = await page.locator(".editor > .ebody").evaluate((e) => e.scrollTop);
      const got = await look(page);
      assert(got.lift && got.cutDown && !got.cutAcross, `a long failure wraps and scrolls: ${JSON.stringify(got)}`);
      const reachable = await s.evaluate((e) => {
        const r = e.getBoundingClientRect();
        return document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2) === e;
      });
      assert(reachable, "the model failure receives the pointer over the editor");
      await s.hover();
      await page.mouse.wheel(0, 10000);
      await page.waitForFunction(() => { const e = document.querySelector("#status"); return e.scrollTop + e.clientHeight >= e.scrollHeight - 1; });
      assert(await s.evaluate((e) => {
        const end = document.createRange();
        end.setStart(e.firstChild, e.firstChild.length - 1);
        end.setEnd(e.firstChild, e.firstChild.length);
        const r = end.getBoundingClientRect(), box = e.getBoundingClientRect();
        return r.top >= box.top && r.bottom <= box.bottom && box.top >= 0 && box.bottom <= innerHeight;
      }), "the last character is readable inside the pill and viewport after wheeling");
      assert.equal(await page.locator(".editor > .ebody").evaluate((e) => e.scrollTop), before, "the editor under it stays put");
      assert.equal(await page.locator("header").evaluate((e) => e.inert), true);
      assert(await page.locator("footer button").evaluateAll((es) => es.length > 0 && es.every((e) => !!e.closest("[inert]"))), "the footer's other actions stay inert");
      await page.keyboard.press("Escape");
      await page.locator("#modal").waitFor({ state: "hidden" });
      assert(await page.locator("footer button").evaluateAll((es) => es.length > 0 && es.every((e) => !e.closest("[inert]"))), "the footer's other actions are restored");
      assert.deepEqual(errors, []);
    });
    for (const [theme, width] of [["light", 900], ["dark", 390]]) {
      test(`${engine} ${lang} ${theme} ${width}: Test models' failure is said whole over the editor`, async (t) => {
        const { page, errors } = await open(t, lang, theme, width, "editor");
        await page.locator(".row.provider", { hasText: "OfficeAce" }).first().click();
        await page.locator(".editor .mchips .mchip").first().waitFor();
        const name = await page.evaluate(() => t("Test models"));
        await page.locator(".editor .mfoot").getByRole("button", { name, exact: true }).click();
        await page.waitForFunction((s) => document.querySelector("#status").textContent.includes(s), said);
        const want = await page.evaluate(([s, m]) => t("{n} of {all} models didn't answer; {model}: {error}", { n: 10, all: 10, model: m, error: "400 · " + s }), [said, models[0]]);
        const got = await look(page);
        assert.equal(got.text, want);
        assert(got.lift, "the pill floats over the dialog");
        assert(!got.cutAcross && !got.cutDown, `the whole message shows, nothing cut: ${JSON.stringify(got)}`);
        assert(got.height > 2 * got.lineHeight, `it wraps to several lines: ${JSON.stringify(got)}`);
        assert(got.left >= 0 && got.right <= got.vw && got.top >= 0 && got.bottom <= got.vh, `it fits the window: ${JSON.stringify(got)}`);
        assert.equal(got.select, "text", "its text can be selected");
        assert.equal(got.borderLeft, 0, "no left-border accent");
        // the words it ends with can be read where they are drawn
        const end = await page.locator("#status").evaluate((e) => {
          const r = document.createRange();
          r.setStart(e.firstChild, e.firstChild.length - 1);
          r.setEnd(e.firstChild, e.firstChild.length);
          const b = r.getBoundingClientRect(), box = e.getBoundingClientRect();
          return b.bottom <= box.bottom + 0.5 && b.right <= box.right + 0.5 && b.width > 0;
        });
        assert(end, "its last character is inside the pill");
        assert.deepEqual(errors, []);
      });
    }
  }

  // #8294: an error said on the page was still up when a dialog opened, over
  // its controls, and took their clicks until it went. It lets them through
  // now, short or long; one said while the dialog is open is still scrolled
  // and copied there (above), and on the page an error is selected as before.
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: an error said before a dialog opened takes no clicks from it`, async (t) => {
      const { page, errors } = await open(t, lang, "light", 390, "past");
      const row = page.locator(".row.provider", { hasText: "OfficeAce" }).first();
      await row.waitFor();
      const say = (s) => page.evaluate((s) => status(s, "err", 60000), s);
      const opened = async () => { await row.click(); await page.locator(".editor .mchips .mchip").first().waitFor(); };
      const closed = async () => { await page.keyboard.press("Escape"); await page.locator("#modal").waitFor({ state: "hidden" }); };
      // what a press in the middle of the pill lands on
      const hit = () => page.locator("#status").evaluate((e) => {
        const r = e.getBoundingClientRect(), at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
        return at === e ? "status" : at?.closest("#modal") ? "dialog" : "page";
      });
      for (const line of ["Codex kann web nicht aus einer Projektdatei lesen", said]) {
        await say(line);
        assert.equal(await hit(), "status", "on the page an error takes the pointer, to be selected");
        await opened();
        assert.equal(await page.locator("#status").textContent(), line, "still up, to be read");
        assert.equal(await hit(), "dialog", "a press lands on the dialog under it");
        await closed();
        assert.equal(await hit(), "status", "with the dialog closed it is selected again");
        await opened();
        await say(line);
        assert.equal(await hit(), "status", "one said while the dialog is open is the dialog's own");
        await closed();
      }
      assert.deepEqual(errors, []);
    });
  }

  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a long line from a page floats wrapped, a short one stays in the footer`, async (t) => {
      const { page, errors } = await open(t, lang, "light", 900, "footer");
      await page.locator(".row.provider", { hasText: "OfficeAce" }).first().waitFor();
      await page.evaluate(() => status(t("Saved"), "ok"));
      let got = await look(page);
      assert(!got.lift && !got.cutAcross, `a short line stays in the footer: ${JSON.stringify(got)}`);
      for (const kind of ["err", "warn", "ok"]) {
        await page.evaluate(([s, k]) => status(s, k), [said, kind]);
        got = await look(page);
        assert(got.lift, `${kind}: a line longer than the footer floats`);
        assert(!got.cutAcross && !got.cutDown, `${kind}: shown whole: ${JSON.stringify(got)}`);
        assert(got.left >= 0 && got.right <= got.vw && got.bottom <= got.vh, `${kind}: fits the window: ${JSON.stringify(got)}`);
      }
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a very long line is held to ten lines and scrolled to its end`, async (t) => {
      const { page, errors } = await open(t, lang, "dark", 390, "scroll");
      await page.locator(".row.provider", { hasText: "OfficeAce" }).first().waitFor();
      await page.evaluate((s) => status(Array(12).fill(s).join(" "), "err"), said);
      const got = await look(page);
      assert(got.lift && !got.cutAcross, `wrapped: ${JSON.stringify(got)}`);
      assert(got.height <= 10 * got.lineHeight + 8, `held to ten lines: ${JSON.stringify(got)}`);
      assert(got.bottom <= got.vh && got.top >= 0, `fits the window: ${JSON.stringify(got)}`);
      assert.equal(got.overflowY, "auto");
      assert(got.cutDown, "the rest is under it, to scroll to");
      const s = page.locator("#status");
      await s.hover();
      await page.mouse.wheel(0, 4000);
      await page.waitForFunction(() => { const e = document.querySelector("#status"); return e.scrollTop + e.clientHeight >= e.scrollHeight - 1; });
      assert.equal(await page.evaluate(() => scrollY), 0, "the page under it didn't scroll");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: the pill stays while the pointer is on it, and goes after`, async (t) => {
      const { page, errors } = await open(t, lang, "light", 900, "hover");
      await page.locator(".row.provider", { hasText: "OfficeAce" }).first().waitFor();
      // a short one goes at the time it was given
      await page.evaluate(() => status("Saved", "ok", 200));
      await page.waitForFunction(() => document.querySelector("#status").textContent === "", null, { timeout: 3000 });
      // a long one is given the time its words take
      await page.evaluate((s) => status(s, "err", 200), said);
      await page.waitForTimeout(600);
      assert.equal(await page.locator("#status").textContent(), said, "a long line stays long enough to read");
      await page.locator("#status").hover();
      // past its reading time, held by the pointer
      await page.waitForTimeout(said.length * 80 + 300);
      assert.equal(await page.locator("#status").textContent(), said, "held while the pointer is on it");
      await page.mouse.move(5, 5);
      await page.waitForFunction(() => document.querySelector("#status").textContent === "", null, { timeout: 5000 });
      assert.deepEqual(errors, []);
    });

    // water5433 on Discord: a long error floated over the window for a
    // minute and more (80ms a character). Its reading time stops at 15s,
    // a line that takes less keeps all of it, and a time the caller gives
    // (a damaged file's warning, 20s) is kept whole.
    for (const [theme, width] of [["light", 900], ["dark", 390]]) {
      test(`${engine} ${lang} ${theme} ${width}: a long line goes after its reading time, 15s at most`, async (t) => {
        const { page, errors } = await open(t, lang, theme, width, "timeout", true);
        await page.locator(".row.provider", { hasText: "OfficeAce" }).first().waitFor();
        const text = () => page.locator("#status").textContent();
        await page.mouse.move(5, 5);
        // a very long error: 92s at 80ms a character
        const long = Array(12).fill(said).join(" ");
        await page.evaluate((s) => status(s, "err"), long);
        await page.clock.fastForward(14500);
        assert.equal(await text(), long, "still there before 15s");
        await page.clock.fastForward(700);
        assert.equal(await text(), "", "gone at 15s, not after its 80ms a character");
        // Test models' failure, as littleHong read it: all of its reading time
        const one = await page.evaluate(([s, m]) => t("{n} of {all} models didn't answer; {model}: {error}", { n: 10, all: 10, model: m, error: "400 · " + s }), [said, models[0]]);
        const read = one.length * 80;
        assert.ok(read > 10000 && read < 15000, `the reporter's line takes ${read}ms to read`);
        await page.evaluate((s) => status(s, "err"), one);
        await page.clock.fastForward(read - 300);
        assert.equal(await text(), one, "kept for all of its reading time");
        await page.clock.fastForward(600);
        assert.equal(await text(), "", "gone after it");
        // a caller's own time is kept whole
        await page.evaluate((s) => status(s, "warn", 20000), long);
        await page.clock.fastForward(19500);
        assert.equal(await text(), long, "a caller's 20s is kept");
        await page.clock.fastForward(700);
        assert.equal(await text(), "");
        // the pointer still holds it past 15s, and it goes 2s after it leaves
        await page.evaluate((s) => status(s, "err"), long);
        await page.locator("#status").hover();
        await page.clock.fastForward(30000);
        assert.equal(await text(), long, "held while the pointer is on it");
        await page.mouse.move(5, 5);
        await page.clock.fastForward(2200);
        assert.equal(await text(), "");
        assert.deepEqual(errors, []);
      });
    }
  }
}
