// Run with Node's test runner and Playwright on the module path; see README.md.
// xMopf7RF on X: Library › Instructions had no way to give a set to every
// agent at once, which every other Library tab's rows have. A set's row,
// chips now start with All, as an MCP server's do: it
// gives the set to every agent switched on below (those that read
// instructions), the same setAgents list a click on each chip would send,
// and with every one lit it takes the set from them all, which switches it
// off. An agent not switched on has no chip and isn't given the set. The
// reporter's seven agents; Chromium and WebKit, every language, wide and
// narrow; no backend, the API is faked. MAGPIE_ASSETS selects older assets
// to see it fail; ARTIFACT_DIR keeps Chinese screenshots.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const HOME = "/Users/mopf";
const agents = [
  { id: "claude", name: "Claude Code", icon: "claudecode-color" },
  { id: "codex", name: "Codex", icon: "openai" },
  { id: "gemini", name: "Gemini CLI", icon: "gemini-color" },
  { id: "opencode", name: "OpenCode", icon: "opencode" },
  { id: "dsh", name: "DeepSeek Harness", icon: "deepseek-color" },
  { id: "kimi", name: "Kimi Code", icon: "kimi-color" },
  { id: "qoder", name: "Qoder", icon: "qoder-color" },
];
// switched off: it reads no shared instructions, so it is no chip and no pick
const off = { id: "grok", name: "Grok Build", icon: "grok" };
const readers = agents.map((a) => a.id);
const library = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [...agents, off].map((a) => ({ ...a, instructions: `${HOME}/.${a.id}/AGENTS.md` })),
  instructions: {
    shared: "",
    sets: [
      { id: "default", name: "", on: true, text: "通用规范", agents: ["claude"], picked: true },
      { id: "codex", name: "Codex 规范", on: true, text: "AGENTS.md\n", agents: ["codex"], picked: true },
      { id: "all", name: "全部", on: true, text: "everyone\n", agents: readers, picked: true },
    ],
    agents: [...agents.map((a) => ({ agent: a.id, name: a.name, icon: a.icon, path: `${HOME}/.${a.id}/AGENTS.md`, on: true, extra: "" })),
      { agent: off.id, name: off.name, icon: off.icon, path: `${HOME}/.grok/AGENTS.md`, on: false, extra: "" }],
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
    if (url.pathname === "/api/library/share/state") return route.fulfill({ json: { shared: {}, from: {}, liked: [] } });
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
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const view = "#view-library";
const allWord = { en: "All", zh: "全部", "zh-TW": "全部", ja: "すべて", de: "Alle", ko: "전체" };
const posted = async (page, sent) => {
  for (let i = 0; i < 150 && !sent.length; i++) await page.waitForTimeout(20);
  return sent.map((x) => [x.path, x.body]);
};
const sorted = (b) => (b.setAgents ? { setAgents: Object.fromEntries(Object.entries(b.setAgents).map(([k, v]) => [k, [...v].sort()])) } : b);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a set's chips start with All, which gives it to every agent reading instructions", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
    for (const lang of langs) for (const width of [980, 420]) {
      const open = async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const sent = [];
        await page.route("**/*", server(lang, library(), sent));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const sets = page.locator(`${view} .lib-set`);
        await sets.nth(2).waitFor();
        return { ctx, page, sets, sent };
      };

      await t.test(`${lang} at ${width}px: All on a set's row gives it to every agent switched on`, async () => {
        const { ctx, page, sets, sent } = await open();
        for (let i = 0; i < 3; i++) {
          const all = sets.nth(i).locator(":scope > .lib-agents > .lib-ag.all");
          assert.equal(await all.count(), 1, `set ${i} has All`);
          assert.equal((await all.textContent()).trim(), allWord[lang]);
          // first in the hand, and the row still on its arrow's one line
          assert.equal(await sets.nth(i).locator(":scope > .lib-agents > :first-child").evaluate((c) => c.dataset.all), "1");
          const bad = await sets.nth(i).evaluate((row) => {
            const r = row.getBoundingClientRect(), sw = row.querySelector(":scope > .chev").getBoundingClientRect();
            return [...row.children].filter((c) => c.getBoundingClientRect().width > 0 && !c.classList.contains("chev")).map((c) => {
              const b = c.getBoundingClientRect();
              return { cls: c.className, under: b.top >= sw.bottom, out: b.right > r.right + 0.5 || b.left < r.left - 0.5 };
            }).filter((p) => p.under || p.out);
          });
          assert.deepEqual(bad, [], `set ${i} at ${width}px`);
        }
        // lit only for a set every agent has
        assert.deepEqual(await sets.locator(":scope > .lib-agents > .lib-ag.all").evaluateAll((cs) => cs.map((c) => c.getAttribute("aria-pressed"))), ["false", "false", "true"]);
        if (process.env.ARTIFACT_DIR && lang === "zh") await page.locator(`${view} .lib-sets`).screenshot({ path: path.join(process.env.ARTIFACT_DIR, `instr-set-all-${engine}-${width}.png`) });

        await sets.nth(1).locator(":scope > .lib-agents > .lib-ag.all").click();
        assert.deepEqual((await posted(page, sent)).map(([p, b]) => [p, sorted(b)]), [["/api/library/instructions/save", { setAgents: { codex: [...readers].sort() } }]]);
        assert.equal(await page.locator(`${view} .lib-detail`).count(), 0, "All's click doesn't open the set");
        await ctx.close();
      });

      await t.test(`${lang} at ${width}px: All with every agent lit takes the set from them all`, async () => {
        const { ctx, page, sets, sent } = await open();
        await sets.nth(2).locator(":scope > .lib-agents > .lib-ag.all").click();
        assert.deepEqual(await posted(page, sent), [["/api/library/instructions/save", { setsOn: { all: false } }]]);
        await ctx.close();
      });

      await t.test(`${lang} at ${width}px: an opened set has its chips on its row alone, All on them`, async () => {
        const { ctx, page, sets, sent } = await open();
        await sets.nth(0).locator(".who").click();
        await page.locator(`${view} .lib-detail[data-detail="set:default"]`).waitFor();
        assert.equal(await page.locator(`${view} .lib-detail .lib-agents`).count(), 0, "its chips are there twice");
        const all = sets.nth(0).locator(":scope > .lib-agents > .lib-ag.all");
        assert.equal(await all.count(), 1);
        await all.click();
        assert.deepEqual((await posted(page, sent)).map(([p, b]) => [p, sorted(b)]), [["/api/library/instructions/save", { setAgents: { default: [...readers].sort() } }]]);
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
