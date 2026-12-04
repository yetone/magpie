// Run with Node's test runner and Playwright on the module path; see README.md.
// haha1897 on X: uninstall an agent's CLI from the Agents list. "Uninstall…"
// sits deep, in the row's menu, and only where the server named the command
// that undoes the install (a package manager magpie can tell); not in the
// web build or the tray panel. Its ask shows that command, a tick for the
// agent's sessions that starts off, and posts agents/uninstall/<id> with
// what the tick says. A failed run keeps the ask open with what the command
// printed. Every language, wide and narrow; no backend, the API is faked
// here, and nothing is ever uninstalled.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const options = ["gpt-5.4", "magpie/relay/m1"].map((m) => ({ value: m, label: m }));
const agent = (id, name) => ({ id, name, icon: "generic", path: "/fixture/" + id, wired: true, fields: [{ key: "model", label: "model", value: "magpie/relay/m1", options }] });
const state = { agents: [agent("gemini", "Gemini CLI"), agent("crush", "Crush"), agent("codex", "Codex")], profiles: [] };
const GEMINI = "npm uninstall -g --prefix /fixture/node @google/gemini-cli";
const cli = () => ({
  gemini: { version: "0.60.0", via: "npm", command: "npm install -g --prefix /fixture/node @google/gemini-cli@latest", uninstall: GEMINI },
  crush: { version: "0.9.0", via: "brew", command: "brew upgrade crush", uninstall: "brew uninstall crush" },
  codex: { version: "0.155.1", via: "self", command: "codex update" }, // its own installer: nothing to undo it with
});
const OUTPUT = "Error: Permission denied @ apply2files - /opt/homebrew/Cellar/crush\nError: could not remove crush";

function server(lang, web, posts) {
  let clis = cli();
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ ...state, settings: { lang, theme: "light" } });
    if (url.pathname === "/api/agents/cli") return json({ agents: clis, pending: false });
    if (url.pathname.startsWith("/api/agents/uninstall/")) {
      const id = url.pathname.split("/").pop();
      posts.push([id, JSON.parse(req.postData() || "null")]);
      await new Promise((r) => setTimeout(r, 300)); // a package manager takes a while
      if (id === "crush") return json({ error: "brew uninstall crush: Error: could not remove crush", code: "uninstall_failed", command: "brew uninstall crush", output: OUTPUT }, 400);
      const { [id]: _, ...rest } = clis;
      clis = rest;
      return json({ command: GEMINI, output: "removed 1 package in 120ms", disconnected: true, trashed: { deleted: ["s1", "s2"] } });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { item: "Uninstall…", head: "Uninstall Gemini CLI?", tick: "Also remove Gemini CLI's sessions from magpie", go: "Uninstall", done: "Gemini CLI was uninstalled, and 2 of its sessions moved to magpie's trash" },
  zh: { item: "卸载…", head: "卸载 Gemini CLI？", tick: "同时从 magpie 中移除 Gemini CLI 的会话", go: "卸载", done: "Gemini CLI 已卸载，它的 2 个会话已移到 magpie 的回收站" },
  "zh-TW": { item: "解除安裝…", head: "解除安裝 Gemini CLI？", tick: "同時從 magpie 中移除 Gemini CLI 的工作階段", go: "解除安裝", done: "Gemini CLI 已解除安裝，它的 2 個工作階段已移到 magpie 的回收站" },
  ja: { item: "アンインストール…", head: "Gemini CLI をアンインストールしますか？", tick: "Gemini CLI のセッションも magpie から削除する", go: "アンインストール", done: "Gemini CLI をアンインストールし、そのセッション 2 件を magpie のゴミ箱に移しました" },
  de: { item: "Deinstallieren…", head: "Gemini CLI deinstallieren?", tick: "Auch die Sitzungen von Gemini CLI aus magpie entfernen", go: "Deinstallieren", done: "Gemini CLI wurde deinstalliert, und 2 seiner Sitzungen liegen jetzt in magpies Papierkorb" },
};
const row = (id) => `.row.agent[data-id="${id}"]`;

async function open(engine, t, lang, web, query, width = 980) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 620 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000); // the page loads every core script
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, web, posts));
  await page.goto("http://magpie.test/" + query);
  return { page, errors, posts };
}

const item = (page, w) => page.locator(".pop.row-menu .rm-item", { hasText: w.item });
async function menu(page, id) {
  await page.locator(`${row(id)} .ag-handle`).first().click();
  await page.locator(".pop.row-menu").waitFor();
}
async function close(page) {
  await page.keyboard.press("Escape");
  await page.locator(".pop.row-menu").waitFor({ state: "detached" });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, width] of Object.keys(words).flatMap((l) => [[l, 980], [l, 420]])) {
    const w = words[lang];
    test(`${engine} ${lang} ${width}px: Uninstall… in an agent's menu`, async (t) => {
      const { page, errors, posts } = await open(engine, t, lang, false, "?view=agents", width);
      await page.locator(`${row("gemini")} .ag-ver`).waitFor(); // the CLIs are read

      await menu(page, "codex");
      assert.equal(await item(page, w).count(), 0, "a CLI its own installer put there is not offered");
      await close(page);

      // a failed run: the ask stays, with what the command printed
      await menu(page, "crush");
      await item(page, w).click();
      const ask = page.locator(".editor.uninstall-ask");
      await ask.waitFor();
      assert.equal(await ask.locator(".un-cmd").textContent(), "brew uninstall crush");
      await ask.locator("button.danger-fill").click();
      await ask.locator(".un-out").waitFor();
      assert.equal(await ask.locator(".un-out").textContent(), OUTPUT, "what it printed, as it is");
      assert.equal(await ask.locator("button.danger-fill").isDisabled(), false, "it can be tried again");
      assert.deepEqual(posts.splice(0), [["crush", { sessions: false }]]);
      await page.keyboard.press("Escape");
      await ask.waitFor({ state: "detached" });

      await menu(page, "gemini");
      const box = await page.locator(".pop.row-menu").boundingBox();
      assert.ok(box.x >= 0 && box.x + box.width <= width, `menu at ${box.x}+${box.width} in ${width}`);
      await item(page, w).click();
      await ask.waitFor();
      assert.equal((await ask.locator(".ehead b").textContent()).trim(), w.head);
      assert.equal(await ask.locator(".un-cmd").textContent(), GEMINI, "the exact command it runs");
      const tick = ask.locator("label.tick", { hasText: w.tick });
      assert.equal(await tick.locator("input").isChecked(), false, "its sessions are kept unless asked");
      assert.equal(await ask.locator(".un-out").isVisible(), false);
      const sheet = await ask.boundingBox();
      assert.ok(sheet.x >= 0 && sheet.x + sheet.width <= width, `ask at ${sheet.x}+${sheet.width} in ${width}`);
      for (const el of await ask.locator(".un-cmd, label.tick, button").all()) {
        const b = await el.boundingBox();
        assert.ok(b.x >= sheet.x - 0.5 && b.x + b.width <= sheet.x + sheet.width + 0.5, `${await el.textContent()} inside the ask`);
      }
      await tick.click();
      await ask.locator("button.danger-fill", { hasText: w.go }).click();
      await ask.waitFor({ state: "detached" });
      assert.deepEqual(posts.splice(0), [["gemini", { sessions: true }]], "the tick, as it was left");
      await page.locator("#status", { hasText: w.done }).waitFor();
      // read again: the CLI is gone, and so is the item
      await page.locator(`${row("gemini")} .ag-ver`).waitFor({ state: "detached" });
      await menu(page, "gemini");
      assert.equal(await item(page, w).count(), 0);
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: the web build has no Uninstall…`, async (t) => {
    const { page, errors } = await open(engine, t, "en", true, "?view=agents");
    await page.locator(`${row("gemini")} .ag-ver`).waitFor();
    await menu(page, "gemini");
    assert.equal(await item(page, words.en).count(), 0, "a CLI on the server's computer isn't uninstalled from a browser");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the tray panel has no Uninstall…`, async (t) => {
    const { page, errors } = await open(engine, t, "en", false, "?mode=panel");
    await page.locator(row("gemini")).first().waitFor();
    // the panel never reads the CLIs; given them, it still offers nothing
    await page.evaluate((c) => { cliInfo = c; }, cli());
    await menu(page, "gemini");
    assert.equal(await item(page, words.en).count(), 0);
    assert.deepEqual(errors, []);
  });
}
