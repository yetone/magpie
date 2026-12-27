// Run with Node's test runner and Playwright on the module path; see README.md.
// ZCode warns of a ban where WorkBuddy does (cxzlw on Discord, 12-19: a
// ZCode Start Plan used through magpie was suspended with Zhipu's own 405,
// code 3012, 「你的 start plan 因违规使用（例如将其代理到非zcode客户端）」).
// Its Add sheet tile and its Providers row carry "Ban risk", whose popover
// says Zhipu's warning; its first sign-in stops at the risk step before the
// plugin is asked anything, and "Sign in anyway" goes on to its site step.
// ZCode is moved onto its plugin (@magpie-community/opencode-zcode-auth),
// which is how every user has it. The window's words are the CLI's
// (provider.ZCodeRisk). Every language, both engines; the API is faked
// here. MAGPIE_ASSETS points at older assets to see it red.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const plugins = [{ id: "zcode", pid: "zcode", name: "ZCode", icon: "generic", spec: "@magpie-community/opencode-zcode-auth", signedIn: false, models: 3,
  methods: [{ type: "oauth", label: "ZCode: Z.ai GLM Coding Plan" }, { type: "oauth", label: "ZCode: Z.ai China (国内) GLM Coding Plan" }, { type: "oauth", label: "ZCode: BigModel (智谱) GLM Coding Plan" }, { type: "oauth", label: "ZCode app's sign-in" }, { type: "api", label: "GLM Coding Plan API key" }] }];
const openai = { id: "openai", name: "OpenAI", icon: "openai", preset: "openai", models: [], agents: [], key: { set: true, masked: "sk-…ab12" } };
const zcodeRow = { id: "zcode", name: "ZCode", icon: "zcode", chat: "plugin://zcode/v1", models: [{ id: "glm-5", name: "GLM-5", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {},
  account: { agent: "zcode", agentName: "ZCode", user: "ada@example.com", plan: "Start Plan", logins: [{ user: "ada@example.com", plan: "Start Plan", active: true, on: true }] } };

function server(lang, asked, signedIn) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: signedIn ? [openai, zcodeRow] : [openai], presets: [], excluded: [], gateway: { running: true, window: true },
      plugins, onPlugins: ["zcode"] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/signin" || url.pathname === "/api/plugin-signin" || url.pathname === "/api/plugin-signin/prompt") {
      asked.push([url.pathname, route.request().postDataJSON()]);
      if (url.pathname === "/api/plugin-signin/prompt") return json({ prompt: null, inputs: {} });
      return json({ id: "s1", agent: "zcode", state: "waiting", url: "https://chat.z.ai/login" });
    }
    if (url.pathname.startsWith("/api/signin/") || url.pathname.startsWith("/api/plugin-signin/")) return json({ id: "s1", agent: "zcode", state: "waiting" });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: { mark: "Ban risk", name: "ZCode (GLM Coding Plan)", title: (n) => n + " accounts can be suspended", anyway: "Sign in anyway", cancel: "Cancel",
    note: /^Zhipu may suspend a ZCode Start Plan it sees used outside the ZCode app: accounts have been suspended \(405, code 3012\) after use through magpie\. Use an account you can afford to lose\.$/ },
  zh: { mark: "有封号风险", title: (n) => n + " 账号可能被封禁", anyway: "仍然登录", cancel: "取消",
    note: /^智谱可能封禁在 ZCode 应用之外使用的 ZCode Start Plan：已有账号在经 magpie 使用后被封（405，错误码 3012）。请勿使用重要账号。$/ },
  "zh-TW": { mark: "有封號風險", note: /^智譜可能封禁在 ZCode 應用之外使用的 ZCode Start Plan.*3012/ },
  ja: { mark: "停止の恐れ", note: /^Zhipu は、ZCode アプリ以外で使われている ZCode Start Plan を停止することがあります。.*3012/ },
  de: { mark: "Sperre möglich", note: /^Zhipu kann einen ZCode Start Plan sperren, .*3012/ },
  ko: { mark: "차단 위험", note: /^Zhipu는 ZCode 앱 밖에서 쓰인 ZCode Start Plan을 정지할 수 있어요\..*3012/ },
};

// the mark's popover: what it says, then Escape closes it
async function note(page, mark) {
  await page.waitForFunction(() => !document.getAnimations().some((x) => x.playState === "running" && isFinite(x.effect?.getComputedTiming().endTime)));
  await mark.evaluate((e) => e.scrollIntoView({ block: "center", behavior: "instant" }));
  await mark.click({ position: { x: 6, y: 6 } });
  const pop = page.locator(".pop.risk-note");
  await pop.waitFor();
  const lead = await pop.locator("strong.risk-lead").textContent();
  assert.ok(lead && lead.length > 0, "risk-note carries Reminder lead");
  const text = (await pop.textContent()).trim().slice(lead.length).trim();
  await page.keyboard.press("Escape");
  await pop.waitFor({ state: "detached" });
  return text;
}

test("the window says what the CLI says", async () => {
  const notes = await fs.readFile(path.join(assets, "riskmark.js"), "utf8");
  const go = await fs.readFile(path.resolve(__dirname, "../../provider/google.go"), "utf8");
  const js = notes.match(/const ZCODE_RISK = ("[^"]+");/)?.[1];
  const g = go.match(/const ZCodeRisk = ("[^"]+")/)?.[1];
  assert.ok(js && g, "both say it");
  assert.equal(JSON.parse(js), JSON.parse(g));
  assert.doesNotMatch(JSON.parse(js), /coding agent|safe/i);
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": ZCode warns of a ban where WorkBuddy does", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) {
      const w = L[lang];
      await t.test(lang + " first sign-in", async () => {
        const ctx = await browser.newContext({ viewport: { width: 900, height: 800 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], asked = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, asked, false));
        await page.goto("http://magpie.test/?view=providers");
        await openAdd(page);
        const sheet = page.locator("#addSheet");
        const tile = sheet.locator('.tile[data-pick="ZCode"]');
        await tile.waitFor();

        // the tile is marked, its note Zhipu's
        const mark = tile.locator(".badge.risk");
        assert.equal(await mark.textContent(), w.mark);
        assert.match(await note(page, mark), w.note);
        assert.equal(asked.length, 0, "the mark's click started a sign-in");

        // a first sign-in says it before anything is asked; Cancel asks nothing
        await tile.locator(".n").click();
        let box = sheet.locator(".signing");
        await box.waitFor();
        if (w.title) assert.equal(await box.locator(".n").textContent(), w.title(L.en.name));
        const said = await box.locator(".tt .s").allTextContents();
        assert.ok(said.some((s) => w.note.test(s)), "the risk step says " + JSON.stringify(said));
        assert.doesNotMatch(await box.textContent(), /Tencent|WorkBuddy|腾讯|Antigravity|Google/);
        // Cancel, then Sign in anyway, by their words where the test has them
        await (w.cancel ? box.locator("button", { hasText: w.cancel }) : box.locator(":scope > button.text:not(.primary)").first()).click();
        await box.waitFor({ state: "detached" });
        assert.equal(asked.length, 0);

        // Sign in anyway goes on to where the account is, then its way
        await tile.locator(".n").click();
        box = sheet.locator(".signing");
        await (w.anyway ? box.locator("button", { hasText: w.anyway }) : box.locator(":scope > button.text.primary")).click();
        await box.locator('button[data-site="bigmodel"]').click();
        for (let i = 0; i < 50 && !asked.some(([p]) => p === "/api/plugin-signin"); i++) await page.waitForTimeout(50);
        assert.deepEqual(asked.find(([p]) => p === "/api/plugin-signin")?.[1], { provider: "zcode", method: 2, inputs: {} });
        assert.deepEqual(errors, []);
        await ctx.close();
      });

      await t.test(lang + " signed in", async () => {
        const ctx = await browser.newContext({ viewport: { width: 900, height: 800 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], asked = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, asked, true));
        await page.goto("http://magpie.test/?view=providers");
        // the Providers row is marked, OpenAI's isn't
        const mark = page.locator('.row.provider[data-id="zcode"] .name .badge.risk');
        await mark.waitFor();
        assert.equal(await mark.textContent(), w.mark);
        assert.match(await note(page, mark), w.note);
        assert.equal(await page.locator('.row.provider[data-id="openai"] .badge.risk').count(), 0);
        assert.deepEqual(await page.evaluate(() => [editing, signing?.agent ?? null]), [null, null], "the mark's click opened its row");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
