// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider's Requests in a window (CryptoSarom on X: past its number the
// next account serves, over hours rather than a minute): its editor has one
// row for it under Advanced, right after Requests per minute, a number, its
// time and the time's unit from the app's own menu. Save posts the number
// and the minutes, 0 for both when there is no number, and refuses a number
// without a time and one out of range before anything is posted. What was
// saved opens in hours when it is whole hours, in minutes otherwise. At a
// narrow window its parts keep their one line, inside the page, in both
// themes. In every language, in Chromium and WebKit; MAGPIE_ASSETS selects
// older assets to see it fail, BROWSER narrows a run, SHOTS keeps pictures.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "x/free", name: "Free", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", maxConcurrency: null,
};
const codex = {
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
  proxy: "", maxConcurrency: null, windowRequests: 40, windowMinutes: 90,
};

const WORDS = {
  en: ["Requests in a window", "in", "hours", "minutes"],
  zh: ["时间窗口内的请求数", "次 /", "小时", "分钟"],
  "zh-TW": ["時間視窗內的請求數", "次 /", "小時", "分鐘"],
  ja: ["期間内のリクエスト数", "件 /", "時間", "分"],
  de: ["Anfragen je Zeitfenster", "in", "Stunden", "Minuten"],
  ko: ["기간 내 Request 수", "개 /", "시간", "분"],
};

function serve(lang, theme, posts, saved) {
  const providers = { providers: [{ ...relay, ...saved }, codex], presets: [], excluded: [], gateway: { running: true, window: true } };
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
      posts.push({ action: url.pathname.slice("/api/provider/".length), body: route.request().postDataJSON() });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  // one browser for the engine, a page of its own for each test
  let browser;
  test.before(async () => { browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" })); });
  test.after(() => browser?.close());

  const unfold = async (page) => {
    const adv = page.locator(".editor details.advanced");
    await adv.waitFor({ state: "attached" });
    if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
    await page.locator(".editor input.window-requests").waitFor();
  };
  const open = async (t, { lang = "en", theme = "light", width = 900, name = "Relay", saved } = {}) => {
    const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
    t.after(() => ctx.close());
    const page = await ctx.newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const posts = [];
    await page.route("**/*", serve(lang, theme, posts, saved));
    await page.goto("http://magpie.test/?view=providers");
    const again = async () => {
      await page.locator(".row.provider", { hasText: name }).click();
      await unfold(page);
    };
    await again();
    return { page, errors, posts, again };
  };
  const num = (page) => page.locator(".editor input.window-requests");
  const time = (page) => page.locator(".editor input.window-time");
  const unit = (page) => page.locator(".editor button.window-unit");
  const shown = async (page) => [await num(page).inputValue(), await time(page).inputValue(), (await unit(page).textContent()).trim()];
  const pick = async (page, i) => {
    // into view first, its scroll over: a scroll closes the menu
    await unit(page).scrollIntoViewIfNeeded();
    await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
    await unit(page).click();
    await page.locator(".proto-menu .pm-item").nth(i).click();
    await page.locator(".proto-menu").waitFor({ state: "detached" });
  };
  const press = async (page) => page.locator(".editor .bar").getByRole("button", { name: await page.evaluate(() => t("Save")), exact: true }).click();
  const save = async (page, posts) => {
    const n = posts.length;
    await press(page);
    for (let i = 0; i < 100 && posts.length === n; i++) await page.waitForTimeout(50);
    assert.equal(posts.length, n + 1, "Save posted once");
    assert.equal(posts.at(-1).action, "save");
    const { windowRequests, windowMinutes } = posts.at(-1).body;
    return [windowRequests, windowMinutes];
  };

  test(`${engine}: what is typed is saved in minutes, no number is no window, and a wrong one is refused`, async (t) => {
    const { page, errors, posts, again } = await open(t);
    assert.deepEqual(await shown(page), ["", "", "hours"]);
    // never set: a Save says none
    assert.deepEqual(await save(page, posts), [0, 0]);
    await again();
    await num(page).fill("100");
    await time(page).fill("5");
    assert.deepEqual(await save(page, posts), [100, 300]);
    assert.equal(posts.at(-1).body.maxRPM, 0, "Requests per minute goes with it as before");
    // the same number in the other unit
    await again();
    await num(page).fill("100");
    await time(page).fill("45");
    await pick(page, 0);
    assert.deepEqual(await shown(page), ["100", "45", "minutes"], "the number typed stays");
    assert.deepEqual(await save(page, posts), [100, 45]);
    // no number: no window, whatever its time says
    for (const none of ["", "0"]) {
      await again();
      await num(page).fill(none);
      await time(page).fill("5");
      assert.deepEqual(await save(page, posts), [0, 0]);
    }
    await again();
    const kept = posts.length;
    for (const [n, m, at] of [["100", "", "window-time"], ["100", "0", "window-time"], ["100", "169", "window-time"], ["100", "1.5", "window-time"],
      ["10001", "5", "window-requests"], ["2.5", "5", "window-requests"], ["-1", "5", "window-requests"]]) {
      await num(page).fill(n);
      await time(page).fill(m);
      await press(page);
      await page.waitForFunction((c) => document.querySelector(".editor .editor-error") && document.activeElement?.classList.contains(c), at);
      assert.equal(await page.locator(".editor .editor-error").textContent(), "Requests in a window: a whole number up to 10000, and its time, up to 7 days");
    }
    assert.equal(posts.length, kept, "nothing refused was posted");
    await num(page).fill("10000");
    await time(page).fill("168");
    assert.deepEqual(await save(page, posts), [10000, 10080]);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a saved window opens as it is and is saved as it was`, async (t) => {
    const { page, posts, errors, again } = await open(t, { saved: { windowRequests: 100, windowMinutes: 300 } });
    assert.deepEqual(await shown(page), ["100", "5", "hours"]);
    assert.deepEqual(await save(page, posts), [100, 300]);
    await again();
    await pick(page, 0);
    assert.deepEqual(await save(page, posts), [100, 5]);
    await again();
    await num(page).fill("");
    assert.deepEqual(await save(page, posts), [0, 0]);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a signed-in account's window opens in minutes and is saved with its picks`, async (t) => {
    const { page, posts, errors } = await open(t, { name: "Codex" });
    assert.deepEqual(await shown(page), ["40", "90", "minutes"]);
    await num(page).fill("60");
    assert.deepEqual(await save(page, posts), [60, 90]);
    assert.deepEqual(posts.at(-1).body.models, ["gpt-6"]);
    assert.deepEqual(errors, []);
  });

  for (const [lang, [label, joiner, hours, minutes]] of Object.entries(WORDS)) for (const width of [360, 420, 980]) {
    const theme = width === 420 ? "dark" : "light";
    test(`${engine} ${lang} ${width}px ${theme}: one row right after Requests per minute, on one line, inside the page`, async (t) => {
      const { page, errors } = await open(t, { lang, theme, width, saved: { windowRequests: 10000, windowMinutes: 10080, maxRPM: 20 } });
      const row = await page.evaluate(() => {
        const rpm = document.querySelector(".editor input.rpm"), n = document.querySelector(".editor input.window-requests");
        const labels = [...document.querySelectorAll(".editor details.advanced label")].filter((l) => l.getClientRects().length);
        const of = (e) => labels.find((l) => l.htmlFor === e.id);
        const box = (e) => { const r = e.getBoundingClientRect(); return { left: r.left, right: r.right, width: r.width, height: r.height, mid: (r.top + r.bottom) / 2 }; };
        const look = (e) => { const s = getComputedStyle(e); return [s.backgroundColor, s.borderTopColor, s.borderTopLeftRadius, s.height].join(" "); };
        const parts = [...n.parentElement.children];
        return {
          next: labels.indexOf(of(n)) - labels.indexOf(of(rpm)), label: of(n).textContent.trim(), words: parts.map((e) => e.textContent.trim()),
          parts: parts.map(box), tall: box(of(n)).height, one: box(of(rpm)).height,
          looks: [n, document.querySelector(".editor input.window-time"), rpm].map(look), names: parts.map((e) => e.getAttribute("aria-label") || ""),
          editor: box(rpm.closest(".editor")), page: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth,
          cut: parts.filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.className || e.textContent),
          stripes: parts.map((e) => getComputedStyle(e)).filter((s) => s.borderLeftWidth !== s.borderRightWidth || s.borderLeftColor !== s.borderRightColor).length,
          selects: document.querySelectorAll(".editor select").length, hints: n.closest(".fld")?.querySelectorAll(".hint").length || 0,
        };
      });
      assert.equal(row.next, 1, "right after Requests per minute");
      assert.equal(row.label, label);
      assert.deepEqual(row.words, ["", joiner, "", hours]);
      assert.ok(row.names[0] && row.names[2] && row.names[0] !== row.names[2], `each box has its own name: ${row.names}`);
      assert.ok(row.tall <= row.one + 1, `the label takes ${row.tall}px, Requests per minute's ${row.one}px`);
      assert.ok(row.parts.every((b) => Math.abs(b.mid - row.parts[0].mid) <= 2), `on one line: ${JSON.stringify(row.parts)}`);
      for (let i = 1; i < row.parts.length; i++) assert.ok(row.parts[i].left >= row.parts[i - 1].right + 4, "its parts keep a gap");
      assert.ok(row.parts.at(-1).right <= row.editor.right + 0.5, `the row runs to ${row.parts.at(-1).right}, the editor to ${row.editor.right}`);
      assert.ok(row.parts[0].width >= 64, `the number is ${row.parts[0].width}px wide`);
      assert.deepEqual(row.cut, [], "nothing is cut");
      assert.ok(row.scroll <= row.page + 0.5, `the page scrolls sideways: ${row.scroll} > ${row.page}`);
      assert.equal(row.looks[0], row.looks[2], "styled as Requests per minute");
      assert.equal(row.looks[1], row.looks[2], "its time too");
      assert.deepEqual([row.stripes, row.selects, row.hints], [0, 0, 0], "no stripe, native select or description");

      // the unit's menu stays in the window, and the page where it was
      const at = () => page.evaluate(() => [...document.querySelectorAll("*")].reduce((n, e) => n + e.scrollTop, 0));
      await unit(page).scrollIntoViewIfNeeded();
      const was = await at();
      await unit(page).click();
      const menu = page.locator(".proto-menu");
      await menu.waitFor();
      assert.deepEqual((await menu.locator(".pm-item .pm-name").allTextContents()).map((s) => s.trim()), [minutes, hours]);
      const m = await menu.boundingBox();
      assert.ok(m.x >= 0 && m.x + m.width <= width + 0.5 && m.y >= 0 && m.y + m.height <= 760.5, `the menu is out of the window: ${JSON.stringify(m)}`);
      assert.equal(await at(), was, "a click doesn't move the page");
      await page.keyboard.press("Escape");
      await menu.waitFor({ state: "detached" });
      if (process.env.SHOTS && lang === "zh") {
        await num(page).evaluate((e) => e.scrollIntoView({ block: "center" }));
        await page.waitForTimeout(400); // the menu's own fade
        await page.screenshot({ path: path.join(process.env.SHOTS, `${engine}-window-${width}-${theme}.png`) });
      }
      assert.deepEqual(errors, []);
    });
  }

  // the wide pictures in the dark too, for a review
  if (process.env.SHOTS) test(`${engine}: the row in the dark at 980px`, async (t) => {
    const { page } = await open(t, { lang: "zh", theme: "dark", width: 980, saved: { windowRequests: 100, windowMinutes: 300 } });
    await num(page).evaluate((e) => e.scrollIntoView({ block: "center" }));
    await page.waitForTimeout(400);
    await page.screenshot({ path: path.join(process.env.SHOTS, `${engine}-window-980-dark.png`) });
  });
}
