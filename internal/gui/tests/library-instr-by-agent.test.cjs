// Run with Node's test runner and Playwright on the module path; see README.md.
// wwmmoossyy on X: Library > Instructions showed no agents on the row of a
// set every agent reads, and had no view of one agent's sets, as Skills has.
// A set that is on shows its agents' chips, all lit when every agent reads
// it, and By agent lists the agents switched on, each with the sets it reads
// and a menu of them all; a set ticked or unticked there is sent as its
// chip's click would send it. A set for every agent is kept as no list, so
// looking (the page, a set, By agent, a menu closed as it was) sends
// nothing. Chromium and WebKit, every language, wide and narrow; no backend,
// the API is faked, answering a change as the library does. MAGPIE_ASSETS
// selects older assets to see it fail; ARTIFACT_DIR keeps Chinese pictures.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const HOME = "/Users/ww";
const agents = [
  { id: "claude", name: "Claude Code", icon: "claudecode-color", file: ".claude/CLAUDE.md" },
  { id: "codex", name: "Codex", icon: "codex-color", file: ".codex/AGENTS.md" },
  { id: "gemini", name: "Gemini CLI", icon: "gemini-color", file: ".gemini/GEMINI.md" },
  { id: "opencode", name: "OpenCode", icon: "opencode", file: ".config/opencode/AGENTS.md", off: true },
];
const readers = ["claude", "codex", "gemini"];
const library = (sets) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: agents.map((a) => ({ id: a.id, name: a.name, icon: a.icon, instructions: `${HOME}/${a.file}` })),
  instructions: { shared: "", sets, agents: agents.map((a) => ({ agent: a.id, name: a.name, icon: a.icon, path: `${HOME}/${a.file}`, on: !a.off, extra: "" })) },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});
// the Default for every agent, Work for Codex, Old switched off
const three = () => [
  { id: "default", name: "", on: true, text: "Answer briefly." },
  { id: "work", name: "Work", on: true, picked: true, text: "Company rules.", agents: ["codex"] },
  { id: "old", name: "Old", text: "Use tabs." },
];

// what the library keeps of a change to its sets (applyInstructions)
function save(lib, c) {
  const sets = lib.instructions.sets;
  for (const [id, on] of Object.entries(c.setsOn || {})) {
    const s = sets.find((x) => x.id === id);
    if (on && !s.on && !s.picked && !s.agents?.length && sets.some((x) => x.on)) s.picked = true;
    s.on = on;
  }
  for (const [id, to] of Object.entries(c.setAgents || {})) {
    const s = sets.find((x) => x.id === id);
    const every = readers.every((a) => to.includes(a)) && !sets.some((x) => x.on && x.id !== id);
    s.picked = !every;
    s.agents = every ? undefined : [...to].sort();
  }
}

function server(lang, theme, lib, sent) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib });
    if (url.pathname === "/api/library/share/state") return route.fulfill({ json: { shared: {}, from: {}, liked: [] } });
    if (url.pathname.startsWith("/api/library/")) {
      const body = route.request().postDataJSON();
      sent.push([url.pathname, body]);
      save(lib, body);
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
const words = {
  en: { by: "By agent", title: "Instructions by agent", def: "Default", none: "Reads no set" },
  zh: { by: "按 Agent", title: "按 Agent 管理指令", def: "默认", none: "没读任何一套" },
  "zh-TW": { by: "按 Agent", title: "按 Agent 管理指令", def: "預設", none: "沒讀任何一套" },
  ja: { by: "エージェント別", title: "エージェント別の指示", def: "デフォルト", none: "読み込むセットなし" },
  de: { by: "Nach Agenten", title: "Anweisungen nach Agenten", def: "Standard", none: "Liest keinen Satz" },
  ko: { by: "에이전트별", title: "에이전트별 Instructions", def: "기본값", none: "읽는 세트 없음" },
};
const pathOf = "/api/library/instructions/save";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a set shows the agents that read it, and By agent the sets an agent reads", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const open = async (lang, width, sets, theme = "light") => {
      const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
      await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
      const page = await ctx.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      const sent = [];
      await page.route("**/*", server(lang, theme, library(sets), sent));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator(`${view} .lib-reads`).waitFor();
      return { ctx, page, sent };
    };
    const chips = (page, i) => page.locator(`${view} .lib-set`).nth(i).locator(":scope > .lib-agents .lib-ag[data-agent]")
      .evaluateAll((cs) => cs.map((c) => c.dataset.agent + ":" + c.getAttribute("aria-pressed")));
    const lit = (...on) => readers.map((id) => id + ":" + on.includes(id));
    const by = (page) => page.locator(`${view} .lib-sets .lib-byagent`);
    const sheet = (page) => page.locator(".lib-setsbyagent-sheet");
    const line = (page, id) => sheet(page).locator(`.lib-byagent-row[data-agent="${id}"]`);
    const says = async (page, id, text) => page.waitForFunction(([id, text]) => document.querySelector(`.lib-setsbyagent-sheet [data-agent="${id}"] .sub`)?.textContent === text, [id, text]);
    const items = (page) => page.locator(".proto-menu .pm-item");
    const ticks = (page) => items(page).evaluateAll((is) => is.map((i) => i.querySelector(".pm-name").textContent + ":" + i.getAttribute("aria-checked")));
    const answered = async (page, sent, n) => {
      for (let i = 0; i < 250 && sent.length < n; i++) await page.waitForTimeout(20);
      await page.waitForFunction((v) => !document.querySelector(v).hasAttribute("aria-busy"), view);
      return sent[n - 1];
    };

    for (const lang of Object.keys(words)) for (const width of [980, 390]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = words[lang];
        const { ctx, page, sent } = await open(lang, width, three());
        assert.deepEqual(await chips(page, 0), lit(...readers), "a set every agent reads has them all lit");
        assert.equal(await page.locator(`${view} .lib-set`).nth(0).locator(".lib-ag.all").getAttribute("aria-pressed"), "true");
        assert.deepEqual(await chips(page, 1), lit("codex"));
        assert.deepEqual(await chips(page, 2), lit(), "a set that is off has them too, none lit");
        const lefts = await page.locator(`${view} .lib-set > .lib-agents`).evaluateAll((as) => as.map((a) => a.getBoundingClientRect().left));
        assert.ok(lefts.length === 3 && Math.max(...lefts) - Math.min(...lefts) < 1, `the chips stand in one column: ${lefts}`);

        // By agent on the card's head, all of it on one line in the window
        assert.equal((await by(page).textContent()).trim(), w.by);
        const head = await page.locator(`${view} .lib-sets .lib-cardhead`).evaluate((h) => {
          const r = h.getBoundingClientRect(), bs = [...h.children].map((c) => c.getBoundingClientRect()).filter((b) => b.width && b.height);
          return { out: bs.some((b) => b.left < r.left - 0.5 || b.right > r.right + 0.5), high: h.querySelector("b").getBoundingClientRect().height, under: Math.max(...bs.map((b) => b.top)) >= Math.min(...bs.map((b) => b.bottom)) };
        });
        assert.ok(!head.out && !head.under && head.high < 24, `the card's head at ${width}px: ${JSON.stringify(head)}`);

        // looking sends nothing: a set opened and shut, the sheet, a menu
        // closed as it was, a set unticked and ticked again
        await page.locator(`${view} .lib-set .who`).first().click();
        await page.locator(`${view} .lib-detail`).waitFor();
        await page.locator(`${view} .lib-set .who`).first().click();
        const top = await page.evaluate(() => document.scrollingElement.scrollTop);
        await by(page).click();
        await sheet(page).waitFor();
        assert.equal(await sheet(page).locator(".ehead b").textContent(), w.title);
        assert.deepEqual(await sheet(page).locator(".lib-byagent-row").evaluateAll((rs) => rs.map((r) => r.dataset.agent)), readers);
        assert.equal(await line(page, "claude").locator(".sub").textContent(), w.def);
        assert.equal(await line(page, "codex").locator(".sub").textContent(), `${w.def}, Work`);
        const box = await sheet(page).boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width + 0.5, `the sheet at ${width}px: ${JSON.stringify(box)}`);
        const pick = line(page, "claude").locator("button");
        await pick.click();
        assert.deepEqual(await ticks(page), [`${w.def}:true`, "Work:false", "Old:false"]);
        await page.keyboard.press("Escape");
        await items(page).first().waitFor({ state: "detached" });
        await pick.click();
        await items(page).nth(0).click();
        await items(page).nth(0).click();
        await page.keyboard.press("Escape");
        await items(page).first().waitFor({ state: "detached" });
        await page.waitForTimeout(150);
        assert.deepEqual(sent, [], "looking wrote something");
        assert.equal(await page.evaluate(() => document.scrollingElement.scrollTop), top, "the page moved");

        // Claude Code leaves the Default and takes Old, which is off: the
        // others keep the Default, and Old is for Claude Code alone
        await pick.click();
        await items(page).nth(0).click();
        await items(page).nth(2).click();
        await page.keyboard.press("Escape");
        assert.deepEqual(await answered(page, sent, 1), [pathOf, { setAgents: { default: ["codex", "gemini"], old: ["claude"] }, setsOn: { old: true } }]);
        await says(page, "claude", "Old");
        await says(page, "codex", `${w.def}, Work`);
        assert.deepEqual(await chips(page, 0), lit("codex", "gemini"), "the page under it follows");
        assert.deepEqual(await chips(page, 2), lit("claude"));

        // its last set taken away: Old, read by no other, is switched off
        await pick.click();
        assert.deepEqual(await ticks(page), [`${w.def}:false`, "Work:false", "Old:true"]);
        await items(page).nth(2).click();
        await page.keyboard.press("Escape");
        assert.deepEqual(await answered(page, sent, 2), [pathOf, { setsOn: { old: false } }]);
        await says(page, "claude", w.none);
        assert.equal(sent.length, 2);
        await sheet(page).locator(".bar .primary").click();
        await sheet(page).waitFor({ state: "detached" });
        await ctx.close();
      });
    }

    await t.test("one set, or no agent switched on: no By agent", async () => {
      const { ctx, page } = await open("en", 980, three().slice(0, 1));
      assert.deepEqual(await chips(page, 0), lit(...readers));
      assert.equal(await by(page).count(), 0);
      await ctx.close();
    });

    if (process.env.ARTIFACT_DIR && !process.env.MAGPIE_ASSETS) for (const width of [980, 390]) for (const theme of ["light", "dark"]) {
      const { ctx, page } = await open("zh", width, three(), theme);
      const shot = async (name) => { await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {})))); await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `instr-${name}-${engine}-${width}-${theme}.png`) }); };
      await shot("page");
      await by(page).click();
      await sheet(page).waitFor();
      await shot("sheet");
      await line(page, "codex").locator("button").click();
      await items(page).first().waitFor();
      await shot("menu");
      await ctx.close();
    }
    assert.deepEqual(errors, []);
  });
}
