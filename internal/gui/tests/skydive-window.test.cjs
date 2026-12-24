// Skydive's own window (plugins/skydive/window.html): what is typed goes to
// the session, the line under it says where that is, and the window is as
// tall as its page, in every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css" };

// appearance.go's lookCSS for two accents and more contrast, as it draws them:
// the rules' selectors and the tokens this window has
const grounds = (vars) => (theme) => {
  const other = theme === "dark" ? "light" : "dark", all = (sel, v) => `@media (prefers-color-scheme: ${theme}){html:not(.omarchy):root:not([data-theme="${other}"])${sel}{${v}}}\nhtml:not(.omarchy):root[data-theme="${theme}"]${sel}{${v}}\n`;
  return (theme === "light" ? `html:not(.omarchy):root{${vars.light}}\n` : all("", vars.dark)) + all(" body.panel", vars[theme + "Panel"]);
};
const drawn = (vars) => ["light", "dark"].map(grounds(vars)).join("");
const LOOKS = {
  "": "",
  teal: drawn({ light: "--accent:#0d9488;--accent-fg:#ffffff", dark: "--accent:#2dd4bf;--accent-fg:#04211e", lightPanel: "--bg:#eff4f6;--pill-hover:#f1f6f8", darkPanel: "--bg:#151d21;--pill:#283036;--pill-hover:#323a42" }),
  rose: drawn({ light: "--accent:#be123c;--accent-fg:#ffffff", dark: "--accent:#fda4af;--accent-fg:#2a0a10", lightPanel: "--bg:#f7f0f3;--pill-hover:#f9f2f5", darkPanel: "--bg:#221a1f;--pill:#352d35;--pill-hover:#3f3741" }),
  more: ["light", "dark"].map((theme) => `html:not(.omarchy):root:not([data-theme="${theme === "dark" ? "light" : "dark"}"]), html:not(.omarchy):root[data-theme="${theme}"] body.panel{--muted:${theme === "dark" ? "#bdbdc5" : "#55555d"};--line:${theme === "dark" ? "#77777f" : "#84848e"}}`).join("\n"),
};

// desk plays magpie's side: view is changed by a test, and a read waits for
// that as the app's does.
function desk(boot = {}) {
  let wake = [];
  const d = {
    seq: 1, asked: [], typed: [], refuse: "", available: true, tall: 0, prefs: {}, byName: undefined, sheets: 0,
    look: { theme: "light", key: "", still: false, lang: "en", ...boot },
    view: { state: "idle", used: -1, grants: [1, 1, 2] },
    set(v) { d.view = { ...d.view, ...v }; d.seq++; wake.splice(0).forEach((f) => f()); },
    state: () => (d.available ? { available: true, on: true, shown: true, shortcut: "Ctrl+Space", prefs: d.prefs, byName: d.byName, look: d.look, view: { ...d.view, seq: d.seq } } : { available: false }),
    // the asks but for the reads of the permissions, the window's height and
    // the connecting ahead
    did: () => d.asked.filter((a) => !["status", "fit", "ahead"].includes(a.do)).map(({ do: what, stay, ...rest }) => [what, ...Object.values(rest)].join(":") + (stay ? "+stay" : "")),
    async route(route) {
      const req = route.request(), url = new URL(req.url());
      if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang: "en", theme: "light", ...boot, look: d.look.key })};` + (d.look.key ? `(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(LOOKS[d.look.key])};document.head.appendChild(e)})();` : "") });
      if (url.pathname === "/api/appearance/css") {
        d.sheets++;
        if (d.lost) { d.lost--; return route.fulfill({ status: 500, json: { error: "lost" } }); }
        return route.fulfill({ json: { css: LOOKS[d.look.key], key: d.look.key } });
      }
      if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
      if (url.pathname.startsWith("/api/skydive")) {
        assert.ok(req.headers()["x-magpie-skydive"], "every request says it is magpie's own page's");
        if (req.method() === "POST") {
          const a = req.postDataJSON();
          d.asked.push(a);
          if (a.do === "fit") d.tall = a.height;
          if (url.pathname === "/api/skydive/prefs") {
            if (d.refuse) return route.fulfill({ status: 400, json: { error: d.refuse } });
            d.prefs = { ...d.prefs, ...a, ...(a.display && { knowsAll: true }) };
            d.seq++;
          }
          if (d.refuse && a.do === "text") return route.fulfill({ status: 400, json: { error: d.refuse } });
          return route.fulfill({ json: d.state() });
        }
        if (url.pathname === "/api/skydive/typed") return route.fulfill({ json: { typed: d.typed } });
        if (url.searchParams.get("seen") === String(d.seq)) await new Promise((ok) => wake.push(ok));
        return route.fulfill({ json: d.state() }).catch(() => {});
      }
      const file = path.join(assets, url.pathname);
      await route.fulfill({ body: await fs.readFile(file), contentType: types[path.extname(file)] });
    },
  };
  return d;
}

async function open(browser, d, opts = {}) {
  const context = await browser.newContext({ viewport: { width: 440, height: 400 }, ...opts });
  const page = await context.newPage();
  page.errors = [];
  page.on("pageerror", (e) => page.errors.push(e.message));
  await page.route("**/*", d.route);
  await page.goto("http://magpie.test/plugins/skydive/window.html");
  await page.waitForFunction(() => document.getElementById("text").placeholder);
  await until(() => d.tall);
  return page;
}

async function until(ok, what = "") {
  for (let i = 0; i < 400; i++) {
    if (await ok()) return;
    await new Promise((f) => setTimeout(f, 25));
  }
  assert.fail("never: " + (what || ok));
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Skydive's window", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const said = (page, s) => until(async () => (await page.locator("#say").textContent()) === s && await page.locator("#line").isVisible(), s);

    await t.test("words typed start a session and are given up on Return", async () => {
      const d = desk(), page = await open(browser, d);
      const text = page.locator("#text");
      assert.equal(await page.evaluate(() => document.activeElement.id), "text", "the keyboard is in the field");
      assert.equal(await page.locator("#line").isVisible(), false, "nothing to say of no session");
      assert.equal(await page.locator("#go").isDisabled(), true);
      assert.equal(d.tall, 52, "the height the app opens it with");
      await page.keyboard.press("Enter");
      await text.fill("  Open Notes ");
      // the Return that ends a word in an input method sends nothing
      await text.evaluate((e) => e.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", isComposing: true, bubbles: true, cancelable: true })));
      await page.keyboard.press("Shift+Enter");
      assert.deepEqual(d.did(), []);
      await until(() => d.tall > 60, "taller for a second line");
      d.view = { ...d.view, state: "connecting" };
      d.seq++;
      await page.keyboard.press("Enter");
      await until(() => d.did().length);
      assert.deepEqual(d.did(), ["text:Open Notes"], "and the keyboard goes back");
      await said(page, "Connecting to ChatGPT…");
      assert.equal(await text.inputValue(), "");
      d.set({ state: "working", label: "" });
      await said(page, "Working on it…");
      d.set({ label: "Opening Notes" });
      await said(page, "Opening Notes");
      // Stop, or Send with words in the field
      assert.match(await page.locator("#go").getAttribute("aria-label"), /^Stop this task/);
      await text.fill("faster");
      assert.match(await page.locator("#go").getAttribute("aria-label"), /^Give it to Skydive/);
      await page.locator("#go").click();
      await until(() => d.did().length === 2);
      await page.locator("#go").click();
      await until(() => d.did().length === 3);
      assert.deepEqual(d.did().slice(1), ["text:faster", "stop"]);
      d.set({ state: "paused", reason: "stopped" });
      await said(page, "Stopped. What should it do instead?");
      await text.press("Enter");
      await until(() => d.did().length === 4);
      d.set({ state: "ready", reason: "" });
      await said(page, "Ready for the next task");
      await page.keyboard.press("Escape");
      await page.locator("#end").click();
      await until(() => d.did().length === 5);
      assert.deepEqual(d.did().slice(3), ["resume", "end"], "Escape hides no window with a session on");
      d.set({ state: "ended", reason: "" });
      await until(async () => !(await page.locator("#line").isVisible()));
      await until(() => d.tall === 52, "small again");
      await text.press("Escape");
      await until(() => d.did().at(-1) === "hide");
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("the session connects while the words are typed", async () => {
      const d = desk(), page = await open(browser, d);
      const text = page.locator("#text"), aheads = () => d.asked.filter((a) => a.do === "ahead").length;
      await text.fill("  ");
      assert.equal(aheads(), 0, "nothing is typed yet");
      await text.fill("");
      await text.pressSequentially("Open Notes");
      await until(aheads);
      await text.pressSequentially(" and write");
      assert.equal(aheads(), 1, "once for all of it");
      // long after, that one is gone
      await page.evaluate(() => { const was = Date.now; Date.now = () => was() + 31e3; });
      await text.pressSequentially("!");
      await until(() => aheads() === 2);
      assert.equal(await text.inputValue(), "Open Notes and write!");
      // with a session on there is nothing to connect
      d.set({ state: "ready" });
      await said(page, "Ready for the next task");
      await page.evaluate(() => { const was = Date.now; Date.now = () => was() + 31e3; });
      await text.pressSequentially("?");
      await page.waitForTimeout(100);
      assert.equal(aheads(), 2);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("the arrows bring back what was typed before", async () => {
      const d = desk(), page = await open(browser, d);
      const text = page.locator("#text");
      const has = (want, why) => until(async () => (await text.inputValue()) === want, why || want);
      const caret = (at) => text.evaluate((el, at) => el.setSelectionRange(at, at), at);
      await text.press("ArrowUp");
      await page.waitForTimeout(100);
      assert.equal(await text.inputValue(), "", "nothing was typed before");
      d.typed = ["Close it", "Open Notes\nand write a line", "Mute the sound"];
      await text.press("ArrowUp");
      await has("Close it");
      await until(() => d.asked.some((a) => a.do === "ahead"), "it connects, as for words typed");
      await text.press("ArrowUp");
      await has("Open Notes\nand write a line");
      assert.ok(await text.evaluate((el) => el.clientHeight > 40 && el.selectionStart === el.value.length), "all of it shows, the caret after it");
      await text.press("ArrowUp");
      await has("Mute the sound");
      await text.press("ArrowUp"); // the oldest
      await text.press("ArrowDown");
      await has("Open Notes\nand write a line");
      await text.press("ArrowDown");
      await text.press("ArrowDown");
      await has("");
      // two at once, before the first is answered
      await text.evaluate((el) => { for (let i = 0; i < 2; i++) el.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true, cancelable: true })); });
      await has("Open Notes\nand write a line");
      // changed, it is words of its own: the arrows move within it
      await text.press("End");
      await page.keyboard.type("!");
      await text.press("ArrowUp");
      await text.press("ArrowDown");
      await page.waitForTimeout(100);
      await has("Open Notes\nand write a line!");
      // from its beginning they go back again, and it isn't lost
      await caret(0);
      await text.press("ArrowUp");
      await has("Close it");
      await text.press("ArrowDown");
      await has("Open Notes\nand write a line!");
      // with a key held, or a part selected, they are the field's own
      await caret(0);
      await text.press("Shift+ArrowUp");
      await text.press("Alt+ArrowUp");
      await text.evaluate((el) => el.setSelectionRange(0, 4));
      await text.press("ArrowUp");
      await page.waitForTimeout(100);
      await has("Open Notes\nand write a line!");
      // one brought back is sent as any other
      await caret(0);
      await text.press("ArrowUp");
      await has("Close it");
      await text.press("Enter");
      await until(() => d.did().length);
      assert.deepEqual(d.did(), ["text:Close it"]);
      assert.equal(await text.inputValue(), "");
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("what was refused stays said while the permissions are looked at", async () => {
      const d = desk();
      d.view = { ...d.view, grants: [0, 1, 2] };
      const page = await open(browser, d);
      const looked = () => d.asked.filter((a) => a.do === "status").length;
      await page.locator("#text").fill("é".repeat(4097));
      await page.locator("#text").press("Enter");
      await said(page, "This is too long for one message. Send it in parts.");
      const n = looked();
      await until(() => looked() > n + 1); // the first one's answer is drawn by the second
      await said(page, "This is too long for one message. Send it in parts.");
      await page.context().close();
    });

    await t.test("words that were refused come back", async () => {
      const d = desk(), page = await open(browser, d);
      const text = page.locator("#text");
      await text.fill("é".repeat(4097));
      await text.press("Enter");
      await said(page, "This is too long for one message. Send it in parts.");
      assert.deepEqual(d.did(), []);
      d.refuse = "no engine";
      await text.fill("one");
      await text.press("Enter");
      await said(page, "no engine");
      assert.equal(await text.inputValue(), "one");
      // a session that never began
      d.refuse = "";
      d.view = { ...d.view, state: "connecting" };
      d.seq++;
      await text.press("Enter");
      await said(page, "Connecting to ChatGPT…");
      d.set({ state: "ended", reason: "refused", error: "HTTP 403: no Skydive" });
      await said(page, "ChatGPT didn't open a session: this account's plan or region may not have Skydive");
      assert.equal(await text.inputValue(), "one");
      assert.equal(await page.locator("#say").getAttribute("title"), "HTTP 403: no Skydive");
      for (const [v, s] of [
        [{ reason: "refused", error: "HTTP 404: x" }, "Skydive needs a ChatGPT account. Sign one in on magpie's Providers page."],
        [{ reason: "refused", error: 'HTTP 404: X-Magpie-Account: no account "gone" serves this model' }, "The ChatGPT account chosen for Skydive can't be used for now. Choose another on magpie's Skydive page."],
        [{ reason: "refused", error: "HTTP 429: X-Magpie-Account: a@example.com rests until 2026-12-24T01:00:00Z (quota); no other account is tried in its place" }, "The ChatGPT account chosen for Skydive can't be used for now. Choose another on magpie's Skydive page."],
        [{ reason: "refused", error: "HTTP 500: broken" }, "The session ended: HTTP 500: broken"],
        [{ reason: "usage", error: "x" }, "Your ChatGPT allowance is used up for now"],
        [{ reason: "idle", error: "" }, "Ended, as nothing was asked for a while"],
        [{ reason: "away", error: "" }, "Ended, as this Mac was locked or went to sleep"],
        [{ reason: "crashed", error: "x" }, "Skydive stopped by itself. Ask again to start it."],
        [{ reason: "connection", error: "x" }, "The connection to ChatGPT was lost. Skydive needs UDP port 3478 or TCP port 443."],
        [{ reason: "hangup", error: "" }, "ChatGPT ended this session"],
      ]) {
        d.set(v);
        await said(page, s);
      }
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("another model than ChatGPT's", async () => {
      const d = desk();
      d.prefs = { by: "claude/opus" };
      d.byName = "Claude Opus";
      const page = await open(browser, d), text = page.locator("#text");
      assert.equal(await text.getAttribute("placeholder"), "What should Claude Opus do?");
      await page.keyboard.press("Meta+d");
      await text.fill("Open Notes");
      await text.press("Enter");
      await until(() => d.did().length > 1);
      assert.deepEqual(d.did(), ["voice:true", "text:Open Notes"]);
      d.set({ state: "connecting" });
      await said(page, "Connecting…");
      d.set({ state: "working", label: "Clicking Notes" });
      await said(page, "Clicking Notes");
      // what it says when it is done, however long, and nothing said
      const long = "I opened Notes and wrote the list you asked for, but the second item was there already, so I left it as it was. ".repeat(3).trim();
      d.set({ state: "ready", label: long });
      await said(page, long);
      await until(() => page.evaluate(() => { const s = document.getElementById("say"); return s.scrollWidth <= s.clientWidth + 1 && s.getBoundingClientRect().bottom <= document.getElementById("sky").getBoundingClientRect().bottom + 1; }), "all of it can be read");
      // it is talked to as ChatGPT is, and what it said stays to be read
      const mic = page.locator("#mic"), dot = page.locator("#dot");
      d.set({ voice: true });
      await until(async () => /\bon\b/.test(await mic.getAttribute("class")));
      await said(page, long);
      assert.match(await dot.getAttribute("class"), /\bhear\b/);
      d.set({ label: "" });
      await said(page, "Listening to you…");
      d.set({ state: "working", label: "“open my notes”" });
      await said(page, "“open my notes”");
      d.set({ state: "ready", label: "", trouble: "unheard", troubleSaid: "HTTP 429: no credit" });
      await said(page, "What you said wasn't understood: no credit");
      d.set({ voice: false, troubleSaid: "" });
      await said(page, "None of your models turns speech into text, so type it here");
      d.set({ trouble: "" });
      await said(page, "Ready for the next task");
      for (const [v, s] of [
        [{ reason: "refused", error: "HTTP 400: This model can't see pictures" }, "This model can't see pictures"],
        [{ reason: "refused", error: "HTTP 403: this key can't use Skydive" }, "this key can't use Skydive"],
        [{ reason: "usage", error: "plan has used its limit" }, "The session ended: plan has used its limit"],
        [{ reason: "connection", error: "no connection in 30 seconds" }, "The session ended: no connection in 30 seconds"],
        [{ reason: "hangup", error: "" }, "The session ended"],
        [{ reason: "closed", error: "" }, "The session ended"],
        [{ reason: "idle", error: "" }, "Ended, as nothing was asked for a while"],
      ]) {
        d.set({ state: "ended", ...v });
        await said(page, s);
      }
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("the microphone moves with the user's voice", async () => {
      const d = desk(), page = await open(browser, d);
      const loud = (l) => page.evaluate((l) => window.skydiveLoud(l), l);
      // the ground behind the microphone: how large and how strong
      const ring = () => page.evaluate(() => { const s = getComputedStyle(document.getElementById("mic"), "::before"); return [s.transform === "none" ? 1 : new DOMMatrix(s.transform).a, +s.opacity]; });
      const near = (size, strength) => until(async () => { const [a, b] = await ring(); return Math.abs(a - size) < .01 && Math.abs(b - strength) < .01; }, `${size}, ${strength}`);
      await loud(1);
      assert.equal((await ring())[1], 0, "nothing while it isn't listened to");
      await loud(0);
      d.set({ state: "ready", voice: true });
      await said(page, "Listening to you…");
      await near(.8, 0);
      await loud(.2);
      await near(.9, .192);
      await loud(1);
      await near(1.3, .24);
      const tall = d.tall, [mic, row] = await page.evaluate(() => ["#mic", ".row"].map((q) => document.querySelector(q).getBoundingClientRect().toJSON()));
      assert.ok(mic.top - mic.height * .15 >= row.top && mic.bottom + mic.height * .15 <= row.bottom, "inside its row at its largest");
      await loud(0);
      await near(.8, 0);
      assert.equal(d.tall, tall, "and moves nothing else");
      await loud(1);
      d.set({ muted: true });
      await said(page, "Your voice is muted");
      await until(async () => (await ring())[1] === 0, "still when muted");
      // put away as the user spoke, and shown again
      d.set({ muted: false });
      await said(page, "Listening to you…");
      await near(1.3, .24);
      await page.evaluate(() => window.skydiveShown());
      await near(.8, 0);
      // Settings' Reduce motion: it is seen, and doesn't move
      d.look = { ...d.look, still: true };
      d.set({});
      await loud(1);
      await near(1, .24);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("voice, a review, the usage pause and drawings", async () => {
      const d = desk(), page = await open(browser, d);
      const mic = page.locator("#mic"), text = page.locator("#text");
      await mic.click();
      d.set({ state: "ready", voice: true });
      await said(page, "Listening to you…");
      await mic.click();
      d.set({ muted: true });
      await said(page, "Your voice is muted");
      await mic.click();
      d.set({ muted: false });
      await said(page, "Listening to you…");
      await text.fill("half a");
      await mic.click();
      await page.keyboard.press("Meta+d");
      await until(() => d.did().length === 5);
      assert.deepEqual(d.did(), ["voice:true", "mute:true", "mute:false", "mute:true+stay", "voice:false+stay"]);
      await text.fill("");
      d.set({ state: "reviewing", label: "Send the message", reviewMs: 4000 });
      await said(page, "Send the message");
      assert.match(await page.locator("#left").textContent(), /^in [34] s$/);
      await until(async () => /^in [12] s$/.test(await page.locator("#left").textContent()), "it counts down");
      await page.locator("#no").click();
      await page.locator("#yes").click();
      await until(() => d.did().length === 7);
      d.set({ state: "working", label: "", reviewMs: 0, checking: true });
      await said(page, "Checking that this is safe…");
      d.set({ checking: false, checked: "blocked" });
      await said(page, "ChatGPT's safety check stopped this");
      d.set({ checkedSaid: "This risks the mailbox." });
      await said(page, "ChatGPT's safety check stopped this: This risks the mailbox.");
      d.set({ checked: "allowed", shows: true, used: 34.6 });
      await said(page, "Working on it…");
      assert.equal(await page.locator("#used").textContent(), "34%");
      await page.locator("#wipe").click();
      d.set({ state: "paused", reason: "usage", used: 51, shows: false, voice: false });
      await said(page, "Half of your allowance is used. Keep going?");
      assert.equal(await page.locator("#wipe").isVisible(), false);
      await page.locator("#yes").click();
      await until(() => d.did().length === 9);
      await page.keyboard.press("Meta+d");
      await until(() => d.did().length === 10);
      assert.deepEqual(d.did().slice(5), ["reject", "approve", "clear", "resume", "voice:true"]);
      d.set({ state: "yielding", reason: "" });
      await said(page, "You have the mouse and keyboard");
      await page.locator("#set").click();
      await page.locator("#away").click();
      await until(() => d.did().length === 12);
      assert.deepEqual(d.did().slice(10), ["page", "hide"]);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    // it was the main display alone until v0.1.7336
    await t.test("it says once that it sees all displays now", async () => {
      const two = [{ id: 7, name: "Built-in", main: true }, { id: 9, name: "Studio" }];
      const tell = (page) => page.locator("#tell").isVisible();
      for (const [name, change, view] of [
        ["one display", {}, { displays: two.slice(0, 1) }],
        ["a display chosen", { display: 9 }, { displays: two }],
        ["told before, or turned on since", { knowsAll: true }, { displays: two }],
        ["macOS doesn't let it see yet", {}, { displays: two, grants: [0, 1, 2] }],
      ]) {
        const d = desk();
        d.prefs = change;
        d.view = { ...d.view, ...view };
        const page = await open(browser, d);
        await page.waitForTimeout(100);
        assert.equal(await tell(page), false, name);
        await page.context().close();
      }
      for (const [button, sent] of [["#all", { knowsAll: true }], ["#one", { display: 7 }]]) {
        const d = desk();
        d.view.displays = two;
        const page = await open(browser, d);
        await until(() => tell(page), "it is said");
        assert.equal(await page.locator("#tell .say").textContent(), "Skydive now sees all your displays, not just the main one");
        await until(() => d.tall > 80, "the window has room for it");
        // it stays until it is answered, whatever goes on
        await page.locator("#text").fill("Open Notes");
        d.set({ state: "working", label: "Opening Notes" });
        await said(page, "Opening Notes");
        assert.equal(await tell(page), true);
        d.refuse = "The disk is full";
        await page.locator(button).click();
        await said(page, "The disk is full");
        assert.equal(await tell(page), true, "an answer that wasn't kept is asked for again");
        d.refuse = "";
        d.asked = [];
        await page.locator(button).click();
        await until(async () => !(await tell(page)), "and it is gone");
        assert.deepEqual(d.asked.filter((a) => !a.do), [sent]);
        assert.equal(await page.locator("#text").inputValue(), "Open Notes", "what is being typed stays");
        assert.equal(await page.evaluate(() => document.activeElement.id), "text", "with the keyboard in it");
        await page.reload();
        await page.waitForFunction(() => document.getElementById("text").placeholder);
        await said(page, "Opening Notes");
        assert.equal(await tell(page), false, "nor is it said again");
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
      // a second display plugged in since is seen as the window is shown
      const d = desk();
      d.view.displays = two.slice(0, 1);
      const page = await open(browser, d);
      await until(() => d.asked.some((a) => a.do === "status"));
      d.asked = [];
      await page.evaluate(() => window.skydiveShown());
      await until(() => d.asked.some((a) => a.do === "status"), "the displays are asked for again");
      d.set({ displays: two });
      await until(() => tell(page));
      await page.context().close();
    });

    await t.test("what macOS has to allow first", async () => {
      const d = desk();
      d.view.grants = [0, 1, 2];
      const page = await open(browser, d), rows = page.locator(".need");
      await until(async () => await rows.count() === 2);
      assert.deepEqual(await rows.locator("span").allTextContents(), ["See this Mac's screen", "Use the mouse and the keyboard"]);
      await page.locator("#text").fill("hello");
      await page.locator("#text").press("Enter");
      const ask = rows.first().locator("button");
      await ask.click();
      await until(async () => (await ask.textContent()) === "Open System Settings to allow");
      await ask.click();
      await until(() => d.did().length === 2);
      assert.deepEqual(d.did(), ["ask:0+stay", "pane:0+stay"], "nothing is sent that can't be done");
      assert.equal(await page.locator("#text").inputValue(), "hello");
      const reads = d.asked.length;
      await until(() => d.asked.slice(reads).some((a) => a.do === "status"), "it is looked at again");
      d.set({ grants: [1, 1, 2] });
      await until(async () => !(await page.locator("#needs").isVisible()));
      d.set({ state: "ready", trouble: "permission", troubleSaid: "microphone", grants: [1, 1, 0] });
      await said(page, "The microphone can't be used");
      await rows.locator("button").click();
      await until(() => d.did().at(-1) === "pane:2+stay");
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    // what the window is drawn in: its ground's red, green and blue, and Send's
    const looks = (page) => page.evaluate(() => {
      const c = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
      const rgb = (v) => { c.clearRect(0, 0, 1, 1); c.fillStyle = v; c.fillRect(0, 0, 1, 1); return [...c.getImageData(0, 0, 1, 1).data]; };
      const of = (e, k) => rgb(getComputedStyle(e)[k]);
      const hex = (e, k) => "#" + of(e, k).slice(0, 3).map((n) => n.toString(16).padStart(2, "0")).join("");
      const go = document.getElementById("go"), was = go.disabled;
      go.disabled = false; go.style.transition = "none";
      const out = { ground: of(document.body, "backgroundColor"), go: hex(go, "backgroundColor"), arrow: hex(go, "color"), text: hex(document.body, "color"), mic: hex(document.getElementById("set"), "color") };
      go.disabled = was;
      return out;
    });
    const near = (got, hex, what) => {
      const want = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
      assert.ok(want.every((n, i) => Math.abs(n - got[i]) <= 2) && got[3] > 225 && got[3] < 250, `${what}: ${got}, not the frosted ${hex}`);
    };

    await t.test("it has magpie's theme and accent", async () => {
      for (const [theme, key, ground, go, arrow] of [
        ["light", "", "#f2f2f5", "#4f46e5", "#ffffff"], ["dark", "", "#1b1c20", "#a5b4fc", "#14142a"],
        ["light", "teal", "#eff4f6", "#0d9488", "#ffffff"], ["dark", "teal", "#151d21", "#2dd4bf", "#04211e"],
        ["light", "rose", "#f7f0f3", "#be123c", "#ffffff"], ["dark", "rose", "#221a1f", "#fda4af", "#2a0a10"],
      ]) for (const system of ["light", "dark"]) for (const left of theme === system ? [false, true] : [false]) {
        const d = desk({ theme: left ? "system" : theme, key }), page = await open(browser, d, { colorScheme: system });
        const at = `${theme} ${key || "magpie's own"} on a ${system} Mac${left ? ", left to it" : ""}`, now = await looks(page);
        near(now.ground, ground, at);
        assert.deepEqual([now.go, now.arrow], [go, arrow], at);
        assert.equal(d.sheets, 0, "boot.js gave it the stylesheet already");
        if (process.env.SHOTS && !left) {
          d.set({ state: "paused", reason: "usage", used: 52, voice: true, shows: true, grants: [1, 0, 1] });
          await page.locator("#text").fill("Open Notes");
          await until(() => page.locator("#needs").isVisible());
          await page.locator("#sky").screenshot({ path: path.join(process.env.SHOTS, `${engine}-look-${theme}-${key || "own"}.png`) });
        }
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
    });

    await t.test("Settings changed while it is up change it", async () => {
      const d = desk(), page = await open(browser, d, { colorScheme: "light" });
      const wear = async (look, ok, what) => { d.look = { ...d.look, ...look }; d.set({}); await until(async () => ok(await looks(page)), what); };
      d.set({ state: "ready", voice: true });
      await said(page, "Listening to you…");
      await page.locator("#text").fill("half a sent");
      await wear({ key: "teal" }, (l) => l.go === "#0d9488", "the accent");
      await wear({ theme: "dark" }, (l) => l.go === "#2dd4bf" && l.text === "#ededf1", "the dark theme");
      near((await looks(page)).ground, "#151d21", "dark, in teal");
      const sheets = d.sheets;
      d.set({ label: "Opening Notes", state: "working" });
      await said(page, "Opening Notes");
      assert.equal(d.sheets, sheets, "the stylesheet is read once for each change of it");
      d.lost = 1; // a read that fails is made again
      await wear({ key: "rose" }, () => d.lost === 0, "the read that fails");
      d.set({});
      await until(async () => (await looks(page)).go === "#fda4af", "the next accent");
      await wear({ key: "more" }, (l) => l.go === "#a5b4fc" && l.mic === "#a1a1aa", "magpie's own again, with more contrast");
      assert.equal(await page.evaluate(() => getComputedStyle(document.body).getPropertyValue("--line").trim()), "#77777f");
      await page.emulateMedia({ colorScheme: "dark" });
      await wear({ theme: "system", key: "" }, (l) => l.go === "#a5b4fc", "left to a dark Mac");
      await page.emulateMedia({ colorScheme: "light" });
      await until(async () => (await looks(page)).go === "#4f46e5", "and to a light one");
      await wear({ still: true }, () => page.evaluate(() => document.documentElement.dataset.motion === "reduce"), "no motion");
      await wear({ still: false }, () => page.evaluate(() => !document.documentElement.dataset.motion), "motion");
      await wear({ uiFont: { family: "Georgia", name: "Georgia", weight: 400, style: "normal", stretch: 100 } }, () => page.evaluate(() => /Georgia/.test(getComputedStyle(document.getElementById("text")).fontFamily)), "the font");
      d.set({ state: "ready", label: "", voice: true });
      await wear({ lang: "de" }, async () => (await page.locator("#say").textContent()) === I18N.de["Listening to you…"], "the language");
      assert.equal(await page.locator("#end").textContent(), I18N.de["End the session"]);
      assert.equal(await page.locator("#away").getAttribute("aria-label"), I18N.de["Put this window away"]);
      assert.equal(await page.locator("#text").inputValue(), "half a sent", "what is typed stays");
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("every language fits, light and dark", async () => {
      for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
        const d = desk({ lang });
        d.prefs = { by: "p/m" };
        d.byName = "Model 4.5 Flash";
        const page = await open(browser, d), say = (s) => (lang === "en" ? s : I18N[lang][s]);
        const f = await page.evaluate(() => { const f = document.getElementById("text"), c = document.createElement("canvas").getContext("2d"); c.font = getComputedStyle(f).font; return [f.placeholder, c.measureText(f.placeholder).width - (f.clientWidth - 8)]; });
        assert.equal(f[0], say("What should {model} do?").replace("{model}", d.byName));
        assert.ok(f[1] <= 0, `${lang}: the placeholder is ${f[1]}px too long`);
        d.set({ state: "connecting" });
        await said(page, say("Connecting…"));
        d.set({ state: "ended", reason: "hangup" });
        await said(page, say("The session ended"));
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
      for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const theme of ["light", "dark"]) {
        const d = desk({ lang, theme }), page = await open(browser, d);
        const say = (s) => (lang === "en" ? s : I18N[lang][s]);
        assert.equal(await page.locator("#text").getAttribute("placeholder"), say("What should ChatGPT do on this Mac?"));
        const fits = async (what) => {
          const out = await page.evaluate(() => {
            const main = document.getElementById("sky"), w = main.clientWidth, bad = [];
            if (main.scrollWidth > w) bad.push(`the page is ${main.scrollWidth} wide`);
            for (const e of main.querySelectorAll("button, .say, .used, .need > span")) {
              const r = e.getBoundingClientRect();
              if (r.width && (r.right > w || r.left < 0 || (e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).display !== "inline"))) bad.push(e.id || e.textContent);
            }
            const f = document.getElementById("text"), c = document.createElement("canvas").getContext("2d");
            c.font = getComputedStyle(f).font;
            if (c.measureText(f.placeholder).width > f.clientWidth - 8) bad.push("placeholder: " + f.placeholder);
            return bad;
          });
          assert.deepEqual(out, [], `${lang} ${theme} ${what}`);
          if (process.env.SHOTS) await page.locator("#sky").screenshot({ path: path.join(process.env.SHOTS, `${engine}-${lang}-${theme}-${what}.png`) });
        };
        await fits("idle");
        d.set({ state: "paused", reason: "usage", used: 52, shows: true });
        await said(page, say("Half of your allowance is used. Keep going?"));
        await fits("paused");
        d.set({ state: "reviewing", reason: "", reviewMs: 5000 });
        await said(page, say("Skydive is about to do this"));
        await fits("review");
        d.set({ state: "ready", voice: true, shows: true });
        await said(page, say("Listening to you…"));
        await fits("listening");
        d.set({ state: "idle", grants: [0, 0, 2] });
        await until(() => page.locator("#needs").isVisible());
        await fits("needs");
        d.set({ state: "ready", voice: false, shows: false, grants: [1, 1, 2], displays: [{ id: 7, main: true }, { id: 9 }] });
        await until(() => page.locator("#tell").isVisible());
        assert.equal(await page.locator("#tell").innerText().then((s) => s.split(/\s*\n\s*/).join("|")), ["Skydive now sees all your displays, not just the main one", "Main display only", "All displays"].map(say).join("|"));
        await fits("told");
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
    });
  });
}
