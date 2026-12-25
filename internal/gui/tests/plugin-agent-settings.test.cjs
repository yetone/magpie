// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's agent declares its own settings (agent.settings, FremontDango's
// claude-split on Discord, 11-30): they are drawn in the agent's Settings
// beside its Context window, as magpie's own rows are, with the plugin's
// label and hint in the reader's language; a toggle and a few short
// choices as segments, more in the app's menu (never a native select),
// text in a field, the rarely changed ones under Advanced. Each pick posts
// /api/set; the default shows and isn't posted. Chromium and WebKit, wide
// and narrow, in English, Chinese (both), Japanese and German; the API is
// faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, agentRow, openAgentSettings, pickItem, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const FILE = "~/.claude-split/settings.json";

// as /api/state sends them (fieldsOf, settingOf): the plugin's words
// plain and by language, as a provider option's are
function settingsOf(values) {
  const own = (key, type, label, setting) => ({ key, label, value: values[key] || "", options: [], setting: { type, label, file: FILE, path: key, ...setting } });
  return [
    own("list-models", "toggle", "Write magpie's model list into the prompt", {
      default: "false", path: "split.listModels", labels: { zh: "把 magpie 的模型列表写进提示词" },
      hint: "The Agent tool's model enum and a system block carry the list, so subagents can name them.",
      hints: { zh: "Agent 工具的 model 枚举和一段 system 块会带上这份列表，子 Agent 才能指定它们。" },
    }),
    own("unlisted", "choice", "Models not in the list go to", {
      default: "magpie", labels: { zh: "列表外的模型发往" },
      hint: "A model not in the list and not named claude: to magpie (default) or upstream. Claude names always go upstream.",
      hints: { zh: "不在列表里、又不是 claude 名字的模型：发 magpie（默认）还是发上游。claude 名字始终发上游。" },
      options: [{ value: "magpie", label: "magpie" }, { value: "upstream", label: "Upstream", labels: { zh: "上游" } }],
    }),
    own("agent-model", "choice", "The Agent tool's model field", {
      default: "listed", advanced: true, labels: { zh: "Agent 工具的 model 字段" },
      hint: "Listed: only models in the list. Any: any name.", hints: { zh: "列表内：只能填列表里的模型；任意：任何名字。" },
      options: [{ value: "listed", label: "Listed", labels: { zh: "列表内" } }, { value: "any", label: "Any", labels: { zh: "任意" } }],
    }),
    own("log", "choice", "Log level", {
      default: "off", advanced: true,
      options: ["off", "error", "info", "debug"].map((v) => ({ value: v, label: v[0].toUpperCase() + v.slice(1) })),
    }),
    own("extra", "text", "Extra system text", { default: "", advanced: true }),
  ];
}

function serve(lang, posts) {
  const settings = {
    theme: "light", lang, tray: "panel", currency: "usd", version: "0.1.900", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], titleModels: [], workbuddyCheckins: [], lanURLs: [], redactWords: [], trayUsageEvery: 3, compactAt: 400000,
  };
  const values = {};
  const split = () => ({ ...agentRow("claude-split", "Claude Split"), own: settingsOf(values) });
  const state = () => ({ agents: [split(), agentRow("codex", "Codex")], profiles: [], settings: { lang, theme: "light" } });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    if (url.pathname === "/api/set") {
      const body = req.postDataJSON();
      posts.push(body);
      values[body.field] = body.value;
      return json(state());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try {
      await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] });
    } catch {
      await route.fulfill({ status: 404, body: "" });
    }
  };
}

// magpie's words in each language, and the plugin's as the reader gets
// them: Chinese for both Chinese, English for the rest
const en = {
  names: ["Write magpie's model list into the prompt", "Models not in the list go to"],
  hint: "The Agent tool's model enum and a system block carry the list, so subagents can name them.",
  upstream: "Upstream", agentModel: "The Agent tool's model field", any: "Any", listed: "Listed",
};
const zh = {
  names: ["把 magpie 的模型列表写进提示词", "列表外的模型发往"],
  hint: "Agent 工具的 model 枚举和一段 system 块会带上这份列表，子 Agent 才能指定它们。",
  upstream: "上游", agentModel: "Agent 工具的 model 字段", any: "任意", listed: "列表内",
};
const words = {
  en: { ...en, off: "Off", on: "On", advanced: "Advanced" },
  zh: { ...zh, off: "关闭", on: "开启", advanced: "高级" },
  "zh-TW": { ...zh, off: "關閉", on: "開啟", advanced: "進階" },
  ja: { ...en, off: "オフ", on: "オン", advanced: "詳細設定" },
  de: { ...en, off: "Aus", on: "An", advanced: "Erweitert" },
};

// until the fake API has had n posts (each answered as it comes)
async function posted(posts, n) {
  for (let i = 0; i < 250 && posts.length < n; i++) await new Promise((r) => setTimeout(r, 20));
  assert.equal(posts.length, n, JSON.stringify(posts));
}

const segTexts = (row) => row.locator(".segs > .opt").allTextContents();
const segOn = (row) => row.locator(".segs > .opt.on").textContent();

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a plugin agent's own settings are drawn as magpie's rows`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 390]) {
      for (const lang of Object.keys(words)) {
        await t.test(`${width}px ${lang}`, async () => {
          const w = words[lang];
          const ctx = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [], posts = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang, posts));
            await watchSettingsReads(page);
            await page.goto("http://magpie.test/?view=agents");
            await page.locator('.row.agent[data-id="claude-split"]').waitFor();
            await openAgentSettings(page, "claude-split");
            const agent = page.locator('.row.agent[data-id="claude-split"]'), prefs = agent.locator(".ag-prefs");
            const top = prefs.locator(":scope > .ag-setting");
            await top.first().waitFor();
            // the everyday ones in Settings, in the plugin's order
            assert.deepEqual(await top.evaluateAll((rs) => rs.map((r) => r.dataset.key)), ["list-models", "unlisted"]);
            assert.deepEqual(await top.locator(".name").allTextContents(), w.names);
            assert.equal(await top.first().locator(".sub").textContent(), w.hint);
            assert.match(await top.first().locator(".who").getAttribute("title"), /split\.listModels/);
            const list = top.nth(0), unlisted = top.nth(1);
            assert.deepEqual(await segTexts(list), [w.off, w.on]);
            assert.equal(await segOn(list), w.off, "the default shows");
            assert.deepEqual(await segTexts(unlisted), ["magpie", w.upstream]);
            assert.equal(await segOn(unlisted), "magpie");
            // the default picked again is nothing to write
            await unlisted.locator(".opt", { hasText: "magpie" }).click();
            assert.deepEqual(posts, []);
            await list.locator(".opt", { hasText: w.on }).click();
            await unlisted.locator(".opt", { hasText: w.upstream }).click();
            await posted(posts, 2);
            assert.deepEqual(posts, [
              { agent: "claude-split", field: "list-models", value: "true" },
              { agent: "claude-split", field: "unlisted", value: "upstream" },
            ]);
            // the rarely changed ones under Advanced, folded
            const fold = agent.locator("details.own-fields");
            await fold.waitFor();
            assert.equal(await fold.evaluate((d) => d.open), false, "folded");
            assert.equal((await fold.locator("summary").textContent()).trim(), w.advanced);
            await reach(page, fold.locator("summary"));
            await fold.locator("summary").click();
            const inner = fold.locator(".ag-setting");
            await inner.first().waitFor();
            assert.deepEqual(await inner.evaluateAll((rs) => rs.map((r) => r.dataset.key)), ["agent-model", "log", "extra"]);
            const agentModel = inner.nth(0), log = inner.nth(1), extra = inner.nth(2);
            assert.equal(await agentModel.locator(".name").textContent(), w.agentModel);
            assert.deepEqual(await segTexts(agentModel), [w.listed, w.any]);
            const [nameBox, hintBox] = [await agentModel.locator(".name").boundingBox(), await agentModel.locator(".sub").boundingBox()];
            assert(hintBox.y >= nameBox.y + nameBox.height - 1 && Math.abs(hintBox.x - nameBox.x) <= 1, `its hint is under its name: ${JSON.stringify([nameBox, hintBox])}`);
            await reach(page, agentModel.locator(".opt", { hasText: w.any }));
            await agentModel.locator(".opt", { hasText: w.any }).click();
            await posted(posts, 3);
            // four choices: the app's menu
            const btn = log.locator("button.sess-pick");
            assert.equal((await btn.textContent()).trim(), "Off");
            await reach(page, btn);
            await btn.click();
            const menu = page.locator(".proto-menu");
            await menu.waitFor();
            assert.deepEqual(await menu.locator(".pm-name").allTextContents(), ["Off", "Error", "Info", "Debug"]);
            await pickItem(page, menu.locator(".pm-item", { hasText: "Debug" }).first());
            await page.waitForFunction(() => document.querySelector('.ag-setting[data-key="log"] button.sess-pick')?.textContent.trim() === "Debug");
            // text: written on Enter, trimmed by the server
            const box = extra.locator("input");
            await reach(page, box);
            await box.fill("Answer briefly.");
            await box.press("Enter");
            await posted(posts, 5);
            assert.deepEqual(posts.slice(2), [
              { agent: "claude-split", field: "agent-model", value: "any" },
              { agent: "claude-split", field: "log", value: "debug" },
              { agent: "claude-split", field: "extra", value: "Answer briefly." },
            ]);
            assert.equal(await page.locator("select").count(), 0, "no native select");
            // every row fits the sheet, narrow too
            const over = await agent.locator(".ag-setting").evaluateAll((rs) => rs.filter((r) => r.scrollWidth > r.clientWidth + 1).map((r) => r.dataset.key));
            assert.deepEqual(over, []);
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
