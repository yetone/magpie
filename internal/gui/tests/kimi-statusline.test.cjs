// Run with Node's test runner and Playwright on the module path; see README.md.
// Kimi Code's status line (makaba on Discord: Kimi Code's /usage shows no
// quota on magpie): the same square as Claude Code's and Codex's on Kimi
// Code's row, its title Kimi Code's own note, a click posting statusline
// on and off, in every language. A Kimi Code the switch isn't offered to
// (a command of the user's own in tui.toml) shows no square. Chromium and
// WebKit, the window and the narrow tray panel.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const NOTE = "the use of the accounts magpie serves, under Kimi Code's prompt";
const kimi = (id, value, offered) => ({
  id, name: "Kimi Code " + id, icon: "kimi", path: "/test/" + id, wired: true,
  fields: [
    { key: "model", label: "model", value: "magpie/kimi/k2", options: [{ value: "magpie/kimi/k2", icon: "kimi", ref: "kimi/k2" }] },
    { key: "statusline", label: "status line", value, options: offered ? [{ value: "on", note: NOTE }] : [] },
  ],
});

function serve(lang, sets) {
  let on = false;
  const st = () => ({ agents: [kimi("mine", on ? "on" : "", true), kimi("theirs", "", false)], profiles: [], settings: { lang, theme: "light" } });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: st() });
    if (url.pathname === "/api/set") {
      const b = req.postDataJSON();
      sets.push(b);
      if (b.field === "statusline") on = b.value === "on";
      return route.fulfill({ json: st() });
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
  en: { label: "status line", note: "under Kimi Code's prompt", said: "status line → on" },
  zh: { label: "状态栏", note: "magpie 所用账号的用量显示在 Kimi Code 输入框下方", said: "状态栏 → 开启" },
  "zh-TW": { label: "狀態列", note: "magpie 所用帳號的用量顯示在 Kimi Code 輸入框下方", said: "狀態列 → 開啟" },
  ja: { label: "ステータスライン", note: "Kimi Code の入力欄の下に表示します", said: "ステータスライン → オン" },
  de: { label: "Statuszeile", note: "unter der Eingabe von Kimi Code", said: "Statuszeile → an" },
};
const row = (id) => `.row.agent[data-id="${id}"]`;
const square = (id) => `${row(id)} .field[data-key="statusline"]`;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: Kimi Code's status line is a switch`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const errors = [];
      t.after(async () => {
        if (errors.length) console.log(errors);
        await browser.close();
      });
      for (const mode of ["", "panel"]) {
        await t.test(mode || "window", async () => {
          const sets = [];
          const page = await (await browser.newContext({ viewport: { width: mode ? 400 : 900, height: 560 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, sets));
          await page.goto("http://magpie.test/" + (mode ? "?mode=" + mode : ""));
          await page.locator(row("mine")).waitFor();
          // one row open at a time: the user's first, then magpie's
          for (const id of ["theirs", "mine"]) {
            await page.locator(`${row(id)} ${mode ? ".ag-sum" : ".ag-link"}`).click();
            // the window's first Details reads the settings before the row
            // opens (#5360): the opened row is waited for, so the check
            // below looks at it (#6432)
            if (mode) await page.waitForTimeout(700);
            else await page.locator(`${row(id)}.expanded > .ag-exp`).waitFor();
            if (id === "theirs") assert.equal(await page.locator(square("theirs")).count(), 0, "a square on a Kimi Code it isn't offered to");
          }
          const sq = page.locator(square("mine")).first();
          await sq.waitFor();
          assert.equal(await sq.getAttribute("aria-pressed"), "false");
          const title = await sq.getAttribute("title");
          assert.ok(title.includes(w.label) && title.includes(w.note), `title ${JSON.stringify(title)}`);
          const box = await sq.boundingBox();
          assert.ok(box && box.x >= 0 && box.x + box.width <= (mode ? 400 : 900), "the square is off the page");
          await sq.click();
          await page.waitForTimeout(300);
          assert.deepEqual(sets, [{ agent: "mine", field: "statusline", value: "on" }]);
          assert.ok((await page.locator("#status").textContent()).includes(w.said), await page.locator("#status").textContent());
          const lit = page.locator(square("mine")).first();
          assert.equal(await lit.getAttribute("aria-pressed"), "true");
          assert.match(await lit.getAttribute("class"), /\bset\b/);
          await lit.click();
          await page.waitForTimeout(300);
          assert.deepEqual(sets[1], { agent: "mine", field: "statusline", value: "" });
        });
      }
      assert.deepEqual(errors, []);
    });
  }
}
