// Run with Node's test runner and Playwright on the module path; see README.md.
// The ChatGPT app lists magpie's models in Codex; its Chat and Work can show
// ChatGPT's own list instead, which magpie can't add to, and that read as
// magpie's models missing (mymissbook on X; #6142 and #8667 read alike). The
// opened Codex row says so right after "Reopen Codex: …", with the app's own
// names for Chat and Work, and only while Codex is connected beside its
// ChatGPT sign-in: not on magpie as its provider, not for a Codex
// in WSL, not for Kimi Code, which keeps its own models too. Every language,
// both engines, wide and narrow. No backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const agentOf = (id, name, joined) => ({
  id, name, path: "/fixture/config.toml", wired: true, joined,
  fields: [{ key: "model", label: "model", value: "magpie/v/glm", options: [{ value: "magpie/v/glm", label: "GLM", ref: "v/glm" }] }],
});

// chat and work as the app's own language files have them (26.1218.51550)
const words = {
  en: { app: "ChatGPT app", chat: "Chat", work: "Work", may: "may" },
  zh: { app: "ChatGPT 应用", chat: "聊天", work: "工作", may: "可能" },
  "zh-TW": { app: "ChatGPT 應用", chat: "對話", work: "工作", may: "可能" },
  ja: { app: "ChatGPT アプリ", chat: "Chat", work: "Work", may: "ことがあります" },
  de: { app: "ChatGPT-App", chat: "Chat", work: "Work", may: "unter Umständen" },
  ko: { app: "ChatGPT 앱", chat: "Chat", work: "Work", may: "수 있어요" },
};

function serve(lang, agent) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [agent], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/agents/cli") return route.fulfill({ json: { agents: {}, pending: false } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], presets: [], excluded: [], gateway: { running: true, window: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// opened: the row's Details, once the line on its /model is there
async function opened(browser, lang, width, agent) {
  const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, agent));
  await page.goto("http://magpie.test/?view=agents");
  const row = page.locator(`.row.agent[data-id="${agent.id}"]`);
  await row.locator(".ag-link").click();
  const line = row.locator(".ag-vl", { hasText: "/model" }).first();
  await line.waitFor();
  return { page, row, line, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const launch = () => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: the Codex row says where the ChatGPT app lists magpie's models`, async (t) => {
      const browser = await launch();
      t.after(() => browser.close());
      for (const width of [980, 420]) {
        const { page, line, errors } = await opened(browser, lang, width, agentOf("codex", "Codex", true));
        const next = line.locator("xpath=following-sibling::*[1]");
        assert.equal(await next.count(), 1, "nothing after: " + (await line.textContent()));
        const says = await next.textContent();
        for (const k of ["app", "chat", "work", "may"]) assert.ok(says.includes(w[k]), `${JSON.stringify(says)} lacks ${w[k]}`);
        assert.match(says, /Codex/);
        if (lang !== "en") assert.doesNotMatch(says, /switch to|sidebar/);
        const m = await next.evaluate((e) => {
          const lines = (n) => {
            const r = document.createRange();
            r.selectNodeContents(n);
            return new Set([...r.getClientRects()].map((q) => Math.round((q.top + q.bottom) / 2 / 6))).size;
          };
          return { lines: lines(e), before: lines(e.previousElementSibling), right: e.getBoundingClientRect().right, side: document.documentElement.scrollWidth - document.documentElement.clientWidth };
        });
        t.diagnostic(`${width}px: ${m.lines} lines, ${m.before} before it`);
        assert.ok(m.right <= width + 0.5 && m.side <= 1, "past the window: " + JSON.stringify(m));
        if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, `${engine}-${lang}-${width}.png`) });
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
  test(`${engine}: a row the ChatGPT app's menu isn't about says nothing of it`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    for (const agent of [agentOf("codex", "Codex"), agentOf("codex@wsl:Ubuntu", "Codex (Ubuntu)", true), agentOf("kimi", "Kimi Code", true)]) {
      const { page, row, errors } = await opened(browser, "en", 980, agent);
      assert.doesNotMatch(await row.textContent(), /ChatGPT app/, agent.name + (agent.joined ? ", joined" : ""));
      assert.deepEqual(errors, []);
      await page.context().close();
    }
  });
}
