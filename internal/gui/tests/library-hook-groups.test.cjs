// Run with Node's test runner and Playwright on the module path; see README.md.
// normalcoder_ on X: the Library's Hooks had grown into one long list. With
// hooks of more than one event, they are grouped under a heading per event,
// each heading the event's own words, in the order a turn meets them: a
// session starts, a prompt is sent, before a tool runs, after it runs, the
// turn ends; then each agent's own events (Claude Code · Notification). In
// a group the hooks keep the list's order (by name), and a row says only
// what its event is narrowed to (File edits), nothing when it isn't. Hooks
// that all share one event are one list as before, each saying its event.
// Select works across the groups: the bar's All picks every hook, a
// shift-click picks the rows in between in the order shown, and the Tab
// key walks the rows in that order too. No two cards touch, and nothing
// scrolls sideways, at 1180 and 420 wide; every language, Chromium and
// WebKit. MAGPIE_ASSETS runs it on older assets to see it fail; BROWSER,
// LANGS and WIDTHS narrow a run, and ARTIFACT_DIR keeps a screenshot of each.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");
const { cardsTouching } = require("./card-cramp.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1180, 420];
const HOME = "/Users/norm";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const hk = (name, event, matcher, command, agents) => ({ name, event, matcher, command, agents });
const HOOK_AGENTS = [
  { id: "claude", file: `${HOME}/.claude/settings.json`, events: ["PreToolUse", "PostToolUse", "Notification", "Stop", "SessionStart"] },
  { id: "codex", file: `${HOME}/.codex/hooks.json`, events: ["PreToolUse", "PostToolUse", "Stop", "SessionStart"] },
];
// names in an order that is not the lifecycle's, so the groups can't
// come out right by the old sort
const GROUPED = [
  hk("bark", "turn-end", "", "curl -s https://api.day.app/KEY/done", ["codex"]),
  hk("alert", "claude:Notification", "permission_prompt", "say asked", ["claude"]),
  hk("fmt", "after-tool", "edit", "prettier -w .", ["claude"]),
  hk("audit", "after-tool", "", "echo ran >> ~/tools.log", ["claude", "codex"]),
  hk("context", "session-start", "", "cat AGENTS.md", ["claude"]),
  hk("chime", "turn-end", "", "afplay /System/Library/Sounds/Glass.aiff", ["claude"]),
];
const ONE = [GROUPED[0], GROUPED[5]];
const lib = (hooks) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers: [], skills: [], foundServers: [], projects: [], foundSkills: [], problems: [],
  hooks, hookAgents: HOOK_AGENTS,
});

let I18N;
function tr(lang, key) {
  if (lang === "en") return key;
  assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
  return I18N[lang][key];
}

function server(lang, hooks) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(hooks));
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST") return json({ ...lib(hooks), result: { changed: [] } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  const v = document.querySelector("#view-library");
  if (v.scrollWidth > v.clientWidth + 1) over.push("library " + v.scrollWidth + ">" + v.clientWidth);
  for (const e of document.querySelectorAll("#view-library .lib-hookhead > *, #view-library .lib-hookgroup, #view-library .lib-hookgroup > *, #view-library .lib-hook, #view-library .lib-pickbar")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

// what the tab shows, top to bottom: a heading's words, or a hook's name
// and its event line
const drawn = (page) => page.evaluate(() => [...document.querySelectorAll("#view-library .lib-hookgroup, #view-library .lib-hook")].map((e) =>
  e.classList.contains("lib-hookgroup") ? "# " + e.textContent.trim()
    : e.querySelector(".name").firstChild.textContent.trim() + (e.querySelector(".lib-hookev") ? " — " + e.querySelector(".lib-hookev").textContent.trim() : "")));

async function open(browser, lang, width, hooks, errors) {
  const ctx = await browser.newContext({ viewport: { width, height: 1400 }, reducedMotion: "reduce" });
  await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "hooks"); } catch {} });
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, hooks));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  await page.locator("#view-library .lib-hook").first().waitFor();
  await page.evaluate(() => document.fonts.ready);
  return { ctx, page };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Library's hooks grouped by when they run", async (t) => {
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) {
      for (const width of WIDTHS) {
        await t.test(`${lang} ${width}px`, async () => {
          const w = (k) => tr(lang, k);
          const errors = [];
          const { ctx, page } = await open(browser, lang, width, GROUPED, errors);
          const v = page.locator("#view-library");

          // a heading per event, the lifecycle's order, then Claude Code's own
          assert.deepEqual(await drawn(page), [
            "# " + w("When a session starts"), "context",
            "# " + w("After a tool runs"), "audit", "fmt — " + w("File edits"),
            "# " + w("When a turn ends"), "bark", "chime",
            "# Claude Code · Notification", "alert — permission_prompt",
          ]);
          if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `hook-groups-${engine}-${lang}-${width}.png`), fullPage: true });
          // each group is a card of its own, and no two touch
          assert.equal(await v.locator(".lib-list:has(> .lib-hook)").count(), 4);
          const cramp = await page.evaluate(`(${cardsTouching.toString()})(document.querySelector("#view-library"))`);
          assert.deepEqual(cramp.out, [], "cards touch");
          assert.deepEqual(await sideways(page), [], "sideways scroll with the groups");

          // Tab walks the rows' chips in the order they are shown
          const firstChip = v.locator(".lib-hook").first().locator(".lib-ag").first();
          await firstChip.focus();
          const seen = [];
          for (let i = 0; i < 40 && seen.length < 6; i++) {
            const name = await page.evaluate(() => document.activeElement?.closest(".lib-hook")?.querySelector(".name")?.firstChild?.textContent.trim() || "");
            if (name && seen[seen.length - 1] !== name) seen.push(name);
            // WebKit, as Safari, steps onto buttons with Option-Tab
            await page.keyboard.press(engine === "webkit" ? "Alt+Tab" : "Tab");
          }
          assert.deepEqual(seen, ["context", "audit", "fmt", "bark", "chime", "alert"], "Tab's order");

          // Select across the groups
          await v.locator(".lib-hookhead .lib-select").click();
          await v.locator(".lib-pickbar").waitFor();
          const row = (name) => v.locator(".lib-hook").filter({ has: page.locator(".name", { hasText: new RegExp("^" + name + "$") }) });
          await row("fmt").locator(".lib-pickbox").click();
          await row("chime").locator(".lib-pickbox").click({ modifiers: ["Shift"] });
          const picked = () => page.evaluate(() => [...document.querySelectorAll("#view-library .lib-hook.picked .name")].map((e) => e.firstChild.textContent.trim()));
          assert.deepEqual(await picked(), ["fmt", "bark", "chime"], "a shift-click across groups");
          await v.locator(".lib-pickall input").click();
          assert.deepEqual((await picked()).sort(), GROUPED.map((h) => h.name).sort(), "All picks every group's");
          assert.equal(await v.locator(".lib-hookgroup").count(), 4, "picking keeps the groups");
          assert.deepEqual(await sideways(page), [], "sideways scroll while picking");
          await ctx.close();

          // hooks of one event: one list, each saying its event, no heading
          const one = await open(browser, lang, width, ONE, errors);
          assert.deepEqual(await drawn(one.page), ["bark — " + w("When a turn ends"), "chime — " + w("When a turn ends")]);
          assert.equal(await one.page.locator("#view-library .lib-list:has(> .lib-hook)").count(), 1);
          await one.ctx.close();
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
