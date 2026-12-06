// Run with Node's test runner and Playwright on the module path; see README.md.
// KwenSiu on X: omp's plugins managed in the Library, beside Claude's
// plugins and Pi's packages. The omp plugins tab, under One agent, lists
// each omp (the default one and each profile) with its plugins: a
// switch each, their version and kind as tags, a profile whose files
// can't be read says so and lists nothing. One field installs, asking
// which omp when there are several; the bin icon uninstalls after a
// confirm. In every language, both engines, at a phone's width too. No
// backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openLibTab } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/kwen";
const lib = (omp = true) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    { id: "codex", name: "Codex", icon: "", skills: `${HOME}/.codex/skills` },
    ...(omp ? [
      { id: "omp", name: "omp", icon: "omp", skills: `${HOME}/.omp/agent/skills` },
      { id: "omp#work", name: "omp · work", icon: "omp", skills: `${HOME}/.omp/profiles/work/agent/skills` },
      { id: "omp#lab", name: "omp · lab", icon: "omp", skills: `${HOME}/.omp/profiles/lab/agent/skills` },
    ] : []),
  ],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});
const ompView = (on, installed) => ({
  omps: [
    {
      id: "omp", name: "omp", dir: `${HOME}/.omp/plugins`, cli: true,
      plugins: [
        { id: "omp-lsp", version: "1.2.0", about: "Language servers", on },
        { id: "review@mk", version: "2.0.0", marketplace: true, on: true },
        { id: "mine", version: "0.0.1", linked: true, on: true },
      ],
    },
    { id: "omp#work", name: "omp · work", dir: `${HOME}/.omp/profiles/work/plugins`, cli: true, plugins: installed ? [{ id: "omp-new", version: "1.0.0", on: true }] : [] },
    { id: "omp#lab", name: "omp · lab", dir: `${HOME}/.omp/profiles/lab/plugins`, cli: true, err: "omp-plugins.lock.json: unexpected end of JSON input", plugins: [] },
  ],
});

function server(lang, calls, withOmp = true) {
  let on = false, installed = false;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib(withOmp) });
    if (url.pathname === "/api/library/omp") {
      if (req.method() === "POST") {
        const b = req.postDataJSON();
        calls.push(["set", b]);
        on = b.on;
      }
      return route.fulfill({ json: ompView(on, installed) });
    }
    if (url.pathname === "/api/library/omp/install") {
      calls.push(["install", req.postDataJSON()]);
      installed = true;
      return route.fulfill({ json: ompView(on, installed) });
    }
    if (url.pathname === "/api/library/omp/remove") {
      calls.push(["remove", req.postDataJSON()]);
      return route.fulfill({ json: ompView(on, installed) });
    }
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
  en: { tab: "omp plugins", market: "Marketplace", linked: "Linked", none: "No plugins yet.", on: "omp-lsp is on for omp: omp loads it when it next starts", installed: "omp-new@1.0.0 is installed in omp · work: omp loads it when it next starts", remove: "Remove", removed: "omp-lsp removed from omp", unread: "magpie couldn't read ~/.omp/profiles/lab/plugins" },
  zh: { tab: "omp 插件", market: "插件市场", linked: "已链接", none: "还没有插件。", on: "omp-lsp 已为 omp 打开：omp 下次启动时加载它", installed: "omp-new@1.0.0 已安装到 omp · work：omp 下次启动时加载", remove: "移除", removed: "已从 omp 移除 omp-lsp", unread: "magpie 无法读取 ~/.omp/profiles/lab/plugins" },
  "zh-TW": { tab: "omp 外掛", market: "外掛市集", linked: "已連結", none: "還沒有外掛。", on: "omp-lsp 已為 omp 開啟：omp 下次啟動時載入它", installed: "omp-new@1.0.0 已安裝到 omp · work：omp 下次啟動時載入", remove: "移除", removed: "已從 omp 移除 omp-lsp", unread: "magpie 無法讀取 ~/.omp/profiles/lab/plugins" },
  ja: { tab: "omp プラグイン", market: "マーケットプレイス", linked: "リンク", none: "プラグインはまだありません。", on: "omp で omp-lsp をオンにしました。omp は次回起動時に読み込みます", installed: "omp-new@1.0.0 を omp · work にインストールしました。omp の次回起動時に読み込まれます", remove: "削除", removed: "omp から omp-lsp を削除しました", unread: "magpie は ~/.omp/profiles/lab/plugins を読めなかった" },
  de: { tab: "omp-Plugins", market: "Marktplatz", linked: "Verknüpft", none: "Noch keine Plugins.", on: "omp-lsp ist für omp an: omp lädt es beim nächsten Start", installed: "omp-new@1.0.0 ist in omp · work installiert: omp lädt es beim nächsten Start", remove: "Entfernen", removed: "omp-lsp aus omp entfernt", unread: "magpie konnte ~/.omp/profiles/lab/plugins nicht lesen" },
};

const statusIs = async (page, want) => {
  await page.waitForFunction((want) => document.querySelector("#status").textContent === want, want).catch(() => {});
  assert.equal(await page.locator("#status").textContent(), want);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": each omp's plugins are listed, switched, installed and removed", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const open = async (lang, width, calls, withOmp) => {
      const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, calls, withOmp));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      return { ctx, page };
    };
    for (const lang of Object.keys(words)) for (const width of [980, 380]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = words[lang], calls = [];
        const { ctx, page } = await open(lang, width, calls, true);
        const v = page.locator("#view-library");
        await openLibTab(page, w.tab);
        const lists = v.locator(".lib-list.lib-omp");
        await lists.first().waitFor();
        assert.deepEqual(await v.locator(".lib-omp-head .label").allTextContents(), ["omp", "omp · work", "omp · lab"]);
        const def = lists.nth(0), work = lists.nth(1), lab = lists.nth(2);
        assert.equal(await work.textContent(), w.none);
        // a profile whose files can't be read lists nothing
        if (w.unread) assert((await lab.textContent()).startsWith(w.unread), await lab.textContent());
        assert.equal(await lab.locator(".lib-row").count(), 0);
        const row = (list, id) => list.locator(`.lib-omp-row[data-id="${id}"]`);
        assert.deepEqual(await row(def, "omp-lsp").locator(".lib-tag").allTextContents(), ["v1.2.0"]);
        assert.deepEqual(await row(def, "review@mk").locator(".lib-tag").allTextContents(), ["v2.0.0", w.market]);
        assert.deepEqual(await row(def, "mine").locator(".lib-tag").allTextContents(), ["v0.0.1", w.linked]);
        assert.equal(await row(def, "omp-lsp").getByRole("switch").getAttribute("aria-checked"), "false");

        await row(def, "omp-lsp").getByRole("switch").click();
        await statusIs(page, w.on);
        assert.equal(await row(def, "omp-lsp").getByRole("switch").getAttribute("aria-checked"), "true");

        // the field installs, into the omp picked: not the one unread
        const field = v.locator(".lib-omp-add input");
        await field.fill("omp-new@1.0.0");
        await field.press("Enter");
        const items = page.locator(".proto-menu .pm-item .pm-name");
        await items.first().waitFor();
        assert.deepEqual(await items.allTextContents(), ["omp", "omp · work"]);
        await page.locator(".proto-menu .pm-item").nth(1).click();
        await statusIs(page, w.installed);
        await row(work, "omp-new").waitFor();
        assert.equal(await field.inputValue(), "");

        // the bin asks first
        await row(def, "omp-lsp").locator(".lib-omp-rm").click();
        const go = page.locator(".lib-rmone .bar button.primary");
        await go.waitFor();
        assert.equal((await go.textContent()).trim(), w.remove);
        await go.click();
        if (w.removed) await statusIs(page, w.removed);
        await page.waitForFunction(() => !document.querySelector(".lib-rmone"));
        assert.deepEqual(calls, [
          ["set", { omp: "omp", id: "omp-lsp", on: true }],
          ["install", { omp: "omp#work", source: "omp-new@1.0.0" }],
          ["remove", { omp: "omp", id: "omp-lsp" }],
        ]);
        // nothing runs off the side at a phone's width
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over <= 0, `the page scrolls sideways by ${over}px`);
        await ctx.close();
      });
    }
    // with no omp, no tab
    await t.test("no omp, no tab", async () => {
      const { ctx, page } = await open("en", 980, [], false);
      const v = page.locator("#view-library");
      await v.locator(".lib-tabs > button").first().waitFor({ state: "attached" });
      await page.waitForFunction(() => [...document.querySelectorAll("#view-library .lib-tabs > button")].some((b) => b.dataset.seg === "plugins"));
      assert.equal(await v.locator('.lib-tabs > button[data-seg="omp"]').count(), 0);
      await ctx.close();
    });
    assert.deepEqual(errors, []);
  });
}
