// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group opened from its row folds back from the editor's heading
// (ARNO on Discord: 路由组详情现在可以单击展开，是否可以再加上单击收起):
// a click, or Enter on it, closes the editor while nothing was changed;
// with a change it stays open and says to Save or Cancel, so no edit is
// lost. Nothing is saved by folding. The heading looks as every editor's
// does: not the Models head's fold chip. English and Chinese.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "oa/gpt-6.1-sol", name: "gpt-6.1-sol", providerName: "OpenAI", icon: "generic", efforts: ["low", "medium", "high", "xhigh"], canFast: true },
  { id: "an/claude-opus-5-5", name: "claude-opus-5-5", providerName: "Anthropic", icon: "generic", canFast: true },
  { id: "rl/glm-5", name: "glm-5", providerName: "Relay", icon: "generic" },
];
const members = ["oa/gpt-6.1-sol:high", "an/claude-opus-5-5", "rl/glm-5"];
const saved = { firstToken: 0 };
const groups = () => ({
  models, pools: [],
  groups: [{ id: "sol", name: "Sol", members, routing: "order", ready: true, firstToken: saved.firstToken,
    memberInfo: members.map((id) => ({ id, ready: true })) }],
});

const words = {
  en: { fold: "Click to fold it", first: "Save or Cancel your changes first", cancel: "Cancel" },
  zh: { fold: "点击收起", first: "有未保存的修改，请先保存或取消", cancel: "取消" },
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
    // the card's savings line is a read (GET), not a save (#8263)
    if (url.pathname === "/api/groups/savings") return json({});
    if (url.pathname === "/api/groups/saved") return json({}); // what every group saved, over the page (saved.js)
    // the editor's dry plan of where requests would go: a read, not a save
    if (url.pathname === "/api/groups/plan") return json({});
    if (url.pathname.startsWith("/api/groups/")) {
      const body = JSON.parse(r.request().postData() || "{}");
      posts.push({ path: url.pathname, body });
      saved.firstToken = body.firstToken || 0;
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
  for (const lang of ["en", "zh"]) {
    const w = words[lang];
    test(`${engine} ${lang}: an open group folds back from its heading`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      // tall enough for the whole editor, its Cancel clicked where it is
      // (under the names setting over the groups)
      // the window wider by the sidebar beside the page: the editor's foot in sight
      const page = await (await browser.newContext({ viewport: { width: 1360, height: 1700 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts));
      await page.goto("http://magpie.test/?view=groups");
      const card = page.locator(".rt-group", { hasText: "Sol" });
      const ed = page.locator(".rt-gedit"), head = ed.locator(".ehead");
      const closed = () => page.waitForFunction(() => !document.querySelector(".rt-gedit") && document.querySelector(".rt-group"));

      // opened from the row, folded from the heading
      await card.locator(".main").click();
      await head.waitFor();
      assert.equal(await head.getAttribute("title"), w.fold);
      assert.equal(await head.getAttribute("aria-expanded"), "true");
      // laid out as every editor's heading (the owner, 10-21: the space
      // above it differed from below, and its line curved at the ends):
      // no padding above, square corners on its line, its name in the
      // page's colour, and no box drawn over it on hover
      await head.hover();
      const look = await head.evaluate((h) => {
        const s = getComputedStyle(h), b = getComputedStyle(h.querySelector("b"));
        return { top: s.paddingTop, left: s.paddingLeft, radius: s.borderBottomLeftRadius, bg: s.backgroundColor,
          name: b.color, fg: getComputedStyle(document.body).color, display: s.display };
      });
      assert.deepEqual({ top: look.top, left: look.left, radius: look.radius, display: look.display },
        { top: "0px", left: "0px", radius: "0px", display: "flex" }, JSON.stringify(look));
      assert.match(look.bg, /^(transparent|rgba\(0, 0, 0, 0\))$/, "no box on hover");
      assert.equal(look.name, look.fg, "the name is in the page's colour");
      await head.click();
      await closed();

      // and from the keyboard
      await card.locator(".main").click();
      await head.focus();
      await page.keyboard.press("Enter");
      await closed();

      // a change keeps it open, and says so; Cancel still closes it
      await card.locator(".main").click();
      await ed.locator("input").first().fill("Sol 2");
      await head.click();
      await page.locator("#status").filter({ hasText: w.first }).waitFor();
      assert.equal(await ed.locator("input").first().inputValue(), "Sol 2", "the edit is kept");
      await ed.locator("button", { hasText: new RegExp("^" + w.cancel + "$") }).click();
      await page.locator("dialog.action-confirm[open] button").last().click();
      await closed();

      assert.deepEqual(posts, [], "folding saves nothing");
      assert.deepEqual(errors, []);
    });
  }
}
