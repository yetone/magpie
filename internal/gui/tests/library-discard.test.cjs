// Run with Node's test runner and Playwright on the module path
// #8567: replacing a Library dialog, changing a view and a refused sign-in
// leave no edit to discard, while actual edits still need confirmation
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const translate = (lang, key) => lang === "en" ? key : I18N[lang][key];
const refusal = "the server's sign-in doesn't let an app register itself";

function library(direct = false) {
  return {
    dir: "/fixture/library", backups: "/fixture/backups", home: "/fixture",
    mcpHub: true, hubPath: "/mcp/magpie/hub/",
    agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", mcp: "/fixture/.claude.json", hub: "on" }],
    instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
    servers: [{ name: "remote", transport: "http", url: "https://remote.test/mcp", headers: {}, agents: ["claude"], ...(direct ? { hub: "direct" } : {}) }],
  };
}

function server(lang, state) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.host !== "magpie.test") return route.abort();
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", gateway: "http://127.0.0.1:3425" } });
    if (url.pathname === "/api/library") {
      if (state.failed && state.hold) { state.refreshing(); await state.hold; }
      return json(library(state.failed));
    }
    if (url.pathname === "/api/library/mcp-signin") {
      state.failed = true;
      return route.fulfill({ status: 400, json: { error: refusal } });
    }
    if (url.pathname === "/api/library/mcp/check") return json({ servers: { remote: { state: "auth" } } });
    if (url.pathname === "/api/usage/mcp") return json({ period: url.searchParams.get("period") || "7d", starts: [], bucket: "day", calls: 0, failed: 0, p50: 0, p95: 0, series: [], failed_series: [], prev_calls: 0, prev_failed: 0, servers: [], agents: [], failures: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function leave(page, method) {
  if (method === "Escape") await page.keyboard.press("Escape");
  else if (method === "backdrop") await page.locator("#modal").click({ position: { x: 2, y: 2 } });
  else await page.locator('button[data-view="providers"]').click({ force: true });
  await page.waitForFunction(() => document.querySelector('[role="alertdialog"]') || document.querySelector("#modal").hidden);
  assert.equal(await page.getByRole("alertdialog").count(), 0, method + " asked to discard an untouched dialog");
  await page.locator("#modal").waitFor({ state: "hidden" });
}

async function pasteServers(page) {
  await page.locator("#view-library .lib-server").first().click();
  await page.locator("#modal .lib-serverhead").waitFor();
  await page.locator("#modal .lib-editor").evaluate((ed) => {
    const data = new DataTransfer();
    data.setData("text", JSON.stringify({ mcpServers: { alpha: { command: "alpha" }, beta: { command: "beta" } } }));
    ed.dispatchEvent(new ClipboardEvent("paste", { bubbles: true, cancelable: true, clipboardData: data }));
  });
  await page.locator("#modal .lib-picks").waitFor();
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Library only asks to discard edits", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const scenario of ["replacement", "period", "tab", "refusal", "edits during refusal"]) {
        await t.test(`${lang} ${scenario}`, async (t) => {
          const context = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
          t.after(() => context.close());
          await context.addInitScript(() => { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); });
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], state = { failed: false };
          page.on("pageerror", (error) => errors.push(error.message));
          page.on("dialog", (dialog) => { errors.push("native dialog"); dialog.dismiss(); });
          page.on("popup", (popup) => { errors.push("unexpected popup"); popup.close(); });
          await page.route("**/*", server(lang, state));
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          await page.locator("#view-library .lib-server").first().waitFor();
          if (scenario === "replacement") {
            for (const method of ["Escape", "backdrop", "page"]) {
              await pasteServers(page);
              await leave(page, method);
              if (method === "page") await page.locator('button[data-view="library"]').click();
            }
            await pasteServers(page);
            await page.locator("#modal .lib-pick input").first().uncheck();
            await page.keyboard.press("Escape");
            await page.getByRole("alertdialog").waitFor();
            await page.getByRole("alertdialog").getByRole("button", { name: translate(lang, "Cancel"), exact: true }).click();
            assert.equal(await page.locator("#modal .lib-pick input").first().isChecked(), false, "Cancel keeps the changed selection");
          } else if (scenario === "period" || scenario === "tab") {
            // the week's calls and Connect… are the router's: its part
            await page.locator('#view-library .lib-mcpparts .opt[data-seg="router"]').click();
            for (const method of ["Escape", "backdrop", "page"]) {
              const sheet = scenario === "period" ? ".lib-mcpcalls" : ".lib-hubsheet";
              await page.locator(scenario === "period" ? "#view-library .lib-mcpcallsrow" : "#view-library .lib-hubconnect").click();
              await page.locator("#modal " + sheet).waitFor();
              await page.locator("#modal .segs button[aria-pressed=false]").first().click();
              await leave(page, method);
              if (method === "page") await page.locator('button[data-view="library"]').click();
            }
          } else {
            await page.locator("#view-library .lib-server").first().click();
            await page.locator("#modal .lib-serverhead").waitFor();
            let release;
            const refreshing = new Promise((resolve) => { state.refreshing = resolve; });
            if (scenario === "edits during refusal") state.hold = new Promise((resolve) => { release = resolve; });
            await page.locator("#modal .lib-signin-line button").first().click();
            if (release) {
              await refreshing;
              await page.locator("#modal .lib-notein").fill("Keep my note");
              release();
            }
            await page.locator('#modal input[aria-label="' + translate(lang, "Client ID") + '"]').waitFor();
            if (release) {
              await page.keyboard.press("Escape");
              await page.getByRole("alertdialog").waitFor();
              await page.getByRole("alertdialog").getByRole("button", { name: translate(lang, "Cancel"), exact: true }).click();
              assert.equal(await page.locator("#modal .lib-notein").inputValue(), "Keep my note");
            } else await leave(page, "Escape");
          }
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
