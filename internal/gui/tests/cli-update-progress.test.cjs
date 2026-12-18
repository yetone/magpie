// Run with Node's test runner and Playwright on the module path; see README.md.
// An agent's CLI while it updates (pota on Discord: "更新中…" sat there for
// minutes with nothing else): after the pill, for how long and the last
// line the command printed, or the command until it prints one, asked
// from /api/agents/cli/running each second; the row keeps its height and
// its line, the name is never cut, and nothing of it is left once the
// update ends. A failed one keeps everything it printed behind the status
// line's Details, one Details for an Update all. Every language, both
// engines, narrow widths. No backend: the API is faked here, and nothing is
// ever installed.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = ["model-a", "model-b"].map((m) => ({ value: m, label: m }));
const agent = (id, name) => ({
  id, name, path: "/test/" + id, fields: [
    { key: "model", label: "model", value: "model-a", options: models },
  ],
});
const state = { agents: [agent("codex", "Codex"), agent("gemini", "Gemini CLI"), agent("pi", "Pi")], profiles: [] };
const CLIS = {
  codex: { version: "0.155.1", latest: "0.159.0", via: "pnpm", command: "pnpm add -g @openai/codex", update: true },
  gemini: { version: "0.60.0", latest: "0.61.0", via: "npm", command: "npm install -g --prefix /x @google/gemini-cli@latest", update: true },
  pi: { version: "1.0.0", latest: "1.0.0", via: "npm", command: "npm install -g @earendil/pi@latest" },
};
// what a failed npm printed, longer than a status line holds
const OUTPUT = Array.from({ length: 30 }, (_, i) => `npm http fetch GET 200 https://registry.npmjs.org/pkg-${i} ${i}ms`).join("\n")
  + "\nnpm error code EACCES\nnpm error path /x/lib/node_modules/@google/gemini-cli\nnpm error errno -13";

const WORDS = {
  en: { updating: "Updating…", details: "Details", one: "Gemini CLI's update didn't finish", many: "2 updates didn't finish" },
  zh: { updating: "更新中…", details: "详情", one: "Gemini CLI 的更新没有完成", many: "2 个更新没有完成" },
  "zh-TW": { updating: "更新中…", details: "詳情", one: "Gemini CLI 的更新沒有完成", many: "2 個更新沒有完成" },
  ja: { updating: "アップデート中…", details: "詳細", one: "Gemini CLI の更新は完了しませんでした", many: "2 件の更新は完了しませんでした" },
  de: { updating: "Wird aktualisiert…", details: "Details", one: "Das Update von Gemini CLI wurde nicht abgeschlossen", many: "2 Updates wurden nicht abgeschlossen" },
  ko: { updating: "업데이트하는 중…", details: "자세히", one: "Gemini CLI 업데이트를 끝내지 못했어요", many: "업데이트 2개를 끝내지 못했어요" },
};

// the fake server: runs is what /api/agents/cli/running answers, and an
// update's POST waits until the test lets it end
function server(lang, ctl, web) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { ...state, settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/agents/cli" && req.method() === "GET") return route.fulfill({ json: { agents: CLIS, pending: false } });
    if (url.pathname === "/api/agents/cli/running") { ctl.asked++; return route.fulfill({ json: ctl.runs }); }
    if (url.pathname.startsWith("/api/agents/cli/") && req.method() === "POST") {
      const id = url.pathname.split("/").pop();
      await new Promise((go) => ctl.end[id] = go);
      delete ctl.runs[id];
      if (ctl.fail.has(id)) return route.fulfill({ status: 400, json: { error: `${CLIS[id].command}: npm error errno -13`, code: "update_failed", command: CLIS[id].command, output: OUTPUT } });
      return route.fulfill({ json: { ...CLIS[id], version: CLIS[id].latest, update: false } });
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

const row = (id) => `#agents .row.agent[data-id="${id}"]`;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an agent's CLI while it updates", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const open = async (lang, ctl, { width = 980, web = true } = {}) => {
      const page = await (await browser.newContext({ viewport: { width, height: 560 } })).newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, ctl, web));
      await page.goto("http://magpie.test/");
      await page.locator(`${row("codex")} .ag-up`).waitFor();
      return page;
    };
    const control = () => ({ runs: {}, end: {}, fail: new Set(), asked: 0 });
    // the row's height and whether its name, pill and line are on one line,
    // the name uncut
    const look = (page, id) => page.evaluate(([r, other]) => {
      const q = (s) => document.querySelector(r + " " + s);
      const mid = (e) => { const b = e.getBoundingClientRect(); return b.top + b.height / 2; };
      const shown = (e) => !!e && e.getBoundingClientRect().width > 0 && getComputedStyle(e).display !== "none";
      const name = q(".name"), log = q(".ag-log"), up = q(".ag-up");
      const on = [name, up, shown(log) && log].filter(Boolean).map(mid);
      return {
        h: document.querySelector(r).getBoundingClientRect().height, other: document.querySelector(other).getBoundingClientRect().height,
        line: Math.max(...on) - Math.min(...on), cut: name.scrollWidth > name.clientWidth + 1,
        log: shown(log) ? log.textContent : null, t: q(".ag-t")?.textContent ?? null,
        over: log && shown(log) ? log.getBoundingClientRect().right - q(".ag-cli").getBoundingClientRect().right : 0,
      };
    }, [row(id), row("pi")]);
    const busyUntil = async (page, ctl, id, fn) => {
      await page.locator(`${row(id)} .ag-up`).click();
      await page.locator(`${row(id)} .ag-up.busy`).waitFor();
      await fn();
    };

    for (const lang of Object.keys(WORDS)) {
      const w = WORDS[lang];
      await t.test(lang + ": what runs, for how long, then its last line", async () => {
        const ctl = control();
        const page = await open(lang, ctl);
        // idle: none of it
        assert.equal(await page.locator(".ag-log, .ag-t").count(), 0);
        await busyUntil(page, ctl, "codex", async () => {
          // before the backend says it runs: the pill alone, as before
          assert.equal(await page.locator(`${row("codex")} .ag-up`).textContent(), w.updating);
          ctl.runs.codex = { command: "pnpm add -g @openai/codex", elapsed: 42000 };
          await page.locator(`${row("codex")} .ag-log`).waitFor();
          let l = await look(page, "codex");
          assert.equal(l.log, "0:42 · pnpm add -g @openai/codex", "the command, until it prints");
          assert.equal(l.t, "0:42");
          // the pill as it was: its width is the line's room
          assert.equal(await page.locator(`${row("codex")} .ag-up`).textContent(), w.updating);
          ctl.runs.codex = { command: "pnpm add -g @openai/codex", line: "Progress: resolved 7, reused 0, downloaded 2, added 1", elapsed: 125000 };
          await page.waitForFunction((r) => document.querySelector(r + " .ag-up + .ag-log .ag-t")?.textContent === "2:05", row("codex"));
          l = await look(page, "codex");
          assert.equal(l.log, "2:05 · Progress: resolved 7, reused 0, downloaded 2, added 1");
          assert.match(await page.locator(`${row("codex")} .ag-log`).getAttribute("title"), /^pnpm add -g @openai\/codex\nProgress: resolved 7/);
          assert(Math.abs(l.h - l.other) <= 1, `the row grew: ${l.h} vs ${l.other}`);
          assert(l.line <= 2, `not on one line: ${l.line}`);
          assert(!l.cut, "the name was cut");
          if (process.env.ARTIFACT_DIR && lang === "zh") {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-cli-update-progress.png`) });
          }
          ctl.end.codex();
        });
        await page.locator(`${row("codex")} .ag-up`).waitFor({ state: "detached" });
        assert.equal(await page.locator(".ag-log, .ag-t").count(), 0, "left behind after the update");
        // no more asking once none runs
        const asked = ctl.asked;
        await page.waitForTimeout(1500);
        assert(ctl.asked <= asked + 1, `still asked ${ctl.asked - asked} times`);
      });

      await t.test(lang + ": a failed one's output behind Details", async () => {
        const ctl = control();
        ctl.fail.add("gemini");
        const page = await open(lang, ctl);
        await busyUntil(page, ctl, "gemini", async () => {
          ctl.runs.gemini = { command: CLIS.gemini.command, line: "npm error errno -13", elapsed: 3000 };
          await page.locator(`${row("gemini")} .ag-log`).waitFor();
          ctl.end.gemini();
        });
        const act = page.locator("#status .status-act");
        await act.waitFor();
        assert.equal(await act.textContent(), w.details);
        assert.match(await page.locator("#status").textContent(), /errno -13/);
        await act.click();
        const sheet = page.locator("#modal .update-out");
        await sheet.waitFor();
        assert.equal(await sheet.locator(".ehead b").textContent(), w.one);
        assert.equal(await sheet.locator(".un-cmd").textContent(), CLIS.gemini.command);
        assert.equal(await sheet.locator(".un-out").textContent(), OUTPUT, "all of it");
        // its end, which says why, in view; the sheet inside the window
        const box = await sheet.locator(".un-out").evaluate((o) => ({ end: o.scrollTop + o.clientHeight >= o.scrollHeight - 1, r: o.getBoundingClientRect().right, w: innerWidth }));
        assert(box.end && box.r <= box.w, JSON.stringify(box));
        await page.keyboard.press("Escape");
        await sheet.waitFor({ state: "detached" });
        // the pill is back, to try again
        assert.equal(await page.locator(`${row("gemini")} .ag-up.busy`).count(), 0);
        assert.equal(await page.locator(".ag-log, .ag-t").count(), 0);
      });
    }

    await t.test("Update all: one Details for every failed one", async () => {
      const ctl = control();
      ctl.fail.add("gemini").add("codex");
      const page = await open("en", ctl);
      await page.locator(".ag-updates button").click();
      for (const id of ["codex", "gemini"]) {
        await page.locator(`${row(id)} .ag-up.busy`).waitFor();
        ctl.runs[id] = { command: CLIS[id].command, elapsed: 1000 };
        await page.locator(`${row(id)} .ag-log`).waitFor();
        while (!ctl.end[id]) await page.waitForTimeout(50);
        ctl.end[id]();
      }
      const act = page.locator("#status .status-act");
      await act.waitFor();
      await act.click();
      const sheet = page.locator("#modal .update-out");
      await sheet.waitFor();
      assert.equal(await sheet.locator(".ehead b").textContent(), WORDS.en.many);
      assert.deepEqual(await sheet.locator(".ag-note").allTextContents(), ["Codex", "Gemini CLI"]);
      assert.equal(await sheet.locator(".un-out").count(), 2);
    });

    // where the name's line is tight the line gives way first, cut with an
    // ellipsis, then goes with the pill's words; the name is never cut and
    // nothing spills out of the row
    await t.test("narrow widths", async () => {
      for (const [web, widths] of [[false, [980, 620, 560]], [true, [760, 620, 540, 480, 430, 375, 320]]]) {
        const ctl = control();
        const page = await open("de", ctl, { web });
        await busyUntil(page, ctl, "codex", async () => {
          ctl.runs.codex = { command: "pnpm add -g @openai/codex", line: "Progress: resolved 7, reused 0, downloaded 2, added 1, and a long tail ".repeat(3), elapsed: 61000 };
          await page.locator(`${row("codex")} .ag-t`).waitFor();
          for (const width of widths) {
            await page.setViewportSize({ width, height: 560 });
            await page.waitForTimeout(150);
            const l = await look(page, "codex");
            const at = `${web ? "web" : "window"} ${width}px: ${JSON.stringify(l)}`;
            assert(Math.abs(l.h - l.other) <= 1, "the row grew, " + at);
            assert(l.line <= 2, "not on one line, " + at);
            assert(!l.cut, "the name was cut, " + at);
            assert(l.over <= 1, "the line spilled out, " + at);
          }
          ctl.end.codex();
        });
      }
    });

    assert.deepEqual(errors, []);
  });
}
