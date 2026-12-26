// Run with Node's test runner and Playwright on the module path; see README.md.
// The Sessions page of an agent with thousands of sessions (choco9527 on
// Discord: ~12,000 gateway sessions, each opening of the page read and sent
// them all). The page asks for the newest 500 first; "Show older sessions"
// at the end of the list adds the next 500 under them when it is pressed,
// never by itself, leaving what is drawn as it was, until there are no more.
// The folders in sight stay in sight when the older ones regroup them
// (shangyuan0818 on Discord: scrolling loaded older ones unasked, and the
// sessions on screen were gone). A filter, and a session opened from the
// Usage page, ask for every one, since what they match or open can be past
// the first page. English and Chinese, Chromium and WebKit, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const N = 1200; // two pages of 500 and a part
const at = (min) => new Date(Date.now() - min * 60e3).toISOString();
const all = Array.from({ length: N }, (_, i) => ({
  agent: "claude", id: `claude-${i}`, cwd: "/work/big", title: `claude task ${i}`,
  start: at(i + 5), last: at(i + 1), input: 1000, output: 100, cost: 0.1, priced: true,
  models: [{ model: "claude-sonnet-5", input: 1000, output: 100, cost: 0.1, priced: true }],
  messages: 6, files: 1, size: 4096, deletable: true, resume: `claude --resume claude-${i}`,
}));
const agents = [{ agent: "claude", name: "Claude Code", icon: "claudecode-color", count: N, deletable: true }];
const words = { en: "Show older sessions", zh: "显示更早的会话" };

function serve(lang, asked, list = all, home = "") {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions/manage") {
      const limit = Number(url.searchParams.get("limit")) || 0, offset = Number(url.searchParams.get("offset")) || 0;
      asked.push({ limit, offset });
      const n = list.length, end = limit ? Math.min(n, offset + limit) : n;
      return json({ agents, agent: "claude", home, sessions: list.slice(offset, end), total: n, more: end < n, trash: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

// the reader's own wheel, down to the end of the page
async function toEnd(page) {
  const { width, height } = page.viewportSize();
  await page.mouse.move(width / 2, height / 2);
  const atEnd = () => page.locator("#view-sessions").evaluate((v) => v.scrollTop + v.clientHeight >= v.scrollHeight - 2);
  for (let i = 0; i < 200 && !(await atEnd()); i++) await page.mouse.wheel(0, 400);
  assert(await atEnd(), "at the end of the page");
  await page.waitForTimeout(300); // the wheel's own scroll done
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: older sessions are asked for as the reader goes on`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [1000, 380]) {
        const open = async () => {
          const asked = [];
          const page = await (await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(10000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message + " " + e.stack));
          await page.route("**/*", serve(lang, asked));
          await page.goto("http://magpie.test/");
          await page.locator('#nav button[data-view="sessions"]').click();
          await page.locator("#view-sessions .row.sm-sess").first().waitFor();
          return { page, asked, errors };
        };

        // the newest 500 first, and the rest left for later
        const { page, asked, errors } = await open();
        const view = page.locator("#view-sessions");
        const rows = view.locator(".row.sm-sess");
        const older = view.locator(".sm-older");
        assert.deepEqual(asked, [{ limit: 500, offset: 0 }], "the first page only");
        assert.equal(await older.textContent(), words[lang]);
        const box = await older.boundingBox();
        assert(box.x >= 0 && box.x + box.width <= width, `${width}px: Show older sessions fits`);
        assert.equal(await rows.count(), 100, "the folder still draws a page of what is loaded");

        // asked for: the next 500 come under them; what is drawn, and where,
        // stays
        const y = () => rows.nth(99).evaluate((e) => Math.round(e.getBoundingClientRect().top));
        const before = await y();
        await older.evaluate((e) => e.click());
        await page.waitForFunction(() => document.querySelector("#view-sessions .sm-older:not([disabled])"));
        assert.deepEqual(asked.at(-1), { limit: 500, offset: 500 });
        assert.equal(await rows.count(), 100);
        assert.equal(await y(), before, "the rows in sight don't move");
        assert.equal(await view.locator(".sm-more").textContent(), lang === "en" ? "Show 100 more" : "显示其余 100 个");

        // scrolled to: nothing is asked for, however long the reader stays
        await toEnd(page);
        await page.waitForTimeout(400);
        assert.equal(asked.length, 2, "scrolling to the end asks for no more");

        // pressed: the last of them, and no more to ask for
        await older.click();
        await older.waitFor({ state: "detached" });
        assert.deepEqual(asked.at(-1), { limit: 500, offset: 1000 });
        assert.equal(asked.length, 3, "each page asked for once");
        // every one loaded is in the folder's own pages
        for (let i = 0; i < 20 && (await view.locator(".sm-more").count()); i++) await view.locator(".sm-more").evaluate((e) => e.click());
        assert.equal(await rows.count(), N);
        assert.deepEqual(errors, []);
        await page.context().close();

        // a filter asks for every session: the one it matches is past the first page
        {
          const { page, asked, errors } = await open();
          const view = page.locator("#view-sessions");
          const filter = view.locator(".sm-filter");
          await filter.fill("task 1150");
          await filter.press("Enter");
          await view.locator('.row.sm-sess[data-id="claude-1150"]').waitFor();
          assert.deepEqual(asked.at(-1), { limit: 0, offset: 0 }, "every session");
          assert.equal(await view.locator(".row.sm-sess").count(), 1);
          assert.equal(await view.locator(".sm-older").count(), 0);
          assert.deepEqual(errors, []);
          await page.context().close();
        }

        // so does a session opened from the Usage page
        {
          const { page, asked, errors } = await open();
          const view = page.locator("#view-sessions");
          await page.evaluate(() => magpie.call("sessions", "reveal", { agent: "claude", id: "claude-1100", cwd: "/work/big" }));
          await view.locator('.sm-item.open .row.sm-sess[data-id="claude-1100"]').waitFor();
          assert.deepEqual(asked.at(-1), { limit: 0, offset: 0 }, "every session");
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-sessions-manage-older.png`) });
          }
          assert.deepEqual(errors, []);
          await page.context().close();
        }
      }
    });
  }
}

// Older sessions can put a folder over those in sight: ~/code/a and ~/code/b
// stand alone while every session is under ~/code, and go under it once an
// older one is elsewhere, or in ~/code itself. What the reader has open stays
// open, and where it was on screen.
const sess = (i, cwd) => ({ ...all[i], cwd });
const grouped = {
  "elsewhere": (i) => (i < 500 ? `/home/me/code/${i % 2 ? "b" : "a"}` : `/home/me/work/c`),
  "in the folder over them": (i) => (i < 500 ? `/home/me/code/${i % 2 ? "b" : "a"}` : `/home/me/code`),
};
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [name, cwd] of Object.entries(grouped)) {
    test(`${engine}: folders in sight stay in sight when older sessions are ${name}`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [1000, 380]) {
        const asked = [], errors = [];
        const page = await (await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message + " " + e.stack));
        await page.route("**/*", serve("en", asked, Array.from({ length: 700 }, (_, i) => sess(i, cwd(i))), "/home/me"));
        await page.goto("http://magpie.test/");
        await page.locator('#nav button[data-view="sessions"]').click();
        const view = page.locator("#view-sessions");
        const older = view.locator(".sm-older");
        const drawn = () => view.locator(".row.sm-sess").evaluateAll((l) => l.map((e) => e.dataset.id));
        const names = () => view.locator(".row.sm-folder .name").evaluateAll((l) => l.map((e) => e.textContent.trim()));
        await view.locator('.row.sm-sess[data-id="claude-0"]').waitFor();
        assert.equal((await names()).length, 2, `${width}px: the two folders alone: ${await names()}`);
        // the second opened too, as the reader does
        await view.locator(".row.sm-folder .fold").nth(1).click();
        await view.locator('.row.sm-sess[data-id="claude-1"]').waitFor();
        const before = await drawn();
        assert.equal(before.length, 200, "a page of each folder");
        await toEnd(page);
        const last = view.locator(`.row.sm-sess[data-id="${before.at(-1)}"]`);
        const y = () => last.evaluate((e) => Math.round(e.getBoundingClientRect().top));
        const was = await y();
        await older.click();
        await older.waitFor({ state: "detached" });
        assert.deepEqual(asked.at(-1), { limit: 500, offset: 500 });
        const after = await drawn();
        assert.deepEqual(before.filter((id) => !after.includes(id)), [], `${width}px: every session in sight is still there (${await names()})`);
        assert(Math.abs((await y()) - was) <= 1, `${width}px: and where it was: ${was} → ${await y()}`);

        // the folder over them shuts when the reader shuts it, and stays shut
        const over = view.locator(".row.sm-folder", { has: page.locator(".name", { hasText: /code$/ }) }).first();
        await over.locator(".fold").first().click();
        await page.waitForFunction((id) => !document.querySelector(`#view-sessions .row.sm-sess[data-id="${id}"]`), before[0]);
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
