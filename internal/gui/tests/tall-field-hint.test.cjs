// Run with Node's test runner and Playwright on the module path; see README.md.
// A tall field's card comes under the line the pointer rests on (the
// owner, 12-05: "我hover上面的时候，为什么它在这么远的地方突然出现了
// tooltip？"). Codex's Accounts holds its accounts, the switch and the
// sign-in links in one field, some 500px tall; pointing at an account's
// refresh button put the field's card under the field's last line, far
// below the pointer. Now:
// - resting on an account, the card is just under (or over) that account;
// - moving on to another account, it follows;
// - resting on the field's name, it is under the name;
// - a short field (Headers) still has it under the whole field.
// Chromium and WebKit, every language, a wide and a narrow window; no
// backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { recordNavigationErrors } = require("./reader.cjs");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const users = ["one@example.com", "two@example.com", "three@example.com", "four@example.com"];
const codex = {
  id: "codex", name: "Codex", icon: "openai", models: [], agents: [], fallback: [], headers: {}, keyList: [], routing: "smart",
  account: { agent: "codex", agentName: "Codex", user: users[0], plan: "pro", logins: users.map((user, i) => ({ user, plan: "pro", active: i === 0, on: true })) },
};

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [codex], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the gap between the card and a box: 0 when they touch, either side
const gap = (c, b) => Math.max(c.y - (b.y + b.height), b.y - (c.y + c.height), 0);

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
for (const engine of engines) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 560]) {
      test(`${engine} ${lang} ${width}px: a tall field's card comes under the line pointed at`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Codex" }).first().click();
        const accs = page.locator(".editor.roomy .acc");
        await accs.nth(3).waitFor();
        const fld = accs.first().locator("xpath=ancestor::div[contains(concat(' ', normalize-space(@class), ' '), ' fld ')][1]");
        const fb = await fld.boundingBox();
        assert.ok(fb.height > 200, `Accounts isn't tall here: ${fb.height}`);
        const card = page.locator(".set-hint.on");

        // an account's line: the card touches it, nowhere near the field's end
        for (const i of [1, 2]) {
          const acc = accs.nth(i);
          await page.mouse.move(1, 1);
          await page.locator(".set-hint").waitFor({ state: "hidden" });
          await acc.scrollIntoViewIfNeeded();
          const ab = await acc.boundingBox();
          await page.mouse.move(ab.x + ab.width * 0.6, ab.y + ab.height / 2);
          await card.waitFor();
          const cb = await card.boundingBox();
          assert.ok(gap(cb, ab) <= 8, `account ${i}: the card is ${gap(cb, ab)}px from the line pointed at (${JSON.stringify({ cb, ab })})`);
          assert.ok(cb.x >= 15 && cb.x + cb.width <= width - 15, `the card runs out of the window: ${JSON.stringify(cb)}`);
        }
        // moving straight on to the next account, the card up follows
        {
          const ab = await accs.nth(1).boundingBox(), nb = await accs.nth(2).boundingBox();
          await page.mouse.move(ab.x + ab.width * 0.6, ab.y + ab.height / 2);
          await card.waitFor();
          await page.mouse.move(nb.x + nb.width * 0.6, nb.y + nb.height / 2, { steps: 4 });
          await page.waitForFunction(([top, bottom]) => {
            const c = document.querySelector(".set-hint.on")?.getBoundingClientRect();
            return c && Math.max(c.top - bottom, top - c.bottom, 0) <= 8;
          }, [nb.y, nb.y + nb.height]);
        }
        // the field's name: under it
        const name = fld.locator("xpath=preceding-sibling::label[1]");
        await page.mouse.move(1, 1);
        await page.locator(".set-hint").waitFor({ state: "hidden" });
        await name.scrollIntoViewIfNeeded();
        await name.hover();
        await card.waitFor();
        const nb = await name.boundingBox(), cb = await card.boundingBox();
        assert.ok(gap(cb, nb) <= 8, `the name's card is ${gap(cb, nb)}px from it`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page scrolls sideways");
        assert.deepEqual(errors, []);
      });
    }
  }
}
