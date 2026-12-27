// Run with Node's test runner and Playwright on the module path; see README.md.
// What can get a vendor's account suspended is marked where it is listed
// (MichaelRyanWX on X: 哪些功能可能被封号，醒目标注): a subscription whose
// first sign-in warns of it (SUBS' risk) carries "Ban risk" on its Add
// sheet tile and its Providers row; one magpie only switches Claude
// Code's sign-in for (keptTo) and a subscription with no warning carry
// none. The mark is a grey word with a dot, no coloured stripe down a side.
// It says what may happen, not a state: "Account risk" beside "Smart" read
// as "my account is flagged" (ggbr on Discord). A click, or a tap at 420,
// shows its own warning in the app's popover, not a native title; the row
// or tile it sits in doesn't open, and Escape or a click again closes it.
// English, Chinese, Traditional Chinese, Japanese and German, 900 and 420
// wide; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

const claudeSub = (kept) => ({ id: "claude", name: "Claude", icon: "claude-color", preset: "claude", models: [], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  ...(kept ? { keptTo: "Claude Code", switchOnly: true } : {}),
  account: { agent: "claude", agentName: "Claude Code", user: "me@example.com", plan: "Claude Max", logins: [{ user: "me@example.com", plan: "Claude Max", active: true, on: true }] } });
const codexSub = { id: "codex", name: "ChatGPT", icon: "openai", preset: "codex", models: [], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "Plus", logins: [{ user: "me@example.com", plan: "Plus", active: true, on: true }] } };

function server(lang, kept) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [claudeSub(kept), codexSub], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: { mark: "Ban risk", lead: "Reminder:", claude: /^Reminder: Anthropic may suspend or ban a Claude account/, agy: /^Reminder: Google may suspend an Antigravity account/ },
  zh: { mark: "有封号风险", lead: "提醒：", claude: /^提醒：Anthropic 可能封禁/, agy: /^提醒：.*Antigravity/ },
  "zh-TW": { mark: "有封號風險", lead: "提醒：", claude: /^提醒：.*Anthropic/, agy: /^提醒：.*Antigravity/ },
  ja: { mark: "停止の恐れ", lead: "注意：", claude: /^注意：.*Anthropic/, agy: /^注意：.*Antigravity/ },
  de: { mark: "Sperre möglich", lead: "Hinweis:", claude: /^Hinweis: .*Anthropic/, agy: /^Hinweis: .*Antigravity/ },
};

// no coloured stripe down the left: the mark is a word with a dot
// note: the mark pressed (a tap on a touch screen) shows its warning in
// the app's popover, inside the window, and pressed again it goes; what it
// sits in isn't opened
async function note(page, mark, touch) {
  assert.equal(await mark.getAttribute("title"), null, "a native title");
  // at its start: a narrow row's name box can cut it short, and a reader
  // presses what is drawn
  const at = { position: { x: 6, y: 6 } };
  // and in the middle of its list, once the sheet has come in and brought
  // there once (a scroll closes the note): the Add sheet's sticky search
  // covers a tile scrolled only just into view
  await page.waitForFunction(() => !document.getAnimations().some((x) => x.playState === "running" && isFinite(x.effect?.getComputedTiming().endTime)));
  await mark.evaluate((e) => e.scrollIntoView({ block: "center", behavior: "instant" }));
  const press = () => touch ? mark.tap(at) : mark.click(at);
  await press();
  const pop = page.locator(".pop.risk-note");
  await pop.waitFor();
  assert.equal(await page.locator(".pop.risk-note").count(), 1);
  assert.equal(await mark.getAttribute("aria-expanded"), "true");
  const inside = await pop.evaluate((e) => { const r = e.getBoundingClientRect(); return r.left >= 0 && r.right <= innerWidth + 1 && r.top >= 0 && r.bottom <= innerHeight + 1; });
  assert.ok(inside, "the note is inside the window");
  // bold amber "Reminder:" lead clarifies the note is a caution, not an active ban (chen on Discord)
  const leadStyle = await pop.locator("strong.risk-lead").evaluate((el) => {
    const s = getComputedStyle(el), probe = document.createElement("span");
    probe.style.color = "var(--amber)";
    el.parentElement.append(probe);
    const amber = getComputedStyle(probe).color;
    probe.remove();
    return { text: el.textContent, weight: Number(s.fontWeight), color: s.color, amber };
  });
  assert.ok(leadStyle.weight >= 700, `lead fontWeight ${leadStyle.weight}`);
  assert.equal(leadStyle.color, leadStyle.amber, "lead uses --amber");
  const text = (await pop.textContent()).trim();
  assert.deepEqual(await page.evaluate(() => [editing, signing?.agent ?? null]), [null, null], "the mark's press opened what it sits in");
  await press();
  await pop.waitFor({ state: "detached" });
  assert.equal(await mark.getAttribute("aria-expanded"), "false");
  // Escape closes it too
  await press();
  await pop.waitFor();
  await page.keyboard.press("Escape");
  await pop.waitFor({ state: "detached" });
  return text;
}

const noStripe = (loc) => loc.evaluate((b) => { const s = getComputedStyle(b); return s.borderLeftWidth === "0px" || s.borderLeftColor === s.borderRightColor; });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": what can get an account suspended is marked where it is listed", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) for (const width of [900, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const w = L[lang];
        const touch = width === 420;
        const ctx = await browser.newContext({ viewport: { width, height: 800 }, hasTouch: touch });
        const page = await ctx.newPage();
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, false));
        await page.goto("http://magpie.test/?view=providers");

        // the Providers list: Claude's row is marked, ChatGPT's isn't
        const claudeRow = page.locator('.row.provider[data-id="claude"]');
        const mark = claudeRow.locator(".name .badge.risk");
        await mark.waitFor();
        assert.equal(await mark.textContent(), w.mark);
        assert.ok(await noStripe(mark), "no left-border accent");
        assert.match(await note(page, mark, touch), w.claude);
        assert.equal(await page.locator('.row.provider[data-id="codex"] .badge.risk').count(), 0, "ChatGPT has no warning, so no mark");
        const fit = await mark.evaluate((e) => { const r = e.getBoundingClientRect(); return r.width > 0 && r.right <= innerWidth + 1; });
        assert.ok(fit, "the mark is in view at " + width);

        // the Add sheet: every subscription that warns first is marked,
        // the rest aren't
        await openAdd(page);
        const sheet = page.locator("#addSheet");
        const tile = sheet.locator('.tile[data-pick="Claude"]');
        await tile.waitFor();
        assert.equal(await tile.locator(".badge.risk").textContent(), w.mark);
        assert.match(await note(page, tile.locator(".badge.risk"), touch), w.claude);
        // Antigravity's says Google's warning, not Claude's
        const agy = sheet.locator('.tile[data-pick="Antigravity"] .badge.risk');
        assert.equal(await agy.textContent(), w.mark);
        assert.match(await note(page, agy, touch), w.agy);
        assert.equal(await sheet.locator('.tile[data-pick="ChatGPT"] .badge.risk').count(), 0, "ChatGPT's tile unmarked");
        const marked = await sheet.locator(".tile .badge.risk").count();
        const warned = await page.evaluate(() => [...document.querySelectorAll("#addSheet .tile[data-pick]")].filter((b) => {
          // a tile's title starts with the whole name
          const s = SUBS.concat(pluginSubs()).find((x) => b.title.startsWith(t("{name} subscription", { name: x.name }) + " · "));
          return s?.risk;
        }).length);
        assert.equal(marked, warned, "each warned subscription's tile marked, no other");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }

    // a Claude kept to Claude Code's own sign-in sends nothing through
    // magpie, so its row isn't marked
    await t.test("kept to Claude Code", async () => {
      const ctx = await browser.newContext({ viewport: { width: 900, height: 800 } });
      const page = await ctx.newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server("en", true));
      await page.goto("http://magpie.test/?view=providers");
      const row = page.locator('.row.provider[data-id="claude"]');
      await row.waitFor();
      await page.locator('.row.provider[data-id="codex"]').waitFor();
      assert.equal(await row.locator(".badge.risk").count(), 0);
      assert.deepEqual(errors, []);
      await ctx.close();
    });
  });
}
