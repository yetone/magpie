// Run with Node's test runner and Playwright on the module path; see README.md.
// WaiooT on X: magpie web on a cloud server, opened through a tunnel at
// localhost, had no Agents page: with no agent found there magpie web is in
// gateway mode by itself, which took Agents out of the sidebar and sent
// ?view=agents to Providers, so there was no page to take the server's
// agents over from, nor to find how to install one. Gateway mode for no
// agents here keeps the Agents tab now: the page opens on Providers as
// before, Agents says none is found and lists the install commands
// (/api/agents/install, open with no agents), and ?view=agents opens it.
// Settings' line no longer says there is no Agents page. Started with
// --gateway, or in a container, it is a gateway alone and Agents stays out.
// Every language, at 1100px and 420px, Chromium and WebKit; no backend, the
// API is faked here. MAGPIE_ASSETS selects older assets to see it fail;
// BROWSER and LANGS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function settingsPayload(over) {
  return {
    theme: "light", lang: "en", tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "/home/u/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...over,
  };
}

const INSTALLS = {
  packageManager: "npm",
  agents: [
    { id: "codex", name: "Codex", icon: "codex", commands: [{ via: "npm", command: "npm install -g @openai/codex" }] },
    { id: "claude", name: "Claude Code", icon: "claude", commands: [{ via: "script", command: "curl -fsSL https://claude.ai/install.sh | bash" }] },
  ],
};

// why: what boot.js, the state and Settings say gateway mode is on for
function server(lang, why) {
  const cur = settingsPayload({ lang, web: true, gatewayMode: "", gatewayOn: true, gatewayWhy: why });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,gateway:true,gatewayWhy:"${why}"};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") {
      if (req.url().includes("last=1")) return json(null);
      return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: cur.fx, gatewayMode: true, gatewayWhy: why });
    }
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/agents/install") return json(INSTALLS);
    if (url.pathname === "/api/plugins/agents") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: { none: "No agents found", install: "Install another agent (2)", what: "Only what a gateway for other computers needs: not this computer's agents' settings or sessions", now: "Now on: no agents on this computer", noPage: "no Agents page" },
  zh: { none: "没有找到 Agent", install: "安装其他 Agent（2）", what: "只显示给其他电脑当网关所需的内容：不显示本机 Agent 的设置和会话", now: "当前开启：本机没有 Agent", noPage: "不显示 Agent 页面" },
  "zh-TW": { none: "沒有找到 Agent", install: "安裝其他 Agent（2）", what: "只顯示給其他電腦當閘道所需的內容：不顯示本機 Agent 的設定和會話", now: "目前開啟：本機沒有 Agent", noPage: "不顯示 Agent 頁面" },
  ja: { none: "エージェントが見つかりません", install: "他のエージェントをインストール（2）", what: "他のコンピューターのゲートウェイに必要なものだけ：このコンピューターのエージェントの設定とセッションは表示しません", now: "現在オン：このコンピューターにエージェントがありません", noPage: "エージェントのページ" },
  de: { none: "Keine Agenten gefunden", install: "Weiteren Agenten installieren (2)", what: "Nur, was ein Gateway für andere Computer braucht: keine Einstellungen oder Sitzungen der Agenten auf diesem Computer", now: "Jetzt an: keine Agenten auf diesem Computer", noPage: "keine Agenten-Seite" },
};
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(L);

const agentsTab = (page) => page.evaluate(() => !document.querySelector('#nav button[data-view="agents"]').hidden);
const viewShown = (page) => page.evaluate(() => [...document.querySelectorAll("main.view")].filter((v) => !v.hidden).map((v) => v.id));
const sideways = (page) => page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);

async function open(browser, lang, why, width, url) {
  const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, why));
  await page.goto(url);
  await page.waitForSelector("#nav button.on");
  return { context, page, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: no agents here, Agents says how to install one`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of [1100, 420]) {
      const where = `${engine} ${lang} ${width}px`;
      const s = L[lang];
      let { context, page, errors } = await open(browser, lang, "no-agents", width, "http://magpie.test/");
      assert.equal(await page.evaluate(() => document.body.classList.contains("gateway-mode")), true, `${where}: gateway mode`);
      assert.equal(await agentsTab(page), true, `${where}: the Agents tab`);
      assert.deepEqual(await viewShown(page), ["view-providers"], `${where}: opens on Providers`);

      // the tab opens Agents (in the sidebar at 1100px; ?view= at 420px,
      // where it may sit under More)
      if (width === 1100) await page.locator('#nav button[data-view="agents"]').click();
      else await page.goto("http://magpie.test/?view=agents");
      await page.locator("#agents .empty-state").waitFor();
      assert.deepEqual(await viewShown(page), ["view-agents"], `${where}: Agents opens`);
      assert.equal((await page.locator("#agents .empty-state b").textContent()).trim(), s.none, where);
      const head = page.locator("#agentsInstall .ag-install-head");
      await head.waitFor();
      assert.equal((await head.textContent()).trim(), s.install, `${where}: the install list`);
      assert.equal(await head.getAttribute("aria-expanded"), "true", `${where}: open with no agents`);
      assert.deepEqual(await page.locator("#agentsInstall .ag-install-row code").allTextContents(), INSTALLS.agents.map((a) => a.commands[0].command), `${where}: the commands`);
      assert.equal(await sideways(page), false, `${where}: the page scrolls sideways`);
      assert.deepEqual(errors, [], where);
      await context.close();

      // an address for Agents opens it, and Settings no longer says it isn't there
      ({ context, page, errors } = await open(browser, lang, "no-agents", width, "http://magpie.test/?view=agents"));
      assert.deepEqual(await viewShown(page), ["view-agents"], `${where}: ?view=agents`);
      await page.locator("#prefs").click();
      await page.waitForSelector("#gatewayModeSegs .opt");
      const sub = await page.locator("#gatewayModeSub").textContent();
      assert.ok(sub.includes(s.what) && sub.includes(s.now), `${where}: Settings says: ${sub}`);
      assert.ok(!sub.includes(s.noPage), `${where}: Settings says there is no Agents page: ${sub}`);
      assert.equal(await sideways(page), false, `${where}: Settings scrolls sideways`);
      assert.deepEqual(errors, [], where);
      await context.close();
    }
  });

  // --gateway, a container, On: a gateway alone, the Agents tab out and an
  // address for it opening Providers
  test(`${engine}: a gateway alone keeps Agents out`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const why of ["flag", "container", "on"]) for (const lang of ["en", "zh"]) {
      const where = `${engine} ${why} ${lang}`;
      const { context, page, errors } = await open(browser, lang, why, 1100, "http://magpie.test/?view=agents");
      assert.equal(await agentsTab(page), false, `${where}: the Agents tab`);
      assert.deepEqual(await viewShown(page), ["view-providers"], `${where}: ?view=agents`);
      assert.deepEqual(errors, [], where);
      await context.close();
    }
  });
}
