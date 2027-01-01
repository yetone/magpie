// Run with Node's test runner and Playwright on the module path; see README.md.
// #7819 (zwenooo): a plugin provider whose saved accounts are all API keys
// names them Keys, with Add another key; OAuth, mixed, unknown and empty
// accounts keep Accounts. The note says the gateway tries the ticked accounts
// that list the model first. Switch-only, single and Routing notes keep their
// own words. Chromium and WebKit, every language, a wide and a narrow window;
// no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const W = {
  en: { keys: "Keys", accounts: "Accounts", addKey: "Add another key", addAccount: "Add another Fixture account", note: "The gateway tries the ticked accounts that list the model first, in order, and moves on to the next when one is out of quota or fails.", many: "Requests go to the accounts you tick; one that is out of quota or fails is passed over until it recovers. They are shared out by “Quota first” now; to change that, open Advanced › Routing. Accounts that list the model go first." },
  zh: { keys: "密钥", accounts: "账号", addKey: "添加另一个密钥", addAccount: "添加另一个 Fixture 账号", note: "网关先按顺序使用已勾选且列出该模型的账号，额度用完或出错时换下一个。", many: "请求会发给勾选的账号；额度用完或出错的先跳过，恢复后再用。 现在按「额度优先」分配，可以在「高级」›「路由」里改。 列出该模型的账号优先。" },
  "zh-TW": { keys: "金鑰", accounts: "帳號", addKey: "新增另一個金鑰", addAccount: "新增另一個 Fixture 帳號", note: "閘道先按順序使用已勾選且列出該模型的帳號，額度用完或出錯時換下一個。", many: "請求會發給勾選的帳號；額度用完或出錯的先跳過，恢復後再用。 現在按「額度優先」分配，可以在「進階」›「路由」裡改。 列出該模型的帳號優先。" },
  ja: { keys: "キー", accounts: "アカウント", addKey: "別のキーを追加", addAccount: "別の Fixture アカウントを追加", note: "ゲートウェイは、選択したアカウントのうちそのモデルを載せているものから順に使い、クォータ切れや失敗のときは次に移ります。", many: "リクエストはチェックを入れたアカウントに送られます。クォータを使い切ったものや失敗したものは、回復するまで飛ばします。 現在の振り分け方は「枠優先」です。「詳細設定」›「ルーティング」で変えられます。 そのモデルを載せているアカウントが優先されます。" },
  de: { keys: "Schlüssel", accounts: "Konten", addKey: "Weiteren Schlüssel hinzufügen", addAccount: "Weiteres Fixture-Konto hinzufügen", note: "Das Gateway nimmt zuerst die ausgewählten Konten, die das Modell führen, der Reihe nach, und wechselt zum nächsten, wenn eines kein Kontingent mehr hat oder fehlschlägt.", many: "Anfragen gehen an die angehakten Konten; eines ohne Kontingent oder mit Fehlern wird übersprungen, bis es wieder geht. Verteilt wird derzeit nach „Kontingent zuerst“; ändern lässt sich das unter „Erweitert“ › „Weiterleitung“. Konten, die das Modell führen, kommen zuerst." },
};
function serve(lang) {
  const base = { name: "Fixture", icon: "generic", chat: "plugin://fixture/v1", responses: "", anthropic: "", catalog: "", models: [{ id: "gpt", name: "GPT", on: true }, { id: "claude", name: "Claude", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {}, proxy: "", maxConcurrency: null };
  const kinds = ["keys", "oauth", "mixed", "unknown", "empty", "switch", "single", "routing"];
  const providers = kinds.map((kind) => ({ ...base, id: `fixture-${kind}`, switchOnly: kind === "switch", routing: kind === "routing" ? "quota" : "", account: { agent: `fixture-${kind}`, agentName: "Fixture", agentIcon: "generic", user: "group-a", logins: kind === "empty" ? [] : [{ user: "group-a", active: true, on: true }, ...(kind === "single" ? [] : [{ user: "group-b", on: true }])] } }));
  const plugins = kinds.map((kind) => ({ id: `fixture-${kind}`, pid: `fixture-${kind}`, name: "Fixture", icon: "generic", spec: "account-words-fixture", signedIn: true, models: 2, keys: ["keys", "switch", "single", "routing"].includes(kind), single: kind === "single", methods: [{ type: "api", label: "API key" }] }));
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers, plugins, presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: plugin editor names keys and explains model-aware routing`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.GUI_LANG ? [process.env.GUI_LANG] : Object.keys(W))) for (const width of [1100, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        t.after(() => context.close());
        const page = await context.newPage();
        page.setDefaultTimeout(7000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.waitForFunction(() => providers?.providers?.length === 8);
        const w = W[lang];
        for (const kind of ["keys", "oauth", "mixed", "unknown", "empty", "switch", "single", "routing"]) {
          await page.locator(`.row.provider[data-id="fixture-${kind}"]`).click();
          const ed = page.locator("#modal .editor");
          const keys = ["keys", "switch", "single", "routing"].includes(kind);
          const label = ed.locator("label").filter({ hasText: new RegExp(`^${keys ? w.keys : w.accounts}$`) });
          assert.equal(await label.count(), 1, `${kind}: the field names the saved credential kind`);
          const field = label.locator("xpath=following-sibling::div[1]");
          if (kind !== "single") assert.equal(await field.locator(".accts .acc.add .n").last().innerText(), keys ? w.addKey : w.addAccount);
          const note = await field.locator(":scope > .hint.expl").textContent();
          if (["switch", "single", "routing"].includes(kind)) {
            assert.notEqual(note, w.note, `${kind}: keep its more specific routing explanation`);
            if (lang === "en") {
              const expected = { switch: "magpie only switches Fixture's own sign-in between these accounts; no requests go through magpie.", single: "Fixture keeps one account; the gateway runs it for every request. Signing in to another replaces it.", routing: "Requests go to the accounts you tick; one that is out of quota or fails is passed over until it recovers. They are shared out by “quota” now; to change that, open Advanced › Routing. Only requests through magpie use them; Fixture itself stays signed in as it is." };
              assert.equal(note, expected[kind]);
              if (kind === "single") assert.equal(await field.locator(".accts .acc.add .n").last().innerText(), "Sign in again");
            }
          } else assert.equal(note, kind === "empty" ? w.note : w.many); // with two ticked, how they are shared out (#12180)
          if (process.env.SHOTS && kind === "keys") {
            await fs.mkdir(process.env.SHOTS, { recursive: true });
            await page.screenshot({ path: path.join(process.env.SHOTS, `plugin-accounts-${engine}-${lang}-${width}.png`) });
          }
          await ed.locator(":scope > .bar .ed-cancel").click();
          await ed.waitFor({ state: "hidden" });
        }
        assert.deepEqual(errors, []);
        await context.close();
      });
    }
  });
}
