// Run with Node's test runner and Playwright on the module path; see README.md.
// A server (or skill) in the "In your agents" part that differs in many agents
// (Hank on Discord): its "differs in Codex, Antigravity CLI, … TRAE CN"
// tag named every agent, took the row's width and pushed its Bring in and
// trash out. The tag names two and counts the rest ("… and 6 more"), its
// title names them all, and beside the buttons it gives way first, cut
// short: the name shows, and Bring in and the trash are whole in the row
// and take a click. A tag naming one agent reads as before. Every
// language, Chromium and WebKit, 980, 700, 560 and 420px wide. No backend:
// the API is faked; MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const HOME = "/Users/hank";
const AGENTS = [
  ["claude", "Claude Code"], ["codex", "Codex"], ["agy", "Antigravity CLI"], ["gemini", "Gemini CLI"], ["cursor", "Cursor"],
  ["qwen", "Qwen Code"], ["kimi", "Kimi Code"], ["trae", "TRAE"], ["trae-cn", "TRAE CN"],
];
const others = AGENTS.slice(1).map(([id]) => id); // eight
// three named whole, long names
const LONG = [["copilot", "GitHub Copilot in Visual Studio Code"], ["jb", "JetBrains AI Assistant"], ["air", "Antigravity CLI Insiders"]];
const lib = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [...AGENTS, ...LONG].map(([id, name]) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` })),
  instructions: { agents: [], sets: [] }, servers: [], skills: [], projects: [], foundSkills: [
    { name: "notes", description: "Mine", agents: ["claude"], others },
    { name: "plain", description: "One other", agents: ["claude"], others: ["codex"] },
    { name: "longer", description: "Three others", agents: ["claude"], others: LONG.map(([id]) => id) },
  ],
  foundServers: [
    { server: { name: "context7", transport: "http", url: "https://mcp.context7.com/mcp", agents: ["claude"] }, others },
    { server: { name: "fetch", transport: "stdio", command: "uvx", args: ["mcp-server-fetch"], agents: ["claude"] }, others: ["codex"] },
    { server: { name: "github", transport: "http", url: "https://api.githubcopilot.com/mcp/", agents: ["claude"] }, others: LONG.map(([id]) => id) },
  ],
});

function server(lang) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib() });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const all = AGENTS.slice(1).map(([, n]) => n).join(", ");
const tags = {
  en: { many: "differs in Codex, Antigravity CLI and 6 more", one: "differs in Codex" },
  zh: { many: "Codex, Antigravity CLI 等 6 个 中不同", one: "Codex 中不同" },
  "zh-TW": { many: "Codex, Antigravity CLI 等 6 個 中不同", one: "Codex 中不同" },
  ja: { many: "Codex, Antigravity CLI ほか 6 件 では異なります", one: "Codex では異なります" },
  de: { many: "abweichend in Codex, Antigravity CLI und 6 weitere", one: "abweichend in Codex" },
  ko: { many: "Codex, Antigravity CLI 외 6개에서 다름", one: "Codex에서 다름" },
};

const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const WIDTHS = (process.env.WIDTHS || "980,700,560,420").split(",").map(Number);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a found row's tag leaves its buttons in the row", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });

    for (const lang of LANGS) for (const tab of ["mcp", "skills"]) {
      await t.test(`${lang} ${tab}`, async () => {
        const ctx = await browser.newContext({ viewport: { width: WIDTHS[0], height: 800 } });
        await ctx.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.skillPart", "found"); localStorage.setItem("magpie.mcpPart", "found"); } catch {} }, tab);
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("http://magpie.test/**", server(lang));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const rows = page.locator(`#view-library .lib-list > .row.${tab === "mcp" ? "lib-foundserver" : "lib-found"}`);
        await rows.first().waitFor();
        const [many, one, longer] = tab === "mcp" ? ["context7", "fetch", "github"] : ["notes", "plain", "longer"];
        const row = (name) => rows.filter({ has: page.locator(".who .name", { hasText: new RegExp("^" + name + "$") }) });

        // the words, whatever the width
        const tag = row(many).locator(":scope > .lib-tag");
        assert.equal((await tag.textContent()).trim(), tags[lang].many, "the tag of one in eight agents");
        assert.ok((await tag.getAttribute("title")).includes(all), "its title names them all: " + await tag.getAttribute("title"));
        assert.equal((await row(one).locator(":scope > .lib-tag").textContent()).trim(), tags[lang].one);
        const three = (await row(longer).locator(":scope > .lib-tag").textContent()).trim();
        assert.ok(three.includes(LONG.map(([, n]) => n).join(", ")), "three are named whole: " + three);

        for (const width of WIDTHS) {
          await page.setViewportSize({ width, height: 800 });
          await page.waitForTimeout(50);
          const where = `${width}px`;
          for (const name of [many, one, longer]) {
            const r = row(name);
            await r.scrollIntoViewIfNeeded();
            // measured at once: the list may still be scrolling
            const parts = await r.evaluate((r) => {
              const rect = (e) => { const b = e?.getBoundingClientRect(); return b && { x: b.x, y: b.y, w: b.width, h: b.height, r: b.right, b: b.bottom }; };
              return { box: ((b) => ({ x: b.x, y: b.y, width: b.width, height: b.height }))(r.getBoundingClientRect()), tag: rect(r.querySelector(":scope > .lib-tag")), bring: rect(r.querySelector(":scope > button.action")), rm: rect(r.querySelector(":scope > button.lib-icon.danger")), name: rect(r.querySelector(".who .name")), whole: ((n) => n.scrollWidth <= n.clientWidth + 1)(r.querySelector(".who .name")) };
            });
            const box = parts.box;
            for (const k of ["tag", "bring", "rm"]) {
              const b = parts[k];
              assert.ok(b && b.w > 0, `${where} ${name}: no ${k}`);
              assert.ok(b.x >= box.x - 0.5 && b.r <= box.x + box.width + 0.5 && b.y >= box.y - 0.5 && b.b <= box.y + box.height + 0.5, `${where} ${name}: its ${k} sticks out of the row ${JSON.stringify({ box, b })}`);
            }
            assert.ok(parts.bring.w >= 40 && parts.rm.w >= 16, `${where} ${name}: a button is squeezed ${JSON.stringify(parts)}`);
            assert.ok(parts.whole && parts.name.w > 0, `${where} ${name}: its name is cut short ${JSON.stringify(parts.name)}`);
            // the buttons take a click where they are: nothing lies over them
            for (const k of ["bring", "rm"]) {
              const sel = k === "bring" ? "button.action" : "button.lib-icon.danger";
              const hit = await r.locator(":scope > " + sel).evaluate((button) => {
                button.scrollIntoView({ block: "center", behavior: "instant" });
                const box = button.getBoundingClientRect();
                const x = box.x + box.width / 2, y = box.y + box.height / 2;
                const target = document.elementFromPoint(x, y);
                if (button.contains(target)) return "";
                return (target ? target.tagName + "." + target.className : "nothing") + " at " + [x, y, innerHeight];
              });
              assert.equal(hit, "", `${where} ${name}: its ${k} is covered`);
            }
          }
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, `${where}: sideways scroll`);
        }
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
