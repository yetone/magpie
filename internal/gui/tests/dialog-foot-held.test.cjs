// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider's editor as tall as the window, its fields scrolled to their
// end: picking Direct for a proxy that was Custom takes the login's row
// away, which let the fields down by its height under the pointer, the
// option just clicked with them (#7100, #10709). The option stays where it
// is and the dialog gives the row up at its foot; it never gets shorter than
// half the window, and leaves no empty strip over its bar. Custom again and
// a press on the bar move nothing either, and Advanced folded and opened
// again has the height it had. In every language, at a window's and a
// phone's width, in Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const codex = {
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
  proxy: "http://10.0.0.2:7890",
};

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [codex], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const [width, height] of [[900, 760], [420, 640]]) {
      test(`${engine} ${lang} ${width}x${height}: fields fewer at the end of the scroll stay where they are`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Codex" }).first().click();
        const adv = page.locator(".editor details.advanced");
        await adv.waitFor({ state: "attached" });
        if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
        const tr = (k) => page.evaluate((k) => t(k), k);
        const opt = async (k) => page.locator(".editor .proxy-mode .opt", { hasText: await tr(k) });
        const direct = await opt("Direct"), custom = await opt("Custom"), login = page.locator(".editor .proxy-url");
        await login.waitFor();
        const read = (b) => b.evaluate((b) => {
          const d = document.querySelector("#modal").firstElementChild, body = b.closest(".ebody"), bar = d.querySelector(".bar");
          const r = (e) => e.getBoundingClientRect();
          const m = getComputedStyle(d.parentElement), room = d.parentElement.clientHeight - parseFloat(m.paddingTop) - parseFloat(m.paddingBottom);
          return { half: room / 2, at: r(b).top, bar: r(bar).top, foot: r(d).bottom, h: r(d).height, body: r(body).bottom,
            // the room under the last field, over the body's foot
            under: r(body).bottom - Math.max(...[...body.children].filter((e) => e.offsetHeight).map((e) => r(e).bottom)),
            left: body.scrollHeight - body.clientHeight - body.scrollTop, scrolls: body.scrollHeight - body.clientHeight };
        });
        // two frames: a change is held by the first, seen in the second
        const drawn = () => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(r, 50)))));
        await direct.scrollIntoViewIfNeeded();
        await direct.evaluate((b) => { const e = b.closest(".ebody"); e.scrollTop = e.scrollHeight; });
        await drawn();
        const was = await read(direct);
        assert.ok(was.scrolls > 40 && was.left < 1, `its fields scroll, and are at their end: ${JSON.stringify(was)}`);
        assert.ok(was.at > 0 && was.at < was.bar, "Direct is in sight there");

        await direct.click();
        await login.waitFor({ state: "hidden" });
        await drawn();
        const now = await read(direct);
        assert.ok(Math.abs(now.at - was.at) <= 1, `Direct moved from ${was.at} to ${now.at}`);
        assert.ok(now.h >= now.half - 1, `the dialog keeps half its room: ${now.h} of ${now.half * 2}`);
        assert.ok(Math.abs(now.under - was.under) <= 1.5, `no empty strip under the fields: ${was.under} to ${now.under}`);
        assert.ok(now.bar >= now.body - 1 && now.foot <= height + 1, `the bar is whole under the fields: ${JSON.stringify(now)}`);
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `foot-${engine}-${lang}-${width}.png`) });

        // the row back: Custom stays where it was clicked
        const c0 = await read(custom);
        await custom.click();
        await login.waitFor();
        await drawn();
        const c1 = await read(custom);
        assert.ok(Math.abs(c1.at - c0.at) <= 1, `Custom moved from ${c0.at} to ${c1.at}`);

        // and Direct again, then a button of the bar held down: it stays
        const d0 = await read(direct);
        await direct.click();
        await login.waitFor({ state: "hidden" });
        await drawn();
        const d1 = await read(direct);
        assert.ok(Math.abs(d1.at - d0.at) <= 1, `Direct moved from ${d0.at} to ${d1.at}`);
        const save = await page.locator(".editor .bar button.primary, .editor .bar button").last().boundingBox();
        await page.mouse.move(save.x + save.width / 2, save.y + save.height / 2);
        await page.mouse.down();
        // something in the dialog drawn again meanwhile, a label of its bar
        await page.evaluate(() => document.querySelector("#modal .bar").classList.toggle("drawn-again"));
        await drawn();
        const p = await read(direct);
        assert.ok(Math.abs(p.bar - d1.bar) <= 1 && Math.abs(p.h - d1.h) <= 1, `the bar moved under the press: ${JSON.stringify([d1, p])}`);
        await page.mouse.move(2, 2);
        await page.mouse.up();

        // Advanced folded, which leaves few fields, and opened by the same
        // press: they have their room back
        await custom.click();
        await login.waitFor();
        const fold = adv.locator(":scope > summary");
        await fold.evaluate((s) => { const b = s.closest(".ebody"); b.scrollTop += s.getBoundingClientRect().top - b.getBoundingClientRect().top - 60; });
        await drawn();
        const tall = await read(fold);
        await fold.click();
        await login.waitFor({ state: "hidden" });
        await drawn();
        const shut = await read(fold);
        assert.ok(shut.h < tall.h - 40, `folded, the dialog is shorter: ${tall.h} to ${shut.h}`);
        assert.ok(shut.h >= shut.half - 1, `and keeps half its room: ${shut.h} of ${shut.half * 2}`);
        await fold.click();
        await login.waitFor();
        await drawn();
        const open = await read(fold);
        assert.ok(Math.abs(open.at - shut.at) <= 1, `Advanced moved from ${shut.at} to ${open.at}`);
        assert.ok(Math.abs(open.h - tall.h) <= 1, `opened again, the dialog is ${open.h} tall, not ${tall.h}`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
