// Run with Node's test runner and Playwright on the module path; see README.md.
// FremontDango on Discord: the shared instructions split into sets, each
// given to the agents picked, as skills are. Every set's row has its
// agents' chips and no switch beside them: the lit ones read it, none lit
// is off (wwmmoossyy on X); only with no agent switched on has it a switch;
// the agents' head names every set they read. Fate before: a set made and
// written was read by none, the one on being the empty Default, so an agent
// switched on while every set it reads is empty says so. Chromium and
// WebKit, every language, wide and narrow; no backend, the API is faked
// here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/fate";
// work: off, or on for the agents given (none: every one switched on)
const library = (claudeOn, work) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    { id: "claude", name: "Claude Code", icon: "", instructions: `${HOME}/.claude/CLAUDE.md` },
    { id: "codex", name: "Codex", icon: "", instructions: `${HOME}/.codex/AGENTS.md` },
  ],
  instructions: {
    shared: "",
    sets: [{ id: "default", name: "", on: true, text: "" }, { id: "work", name: "Work", text: "Company rules.", ...(work ? { on: true, ...(work.length ? { agents: work } : {}) } : {}) }],
    agents: [
      { agent: "claude", name: "Claude Code", icon: "", path: `${HOME}/.claude/CLAUDE.md`, on: claudeOn, extra: "" },
      { agent: "codex", name: "Codex", icon: "", path: `${HOME}/.codex/AGENTS.md`, on: true, extra: "" },
    ],
  },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});

function server(lang, lib, sent) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib });
    if (url.pathname.startsWith("/api/library/")) {
      sent.push({ path: url.pathname, body: route.request().postDataJSON() });
      return route.fulfill({ json: { ...lib, result: { changed: [] } } });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const view = "#view-library";
const words = {
  en: { reads: "They read Default · Empty", both: "They read Default, Work", empty: "Claude Code is on, but the sets it reads are empty", off: "No agent reads Work now", remove: "Remove" },
  zh: { reads: "它们读「默认」 · 空", both: "它们读「默认, Work」", empty: "Claude Code 已开启，但它读的几套都是空的", off: "现在没有 Agent 读「Work」", remove: "移除" },
  "zh-TW": { reads: "它們讀「預設」 · 空", both: "它們讀「預設, Work」", empty: "Claude Code 已開啟，但它讀的幾套都是空的", off: "現在沒有 Agent 讀「Work」", remove: "移除" },
  ja: { reads: "デフォルト を読み込み中 · 空", both: "デフォルト, Work を読み込み中", empty: "Claude Code はオンですが、読み込むセットはどれも空です", off: "Work を読み込むエージェントはありません", remove: "削除" },
  de: { reads: "Sie lesen Standard · Leer", both: "Sie lesen Standard, Work", empty: "Claude Code ist an, aber die Sätze, die er liest, sind leer", off: "Kein Agent liest jetzt Work", remove: "Entfernen" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": each set of instructions is switched on by itself, for the agents picked", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const open = async (lang, width, lib) => {
      const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
      await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      const sent = [];
      await page.route("**/*", server(lang, lib, sent));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator(`${view} .lib-reads`).waitFor();
      // what the page sent, once the n-th change is answered
      const posted = async (n) => {
        for (let i = 0; i < 100 && sent.length < n; i++) await page.waitForTimeout(20);
        await page.waitForFunction((v) => !document.querySelector(v).hasAttribute("aria-busy"), view);
        return sent.filter((x) => x.path === "/api/library/instructions/save");
      };
      return { ctx, page, posted, sent };
    };
    for (const lang of Object.keys(words)) for (const width of [980, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = words[lang];

        // the Default on and empty, Work off: chips on each and no switch,
        // Work's all out; the first one lit turns it on with the text
        // typed in it
        {
          const { ctx, page, posted } = await open(lang, width, library(false));
          assert.equal((await page.locator(`${view} .lib-reads`).textContent()).trim(), w.reads);
          const sets = page.locator(`${view} .lib-set`);
          assert.equal(await page.locator(`${view} .lib-sets .lib-switch`).count(), 0, "a set has a switch beside its chips");
          const lit = (n) => sets.nth(n).locator(":scope > .lib-agents > .lib-ag[data-agent]").evaluateAll((cs) => cs.map((c) => c.dataset.agent + ":" + c.getAttribute("aria-pressed")));
          assert.deepEqual(await lit(0), ["codex:true"]);
          assert.deepEqual(await lit(1), ["codex:false"]);
          assert.equal(await page.locator(`${view} .lib-radio, ${view} .lib-use`).count(), 0, "the old radio is gone");
          await sets.nth(1).click();
          const ta = page.locator(`${view} textarea[data-lib="set:work"]`);
          await ta.fill("Company rules.\nUse tabs.");
          assert.equal(await page.locator(`${view} .lib-detail .lib-agents`).count(), 0, "the opened set has its chips twice");
          await sets.nth(1).locator('.lib-ag[data-agent="codex"]').click();
          const s = await posted(1);
          assert.equal(s.length, 1, "nothing sent");
          assert.deepEqual(s[0].body, { setsOn: { work: true }, setAgents: { work: ["codex"] }, texts: { work: "Company rules.\nUse tabs." } });

          // Claude Code switched on while every set it reads is empty says so
          const sw = page.locator(`${view} .lib-list:not(.lib-sets) button.lib-switch`).first();
          await sw.click();
          await page.waitForFunction((x) => document.querySelector("#status").textContent.includes(x), w.empty);
          await ctx.close();
        }

        // both on, Work for Codex alone: the head names both, Work's row
        // names Codex, and its chips add Claude Code or switch it off
        {
          const { ctx, page, posted, sent } = await open(lang, width, library(true, ["codex"]));
          assert.equal((await page.locator(`${view} .lib-reads`).textContent()).trim(), w.both);
          const work = page.locator(`${view} .lib-set`).nth(1);
          assert.deepEqual(await work.locator(".lib-setfor .lib-ag[aria-pressed=\"true\"]").evaluateAll((cs) => cs.map((c) => c.dataset.agent)), ["codex"]);
          assert.deepEqual(await page.locator(`${view} .lib-set`).nth(0).locator(".lib-setfor .lib-ag[data-agent]").evaluateAll((cs) => cs.map((c) => c.dataset.agent + ":" + c.getAttribute("aria-pressed"))), ["claude:true", "codex:true"], "a set for every agent has them all lit");
          await work.click();
          assert.equal(await page.locator(`${view} .lib-detail .lib-agents`).count(), 0, "the opened set has its chips twice");
          const chips = work.locator(".lib-setfor .lib-ag[data-agent]");
          await chips.first().waitFor();
          assert.deepEqual(await chips.evaluateAll((cs) => cs.map((c) => c.dataset.agent + ":" + c.getAttribute("aria-pressed"))), ["claude:false", "codex:true"]);
          // the row stays within the page at every width
          const box = await work.locator(".lib-setfor").boundingBox();
          assert.ok(box && box.x >= 0 && box.x + box.width <= width + 1, `chips row out of the page: ${JSON.stringify(box)}`);
          await chips.nth(0).click();
          let s = await posted(1);
          assert.deepEqual(s[0].body, { setAgents: { work: ["codex", "claude"] } });
          // the answer is the same library: Codex alone lit again, and
          // taking it away switches Work off
          await work.locator('.lib-setfor .lib-ag[data-agent="codex"][aria-pressed="true"]').waitFor();
          await work.locator('.lib-setfor .lib-ag[data-agent="codex"]').click();
          s = await posted(2);
          assert.deepEqual(s[1].body, { setsOn: { work: false } });
          await page.waitForFunction((x) => document.querySelector("#status").textContent.includes(x), w.off);
          // a set on can be removed
          const rm = page.locator(`${view} .lib-detail .lib-acts button`, { hasText: w.remove }).first();
          assert.equal(await rm.isDisabled(), false);
          // on wide windows the row's quick-delete trash button confirms inline
          if (width >= 980) {
            await work.hover();
            await work.locator(".lib-set-rm").click();
            await work.locator(".lib-set-cancel").click();
            assert.equal(sent.filter((x) => x.path === "/api/library/instructions/save").length, 2, "Cancel sends nothing");
            await work.hover();
            await work.locator(".lib-set-rm").click();
            await work.locator(".lib-set-sure").click();
            s = await posted(3);
            assert.deepEqual(s[2].body, { remove: "work" });
          }
          await ctx.close();
        }

        // All on a set that is off gives it to every agent, and with no
        // agent switched on there is no chip: the row keeps a switch
        {
          const { ctx, page, posted } = await open(lang, width, library(true));
          await page.locator(`${view} .lib-set`).nth(1).locator(":scope > .lib-agents > .lib-ag.all").click();
          const s = await posted(1);
          assert.deepEqual(s[0].body, { setsOn: { work: true }, setAgents: { work: ["claude", "codex"] } });
          await ctx.close();
        }
        {
          const none = library(false);
          none.instructions.agents[1].on = false;
          const { ctx, page, posted } = await open(lang, width, none);
          const work = page.locator(`${view} .lib-set`).nth(1);
          assert.equal(await page.locator(`${view} .lib-set > .lib-agents`).count(), 0);
          await work.locator(":scope > .lib-switch").click();
          const s = await posted(1);
          assert.deepEqual(s[0].body, { setsOn: { work: true } });
          await ctx.close();
        }
      });
    }
    assert.deepEqual(errors, []);
  });
}
