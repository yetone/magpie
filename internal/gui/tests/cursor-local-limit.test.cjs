// Run with Node's test runner and Playwright on the module path; see README.md.
// Cursor Private Inference from 3.35.4 takes no endpoint from the variables
// (#10521, CyberBenQG on X): its row says so whole, in every language and in
// a narrow window, connected (where it said it was on magpie while no chat
// arrived) or not, and an older one's row is as it was. No backend: the API
// is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const LIMIT = "Cursor 3.35.4 and later no longer uses magpie's gateway; 3.34.23 still does.";
const agent = (id, name) => ({ id, name, path: "/test/" + id, wired: true, fields: [{ key: "model", label: "model", value: "", options: [] }] });
const cursorLocal = (on, limit) => ({
  id: "cursor-local", name: "Cursor Private Inference", icon: "cursor", path: "", launch: "CURSOR", wired: on, limit,
  fields: [{ key: "provider", label: "provider", value: on ? "magpie" : "", options: [{ value: "magpie", label: "magpie", icon: "magpie" }] }],
});
const serve = (lang, a) => async (route) => {
  const url = new URL(route.request().url());
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [agent("claude", "Claude Code"), agent("codex", "Codex"), a], profiles: [], settings: { lang, theme: "light" } } });
  if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
  if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
  if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
  if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  await route.fulfill({ body: await fs.readFile(file), contentType });
};
const row = `.row.agent[data-id="cursor-local"]`;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Cursor Private Inference's row says the versions that take magpie", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const said = new Set();
    const open = async (lang, width, a) => {
      const page = await (await browser.newContext({ viewport: { width, height: 800 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, a));
      await page.goto("http://magpie.test/");
      if (!a.wired) await page.locator(".agent-more").click();
      const line = page.locator(`${row} .ag-st`);
      await line.waitFor({ state: "visible" });
      // the fold has opened: measured and shot as it stays
      await page.waitForFunction(() => !document.getAnimations().some((x) => x.playState === "running" && x.effect.getComputedTiming().iterations !== Infinity));
      const got = await line.evaluate((el) => {
        const w = el.querySelector(".ag-st-t"), r = el.getBoundingClientRect(), box = el.closest(".row").getBoundingClientRect();
        return { text: w.textContent, cut: w.scrollWidth > w.clientWidth + 1 || w.scrollHeight > w.clientHeight + 1,
          out: r.right > box.right + 1 || document.documentElement.scrollWidth > innerWidth, wait: el.classList.contains("wait") };
      });
      if (process.env.SHOT && width !== 760) await page.screenshot({ path: path.join(process.env.SHOT, `${engine}-${lang}-${width}-${a.wired ? "on" : "off"}.png`) });
      await page.context().close();
      assert.deepEqual(errors, []);
      return got;
    };
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const width of [980, 420]) for (const on of [true, false]) {
      const where = `${lang} ${width} ${on ? "connected" : "not connected"}`;
      const got = await open(lang, width, cursorLocal(on, LIMIT));
      assert(got.text.includes("3.35.4") && got.text.includes("3.34.23"), `${where}: ${got.text}`);
      assert.equal(got.text === LIMIT, lang === "en", `${where}: ${got.text}`);
      assert(!got.cut && !got.out, `${where}: cut or out of its row: ${JSON.stringify(got)}`);
      assert.equal(got.wait, on, where + ": marked as working");
      said.add(got.text);
    }
    assert.equal(said.size, 6, "a language says another's words: " + [...said].join(" | "));
    // a version that takes magpie: nothing of it
    for (const on of [true, false]) {
      const got = await open("en", 980, cursorLocal(on));
      assert(!got.text.includes("3.35.4") && !got.wait, got.text);
    }
  });
}
