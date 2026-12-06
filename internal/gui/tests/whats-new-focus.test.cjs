// Run with Node's test runner and Playwright on the module path; see README.md.
// What's yours first (neko1990 on X: the notes should show the changes to
// the agents, providers and plugins I use, and the ones I don't use
// shouldn't take my attention). A line naming an agent connected, a
// provider added, a subscription's agent or a plugin that is on comes first
// in its section; one naming only what isn't used folds under Other
// changes, closed, under its heading; one naming nothing stays. A heading
// left with nothing goes, and the counts follow. With nothing set up the
// notes are as they were. In the dialog after an update (merged), a single
// release's and the update's ask, every language, wide and narrow,
// Chromium and WebKit; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const NOTES_2 = [
  "## Bug Fixes",
  "",
  "- The window remembers its size.",
  "- Crush reads its config again.",
  "- Fixed DeepSeek's reasoning on long turns.",
  "- StepFun's Step Plan windows show again.",
  "- Codex sessions keep their titles.",
  "",
  "## Improvements",
  "",
  "- Kiro accounts refresh before they expire.",
].join("\n");
const NOTES_1 = [
  "## Bug Fixes",
  "",
  "- OpenAI-compatible endpoints keep their headers.",
  "- Zed's sign-in no longer loops.",
  "- Crush and Codex share the gateway key.",
].join("\n");
const RELEASES = [{ version: "0.1.702", notes: NOTES_2 }, { version: "0.1.701", notes: NOTES_1 }];

// used: Codex connected, DeepSeek added, the Zed plugin on; not used:
// Crush, StepFun, the Kiro plugin (off)
const USED = {
  agents: [
    { id: "codex", name: "Codex", icon: "generic", wired: true, fields: [] },
    { id: "crush", name: "Crush", icon: "generic", fields: [] },
  ],
  providers: {
    providers: [{ id: "ds", name: "DeepSeek", preset: "deepseek", models: [] }],
    presets: [{ id: "deepseek", name: "DeepSeek", added: true }, { id: "stepfun", name: "StepFun" }, { id: "stepfun-cn", name: "StepFun (China)" }],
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
    if (url.pathname === "/api/whatsnew") return json({ show: true, current: "0.1.702", releases: ctl.releases });
    if (url.pathname === "/api/update/notes") return json({ latest: "0.1.701", releases: [RELEASES[1]] });
    if (url.pathname === "/api/whatsnew/seen") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const OTHER = { en: "Other changes", zh: "其他更新", "zh-TW": "其他更新", ja: "その他の変更", de: "Weitere Änderungen" };
const lines = (box) => box.evaluateAll((ls) => ls.map((l) => (l.firstChild.textContent || "").trim()));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [900, 420]) {
    for (const lang of Object.keys(OTHER)) {
      test(`${engine} ${width}px ${lang}: what's yours first in What's new`, async (t) => {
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
          return { page, errors, dialog: page.locator("#modal .editor.whatsnew") };
        };

        // many releases merged: yours first, the rest folded, closed
        {
          const { page, errors, dialog } = await open({ used: true, releases: RELEASES });
          await dialog.waitFor();
          const notes = dialog.locator(".wn-merged").first();
          const shown = notes.locator(":scope > ul > li");
          assert.deepEqual(await lines(shown), [
            "Fixed DeepSeek's reasoning on long turns.",
            "Codex sessions keep their titles.",
            "Zed's sign-in no longer loops.",
            "Crush and Codex share the gateway key.",
            "The window remembers its size.",
            "OpenAI-compatible endpoints keep their headers.",
          ]);
          // Improvements had Kiro's line alone: its heading goes with it
          assert.equal(await notes.locator(":scope > .wn-h").count(), 1);
          assert.equal(await notes.locator(":scope > .wn-h .wn-n").textContent(), "6");
          const fold = notes.locator(":scope > details.wn-other");
          assert.equal(await fold.evaluate((d) => d.open), false, "folded, closed");
          assert.equal(await fold.locator("summary").textContent(), OTHER[lang] + "3");
          assert.equal(await fold.locator("li").first().isVisible(), false);
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-closed.png`) });
          }
          await fold.locator("summary").click();
          assert.equal(await fold.evaluate((d) => d.open), true);
          assert.deepEqual(await lines(fold.locator("li")), [
            "Kiro accounts refresh before they expire.",
            "Crush reads its config again.",
            "StepFun's Step Plan windows show again.",
          ]);
          assert.equal(await fold.locator(".wn-h").count(), 2, "each under its heading");
          assert.deepEqual(await fold.locator(".wn-h .wn-n").allTextContents(), ["1", "2"]);
          if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-open.png`) });
          // nothing wider than the dialog at a narrow width
          assert.equal(await dialog.evaluate((d) => d.scrollWidth <= d.clientWidth + 1), true, "nothing spills sideways");
          assert.deepEqual(errors, []);
          await page.close();
        }

        // one release, drawn as written: the same order, the same fold
        {
          const { page, errors, dialog } = await open({ used: true, releases: [RELEASES[1]] });
          await dialog.waitFor();
          const notes = dialog.locator(".wn-rel .wn-notes").first();
          assert.deepEqual(await lines(notes.locator(":scope > ul > li")), [
            "Zed's sign-in no longer loops.",
            "Crush and Codex share the gateway key.",
            "OpenAI-compatible endpoints keep their headers.",
          ]);
          assert.equal(await notes.locator("details.wn-other").count(), 0, "nothing to fold");
          assert.deepEqual(errors, []);
          await page.close();
        }

        // nothing set up: the notes as they were, no fold
        {
          const { page, errors, dialog } = await open({ used: false, releases: RELEASES });
          await dialog.waitFor();
          const notes = dialog.locator(".wn-merged").first();
          assert.equal(await notes.locator("details").count(), 0);
          assert.equal(await notes.locator("li").count(), 9);
          assert.equal(await lines(notes.locator("li").first()).then((x) => x[0]), "Kiro accounts refresh before they expire.");
          assert.deepEqual(errors, []);
          await page.close();
        }

        // the update's ask: the same order
        {
          const { page, errors, dialog } = await open({ used: true, releases: [] });
          await page.waitForTimeout(300);
          await page.evaluate(() => import("./whatsnew.js").then(() => window.wnConfirm({ latest: "0.1.701", current: "0.1.700" }, () => {}, null)));
          await page.locator("#modal .update-ask").waitFor();
          assert.deepEqual(await lines(page.locator("#modal .update-ask .wn-notes > ul > li")), [
            "Zed's sign-in no longer loops.",
            "Crush and Codex share the gateway key.",
            "OpenAI-compatible endpoints keep their headers.",
          ]);
          assert.equal(await dialog.count(), 1);
          assert.deepEqual(errors, []);
          await page.close();
        }
      });
    }
  }
}
