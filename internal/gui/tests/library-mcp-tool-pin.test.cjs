// Run with Node's test runner and Playwright on the module path; see README.md.
// nuzar_0 on X: which of an MCP server's tools the model is always given,
// and which are searched for first, is picked tool by tool. A pin beside a
// tool's switch, shown where it does something: a server that goes through
// the router, or one Pi has on its own. A click pins it at once and sends
// the tools pinned, quick clicks go as one request once the first is
// answered, and one refused goes back. A tool turned off has no pin to
// click. In every language, both engines, a wide and a narrow window.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/nuzar";
const tools = [
  { name: "read_note", description: "Read a note as text." },
  { name: "search_notes", description: "Find the notes that say something, in every folder of the notebook." },
  { name: "delete_note", description: "Delete a note." },
  { name: "a_tool_with_a_very_long_name_that_has_no_spaces_in_it_at_all" },
];
const servers = (st) => [
  { name: "notes", transport: "stdio", command: "notes-mcp", agents: ["opencode"], disabledTools: ["delete_note"], ...(st.pins.length ? { shownTools: st.pins } : {}) },
  { name: "alone", transport: "stdio", command: "alone-mcp", agents: ["opencode"], hub: "direct" },
  { name: "pis", transport: "stdio", command: "pis-mcp", agents: ["pi"], hub: "direct" },
];
const fixture = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME, ...(st.hub ? { mcpHub: true } : {}),
  agents: [
    { id: "opencode", name: "OpenCode", icon: "opencode", skills: `${HOME}/.config/opencode/skills`, mcp: `${HOME}/.config/opencode/opencode.json`, toolsOff: true },
    { id: "pi", name: "Pi", icon: "pi", skills: `${HOME}/.pi/agent/skills`, mcp: `${HOME}/.pi/agent/mcp.json`, toolsOff: true },
  ],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], servers: servers(st),
});

function server(lang, st) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: fixture(st) });
    if (url.pathname === "/api/library/mcp/check") return route.fulfill({ json: { servers: Object.fromEntries(["notes", "alone", "pis"].map((n) => [n, { state: "ok", tools: tools.length, toolList: tools }])) } });
    if (url.pathname === "/api/library/servers/tools-shown") {
      const body = req.postDataJSON();
      let answer;
      const held = new Promise((r) => (answer = r));
      st.sends.push({ ...body, answer });
      const refused = await held;
      if (refused) return route.fulfill({ status: 400, json: { error: refused } });
      st.pins = body.names;
      return route.fulfill({ json: { ...fixture(st), changed: ["pi"], problems: [] } });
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

const words = {
  en: { label: (x) => `Always give ${x} to the model`, off: "Always give this tool to the model, without a search first", on: "Always given to the model. Click to let it be searched for again.", saved: "Tools of notes saved" },
  zh: { label: (x) => `始终把 ${x} 提供给模型`, off: "始终把这个工具提供给模型，不用先搜索", on: "始终提供给模型。点击后恢复为先搜索再使用。", saved: "已保存 notes 的工具设置" },
  "zh-TW": { label: (x) => `始終把 ${x} 提供給模型`, off: "始終把這個工具提供給模型，不用先搜尋", on: "始終提供給模型。點擊後恢復為先搜尋再使用。", saved: "已儲存 notes 的工具設定" },
  ja: { label: (x) => `${x} を常にモデルに渡す`, off: "このツールを検索なしで常にモデルに渡す", on: "常にモデルに渡しています。クリックすると検索してから使う方式に戻ります。", saved: "notes のツール設定を保存しました" },
  de: { label: (x) => `${x} immer an das Modell geben`, off: "Dieses Tool immer an das Modell geben, ohne vorherige Suche", on: "Das Modell bekommt es immer. Klicken, damit es wieder erst gesucht wird.", saved: "Tools von notes gespeichert" },
  ko: { label: (x) => `${x} 항상 모델에 제공`, off: "검색 없이 이 툴을 항상 모델에 제공해요", on: "항상 모델에 제공하고 있어요. 클릭하면 다시 검색한 뒤 사용해요.", saved: "notes 툴을 저장했어요" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [980, 420]) {
      test(`${engine} ${lang} ${width}: a tool is pinned, always given to the model`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(async () => { await browser.close(); });
        const errors = [], w = words[lang];
        const open = async (st) => {
          const ctx = await browser.newContext({ viewport: { width, height: 820 } });
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(10000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("http://magpie.test/**", server(lang, st));
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          await page.locator("#view-library .lib-body:not(.lib-skel) .lib-row").first().waitFor();
          return page;
        };
        const listOf = async (page, name) => {
          await page.waitForFunction((n) => document.querySelector(`#view-library .lib-health[data-server="${n}"]`)?.classList.contains("has-list"), name);
          await page.locator(`#view-library .lib-health[data-server="${name}"]`).click();
          const list = page.locator(`#view-library .lib-tools[data-server="${name}"]`);
          await list.waitFor();
          return list;
        };
        const pins = (list) => list.locator("li").evaluateAll((lis) => lis.map((li) => {
          const b = li.querySelector(".lib-toolpin");
          return b && getComputedStyle(b).visibility !== "hidden" ? b.getAttribute("aria-pressed") : null;
        }));
        const until = async (is, why) => {
          for (let i = 0; i < 250; i++) { if (await is()) return; await new Promise((r) => setTimeout(r, 20)); }
          assert.fail(why);
        };

        // no router: only the server Pi has on its own has pins
        const plain = await open({ hub: false, pins: [], sends: [] });
        assert.deepEqual(await pins(await listOf(plain, "notes")), [null, null, null, null], "no router, no Pi: a pin that does nothing");
        assert.deepEqual(await pins(await listOf(plain, "pis")), ["false", "false", "false", "false"], "Pi's own entry takes pins");
        await plain.context().close();

        // through the router: each of its servers' tools, not a server kept
        // out of it, nor a tool turned off
        const st = { hub: true, pins: [], sends: [] };
        const page = await open(st);
        assert.deepEqual(await pins(await listOf(page, "alone")), [null, null, null, null], "a server kept out of the router");
        const list = await listOf(page, "notes");
        assert.deepEqual(await pins(list), ["false", "false", null, "false"]);
        const pin = (name) => list.locator(`.lib-toolpin[data-tool="${name}"]`);
        const long = tools[3].name;
        assert.equal(await pin("read_note").getAttribute("aria-label"), w.label("read_note"));
        assert.equal(await pin("read_note").getAttribute("title"), w.off);

        // clear of the phone layout's bar at the bottom, by the reader's own
        // wheel: the page takes back a scroll nobody made. Then the page's
        // entrance ends, so what is measured is the click's alone.
        await list.hover();
        await page.mouse.wheel(0, 300);
        await page.waitForFunction(() => {
          const y = document.querySelector('#view-library .lib-toolpin[data-tool="read_note"]').getBoundingClientRect().top;
          const still = window.__pinAt === y;
          window.__pinAt = y;
          return still && !document.getAnimations().some((a) => a.playState === "running" && a.effect?.getComputedTiming().endTime !== Infinity);
        }, null, { polling: 100 });
        const at = () => pin("read_note").evaluate((b) => b.getBoundingClientRect().top);
        const was = await at();
        await pin("read_note").click();
        assert.deepEqual(await pins(list), ["true", "false", null, "false"], "pinned at once");
        assert.equal(await pin("read_note").getAttribute("title"), w.on);
        assert.ok(Math.abs((await at()) - was) <= 1, "the click moved the pin");
        assert.equal(await page.evaluate(() => document.querySelector("#modal").classList.contains("lib")), false, "the click opened the editor");
        await until(() => st.sends.length, "the pin wasn't sent");
        assert.equal(st.sends[0].name, "notes");
        assert.deepEqual(st.sends[0].names, ["read_note"]);
        // two more while the first is out: one request once it is answered
        await pin("search_notes").click();
        await pin(long).click();
        await page.waitForTimeout(100);
        assert.equal(st.sends.length, 1, "a click sent while one was out");
        st.sends[0].answer();
        await until(() => st.sends.length > 1, "the later clicks weren't sent");
        assert.deepEqual(st.sends[1].names, [long, "read_note", "search_notes"]);
        st.sends[1].answer();
        await page.waitForFunction((x) => document.querySelector("#status")?.textContent === x, w.saved);
        assert.deepEqual(await pins(list), ["true", "true", null, "true"]);
        assert.equal(st.sends.length, 2);

        // taken off, and refused: it goes back
        await pin("search_notes").click();
        await until(() => st.sends.length > 2, "the pin taken off wasn't sent");
        assert.deepEqual(st.sends[2].names, [long, "read_note"]);
        assert.deepEqual(await pins(list), ["true", "false", null, "true"]);
        st.sends[2].answer("disk full");
        await until(async () => (await pins(list))[1] === "true", "a pin refused stayed off");

        // clear of the switch and of the name, inside the window
        const fit = await list.locator("li").evaluateAll((lis) => lis.map((li) => {
          const r = (s) => li.querySelector(s)?.getBoundingClientRect();
          const p = r(".lib-toolpin"), sw = r(".lib-switch"), txt = r(".lib-tooltxt");
          return { gapText: p.left - txt.right, gapSwitch: sw.left - p.right, right: sw.right, w: innerWidth, high: p.height, wide: p.width };
        }));
        for (const f of fit) assert.ok(f.gapText >= 0 && f.gapSwitch >= 4 && f.right <= f.w && f.high >= 24 && f.wide >= 24, "the pin's place: " + JSON.stringify(f));
        assert.ok(await page.evaluate(() => { const v = document.querySelector("#view-library"); return v.scrollWidth <= v.clientWidth; }), "wider than the window");
        // read once more: still pinned
        const again = await open(st);
        assert.deepEqual(await pins(await listOf(again, "notes")), ["true", "true", null, "true"]);
        if (process.env.SHOTS) await list.screenshot({ path: path.join(process.env.SHOTS, `pin-${engine}-${lang}-${width}.png`) });
        assert.deepEqual(errors, []);
      });
    }
  }
}
