// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group is listed by a name of the user's own, as a model is in
// its settings (煮酒 on Discord: GLM-5.3-Flash, where a group's id can only
// be glm-5.3-flash). The group editor folds "Listed as" under Advanced,
// closed while it is empty, its placeholder the group's id; typed, the
// hint under the name says agents pick it as group/GLM-5.3-Flash, and the
// group is saved with listedAs. Opened again, Advanced is open on it;
// cleared, the group is saved with listedAs "" and listed by its id again.
// In five languages, Chromium and WebKit, at 1100 and 420.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const openAdvanced = async (page) => {
  const d = page.locator(".rt-gedit .rt-gadv");
  await d.waitFor({ state: "attached" });
  if (!(await d.evaluate((e) => e.open))) await d.locator(":scope > summary").click();
};

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "rl/glm-5.3-flash", name: "glm-5.3-flash", providerName: "Relay", icon: "generic" },
  { id: "zp/glm-5.3-flash", name: "glm-5.3-flash", providerName: "Zhipu", icon: "generic" },
];
const members = ["rl/glm-5.3-flash", "zp/glm-5.3-flash"];
const saved = { listedAs: "" };
const groups = () => ({
  models, pools: [],
  groups: [{ id: "glm-5.3-flash", name: "GLM Flash", members, ready: true, listedAs: saved.listedAs || undefined,
    ref: "group/" + (saved.listedAs || "glm-5.3-flash"), memberInfo: members.map((id) => ({ id, ready: true })) }],
});

const words = {
  en: { edit: "Edit", save: "Save", label: "Listed as" },
  zh: { edit: "编辑", save: "保存", label: "列为" },
  "zh-TW": { edit: "編輯", save: "儲存", label: "列為" },
  ja: { edit: "編集", save: "保存", label: "表示 ID" },
  de: { edit: "Bearbeiten", save: "Speichern", label: "Gelistet als" },
};

function serve(lang, posts) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname.startsWith("/api/groups/")) {
      const body = JSON.parse(r.request().postData() || "{}");
      posts.push({ path: url.pathname, body });
      saved.listedAs = body.listedAs;
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) for (const width of [1100, 420]) {
    const w = words[lang];
    test(`${engine} ${lang} ${width}: a group is listed as a name of the user's own`, async (t) => {
      saved.listedAs = "";
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width, height: 2000 }, reducedMotion: "reduce" })).newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-group-listed-as.png`) });
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts));
      await page.goto("http://magpie.test/?view=groups");
      const card = page.locator(".rt-group", { hasText: "GLM Flash" });
      await card.waitFor();

      // at 420 the editor runs past the window's foot, and WebKit doesn't
      // scroll the page's own scroller to a click: wheel it into view, above
      // the editor's foot bar (.view-foot), which takes a click under it
      const reach = async (loc) => {
        await loc.waitFor();
        await page.mouse.move(width / 2, 600);
        for (let i = 0; i < 30; i++) {
          const b = await loc.boundingBox();
          const foot = await page.evaluate(() => document.querySelector(".view-foot")?.getBoundingClientRect().top ?? 2000);
          if (b && b.y >= 0 && b.y + b.height <= foot) return loc;
          await page.mouse.wheel(0, b && b.y < 0 ? -400 : 400);
          await page.waitForTimeout(50);
        }
        return loc;
      };
      const save = async () => {
        const ed = page.locator(".rt-gedit");
        await (await reach(ed.locator("button.primary", { hasText: w.save }))).click();
        await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
        return posts.filter((p) => p.path === "/api/groups/save").at(-1).body;
      };
      const ed = page.locator(".rt-gedit");
      const field = ed.locator("input.rt-glisted");
      const hinted = (ref) => page.waitForFunction((ref) => [...document.querySelectorAll(".rt-gedit .hint")].some((h) => h.textContent.includes(ref)), ref);

      await (await reach(card.locator("button", { hasText: w.edit }))).click();
      await ed.locator(".rt-gadv").waitFor({ state: "attached" });
      assert.equal(await ed.locator(".rt-gadv").evaluate((d) => d.open), false, "folded away while it is empty");
      await hinted("group/glm-5.3-flash");
      await openAdvanced(page);
      await reach(field);
      assert.equal(await field.locator("xpath=preceding-sibling::label[1]").textContent(), w.label);
      assert.equal(await field.inputValue(), "");
      assert.equal(await field.getAttribute("placeholder"), "glm-5.3-flash", "it says what it is listed as without one");
      // the field fits the editor at this width
      const fit = await field.evaluate((x) => {
        const b = x.getBoundingClientRect(), e = x.closest(".rt-gedit").getBoundingClientRect();
        return b.left >= e.left - 0.5 && b.right <= e.right + 0.5 && document.scrollingElement.scrollWidth <= document.scrollingElement.clientWidth;
      });
      assert.equal(fit, true, "the field overflows at " + width);
      await field.fill("GLM-5.3-Flash");
      await hinted("group/GLM-5.3-Flash");
      assert.equal((await save()).listedAs, "GLM-5.3-Flash");

      await (await reach(card.locator("button", { hasText: w.edit }))).click();
      await field.waitFor({ state: "attached" });
      assert.equal(await ed.locator(".rt-gadv").evaluate((d) => d.open), true, "opens on a name it is listed as");
      assert.equal(await field.inputValue(), "GLM-5.3-Flash");
      await hinted("group/GLM-5.3-Flash");
      await reach(field);
      await field.fill("");
      await hinted("group/glm-5.3-flash");
      const body = await save();
      assert.equal(body.listedAs, "", "cleared, it is sent so");
      assert.equal(body.id, "glm-5.3-flash", "its id stays");

      assert.equal(await page.evaluate(() => ["zh", "zh-TW", "ja", "de"].every((l) => I18N[l]["Listed as"])), true);
      assert.deepEqual(errors, []);
    });
  }
}
