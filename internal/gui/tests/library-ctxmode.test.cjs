// Run with Node's test runner and Playwright on the module path; see README.md.
// KwenSiu on X: context-mode beside RTK and billion-context in the
// Library. Its tab lists the agents it can be given, each with a switch
// that posts {agent, on} and says to restart it; with a Node.js older
// than context-mode runs on, the card says so with Check again, and an
// agent that has it can still be switched off while one that hasn't can't
// be switched on. In every language, both engines, at a phone's width
// too. No backend: the API is faked here.
// KwenSiu again: it sat first in the sidebar with no mark, away from RTK
// and billion-context, and said nothing of whether it was used. Its row
// follows billion-context's in their section, with a glyph; the card says
// what context-mode's own record kept out (tokens are its bytes / 4) with
// a chart, an unreadable record as unknown (never 0), none yet as such,
// and each agent it is on for what it kept out of that one.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/kwen";
const lib = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});
// context-mode's record as library/ctxmode_stats.go reads it: bytes, its
// days local and the last two of them today and three days ago
const isoDay = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
const ago = (n) => { const d = new Date(); d.setDate(d.getDate() - n); return isoDay(d); };
const WHY = "can't read context-mode's /Users/kwen/.context-mode/projects/0a1b2c3d4e5f6a7b/context.db: file is not a database";
const record = {
  used: () => ({ stats: {
    calls: 6, produced: 78000, returned: 12500, saved: 69500, projects: 2, last: Date.now() - 6e4,
    days: [{ date: ago(3), calls: 4, produced: 70000, saved: 63500 }, { date: ago(0), calls: 2, produced: 8000, saved: 6000 }],
    agents: { claude: { calls: 5, saved: 60000, last: Date.now() - 6e4 }, codex: { calls: 1, saved: 9500, last: Date.now() - 36e5 } },
  } }),
  none: () => ({ stats: { calls: 0, produced: 0, returned: 0, saved: 0, projects: 0 } }),
  err: () => ({ statsErr: WHY }),
};
// which record each run has
const kept = (width, node) => ({ "980 24.15.0": "used", "380 24.15.0": "none", "980 22.22.0": "err", "380 22.22.0": "used" })[`${width} ${node}`];
const view = (node, on, rec) => ({
  ...record[rec](),
  node, nodeMin: "24.15.0", nodeOK: node === "24.15.0", url: "https://github.com/mksglu/context-mode", latest: "2.2.17",
  // an agent's version is read when it has it (an older one's Upgrade is
  // library-ctxmode-update's)
  agents: [
    { id: "claude", name: "Claude Code", icon: "", on: on.has("claude"), version: on.has("claude") ? "2.2.17" : undefined },
    { id: "codex", name: "Codex", icon: "", on: on.has("codex"), version: on.has("codex") ? "2.2.17" : undefined },
    { id: "gemini", name: "Gemini CLI", icon: "", on: on.has("gemini"), version: on.has("gemini") ? "2.2.17" : undefined },
  ],
});

function server(lang, node, calls, rec) {
  const on = new Set(["codex"]);
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib() });
    if (url.pathname === "/api/library/ctxmode") {
      if (req.method() === "POST") {
        const c = req.postDataJSON();
        calls.push(c);
        if (c.on) on.add(c.agent);
        else on.delete(c.agent);
        return route.fulfill({ json: { ...view(node, on, rec), restart: [c.agent] } });
      }
      return route.fulfill({ json: view(node, on, rec) });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], presets: [], excluded: [], gateway: { url: "http://127.0.0.1:3425", running: true, window: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { on: "context-mode is on for Claude Code — restart it to use it", off: "context-mode is off for Codex — restart it to see it", old: "context-mode runs on Node.js 24.15.0 or later, and this computer has Node.js 22.22.0", again: "Check again", get: "Get context-mode" },
  zh: { on: "Claude Code 已打开 context-mode — 重启后生效", off: "Codex 已关闭 context-mode — 重启后生效", old: "context-mode 需要 Node.js 24.15.0 或更高版本，而本机是 Node.js 22.22.0", again: "重新检测", get: "获取 context-mode" },
  "zh-TW": { on: "Claude Code 已開啟 context-mode — 重啟後生效", off: "Codex 已關閉 context-mode — 重啟後生效", old: "context-mode 需要 Node.js 24.15.0 或更新版本，而本機是 Node.js 22.22.0", again: "重新檢測", get: "取得 context-mode" },
  ja: { on: "Claude Code で context-mode をオンにしました — 再起動すると使えます", off: "Codex で context-mode をオフにしました — 再起動すると反映されます", old: "context-mode には Node.js 24.15.0 以降が必要ですが、このコンピュータの Node.js は 22.22.0 です", again: "再確認", get: "context-mode を入手" },
  de: { on: "context-mode ist für Claude Code an — starte ihn neu, um es zu nutzen", off: "context-mode ist für Codex aus — starte ihn neu, damit es wirkt", old: "context-mode braucht Node.js 24.15.0 oder neuer, und dieser Computer hat Node.js 22.22.0", again: "Erneut prüfen", get: "context-mode holen" },
};
// what it kept out: 69500 bytes of 78000 over 6 calls, 17.4k tokens, 89%;
// Claude Code's 60000 bytes and Codex's 9500 are 15.0k and 2.4k
const said = {
  en: { used: "17.4k tokens kept out of context over 6 calls — 89% of what the tools made", none: "Nothing kept out yet", err: "magpie couldn't read what context-mode kept out: ", claude: "15.0k tokens kept out", codex: "2.4k tokens kept out", unused: "Not used yet", sum: "17.4k tokens kept out over 6 calls — 89%" },
  zh: { used: "6 次调用共有 17.4k token 没进上下文，占工具输出的 89%", none: "还没有记录", err: "magpie 读不到 context-mode 的统计：", claude: "15.0k token 没进上下文", codex: "2.4k token 没进上下文", unused: "还没用过", sum: "6 次调用共有 17.4k token 没进上下文 — 89%" },
  "zh-TW": { used: "6 次呼叫共有 17.4k token 沒進上下文，佔工具輸出的 89%", none: "還沒有紀錄", err: "magpie 讀不到 context-mode 的統計：", claude: "15.0k token 沒進上下文", codex: "2.4k token 沒進上下文", unused: "還沒用過", sum: "6 次呼叫共有 17.4k token 沒進上下文 — 89%" },
  ja: { used: "6 回の呼び出しで 17.4k トークンをコンテキストの外に — ツール出力の 89%", none: "まだ記録はありません", err: "context-mode の集計を magpie が読めませんでした：", claude: "15.0k トークンを外に", codex: "2.4k トークンを外に", unused: "未使用", sum: "6 回の呼び出しで 17.4k トークンを外に — 89%" },
  de: { used: "17.4k Token bei 6 Aufrufen aus dem Kontext gehalten – 89 % der Tool-Ausgaben", none: "Noch nichts", err: "magpie konnte nicht lesen, was context-mode aus dem Kontext hielt: ", claude: "15.0k Token aus dem Kontext", codex: "2.4k Token aus dem Kontext", unused: "Noch nicht verwendet", sum: "17.4k Token bei 6 Aufrufen aus dem Kontext gehalten – 89 %" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": context-mode is switched on and off for each agent", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) for (const width of [980, 380]) for (const node of ["24.15.0", "22.22.0"]) {
      await t.test(`${lang} at ${width}px, Node.js ${node}`, async () => {
        const w = words[lang], k = said[lang], rec = kept(width, node), calls = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "ctxmode"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, node, calls, rec));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        // the tab sits beside billion-context's, named as context-mode names itself
        const tabBtn = v.locator('.lib-tabs button[data-seg="ctxmode"]');
        await tabBtn.waitFor({ state: "attached" });
        assert.equal((await tabBtn.textContent()).trim(), "context-mode");
        const segs = await v.locator(".lib-tabs button").evaluateAll((bs) => bs.map((b) => b.dataset.seg));
        assert.equal(segs.indexOf("ctxmode"), segs.indexOf("bili") + 1, segs.join());
        const card = v.locator(".lib-ctx");
        await card.waitFor();
        assert.equal(await card.getByRole("button", { name: w.get, exact: true }).count(), 1);

        const row = (name) => v.locator(".lib-row").filter({ has: page.locator(".name", { hasText: new RegExp(`^${name}$`) }) });
        const sw = (name) => row(name).getByRole("switch");
        await sw("Claude Code").waitFor();
        const use = (name) => row(name).locator(".lib-ctx-use").evaluateAll((ts) => ts.map((x) => x.textContent));

        // the sidebar (its list shows from 1100px): its row right after
        // billion-context's, in their section, with a mark of its own
        if (width === 980) {
          await page.setViewportSize({ width: 1100, height: 900 });
          await page.waitForFunction(() => window.NAV_SUB_IC && document.querySelector('.nav-sub[data-view="library"]:not(.leaving) .nav-sl'));
          const side = await page.evaluate(() => {
            // a row is its tab's, by the tab's name
            const segOf = new Map([...document.querySelectorAll("#view-library .lib-tabs button")].map((b) => [b.textContent.trim().split(" · ")[0], b.dataset.seg]));
            let sect = "";
            return [...document.querySelectorAll('.nav-sub[data-view="library"]:not(.leaving) > *')].flatMap((x) => {
              if (x.classList.contains("nav-sl")) { sect = x.textContent; return []; }
              if (!x.classList.contains("nav-s")) return [];
              return [{ seg: segOf.get(x.querySelector(":scope > span").textContent.trim()), sect, mark: !!x.querySelector("svg path, .nav-s-ic .ic") }];
            });
          });
          const at = side.findIndex((x) => x.seg === "ctxmode"), bili = side.findIndex((x) => x.seg === "bili");
          assert(bili >= 0 && at === bili + 1, `context-mode's row is at ${at}, billion-context's at ${bili}: ${JSON.stringify(side)}`);
          assert.equal(side[at].sect, side[bili].sect, "context-mode's row is in another section than billion-context's");
          assert.equal(side[side.findIndex((x) => x.seg === "rtk")].sect, side[at].sect);
          assert(side[at].mark, "context-mode's row has no mark");
          await page.setViewportSize({ width, height: 900 });
        }

        // what context-mode kept out, from its own record
        const gain = card.locator(".lib-ctx-gain");
        const said0 = await gain.textContent();
        if (rec === "used") {
          assert(said0.startsWith(k.used), said0);
          await card.locator(".lib-ctx-chart").waitFor();
          assert.equal(await card.locator(".lib-ctx-chart .bar").evaluateAll((bs) => bs.filter((b) => parseFloat(b.querySelector(".out").style.height) > 0).length), 2);
          assert((await card.locator(".lib-ctx-chart .lib-rtk-foot").textContent()).endsWith(k.sum), await card.locator(".lib-ctx-chart .lib-rtk-foot").textContent());
          assert.deepEqual(await use("Codex"), [k.codex]);
          assert.deepEqual(await use("Claude Code"), []); // not on for it
        } else if (rec === "err") {
          // unknown, said with why: no count, no chart, nothing per agent
          assert(said0.startsWith(k.err + WHY), said0);
          assert.equal(await card.locator(".lib-ctx-chart").count(), 0);
          assert.deepEqual(await use("Codex"), []);
        } else {
          assert(said0.startsWith(k.none), said0);
          assert.equal(await card.locator(".lib-ctx-chart").count(), 0);
          assert.deepEqual(await use("Codex"), [k.unused]);
        }
        assert.deepEqual(await use("Gemini CLI"), []);

        if (node === "22.22.0") {
          const p = card.locator(".lib-ctx-node");
          assert((await p.textContent()).startsWith(w.old), await p.textContent());
          assert.equal(await card.getByRole("button", { name: w.again, exact: true }).count(), 1);
          // nothing switched on with a Node.js context-mode can't run on
          assert.equal(await sw("Claude Code").isDisabled(), true);
          assert.equal(await sw("Codex").isDisabled(), false);
        } else {
          assert.equal(await card.locator(".lib-ctx-node").count(), 0);
          assert.equal(await card.getByRole("button", { name: w.again, exact: true }).count(), 0);
          await sw("Claude Code").click();
          await page.waitForFunction((want) => document.querySelector("#status").textContent === want, w.on).catch(() => {});
          assert.equal(await page.locator("#status").textContent(), w.on);
          assert.equal(await sw("Claude Code").getAttribute("aria-checked"), "true");
          // on now: what it kept out for Claude Code, or that it hasn't yet
          assert.deepEqual(await use("Claude Code"), [rec === "used" ? k.claude : k.unused]);
        }
        await sw("Codex").click();
        await page.waitForFunction((want) => document.querySelector("#status").textContent === want, w.off).catch(() => {});
        assert.equal(await page.locator("#status").textContent(), w.off);
        assert.deepEqual(calls, node === "22.22.0" ? [{ agent: "codex", on: false }] : [{ agent: "claude", on: true }, { agent: "codex", on: false }]);
        // nothing runs off the side at a phone's width
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over <= 0, `the page scrolls sideways by ${over}px`);
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
