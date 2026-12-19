// Run with Node's test runner and Playwright on the module path; see README.md.
// NiroD721 on X: installing a skill shows its download as it comes, and a
// bad line has a way out. A market card's Add turns into a bar that fills
// as the files come (bytes of a known length) or runs along (length not
// known), with × that stops the download on the server; a download that
// broke says so in plain words, in the reader's language, in the card,
// with Try again, and × takes it away. The install that follows names the
// same download (the market is the Skills tab's Discover part). Find
// skills, in the library part, does the same under its line. In all five
// languages, at 380 wide, in Chromium and WebKit. No backend: the API is
// faked here, its answers as internal/gui/library.go and api.go's fail
// give them.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const { I18N } = require("./strings.cjs").strings();
const tr = (lang, s) => (lang === "en" ? s : I18N[lang][s]) || s;
const HOME = "/Users/tester";
const LANGS = process.env.LANGS?.split(",") || ["en", "zh", "zh-TW", "ja", "de"];
const PARTWAY = "The download from GitHub stopped partway ({detail}): check the network and try again";
const items = [
  { id: "acme/skills/pdf", name: "pdf-tools", source: "acme/skills", skillId: "pdf", installs: 1200, description: "Read and fill PDF files" },
];

// plan says how each check and probe answers, in turn: "hold" waits for
// the test (or the page's Cancel), "partway" fails as a broken line does,
// "ok" answers at once
function serve(lang, calls, plan, dl, held) {
  const lib = {
    dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
    agents: [{ id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
    instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], problems: [], skills: [],
  };
  const partway = { error: "the download from GitHub stopped partway (unexpected EOF): check the network and try again", code: "download_partway", said: PARTWAY, detail: "unexpected EOF" };
  const cancelled = { error: "download cancelled", code: "download_cancelled", said: "Download cancelled" };
  const answer = async (route, what, job, ok) => {
    if (what === "hold") what = await new Promise((r) => { held.set(job, r); });
    if (what === "partway") return route.fulfill({ status: 400, json: partway });
    if (what === "cancelled") return route.fulfill({ status: 400, json: cancelled });
    return route.fulfill({ json: ok });
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") return json(lib);
    if (url.pathname === "/api/library/download") {
      const st = dl.get(url.searchParams.get("job"));
      return st ? json(st) : route.fulfill({ status: 204, body: "" });
    }
    if (url.pathname === "/api/library/download/cancel") {
      const { job } = req.postDataJSON();
      calls.push(["cancel", job]);
      held.get(job)?.("cancelled");
      held.delete(job);
      return route.fulfill({ status: 204, body: "" });
    }
    if (url.pathname === "/api/library/check/market") {
      const { id, job } = req.postDataJSON();
      calls.push(["check", id, job]);
      const what = plan.check.shift();
      dl.set(job, plan.state.shift() || { got: 0, total: -1, phase: "download" });
      return answer(route, what, job, { findings: [] });
    }
    if (url.pathname === "/api/library/skills/probe") {
      const { source, job } = req.postDataJSON();
      calls.push(["probe", source, job]);
      return answer(route, plan.probe.shift(), job, { source, kind: "github", candidates: [{ name: "pdf", path: "skills/pdf", description: "Read and fill PDF files" }] });
    }
    if (url.pathname === "/api/library/market/skill") {
      const { id, job } = req.postDataJSON();
      calls.push(["add", id, job]);
      lib.skills = [{ name: "pdf-tools", description: "PDFs", kind: "github", source: "https://github.com/acme/skills", agents: ["claude"] }];
      return json({ ...lib, result: { installed: ["pdf-tools"] } });
    }
    if (url.pathname === "/api/library/market/servers") return json({ items: [] });
    if (url.pathname === "/api/library/market/skills") return json({ items: structuredClone(items).map((x) => lib.skills.length ? { ...x, have: x.name } : x) });
    if (url.pathname === "/api/library/check/skills") return json({});
    if (url.pathname === "/api/library/icon") return route.fulfill({ status: 404, body: "" });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: a skill's download shows, stops, fails and tries again`, async (t) => {
      const w = (s) => tr(lang, s);
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const context = await browser.newContext({ viewport: { width: 380, height: 760 } });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], calls = [], dl = new Map(), held = new Map();
      const plan = { check: [], probe: [], state: [] };
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, calls, plan, dl, held));
      await page.addInitScript(() => { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "discover"); });
      t.after(async () => { for (const r of held.values()) r("cancelled"); await browser.close(); });
      await page.goto("http://magpie.test/?view=library");
      const view = page.locator("#view-library");
      const card = view.locator('.mk[data-market="skills"] .mk-card[data-id="acme/skills/pdf"]');
      const slot = card.locator(".mk-addslot");
      // the window's bar stays over the page: what is clicked is put in the middle first
      const press = async (l) => { await l.evaluate((e) => e.scrollIntoView({ block: "center" })); await l.click(); };
      const inside = () => page.evaluate(() => {
        const c = document.querySelector('.mk-card[data-id="acme/skills/pdf"]').getBoundingClientRect();
        const out = [...document.querySelectorAll('.mk-card[data-id="acme/skills/pdf"] .lib-dl, .mk-card[data-id="acme/skills/pdf"] .lib-dl *')].filter((e) => {
          const r = e.getBoundingClientRect();
          return r.width && (r.left < c.left - 1 || r.right > c.right + 1);
        });
        // what runs past, said: true when nothing does
        return document.documentElement.scrollWidth <= innerWidth && !out.length || JSON.stringify({ card: [c.left, c.right], out: out.map((e) => [e.className, e.getBoundingClientRect().right]) });
      });

      // Add: a bar that fills as far as the bytes that came
      plan.check.push("hold");
      plan.state.push({ got: 50, total: 200, phase: "download" });
      await press(card.locator(".mk-add"));
      const fill = slot.locator(".lib-dl-fill");
      await page.waitForFunction(() => document.querySelector(".mk-addslot .lib-dl-fill")?.style.transform === "scaleX(0.25)");
      assert.equal(await slot.locator(".lib-dl-track").getAttribute("aria-valuenow"), "25");
      assert.equal(await slot.locator(".lib-dl-track").getAttribute("aria-label"), w("Downloading…"));
      assert.equal(await slot.locator(".lib-dl-track.wait").count(), 0);
      assert.ok(await fill.isVisible());
      assert.equal(await inside(), true, "the bar runs past the card");
      const job = calls.find((c) => c[0] === "check")[2];
      assert.match(job, /^dl-/);
      // × stops it on the server, and the card is as it was
      const x = slot.locator(".lib-dl-x");
      assert.equal(await x.getAttribute("aria-label"), w("Cancel"));
      await press(x);
      await card.locator(".mk-add").waitFor();
      assert.equal((await card.locator(".mk-add").textContent()).trim(), w("Add"));
      assert.deepEqual(calls.filter((c) => c[0] === "cancel"), [["cancel", job]]);
      assert.equal(await slot.locator(".lib-dl").count(), 0);

      // a length not known: the bar runs along; then the line breaks
      plan.check.push("hold");
      await press(card.locator(".mk-add"));
      await slot.locator(".lib-dl-track.wait").waitFor();
      const job2 = calls.filter((c) => c[0] === "check").at(-1)[2];
      assert.notEqual(job2, job);
      await page.waitForFunction(() => document.querySelector(".mk-addslot .lib-dl-track.wait") && !document.querySelector(".mk-addslot .lib-dl-track").hasAttribute("aria-valuenow"));
      held.get(job2)("partway");
      const failed = slot.locator(".lib-dl.failed");
      await failed.waitFor();
      const said = w(PARTWAY).replace("{detail}", "unexpected EOF");
      assert.equal(await failed.locator(".lib-dl-err").textContent(), said);
      assert.equal(await failed.locator(".lib-dl-err").getAttribute("title"), said);
      assert.equal((await failed.locator(".lib-dl-again").textContent()).trim(), w("Try again"));
      assert.equal(await failed.locator(".lib-dl-x").getAttribute("aria-label"), w("Remove"));
      assert.equal(await inside(), true, "the failed download runs past the card");
      assert.equal(calls.filter((c) => c[0] === "add").length, 0, "added after a failed download");
      // × takes it away, asking the server nothing more
      const before = calls.length;
      await press(failed.locator(".lib-dl-x"));
      await card.locator(".mk-add").waitFor();
      assert.equal(calls.length, before);

      // it fails again, and Try again goes in
      plan.check.push("partway", "ok");
      await press(card.locator(".mk-add"));
      await failed.waitFor();
      await press(failed.locator(".lib-dl-again"));
      await card.locator(".mk-have").waitFor();
      const checks = calls.filter((c) => c[0] === "check");
      assert.equal(checks.length, 4);
      assert.deepEqual(calls.filter((c) => c[0] === "add"), [["add", "pdf", checks.at(-1)[2]]], "the install names its download");
      assert.equal(new Set(checks.map((c) => c[2])).size, 4, "a job named twice");

      // Find skills, in the library part: the download under its line,
      // failed with Try again
      await press(view.locator('.lib-skillparts .opt[data-seg="library"]'));
      await view.locator(".lib-install").waitFor();
      const src = view.locator('input[data-lib="source"]');
      const box = view.locator(".lib-install .lib-dlbox");
      plan.probe.push("partway");
      await src.fill("acme/skills");
      await src.press("Enter");
      await box.locator(".lib-dl.failed").waitFor();
      assert.equal(await box.locator(".lib-dl-err").textContent(), said);
      assert.equal(await view.locator(".lib-install .lib-err").count(), 0);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the failed download runs sideways");
      await press(box.locator(".lib-dl-x"));
      await box.waitFor({ state: "detached" });
      plan.probe.push("hold");
      await src.press("Enter");
      await box.locator(".lib-dl-track.wait").waitFor();
      const pjob = calls.filter((c) => c[0] === "probe").at(-1)[2];
      held.get(pjob)("partway");
      plan.probe.push("ok");
      await press(box.locator(".lib-dl-again"));
      await view.locator(".lib-probe .lib-pick", { hasText: "pdf" }).waitFor();
      assert.equal(await box.count(), 0);
      const probes = calls.filter((c) => c[0] === "probe");
      assert.equal(probes.length, 3);
      assert.ok(probes.every((c) => c[1] === "acme/skills" && /^dl-/.test(c[2])));

      assert.deepEqual(errors, []);
    });
  }
}
