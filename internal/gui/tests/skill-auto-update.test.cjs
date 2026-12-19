// Run with Node's test runner and Playwright on the module path; see README.md.
// 0xYaCo on X: "skill 能自动化升级吗？". The Skills tab has a switch, Update
// by themselves, under the Advanced of its router part (the tab's settings
// are there since the tab is in parts), whether or not a skill came from
// GitHub or git: it posts skills/auto-update and shows the state the library answers.
// The switch stays after it is off and with no skill to update from GitHub
// or git (TrongChen, #8487: off, it couldn't be found again). In every
// language, in Chromium and WebKit. No backend: the API is faked here.
// CHENGJIAHEGOXIS on X: switched on, the skills kept their old content.
// Switching on looks at once, and a check while it is on updates what it
// finds: the page says which skills that updated.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/yaco";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills` });
const gh = (name) => ({ name, description: name + " skill", kind: "github", source: `https://github.com/anthropics/skills/tree/HEAD/skills/${name}`, agents: ["claude"] });
const mine = (name) => ({ name, description: name + " of mine", kind: "folder", source: `${HOME}/skills/${name}`, agents: ["claude"] });
const lib = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code")],
  instructions: { agents: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], newSkills: [],
  checkDue: false, autoUpdateSkills: st.on,
  skills: st.github ? [gh("pdf"), gh("docx"), mine("notes")] : [mine("notes"), mine("todo")],
});

function server(lang, posts, st) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib(st) });
    if (url.pathname.startsWith("/api/library/skills/")) {
      const what = url.pathname.split("/").pop(), body = req.postDataJSON();
      posts.push({ what, body });
      if (what === "auto-update") st.on = body.on;
      // switched on, the library looked at once and updated pdf; a check
      // with it on updated docx and pdf
      const updated = what === "auto-update" && body.on && st.github ? ["pdf"] : what === "check" && st.on && st.github ? ["docx", "pdf"] : [];
      return route.fulfill({ json: { ...lib(st), result: { changed: [], updated } } });
    }
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { name: "Update by themselves", on: "pdf is updated · Skills update by themselves now", onNone: "Skills update by themselves now", off: "Skills wait for you to update them now", check: "updated: docx, pdf" },
  zh: { name: "自动更新", on: "pdf 已更新 · 技能现在会自动更新", onNone: "技能现在会自动更新", off: "技能现在等你手动更新", check: "已更新：docx, pdf" },
  "zh-TW": { name: "自動更新", on: "pdf 已更新 · 技能現在會自動更新", onNone: "技能現在會自動更新", off: "技能現在等你手動更新", check: "已更新：docx, pdf" },
  ja: { name: "自動で更新", on: "pdf を更新しました · スキルは自動で更新されるようになりました", onNone: "スキルは自動で更新されるようになりました", off: "スキルは手動で更新するようになりました", check: "更新しました：docx, pdf" },
  de: { name: "Selbst aktualisieren", on: "pdf wurde aktualisiert · Skills aktualisieren sich jetzt selbst", onNone: "Skills aktualisieren sich jetzt selbst", off: "Skills warten jetzt, bis du sie aktualisierst", check: "aktualisiert: docx, pdf" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Skills tab's Update by themselves switch", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) {
      await t.test(lang, async () => {
        const w = words[lang], posts = [], st = { on: false, github: true };
        const ctx = await browser.newContext({ viewport: { width: 400, height: 900 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posts, st));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        // the Advanced is in the router's part, the one the tab opens on; the list's
        // ⋯ (Check for updates) in the library's
        const part = async (k) => {
          await v.locator(`.lib-skillparts .opt[data-seg="${k}"]`).click();
          await v.locator(`.lib-skillparts .opt[data-seg="${k}"][aria-pressed="true"]`).waitFor();
        };
        const row = v.locator(".lib-skillauto .lib-row");
        // under Advanced, folded while it is off (jtbbtnt54249 on X): the
        // page reads simple, and the switch is one click away
        const more = v.locator(".lib-skillmore");
        await more.waitFor({ state: "attached" });
        assert.equal(await more.evaluate((d) => d.open), false, "Advanced folded while every setting is its default");
        assert.equal(await row.isVisible(), false, "the switch shown with Advanced folded");
        await more.locator("> summary").click();
        await row.waitFor();
        assert.equal((await row.locator(".name").textContent()).trim(), w.name);
        const sw = row.locator('[role="switch"]');
        assert.equal(await sw.getAttribute("aria-checked"), "false");
        assert.equal(await sw.getAttribute("aria-label"), w.name);
        // the row fits a narrow window
        const box = await row.boundingBox();
        assert(box.x >= 0 && box.x + box.width <= 400, `row out of the window: ${JSON.stringify(box)}`);

        await sw.click();
        await page.waitForFunction((x) => document.querySelector("#status").textContent.trim() === x, w.on);
        await page.waitForFunction(() => document.querySelector('.lib-skillauto [role="switch"]')?.getAttribute("aria-checked") === "true");
        // a check while it is on says what it updated
        await part("library");
        assert.equal(await v.locator(".lib-skillmore").count(), 0, "the router's Advanced in the library's part");
        await v.locator(".lib-skillshead .lib-barmore").click();
        await page.locator(".row-menu .rm-item.lib-check").click();
        await page.waitForFunction((x) => document.querySelector("#status").textContent.trim().startsWith(x), w.check);
        await part("router");
        await more.waitFor({ state: "attached" });
        if (!(await more.evaluate((d) => d.open))) await more.locator("> summary").click();
        await v.locator('.lib-skillauto [role="switch"]').click();
        await page.waitForFunction((x) => document.querySelector("#status").textContent.trim() === x, w.off);
        assert.deepEqual(posts, [{ what: "auto-update", body: { on: true } }, { what: "check", body: {} }, { what: "auto-update", body: { on: false } }]);

        // off and nothing from GitHub or git: the setting stays visible and
        // can be switched on before a source is added
        st.github = false;
        await page.reload();
        await page.locator('button[data-view="library"]').click();
        await v.locator('.lib-skillparts .opt[data-seg="router"][aria-pressed="true"]').waitFor();
        await more.waitFor({ state: "attached" });
        const local = v.locator(".lib-skillauto .lib-row");
        await v.locator(".lib-skillmore > summary").click();
        await local.waitFor();
        assert.equal(await local.locator('[role="switch"]').getAttribute("aria-checked"), "false");
        const beforeLocal = posts.length;
        await local.locator('[role="switch"]').click();
        await page.waitForFunction((x) => document.querySelector("#status").textContent.trim() === x, w.onNone);
        assert.deepEqual(posts.slice(beforeLocal), [{ what: "auto-update", body: { on: true } }]);
        await local.locator('[role="switch"]').click();
        await page.waitForFunction((x) => document.querySelector("#status").textContent.trim() === x, w.off);

        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
