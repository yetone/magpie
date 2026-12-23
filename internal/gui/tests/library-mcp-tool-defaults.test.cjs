// Run with Node's test runner and Playwright on the module path; see README.md.
// rigentei on X: an MCP server's tools can have default arguments. They
// are folded under the tool: beside its name, the names of those set (amber
// and first for one that isn't filled in), never a value. Opened, each argument of the
// tool's schema has a field, a menu where it takes a few values; a field
// saves when it is left (Enter leaves it, Escape puts it back), one request
// for one argument, and a page drawn anew under the typing saves nothing
// half-typed. A default the tool no longer has, or of the wrong type, says
// so where it is edited. A save refused keeps what was typed. The agents
// whose calls don't pass magpie are named. In every language, both engines,
// a wide and a narrow window. No backend: the API is faked here.
// SHOTS=<folder> keeps a picture of the opened list, in both themes.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const HOME = "/Users/rg";
const PRIVATE = "s3cret-value";
const start = () => ({ search_web_pages: { output_format: "json" }, read_page: { max_chars: "many", session: PRIVATE, width: 3 } });
const fixture = (defaults, more) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    { id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json`, toolsOff: true },
    { id: "cursor", name: "Cursor", icon: "cursor", skills: `${HOME}/.cursor/skills`, mcp: `${HOME}/.cursor/mcp.json`, toolsOff: true },
  ],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [],
  servers: [
    { name: "search1api", transport: "stdio", command: "npx", args: ["-y", "search1api-mcp"], agents: ["claude", "cursor"], past: ["cursor"], ...(Object.keys(defaults).length ? { toolDefaults: defaults } : {}) },
    ...Array.from({ length: 6 + more }, (_, i) => ({ name: "more" + i, transport: "stdio", command: "more-mcp", agents: ["claude"] })),
  ],
});
const tools = [
  { name: "search_web_pages", description: "Search the web and get a list of pages. Answers in plain text unless output_format is json.", takes: { args: [
    { name: "query", types: ["string"], required: true },
    { name: "output_format", types: ["string"], enum: ["text", "json"], default: "text" },
    { name: "language", types: ["string", "null"] },
    { name: "max_chars", types: ["integer"], default: 8000 },
    { name: "include_raw", types: ["boolean"] },
    { name: "domains", types: ["array"] },
  ] } },
  { name: "read_page", description: "Read one page.", takes: { args: [{ name: "url", types: ["string"], required: true }, { name: "max_chars", types: ["integer"] }, { name: "session", types: ["string"] }] } },
  { name: "list_sites", description: "List the sites a search covers.", takes: { args: [{ name: "limit", types: ["integer"] }, { name: "language", types: ["string"], enum: ["en", "zh"] }] } },
  { name: "ping" },
];

// more than the list shows at once, but in the pictures
const listed = (s) => s.tall ? tools : [...tools, ...Array.from({ length: 12 }, (_, i) => ({ name: "other_" + i }))];

function server(lang, theme, s) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") { s.reads++; return route.fulfill({ json: fixture(s.defaults, s.more) }); }
    if (url.pathname === "/api/library/mcp/check") return route.fulfill({ json: { servers: { search1api: { state: "ok", tools: listed(s).length, toolList: listed(s) }, ...Object.fromEntries(Array.from({ length: 6 + s.more }, (_, i) => ["more" + i, { state: "ok", tools: 0 }])) } } });
    if (url.pathname === "/api/library/servers/tool-default") {
      const { name, tool, arg, value } = req.postDataJSON();
      s.sent.push([name, tool, arg, value]);
      if (s.refuse) return route.fulfill({ status: 400, contentType: "text/plain", body: s.refuse });
      const d = structuredClone(s.defaults);
      if (value) (d[tool] ||= {})[arg] = JSON.parse(value); else delete d[tool][arg];
      s.defaults = d;
      return route.fulfill({ json: { part: "mcp", mcp: fixture(d, s.more), problems: [], result: { changed: [], problems: [] } } });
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
  en: { head: "Default arguments", unset: "Not set", gone: "The tool no longer has this argument, so it isn't filled in.", wrong: "The tool doesn't take this value, so it isn't filled in.", past: "Not filled in for Cursor: connected to this server directly.", own: "Tool default: ", eg: "e.g. ", saved: "Tools of search1api saved" },
  zh: { head: "默认参数", unset: "未设置", gone: "工具已经没有这个参数，不会填入。", wrong: "工具不接受这个值，不会填入。", past: "Cursor 直接连这个服务器，不会填入默认参数。", own: "工具默认 ", eg: "如 ", saved: "已保存 search1api 的工具设置" },
  "zh-TW": { head: "預設參數", unset: "未設定", gone: "工具已經沒有這個參數，不會填入。", wrong: "工具不接受這個值，不會填入。", past: "Cursor 直接連線到這個伺服器，不會填入預設參數。", own: "工具預設 ", eg: "如 ", saved: "已儲存 search1api 的工具設定" },
  ja: { head: "既定の引数", unset: "未設定", gone: "ツールにこの引数はもうないため、使われません。", wrong: "ツールがこの値を受け付けないため、使われません。", past: "Cursor はこのサーバーに直接接続するため、既定の引数は入りません。", own: "ツール既定 ", eg: "例: ", saved: "search1api のツール設定を保存しました" },
  de: { head: "Standardargumente", unset: "Nicht festgelegt", gone: "Das Tool hat dieses Argument nicht mehr, es wird nicht eingesetzt.", wrong: "Das Tool nimmt diesen Wert nicht an, er wird nicht eingesetzt.", past: "Nicht für Cursor: direkt mit diesem Server verbunden.", own: "Tool-Standard: ", eg: "z. B. ", saved: "Tools von search1api gespeichert" },
};

async function open(t, engine, lang, width, theme, s) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
  t.after(() => browser.close());
  // tall: Playwright scrolls to what it clicks, and the page puts back a
  // scroll that isn't the reader's
  const ctx = await browser.newContext({ viewport: { width, height: s.tall || 2200 }, colorScheme: theme, deviceScaleFactor: process.env.SHOTS ? 2 : 1 });
  await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
  const page = await ctx.newPage(), errors = [];
  page.setDefaultTimeout(20000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("http://magpie.test/**", server(lang, theme, s));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  await page.waitForFunction(() => document.querySelector('#view-library .lib-health[data-server="search1api"]')?.classList.contains("has-list"));
  await page.locator('#view-library .lib-health[data-server="search1api"]').click();
  const list = page.locator('#view-library .lib-tools[data-server="search1api"]');
  await list.waitFor();
  return { page, list, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words))) {
    for (const width of [980, 420]) {
      test(`${engine} ${lang} ${width}: a tool's arguments have defaults`, async (t) => {
        const w = words[lang], s = { defaults: start(), sent: [], more: 0, reads: 0, refuse: "" };
        const { page, list, errors } = await open(t, engine, lang, width, "light", s);
        const li = (tool) => list.locator("li.lib-tool").filter({ has: page.locator(".lib-toolname", { hasText: new RegExp(`^${tool}$`) }) });
        const fold = (tool) => li(tool).locator(".lib-toolargs");
        const row = (tool, arg) => li(tool).locator(".lib-arg").filter({ has: page.locator(".lib-argname", { hasText: new RegExp(`^${arg}$`) }) });
        const sent = async (n) => { for (let i = 0; i < 100 && s.sent.length < n; i++) await page.waitForTimeout(20); assert.equal(s.sent.length, n, JSON.stringify(s.sent)); return s.sent[n - 1].slice(1); };
        const settled = () => page.waitForFunction((x) => document.querySelector("#status")?.textContent === x, w.saved);

        // folded: the names set, a bad one amber, no value anywhere
        assert.equal(await fold("search_web_pages").textContent(), "output_format");
        assert.equal(await fold("read_page").textContent(), "max_chars, width, session");
        assert.deepEqual(await fold("read_page").locator(".bad").allTextContents(), ["max_chars", "width"]);
        assert.equal(await fold("search_web_pages").getAttribute("aria-label"), w.head + " output_format");
        assert.ok((await fold("read_page").getAttribute("aria-label")).includes("width: " + w.gone), "a problem shown by colour alone");
        assert.equal(await fold("ping").isVisible(), false, "a fold on a tool with no arguments");
        // one with none set yet has its chevron all the time, not on hover alone
        await page.mouse.move(2, 2);
        const bare = await fold("list_sites").evaluate((b) => { const r = b.getBoundingClientRect(), a = getComputedStyle(b, "::after"); let o = +a.opacity; for (let x = b; x; x = x.parentElement) o *= +getComputedStyle(x).opacity; return { text: b.textContent, w: r.width, h: r.height, seen: getComputedStyle(b).visibility, drawn: a.content !== "none" && parseFloat(a.width) > 0, o }; });
        assert.ok(!bare.text && bare.w > 8 && bare.h > 8 && bare.seen === "visible" && bare.drawn && bare.o > .4, "no chevron on a tool with nothing set: " + JSON.stringify(bare));
        assert.equal(await list.locator(".lib-argbox:visible").count(), 0);
        assert.ok(!(await page.content()).includes(PRIVATE), "a default's value in the page while folded");

        // opening it moves neither the tool's name nor its switch
        const spot = () => li("search_web_pages").evaluate((x) => [".lib-toolname", ".lib-switch", ".lib-toolargs"].map((c) => { const r = x.querySelector(c).getBoundingClientRect(); return [Math.round(r.left), Math.round(r.top)]; }));
        const was = await spot();
        await fold("search_web_pages").click();
        assert.equal(await fold("search_web_pages").getAttribute("aria-expanded"), "true");
        assert.deepEqual(await spot(), was, "opening the fold moved the tool");
        assert.equal(await page.evaluate(() => document.querySelector("#modal").classList.contains("lib")), false, "the click opened the editor");
        assert.equal(await li("search_web_pages").locator(".lib-arghead").textContent(), w.head);
        assert.equal(await li("search_web_pages").locator(".lib-argpast").textContent(), w.past);
        assert.deepEqual(await li("search_web_pages").locator(".lib-argname").allTextContents(), tools[0].takes.args.map((a) => a.name));
        // the tool's own default is the hint and said to be that, else what
        // one looks like, else that none is set: never what reads as set
        const hint = (arg) => row("search_web_pages", arg).locator("input").getAttribute("placeholder");
        assert.deepEqual([await hint("query"), await hint("max_chars"), await hint("domains")], [w.unset, w.own + "8000", w.eg + '["a", "b"]']);

        // a menu for the few values one takes, sent as picked
        const pick = async (arg, name) => {
          await row("search_web_pages", arg).locator(".lib-argpick").click();
          await page.locator(".proto-menu .pm-item").filter({ has: page.locator(".pm-name", { hasText: new RegExp(`^${name}$`) }) }).click();
        };
        assert.equal(await row("search_web_pages", "output_format").locator(".lib-argpick").textContent(), "json");
        await row("search_web_pages", "output_format").locator(".lib-argpick").click();
        assert.deepEqual(await page.locator(".proto-menu .pm-name").allTextContents(), [w.own + "text", "text", "json"]);
        assert.equal(await page.locator(".proto-menu .pm-head").textContent(), "output_format");
        assert.equal(await page.locator(".proto-menu .pm-item.on .pm-name").textContent(), "json");
        await page.keyboard.press("Escape");
        await pick("include_raw", "true");
        assert.deepEqual(await sent(1), ["search_web_pages", "include_raw", "true"]);
        await settled();
        assert.equal(await fold("search_web_pages").textContent(), "include_raw, output_format");
        assert.equal(await row("search_web_pages", "include_raw").locator(".lib-argpick").textContent(), "true");
        await pick("output_format", w.own + "text");
        assert.deepEqual(await sent(2), ["search_web_pages", "output_format", ""]);
        await page.waitForFunction(() => document.querySelector("#view-library .lib-toolargs").textContent === "include_raw");
        assert.equal(await row("search_web_pages", "output_format").locator(".lib-argpick").textContent(), w.own + "text");

        // a field saves when it is left, with the type the tool takes
        const field = (arg) => row("search_web_pages", arg).locator("input");
        await field("language").fill("zh");
        await page.waitForTimeout(100);
        assert.equal(s.sent.length, 2, "sent while typing");
        await field("language").press("Enter");
        assert.deepEqual(await sent(3), ["search_web_pages", "language", '"zh"']);
        await field("language").fill("5"); // a string: the tool takes no number there
        await field("max_chars").click();
        assert.deepEqual(await sent(4), ["search_web_pages", "language", '"5"']);
        assert.equal(await field("language").inputValue(), "5");
        await field("max_chars").fill("500");
        await field("max_chars").press("Enter");
        assert.deepEqual(await sent(5), ["search_web_pages", "max_chars", "500"]);
        await field("domains").fill('["a.com"]');
        await field("domains").press("Enter");
        assert.deepEqual(await sent(6), ["search_web_pages", "domains", '["a.com"]']);
        // one of the wrong type is kept as typed and says so, until it fits
        await field("max_chars").fill("lots");
        await field("max_chars").press("Enter");
        assert.deepEqual(await sent(7), ["search_web_pages", "max_chars", '"lots"']);
        assert.equal(await row("search_web_pages", "max_chars").locator(".lib-argbad").textContent(), w.wrong);
        assert.deepEqual(await fold("search_web_pages").locator(".bad").allTextContents(), ["max_chars"]);
        await field("max_chars").fill("");
        await field("max_chars").press("Enter");
        assert.deepEqual(await sent(8), ["search_web_pages", "max_chars", ""]);
        assert.equal(await row("search_web_pages", "max_chars").locator(".lib-argbad").isVisible(), false);
        // Escape puts back what was there; leaving it unchanged sends nothing
        await field("language").fill("fr");
        await field("language").press("Escape");
        assert.equal(await field("language").inputValue(), "5");
        await field("language").click();
        await field("max_chars").click();
        await page.waitForTimeout(100);
        assert.equal(s.sent.length, 8, "sent with nothing changed");

        // the page drawn anew under the typing: the field, the caret and the
        // list's place stay, and nothing half-typed is sent
        await field("query").click();
        await field("query").pressSequentially("mag");
        await page.keyboard.press("ArrowLeft");
        await list.locator(".lib-toollist").evaluate((ul) => { ul.dataset.old = "1"; ul.scrollTop = 30; });
        await page.waitForTimeout(100);
        s.more = 1;
        await page.evaluate(() => window.dispatchEvent(new Event("focus")));
        await page.waitForFunction(() => !document.querySelector("#view-library .lib-toollist").dataset.old && document.querySelector('#view-library .lib-row[data-server="more6"]'));
        await page.waitForTimeout(100);
        assert.deepEqual(await page.evaluate(() => { const a = document.activeElement; return [a.value, a.selectionStart, a.getAttribute("aria-label")]; }), ["mag", 2, "query"]);
        assert.equal(await list.locator(".lib-toollist").evaluate((ul) => ul.scrollTop), 30);
        assert.equal(s.sent.length, 8, "a redraw sent what was half-typed");
        // refused, it says why and keeps the text, sent again when left again
        s.refuse = "the library can't be saved";
        await page.keyboard.press("Enter");
        assert.deepEqual(await sent(9), ["search_web_pages", "query", '"mag"']);
        await page.waitForFunction((x) => document.querySelector("#status")?.textContent.includes(x), s.refuse);
        assert.equal(await field("query").inputValue(), "mag");
        assert.ok(!(await fold("search_web_pages").textContent()).includes("query"), "shown as set though it was refused");
        s.refuse = "";
        await field("query").click();
        await field("query").press("Enter");
        await sent(10);
        await settled();

        // one the tool no longer has can only go
        await fold("read_page").click();
        assert.equal(await row("read_page", "width").locator(".lib-argbad").textContent(), w.gone);
        assert.equal(await row("read_page", "max_chars").locator(".lib-argbad").textContent(), w.wrong);
        assert.equal(await row("read_page", "width").locator("input").count(), 0);
        await row("read_page", "width").locator("button").click();
        assert.deepEqual(await sent(11), ["read_page", "width", ""]);
        assert.equal(await row("read_page", "width").count() && await row("read_page", "width").isVisible(), false);

        // it fits the window, no stripe down a side, no <select>
        const fit = await page.evaluate(() => {
          const v = document.querySelector("#view-library"), box = document.querySelector('.lib-tools[data-server="search1api"]').getBoundingClientRect();
          return { over: v.scrollWidth - v.clientWidth, right: box.right, w: innerWidth, in: Math.max(...[...document.querySelectorAll(".lib-tools .lib-argbox:not([hidden]), .lib-tools .lib-arg:not([hidden]) > *, .lib-tools .lib-toolargs")].map((x) => x.getBoundingClientRect().right)) };
        });
        assert.ok(fit.over <= 0 && fit.right <= fit.w && fit.in <= fit.right, "wider than the window: " + JSON.stringify(fit));
        assert.equal(await page.locator("#view-library select").count(), 0);
        await fold("search_web_pages").click();
        assert.equal(await li("search_web_pages").locator(".lib-argbox").isVisible(), false);
        assert.deepEqual(errors, []);
      });
      if (process.env.SHOTS) for (const theme of ["light", "dark"]) test(`${engine} ${lang} ${width} ${theme}: pictures`, async (t) => {
        const s = { defaults: start(), sent: [], more: -5, reads: 0, refuse: "", tall: width < 600 ? 1240 : 960 };
        const { page, list } = await open(t, engine, lang, width, theme, s);
        const shot = async (name) => { await page.mouse.move(2, 2); await page.waitForTimeout(400); await page.screenshot({ path: path.join(process.env.SHOTS, `${lang}-${width}-${theme}-${name}.png`) }); };
        await shot("folded");
        await list.locator(".lib-toolargs").first().click();
        await shot("open");
        await list.locator(".lib-argpick").first().click();
        await shot("menu");
        await page.keyboard.press("Escape");
        await list.locator(".lib-toolargs").first().click();
        await list.locator(".lib-toolargs").nth(1).click();
        await list.locator(".lib-toollist").evaluate((ul) => { ul.scrollTop = ul.scrollHeight; });
        await shot("problem");
      });
    }
  }
}
