// Run with Node's test runner and Playwright on the module path; see README.md.
// normalcoder_ on X (0.1.5382): a dialog was centred only as it opened.
// Opened in a tall window, pressed, and the window then made shorter, it
// kept its first top and was squeezed from below, its settings in a
// shorter box, though the window still had room for all of it. A dialog
// is centred again whenever the window changes size: at its own height
// when it fits, the window's whole height when it doesn't. A press then
// holds it where it is again, as before.
// A provider's editor (accounts, settings), pressed and not, in every
// language, wide and in a phone's browser, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const users = ["one@example.com", "two@example.com"];
const prov = {
  id: "monkeycode", name: "MonkeyCode", icon: "", chat: "", responses: "", anthropic: "", catalog: "", routing: "",
  models: [{ id: "m", name: "", on: true }], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: { agent: "monkeycode", agentName: "MonkeyCode", user: users[0], plan: "pro", logins: users.map((user, i) => ({ user, plan: "pro", active: i === 0, on: true })) },
};
const serve = (lang, web) => async (route) => {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${web}};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
  if (url.pathname === "/api/providers") return json({ providers: [prov], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [{ id: "monkeycode", pid: "monkeycode", name: "MonkeyCode", spec: "@magpie-community/opencode-monkeycode-auth" }] });
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname === "/api/login/usage") return json(Object.fromEntries(users.map((u) => [u, { windows: [{ name: "5h", used: 12, limit: 100 }, { name: "7d", used: 40, limit: 100 }] }])));
  if (url.pathname.startsWith("/api/")) return json({});
  if (url.host !== "magpie.test" || !/^\/[\w./-]*$/.test(url.pathname)) return route.fulfill({ status: 404, body: "" });
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
};

// the dialog's gaps above and below it inside the modal's padding, its
// height, and the height its content asks for (what it shows unsqueezed)
const box = (page) => page.evaluate(() => {
  const el = document.querySelector("#modal"), c = getComputedStyle(el), m = el.getBoundingClientRect();
  const dialog = el.querySelector(".dialog"), d = dialog.getBoundingClientRect(), ed = dialog.querySelector(".editor");
  const parts = [...ed.children].reduce((s, n) => s + (n.classList.contains("ebody") ? n.scrollHeight : n.getBoundingClientRect().height), 0);
  return { top: d.top - m.top - parseFloat(c.paddingTop), bottom: m.bottom - parseFloat(c.paddingBottom) - d.bottom, height: d.height, wants: parts, space: el.clientHeight - parseFloat(c.paddingTop) - parseFloat(c.paddingBottom) };
});
// still for two frames in a row: the observers have run and drawn
const still = (page) => page.evaluate(() => new Promise((done) => {
  const d = document.querySelector("#modal .dialog");
  let last = "", same = 0;
  const step = () => {
    const r = d.getBoundingClientRect(), now = r.top + "," + r.height;
    same = now === last && !d.getAnimations().length ? same + 1 : 0;
    last = now;
    if (same >= 2) return done();
    requestAnimationFrame(step);
  };
  requestAnimationFrame(step);
}));
const centred = (b, at) => assert(Math.abs(b.top - b.bottom) <= 1.5 && b.top >= -0.5, `${at}: centred ${JSON.stringify(b)}`);
const whole = (b, at) => assert(b.height >= Math.min(b.wants, b.space) - 1.5, `${at}: not squeezed ${JSON.stringify(b)}`);

const sizes = [[false, 1000], [false, 560], [true, 390]];
const langs = ["en", "zh", "zh-TW", "ja", "de"];
for (const [engine, browserType] of [["chromium", chromium], ["webkit", webkit]]) {
  if (process.env.BROWSER && process.env.BROWSER !== engine) continue;
  test(engine + ": a dialog stays centred as the window is made shorter and taller", async (t) => {
    const browser = await browserType.launch();
    t.after(() => browser.close());
    for (const [web, width] of sizes) for (const lang of langs) for (const pressed of [true, false]) {
      const at = `${lang} ${web ? "web " : ""}${width}${pressed ? " pressed" : ""}`;
      await t.test(at, async (st) => {
        const context = await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
        st.after(() => context.close());
        const page = await context.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, web));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "MonkeyCode" }).first().click();
        await page.locator(`#modal .editor .acc[data-account-id="${users[1]}"]`).waitFor();
        await page.waitForFunction(() => !loginUsage.monkeycode?.loading);
        await still(page);
        const tall = await box(page);
        centred(tall, at + " opened at 1000");
        assert(tall.top > 60, `${at}: room above at 1000, so a shorter window can show it whole ${JSON.stringify(tall)}`);
        // the reader presses in it (a field, a fold): from here it holds
        if (pressed) await page.locator("#modal .editor .ehead").dispatchEvent("pointerdown");

        // shorter, still room for all of it
        const fits = Math.ceil(tall.height + (1000 - tall.space) + 24);
        await page.setViewportSize({ width, height: fits });
        await still(page);
        const short = await box(page);
        centred(short, `${at} at ${fits}`);
        whole(short, `${at} at ${fits}`);
        assert(Math.abs(short.height - tall.height) <= 1.5, `${at} at ${fits}: as tall as it opened ${JSON.stringify({ tall, short })}`);

        // shorter than it: the window's whole height, scrolling inside
        const cut = Math.max(320, Math.floor(tall.height * 0.6 + (1000 - tall.space)));
        await page.setViewportSize({ width, height: cut });
        await still(page);
        const small = await box(page);
        assert(small.top <= 1.5 && small.bottom <= 1.5, `${at} at ${cut}: fills the window ${JSON.stringify(small)}`);

        // tall again: centred at its own height
        await page.setViewportSize({ width, height: 1000 });
        await still(page);
        const back = await box(page);
        centred(back, `${at} back at 1000`);
        whole(back, `${at} back at 1000`);

        // and a press still holds it while its content grows
        await page.locator("#modal .editor .ehead").dispatchEvent("pointerdown");
        await page.evaluate(() => { const b = document.querySelector("#modal .editor .ebody"), n = document.createElement("div"); n.style.cssText = "grid-column:1/-1;height:120px"; b.append(n); });
        await still(page);
        const grown = await box(page);
        assert(Math.abs(grown.top - back.top) <= 1, `${at}: a press holds its top as it grows ${JSON.stringify({ back, grown })}`);
        assert.deepEqual(errors, []);
      });
    }
  });
}
