// Run with Node's test runner and Playwright on the module path; see README.md.
// Infinitary takes magpie's connection file (agent.ChosenIn) only once the
// user chooses it in Infinitary's Settings › Intelligence › Connection file
// and approves it there, typing the key in Infinitary's own form: magpie
// never writes its account store (jinpwng on X). So the connected row says
// where to choose it, and copies the file's whole path (macOS hides
// ~/.config from a file picker) and the key, each with its own button.
// Not connected, it reads as any other row. Every language, Chromium and
// WebKit, wide and narrow, the words whole.
//
// Infinitary refuses a whole reply with its connection's key anywhere in it,
// and the key magpie gave before was a word a path may hold (#11235). While
// it still sends that one the row says so and gives the new key; with a key
// file that can't be read it says that, and gives none. magpie writes both
// sentences (agent.Chosen.Say), and the page has them in its language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const where = "Settings › Intelligence › Connection file";
const file = "/Users/u/.config/magpie/infinitary/models.json";
const key = "local-0123456789abcdef0123456789abcdef0123456789abcdef-infinitary";
const unread = "open /Users/u/.config/magpie/app-key-infinitary: permission denied";

function server(lang, wired, copied, chosen) {
  const agents = [{
    id: "infinitary", name: "Infinitary", path: "~/.config/magpie/infinitary/models.json", icon: "infinitary-color", wired, menu: true,
    chosenIn: { where, path: file, key, ...chosen },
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
  const row = page.locator('.row.agent[data-id="infinitary"]');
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
  return end.right + need + 5 > box.right ? "" : `${need}px of buttons on a line of their own with ${box.right - end.right}px free after the words`;
});

async function shot(target, name) {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await target.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${name}.png`) });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [980, 560, 420]) {
      test(`${engine} ${lang} ${width}px: the Infinitary row says where to choose magpie's file, and copies its path and key`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const wired of [true, false]) {
          const copied = [];
          const { page, row, errors, line, tr } = await open(browser, width, server(lang, wired, copied));
          const buttons = line.locator("button.ag-quiet");
          if (!wired) {
            assert.equal(await buttons.count(), 0, "copy buttons on a row not connected");
            assert.ok(!(await row.textContent()).includes(where));
            assert.deepEqual(errors, []);
            await page.close();
            continue;
          }
          const want = await tr("Choose this file in {agent}'s {where} and approve it there", { agent: "Infinitary", where });
          assert.ok(!want.includes("{"), `${lang} left a slot: ${want}`);
          if (lang !== "en") assert.notEqual(want, `Choose this file in Infinitary's ${where} and approve it there`, `${lang} isn't translated`);
          assert.equal(await line.locator(".ag-st-t").evaluate((w) => w.firstChild.textContent), want);
          assert.deepEqual(await buttons.allTextContents(), [await tr("Copy file path"), await tr("Copy key")]);
          // the count of a menu it may not have yet isn't claimed
          assert.ok(!(await row.textContent()).includes(await tr("{n} models in {agent}'s model menu", { n: 100, agent: "Infinitary" })));
          assert.deepEqual(await look(line), { cut: false, squeezed: false, overflow: 0 });
          assert.equal(await seat(line), "");
          const expanded = () => row.evaluate((r) => r.classList.contains("open") || !!r.querySelector(".ag-link.open"));
          const was = await expanded();
          await buttons.nth(0).click();
          await page.waitForFunction((n) => document.body.textContent.includes(n), await tr("{what} copied", { what: await tr("Path") }));
          await buttons.nth(1).click();
          await page.waitForFunction((n) => document.body.textContent.includes(n), await tr("{what} copied", { what: await tr("Key") }));
          assert.deepEqual(copied, [file, key]);
          // a copy doesn't open or close the row
          assert.equal(await expanded(), was);
          await shot(row, `${engine}-${lang}-${width}`);
          assert.deepEqual(errors, []);
          await page.close();
        }
      });

      test(`${engine} ${lang} ${width}px: the Infinitary row says its key is the old one, or can't be read`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const c of [
          { dot: "wait", name: "old", key, buttons: ["Copy key"], vars: { key: "magpie-infinitary", agent: "Infinitary" }, text: "Still on its old key {key}: {agent} rejects any reply with that word in it. Edit the magpie connection there and paste the new key." },
          { dot: "bad", name: "unread", key: "", buttons: [], vars: { agent: "Infinitary", error: unread }, text: "{agent}'s key can't be read: {error}. Disconnect and connect again for a new one." },
        ]) {
          const copied = [];
          const { page, row, errors, line, tr } = await open(browser, width, server(lang, true, copied, { path: "", key: c.key, mark: c.dot, say: c.text.replace(/\{(\w+)\}/g, (_, k) => c.vars[k]) }));
          await shot(page, `${engine}-${lang}-${width}-${c.name}`);
          const want = await tr(c.text, c.vars);
          assert.ok(!want.includes("{"), `${lang} left a slot: ${want}`);
          if (lang !== "en") assert.ok(await page.evaluate((s) => t(s) !== s, c.text), `${lang} isn't translated: ${c.text}`);
          assert.equal(await line.locator(".ag-st-t").evaluate((w) => w.firstChild.textContent), want);
          assert.ok(await line.evaluate((l, k) => l.classList.contains(k), c.dot), `${c.name} isn't drawn as ${c.dot}`);
          const buttons = line.locator("button");
          assert.deepEqual(await buttons.allTextContents(), await Promise.all(c.buttons.map((b) => tr(b))));
          // the key is only copied, never on the page
          assert.ok(!(await row.innerHTML()).includes(key), "the key is on the page");
          assert.deepEqual(await look(line), { cut: false, squeezed: false, overflow: 0 });
          if (c.buttons.length) {
            assert.equal(await seat(line), "");
            await buttons.first().click();
            await page.waitForFunction((n) => document.body.textContent.includes(n), await tr("{what} copied", { what: await tr("Key") }));
            assert.deepEqual(copied, [key]);
          }
          assert.deepEqual(errors, []);
          await page.close();
        }
      });
    }
  }
}
