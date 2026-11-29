// Run with Node's test runner and Playwright on the module path; see README.md.
// An account's row on the provider editor draws every usage window its
// reading has, not the first three (Axel Burks on Discord: a plan of five
// packages showed three, the rest in the line's tooltip only, their resets
// and caps out of reach). Each window has its name, its meter, its figure
// and when it starts again, and each is a button that sets its own cap
// (provider/windowcap with its capId), the fifth as the first. The line
// wraps inside the row, at a narrow and a wide window, in Chromium and
// WebKit and every language; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const inHours = (h) => new Date(Date.now() + h * 3600e3 + 60e3).toISOString();
const win = (name, used, h) => ({ name, capId: name.toLowerCase(), used, resetsAt: inHours(h), capped: true });
const NAMES = ["5 hours", "Weekly", "Daily credits", "Monthly", "Image credits"];
const codex = () => ({
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "", on: true }],
  agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: {
    agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PRO",
    logins: [
      { user: "me@example.com", plan: "PRO", active: true, on: true },
      { user: "two@example.com", plan: "PLUS", on: true },
    ],
  },
});
const usage = () => ({
  "me@example.com": { provider: "codex", windows: NAMES.map((n, i) => win(n, 10 + i * 15, 3 + i * 40)) },
  "two@example.com": { provider: "codex", windows: [win("5 hours", 20, 4), win("Weekly", 30, 100)] },
});
const off = { en: "No cap on this window", zh: "此窗口不设上限", "zh-TW": "此時段不設上限", ja: "このウィンドウは上限なし", de: "Kein Limit für dieses Zeitfenster" };

function serve(lang, posts) {
  const providers = { providers: [codex()], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/login/usage") return json(url.searchParams.get("agent") === "codex" ? usage() : {});
    if (url.pathname === "/api/provider/windowcap" && route.request().method() === "POST") {
      const body = route.request().postDataJSON();
      posts.push(body);
      const p = providers.providers[0], k = body.account.toLowerCase();
      p.accountWindowCaps = { ...p.accountWindowCaps, [k]: { ...p.accountWindowCaps?.[k], [body.window]: body.cap } };
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [390, 1100]) {
    for (const lang of Object.keys(off)) {
      test(`${engine} ${width} ${lang}: an account's row draws every window, each with its reset and its own cap`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-every-window.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Codex" }).first().click();
        const row = page.locator('.editor .accts .acc[data-account-id="me@example.com"]');
        await row.locator(".aq-w").first().waitFor();

        const names = await page.evaluate((ns) => ns.map((n) => t(n)), NAMES);
        const drawn = await row.locator(".aq-w").evaluateAll((ms) => ms.map((m) => {
          const r = m.getBoundingClientRect(), box = m.closest(".acc").getBoundingClientRect();
          return {
            name: m.querySelector(".aq-n")?.textContent, figure: m.querySelector("b")?.textContent || "", reset: m.querySelector(".aq-r")?.textContent || "",
            track: !!m.querySelector(".aq-track"), button: m.getAttribute("role") === "button", title: m.title,
            inside: r.width > 0 && r.left >= box.left - 0.5 && r.right <= box.right + 0.5,
          };
        }));
        assert.deepEqual(drawn.map((d) => d.name), names, "every window, in its order");
        for (const d of drawn) {
          assert(d.figure && d.track, `${d.name}: its figure and meter`);
          assert(d.reset, `${d.name}: when it starts again`);
          assert(d.button, `${d.name}: a button to set its cap`);
          assert(d.inside, `${d.name}: inside the account's row`);
        }
        // nothing left for the line's tooltip alone
        const tip = (await row.locator(".aq").getAttribute("title")) || "";
        for (const n of names) assert(!tip.includes(n), `${n} is in the line's tooltip: ${tip}`);
        // the other account keeps its two
        assert.equal(await page.locator('.editor .accts .acc[data-account-id="two@example.com"] .aq-w').count(), 2);

        // the fifth sets its own cap as the first does
        const fifth = row.locator('.aq-set[role="button"]').nth(4);
        await fifth.scrollIntoViewIfNeeded();
        await fifth.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        await menu.locator(".pm-item", { has: page.locator(".pm-name", { hasText: off[lang] }) }).click();
        for (let i = 0; i < 60 && !posts.length; i++) await page.waitForTimeout(50);
        assert.deepEqual(posts, [{ id: "codex", account: "me@example.com", window: "image credits", cap: 100 }]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
