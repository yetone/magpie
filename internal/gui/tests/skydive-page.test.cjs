// The Skydive page (plugins/skydive/client.js, page.js): in the Mac app's own
// window alone, a switch until it is on, then how the window opens, which
// model works the screen and how, and what macOS still has to allow, in
// every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" };

// desk plays magpie's side: a choice sent is kept and answered, and a read
// that has seen the last change waits for the next.
function desk(boot = {}) {
  let wake = [];
  const d = {
    seq: 1, asked: [], reads: 0, listed: 0, forgot: 0, saved: 0, models: [], byName: undefined, readsPictures: undefined, own: undefined, old: undefined, refuse: "", on: false, shortcut: "Ctrl+Space", prefs: {}, accounts: undefined, kept: false, wordsOff: undefined,
    view: { state: "idle", used: -1, grants: [1, 1, 2], displays: [{ id: 1, name: "", main: true }] },
    set(v) { d.view = { ...d.view, ...v }; d.seq++; wake.splice(0).forEach((f) => f()); },
    state: () => ({ available: true, own: d.own, old: d.old, on: d.on, shown: false, shortcut: d.shortcut, prefs: d.prefs, byName: d.prefs.by ? d.byName || d.models.find((m) => m.id === d.prefs.by)?.name : undefined, readsPictures: d.readsPictures, view: { ...d.view, seq: d.seq }, accounts: d.accounts, kept: d.kept, wordsOff: d.wordsOff }),
    did: () => d.asked.filter((a) => a.do !== "status").map((a) => JSON.stringify(a)),
    async route(route) {
      const req = route.request(), url = new URL(req.url());
      const json = (data) => route.fulfill({ json: data }).catch(() => {});
      if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang: "en", theme: "light", web: false, ...boot })};` });
      if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
      if (url.pathname.startsWith("/api/skydive")) {
        assert.ok(req.headers()["x-magpie-skydive"], "every request says it is magpie's own page's");
        if (url.pathname.endsWith("/models")) { d.listed++; return json({ models: d.models }); }
        if (req.method() === "GET") {
          d.reads++;
          if (url.searchParams.get("seen") === String(d.seq)) await new Promise((ok) => wake.push(ok));
          return json(d.state());
        }
        const a = req.postDataJSON();
        d.asked.push(a);
        if (d.refuse && a.do !== "status") return route.fulfill({ status: 400, json: { error: d.refuse } });
        if (url.pathname.endsWith("/diagnostics")) { d.saved++; await d.saving; return json({ path: "~/Downloads/skydive-diagnostics-20270304-235958.txt" }); }
        if (url.pathname.endsWith("/on")) d.on = a.on;
        if (a.do === "giveback") d.old = undefined;
        if (url.pathname.endsWith("/forget")) { d.kept = false; d.forgot++; }
        if (url.pathname.endsWith("/prefs")) {
          const { shortcut, chooseFolder, ...rest } = a;
          if (shortcut !== undefined) d.shortcut = shortcut === "none" ? "" : shortcut;
          d.prefs = { ...d.prefs, ...rest, ...(chooseFolder && { folder: "/Users/me/Desktop/From Skydive" }) };
        }
        return json(d.state());
      }
      if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: boot.lang || "en", theme: "light" } });
      if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { url: "http://127.0.0.1:3425", running: true, window: true } });
      if (url.pathname === "/api/groups") return json({ groups: [] });
      if (url.pathname.startsWith("/api/usage/quotas")) return json([]);
      if (url.pathname.startsWith("/api/")) return json({});
      const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
      await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType: types[path.extname(file)] });
    },
  };
  return d;
}

async function until(what, f) {
  for (let i = 0; i < 400; i++) {
    if (await f()) return;
    await new Promise((ok) => setTimeout(ok, 25));
  }
  assert.fail(`never: ${what}`);
}

async function start(browser, d, opts = {}) {
  const context = await browser.newContext({ viewport: { width: 1000, height: 820 }, reducedMotion: "reduce", ...opts });
  const page = await context.newPage();
  page.errors = [];
  page.on("pageerror", (e) => page.errors.push(e.message));
  await page.route("**/*", d.route);
  await page.goto("http://magpie.test/");
  await page.waitForSelector("#nav button.on");
  return page;
}
async function openPage(page) {
  await page.evaluate(() => document.querySelector('#nav [data-view="skydive"]').click());
  await page.waitForSelector("#skyPage .row.pref");
}
const names = (page) => page.$$eval("#skyPage .row.pref .name", (all) => all.map((x) => x.textContent));
const row = (page, name) => page.locator("#skyPage .row.pref", { has: page.locator(".name", { hasText: name }) });

for (const engine of process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"]) {
  test(`${engine}: Skydive's page`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());

    await t.test("only the Mac app's own window has it", async () => {
      const page = await start(browser, desk());
      assert.equal(await page.locator('[data-view="skydive"], #view-skydive').count(), 0, "a browser's tab has no button and no page");
      assert.ok((await page.locator("#nav button[data-view]").count()) >= 8, "the other pages are there");
      assert.deepEqual(page.errors, []);
      await page.context().close();

      const off = await start(browser, desk({ skydive: true, featuresOff: ["skydive"] }));
      assert.equal(await off.locator('#nav [data-view="skydive"]').isVisible(), false, "switched off in Plugins, it goes");
      assert.deepEqual(off.errors, []);
      await off.context().close();
    });

    await t.test("a switch until it is on, and as it was again after", async () => {
      const d = desk({ skydive: true });
      const page = await start(browser, d);
      await page.locator('#nav [data-view="skydive"]').click();
      await page.waitForSelector("#skyPage .row.pref");
      assert.deepEqual(await names(page), ["Let ChatGPT use this Mac"]);
      assert.match(await page.locator("#skyPage .usage-note").textContent(), /what you type is masked\. The screen and your voice aren't/);
      assert.deepEqual(d.asked, [], "off, the engine isn't started to look");
      const sw = page.getByRole("switch", { name: "Let ChatGPT use this Mac" });
      await sw.click();
      await until("on", async () => (await names(page)).length > 1);
      assert.equal(await sw.getAttribute("aria-checked"), "true");
      assert.deepEqual(await names(page), ["Let ChatGPT use this Mac", "Skydive's window", "Model", "Model speed", "Action speed", "What it should always know", "Where it saves files", "Let it see Skydive's window", "Remember earlier sessions", "Diagnostic file"]);
      assert.equal(await page.locator("#skyPage details").evaluate((x) => x.open), false, "the seldom set are folded away");
      assert.deepEqual(d.did(), ['{"on":true}']);
      await sw.click();
      await until("off", async () => (await names(page)).length === 1);
      // refused, the switch goes back to what is so
      d.refuse = "no";
      await sw.click();
      await until("the switch is back", async () => (await sw.getAttribute("aria-checked")) === "false" && (await page.locator("#status").textContent()) === "no");
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("what macOS has to allow, until it does", async () => {
      const d = desk({ skydive: true });
      d.on = true;
      d.view.grants = [2, 1, 2];
      const page = await start(browser, d);
      await openPage(page);
      const need = page.locator("#skyPage .sky-needs .row.pref");
      assert.deepEqual(await need.locator(".name").allTextContents(), ["See this Mac's screen"], "what is allowed isn't listed, nor a microphone never asked for");
      const notes = page.locator("#skyPage .usage-note");
      assert.match((await notes.allTextContents()).join("|"), /what magpie starts, such as agents, can do it too/, "said before it is allowed");
      await need.getByRole("button", { name: "Let macOS ask" }).click();
      // macOS asks once: from then on it is System Settings
      await need.getByRole("button", { name: "Open System Settings to allow" }).click();
      await until("both asks", () => d.did().length === 2);
      assert.deepEqual(d.did(), ['{"do":"ask","which":0}', '{"do":"pane","which":0}']);
      const looks = d.asked.length;
      await until("it looks again by itself", () => d.asked.length > looks + 1);
      d.set({ grants: [1, 1, 0] });
      await until("a microphone refused", async () => (await need.locator(".name").allTextContents()).join() === "Hear you talk");
      d.prefs = { by: "claude/opus" };
      d.set({ grants: [2, 1, 0] });
      await until("another model hears too", async () => (await need.locator(".name").allTextContents()).join() === "See this Mac's screen,Hear you talk");
      d.set({ grants: [1, 1, 1] });
      await until("nothing left to allow", async () => (await need.count()) === 0);
      assert.equal(await notes.count(), 1);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("an engine that is an app of its own, and what magpie was allowed before it", async () => {
      const d = desk({ skydive: true });
      Object.assign(d, { on: true, own: true, old: true });
      d.view.grants = [0, 1, 2];
      const page = await start(browser, d);
      await openPage(page);
      const notes = page.locator("#skyPage .usage-note"), old = page.locator("#skyPage .sky-old");
      const said = (await notes.allTextContents()).join("|");
      assert.match(said, /System Settings lists it as "magpie Skydive"/);
      assert.doesNotMatch(said, /macOS gives this to magpie/, "it isn't magpie that is allowed");
      assert.equal(await old.count(), 0, "not before Skydive has its own");
      d.set({ grants: [1, 1, 0] });
      await until("the old permission is said", async () => (await old.count()) === 1);
      const above = (l) => l.evaluate((n) => n.getBoundingClientRect().top - n.previousElementSibling.getBoundingClientRect().bottom);
      assert.ok(await above(old) >= 10, "a card apart from what is above it");
      d.refuse = "tccutil: no";
      const back = old.getByRole("button", { name: "Take it back" });
      await back.click();
      await until("a refusal is said", async () => (await page.locator("#status").textContent()) === "tccutil: no");
      assert.equal(await back.isEnabled(), true, "and it can be tried again");
      d.refuse = "";
      await back.click();
      await until("it is gone", async () => (await old.count()) === 0);
      assert.deepEqual(d.did(), ['{"do":"giveback"}', '{"do":"giveback"}']);
      assert.deepEqual(page.errors, []);
      await page.context().close();

      // off, it is said as well: nothing there needs the permission
      const off = desk({ skydive: true });
      Object.assign(off, { own: true, old: true });
      const p = await start(browser, off);
      await openPage(p);
      assert.deepEqual(await names(p), ["Let ChatGPT use this Mac", "magpie still has the old permission"]);
      assert.ok(await above(p.locator("#skyPage .sky-old")) >= 10, "a card apart there too");
      assert.deepEqual(p.errors, []);
      await p.context().close();
    });

    await t.test("each choice is kept", async () => {
      const d = desk({ skydive: true });
      d.on = true;
      const page = await start(browser, d);
      await openPage(page);
      const sent = async (what, want) => { await until(what, () => d.did().at(-1) === JSON.stringify(want)); };

      const key = page.locator("#skyPage .key-rec");
      const shown = await key.textContent();
      await key.click();
      await until("it listens", async () => (await key.textContent()) === "Type shortcut");
      const before = d.did().length;
      await page.keyboard.press("Escape");
      await until("as it was", async () => (await key.textContent()) === shown);
      await key.click();
      await until("it listens again", async () => (await key.textContent()) === "Type shortcut");
      await page.keyboard.press("j"); // no modifier: not a shortcut
      assert.equal(d.did().length, before, "nothing sent yet");
      await page.keyboard.press("Control+Shift+KeyK");
      await sent("the shortcut", { shortcut: "Ctrl+Shift+K" });
      await until("it shows", async () => /K$/.test(await key.textContent()));
      await page.locator("#skyPage .sky-key .key-clear").click();
      await sent("no shortcut", { shortcut: "none" });
      await until("none to show", async () => (await key.textContent()) === "Record shortcut");
      await row(page, "Skydive's window").getByRole("button", { name: "Open" }).click();
      await sent("the window", { do: "show" });

      await page.locator('#skyPage [data-seg="fastest"]').click();
      await sent("the model", { model: "fastest" });
      await page.locator('#skyPage [data-seg="default"]').click();
      await sent("the usual model", { model: "" });
      await page.locator('#skyPage [data-seg="deliberate"]').click();
      await sent("the speed", { speed: "deliberate" });
      assert.equal(await page.locator('#skyPage [data-seg="deliberate"]').getAttribute("aria-pressed"), "true");

      assert.equal(await page.locator('#skyPage [data-at="display"]').count(), 0, "one display: nothing to choose");
      d.set({ displays: [{ id: 1, name: "", main: true }, { id: 7, name: "Studio" }] });
      await page.locator('#skyPage [data-at="display"]').click();
      const opts = page.locator("#protoMenu button, .proto-menu button");
      await until("the menu", async () => (await opts.count()) === 3);
      assert.deepEqual((await opts.allTextContents()).map((x) => x.trim()), ["All displays", "Display 1", "Studio"]);
      await opts.nth(2).click();
      await sent("the display", { display: 7 });

      await page.locator("#skyPage details > summary").click();
      const say = page.locator("#skyPage .sky-say");
      await say.fill("Be brief");
      d.set({ used: 3 }); // news while it is written doesn't take it away
      await new Promise((ok) => setTimeout(ok, 150));
      assert.equal(await say.inputValue(), "Be brief");
      await say.blur();
      await sent("what it should know", { instructions: "Be brief" });
      await page.locator('#skyPage [data-at="folder"]').click();
      await sent("the picker", { chooseFolder: true });
      await until("the folder", async () => (await page.locator("#skyPage .sky-path").textContent().catch(() => "")) === "/Users/me/Desktop/From Skydive");
      await page.locator('#skyPage [data-at="nofolder"]').click();
      await sent("no folder", { folder: "" });
      await page.getByRole("switch", { name: "Let it see Skydive's window" }).click();
      await sent("its own window", { seeComposer: true });
      assert.equal(await page.locator("#skyPage details").evaluate((x) => x.open), true, "the fold stays open");

      // one refused: said, and the page shows what is kept
      d.refuse = "The quick panel already uses this shortcut";
      await page.locator('#skyPage [data-seg="fast"]').click();
      await until("refused", async () => (await page.locator("#status").textContent()) === d.refuse);
      await until("the kept one shows", async () => (await page.locator('#skyPage [data-seg="deliberate"]').getAttribute("aria-pressed")) === "true");
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("diagnostics are saved, and it says where", async () => {
      const d = desk({ skydive: true });
      d.on = true;
      const page = await start(browser, d);
      await openPage(page);
      const save = page.locator('#skyPage [data-at="diagnostics"]');
      assert.equal(await save.isVisible(), false, "folded away");
      await page.locator("#skyPage details > summary").click();
      let done;
      d.saving = new Promise((ok) => { done = ok; });
      await save.click();
      await until("asked", async () => d.saved === 1);
      await save.click({ force: true }).catch(() => {});
      done();
      await page.getByText("Saved to ~/Downloads/skydive-diagnostics-20270304-235958.txt").first().waitFor();
      assert.equal(d.saved, 1, "a second press while it is saved makes no second file");
      await until("may be pressed again", async () => save.isEnabled());
      d.refuse = "the disk is full";
      await save.click();
      await page.getByText("the disk is full").first().waitFor();
      await until("and again after it failed", async () => save.isEnabled());
      await page.context().close();
    });

    await t.test("what it remembers: off, forgotten, and not at all", async () => {
      const d = desk({ skydive: true });
      d.on = true;
      const page = await start(browser, d);
      await openPage(page);
      await page.locator("#skyPage details > summary").click();
      const past = row(page, "Remember earlier sessions"), sw = past.getByRole("switch"), forget = page.locator('#skyPage [data-at="forget"]');
      assert.equal(await sw.getAttribute("aria-checked"), "true", "it comes on");
      assert.equal(await forget.count(), 0, "nothing to forget yet");
      await sw.click();
      await until("off", async () => d.did().at(-1) === JSON.stringify({ noMemory: true }));
      await sw.click();
      await until("on again", async () => d.did().at(-1) === JSON.stringify({ noMemory: false }));

      d.kept = true;
      d.set({ used: 4 });
      await forget.click();
      await page.locator("dialog.action-confirm .bar button").first().click();
      await page.waitForSelector("dialog.action-confirm", { state: "detached" });
      assert.equal(d.forgot, 0, "cancelled");
      await forget.click();
      await page.locator("dialog.action-confirm .danger-fill").click();
      await until("forgotten", async () => d.forgot === 1 && await forget.count() === 0);

      d.wordsOff = true;
      d.set({ used: 5 });
      await until("no words are kept", async () => /Show request content is off/.test(await past.textContent()));
      assert.equal(await sw.getAttribute("aria-checked"), "false");
      assert.equal(await sw.isDisabled(), true);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("the ChatGPT account, where there is more than one", async () => {
      const d = desk({ skydive: true });
      d.on = true;
      const work = { id: "a1", user: "me@example.com", name: "Work", plan: "pro" }, home = { id: "b2", user: "home@example.com", name: "home@example.com", plan: "plus" };
      d.accounts = [work];
      const page = await start(browser, d);
      await openPage(page);
      const pick = page.locator('#skyPage [data-at="account"]'), opts = page.locator("#protoMenu button, .proto-menu button");
      const menu = async (n) => { await pick.click(); await until("the menu", async () => (await opts.count()) === n); return (await opts.allTextContents()).map((x) => x.trim()); };
      assert.equal(await pick.count(), 0, "one account: nothing to choose");
      d.accounts = [work, home];
      d.set({}); // the other is signed in while the page is open
      await until("the row", async () => (await pick.count()) === 1);
      assert.equal((await pick.textContent()).trim(), "Automatic");
      assert.deepEqual(await menu(3), ["Automatic", "Work · Pro", "home@example.com · Plus"]);
      await opts.nth(2).click();
      await until("the account", () => d.did().at(-1) === '{"account":"b2"}');
      await until("it shows", async () => (await pick.textContent()).trim() === "home@example.com · Plus");
      // signed out since, it is still what is chosen, and can be given up
      d.accounts = [work];
      d.set({});
      await until("it is gone", async () => (await pick.textContent()).trim() === "An account that isn't signed in");
      assert.deepEqual(await menu(3), ["Automatic", "Work · Pro", "An account that isn't signed in"]);
      await opts.nth(0).click();
      await until("any account", () => d.did().at(-1) === '{"account":""}');
      await until("nothing to choose again", async () => (await pick.count()) === 0);
      // Hide accounts hides it here too
      d.accounts = [work, home];
      d.prefs = { account: "b2" };
      await page.evaluate(() => localStorage.setItem("magpie.maskEmails", "1"));
      await page.reload();
      await page.waitForSelector("#nav button.on");
      await openPage(page);
      await until("the account is hidden", async () => !/home@example/.test(await pick.textContent()) && /Plus/.test(await pick.textContent()));
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("another model works the screen in ChatGPT's place", async () => {
      const d = desk({ skydive: true });
      d.on = true;
      d.models = [
        { id: "claude/opus", name: "Claude Opus", provider: "claude", providerName: "Claude", icon: "claude" },
        { id: "gemini/flash", name: "Gemini Flash", provider: "gemini", providerName: "Gemini", icon: "gemini" },
      ];
      d.accounts = [{ id: "a", user: "a@example.com", name: "a", plan: "pro" }, { id: "b", user: "b@example.com", name: "b", plan: "plus" }];
      const page = await start(browser, d, { locale: "ja-JP" });
      await openPage(page);
      const pick = page.locator('#skyPage [data-at="by"]'), pop = page.locator("#pop.model-picker:not([hidden])");
      assert.equal((await pick.textContent()).trim(), "ChatGPT");
      await until("the models are read", () => d.listed === 1);
      const before = await names(page);
      assert.ok(before.includes("Model speed") && before.includes("ChatGPT account"));
      const offered = () => pop.locator("#list li[data-i] .option-words > .v").allTextContents();
      await pick.click();
      await pop.waitFor();
      await until("the models", async () => (await offered()).length === 3);
      assert.deepEqual((await offered()).map((s) => s.trim()).sort(), ["ChatGPT", "Claude Opus", "Gemini Flash"]);
      await pop.locator("#list li[data-i]", { hasText: "Claude Opus" }).click();
      await until("it is chosen", () => d.did().at(-1) === '{"by":"claude/opus"}');
      await until("the page is the model's", async () => (await names(page))[0] === "Let Claude Opus use this Mac");
      assert.equal((await pick.textContent()).trim(), "Claude Opus");
      // its logo is the button's own size, not the bigger one of a row's
      const logo = await pick.evaluate((b) => {
        const box = b.getBoundingClientRect(), r = b.querySelector(".ic").getBoundingClientRect();
        return { size: [r.width, r.height], over: r.top - box.top, under: box.bottom - r.bottom };
      });
      assert.deepEqual(logo.size, [14, 14]);
      assert.ok(logo.over >= 4 && logo.under >= 4, `clear of the button's edges: ${JSON.stringify(logo)}`);
      // what is ChatGPT's alone isn't offered with it
      assert.deepEqual(await names(page), ["Let Claude Opus use this Mac", "Skydive's window", "Model", "Action speed", "What it should always know", "The language you speak", "Where it saves files", "Let it see Skydive's window", "Remember earlier sessions", "Diagnostic file"]);
      assert.match(await row(page, "Let Claude Opus use this Mac").locator(".sub").textContent(), /Each step sends it a picture of the screen/);
      assert.equal(await row(page, "Let Claude Opus use this Mac").getByRole("switch", { name: "Let Claude Opus use this Mac" }).getAttribute("aria-checked"), "true");
      assert.ok(!/ChatGPT/.test(await page.locator("#skyPage").textContent()), "nothing of the page speaks of ChatGPT");
      // the language spoken to it: heard by itself, or one of a list that
      // starts with the user's own
      await page.locator("#skyPage details > summary").click();
      const speaks = page.locator('#skyPage [data-at="language"]'), langs = page.locator(".proto-menu .pm-item");
      assert.equal((await speaks.textContent()).trim(), "Automatic");
      await speaks.click();
      await langs.first().waitFor();
      const all = (await langs.locator(".pm-name").allTextContents());
      assert.deepEqual(all.slice(0, 4), ["Automatic", "English", "Japanese", "Arabic"]);
      assert.equal(all.at(-1), "Vietnamese");
      assert.equal(new Set(all).size, 29);
      await langs.filter({ hasText: "Chinese" }).click();
      await until("the language is kept", () => d.did().at(-1) === '{"language":"zh"}');
      assert.equal((await speaks.textContent()).trim(), "Chinese");
      await speaks.click();
      await langs.filter({ hasText: "Automatic" }).click();
      await until("automatic again", () => d.did().at(-1) === '{"language":""}');
      // the pictures it is given are masked as every image is, or aren't
      const note = () => page.locator("#skyPage .usage-note").last().textContent();
      assert.equal(await note(), "With masking on, what you type is masked. The pictures of the screen and your voice aren't.");
      d.readsPictures = true;
      d.set({});
      await until("the pictures are masked", async () => await note() === "With masking on, private text is masked in what you type and in the pictures of the screen. Your voice isn't.");
      await pick.click();
      await pop.waitFor();
      await pop.locator("#list li[data-i]", { hasText: "ChatGPT" }).click();
      await until("ChatGPT again", () => d.did().at(-1) === '{"by":""}');
      await until("its own rows are back", async () => JSON.stringify(await names(page)) === JSON.stringify(before));
      assert.equal(d.listed, 1, "the models are read once");
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("left, it asks nothing more", async () => {
      const d = desk({ skydive: true });
      d.on = true;
      const page = await start(browser, d);
      await openPage(page);
      await until("it waits for news", () => d.reads === 2);
      await page.locator('#nav [data-view="usage"]').click();
      d.set({ used: 9 });
      await new Promise((ok) => setTimeout(ok, 700));
      assert.equal(d.reads, 2);
      await openPage(page);
      await until("back, it reads again", () => d.reads > 2);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const by of ["", "group/fast"]) await t.test(`${lang}${by && ", another model"}: nothing is cut off`, async () => {
      for (const width of [420, 1000, 1920]) {
        const d = desk({ skydive: true, lang });
        d.byName = "Some Vendor's Model 4.5 Flash Preview";
        d.readsPictures = !!by && width === 420;
        d.kept = true;
        d.wordsOff = width === 1920;
        d.on = true;
        d.view.grants = by ? [2, 0, 0] : [1, 1, 0];
        d.own = d.old = !by || undefined;
        d.view.displays = [{ id: 1, name: "", main: true }, { id: 7, name: "" }];
        d.prefs = { folder: "/Users/me/Documents/A rather long folder/and one more in it/Skydive", account: "gone", by, language: width === 420 ? "zh" : "" };
        d.accounts = [{ id: "a", user: "me@example.com", name: "me@example.com", plan: "pro" }];
        const page = await start(browser, d, { viewport: { width, height: 900 }, colorScheme: "light" });
        await openPage(page);
        await page.locator("#skyPage details > summary").click();
        const bad = await page.evaluate(() => {
          const out = [], box = document.querySelector("#skyPage").getBoundingClientRect();
          for (const x of document.querySelectorAll("#skyPage *")) {
            const r = x.getBoundingClientRect();
            if (r.width && (r.right > box.right + 1 || r.left < box.left - 1)) out.push(`${x.className || x.tagName} ${Math.round(r.right - box.right)}`);
          }
          for (const x of document.querySelectorAll("#skyPage button, #skyPage .name, #skyPage .sub")) if (x.scrollWidth > x.clientWidth + 1 && x.clientWidth) out.push(`${x.textContent}: ${x.scrollWidth} in ${x.clientWidth}`);
          const field = document.querySelector("#skyPage .sky-say"), under = field.previousElementSibling.lastElementChild;
          const gap = field.getBoundingClientRect().top - under.getBoundingClientRect().bottom;
          if (gap < 2 || gap > 20) out.push(`the instructions are ${Math.round(gap)}px under their name`);
          return out;
        });
        assert.deepEqual(bad, [], `at ${width}`);
        if (lang !== "en") {
          const said = await page.$$eval("#skyPage .name, #skyPage .sub, #skyPage .label, #skyPage button, #skyPage .usage-note", (all) => all.map((x) => x.textContent.trim()).filter(Boolean));
          const english = new Set(Object.keys(I18N[lang]).filter((k) => I18N[lang][k] !== k));
          assert.deepEqual(said.filter((x) => english.has(x)), [], "all of it is translated");
        }
        if (width === 1920) {
          const wide = (v) => page.evaluate((v) => { const e = document.querySelector(`#view-${v}`), cs = getComputedStyle(e); return Math.round(e.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight)); }, v);
          const mine = await wide("skydive");
          await page.locator('#nav [data-view="agents"]').click();
          assert.equal(mine, await wide("agents"), "as wide as the other pages");
          await openPage(page);
        }
        if (process.env.SHOTS && width < 1920) {
          for (const theme of ["light", "dark"]) {
            await page.evaluate((x) => { document.documentElement.dataset.theme = x; }, theme);
            await page.screenshot({ path: path.join(process.env.SHOTS, `page-${engine}-${lang}-${width}-${theme}${by && "-by"}.png`) });
          }
        }
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
    });
  });
}
