// Skydive's own window (plugins/skydive/window.html): what is typed goes to
// the session, the empty field says where that is, and the window is as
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
          if (a.do === "text") await d.held;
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

async function open(browser, d, { glass, ...opts } = {}) {
  const context = await browser.newContext({ viewport: { width: 460, height: 400 }, screen: { width: 1440, height: 900 }, ...opts });
  const page = await context.newPage();
  page.errors = [];
  page.on("pageerror", (e) => page.errors.push(e.message));
  await page.route("**/*", d.route);
  await page.goto("http://magpie.test/plugins/skydive/window.html" + (glass ? "?glass=1" : ""));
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
    // what is said, and that it can be seen: a few words stand in the empty
    // field, and what the field has no room for on a line under it
    const said = (page, s) => until(() => page.evaluate((s) => {
      const line = document.getElementById("line"), text = document.getElementById("text");
      if (line.hidden || document.getElementById("say").textContent !== s) return false;
      return line.classList.contains("told") ? text.placeholder === s && text.title === s : text.placeholder !== s && line.getBoundingClientRect().height > 30;
    }, s), s);
    // the row's buttons that show, from left to right
    const row = (page) => page.evaluate(() => [...document.querySelectorAll(".row > button, .row > .used")].filter((e) => e.getClientRects().length).map((e) => (e.id === "go" ? [...e.classList].slice(2).join(" ") : e.id)).join(","));

    await t.test("words typed start a session and are given up on Return", async () => {
      const d = desk(), page = await open(browser, d);
      const text = page.locator("#text");
      assert.equal(await page.evaluate(() => document.activeElement.id), "text", "the keyboard is in the field");
      assert.equal(await page.locator("#line").isVisible(), false, "nothing to say of no session");
      assert.equal(await row(page), "mic,set,away", "nor to give");
      assert.equal(d.tall, 56, "the height the app opens it with");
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
      await until(() => d.tall === 56, "one row again, while it works too");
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
      await said(page, "Stopped. What next?");
      assert.equal(d.tall, 56);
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
      assert.equal(await text.getAttribute("placeholder"), "What should ChatGPT do on this Mac?");
      assert.equal(d.tall, 56);
      await text.press("Escape");
      await until(() => d.did().at(-1) === "hide");
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("the row has what can be done now, and no more", async () => {
      const d = desk(), page = await open(browser, d), text = page.locator("#text");
      const has = async (v, want, what) => {
        d.set({ label: "", reason: "", error: "", voice: false, shows: false, used: -1, ...v });
        for (let i = 0; i < 200 && (await row(page)) !== want; i++) await page.waitForTimeout(25);
        assert.equal(await row(page), want, what);
      };
      await has({ state: "connecting" }, "mic,stop busy,away", "connecting");
      await has({ state: "working" }, "mic,stop busy,away", "working");
      await has({ state: "working", shows: true, used: 43.9 }, "mic,used,wipe,stop busy,away", "working, with drawings up");
      assert.equal(await page.locator("#used").textContent(), "43%");
      await has({ state: "working", used: 39.9 }, "mic,stop busy,away", "what is used, far from half");
      await has({ state: "yielding" }, "mic,stop,away", "the user has the mouse");
      await has({ state: "reviewing", label: "Send it", reviewMs: 9e3, shows: true, used: 45 }, "mic,stop,away", "a review");
      await has({ state: "paused", reason: "stopped" }, "mic,end,resume,away", "stopped");
      await has({ state: "paused", reason: "usage", used: 50 }, "mic,used,end,away", "half used");
      await has({ state: "ready" }, "mic,end,away", "ready");
      await text.fill("Open Notes");
      assert.equal(await row(page), "mic,send,away", "words to give");
      await has({ state: "paused", reason: "stopped" }, "mic,send,away", "to one stopped too");
      await has({ state: "working" }, "mic,send busy,away", "and to one at work");
      await text.fill("");
      // the button the keyboard is on goes, and the field has it
      await page.locator("#go").focus();
      await has({ state: "ready" }, "mic,end,away", "done");
      assert.equal(await page.evaluate(() => document.activeElement.id), "text");
      await has({ state: "ended" }, "mic,set,away", "no session");
      // whatever has no words has a name
      assert.deepEqual(await page.evaluate(() => [...document.querySelectorAll(".row > button")].filter((b) => !b.title || b.title !== b.getAttribute("aria-label")).map((b) => b.id)), []);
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
      const mic = page.locator("#mic");
      d.set({ voice: true });
      await until(async () => /\bon\b/.test(await mic.getAttribute("class")));
      await said(page, long);
      assert.equal(await text.getAttribute("placeholder"), "Say it, or type here");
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

    await t.test("another model's answer stays until the next thing is sent, and a long one scrolls", async () => {
      const d = desk();
      d.prefs = { by: "claude/opus" };
      d.byName = "Claude Opus";
      const page = await open(browser, d), text = page.locator("#text"), shown = () => page.locator("#line.said").isVisible();
      const box = () => page.evaluate(() => {
        const b = document.querySelector("#line .say"), r = b.getBoundingClientRect();
        return { high: b.clientHeight, holds: b.scrollHeight, wide: b.scrollWidth - b.clientWidth, at: b.scrollTop, over: getComputedStyle(b).overflowY, tab: b.tabIndex, x: r.x + 40, y: r.y + 10, inside: r.bottom <= document.getElementById("sky").getBoundingClientRect().bottom };
      });
      const answers = async (label) => {
        d.set({ state: "working", reason: "", label: "Reading" });
        await said(page, "Reading");
        d.set({ state: "ready", label });
        await said(page, label);
      };
      // a few words are one line, as they were
      const short = "The mail is open.", rest = d.tall;
      await answers(short);
      await until(() => d.tall === rest + 32, "one line");
      assert.equal((await box()).tab, -1, "nothing to scroll, nothing to stop at");
      // its paragraphs are kept
      await answers("Two are left:\n\n1. the bill\n2. the trip");
      await until(() => d.tall === rest + 86, "four lines");
      // a long one is as tall as ten lines and a half, however long it is
      const long = (n) => Array.from({ length: n }, (_, i) => `${i + 1}. A mail from the bank about the statement of last month, which I left unread`).join("\n");
      for (const n of [20, 200]) {
        await answers(long(n));
        await until(() => d.tall === rest + 216, "ten lines and a half");
        const b = await box();
        assert.ok(b.holds > b.high && b.high === 210 && b.over === "auto" && b.wide <= 0 && b.tab === 0 && b.at === 0 && b.inside, `${n}: ${JSON.stringify(b)}`);
      }
      const at = await box();
      await page.mouse.move(at.x, at.y);
      await page.mouse.wheel(0, 30000);
      await until(async () => { const b = await box(); return b.at > 0 && b.at >= b.holds - b.high - 1; }, "its last words are scrolled to");
      // it is marked and copied, and the keys are the field's again after that
      await page.evaluate(() => document.addEventListener("copy", (e) => { window.copied = String(getSelection()); e.preventDefault(); }));
      await page.mouse.click(at.x, at.y, { clickCount: 3 });
      await page.keyboard.press("ControlOrMeta+c");
      const copied = await page.evaluate(() => window.copied);
      assert.match(copied || "", /^\d+\. A mail from the bank/);
      assert.ok(await shown(), "it stays while it is copied");
      // what else changes in the window leaves it marked, and where it was scrolled to
      const end = (await box()).at, marked = () => page.evaluate(() => String(getSelection())), mark = await marked();
      assert.ok(mark && end > 0);
      d.set({ used: 41 });
      await until(() => page.locator("#used").isVisible(), "it was drawn again");
      assert.equal(await marked(), mark, "still marked");
      assert.equal((await box()).at, end, "and still there");
      // it can end with a question, so it is there while that is answered: the
      // window doesn't move for the first key, and grows with the field alone
      const fits = () => d.asked.filter((a) => a.do === "fit").length, before = fits();
      await page.keyboard.type("and");
      assert.equal(await text.inputValue(), "and");
      await until(() => page.locator("#go.send").isVisible(), "the words can be sent");
      await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
      assert.ok(await shown(), "it stays while something is typed");
      assert.equal(fits(), before, "the window is as tall as it was");
      assert.equal((await box()).at, end, "scrolled to where it was");
      for (const n of [2, 6, 9]) { // lines, of which the field shows six
        await text.fill(Array(n).fill("and this").join("\n"));
        await until(() => d.tall === rest + 216 + 24 * (Math.min(n, 6) - 1), n + " lines typed");
        const b = await box();
        assert.ok(b.high === 210 && b.at === end && b.inside, `${n} lines typed: ${JSON.stringify(b)}`);
      }
      // words that weren't taken have asked nothing
      await text.fill("Keep the first");
      d.refuse = "No account is left";
      await text.press("Enter");
      await said(page, "No account is left");
      d.refuse = "";
      await text.fill("Keep the second");
      await said(page, long(200));
      await text.fill("");
      // a click that marks nothing gives the field the keyboard too
      const back = await box();
      await page.evaluate(() => { document.activeElement.blur(); getSelection().removeAllRanges(); });
      await page.mouse.click(back.x, back.y);
      await until(() => page.evaluate(() => document.activeElement.id === "text"), "the field has the keyboard");
      // a session that ends by itself leaves it; what is asked next doesn't
      for (const reason of ["idle", "away"]) {
        await answers(short);
        d.set({ state: "ended", reason, label: "" });
        await until(() => page.evaluate(() => document.getElementById("end").hidden), "the session is over");
        await said(page, short);
        assert.ok(await shown());
        await text.fill("Close it");
        assert.ok(await shown(), "nor does typing take it away then");
        let taken;
        d.held = new Promise((ok) => (taken = ok));
        await text.press("Enter");
        await until(() => d.did().at(-1) === "text:Close it");
        await until(async () => (await text.inputValue()) === "");
        assert.ok(!(await shown()), "it goes with the words, before magpie has taken them");
        const drawn = page.waitForResponse((r) => r.url().endsWith("/api/skydive/do") && r.request().postData()?.includes('"text"'));
        taken();
        await drawn;
        await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
        assert.ok(!(await shown()), "and isn't back once they are taken");
      }
      d.set({ state: "connecting", reason: "" });
      await said(page, "Connecting…");
      // nor does it come back in a session that goes on
      await answers(short);
      await text.fill("Close it");
      await text.press("Enter");
      await until(async () => (await text.inputValue()) === "");
      await said(page, "Ready for the next task");
      // the same words again are another answer
      await answers(short);
      assert.ok(await shown());
      d.set({ state: "ended", reason: "closed", label: "" });
      await said(page, "The session ended");
      assert.deepEqual(page.errors, []);
      await page.context().close();

      // the window isn't let grow past its screen, and what would be cut off is
      // the answer's end: on a low one six lines typed over it fit at 150%
      const low = await open(browser, d, { screen: { width: 1024, height: 640 } });
      d.set({ state: "ready", reason: "", label: long(200) });
      await said(low, long(200));
      await low.locator("#text").fill(Array(6).fill("and this").join("\n"));
      await until(() => d.tall === rest + 136 + 120, "six lines and a half under six");
      assert.ok(d.tall * 1.5 <= 640 - 38 - 80 - 16, `${d.tall} is too tall below the menu bar and over the Dock`);
      assert.deepEqual(low.errors, []);
      await low.context().close();
    });

    await t.test("the user's voice goes out from the microphone in rings", async () => {
      const d = desk(), page = await open(browser, d);
      const loud = (l) => page.evaluate((l) => window.skydiveLoud(l), l);
      // the rings on their way, as drawn: how large each gets and how strong it is at its strongest
      const rings = () => page.evaluate(() => [...document.querySelectorAll("#mic .ring")].flatMap((e) => (getComputedStyle(e).visibility === "hidden" ? [] : e.getAnimations())).filter((a) => a.playState === "running").map((a) => {
        const k = a.effect.getKeyframes();
        return { size: new DOMMatrix(k.at(-1).transform).a, strength: Math.max(...k.map((f) => +f.opacity)), ends: +k.at(-1).opacity };
      }));
      const ground = () => page.evaluate(() => +getComputedStyle(document.getElementById("mic"), "::before").opacity);
      const none = (what) => until(async () => (await rings()).length === 0, what);
      await loud(1);
      assert.deepEqual(await rings(), [], "none while it isn't listened to");
      await loud(0);
      d.set({ state: "ready", voice: true });
      await said(page, "Listening to you…");
      assert.deepEqual(await rings(), [], "none while nothing is heard");
      const tall = d.tall;
      await loud(.2);
      await until(async () => (await rings()).length >= 3, "one follows another");
      const low = (await rings())[0];
      await loud(0);
      await none("they end with the voice");
      await loud(1);
      await until(async () => (await rings()).length >= 3, "again");
      const high = (await rings())[0];
      await page.evaluate(() => { for (let i = 0; i < 9; i++) window.skydiveLoud(1); });
      assert.ok((await rings()).length <= 4, "no more of them however often the level is told");
      assert.ok(high.size > low.size + .2 && high.strength > low.strength + .2, `farther and clearer the louder: ${JSON.stringify([low, high])}`);
      assert.ok(low.ends === 0 && high.ends === 0, "and gone at the end");
      assert.equal(d.tall, tall, "and nothing else moves");
      const [sky, over] = await page.evaluate(() => { const m = document.getElementById("sky"); return [getComputedStyle(m).overflow, m.scrollWidth - m.clientWidth]; });
      assert.ok(sky === "hidden" && over <= 0, "nor do they leave the window");
      // a click on what they cross is for that
      const box = await page.locator("#text").boundingBox();
      assert.equal(await page.evaluate(([x, y]) => document.elementFromPoint(x, y).id, [box.x + 4, box.y + box.height / 2]), "text");
      d.set({ muted: true });
      await said(page, "Your voice is muted");
      assert.deepEqual(await rings(), [], "gone at once when muted");
      // put away as the user spoke, and shown again
      d.set({ muted: false });
      await said(page, "Listening to you…");
      await loud(1);
      await until(async () => (await rings()).length > 0, "heard again");
      await page.evaluate(() => window.skydiveShown());
      await none("not after it was put away");
      // no motion, as Settings say or the Mac: it is seen, and doesn't move
      const quiet = await ground();
      const seen = async (what) => {
        await loud(1);
        await until(async () => (await ground()) > quiet + .1, what);
        assert.deepEqual(await rings(), [], what);
        await loud(0);
        await until(async () => (await ground()) < quiet + .01, what);
      };
      d.look = { ...d.look, still: true };
      d.set({});
      await until(() => page.evaluate(() => document.documentElement.dataset.motion === "reduce"), "Settings' Reduce motion");
      await seen("Settings' Reduce motion");
      d.look = { ...d.look, still: false };
      d.set({});
      await until(() => page.evaluate(() => !document.documentElement.dataset.motion), "motion");
      await page.evaluate(() => { matchMedia("(prefers-reduced-motion: reduce)").onchange = () => (window.told = true); });
      await page.emulateMedia({ reducedMotion: "reduce" });
      await until(() => page.evaluate(() => window.told), "the Mac's Reduce motion is told");
      await seen("the Mac's Reduce motion");
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("with glass behind it, more of it shows and its greys are clearer", async () => {
      for (const theme of ["light", "dark"]) {
        const at = async (glass, more = {}) => {
          const page = await open(browser, desk({ theme }), { ...more, glass });
          const out = await page.evaluate(() => {
            const c = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
            const rgb = (v, on) => { c.clearRect(0, 0, 1, 1); for (const f of [on, v]) if (f) { c.fillStyle = f; c.fillRect(0, 0, 1, 1); } return [...c.getImageData(0, 0, 1, 1).data]; };
            const veil = getComputedStyle(document.body, "::before"), edge = getComputedStyle(document.body, "::after"), ground = getComputedStyle(document.body).getPropertyValue("--bg");
            document.getElementById("set").style.transition = "none";
            const words = rgb(getComputedStyle(document.body).color)[0];
            const away = [getComputedStyle(document.getElementById("set")), getComputedStyle(document.getElementById("text"), "::placeholder")].map((s) => Math.abs(rgb(s.color, ground)[0] - words));
            return { veil: rgb(veil.backgroundColor)[3] / 255, corner: [veil.borderTopLeftRadius, veil.top, edge.borderTopLeftRadius, edge.top], edge: edge.boxShadow, line: getComputedStyle(document.body).color, away };
          });
          await page.context().close();
          return out;
        };
        const [clear, frosted] = [await at(true), await at(false)];
        assert.ok(clear.veil > .5 && clear.veil < .65 && frosted.veil > .65 && frosted.veil < .8, `${theme}: ${clear.veil}, ${frosted.veil}`);
        assert.ok(clear.away.every((n, i) => n < frosted.away[i] - 10), `${theme}: greys ${clear.away} from the words on glass, and ${frosted.away} without`);
        assert.deepEqual([clear.corner, frosted.corner], [["27px", "1px", "27px", "0px"], ["28px", "0px", "28px", "0px"]]);
        assert.ok(clear.edge.includes("0.5px") && !frosted.edge.includes("0.5px"), `${theme}: the glass has light on its edge, and the frosted panel a line: ${clear.edge}; ${frosted.edge}`);
        for (const glass of [true, false]) {
          const plain = await at(glass, { contrast: "more" });
          assert.ok(plain.veil === 1 && plain.edge === `${plain.line} 0px 0px 0px 1px inset`, `${theme}, glass ${!!glass}: nothing shows through for whoever wants contrast, and its edge is the words' colour: ${plain.veil}, ${plain.edge}`);
        }
      }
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
      d.set({ checked: "allowed", shows: true });
      await said(page, "Working on it…");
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
      await said(page, "You're in control");
      await page.locator("#away").click();
      await until(() => d.did().length === 11);
      d.set({ state: "ended" });
      await page.locator("#set").click();
      await until(() => d.did().length === 12);
      assert.deepEqual(d.did().slice(10), ["hide", "page"]);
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

    // what the window is drawn in: its ground's red, green and blue, Send's
    // and its arrow, the words, a button, and what shows where the keyboard is
    const looks = (page) => page.evaluate(() => {
      const c = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
      const rgb = (v) => { c.clearRect(0, 0, 1, 1); c.fillStyle = v; c.fillRect(0, 0, 1, 1); return [...c.getImageData(0, 0, 1, 1).data]; };
      const hex = (v) => "#" + rgb(v).slice(0, 3).map((n) => n.toString(16).padStart(2, "0")).join("");
      const on = (e, pseudo) => { if (!pseudo) e.style.transition = "none"; return getComputedStyle(e, pseudo); };
      const go = document.getElementById("go"), set = document.getElementById("set"), mic = document.getElementById("mic"), was = document.activeElement;
      mic.focus();
      const ring = hex(on(mic).outlineColor);
      was.focus();
      return { ground: rgb(getComputedStyle(document.body, "::before").backgroundColor), go: hex(on(go, "::before").backgroundColor), arrow: hex(on(go).color), text: hex(getComputedStyle(document.body).color), set: hex(on(set).color), ring };
    });
    const near = (got, hex, what) => {
      const want = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
      assert.ok(want.every((n, i) => Math.abs(n - got[i]) <= 2) && got[3] > 170 && got[3] < 200, `${what}: ${got}, not the frosted ${hex}`);
    };

    await t.test("it has magpie's theme and accent", async () => {
      // Send is the words' colour and its arrow the ground's: the accent is
      // where the keyboard is
      for (const [theme, key, ground, ring] of [
        ["light", "", "#f2f2f5", "#4f46e5"], ["dark", "", "#1b1c20", "#a5b4fc"],
        ["light", "teal", "#eff4f6", "#0d9488"], ["dark", "teal", "#151d21", "#2dd4bf"],
        ["light", "rose", "#f7f0f3", "#be123c"], ["dark", "rose", "#221a1f", "#fda4af"],
      ]) for (const system of ["light", "dark"]) for (const left of theme === system ? [false, true] : [false]) {
        const d = desk({ theme: left ? "system" : theme, key }), page = await open(browser, d, { colorScheme: system });
        const at = `${theme} ${key || "magpie's own"} on a ${system} Mac${left ? ", left to it" : ""}`, now = await looks(page);
        near(now.ground, ground, at);
        const words = theme === "dark" ? "#ededf1" : "#1c1c21";
        assert.deepEqual([now.text, now.go, now.arrow, now.ring], [words, words, ground, ring], at);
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
      await wear({ key: "teal" }, (l) => l.ring === "#0d9488", "the accent");
      await wear({ theme: "dark" }, (l) => l.ring === "#2dd4bf" && l.text === "#ededf1" && l.go === "#ededf1", "the dark theme");
      near((await looks(page)).ground, "#151d21", "dark, in teal");
      const sheets = d.sheets;
      d.set({ label: "Opening Notes", state: "working" });
      await said(page, "Opening Notes");
      assert.equal(d.sheets, sheets, "the stylesheet is read once for each change of it");
      d.lost = 1; // a read that fails is made again
      await wear({ key: "rose" }, () => d.lost === 0, "the read that fails");
      d.set({});
      await until(async () => (await looks(page)).ring === "#fda4af", "the next accent");
      await wear({ key: "more" }, (l) => l.ring === "#a5b4fc" && l.set === "#a1a1aa", "magpie's own again, with more contrast");
      assert.equal(await page.evaluate(() => getComputedStyle(document.body).getPropertyValue("--line").trim()), "#77777f");
      await page.emulateMedia({ colorScheme: "dark" });
      await wear({ theme: "system", key: "" }, (l) => l.ring === "#a5b4fc" && l.go === "#ededf1", "left to a dark Mac");
      await page.emulateMedia({ colorScheme: "light" });
      await until(async () => (await looks(page)).ring === "#4f46e5", "and to a light one");
      await wear({ still: true }, () => page.evaluate(() => document.documentElement.dataset.motion === "reduce"), "no motion");
      await wear({ still: false }, () => page.evaluate(() => !document.documentElement.dataset.motion), "motion");
      await wear({ uiFont: { family: "Georgia", name: "Georgia", weight: 400, style: "normal", stretch: 100 } }, () => page.evaluate(() => /Georgia/.test(getComputedStyle(document.getElementById("text")).fontFamily)), "the font");
      d.set({ state: "ready", label: "", voice: true });
      await wear({ lang: "de" }, async () => (await page.locator("#say").textContent()) === I18N.de["Listening to you…"], "the language");
      assert.equal(await page.locator("#end").getAttribute("title"), I18N.de["End the session"]);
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
        const f = await page.evaluate(() => { const f = document.getElementById("text"), c = document.createElement("canvas").getContext("2d"); c.font = getComputedStyle(f).font; return [f.placeholder, c.measureText(f.placeholder).width - (f.clientWidth - 10)]; });
        assert.equal(f[0], say("What should {model} do?").replace("{model}", d.byName));
        assert.ok(f[1] <= 0, `${lang}: the placeholder is ${f[1]}px too long`);
        d.set({ state: "connecting" });
        await said(page, say("Connecting…"));
        d.set({ state: "ended", reason: "hangup" });
        await said(page, say("The session ended"));
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
      const out = [];
      for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const theme of ["light", "dark"]) {
        const d = desk({ lang, theme }), page = await open(browser, d);
        const say = (s) => (lang === "en" ? s : I18N[lang][s]);
        assert.equal(await page.locator("#text").getAttribute("placeholder"), say("What should ChatGPT do on this Mac?"));
        const fits = async (what) => {
          const bad = await page.evaluate(() => {
            const main = document.getElementById("sky"), w = main.clientWidth, bad = [];
            if (main.scrollWidth > w) bad.push(`the page is ${main.scrollWidth} wide`);
            for (const e of main.querySelectorAll("button, .say, .used, .need > span")) { // the microphone's rings are larger than it is, and what turns round Stop is wider at an angle
              const r = e.getBoundingClientRect();
              if (r.width && !e.closest(".told") && (r.right > w || r.left < 0 || (!["mic", "go"].includes(e.id) && e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).display !== "inline"))) bad.push(e.id || e.textContent);
            }
            const f = document.getElementById("text"), c = document.createElement("canvas").getContext("2d");
            c.font = getComputedStyle(f).font;
            if (c.measureText(f.placeholder).width > f.clientWidth - 10) bad.push("placeholder: " + f.placeholder);
            return bad;
          });
          out.push(...bad.map((b) => `${lang} ${theme}, ${what}: ${b}`));
          if (process.env.SHOTS) await page.locator("#sky").screenshot({ path: path.join(process.env.SHOTS, `${engine}-${lang}-${theme}-${what}.png`) });
        };
        await fits("idle");
        d.set({ state: "paused", reason: "usage", used: 52, shows: true });
        await said(page, say("Half of your allowance is used. Keep going?"));
        await fits("paused");
        d.set({ state: "ready", reason: "", voice: false, trouble: "microphone" });
        await said(page, say("The microphone can't be used"));
        assert.equal(await page.locator("#text").getAttribute("placeholder"), say("What should {model} do?").replace("{model}", "ChatGPT"));
        await fits("ready");
        d.set({ state: "reviewing", trouble: "", reviewMs: 5000 });
        await said(page, say("Skydive is about to do this"));
        await fits("review");
        d.set({ state: "ready", voice: true, shows: true });
        await said(page, say("Listening to you…"));
        await fits("listening");
        if (theme === "light") for (const [v, s] of [
          [{ state: "connecting" }, "Connecting to ChatGPT…"],
          [{ state: "working" }, "Working on it…"],
          [{ state: "working", checking: true }, "Checking that this is safe…"],
          [{ state: "yielding", checking: false }, "You're in control"],
          [{ state: "paused", reason: "stopped" }, "Stopped. What next?"],
          [{ state: "paused", reason: "yours" }, "Skydive is paused"],
          [{ state: "ready", muted: true }, "Your voice is muted"],
          [{ state: "ready", voice: false }, "Ready for the next task"],
        ]) {
          for (const more of [{ shows: false, used: -1 }, { shows: true, used: 43 }]) { // alone, and with all there can be beside it
            d.set({ voice: true, muted: false, reason: "", ...more, ...v });
            await said(page, say(s));
            await until(async () => (await page.locator(".used").isVisible()) === (more.used > 0), s);
            await fits(s + (more.shows ? " +" : ""));
          }
        }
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
      assert.deepEqual(out, []);
    });
  });
}
