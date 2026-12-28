// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin that would have ended every plugin's process says so on its own
// row in Plugins › Installed, with what to do. meetingzw on X had npm's
// orca, a command, installed as a plugin: every sign-in failed with "the
// plugin host quit: exit status 1 (Unrecognized orca command…)", and
// nothing named orca. The row says it in the page's language, in full and
// in the words its own buttons carry; the whole English error is its
// tooltip. An older Remote magpie, which doesn't say how the plugin ended,
// shows its error as before. Six languages, a phone, a narrow and a wide
// window, Chromium and WebKit; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const ENDED = "orca@latest called process.exit(1) while loading, which would end every plugin, so it was left out. Switch it off or remove it on Plugins › Installed.";
const CRASHED = "opencode-native-auth@latest ended the process every plugin runs in while it loaded (the plugin host quit: signal: segmentation fault), so the others were started without it. Update it, switch it off and on to try again, or remove it on Plugins › Installed.";
const OLDER = "opencode-old-remote-auth@latest called process.exit(1) while loading, which would end every plugin, so it was left out. Switch it off or remove it on Plugins › Installed.";
// a version with a hole a message could run a command through: sent
// nothing until it is updated, and its row says that, not "Didn't load"
const HELD = "@magpie-community/opencode-agy-tui-auth 0.1.117 can be made to run commands on this computer by a message sent to it, so magpie sends it nothing until it is 0.1.118 or newer: update it on Plugins › Installed";
const installed = [
  { spec: "orca@latest", providers: [], version: "1.3.1", error: ENDED, ended: "process.exit(1)" },
  { spec: "opencode-native-auth@latest", providers: [], version: "2.0.0", latest: "2.0.1", error: CRASHED, crashed: true },
  { spec: "opencode-old-remote-auth@latest", providers: [], version: "1.0.0", error: OLDER },
  { spec: "@magpie-community/opencode-agy-tui-auth@latest", providers: [], version: "0.1.117", latest: "0.1.118", error: HELD, safeFrom: "0.1.118" },
];

// each language's tab, "Didn't load", and the row's buttons with what the
// sentences call them
const L = {
  en: { tab: "Installed", lead: "Didn't load: ", off: ["Switch off", /switch it off/i], rm: ["Remove", /remove it/], up: ["Update", /Update or/], held: "Paused: a message sent to v0.1.117 can run commands on this computer. Update it to v0.1.118 or newer." },
  zh: { tab: "已安装", lead: "没有加载成功：", off: ["停用", /停用/], rm: ["移除", /移除/], up: ["更新", /更新/], held: "已暂停：发给 v0.1.117 的消息能在这台电脑上执行命令。请更新到 v0.1.118 或更高版本。" },
  "zh-TW": { tab: "已安裝", lead: "沒有載入成功：", off: ["停用", /停用/], rm: ["移除", /移除/], up: ["更新", /更新/], held: "已暫停：傳給 v0.1.117 的訊息能在這台電腦上執行命令。請更新到 v0.1.118 或更高版本。" },
  ja: { tab: "インストール済み", lead: "読み込めませんでした：", off: ["オフにする", /オフにする|オフにして/], rm: ["削除", /削除/], up: ["アップデート", /アップデート/], held: "一時停止中：v0.1.117 に送ったメッセージで、このコンピューターのコマンドを実行できてしまいます。v0.1.118 以降にアップデートしてください。" },
  de: { tab: "Installiert", lead: "Nicht geladen: ", off: ["Ausschalten", /schalte es aus/i], rm: ["Entfernen", /entferne es/], up: ["Aktualisieren", /Aktualisiere/], held: "Angehalten: Eine Nachricht an v0.1.117 kann Befehle auf diesem Computer ausführen. Aktualisiere auf v0.1.118 oder neuer." },
  ko: { tab: "설치됨", lead: "불러오지 못했어요: ", off: ["끄기", /끄거나|껐다/], rm: ["제거", /제거/], up: ["업데이트", /업데이트/], held: "일시 중지됨: v0.1.117에 보낸 메시지로 이 컴퓨터에서 명령을 실행할 수 있어요. v0.1.118 이상으로 업데이트하세요." },
};

function server(lang) {
  const state = { bun: true, bunVersion: "1.3.0", plugins: installed };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [], onPlugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins/market" || url.pathname === "/api/plugins" || url.pathname === "/api/plugins/listings") return json(url.pathname === "/api/plugins" ? state : url.pathname === "/api/plugins/listings" ? { listings: [] } : { listings: [], state });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a plugin that would have ended them all says so on its row", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const [lang, w] of Object.entries(L)) {
      for (const width of [375, 420, 980]) {
        await t.test(`${lang} ${width}px`, async (st) => {
          const ctx = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" });
          st.after(() => ctx.close());
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang));
          await page.goto("http://magpie.test/?view=plugins");
          const view = page.locator("#view-plugins");
          await view.waitFor({ state: "visible" });
          await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: w.tab }).first().click();
          await view.locator(".pm-row .sub.bad").nth(installed.length - 1).waitFor({ state: "attached" });
          // pluginended.js, imported when a row has such a line; without it the
          // checks below say what the row reads instead
          await view.locator(".pm-row .sub.whole").nth(2).waitFor({ state: "attached" }).catch(() => {});
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `plugin-ended-row-${engine}-${lang}-${width}.png`) });
          }

          const rows = await view.locator(".pm-row").evaluateAll((rs) => rs.map((r) => {
            const sub = r.querySelector(".sub.bad");
            return {
              name: r.querySelector(".name > span").textContent, says: sub.textContent, title: sub.title,
              cut: sub.scrollWidth > sub.clientWidth + 1 || sub.scrollHeight > sub.clientHeight + 1,
              buttons: [...r.querySelectorAll("button")].map((b) => b.textContent),
            };
          }));
          const row = (error) => rows.find((r) => r.title === error);
          const ended = row(ENDED), crashed = row(CRASHED), older = row(OLDER), held = row(HELD);
          assert.equal(rows.length, installed.length);
          for (const [name, r] of Object.entries({ ended, crashed, older })) assert.ok(r, `no row has the ${name} one's whole error as its tooltip`);
          for (const r of [ended, crashed]) {
            assert.ok(r.says.startsWith(w.lead), r.says);
            assert.equal(r.cut, false, `${r.name}'s words are cut: ${r.says}`);
            for (const [button, called] of [w.off, w.rm]) {
              assert.ok(r.buttons.includes(button), `${r.name} has no ${button}: ${r.buttons}`);
              assert.match(r.says, called);
            }
            if (lang !== "en") assert.doesNotMatch(r.says, /plugin host|while loading|Switch it off/);
          }
          assert.ok(ended.says.includes("process.exit(1)"), ended.says);
          assert.ok(crashed.buttons.includes(w.up[0]), `no ${w.up[0]}: ${crashed.buttons}`);
          assert.match(crashed.says, w.up[1]);
          assert.equal(older.says, w.lead + OLDER);
          assert.equal(held.says, w.held);
          assert.equal(held.cut, false, `the row's words are cut: ${held.says}`);
          assert.ok(held.buttons.includes(w.up[0]), `no ${w.up[0]}: ${held.buttons}`);
          const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          assert.ok(over <= 0, `the page scrolls sideways by ${over}px`);
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
