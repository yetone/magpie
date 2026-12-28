// Run with Node's test runner and Playwright on the module path; see README.md.
// The Sessions page's agents on an unfolded Galaxy Fold7 (jimlee0824v2 on X):
// a phone's or a tablet's web page puts the search on a line of its own, as
// wide as the page, and the fit took that whole line for room the search
// could give the tabs. It moved the search up beside them instead: the tabs
// were left a box that showed "1314" and half an icon, and with the trash
// open they scrolled over a thick bar. At every width the tabs are all there
// or the menu stands in for them, and nothing in the head is cut or drawn
// over. The web page under a finger and under a mouse, and the app's window;
// Chromium and WebKit, no backend. MAGPIE_ASSETS runs it on older assets.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPage } = require("./reader.cjs");
const { loopNoticeCounts } = require("./page-loops.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const tab = ([agent, name, icon, count]) => ({ agent, name, icon, count, deletable: true });
const ALL = [
  ["claude", "Claude Code", "claudecode-color", 1184], ["codex", "Codex", "codex-color", 1081], ["opencode", "OpenCode", "opencode", 926],
  ["hermes", "Hermes", "hermes", 813], ["openclaw", "OpenClaw", "openclaw", 702], ["qodercn", "Qoder CN", "qoder", 426],
  ["pi", "Pi", "pi", 189], ["zcode", "ZCode", "zcode", 110], ["grokbuild", "Grok Build", "xai", 103],
].map(tab);
// the reporter's: 1314 in all, Alma's 1184, Codex's 81
const FOLD = [
  ["alma", "Alma", "alma", 1184], ["codex", "Codex", "codex-color", 81], ["claude", "Claude Code", "claudecode-color", 27],
  ["opencode", "OpenCode", "opencode", 12], ["hermes", "Hermes", "hermes", 7], ["grokbuild", "Grok Build", "xai", 3],
].map(tab);
const WIDTHS = [360, 420, 421, 480, 560, 600, 640, 673, 720, 760, 768, 820, 900, 980, 1024, 1025, 1100];
const PAGES = [
  { name: "the web page under a finger", web: true, touch: true },
  { name: "the web page under a mouse", web: true, touch: false },
  { name: "the app's window", web: false, touch: false },
];

const serve = (lang, web, agents) => async (route) => {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: !web } });
  if (url.pathname === "/api/sessions/manage") {
    const agent = url.searchParams.get("agent") || agents[0].agent;
    const sessions = Array.from({ length: 4 }, (_, i) => ({
      agent: agent === "*" ? agents[i % agents.length].agent : agent, id: `${agent}-${i}`, cwd: "/work/app", title: `Session ${i + 1}`,
      start: new Date(Date.now() - (i + 2) * 60e3).toISOString(), last: new Date(Date.now() - (i + 1) * 60e3).toISOString(),
      models: [], messages: 6, files: 1, size: 4096, deletable: true, resume: `${agent} --resume ${agent}-${i}`,
    }));
    const trash = Array.from({ length: 12 }, (_, i) => ({ id: "t" + i, agent: agents[0].agent, title: `Thrown away ${i + 1}`, cwd: "/work/app",
      deleted: new Date(Date.now() - i * 3600e3).toISOString(), size: 4096, files: 1 }));
    return json({ agents, agent, sessions, trash, reads: { asked: true } });
  }
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  const body = await fs.readFile(file).catch(() => null);
  return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
};

const launch = (engine) => engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium", ignoreDefaultArgs: ["--hide-scrollbars"] });

async function sessions(browser, engine, lang, { web, touch }, agents) {
  const context = await browser.newContext({ viewport: { width: 1100, height: 760 }, hasTouch: touch, isMobile: touch && engine === "chromium", reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  // WebKit's "ResizeObserver loop" is one of them: the head's size is
  // watched, and its fit makes it taller, a frame later
  loopNoticeCounts(page);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, web, agents));
  await page.goto("http://magpie.test/");
  await openPage(page, "sessions");
  await page.waitForFunction(() => document.querySelector("#view-sessions .row.sm-sess") && !document.querySelector("#view-sessions .skeleton"));
  return { context, page, errors };
}

// a browser that stops drawing fails here, by name, instead of holding the
// run for good: a frame waited for in the page has no timeout of its own
const within = (what, work) => {
  let timer;
  const late = new Promise((_, no) => { timer = setTimeout(() => no(new Error(`${what}: nothing in a minute`)), 60000); });
  return Promise.race([work, late]).finally(() => clearTimeout(timer));
};

const at = async (page, width) => {
  await within(`${width}px`, page.setViewportSize({ width, height: 760 }));
  await within(`frames at ${width}px`, page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(r)))))));
};

// what the head shows: the tabs or the menu, and every control's box
const look = (page) => page.evaluate(() => {
  const head = document.querySelector("#view-sessions .sm-head");
  const shown = (e) => !!e && !e.hidden && e.getClientRects().length > 0;
  const box = (e) => { const b = e.getBoundingClientRect(); return { name: e.className, left: b.left, right: b.right, top: b.top, bottom: b.bottom }; };
  const tabs = head.querySelector(".sm-agents"), pick = head.querySelector(".sm-agent-pick");
  const cs = getComputedStyle(tabs), px = (v) => parseFloat(v) || 0;
  const cut = (e) => e.scrollWidth > e.clientWidth + 1;
  return {
    tabs: shown(tabs), pick: shown(pick), view: box(document.querySelector("#view-sessions")),
    names: shown(tabs) ? [...tabs.querySelectorAll(".opt")].map(box) : [],
    strip: shown(tabs) ? { ...box(tabs), over: tabs.scrollWidth - tabs.clientWidth, bar: tabs.offsetHeight - tabs.clientHeight - px(cs.borderTopWidth) - px(cs.borderBottomWidth) } : null,
    menu: shown(pick) ? { ...box(pick), cut: cut(pick) || [...pick.querySelectorAll("span, em")].some(cut) } : null,
    controls: [tabs, pick, ...head.querySelectorAll(":scope > :not(.sm-switch)")].filter(shown).map(box),
    sideways: document.scrollingElement.scrollWidth - innerWidth,
  };
});

const whole = (s, width, where) => {
  const said = `${where}: ${JSON.stringify(s)}`;
  assert.notEqual(s.tabs, s.pick, `the tabs or the menu, one of them, ${said}`);
  if (s.tabs) {
    assert(s.strip.over <= 0, `the tabs are all there, ${said}`);
    assert(s.names.every((b) => b.left >= s.strip.left - 0.5 && b.right <= s.strip.right + 0.5), `each in the strip, ${said}`);
    assert.equal(s.strip.bar, 0, `no scrollbar under them, ${said}`);
  } else assert(!s.menu.cut, `the menu says its agent and count whole, ${said}`);
  for (const [i, a] of s.controls.entries()) {
    if (/sm-filter/.test(a.name)) assert(a.right - a.left >= 60, `the search is wide enough to type in, ${said}`);
    assert(a.right - a.left > 0 && a.left >= s.view.left - 0.5 && a.right <= width + 0.5, `${a.name} is on the page, ${said}`);
    for (const b of s.controls.slice(i + 1)) assert(a.right <= b.left + 0.5 || b.right <= a.left + 0.5 || a.bottom <= b.top + 0.5 || b.bottom <= a.top + 0.5, `${a.name} is not over ${b.name}, ${said}`);
  }
  assert(s.sideways <= 0, `the page doesn't go sideways, ${said}`);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "de"]) {
    test(`${engine} ${lang}: the Sessions head shows its agents whole at every width`, async (t) => {
      const browser = await launch(engine);
      t.after(() => browser.close());
      const seen = {}, red = [];
      // nine agents, the reporter's six, and four: how much too wide the
      // tabs were decided at which widths the search went beside them
      for (const kind of PAGES) for (const agents of [ALL, FOLD, ALL.slice(0, 4)]) {
        const many = agents.length;
        const { context, page, errors } = await sessions(browser, engine, lang, kind, agents);
        for (const trash of [false, true]) {
          if (trash) await page.locator("#view-sessions .sm-trash-btn").click();
          for (const width of WIDTHS) {
            await at(page, width);
            const s = await look(page), where = `${kind.name}, ${many} agents, ${width}px, trash ${trash ? "on" : "off"}`;
            seen[where] = s;
            try {
              whole(s, width, where);
              // the trash never trades the tabs for the menu under the pointer
              if (trash) assert.equal(s.tabs, seen[where.replace("trash on", "trash off")].tabs, `${where}: the same as with the trash closed`);
            } catch (e) { red.push(e.message); }
            if (process.env.ARTIFACT_DIR && lang === "zh-TW" && agents === FOLD && [673, 768, 980].includes(width)) {
              await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
              await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${kind.web ? kind.touch ? "touch" : "mouse" : "app"}-${width}-trash-${trash ? "on" : "off"}.png`) });
            }
          }
        }
        assert.deepEqual(errors, []);
        await within("closing the page", context.close());
      }
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await fs.writeFile(path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}.json`), JSON.stringify(seen));
      }
      assert.deepEqual(red.map((m) => m.slice(0, 300)), []);
    });
  }

  // The head settles: it is watched for its size and changes it, so at each
  // width what it shows is one thing, frame after frame, and dragging the
  // window's edge over the place where it trades the tabs for the menu, or
  // one line for two, trades them once, at the same width either way.
  test(`${engine}: the Sessions head settles at every width`, async (t) => {
    const browser = await launch(engine);
    t.after(() => browser.close());
    const red = [], swept = {};
    for (const kind of PAGES) for (const agents of [ALL, FOLD, ALL.slice(0, 4)]) {
      const { context, page, errors } = await sessions(browser, engine, "zh-TW", kind, agents);
      const where = `${kind.name}, ${agents.length} agents`;
      // what it shows at a width, once it holds still: five frames after
      // the three a resize and its fit take
      const shows = async (width) => {
        await within(`${where}, ${width}px`, page.setViewportSize({ width, height: 760 }));
        const frames = await within(`${where}, frames at ${width}px`, page.evaluate(() => new Promise((done) => {
          const out = [];
          const next = () => {
            const head = document.querySelector("#view-sessions .sm-head"), tabs = head.querySelector(".sm-agents");
            out.push(`${tabs.hidden ? "menu" : tabs.classList.contains("bare") ? "bare tabs" : "tabs"} ${Math.round(head.getBoundingClientRect().height)}px`);
            if (out.length < 8) requestAnimationFrame(next); else done(out);
          };
          requestAnimationFrame(next);
        })));
        const still = new Set(frames.slice(3));
        if (still.size > 1) red.push(`${where}, ${width}px: it doesn't settle: ${frames.join(", ")}`);
        return frames.at(-1);
      };
      const at = {};
      for (let w = 360; w <= 1100; w += 20) at[w] = await shows(w);
      for (let w = 360; w < 1100; w += 20) {
        if (at[w] === at[w + 20]) continue;
        const up = {}, down = {};
        for (let x = w; x <= w + 20; x++) up[x] = await shows(x);
        for (let x = w + 20; x >= w; x--) down[x] = await shows(x);
        const runs = Object.values(up).filter((v, i, all) => v !== all[i - 1]);
        swept[`${where}, ${w} to ${w + 20}`] = runs;
        if (new Set(runs).size !== runs.length) red.push(`${where}, ${w} to ${w + 20}px: it goes back and forth: ${runs.join(", ")}`);
        for (const x in up) if (up[x] !== down[x]) red.push(`${where}, ${x}px: ${up[x]} on the way up, ${down[x]} on the way down`);
      }
      assert.deepEqual(errors, []);
      await within("closing the page", context.close());
    }
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await fs.writeFile(path.join(process.env.ARTIFACT_DIR, `${engine}-settles.json`), JSON.stringify(swept, null, 1));
    }
    assert(Object.keys(swept).length > 3, `it trades somewhere, or nothing was tried: ${JSON.stringify(swept)}`);
    assert.deepEqual(red, []);
  });

  // two agents' tabs fit beside the head's buttons on the same screen: the
  // menu is for the ones that don't
  test(`${engine}: a few agents keep their tabs on an unfolded phone`, async (t) => {
    const browser = await launch(engine);
    t.after(() => browser.close());
    const { page } = await sessions(browser, engine, "zh-TW", PAGES[0], ALL.slice(0, 2));
    for (const width of [673, 768]) {
      await at(page, width);
      const s = await look(page);
      whole(s, width, `${width}px`);
      assert(s.tabs, `${width}px: the tabs, not the menu`);
    }
  });
}
