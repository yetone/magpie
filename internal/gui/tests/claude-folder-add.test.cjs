// Run with Node's test runner and Playwright on the module path; see README.md.
// FremontDango on Discord: several Claude Code instances from magpie. The
// Claude Code row's menu has "Add another Claude Code…" (no other row's
// has); it asks a name after a fixed ~/.claude-, Add stays off until the
// name is one the server takes, and Enter posts agents/claude-folder with
// the name alone. The row that comes back is shown, under Not set up
// opened when that is where it is, and its menu starts it: Open in
// terminal and Copy launch command, the server's line as it is. A name
// the server refuses is said in the dialog, in the reader's language. In
// every language, wide and narrow. The tray panel's menu has no such
// item. No backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const options = ["magpie/relay/m1"].map((m) => ({ value: m, label: "Label " + m, ref: "relay/m1" }));
const claude = { id: "claude", name: "Claude Code", icon: "generic", path: "/fixture/claude", wired: true, terminal: true, command: "'/fixture/claude'", fields: [{ key: "model", label: "model", value: "magpie/relay/m1", options }] };
const codex = { id: "codex", name: "Codex", icon: "generic", path: "/fixture/codex", wired: true, terminal: true, command: "'/fixture/codex'", fields: [{ key: "model", label: "model", value: "magpie/relay/m1", options }] };
const team = { id: "claude#team", name: "Claude Code · team", icon: "generic", path: "~/.claude-team/settings.json", terminal: true, command: "CLAUDE_CONFIG_DIR=~/.claude-team claude", fields: [{ key: "model", label: "model", value: "", options }] };

function server(lang, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    const settings = { lang, theme: "light" };
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [claude, codex], profiles: [], settings });
    if (url.pathname === "/api/agents/claude-folder") {
      const body = JSON.parse(req.postData());
      posts.push([url.pathname, body]);
      if (body.name !== "team") return json({ error: "That name is taken" }, 400);
      return json({ agents: [claude, codex, team], profiles: [], settings, added: "claude#team" });
    }
    if (url.pathname === "/api/copy") { posts.push([url.pathname, JSON.parse(req.postData())]); return route.fulfill({ status: 204, body: "" }); }
    if (url.pathname === "/api/agents/open") { posts.push([url.pathname, JSON.parse(req.postData())]); return route.fulfill({ status: 204, body: "" }); }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { add: "Add another Claude Code…", title: "Add another Claude Code", button: "Add", taken: "That name is taken", open: "Open in terminal", copy: "Copy launch command" },
  zh: { add: "再添加一个 Claude Code…", title: "再添加一个 Claude Code", button: "添加", taken: "这个名字已被占用", open: "在终端中打开", copy: "复制启动命令" },
  "zh-TW": { add: "再新增一個 Claude Code…", title: "再新增一個 Claude Code", button: "新增", taken: "這個名稱已被使用", open: "在終端機中開啟", copy: "複製啟動命令" },
  ja: { add: "Claude Code をもう一つ追加…", title: "Claude Code をもう一つ追加", button: "追加", taken: "その名前は使われています", open: "ターミナルで開く", copy: "起動コマンドをコピー" },
  de: { add: "Weiteres Claude Code hinzufügen…", title: "Weiteres Claude Code hinzufügen", button: "Hinzufügen", taken: "Dieser Name ist vergeben", open: "Im Terminal öffnen", copy: "Startbefehl kopieren" },
};
const row = (id) => `.row.agent[data-id="${id}"]`;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, width] of Object.keys(words).flatMap((l) => [[l, 980], [l, 420]])) {
    const w = words[lang];
    test(`${engine} ${lang} ${width}px: Add another Claude Code from its row`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 560 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000); // the page loads every core script
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, posts));
      await page.goto("http://magpie.test/?view=agents");
      await page.locator(row("claude")).waitFor();
      const item = (text) => page.locator(".pop.row-menu .rm-item", { hasText: text });
      const menu = async (id) => {
        await page.locator(`${row(id)} .ag-handle`).click();
        await page.locator(".pop.row-menu").waitFor();
      };
      const close = async () => { await page.keyboard.press("Escape"); await page.locator(".pop.row-menu").waitFor({ state: "detached" }); };

      await menu("codex");
      assert.equal(await item(w.add).count(), 0, "only Claude Code's row has it");
      await close();

      // a name the server refuses is said in the dialog, which stays
      await menu("claude");
      await item(w.add).click();
      const ask = page.locator("#modal .claude-folder-ask");
      await ask.waitFor();
      assert.equal(await ask.locator(".ehead b").textContent(), w.title);
      assert.equal(await ask.locator(".claude-folder-name > span").textContent(), "~/.claude-");
      const name = ask.locator(".claude-folder-name input"), go = ask.locator(".bar button.primary");
      assert.equal(await go.textContent(), w.button);
      assert.ok(await go.isDisabled(), "nothing typed, nothing to add");
      await name.focus();
      assert.ok(await name.evaluate((e) => e === document.activeElement), "the name is focused");
      for (const bad of ["a b", "-a", "a-", "x/y", "é"]) {
        await name.fill(bad);
        assert.ok(await go.isDisabled(), `${bad} isn't a name`);
      }
      const box = await ask.boundingBox();
      assert.ok(box.x >= 0 && box.x + box.width <= width, `dialog at ${box.x}+${box.width} in ${width}`);
      const inBox = await name.boundingBox();
      assert.ok(inBox.width > 60 && inBox.x + inBox.width <= box.x + box.width, `the name's box ${inBox.x}+${inBox.width}`);
      await name.fill("default");
      const refused = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/agents/claude-folder");
      await name.press("Enter");
      await refused;
      await page.waitForFunction((s) => document.querySelector("#modal .claude-folder-ask .editor-error")?.textContent === s, w.taken);
      assert.ok(await ask.isVisible());

      // Team: the server's name for it is lowercase, and its row is shown
      await name.fill(" Team ");
      assert.ok(!(await go.isDisabled()));
      const made = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/agents/claude-folder");
      await go.click();
      await made;
      await ask.waitFor({ state: "detached" });
      assert.deepEqual(posts.splice(0), [["/api/agents/claude-folder", { name: "default" }], ["/api/agents/claude-folder", { name: "team" }]]);
      await page.waitForFunction(() => !document.querySelector(".agent-fold-inner")?.inert);
      await page.locator(row("claude#team")).waitFor({ state: "visible" });

      // and started from its menu, the server's line as it is
      await menu("claude#team");
      assert.equal(await item(w.open).count(), 1, "it opens in a terminal");
      assert.equal(await item(w.add).count(), 0, "a folder's row adds none");
      const copied = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/copy");
      await item(w.copy).click();
      await copied;
      assert.deepEqual(posts.splice(0), [["/api/copy", { text: "CLAUDE_CONFIG_DIR=~/.claude-team claude" }]]);
      await menu("claude#team");
      const opened = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/agents/open");
      await item(w.open).click();
      await opened;
      assert.deepEqual(posts.splice(0), [["/api/agents/open", { agent: "claude#team", terminal: true }]]);
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: the tray panel adds no Claude Code`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 420, height: 560 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [], posts = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", server("en", posts));
    await page.goto("http://magpie.test/?mode=panel");
    await page.locator(`${row("claude")} .ag-handle`).first().click();
    await page.locator(".pop.row-menu").waitFor();
    assert.equal(await page.locator(".rm-item", { hasText: "Copy launch command" }).count(), 1, "the menu is there");
    assert.equal(await page.locator(".rm-item", { hasText: words.en.add }).count(), 0);
    assert.deepEqual(posts, []);
    assert.deepEqual(errors, []);
  });
}
