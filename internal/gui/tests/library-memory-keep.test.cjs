// Run with Node's test runner and Playwright on the module path; see README.md.
// "Keep what is learned at once" (#8712): while conversations are read
// into memory, Advanced below the Memory card holds a switch that puts
// what is learned in use at once instead of To review. It is there with
// the summary out of the instructions too, folded while off, open while
// on; switched, it sends keep with the row's own {on, model}, and the
// row's line says what the last read put in use, or left To review, as
// that read did it (kept). Off, the line says what agents use. Every language, wide and narrow, Chromium and
// WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/mem";
const library = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", icon: "", instructions: `${HOME}/.claude/CLAUDE.md` }],
  instructions: { shared: "", sets: [{ id: "default", name: "", on: true, text: "" }], agents: [] },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
};
const mem = () => ({
  memories: [{ id: "m1", text: "Uses pnpm for now", kind: "preference", scope: "global", origin: "inferred", status: "candidate", created: "2026-11-03T10:00:00Z", updated: "2026-11-03T10:00:00Z" }],
  projects: {}, digest: false, agents: [],
});
const distill = (on, keep) => ({
  on, model: "", auto: "dt/small", running: false, efforts: [], effort: "", effortNow: "", days: 0, ranges: [7, 30, 90, 365, -1],
  models: [{ id: "dt/small", name: "Small", providerName: "DT" }],
  last: new Date(Date.now() - 5 * 60e3).toISOString(), read: 3, added: 2, ...(keep ? { keep } : {}),
});

function server(lang, dist, sent) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: library });
    if (url.pathname === "/api/memory/distill/run") {
      sent.push({ run: true });
      // a run reads with Keep as it is then, and says which it did
      Object.assign(dist, { last: new Date().toISOString(), added: 2, kept: !!dist.keep });
      return route.fulfill({ json: dist });
    }
    if (url.pathname === "/api/memory/distill") {
      if (route.request().method() === "POST") {
        const body = route.request().postDataJSON();
        sent.push(body);
        dist.on = body.on;
        if ("keep" in body) {
          if (body.keep) dist.keep = true;
          else delete dist.keep;
        }
      }
      return route.fulfill({ json: dist });
    }
    if (url.pathname === "/api/memory/dream" || url.pathname === "/api/memory/semantic") return route.fulfill({ json: { on: false } });
    if (url.pathname === "/api/memory") return route.fulfill({ json: mem() });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the switch's name, and what the row's line says after a read: to review, in use
const words = {
  en: { keep: "Keep what is learned at once", review: /2 new to review/, inUse: /2 new in use/, off: "Agents use what you keep, or what a second conversation says too." },
  zh: { keep: "学到的直接保留", review: /2 条新的待确认/, inUse: /2 条新的使用中/, off: "你保留的，或另一个对话也提到的，Agent 才会用到。" },
  "zh-TW": { keep: "學到的直接保留", review: /2 條新的待確認/, inUse: /2 條新的使用中/, off: "你保留的，或另一個對話也提到的，Agent 才會用到。" },
  ja: { keep: "学んだことをすぐに残す", review: /新しい確認待ち 2 件/, inUse: /新しい使用中 2 件/, off: "エージェントが使うのは、残したものと、別の会話でも出てきたものです。" },
  de: { keep: "Gelerntes sofort behalten", review: /2 neu zu prüfen/, inUse: /2 neu in Verwendung/, off: "Agenten nutzen, was du behältst oder was eine zweite Unterhaltung auch sagt." },
};

const view = "#view-library";
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Keep what is learned at once, under the Memory card's Advanced", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const w = words[lang];
        const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "memory"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const sent = [];
        const dist = distill(false);
        await page.route("**/*", server(lang, dist, sent));
        const open = async () => {
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          await page.locator(`${view} .lib-memdistill`).waitFor();
        };
        await open();
        const drow = page.locator(`${view} .lib-memdistill`);
        const more = page.locator(`${view} details.lib-memmore`);
        const keep = more.locator(".lib-memkeep");

        // not reading, summary off: no Advanced; the line says what agents use
        assert.equal(await more.count(), 0, "Advanced with nothing in it");
        assert.ok((await drow.locator(".sub").textContent()).includes(w.off), "the off line");

        // reading: Advanced is there, folded, with the switch off and
        // nothing of the summary's
        await drow.locator("button.lib-switch").click();
        await more.waitFor();
        assert.deepEqual(sent.at(-1), { on: true, model: "" });
        assert.equal(await more.getAttribute("open"), null, "Advanced open with Keep off");
        assert.equal(await page.locator(`${view} .lib-memcard .lib-memkeep`).count(), 0, "the switch in the card");
        assert.equal(await more.locator(".lib-memwhy").count(), 0, "the summary's reasons with the summary off");
        assert.match(await drow.locator(".sub").textContent(), w.review);
        await more.locator("summary").click();
        assert.equal((await keep.locator(".name").textContent()).trim(), w.keep);
        assert.equal(await keep.locator("button.lib-switch").getAttribute("aria-checked"), "false");
        assert.equal(await keep.locator(".sub").count(), 0, "a line under the switch");
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "the page scrolls sideways");
        const card = await page.locator(`${view} .lib-memcard`).boundingBox();
        const sw = await keep.locator("button.lib-switch").boundingBox();
        assert.ok(sw.x + sw.width <= card.x + card.width + 1, "the switch is cut off");

        // on: sent with the row's own on and model; the last read's
        // still waited To review, and the next one's are in use
        await keep.locator("button.lib-switch").click();
        await page.waitForFunction(() => document.querySelector("#view-library .lib-memkeep button.lib-switch")?.getAttribute("aria-checked") === "true");
        assert.deepEqual(sent.at(-1), { on: true, model: "", keep: true });
        assert.match(await drow.locator(".sub").textContent(), w.review);
        await drow.locator(".lib-distnow").click();
        assert.deepEqual(sent.at(-1), { run: true });
        await drow.locator(".sub", { hasText: w.inUse }).waitFor();

        // a fresh load: Advanced open while Keep is on
        await open();
        await keep.waitFor();
        assert.notEqual(await more.getAttribute("open"), null, "Advanced folded with Keep on");
        assert.equal(await keep.locator("button.lib-switch").getAttribute("aria-checked"), "true");

        // off again: the next read's wait To review
        await keep.locator("button.lib-switch").click();
        await page.waitForFunction(() => document.querySelector("#view-library .lib-memkeep button.lib-switch")?.getAttribute("aria-checked") === "false");
        assert.deepEqual(sent.at(-1), { on: true, model: "", keep: false });
        await drow.locator(".lib-distnow").click();
        await drow.locator(".sub", { hasText: w.review }).waitFor();

        // reading switched off: Advanced goes with it
        await drow.locator("button.lib-switch").click();
        await more.waitFor({ state: "detached" });
        assert.deepEqual(sent.at(-1), { on: false, model: "" });
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
