// Run with Node's test runner and Playwright on the module path; see README.md.
// Every agent on the Agents page — installed (connected, unconnected, native-only,
// import-link, CLI-missing, or plugin-provided) and uninstalled (installable CLI
// or catalog desktop/IDE app) — has a Details disclosure showing its localized
// introduction and official website link with magpie's referral query parameters.
// Clicking the link opens the referral URL via /api/open (or window.open in web
// mode) without scrolling or closing Details. All 6 languages, wide and narrow
// windows, Chromium and WebKit. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];
const UTM = "utm_source=magpie&utm_medium=app&utm_campaign=agents";

const opts = [
  { value: "magpie/relay/m1", label: "Model One", ref: "relay/m1", note: "Relay · via magpie" },
];
const models = { shown: 1, listed: 1, by: [{ name: "Relay", icon: "generic", n: 1 }], names: ["Model One"] };

const AGENTS = [
  {
    id: "codex",
    name: "Codex",
    icon: "codex-color",
    path: "~/.codex/config.toml",
    wired: true,
    models,
    website: "https://openai.com/codex?" + UTM,
    description: "OpenAI's coding agent for the terminal, desktop app, and editor.",
    fields: [{ key: "model", label: "model", value: "magpie/relay/m1", options: opts }],
  },
  {
    id: "gemini",
    name: "Gemini CLI",
    icon: "gemini",
    path: "~/.gemini/settings.json",
    wired: false,
    website: "https://geminicli.com/?" + UTM,
    description: "Google's open-source terminal coding agent powered by Gemini.",
    fields: [{ key: "model", label: "model", value: "", options: opts }],
  },
  {
    id: "cursor",
    name: "Cursor CLI",
    icon: "cursor",
    path: "~/.cursor/cli-config.json",
    website: "https://cursor.com/?" + UTM,
    description: "Cursor's command-line AI coding agent.",
    fields: [{ key: "model", label: "model", value: "auto", options: [{ value: "auto" }] }],
  },
  {
    id: "cindy",
    name: "Cindy",
    icon: "cindy",
    path: "~/Library/Application Support/Cindy",
    import: "cindy://provider/import?v=1&data=test",
    website: "https://cindy.app/?" + UTM,
    description: "Open-source desktop AI agent app that runs Claude Code, Codex, and Pi.",
    fields: [],
  },
  {
    id: "hermes",
    name: "Hermes Agent",
    icon: "hermes",
    path: "~/.hermes/config.yaml",
    cliMissing: true,
    wired: true,
    website: "https://github.com/NousResearch/hermes-agent?" + UTM,
    description: "Nous Research's self-improving AI agent with persistent memory and skills.",
    fields: [{ key: "model", label: "model", value: "magpie/relay/m1", options: opts }],
  },
  {
    id: "demo-plugin",
    name: "Demo Plugin Agent",
    icon: "generic",
    path: "~/.demo/config.json",
    wired: false,
    website: "https://demo.example/agent?" + UTM,
    description: "Demo plugin agent in English.",
    descriptions: {
      zh: "演示插件 Agent 中文简介。",
      "zh-TW": "示範外掛 Agent 繁中簡介。",
      ja: "デモプラグインエージェントの日本語紹介。",
      de: "Demo-Plugin-Agent auf Deutsch.",
      ko: "데모 플러그인 에이전트 한국어 소개.",
    },
    fields: [{ key: "model", label: "model", value: "", options: opts }],
  },
  {
    id: "unsafe-only",
    name: "Unsafe Only",
    icon: "generic",
    path: "~/.unsafe/config.json",
    wired: false,
    website: "javascript:alert(1)",
    fields: [{ key: "model", label: "model", value: "", options: opts }],
  },
];

const INSTALLS = {
  packageManager: "npm",
  agents: [
    {
      id: "claude",
      name: "Claude Code",
      icon: "claudecode-color",
      website: "https://code.claude.com/?" + UTM,
      description: "Anthropic's agentic coding CLI that reads your codebase, edits files, and runs commands in the terminal.",
      commands: [
        { via: "script", command: "curl -fsSL https://claude.ai/install.sh | bash" },
      ],
    },
    {
      id: "kimi",
      name: "Kimi Code",
      icon: "kimi",
      website: "https://www.kimi.com/code?aff=magpie&" + UTM,
      description: "Moonshot AI's coding agent CLI for terminal software development.",
      commands: [
        { via: "npm", command: "npm install -g @moonshot-ai/kimi-cli" },
      ],
    },
  ],
  catalog: [
    {
      id: "zed",
      name: "Zed",
      icon: "zed",
      website: "https://zed.dev/?" + UTM,
      description: "High-performance, multiplayer code editor with a built-in AI agent.",
    },
    {
      id: "alma",
      name: "Alma",
      icon: "alma",
      website: "https://alma.now/?" + UTM,
      description: "Cross-platform desktop AI agent harness and herdr GUI client.",
    },
  ],
};

function server(lang, { web = false, opened = [], copied = [] } = {}) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") {
      return route.fulfill({
        contentType: "text/javascript",
        body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${web}};`,
      });
    }
    if (url.pathname === "/wails/runtime.js") {
      return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    }
    if (url.pathname === "/api/state") return json({ agents: AGENTS, profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/settings") {
      return json({ lang, theme: "light", tray: "panel", visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [], titleModels: [], redactWords: [] });
    }
    if (url.pathname === "/api/agents/install") return json(INSTALLS);
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/plugins/agents") return json([]);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [{ id: "relay", name: "Relay", models: ["m1"] }], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/copy") {
      copied.push(req.postDataJSON().text);
      return json({});
    }
    if (url.pathname === "/api/open") {
      opened.push(req.postDataJSON().url);
      return route.fulfill({ status: 204, body: "" });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const said = (page, lang, key, vars = {}) => page.evaluate(([lang, key, vars]) => {
  const s = lang === "en" ? key : I18N[lang]?.[key];
  if (!s) return null;
  return s.replace(/\{(\w+)\}/g, (_, k) => vars[k]);
}, [lang, key, vars]);

const noSideScroll = (page) => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth + 1);
const row = (id) => `.row.agent[data-id="${id}"]`;
async function clickSite(page, loc, opened) {
  const done = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/open");
  await loc.click();
  await done;
  return opened.at(-1);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: installed and uninstalled agent details show introduction and referral website in all 6 languages`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });

    for (const lang of LANGS) {
      for (const width of [1100, 480]) {
        await t.test(`${lang} ${width}px`, async () => {
          const opened = [], copied = [];
          const context = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" });
          const page = await context.newPage();
          page.setDefaultTimeout(6000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, { opened, copied }));
          await page.goto("http://magpie.test/?view=agents");
          await page.locator(`${row("codex")} .ag-link`).waitFor();
          await page.locator("#agentsInstall .ag-install-head").waitFor();
          await page.locator("#agentsCatalog .ag-catalog-head").waitFor();

          const wantAbout = await said(page, lang, "About");
          const wantSite = await said(page, lang, "Website");
          assert(wantAbout && wantSite, `missing About/Website i18n for ${lang}`);

          // 1. Connected installed agent: Details shows About + Website (with UTM) + existing sections
          await page.locator(`${row("codex")} > .ag-link`).click();
          const codexExp = page.locator(`${row("codex")} > .ag-exp`);
          await codexExp.waitFor();
          const codexDesc = await said(page, lang, AGENTS[0].description);
          assert.equal((await codexExp.locator(".ag-about-desc").textContent()).trim(), codexDesc);
          const codexLink = codexExp.locator("a.ag-site");
          assert.equal(await codexLink.getAttribute("href"), AGENTS[0].website);
          assert.equal((await codexLink.textContent()).trim(), "openai.com/codex ↗");
          assert.ok((await codexExp.locator(".ag-k").allTextContents()).includes(wantAbout));
          assert.ok((await codexExp.locator(".ag-k").allTextContents()).includes(wantSite));
          assert.equal(await clickSite(page, codexLink, opened), AGENTS[0].website);
          assert.equal(await codexExp.count(), 1, "clicking website must keep Details open");

          // 2. Unconnected installed agents (unplugged, native-only, import-link, CLI-missing, plugin)
          // Unfold "Show N more" first and wait for the fold transition to finish
          const moreBtn = page.locator("#agents .agent-more");
          if (await moreBtn.count()) {
            await moreBtn.click();
            await page.locator("#agents .agent-fold.open:not(.moving)").waitFor();
          }

          for (const [id, wantURL, wantText, wantDesc] of [
            ["gemini", AGENTS[1].website, "geminicli.com ↗", await said(page, lang, AGENTS[1].description)],
            ["cursor", AGENTS[2].website, "cursor.com ↗", await said(page, lang, AGENTS[2].description)],
            ["cindy", AGENTS[3].website, "cindy.app ↗", await said(page, lang, AGENTS[3].description)],
            ["hermes", AGENTS[4].website, "github.com/NousResearch/hermes-agent ↗", await said(page, lang, AGENTS[4].description)],
            ["demo-plugin", AGENTS[5].website, "demo.example/agent ↗", lang === "en" ? AGENTS[5].description : AGENTS[5].descriptions[lang]],
          ]) {
            const btn = page.locator(`${row(id)} > .ag-link`);
            await btn.click();
            const exp = page.locator(`${row(id)} > .ag-exp.ag-exp-about`);
            await exp.waitFor();
            assert.equal((await exp.locator(".ag-about-desc").textContent()).trim(), wantDesc, `${id} desc`);
            const a = exp.locator("a.ag-site");
            assert.equal(await a.getAttribute("href"), wantURL, `${id} href`);
            assert.equal((await a.textContent()).trim(), wantText, `${id} label`);
            assert.equal(await clickSite(page, a, opened), wantURL, `${id} /api/open`);
            assert.equal(await noSideScroll(page), true, `${id} horizontal overflow`);
            await btn.click();
            await exp.waitFor({ state: "detached" });
          }

          // Unsafe website with no description has no Details button
          assert.equal(await page.locator(`${row("unsafe-only")} > .ag-link`).count(), 0);

          // 3. Uninstalled CLI agents in #agentsInstall
          await page.locator("#agentsInstall .ag-install-head").click();
          const claudeRow = page.locator('#agentsInstall .ag-install-row[data-id="claude"]');
          await claudeRow.waitFor();
          // Commands and copy buttons stay within the card at wide and narrow widths
          const instFit = await claudeRow.evaluate((r) => {
            const rb = r.getBoundingClientRect();
            const copy = r.querySelector("button.copy").getBoundingClientRect();
            const link = r.querySelector(":scope > .ag-link").getBoundingClientRect();
            return { copyIn: copy.right <= rb.right + 1, linkIn: link.right <= rb.right + 1 };
          });
          assert.deepEqual(instFit, { copyIn: true, linkIn: true }, `install row overflow at ${lang} ${width}px`);
          // Copy button copies install command without opening Details
          const copyDone = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/copy");
          await claudeRow.locator("button.copy").click();
          await copyDone;
          assert.deepEqual(copied, ["curl -fsSL https://claude.ai/install.sh | bash"]);
          assert.equal(await claudeRow.locator("> .ag-exp").count(), 0);
          // Details shows About + referral Website
          await claudeRow.locator("> .ag-link").click();
          const claudeExp = claudeRow.locator("> .ag-exp.ag-exp-about");
          await claudeExp.waitFor();
          assert.equal((await claudeExp.locator(".ag-about-desc").textContent()).trim(), await said(page, lang, INSTALLS.agents[0].description));
          assert.equal(await claudeExp.locator("a.ag-site").getAttribute("href"), INSTALLS.agents[0].website);
          assert.equal(await clickSite(page, claudeExp.locator("a.ag-site"), opened), INSTALLS.agents[0].website);

          // Kimi preserves aff=magpie alongside utm params
          const kimiRow = page.locator('#agentsInstall .ag-install-row[data-id="kimi"]');
          await kimiRow.locator("> .ag-link").click();
          const kimiExp = kimiRow.locator("> .ag-exp.ag-exp-about");
          await kimiExp.waitFor();
          assert.equal(await kimiExp.locator("a.ag-site").getAttribute("href"), INSTALLS.agents[1].website);
          assert.equal(await clickSite(page, kimiExp.locator("a.ag-site"), opened), INSTALLS.agents[1].website);

          // 4. Uninstalled non-CLI catalog agents in #agentsCatalog
          const catHead = page.locator("#agentsCatalog .ag-catalog-head");
          assert.equal((await catHead.textContent()).trim(), await said(page, lang, "More supported agents ({n})", { n: 2 }));
          await catHead.click();
          const filter = page.locator("#agentsCatalog .ag-catalog-filter");
          await filter.waitFor();
          assert.equal(await filter.getAttribute("placeholder"), await said(page, lang, "Filter agents…"));
          assert.equal(await page.locator("#agentsCatalog .ag-cat-row").count(), 2);

          // Filtering narrows catalog list cleanly
          await filter.fill("zed");
          assert.equal(await page.locator("#agentsCatalog .ag-cat-row").count(), 1);
          const zedRow = page.locator('#agentsCatalog .ag-cat-row[data-id="zed"]');
          // Details button stays on the same horizontal band as the name/description
          const catFit = await zedRow.evaluate((r) => {
            const rb = r.getBoundingClientRect();
            const who = r.querySelector(":scope > .who").getBoundingClientRect();
            const link = r.querySelector(":scope > .ag-link").getBoundingClientRect();
            return { linkIn: link.right <= rb.right + 1, sameLine: link.top < who.bottom && link.bottom > who.top };
          });
          assert.deepEqual(catFit, { linkIn: true, sameLine: true }, `catalog row layout at ${lang} ${width}px`);
          await zedRow.locator("> .ag-link").click();
          const zedExp = zedRow.locator("> .ag-exp.ag-exp-about");
          await zedExp.waitFor();
          assert.equal((await zedExp.locator(".ag-about-desc").textContent()).trim(), await said(page, lang, INSTALLS.catalog[0].description));
          assert.equal(await zedExp.locator("a.ag-site").getAttribute("href"), INSTALLS.catalog[0].website);
          assert.equal(await clickSite(page, zedExp.locator("a.ag-site"), opened), INSTALLS.catalog[0].website);

          // No matches state works
          await filter.fill("zzzz-no-such-agent");
          assert.equal(await page.locator("#agentsCatalog .ag-cat-row").count(), 0);
          assert.equal((await page.locator("#agentsCatalog .ag-catalog-empty").textContent()).trim(), await said(page, lang, "No matches."));

          assert.equal(await noSideScroll(page), true, `horizontal overflow at ${lang} ${width}px`);
          assert.deepEqual(errors, []);
          await context.close();
        });
      }
    }

    // 5. Web mode opens the referral link in a new browser tab via window.open
    await t.test("web mode opens referral website via window.open", async () => {
      const context = await browser.newContext({ viewport: { width: 1100, height: 820 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.addInitScript(() => {
        window.__opened = [];
        window.open = (u, target, features) => { window.__opened.push([u, target, features]); return null; };
      });
      await page.route("**/*", server("en", { web: true }));
      await page.goto("http://magpie.test/?view=agents");
      await page.locator(`${row("codex")} > .ag-link`).click();
      await page.locator(`${row("codex")} > .ag-exp a.ag-site`).click();
      assert.deepEqual(await page.evaluate(() => window.__opened), [[AGENTS[0].website, "_blank", "noopener"]]);
      assert.deepEqual(errors, []);
      await context.close();
    });
  });
}
