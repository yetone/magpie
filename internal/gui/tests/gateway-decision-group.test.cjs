// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group of decision models is on the Gateway page's list (KaCli on
// Discord: searching "jev" found the group's Jev models, never group/jev). It
// is System One's, as a decision model is: a click on it puts it in System
// One's snippet, Connect's System One picker offers it, OpenAI's snippets
// never take it, and the head's "For agents" menu doesn't count its models
// as models a group stands in for. The fixture is the reporter's: a group id
// jev, "jev分类", of jev-preview and jev-latest, the third switched off.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const providers = {
  providers: [
    { id: "acme", name: "Acme", icon: "generic", agents: [], chat: "https://acme.test/v1", models: [
      { id: "gpt-5.5", name: "GPT-5.5", on: true, context: 400000 },
      { id: "glm-5", name: "GLM-5", on: true, context: 200000 },
    ] },
    { id: "jev", name: "Jev", icon: "generic", agents: [], decide: "https://api.typesafe.ai/v1", models: [
      { id: "jev-preview", name: "jev-preview", on: true },
      { id: "jev-latest", name: "jev-latest", on: true },
    ] },
    { id: "unisound-jev", name: "Unisound Jev", icon: "generic", agents: [], decide: "https://jev.unisound.test/v1", models: [
      { id: "u2-decision", name: "u2-decision", on: true },
    ] },
  ],
  deciders: [],
  gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", models: 6, calls: [],
    groups: [{ id: "group/mix", name: "Mix", icons: ["generic"], providers: ["Acme"], members: ["acme/gpt-5.5"] }],
    // what /api/providers says of the reporter's group: the member switched
    // off is no model a request to it is sent to
    decisionGroups: [{ id: "group/jev", name: "jev分类", icons: ["generic"], providers: ["Jev"], members: ["jev/jev-preview", "jev/jev-latest"] }] },
};

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/agents-off") return json({ off: [], keep: {} });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { group: "routing group · Jev", tip: "Decision group: System One and routing groups ask it, agents never see it", inGroups: "Turn off the 1 in routing groups" },
  zh: { group: "路由组 · Jev", tip: "决策组：System One 和路由组会问它，agent 看不到它", inGroups: "关闭路由组里的 1 个" },
};
const rowOf = (page, id) => page.locator("#gwModels .row.model").filter({ has: page.locator(".name", { hasText: new RegExp("^" + id.replace(/[./@]/g, "\\$&") + "$") }) });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [900, 420]) {
    for (const lang of ["en", "zh"]) {
      test(`${engine} ${width} ${lang}: a group of decision models is on the Gateway list, as System One's`, async (t) => {
        assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
        const w = words[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        await page.addInitScript(() => { try { localStorage.setItem("magpie.gwConnectFolded", "0"); localStorage.removeItem("magpie.flavor"); } catch {} });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-gateway-decision-group.png`), fullPage: true });
          }
          await browser.close();
        });

        await page.goto("http://magpie.test/?view=gateway&lang=curl");
        await page.locator("#gwModels .row.model").first().waitFor();
        const connect = page.locator("#connect");
        const modelCode = () => connect.locator(".val").nth(2).locator("code").textContent();
        // OpenAI's snippet takes the chat group, never the decision group
        assert.equal(await modelCode(), "group/mix");
        assert.equal(await page.locator("#modelsCount").textContent(), "7");

        // the reporter's search: the group with its models
        const find = page.locator("#findModel");
        await find.fill("jev");
        await rowOf(page, "group/jev").waitFor();
        const names = await page.locator("#gwModels .row.model .name").allTextContents();
        assert.deepEqual(names, ["group/jev", "jev/jev-preview", "jev/jev-latest", "unisound-jev/u2-decision"]);
        const row = rowOf(page, "group/jev");
        assert.equal(await row.locator(".sub").textContent(), `jev分类 · ${w.group}`);
        assert.equal(await row.locator(".gw-agents").count(), 0, "a group has no switch for agents");
        const tip = await row.locator(".minfo").getAttribute("title");
        assert(tip.split("\n").includes(w.tip), "the tooltip says it is System One's: " + tip);
        assert(tip.includes("jev/jev-preview, jev/jev-latest"), "and names its models: " + tip);

        // a click puts it in System One's snippet
        await reach(page, row);
        await row.click();
        assert.equal(await connect.locator(".segs").first().locator(".opt.on").textContent(), "System One");
        assert.equal(await modelCode(), "group/jev");
        assert.match(await connect.locator("pre.snip").textContent(), /"model": "group\/jev"/);

        // System One's picker offers it, before the decision models
        await connect.locator("#connectModel").click();
        const pop = page.locator("#pop.model-picker:not([hidden])");
        await pop.waitFor();
        const offered = await pop.locator("#list li[data-i] .option-words > .v").allTextContents();
        assert.deepEqual(offered, ["jev分类", "jev-preview", "jev-latest", "u2-decision"], "System One's models: " + offered);
        await page.keyboard.press("Escape");
        await pop.waitFor({ state: "hidden" });

        // the head's menu counts only the chat group's model as one a group
        // stands in for: agents never see the decision models anyway
        await find.fill("");
        const menu = page.locator("#agentsFor");
        await menu.click();
        const items = page.locator(".proto-menu .pm-item");
        await items.first().waitFor();
        assert.equal((await items.first().textContent()).trim(), w.inGroups);
        await page.keyboard.press("Escape");
        assert.deepEqual(errors, []);
      });
    }
  }
}
