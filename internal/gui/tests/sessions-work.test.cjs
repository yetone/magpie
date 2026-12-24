// Run with Node's test runner and Playwright on the module path; see README.md.
// A session's details say what it did (cheez_ai on X: no page told how many
// requests a session made and which tools it called): its requests, and its
// tool calls by tool, the most called first, eight by name and the rest
// under the pointer. They are asked for when the details are opened, with
// how many of its calls went through magpie, never with the list; opened
// again they are drawn at once and not asked again until the session went
// on. A session that called no tool has no line of them, and one whose
// requests nobody knows has none of those. In every language, Chromium and
// WebKit, at 1100 and 420 wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const at = (min) => new Date(Date.now() - min * 60e3).toISOString();
const VIA = [{ provider: "anthropic", model: "claude-sonnet-5", calls: 1200, tokens: 270000 }, { provider: "openai", model: "gpt-6-astra", calls: 34, tokens: 9000 }];
const NAMES = ["Bash", "Read", "Edit", "Grep", "mcp__plugin_claude-in-chrome__read_console_messages", "TodoWrite", "Glob", "WebFetch", "Task", "Skill"];
const MANY = { requests: 1310, tool_calls: 2055, tools: NAMES.map((name, i) => ({ name, calls: 2010 >> i * 2 || 1 })) };
MANY.tool_calls = MANY.tools.reduce((n, x) => n + x.calls, 0);
const WORK = {
  many: MANY,
  few: { requests: 0, tool_calls: 3, tools: [{ name: "Read", calls: 2 }, { name: "Skill", calls: 1 }] },
  talk: { requests: 2, tool_calls: 0, tools: [] },
};

function serve(lang, theme, asked, sessions) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions/manage") {
      return json({ agents: [{ agent: "claude", count: sessions.length, deletable: true, name: "Claude Code", icon: "claude" }],
        agent: "claude", sessions, terminal: true, trash: [], trashDir: "~/trash" });
    }
    if (url.pathname === "/api/sessions/work") {
      const q = Object.fromEntries(url.searchParams);
      asked.push(q);
      return json(WORK[q.id]);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404 }));
  };
}

const NAV = { en: "Sessions", zh: "会话", "zh-TW": "工作階段", ja: "セッション", de: "Sitzungen", ko: "세션" };
const WORDS = {
  en: ["Requests", "Tool calls", "+2 more"], zh: ["请求", "工具调用", "还有 2 个"], "zh-TW": ["請求", "工具呼叫", "還有 2 個"],
  ja: ["リクエスト", "ツール呼び出し", "ほか 2 件"], de: ["Anfragen", "Tool-Aufrufe", "+2 weitere"], ko: ["Request", "툴콜", "외 2개"],
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 420]) {
      const theme = width === 420 ? "dark" : "light";
      test(`${engine} ${lang} ${width}: a session's details say its requests and tool calls`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        t.after(() => browser.close());
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const base = { agent: "claude", cwd: "/work/c", models: [{ model: "claude-sonnet-5", input: 270000, output: 9000 }], size: 4096, messages: 6, files: 1, deletable: true };
        const sessions = [
          { ...base, id: "many", title: "Many tools", start: at(40), last: at(10), via: VIA },
          { ...base, id: "few", title: "Requests not known", start: at(50), last: at(45) },
          { ...base, id: "talk", title: "No tool", start: at(60), last: at(55) },
        ];
        const asked = [];
        await page.route("**/*", serve(lang, theme, asked, sessions));
        await page.goto("http://magpie.test/?view=sessions");
        const view = page.locator("#view-sessions");
        if (!(await view.isVisible())) {
          const nav = page.locator("#nav").getByRole("button", { name: NAV[lang], exact: true });
          if (await nav.count()) await nav.click();
        }
        const row = (id) => view.locator(`.row.sm-sess[data-id="${id}"]`);
        const toggle = async (id) => {
          await row(id).waitFor();
          await row(id).locator(".who").click();
          return row(id).locator("xpath=..").locator(".sess-detail");
        };
        const lines = (d) => d.locator(".sess-work").evaluateAll((ls) => ls.filter((l) => !l.hidden).map((l) => [l.children[0].textContent, l.children[1].textContent]));
        const [requests, tools, more] = WORDS[lang];
        const n = (x) => x.toLocaleString(lang);

        await row("many").waitFor();
        assert.deepEqual(asked, [], "nothing asked before details are opened");
        const d = await toggle("many");
        await d.locator(".sess-work:not([hidden])").first().waitFor();
        assert.deepEqual(asked, [{ agent: "claude", id: "many", via: "1234" }]);
        const said = MANY.tools.map((x) => x.name + " " + n(x.calls));
        assert.deepEqual(await lines(d), [[requests, n(1310)], [tools, n(MANY.tool_calls) + " · " + [...said.slice(0, 8), more].join(", ")]]);
        assert.equal(await d.locator(".sess-work .v").nth(1).getAttribute("title"), said.join(", "), "every tool under the pointer");

        // read whole, over as many lines as it takes, inside the details
        const box = await d.locator(".sess-work").nth(1).evaluate((l) => {
          const v = l.lastChild, r = v.getBoundingClientRect(), o = l.closest(".sess-detail").getBoundingClientRect(), k = l.firstChild;
          return { inside: r.right <= o.right + 0.5, cut: v.scrollWidth > v.clientWidth + 1, label: k.scrollWidth <= k.clientWidth + 1 || r.left >= k.getBoundingClientRect().left + k.scrollWidth };
        });
        assert.deepEqual(box, { inside: true, cut: false, label: true });
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no sideways scroll");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${theme}-sessions-work.png`) });
        }

        // requests nobody knows, and a session that called no tool
        const few = await toggle("few");
        await few.locator(".sess-work:not([hidden])").first().waitFor();
        assert.deepEqual(await lines(few), [[tools, n(3) + " · Read 2, Skill 1"]]);
        const talk = await toggle("talk");
        await talk.locator(".sess-work:not([hidden])").first().waitFor();
        assert.deepEqual(await lines(talk), [[requests, n(2)]]);

        // opened again: drawn at once, and not asked again
        const drawn = await page.evaluate(() => {
          const r = document.querySelector('.row.sm-sess[data-id="many"]');
          const box = r.closest(".sm-item").parentElement;
          r.querySelector(".who").click();
          return [...box.querySelector('.row.sm-sess[data-id="many"]').closest(".sm-item").querySelectorAll(".sess-work")].map((l) => l.hidden);
        });
        assert.deepEqual(drawn, [false, false]);
        // (a request it made has come by when this later one is answered)
        await page.evaluate(() => fetch("/api/after"));
        assert.deepEqual(asked.map((q) => q.id), ["many", "few", "talk"]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
