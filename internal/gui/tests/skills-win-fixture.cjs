// A Windows user's Library › Skills (YujunT46308 on X): a GitHub group of
// one kept in ~/.agents/skills, and On this computer's 34, 13 of them in
// ~/.agents/skills, some from another folder, some kept in the library,
// with and without tags, long English descriptions and none. Paths as
// magpie on Windows sends them: backslashes under C:\Users\yeton.
const fs = require("node:fs/promises");
const path = require("node:path");

const assets = path.resolve(__dirname, "../assets");
const HOME = "C:\\Users\\yeton";
const P = (...xs) => HOME + "\\" + xs.join("\\");
const agent = (id, name, icon) => ({ id, name, icon, skills: P("." + id, "skills"), mcp: P("." + id, "mcp.json") });
const AGENTS = [agent("claude", "Claude Code", "claudecode-color"), agent("codex", "Codex", "openai"), agent("gemini", "Gemini CLI", "geminicli-color"), agent("opencode", "OpenCode", "opencode"), agent("cursor", "Cursor", "cursor")];
const LONG = "Simplifies code for clarity and maintainability while preserving exact behavior. Use when refactoring, reviewing a diff, or when asked to make code easier to read, without changing what it does.";
const MID = "Write and run Playwright tests against a local web app, read the traces and fix flaky selectors.";
const ZH = "用中文写周报：读本周提交和议题，按项目整理成三段。";
const shared = (name, description, extra = {}) => ({ name, description, kind: "folder", source: P(".agents", "skills", name), shared: P(".agents", "skills", name), always: ["codex", "opencode"], agents: ["claude"], ...extra });
const ego = (name, description, extra = {}) => ({ name, description, kind: "folder", source: P(".local", "share", "ego", "ego-skills", name), agents: ["claude", "codex"], ...extra });
const kept = (name, description, extra = {}) => ({ name, description, kind: "", agents: ["claude"], ...extra });

function skills() {
  return [
    { name: "citadel", description: LONG, kind: "github", source: "https://github.com/SethGammon/Citadel/tree/main/skills/citadel", agents: ["claude"], always: ["codex", "opencode"], shared: P(".agents", "skills", "citadel") },
    shared("code-simplification", LONG), shared("brainstorming", MID), shared("debugging", "", { agents: ["claude", "gemini"] }), shared("frontend-design", LONG, { manual: true }),
    shared("git-workflow", MID), shared("incremental-implementation", LONG), shared("planning", ZH), shared("security-review", LONG),
    shared("shipping", ""), shared("spec-driven", MID, { frontmatterError: "yaml" }), shared("tdd", LONG), shared("using-agent-skills", ZH), shared("writing-docs", MID),
    ego("ego-memory", LONG), ego("ego-recall", "", { agents: ["gemini", "cursor"] }), ego("ego-diary", ZH), ego("ego-voice", MID, { manual: true }), ego("ego-sync", LONG), ego("ego-tasks", MID),
    kept("pdf", LONG), kept("pptx", "", { agents: ["opencode"] }), kept("docx", MID), kept("xlsx", ZH), kept("weekly-report", ZH, { manual: true }), kept("translate", LONG),
    kept("web-perf", MID), kept("yt-dlp", ""), kept("weather", "Get the weather."), kept("image-gen", LONG), kept("find-skills", MID),
    kept("emoji", ""), kept("commit", LONG), kept("work-report", ZH),
  ];
}
// what a check found in their files: a tag on the row
const CHECK = { "code-simplification": { warns: 1, kinds: ["telemetry"] }, "ego-sync": { warns: 2, kinds: ["telemetry", "network"] }, pdf: { warns: 1, kinds: ["hidden"] } };

// opts.profiles: Hermes with two profiles, one chip on every row, and
// WorkBuddy gone from this computer, which only weekly-report still names
const PROFILES = ["hermes", "hermes#coder", "hermes#work"].map((id) => agent(id, id.replace("#", " · "), "hermes"));
const GONE = { ...agent("workbuddy", "WorkBuddy", "workbuddy"), gone: true };
const lib = (opts = {}) => ({
  dir: P(".config", "magpie", "library"), backups: P(".config", "magpie", "backups"), home: HOME,
  agents: opts.profiles ? [...AGENTS, ...PROFILES, GONE] : AGENTS, instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], problems: [], hooks: [],
  skills: opts.profiles ? skills().map((s) => s.name === "weekly-report" ? { ...s, agents: [...s.agents, "workbuddy"] } : s) : skills(),
  foundSkills: [{ name: "lark-docs", description: LONG, agents: ["codex"] }, { name: "notes", description: "", agents: ["claude", "gemini"], link: P("notes", "skills", "notes") }],
  sameNameSkills: [{ name: "code-simplification", description: LONG, path: P(".claude", "skills", "code-simplification"), agents: ["claude"] }],
});
const NATIVE = [{ agent: "codex", agentName: "Codex", name: "computer-use", version: "1.2.0", scope: "user", dir: P(".codex", "plugins", "computer-use"), parts: [{ kind: "skill", name: "computer-use", detail: "Operate the desktop: screenshots, clicks and typing in any app." }] }];

// claude and codex set up on the Agents page, the rest not: those wait
// behind +n on a row that hasn't them
const field = (value) => ({ key: "model", label: "model", value, options: value ? [{ value, label: value, icon: "generic" }] : [] });
const STATE_AGENTS = AGENTS.map((a, i) => ({ id: a.id, name: a.name, path: a.mcp, icon: a.icon, wired: i < 2, fields: [field(i < 2 ? "m-" + a.id : "")] }));

function serve(lang, opts = {}) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: opts.chosen ? STATE_AGENTS : [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(opts));
    if (url.pathname === "/api/library/native") return json(NATIVE);
    if (url.pathname === "/api/library/check/skills") return json(url.searchParams.get("name") ? {} : CHECK);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the Skills tab's part k ("library", "found"…) opened by its segment, and
// what it draws there
async function part(page, k) {
  await page.locator(`#view-library .lib-skillparts .opt[data-seg="${k}"]`).click();
  if (k === "found") await page.waitForFunction(() => document.querySelector("#view-library .lib-nativebox .lib-native") && document.querySelector("#view-library .lib-samename"));
  else if (k === "library") await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-vl > .row.lib-skill").length >= 30);
}

// open the page as a Windows user would: navigator.platform "Win32", on
// the Skills tab's library part (the list); its agents' own skills are
// the In your agents part, part(page, "found")
async function open(browser, lang, width, opts = {}, height = 4200) {
  const ctx = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
  await ctx.addInitScript(() => {
    try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {}
    Object.defineProperty(Navigator.prototype, "platform", { get: () => "Win32" });
  });
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, opts));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-vl > .row.lib-skill").length >= 30);
  // the agents' own and the skills by a library skill's name: In your agents
  await page.locator('#view-library .lib-skillparts .opt[data-seg="found"]').waitFor();
  // the check's tags come after the rows
  await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-scantag").length >= 3).catch(() => {});
  return { ctx, page, errors };
}

module.exports = { HOME, P, serve, open, part };
