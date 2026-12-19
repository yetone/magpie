// Run with Node's test runner and Playwright on the module path; see README.md.
// windy on Discord: "is there a way to take a skill out of the Library? I
// only found the add". A skill's row has its trash only on hover; its
// sheet, which a click on the row opens, had Edit and Close and nothing
// to take it out, while every other kind's editor has Remove from the
// library. The sheet has it now, and it asks first as the row's trash
// does. A skill whose folder is gone from the library opens to its read
// error; its sheet has Remove from the library too, and the question
// says only that it goes from the library and the agents: no folder is
// named, no backup offered, nothing put back. In every language, in
// Chromium and WebKit, wide and narrow; a click never scrolls the page.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/windy";
const LIB = `${HOME}/.config/magpie/library`;
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills` });
const lib = () => ({
  dir: LIB, backups: `${HOME}/.config/magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], newSkills: [],
  skills: [
    { name: "writer", description: "Write release notes people read", kind: "github", source: "https://github.com/acme/skills", agents: ["claude", "codex"] },
    // handed over from ~/.agents/skills, and its folder gone since
    { name: "orca-cli", missing: true, agents: ["claude"], back: ["claude"] },
  ],
});

function server(lang, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib() });
    if (url.pathname === "/api/library/skill") {
      if (url.searchParams.get("name") === "orca-cli") return route.fulfill({ status: 500, contentType: "text/plain", body: `open ${LIB}/skills/orca-cli/SKILL.md: no such file or directory` });
      return route.fulfill({ json: { file: "SKILL.md", text: "---\nname: writer\n---\n\n# Writer\n", path: `${LIB}/skills/writer`, files: ["SKILL.md"] } });
    }
    if (url.pathname.startsWith("/api/library/skills/")) {
      posts.push({ what: url.pathname.split("/").pop(), body: req.postDataJSON() });
      return route.fulfill({ json: { ...lib(), result: { changed: ["claude"] } } });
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
  en: { rm: "Remove from the library", yes: "Remove", gone: "Its folder is gone from the library", said: "It will be removed from the library and the agents it was given to." },
  zh: { rm: "从资源库移除", yes: "移除", gone: "它的文件夹已不在资源库中", said: "这将从资源库及使用它的 Agent 中移除它。" },
  "zh-TW": { rm: "從資源庫移除", yes: "移除", gone: "它的資料夾已不在資源庫中", said: "這將從資源庫及使用它的 Agent 中移除它。" },
  ja: { rm: "ライブラリから削除", yes: "削除", gone: "フォルダがライブラリから消えています", said: "ライブラリと使用中のエージェントから削除されます。" },
  de: { rm: "Aus der Bibliothek entfernen", yes: "Entfernen", gone: "Sein Ordner fehlt in der Bibliothek", said: "Es wird aus der Bibliothek und den Agenten entfernt, denen es zugewiesen wurde." },
};

// what of the sheet lies outside the dialog, and how far the page scrolled
const past = (page) => page.evaluate(() => {
  const d = document.querySelector("#modal .dialog"), r = d.getBoundingClientRect();
  return [...d.querySelectorAll("button")].filter((b) => {
    const x = b.getBoundingClientRect();
    return x.width > 0 && (x.left < r.left - 1 || x.right > r.right + 1);
  }).map((b) => b.textContent);
});
const scrolled = (page) => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop && !e.closest("#modal")).length + document.scrollingElement.scrollTop);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    test(`${engine} ${lang}: a skill is taken out of the library from its sheet, one whose folder is gone too`, async (t) => {
      const browser = await (engine === "webkit" ? webkit : chromium).launch();
      t.after(() => browser.close());
      for (const width of [1180, 420]) {
        const page = await browser.newPage({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        await page.addInitScript(() => { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); });
        const posts = [];
        await page.route("**/*", server(lang, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();

        // an ordinary skill: its sheet's Remove asks first
        await page.locator("#view-library .lib-skill .who").filter({ hasText: "writer" }).first().click();
        const sheet = page.locator("#modal .lib-skillfile");
        await sheet.locator(".lib-mdview").waitFor();
        const rm = sheet.getByRole("button", { name: w.rm, exact: true });
        await rm.waitFor();
        assert.deepEqual(await past(page), [], `${width}px`);
        const before = await scrolled(page);
        await rm.click();
        let ask = page.locator("#modal .editor").filter({ has: page.locator(".ehead b", { hasText: "writer" }) }).last();
        await ask.getByRole("button", { name: w.yes, exact: true }).click();
        await page.waitForFunction(() => !document.querySelector("#modal .editor"));
        assert.deepEqual(posts.map((p) => [p.what, p.body.name, !!p.body.delete]), [["remove", "writer", false]]);
        assert.equal(await scrolled(page), before);

        // its folder gone: the row says so, the sheet opens to the read's
        // error, and Remove there says nothing of a folder or a backup
        posts.length = 0;
        const gone = page.locator("#view-library .lib-skill").filter({ hasText: "orca-cli" }).first();
        assert.equal((await gone.locator(".who .sub").first().textContent()).trim(), w.gone);
        await gone.locator(".who").click();
        await sheet.locator("pre.lib-md", { hasText: "no such file" }).waitFor();
        await sheet.getByRole("button", { name: w.rm, exact: true }).click();
        ask = page.locator("#modal .editor").filter({ has: page.locator(".ehead b", { hasText: "orca-cli" }) }).last();
        await ask.locator(".lib-confirm").first().waitFor();
        assert.deepEqual((await ask.locator(".lib-confirm").allTextContents()).map((s) => s.trim()), [w.said]);
        assert.equal(await ask.locator(".lib-keepbox").count(), 0, "a backup is offered of a folder that is gone");
        assert.equal(await ask.locator(".lib-putback").count(), 0, "put back is offered with nothing to put back");
        assert.deepEqual(await past(page), [], `${width}px`);
        await ask.getByRole("button", { name: w.yes, exact: true }).click();
        await page.waitForFunction(() => !document.querySelector("#modal .editor"));
        assert.deepEqual(posts.map((p) => [p.what, p.body]), [["remove", { name: "orca-cli" }]]);
        await page.close();
      }
    });
  }
}
