// Run with Node's test runner and Playwright on the module path; see README.md.
// zty012x on X: the Sessions page's levels were hard to tell apart. A
// project's header was a session row's weight on the same ground, every
// line was as long as the one between two projects, and a session's
// subagents looked like it. The layout stays; the levels read as a grouped
// list's do:
// - a project's header is a section header: a ground of its own, its name
//   larger and bolder than a session's title;
// - the line between two projects goes across the list, in the list's own
//   colour; the line between two sessions of one starts at their titles;
// - an open project's last session has room under it before the next
//   project;
// - a session's subagents (Codex threads and Claude Code's subagents) sit
//   in a box sunk into the card, their titles smaller and quieter than the
//   session's, with room under the box before the next session.
// Nothing has a left-border accent, nothing is wider than the page. In
// every language, Chromium and WebKit, at 1100px (light) and 420px (dark);
// no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const at = (min) => new Date(Date.now() - min * 60e3).toISOString();
const sess = (agent, id, cwd, title, min, extra) => ({
  agent, id, cwd, title, start: at(min + 5), last: at(min), models: [], resume: `${agent} resume ${id}`,
  path: `/x/${id}.jsonl`, size: 4096, messages: 6, files: 1, deletable: true, transcript: true, ...extra,
});

const CODEX = [
  sess("codex", "x-1", "/work/app", "Lead the port", 5),
  sess("codex", "x-2", "/work/app", "Port the lexer", 6, { role: "subagent", parent_session: "x-1" }),
  sess("codex", "x-3", "/work/app", "Port the tokens", 7, { role: "subagent", parent_session: "x-1" }),
  sess("codex", "x-4", "/work/app", "Write the release notes", 40),
  sess("codex", "x-5", "/work/app", "Rename the config keys", 60),
  sess("codex", "x-6", "/work/site", "Fix the footer", 90),
  sess("codex", "x-7", "/work/site", "Add a dark theme", 120),
];
const CLAUDE = [
  sess("claude", "c-1", "/work/app", "Refactor the parser", 5, {
    subagents: [
      { id: "a1", title: "Inventory the parser's callers", kind: "Explore", start: at(9), last: at(8) },
      { id: "a2", title: "Check the docs", kind: "general-purpose", start: at(8), last: at(7) },
    ],
  }),
  sess("claude", "c-2", "/work/app", "Clean the cache", 50),
  sess("claude", "c-3", "/work/site", "Fix the footer", 90),
];

function serve(lang, theme) {
  const store = { claude: CLAUDE, codex: CODEX };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions/manage") {
      const agent = url.searchParams.get("agent") === "claude" ? "claude" : "codex";
      return json({
        agents: [
          { agent: "codex", count: CODEX.length, deletable: true, name: "Codex", icon: "codex" },
          { agent: "claude", count: CLAUDE.length, deletable: true, name: "Claude Code", icon: "claudecode-color" },
        ],
        agent, sessions: store[agent], terminal: false, trash: [], trashDir: "~/trash",
      });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(engine, lang, width, theme, agent, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", colorScheme: theme })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${agent}-hierarchy.png`), fullPage: true });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.addInitScript((a) => { localStorage.setItem("magpie.sessionsAgent", a); }, agent);
  await page.route("**/*", serve(lang, theme));
  await page.goto("http://magpie.test/?view=providers");
  await page.locator('#nav button[data-view="sessions"]').click();
  const view = page.locator("#view-sessions");
  await view.locator(".row.sm-sess").first().waitFor();
  // open the second project too, and the first session's subagents
  const folds = view.locator(".sm-folders > .sm-group > .row.sm-folder .fold");
  if ((await folds.nth(1).getAttribute("aria-expanded")) !== "true") await folds.nth(1).click();
  await view.locator(".sm-folders > .sm-group").nth(1).locator(".row.sm-sess").first().waitFor();
  await view.locator(".sm-subs-fold").first().click();
  await view.locator(".sm-subs-list").first().waitFor();
  await page.mouse.move(0, 0);
  return { page, view, errors };
}

// what the page draws, measured: every colour as the browser resolved it
// over what is under it
function measure() {
  const css = (e, p, pseudo) => getComputedStyle(e, pseudo)[p];
  const rect = (e) => e.getBoundingClientRect();
  // the colour an element shows: its own background, or the first one
  // under it that isn't transparent
  const ground = (e) => {
    for (let x = e; x; x = x.parentElement) {
      const c = css(x, "backgroundColor");
      if (c && c !== "transparent" && !/rgba\(.*,\s*0\)$/.test(c)) return c;
    }
    return "";
  };
  const groups = [...document.querySelectorAll("#view-sessions .sm-folders > .sm-group")];
  const list = document.querySelector("#view-sessions .sm-folders");
  const header = groups[0].querySelector(":scope > .row.sm-folder");
  const headerName = header.querySelector(".sm-fline .name, .name");
  const items = [...groups[0].querySelectorAll(":scope > .sm-item")];
  const title = items[0].querySelector(":scope > .row.sm-sess > .who > .name");
  // the line over a session that follows another: its own border-top, or
  // a ::before drawn as one
  const lineOver = (item) => {
    const own = parseFloat(css(item, "borderTopWidth")) || 0;
    if (own >= 1) return { left: rect(item).left, width: rect(item).width, color: css(item, "borderTopColor") };
    const b = getComputedStyle(item, "::before");
    if (b.content === "none" || !(parseFloat(b.borderTopWidth) >= 1)) return null;
    const left = rect(item).left + parseFloat(b.left || "0");
    return { left, width: rect(item).right - parseFloat(b.right || "0") - left, color: b.borderTopColor };
  };
  const between = lineOver(items[1]);
  const subs = groups[0].querySelector(".sm-subs-list");
  const kid = subs.querySelector(".row.sm-sess > .who > .name, .row.sm-sub-row .name");
  const holder = subs.closest(".sm-item");
  const after = holder.nextElementSibling;
  const second = groups[1];
  const lastOfFirst = groups[0].lastElementChild;
  return {
    headerSize: parseFloat(css(headerName, "fontSize")), titleSize: parseFloat(css(title, "fontSize")),
    headerWeight: parseInt(css(headerName, "fontWeight"), 10), titleWeight: parseInt(css(title, "fontWeight"), 10),
    headerGround: ground(header), rowGround: ground(items[0].querySelector(":scope > .row.sm-sess")), card: ground(list),
    titleLeft: rect(title).left, itemLeft: rect(items[1]).left, between,
    projects: { width: parseFloat(css(second, "borderTopWidth")), color: css(second, "borderTopColor"), left: rect(second).left, listLeft: rect(list).left + parseFloat(css(list, "borderLeftWidth")), span: rect(second).width, listInner: list.clientWidth },
    listLine: css(list, "borderTopColor"),
    projectRoom: rect(second).top - rect(lastOfFirst.querySelector(":scope > .row") || lastOfFirst).bottom,
    subsGround: ground(subs), kidSize: parseFloat(css(kid, "fontSize")), kidColor: css(kid, "color"), titleColor: css(title, "color"),
    kidWeight: parseInt(css(kid, "fontWeight"), 10),
    subsRoom: after ? rect(after).top - rect(subs).bottom : 99,
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const [width, theme] of [[1100, "light"], [420, "dark"]]) {
      for (const agent of lang === "en" ? ["codex", "claude"] : ["codex"]) {
        test(`${engine} ${lang} ${width} ${theme} ${agent}: a project reads as a section, its sessions under it, their subagents under them`, async (t) => {
          const { page, errors } = await open(engine, lang, width, theme, agent, t);
          const m = await page.evaluate(measure);
          const say = JSON.stringify(m);

          // the project's header is a section header
          assert(m.headerSize > m.titleSize, `a project's name is larger than a session's title: ${say}`);
          assert(m.headerWeight > m.titleWeight, `a project's name is bolder than a session's title: ${say}`);
          assert.notEqual(m.headerGround, m.rowGround, `a project's header has a ground of its own: ${say}`);

          // two sessions of one project: a line from the titles on
          assert(m.between, `two sessions are parted by a line: ${say}`);
          assert(Math.abs(m.between.left - m.titleLeft) <= 2, `the line between two sessions starts at their titles: ${say}`);
          assert(m.between.left > m.itemLeft + 8, `the line between two sessions is set in: ${say}`);

          // two projects: a line across the list, in the list's own colour
          assert(m.projects.width >= 1, `two projects are parted by a line: ${say}`);
          assert.equal(m.projects.color, m.listLine, `the line between two projects is the list's own: ${say}`);
          assert(Math.abs(m.projects.left - m.projects.listLeft) <= 1 && m.projects.span >= m.projects.listInner - 1, `the line between two projects goes across the list: ${say}`);
          assert(m.projectRoom >= 4, `an open project's last session has room under it: ${say}`);

          // the subagents are quieter than their session
          assert.notEqual(m.subsGround, m.card, `the subagents' box is sunk into the card: ${say}`);
          assert(m.kidSize < m.titleSize, `a subagent's title is smaller than its session's: ${say}`);
          assert(m.kidWeight < m.titleWeight, `a subagent's title is lighter than its session's: ${say}`);
          assert.notEqual(m.kidColor, m.titleColor, `a subagent's title is in the second ink: ${say}`);
          assert(m.subsRoom >= 8, `the subagents' box has room under it before the next session: ${say}`);

          const border = await page.evaluate(() => [...document.querySelectorAll("#view-sessions, #view-sessions *")]
            .filter((e) => parseFloat(getComputedStyle(e).borderLeftWidth) > 1 && getComputedStyle(e).borderLeftColor !== getComputedStyle(e).borderRightColor).map((e) => e.className));
          assert.deepEqual(border, [], "no left-border accent");
          assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), "the page doesn't scroll sideways");
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
