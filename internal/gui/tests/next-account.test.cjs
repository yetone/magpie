// Which account magpie moves a sign-in to under Only switch its sign-in
// (nidhogg1024 on X): a menu under the switch, the next in order or the one
// whose week resets soonest. It is there only where there is a choice:
// two accounts to go to, the switch on, Only switch ticked. The line above
// it says what the sign-in then does.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const row = ({ switchOnly = true, autoSwitch = true, switchNext = "", share = 98, users = 3, off = 0 } = {}) => ({
  id: "claude", name: "Claude Code", icon: "claude-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "",
  switchOnly, autoSwitch, switchNext,
  signInMoves: autoSwitch ? { mode: "moves", share, byMagpie: true, ...(switchNext ? { soonest: true } : {}) } : { mode: "off" },
  models: [{ id: "claude-opus-5-5", name: "Claude Opus 5.5", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: {
    agent: "claude", agentName: "Claude Code", user: "a@example.com", plan: "MAX",
    logins: ["a@example.com", "b@example.com", "c@example.com"].slice(0, users).map((user, i) => ({ user, plan: "MAX", active: i === 0, on: i === 0 || i < users - off })),
  },
});

function serve(lang, opts, posts) {
  const w = { ...opts };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    const providers = () => ({ providers: [row(w)], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/provider/switchnext") {
      const body = route.request().postDataJSON();
      posts.push(body);
      w.switchNext = body.switchNext;
      return json(providers());
    }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const LINE = ".editor .accts .auto-switch .sign-in-moves", PICK = ".editor .accts .auto-switch .next-by";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const open = async (t, lang, opts, width = 900) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(15000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [], posts = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve(lang, opts, posts));
    await page.goto("http://magpie.test/?view=providers");
    await page.locator(".row.provider", { hasText: "Claude Code" }).first().click();
    await page.locator(".editor .auto-switch").waitFor();
    return { page, errors, posts };
  };

  test(`${engine}: the sign-in can go to the account whose week resets soonest`, async (t) => {
    const { page, errors, posts } = await open(t, "en", {});
    assert.equal((await page.locator(PICK).textContent()).trim(), "In order");
    assert.match(await page.locator(LINE).textContent(), /signs it in to the next ticked account with room\./);
    const top = await page.evaluate(() => document.scrollingElement.scrollTop);
    await page.locator(PICK).click();
    const items = page.locator(".sess-menu .pm-name");
    await items.first().waitFor();
    assert.deepEqual((await items.allTextContents()).map((s) => s.trim()), ["In order", "Soonest weekly reset"]);
    await items.nth(1).click();
    await page.waitForFunction((s) => document.querySelector(s)?.dataset.value === "soonest", PICK);
    assert.deepEqual(posts, [{ id: "claude", switchNext: "soonest" }]);
    assert.equal((await page.locator(LINE).textContent()).trim(),
      "When the account Claude Code is signed in to reaches 98%, magpie signs it in to the ticked account with room whose weekly allowance resets soonest. It stays on that one till it runs low too.");
    // and back, by the keyboard
    await page.locator(PICK).focus();
    await page.keyboard.press("Enter");
    await items.first().waitFor();
    await items.first().click();
    await page.waitForFunction((s) => document.querySelector(s)?.dataset.value === "", PICK);
    assert.deepEqual(posts[1], { id: "claude", switchNext: "" });
    assert.equal(posts.length, 2, "one post a pick");
    assert.equal(await page.evaluate(() => document.scrollingElement.scrollTop), top, "the page doesn't move");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: it is there only where there is a choice`, async (t) => {
    for (const [opts, shown, why] of [
      [{ users: 2 }, 0, "one account to go to"],
      [{ off: 1 }, 0, "one of the two unticked"],
      [{ autoSwitch: false }, 0, "the switch is off"],
      [{ switchOnly: false }, 0, "the accounts' Routing says which is used"],
      [{ users: 2, switchNext: "soonest" }, 1, "chosen before, it can still be changed back"],
    ]) {
      const { page, errors } = await open(t, "en", opts);
      assert.equal(await page.locator(PICK).count(), shown, why);
      assert.deepEqual(errors, []);
      await page.close();
    }
  });

  test(`${engine}: in every language, on a narrow window too, it is said and fits`, async (t) => {
    const en = { pick: "Soonest weekly reset", line: "whose weekly allowance resets soonest" };
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const share of [98, 100]) {
      const { page, errors } = await open(t, lang, { switchNext: "soonest", share }, 420);
      const got = await page.evaluate(([line, pick]) => {
        const p = document.querySelector(pick), s = p.querySelector("span"), box = p.closest(".auto-switch").getBoundingClientRect(), r = p.getBoundingClientRect();
        return { line: document.querySelector(line).textContent, pick: s.textContent, cut: s.scrollWidth - s.clientWidth, over: r.right - box.right, wide: document.scrollingElement.scrollWidth - innerWidth };
      }, [LINE, PICK]);
      if (lang === "en") {
        assert.equal(got.pick, en.pick);
        assert.ok(got.line.includes(en.line));
      } else {
        assert.notEqual(got.pick, en.pick, lang);
        assert.ok(!got.line.includes(en.line), `${lang}: ${got.line}`);
      }
      assert.equal(got.line.includes("98"), share === 98, `${lang}: ${got.line}`);
      assert.ok(got.cut <= 0, `${lang}: the choice is cut by ${got.cut}px`);
      assert.ok(got.over <= 0 && got.wide <= 0, `${lang}: over by ${got.over}px, page by ${got.wide}px`);
      assert.deepEqual(errors, []);
      if (process.env.SHOTS && share === 98) await page.locator(".editor .accts").screenshot({ path: `${process.env.SHOTS}/next-${engine}-${lang}.png` });
      await page.close();
    }
  });
}
