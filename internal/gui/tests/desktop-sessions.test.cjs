// Run with Node's test runner and Playwright on the module path; see README.md.
// Claude Desktop's sessions listed the same on and off magpie (#12126): its
// opened row has one switch for that with one line beside it, and nothing
// else while it is off. On, a second line says what stopped it, or that the
// Separate app is on, and Undo takes back what magpie wrote and shows the
// switch off; refused while Desktop runs, it says so and the switch stays
// on. It is there with Desktop off magpie too, and not where it isn't
// offered. Every language, wide and narrow; no click scrolls the page. No
// backend: faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const AT = "~/Library/Application Support/Claude-3p/claude-code-sessions/0123/4567/local_89ab.json";
const SAID = {
  say: "The same list on and off magpie",
  hint: "Going on with one sends the whole conversation to that side's vendor. Last-used Anthropic account only.",
  saved: "Saved — quit and reopen Claude Desktop to see it",
  apart: "Nothing is kept the same while the Separate app is on.",
  stopped: "Stopped, with nothing written: magpie can't read {path}, or doesn't know its form.",
  undo: "Undo",
  undoes: "Takes back what magpie wrote in both lists, and turns this off. A session changed since stays as it is.",
  undone: "Undone: {n} sessions are as they were",
  open: "Quit Claude Desktop first: it writes its list of sessions back while it runs",
};

function fixture(lang, same, wired) {
  const settings = { lang, theme: "light" };
  const fx = { same, posts: [], refuse: false };
  const state = () => ({
    agents: [{
      id: "claude-desktop", name: "Claude Desktop", path: "/test/claude_desktop_config.json", icon: "claude-color", wired, website: "https://claude.ai/download", description: "Anthropic's desktop app.",
      fields: [{ key: "provider", label: "provider", value: "magpie", options: [{ value: "magpie", label: "magpie", icon: "magpie" }] }],
      models: { shown: 2, listed: 2, by: [{ name: "OpenCode Go", icon: "opencode", n: 2 }], names: ["DeepSeek V4 Pro", "Exo Free"] },
      isolated: { on: false }, ...(fx.same && { deskSessions: { ...fx.same } }),
    }],
    profiles: [], settings,
  });
  fx.serve = async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    if (url.pathname === "/api/settings/desktop-sessions") {
      fx.posts.push(req.postDataJSON());
      fx.same = { on: fx.posts.at(-1).on };
      return json(state());
    }
    if (url.pathname === "/api/settings/desktop-sessions/undo") {
      fx.posts.push("undo");
      if (fx.refuse) return route.fulfill({ status: 400, json: { error: SAID.open } });
      fx.same = { on: false };
      return json({ state: state(), back: 12 });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
  return fx;
}

const cd = '.row.agent[data-id="claude-desktop"]';
const line = `${cd} .ag-exp .ag-sessions`, sw = `${line} .lib-switch`;
const why = `${cd} .ag-exp .ag-sessions-said`, back = `${cd} .ag-exp .ag-sessions-undo`;
// what the row has of it but the switch and its hint
const more = (page) => page.locator(`${why}, ${back}`).count();
const checked = (page, want) => page.waitForFunction(([sel, v]) => document.querySelector(sel)?.getAttribute("aria-checked") === v, [sw, String(want)]);
const said = (page, text) => page.waitForFunction((s) => document.querySelector("#status").textContent === s, text);

async function open(engine, lang, width, same, t, wired = true) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await browser.newPage({ viewport: { width, height: 700 } });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const fx = fixture(lang, same, wired);
  await page.route("**/*", fx.serve);
  t.after(() => browser.close());
  await page.goto("http://magpie.test/");
  // one that isn't connected waits in the list folded below
  if (!wired) await page.getByText("Show all 1 agents").click();
  await page.locator(cd).waitFor();
  // the words as they are in this language: each has its own
  const w = await page.evaluate((all) => Object.fromEntries(Object.entries(all).map(([k, s]) => [k, t(s, { path: "{path}", n: "{n}" })])), SAID);
  if (lang !== "en") for (const k in SAID) assert.notEqual(w[k], SAID[k], `${k} isn't in ${lang}`);
  await page.locator(`${cd} .ag-link`, { hasText: await page.evaluate(() => t("Details")) }).click();
  await page.locator(`${cd} .ag-exp .ag-site`).waitFor();
  if (same) await page.locator(line).waitFor();
  // slid open to its full height: until then a click may have to scroll
  await page.waitForFunction(() => !document.getAnimations().some((a) => a.playState === "running" && Number.isFinite(a.effect?.getComputedTiming().endTime)));
  return { page, fx, errors, w };
}

// inside says the element is whole within the window's width.
async function inside(page, sel, width) {
  const box = await page.locator(sel).boundingBox();
  assert.ok(box.x >= 0 && box.x + box.width <= width && box.height > 0, `${sel} ${JSON.stringify(box)} at ${width}px`);
  assert.equal(await page.evaluate((s) => { const e = document.querySelector(s); return e.scrollWidth > e.clientWidth + 1; }, sel), false, sel + " is cut");
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: Claude Desktop's row lists its sessions the same on and off magpie`, async (t) => {
        const { page, fx, errors, w } = await open(engine, lang, width, { on: false }, t);
        assert.equal(await page.locator(`${line} .ag-sessions-say`).textContent(), w.say);
        assert.equal(await page.locator(`${line} .ag-hint`).textContent(), w.hint);
        assert.equal(await page.locator(sw).getAttribute("aria-checked"), "false", "on before it was switched");
        assert.equal(await more(page), 0, "more than the switch while it is off");
        await inside(page, line, width);
        await page.locator(line).scrollIntoViewIfNeeded();
        const y = await page.evaluate(() => scrollY);

        await page.locator(sw).click();
        await checked(page, true);
        await said(page, w.saved);
        assert.equal(await more(page), 0, "says something with nothing to say");

        // stopped at a file, with something to take back
        fx.same = { on: true, stopped: AT, undo: true };
        await page.evaluate(async () => { state = await api("state"); renderAgents(); });
        await page.locator(`${why} .ag-dot`).waitFor();
        assert.equal(await page.locator(why).textContent(), w.stopped.replace("{path}", AT));
        await inside(page, why, width);
        // the dot is on the words' first line
        const [dot, words] = await Promise.all([page.locator(`${why} .ag-dot`).boundingBox(), page.locator(`${why} > span:last-child`).boundingBox()]);
        assert.ok(dot.x < words.x && dot.y > words.y && dot.y < words.y + 16, JSON.stringify({ dot, words }));
        const undo = page.locator(`${back} button`);
        assert.equal(await undo.textContent(), w.undo);
        assert.equal(await undo.getAttribute("title"), w.undoes);

        fx.refuse = true;
        await undo.click();
        await said(page, w.open);
        assert.equal(await page.locator(sw).getAttribute("aria-checked"), "true", "off though nothing was taken back");
        fx.refuse = false;
        // by key: the line of the try before lies over the button for a while
        await undo.press("Enter");
        await checked(page, false);
        await said(page, w.undone.replace("{n}", "12"));
        assert.equal(await more(page), 0, "more than the switch while it is off");
        assert.deepEqual(fx.posts, [{ on: true }, "undo", "undo"]);

        assert.equal(await page.evaluate(() => scrollY), y, "a click scrolled the page");
        assert.deepEqual(errors, []);
      });
    }
  }
  test(`${engine}: with the Separate app on, the row says nothing is kept the same`, async (t) => {
    const { page, errors, w } = await open(engine, "en", 1100, { on: true, apart: true }, t);
    assert.equal(await page.locator(why).textContent(), w.apart);
    assert.equal(await page.locator(back).count(), 0);
    assert.deepEqual(errors, []);
  });
  test(`${engine}: off magpie the row has the switch, what stopped it and Undo too`, async (t) => {
    const { page, fx, errors, w } = await open(engine, "en", 1100, { on: true, stopped: AT, undo: true }, t, false);
    assert.equal(await page.locator(why).textContent(), w.stopped.replace("{path}", AT));
    await page.locator(`${back} button`).click();
    await checked(page, false);
    await page.locator(sw).click();
    await checked(page, true);
    assert.deepEqual(fx.posts, ["undo", { on: true }]);
    assert.deepEqual(errors, []);
  });
  for (const wired of [true, false]) {
    test(`${engine}: no such row where it isn't offered, ${wired ? "on" : "off"} magpie`, async (t) => {
      const { page, errors } = await open(engine, "en", 1100, null, t, wired);
      assert.equal(await page.locator(`${cd} .ag-sessions`).count(), 0);
      assert.deepEqual(errors, []);
    });
  }
}
