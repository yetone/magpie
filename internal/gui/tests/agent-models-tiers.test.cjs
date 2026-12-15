// Run with Node's test runner and Playwright on the module path; see README.md.
// Claude Code's model list offers a switch (default on) to include or omit
// the extra tier rows (opus, sonnet, haiku, fable) in /model when its
// built-in lineup is replaced (sleepy_shibe on Discord). Other agents don't
// show it, and the Order view hides it. Tested across locales and viewports.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { saved } = require("./agent-models-waits.cjs");

const assets = path.resolve(__dirname, "../assets");

const magpie = ["pro", "flash"].map((m) => ({
  value: "relay/" + m, label: "relay-" + m, ref: "relay/" + m, note: "Relay · via magpie", group: "Relay", icon: "generic",
}));
const list = magpie.map((o, i) => ({ id: o.ref, name: o.label, group: "Relay", icon: "generic", inUse: i === 0 }));

function fixture(lang) {
  let tierRowsHidden = false;
  const posts = [];
  const count = { shown: list.length, listed: list.length };
  const state = () => ({
    agents: [
      { id: "claude", name: "Claude Code", icon: "claude-color", path: "/fixture/claude", wired: true, models: count,
        fields: [{ key: "model", label: "model", value: "relay/pro", options: magpie }] },
      { id: "codex", name: "Codex", icon: "codex-color", path: "/fixture/codex", wired: true, models: count,
        fields: [{ key: "model", label: "model", value: "relay/pro", options: magpie }] },
    ],
    profiles: [], settings: { lang, theme: "light" },
  });
  async function serve(route) {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    const m = url.pathname.match(/^\/api\/agent-models\/(\w+)$/);
    if (m) {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        posts.push({ id: m[1], ...body });
        if (body.tierRowsHidden !== undefined) {
          if (m[1] !== "claude") return route.fulfill({ status: 500, json: { error: "not claude" } });
          tierRowsHidden = body.tierRowsHidden;
          return json({ tierRowsHidden });
        }
        return json({ models: list, count });
      }
      return json({
        models: list, ordered: false, only: false,
        own: m[1] === "claude", ownHidden: false,
        tierRows: m[1] === "claude", tierRowsHidden: m[1] === "claude" && tierRowsHidden,
      });
    }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  }
  return { serve, posts };
}

const W = {
  en: { show: "Show tier rows in /model", order: "Order", all: "All" },
  zh: { show: "在 /model 显示档位项", order: "排序", all: "全部" },
  de: { show: "Stufen in /model zeigen", order: "Reihenfolge", all: "Alle" },
  ja: { show: "/model にティア項目を表示", order: "並び順", all: "すべて" },
};
const row = (id) => `.row.agent[data-id="${id}"]`;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(W)) {
    for (const width of [420, 1100]) {
      test(`${engine} ${lang} ${width}: Claude Code tier rows switch in model list`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await browser.newPage({ viewport: { width, height: 760 } });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const fx = fixture(lang);
        await page.route("**/*", fx.serve);
        t.after(async () => { await browser.close(); });

        await page.goto("http://magpie.test/?view=agents");
        await page.locator(row("claude")).waitFor();
        const pop = page.locator(".am-pop:not(.leaving)");
        const open = async (id) => {
          const r = page.locator(row(id));
          const entry = r.locator(".ag-exp .ag-chips .ag-quiet");
          if (!(await entry.isVisible())) await r.locator(".ag-link").click();
          await entry.waitFor();
          await page.waitForFunction(() => document.getAnimations().length === 0);
          await entry.click();
          await pop.waitFor();
        };
        const close = async () => {
          await page.keyboard.press("Escape");
          await pop.waitFor({ state: "detached" });
        };

        await open("claude");
        const box = pop.locator(".am-tiers");
        const sw = box.locator(".lib-switch");
        assert.equal((await box.innerText()).trim(), w.show);
        assert.equal(await sw.getAttribute("role"), "switch");
        assert.equal(await sw.getAttribute("aria-checked"), "true");
        const pb = await pop.boundingBox(), bb = await box.boundingBox();
        assert(bb.x >= pb.x && bb.x + bb.width <= pb.x + pb.width + 0.5, `${JSON.stringify(bb)} in ${JSON.stringify(pb)}`);
        assert.equal(await box.evaluate((e) => e.querySelector("span").scrollWidth <= e.querySelector("span").clientWidth), true, "label clipped");

        // Order view hides the switch.
        await pop.locator(".am-seg button", { hasText: w.order }).click();
        assert(await box.isHidden());
        await pop.locator(".am-seg button", { hasText: w.all }).click();
        assert(await box.isVisible());

        // Toggle off -> POST tierRowsHidden: true.
        await sw.click();
        await saved(page);
        assert.deepEqual(fx.posts.at(-1), { id: "claude", tierRowsHidden: true });
        assert.equal(await sw.getAttribute("aria-checked"), "false");

        // Reopen reflects saved off state; toggle back on.
        await close();
        await open("claude");
        assert.equal(await sw.getAttribute("aria-checked"), "false");
        await box.locator("span").click();
        await saved(page);
        assert.deepEqual(fx.posts.at(-1), { id: "claude", tierRowsHidden: false });
        assert.equal(await sw.getAttribute("aria-checked"), "true");
        await close();

        // Non-Claude agent has no tier rows switch.
        await open("codex");
        assert.equal(await pop.locator(".am-tiers").count(), 0);
        await close();

        assert.deepEqual(errors, []);
      });
    }
  }
}
