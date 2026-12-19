// Run with Node's test runner and Playwright on the module path; see README.md.
// An MCP server's tools, opened from its "N tools" status, are a line of
// their own under the row (KwenSiu on X, Windows: "magpie-memory • 4 个工
// 具" opened a card in the name's column, about the left half of the row,
// with nothing under the agents' chips beside it). The card runs from the
// name's left edge to the row's right one, as the Magpie Browser ask
// under its row does, at a wide window and a narrow one; nothing of the
// row lies over it, and the page doesn't scroll sideways. en/zh/zh-TW/ja/
// de, the Windows app and a browser, Chromium and WebKit. No backend: the
// API is faked here. MAGPIE_ASSETS selects older assets to see it fail.
// The MCP tab opens on its servers' part (the Library's tabs are in parts).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "C:\\Users\\kw";
const agent = (id, name, icon) => ({ id, name, icon, skills: `${HOME}\\.${id}\\skills`, mcp: `${HOME}\\.${id}\\mcp.json`, toolsOff: true });
const agents = [agent("claude", "Claude Code", "claudecode-color"), agent("codex", "Codex", "codex-color"), agent("gemini", "Gemini CLI", "gemini-color"), agent("opencode", "OpenCode", "opencode"), agent("kimi", "Kimi Code", "kimi-color")];
const ids = agents.map((a) => a.id);
const fixture = () => ({
  dir: `${HOME}\\.magpie\\library`, backups: `${HOME}\\.magpie\\backups`, home: HOME, agents,
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [],
  servers: [
    { name: "magpie-memory", transport: "stdio", command: "magpie", args: ["mcp", "memory"], agents: ids },
    { name: "filesystem", transport: "stdio", command: "npx", args: ["-y", "@modelcontextprotocol/server-filesystem", HOME], agents: ids.slice(0, 2) },
  ],
});
// magpie-memory's four, said briefly: a short card is where it showed
const memory = [
  { name: "memory_search", description: "Search memories" },
  { name: "memory_save", description: "Save a memory" },
  { name: "memory_forget", description: "Forget a memory" },
  { name: "memory_context", description: "What this project needs" },
];
const health = { "magpie-memory": { state: "ok", tools: 4, toolList: memory }, filesystem: { state: "ok", tools: 1, toolList: [{ name: "read_text_file" }] } };

function server(lang, web) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: fixture() });
    if (url.pathname === "/api/library/mcp/check") {
      const names = req.postDataJSON().names;
      return route.fulfill({ json: { servers: Object.fromEntries((names?.length ? names : Object.keys(health)).map((n) => [n, health[n]])) } });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an MCP server's opened tools are the row's width", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const [width, web] of [[1280, false], [980, false], [760, false], [420, false], [1280, true], [420, true]]) {
      await t.test(`${lang} ${width}px ${web ? "web" : "Windows app"}`, async (st) => {
        const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        st.after(() => ctx.close());
        await ctx.addInitScript((web) => {
          try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {}
          if (!web) Object.defineProperty(navigator, "platform", { value: "Win32" });
        }, web);
        const page = await ctx.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("http://magpie.test/**", server(lang, web));
        await page.goto("http://magpie.test/" + (web ? "" : "?mode=window"));
        await page.locator('button[data-view="library"]').click();
        const pill = page.locator('#view-library .lib-health[data-server="magpie-memory"]');
        await page.waitForFunction(() => document.querySelector('#view-library .lib-health[data-server="magpie-memory"]')?.classList.contains("has-list"));
        await pill.click();
        const box = page.locator('#view-library .lib-tools[data-server="magpie-memory"]');
        await box.locator("li").nth(3).waitFor();
        await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator('#view-library .lib-row[data-server="magpie-memory"]').screenshot({ path: path.join(process.env.ARTIFACT_DIR, `library-mcp-tools-width-${engine}-${lang}-${width}-${web ? "web" : "win"}.png`) });
        }
        const wrong = await box.evaluate((b) => {
          const row = b.closest(".lib-row"), out = [];
          const r = row.getBoundingClientRect(), cs = getComputedStyle(row), bb = b.getBoundingClientRect();
          const name = row.querySelector(".who > .name").getBoundingClientRect();
          const right = r.right - parseFloat(cs.paddingRight) - parseFloat(cs.borderRightWidth);
          if (Math.abs(bb.left - name.left) > 1) out.push(`starts at ${bb.left.toFixed(1)}, the name at ${name.left.toFixed(1)}`);
          if (Math.abs(bb.right - right) > 1) out.push(`ends at ${bb.right.toFixed(1)}, the row's inside at ${right.toFixed(1)} (${(bb.width / (right - name.left) * 100).toFixed(0)}% of it)`);
          // nothing of the row lies over it
          for (const c of row.querySelectorAll(":scope > *, :scope > .who > *")) {
            if (c === b || c.contains(b) || !c.getClientRects().length) continue;
            const x = c.getBoundingClientRect();
            if (x.width && x.height && x.left < bb.right - 0.5 && bb.left < x.right - 0.5 && x.top < bb.bottom - 0.5 && bb.top < x.bottom - 0.5) out.push(`${c.className} lies over it`);
          }
          const v = document.querySelector("#view-library");
          if (v.scrollWidth > v.clientWidth + 0.5) out.push(`the page scrolls sideways by ${v.scrollWidth - v.clientWidth}px`);
          return out;
        });
        assert.deepEqual(wrong, []);
        assert.deepEqual(errors, []);
      });
    }
  });
}
