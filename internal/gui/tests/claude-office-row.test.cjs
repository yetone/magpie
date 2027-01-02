// Run with Node's test runner and Playwright on the module path; see README.md.
// Claude for Microsoft 365 is Anthropic's add-in in Excel, Word, PowerPoint
// and Outlook (#2692). The gateway's address and a key are typed into its
// sign-in screen by the user, so its row, connected, says where and copies
// each with a button of its own. What has to be put right first is said in
// their place, with nothing to copy: Office on a Mac without an https
// address, its key gone, its page off the list of web pages. magpie writes
// those sentences (agent.Chosen.Say), and the page has them in its
// language. Not connected, it reads as any other row.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const where = "Cloud provider or gateway › Gateway";
const address = "https://localhost:3425";
const key = "sk-magpie-0123456789abcdef0123456789abcdef";
const origin = "https://pivot.claude.ai";
const paste = "In the add-in's sign-in choose {where}, then paste these.";

function server(lang, wired, copied, chosen) {
  const agents = [{
    id: "claude-office", name: "Claude for Microsoft 365", path: "~/.config/magpie/claude-office/connection.json", icon: "claude-color", wired, menu: true,
    chosenIn: { where, address, key, say: paste.replace("{where}", where), ...chosen },
    fields: [{ key: "provider", label: "provider", value: wired ? "magpie" : "", options: [{ value: "magpie", label: "magpie", icon: "magpie", note: "every magpie model in Infinitary, once its connection file is approved there" }] }],
    models: wired ? { shown: 100, listed: 100, by: [{ name: "DeepSeek", n: 100 }], names: [] } : undefined,
  }];
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents, profiles: [], settings: { lang, theme: "light", guideHidden: true } });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/copy") { copied.push(JSON.parse(route.request().postData()).text); return json({}); }
    if (url.pathname.startsWith("/api/")) return json({});
    const f = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(f)];
    const body = await fs.readFile(f).catch(() => null);
    await route.fulfill(body ? { body, contentType } : { status: 404, body: "" });
  };
}

async function open(browser, width, handler) {
  const page = await browser.newPage({ viewport: { width, height: 800 }, deviceScaleFactor: 2 });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", handler);
  await page.goto("http://magpie.test/");
  const row = page.locator('.row.agent[data-id="claude-office"]');
  await row.waitFor();
  return { page, row, errors, line: row.locator(".ag-st").first(), tr: (s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]) };
}

const look = (line) => line.evaluate((l) => {
  const w = l.querySelector(".ag-st-t");
  const cut = [w, ...l.querySelectorAll("button")].some((x) => x.scrollWidth > x.clientWidth + 1);
  // the words keep the line's width, the buttons wrapping with them, never squeezed into a column beside the buttons
  const squeezed = w.getBoundingClientRect().width < l.getBoundingClientRect().width * 0.7;
  return { cut, squeezed, overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth };
});

// Where the buttons sit by the words: together on the words' last line, their
// gap apart, or together on the next once both don't fit after it, the first
// one's label at the words' left edge. "" is right, else what isn't.
const seat = (line) => line.evaluate((l) => {
  const w = l.querySelector(".ag-st-t"), box = w.getBoundingClientRect();
  const of = (n) => { const r = document.createRange(); r.selectNodeContents(n); return [...r.getClientRects()]; };
  const end = of(w.firstChild).at(-1), all = [...l.querySelectorAll("button")], at = all.map((b) => b.getBoundingClientRect());
  const label = of(all[0]).at(0).left;
  if (at.some((r) => Math.abs(r.top - at[0].top) > 1)) {
    const both = at.reduce((n, r) => n + r.width + 4, -4), off = all.map((b) => of(b).at(0).left - box.left);
    return both - 6 > box.width && off.every((n) => Math.abs(n) < 1) ? "" : `the buttons are on two lines, ${both}px of them in ${box.width}px, the labels ${off}px in`;
  }
  const need = at.at(-1).right - at[0].left;
  if (at[0].top < end.bottom - 1) return label - end.right > 7 && label - end.right < 14 ? "" : `the first label is ${label - end.right}px after the words`;
  if (Math.abs(label - box.left) > 1) return `the first label is ${label - box.left}px from the words' left edge`;
  // a phone's line has the two under the words whatever room is left (app.css)
  return innerWidth <= 480 || end.right + need + 5 > box.right ? "" : `${need}px of buttons on a line of their own with ${box.right - end.right}px free after the words`;
});

async function shot(target, name) {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await target.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${name}.png`) });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [980, 560, 420]) {
      test(`${engine} ${lang} ${width}px: the add-in's row copies the address and the key to type into it`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const wired of [true, false]) {
          const copied = [];
          const { page, row, errors, line, tr } = await open(browser, width, server(lang, wired, copied));
          const buttons = line.locator("button.ag-quiet");
          if (!wired) {
            assert.equal(await buttons.count(), 0, "copy buttons on a row not connected");
            assert.ok(!(await row.textContent()).includes(where));
            await shot(row, `${engine}-${lang}-${width}-off`);
            assert.deepEqual(errors, []);
            await page.close();
            continue;
          }
          const text = paste;
          const want = await tr(text, { where });
          assert.ok(want.includes(where) && !want.includes("{"), `${lang}: ${want}`);
          if (lang !== "en") assert.notEqual(want, text.replace("{where}", where), `${lang} isn't translated`);
          assert.equal(await line.locator(".ag-st-t").evaluate((w) => w.firstChild.textContent), want);
          assert.deepEqual(await buttons.allTextContents(), [await tr("Copy address"), await tr("Copy key")]);
          await shot(row, `${engine}-${lang}-${width}`);
          assert.deepEqual(await look(line), { cut: false, squeezed: false, overflow: 0 });
          assert.equal(await seat(line), "");
          await buttons.nth(0).click();
          await page.waitForFunction((n) => document.body.textContent.includes(n), await tr("{what} copied", { what: await tr("Address") }));
          await buttons.nth(1).click();
          await page.waitForFunction((n) => document.body.textContent.includes(n), await tr("{what} copied", { what: await tr("Key") }));
          assert.deepEqual(copied, [address, key]);
          assert.deepEqual(errors, []);
          await page.close();
        }
      });

      test(`${engine} ${lang} ${width}px: the add-in's row says what to put right first`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const c of [
          { dot: "wait", name: "https", vars: {}, text: "Office on a Mac connects to https addresses only. Turn on HTTPS and Trust on this computer in Settings › Network and sharing." },
          { dot: "wait", name: "page", vars: { page: origin }, text: "{page} is no longer among the web pages magpie answers. Disconnect and connect again to allow it." },
          { dot: "bad", name: "key", vars: { agent: "Claude for Microsoft 365" }, text: "The gateway key made for {agent} is gone or turned off. Disconnect and connect again for a new one." },
        ]) {
          const say = c.text.replace(/\{(\w+)\}/g, (_, k) => c.vars[k]);
          const { page, errors, line, tr } = await open(browser, width, server(lang, true, [], { address: "", key: "", mark: c.dot, say }));
          const want = await tr(c.text, c.vars);
          assert.ok(!want.includes("{"), `${lang} left a slot: ${want}`);
          if (lang !== "en") assert.notEqual(want, say, `${lang} isn't translated: ${c.text}`);
          assert.equal(await line.locator(".ag-st-t").evaluate((w) => w.firstChild.textContent), want);
          assert.equal(await line.locator("button.ag-quiet").count(), 0, "a button to copy what isn't there");
          await shot(line, `${engine}-${lang}-${width}-${c.name}`);
          const { cut, overflow } = await look(line);
          assert.deepEqual({ cut, overflow }, { cut: false, overflow: 0 });
          assert.deepEqual(errors, []);
          await page.close();
        }
      });
    }
  }
}
