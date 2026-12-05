// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's usage read whose connection was reset says whose connection
// it was, in the reader's language, beside the last reading kept ("As of
// … — couldn't be read just now") and on a card with none: ljq906416 on X
// saw only Bun's "ECONNRESET: The socket connection was closed
// unexpectedly. For more information, pass `verbose: true` …" on a
// WorkBuddy card and asked if the account was banned. The plugin host
// writes the host into the hint after " — " (host.js closedSaid,
// bodySaid); tHint says it in each language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const bun = "ECONNRESET: The socket connection was closed unexpectedly";
const hints = {
  before: {
    en: "www.workbuddy.ai or something on the way there (a proxy, VPN or firewall) closed the connection before it answered",
    zh: "www.workbuddy.ai 或途中的代理、VPN、防火墙在它回复前断开了连接",
    "zh-TW": "www.workbuddy.ai 或途中的代理、VPN、防火牆在它回覆前中斷了連線",
    ja: "www.workbuddy.ai または途中のプロキシ・VPN・ファイアウォールが、応答の前に接続を切りました",
    de: "www.workbuddy.ai oder etwas auf dem Weg dorthin (ein Proxy, VPN oder eine Firewall) hat die Verbindung vor der Antwort getrennt",
  },
  partway: {
    en: "www.workbuddy.ai or something on the way there (a proxy, VPN or firewall) closed the connection partway through its reply",
    zh: "www.workbuddy.ai 或途中的代理、VPN、防火墙在它回复到一半时断开了连接",
    "zh-TW": "www.workbuddy.ai 或途中的代理、VPN、防火牆在它回覆到一半時中斷了連線",
    ja: "www.workbuddy.ai または途中のプロキシ・VPN・ファイアウォールが、応答の途中で接続を切りました",
    de: "www.workbuddy.ai oder etwas auf dem Weg dorthin (ein Proxy, VPN oder eine Firewall) hat die Verbindung mitten in der Antwort getrennt",
  },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a usage read's reset connection says whose, in the reader's language`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 440, height: 760 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang));
      await page.goto("http://magpie.test/?view=providers");
      await page.waitForFunction(() => typeof quotaError === "function");
      for (const [when, hint] of Object.entries(hints)) {
        const err = `${bun} — ${hint.en}`;
        const want = `${bun} — ${hint[lang]}`;
        // the last reading kept, as of when it was read, with why beside it
        const kept = { provider: "plugin-workbuddy", name: "WorkBuddy", user: "a@qq.com", asOf: new Date(Date.now() - 3600e3).toISOString(), readError: err,
          windows: [{ name: "Credits", used: 40, resetsAt: new Date(Date.now() + 72 * 3600e3).toISOString() }] };
        const asOf = await page.evaluate((q) => ({
          text: asOfText(q),
          row: accountQuota({ [q.user]: q }, q.user).querySelector(".aq-asof").textContent,
          card: readWhen(q).textContent,
          lead: t("As of {when} — couldn't be read just now", { when: new Date(q.asOf).toLocaleString(intlLang()) }),
        }), kept);
        for (const where of ["text", "row", "card"]) {
          assert.equal(asOf[where], asOf.lead + " · " + want, `${when}, ${where}`);
        }
        // nothing read yet: the row, the Usage page's card and the tray's
        // card say it, the hint whole however long the line
        const q = { provider: "plugin-workbuddy", name: "WorkBuddy", user: "a@qq.com", windows: [], error: err, pluginError: true };
        const lead = await page.evaluate(() => t("Allowance unavailable: {why}", { why: "" }));
        const none = await page.evaluate((q) => ({
          row: accountQuota({ [q.user]: q }, q.user).textContent,
          usage: quotaWindows(q).textContent,
          panel: panelQuotaCard(q).querySelector(".pq-sub.err").textContent,
        }), q);
        for (const [where, text] of Object.entries(none)) {
          assert.ok(text.includes(lead + want), `${when}, ${where}: ${text}`);
        }
        if (lang !== "en") {
          for (const text of [...Object.values(asOf), ...Object.values(none)]) assert.ok(!text.includes("closed the connection"), `left in English: ${text}`);
        }
      }
      // a usage error with no hint stays as it was
      const other = await page.evaluate(() => asOfText({ asOf: new Date().toISOString(), readError: "usage is down" }));
      assert.ok(other.endsWith(" · usage is down"), other);
      assert.deepEqual(errors, []);
    });
  }
}
