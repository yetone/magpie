// Run with Node's test runner and Playwright on the module path; see README.md.
// What's new grouped by area (tw2k on X: under New features the lines were
// one heap, the main parts' changes beside a replay's mouse wheel). A
// release's notes name each line's area with a ### heading under its kind
// (site/notes.mjs); the dialog draws them under the kind, magpie's main
// parts first whatever order the release wrote them in, a line from an
// older release with no area under Other, last. Notes with no area are
// drawn as they were. What's yours first still holds: a line folded under
// Other changes keeps its kind and its area there, and an area left with
// nothing goes. Merged and a single release, every language, wide and
// narrow, Chromium and WebKit; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

// as usemagpie.ai sends them to an app that says areas=1: in Chinese for
// zh, the English headings for every other language
const NEW = {
  en: [
    "## Features",
    "### Interface",
    "- Kiro's usage shows in the tray.",
    "### Routing",
    "- Groups fall back to the next model.",
    "",
    "## Bug Fixes",
    "### Providers",
    "- StepFun's Step Plan windows show again.",
    "- DeepSeek keys are checked once.",
    "### Routing",
    "- A relay's echo is never read as a refusal.",
  ].join("\n"),
  zh: [
    "## 新功能",
    "### 界面",
    "- Kiro's usage shows in the tray.",
    "### 路由",
    "- Groups fall back to the next model.",
    "",
    "## 错误修复",
    "### 供应商",
    "- StepFun's Step Plan windows show again.",
    "- DeepSeek keys are checked once.",
    "### 路由",
    "- A relay's echo is never read as a refusal.",
  ].join("\n"),
};
// a release from before areas
const OLD = "## Bug Fixes\n\n- The window remembers its size.\n- Crush reads its config again.";

const WORDS = {
  en: { Features: "Features", "Bug Fixes": "Bug Fixes", Routing: "Routing", Providers: "Providers", Interface: "Interface", Other: "Other" },
  zh: { Features: "新功能", "Bug Fixes": "错误修复", Routing: "路由", Providers: "供应商", Interface: "界面", Other: "其他" },
  "zh-TW": { Features: "新功能", "Bug Fixes": "錯誤修正", Routing: "路由", Providers: "供應商", Interface: "介面", Other: "其他" },
  ja: { Features: "新機能", "Bug Fixes": "バグ修正", Routing: "ルーティング", Providers: "プロバイダ", Interface: "インターフェイス", Other: "その他" },
  de: { Features: "Neue Funktionen", "Bug Fixes": "Fehlerbehebungen", Routing: "Weiterleitung", Providers: "Anbieter", Interface: "Oberfläche", Other: "Sonstige" },
};

// used: DeepSeek added, the Zed plugin on; not used: StepFun, the Kiro
// plugin (off), Crush
const USED = {
  agents: [{ id: "crush", name: "Crush", icon: "generic", fields: [] }, { id: "codex", name: "Codex", icon: "generic", wired: true, fields: [] }],
  providers: {
    providers: [{ id: "ds", name: "DeepSeek", preset: "deepseek", models: [] }],
    presets: [{ id: "deepseek", name: "DeepSeek", added: true }, { id: "stepfun", name: "StepFun" }],
  },
  plugins: [{ spec: "@magpie-community/opencode-zed-auth", providers: ["Zed"], moved: [] }, { spec: "@magpie-community/opencode-kiro-auth", off: true, providers: ["Kiro"], moved: [] }],
};

function serve(lang, ctl) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light"};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: ctl.used ? USED.agents : [], profiles: [], settings: { lang, theme: "light", agentOrder: [] } });
    if (url.pathname === "/api/providers") return json(ctl.used ? USED.providers : {});
    if (url.pathname === "/api/plugins") return json({ plugins: ctl.used ? USED.plugins : [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/update") return json({ state: "latest", current: "0.1.700" });
    if (url.pathname === "/api/whatsnew") return json({ show: true, current: ctl.releases[0].version, releases: ctl.releases });
    if (url.pathname === "/api/whatsnew/seen") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// outline is a notes box's headings and lines in order: "## kind n",
// "### area", "- line"
const outline = (box) => box.evaluate((b) => [...b.children].flatMap((n) => {
  if (n.classList.contains("wn-area")) return ["### " + n.textContent];
  if (n.classList.contains("wn-h")) return ["## " + [...n.childNodes].map((c) => c.textContent).join(" ").trim()];
  if (n.tagName === "UL") return [...n.children].map((li) => "- " + li.firstChild.textContent.trim());
  return [];
}));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [900, 420]) {
    for (const lang of Object.keys(WORDS)) {
      test(`${engine} ${width}px ${lang}: What's new groups each kind's lines by area`, async (t) => {
        const w = WORDS[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
        t.after(async () => browser.close());
        const open = async (ctl) => {
          const page = await context.newPage();
          page.setDefaultTimeout(8000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, ctl));
          await page.goto("http://magpie.test/");
          const dialog = page.locator("#modal .editor.whatsnew");
          await dialog.waitFor();
          return { page, errors, dialog };
        };
        const notes = NEW[lang] || NEW.en;
        const shot = async (page, name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `areas-${engine}-${width}-${lang}-${name}.png`) });
        };

        // merged with an older release: the main parts first, the old
        // lines under Other, last
        {
          const { page, errors, dialog } = await open({ releases: [{ version: "0.1.702", notes }, { version: "0.1.701", notes: OLD }] });
          const box = dialog.locator(".wn-merged").first();
          assert.deepEqual(await outline(box), [
            `## ${w.Features} 2`,
            `### ${w.Routing}`, "- Groups fall back to the next model.",
            `### ${w.Interface}`, "- Kiro's usage shows in the tray.",
            `## ${w["Bug Fixes"]} 5`,
            `### ${w.Routing}`, "- A relay's echo is never read as a refusal.",
            `### ${w.Providers}`, "- StepFun's Step Plan windows show again.", "- DeepSeek keys are checked once.",
            `### ${w.Other}`, "- The window remembers its size.", "- Crush reads its config again.",
          ]);
          // an area heading is quieter than its kind's
          const [kind, area] = await Promise.all([box.locator(".wn-h:not(.wn-area)").first(), box.locator(".wn-area").first()].map((l) => l.evaluate((e) => parseFloat(getComputedStyle(e).fontSize))));
          assert.ok(area < kind, `area ${area}px under kind ${kind}px`);
          await shot(page, "merged");
          assert.equal(await dialog.evaluate((d) => d.scrollWidth <= d.clientWidth + 1), true, "nothing spills sideways");
          assert.deepEqual(errors, []);
          await page.close();
        }

        // one release, as written, its headings in the GUI's words
        {
          const { page, errors, dialog } = await open({ releases: [{ version: "0.1.702", notes }] });
          const box = dialog.locator(".wn-rel .wn-notes").first();
          assert.deepEqual(await outline(box), [
            `## ${w.Features}`,
            `### ${w.Interface}`, "- Kiro's usage shows in the tray.",
            `### ${w.Routing}`, "- Groups fall back to the next model.",
            `## ${w["Bug Fixes"]}`,
            `### ${w.Providers}`, "- StepFun's Step Plan windows show again.", "- DeepSeek keys are checked once.",
            `### ${w.Routing}`, "- A relay's echo is never read as a refusal.",
          ]);
          assert.deepEqual(errors, []);
          await page.close();
        }

        // releases from before areas: as they were, no area heading
        {
          const { page, errors, dialog } = await open({ releases: [{ version: "0.1.701", notes: OLD }, { version: "0.1.700", notes: "## Features\n\n- A thing." }] });
          const box = dialog.locator(".wn-merged").first();
          assert.deepEqual(await outline(box), [`## ${w.Features} 1`, "- A thing.", `## ${w["Bug Fixes"]} 2`, "- The window remembers its size.", "- Crush reads its config again."]);
          assert.deepEqual(errors, []);
          await page.close();
        }

        // what's yours first: StepFun and Kiro aren't used, so their lines
        // fold under Other changes with their kind and area, and Interface,
        // left with nothing, goes
        {
          const { page, errors, dialog } = await open({ used: true, releases: [{ version: "0.1.702", notes }, { version: "0.1.701", notes: OLD }] });
          const box = dialog.locator(".wn-merged").first();
          assert.deepEqual(await outline(box), [
            `## ${w.Features} 1`,
            `### ${w.Routing}`, "- Groups fall back to the next model.",
            `## ${w["Bug Fixes"]} 3`,
            `### ${w.Routing}`, "- A relay's echo is never read as a refusal.",
            `### ${w.Providers}`, "- DeepSeek keys are checked once.",
            `### ${w.Other}`, "- The window remembers its size.",
          ]);
          const fold = box.locator(":scope > details.wn-other");
          assert.equal(await fold.evaluate((d) => d.open), false, "folded, closed");
          await fold.locator("summary").click();
          assert.deepEqual(await outline(fold.locator(".wn-notes").first()), [
            `## ${w.Features} 1`, `### ${w.Interface}`, "- Kiro's usage shows in the tray.",
            `## ${w["Bug Fixes"]} 2`, `### ${w.Providers}`, "- StepFun's Step Plan windows show again.", `### ${w.Other}`, "- Crush reads its config again.",
          ]);
          await shot(page, "focus");
          assert.equal(await dialog.evaluate((d) => d.scrollWidth <= d.clientWidth + 1), true, "nothing spills sideways");
          assert.deepEqual(errors, []);
          await page.close();
        }
      });
    }
  }
}
