// Run with Node's test runner and Playwright on the module path; see README.md.
// A Grok account or an xAI key that refused a conversation, which the
// gateway keeps from it for a while, says so on its row with Try now
// (IAn2018cs on X): it doesn't rest, so the row says how many and after when
// to retry, xAI's words, and that every other conversation goes on. The
// account here holds three, the key one. In every language, at 980 and
// 420 px, light and dark.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const SAID = "Grok: This request is not permitted. (permission-denied)";
const USER = "Max@Example.com", OTHER = "two@example.com";
const held = (key, until, more) => ({ why: "other", status: 403, until, key, by: "conversation", conversations: 1, vendor: "xAI", error: SAID, ...more });
const base = { icon: "", chat: "", responses: "", anthropic: "", catalog: "", models: [{ id: "grok-4.7", name: "Grok 4.7", on: true }], agents: [], fallback: [], headers: {}, keyList: [], proxy: "" };
const grok = (until) => ({
  ...base, id: "grok", name: "Grok",
  account: { agent: "grok", agentName: "Grok", user: USER, plan: "", logins: [{ user: USER, active: true, on: true }, { user: OTHER, on: true }] },
  accountRests: { "max@example.com": [held("grok@max@example.com", until, { conversations: 3 })] },
});
const xai = (until) => ({
  ...base, id: "xai", name: "xAI", icon: "generic", chat: "https://api.x.ai/v1", key: { set: true, masked: "xai-…one" }, balanceToken: { takes: false, set: false },
  keyList: [
    { id: "aaaaaaaaaa", name: "", masked: "xai-…one", on: true, active: true },
    { id: "bbbbbbbbbb", name: "Team", masked: "xai-…two", on: true, rest: held("xai#bbbbbbbbbb", until, { why: "refused" }) },
  ],
});

function serve(lang, theme, until, lifted) {
  const settings = { theme, lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const providers = { providers: [grok(until), xai(until)], presets: [], excluded: [], gateway: { running: true, window: true },
    plugins: [{ id: "grok", pid: "grok", name: "Grok", icon: "", spec: "@magpie-community/opencode-grok-auth" }] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/gateway/unrest") { lifted.push(JSON.parse(route.request().postData() || "{}")); return json({ lifted: true }); }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/login/usage") return json({});
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: an account and a key xAI refused a conversation on say so on their rows, with Try now`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const [width, theme] of [[980, "light"], [420, "light"], [980, "dark"], [420, "dark"]]) {
        const until = new Date(Date.now() + 30 * 60e3).toISOString(), lifted = [];
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, colorScheme: theme, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, theme, until, lifted));
        const shot = async (what) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${theme}-${what}.png`) });
        };
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
        const says = async (line, n) => {
          const back = await page.evaluate((u) => restBack(u), until);
          assert.equal(await line.count(), 1);
          const text = await line.locator(".key-rest").textContent();
          assert.equal(text, await tr(n > 1 ? "{vendor} refused {n} conversations, retry after {time}" : "{vendor} refused a conversation, retry after {time}", { vendor: "xAI", n, time: back }));
          assert.ok(text.includes("xAI") && text.includes(back) && (n === 1 || text.includes(`${n}`)), text);
          if (lang === "en") assert.equal(text, n > 1 ? `xAI refused ${n} conversations, retry after ${back}` : `xAI refused a conversation, retry after ${back}`);
          else assert.ok(!text.includes("refused"), text);
          if (lang === "zh") assert.equal(text, `xAI 拒绝了 ${n} 个对话，${back} 后再试`);
          assert.equal(await line.locator(".key-rest-said").textContent(), SAID);
          assert.deepEqual(await line.locator(".key-rest-why").allTextContents(), [
            await tr(n > 1 ? "Until then those conversations go to other accounts and providers. Every other conversation still uses this one." : "Until then that conversation goes to other accounts and providers. Every other conversation still uses this one."),
            await tr(n > 1 ? "Used again from those conversations' next requests" : "Used again from that conversation's next request"),
          ]);
          assert.equal(await line.locator(".key-unrest").textContent(), await tr("Try now"));
          assert.ok(await line.locator(".key-unrest").isVisible());
          const [chip, go] = [await line.locator(".key-rest").boundingBox(), await line.locator(".key-unrest").boundingBox()];
          assert.ok(chip.x + chip.width <= go.x + 1 || chip.y + chip.height <= go.y + 1, `the line is clear of Try now at ${width}px: ${JSON.stringify([chip, go])}`);
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `no sideways scroll at ${width}px`);
        };

        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Grok" }).first().click();
        const row = (id) => page.locator(`.editor .accts .acc[data-account-id="${id}"]`);
        await row(USER).waitFor();
        const line = row(USER).locator(".key-rest-line");
        await says(line, 3);
        assert.equal(await row(OTHER).locator(".key-rest-line").count(), 0);
        const box = await row(USER).boundingBox(), lb = await line.boundingBox();
        assert.ok(lb.x >= box.x && lb.x + lb.width <= box.x + box.width + 1, `the line fits its row at ${width}px`);
        await shot("account");
        await line.locator(".key-unrest").click();
        await page.waitForFunction(() => !document.querySelector(".editor .key-rest-line"));
        assert.deepEqual(lifted, [{ key: "grok@max@example.com" }]);

        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "xAI" }).first().click();
        await page.locator(".editor .key-rest-line").first().waitFor();
        await says(page.locator(".editor .key-rest-line"), 1);
        await page.locator(".editor .key-rest-line").evaluate((e) => e.scrollIntoView({ block: "center" }));
        await shot("key");
        await page.locator(".editor .key-unrest").click();
        await page.waitForFunction(() => !document.querySelector(".editor .key-rest-line"));
        assert.deepEqual(lifted[1], { key: "xai#bbbbbbbbbb" });
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
