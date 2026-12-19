// Run with Node's test runner and Playwright on the module path; see README.md.
// Insights › Masking › By value (cxzlw on Discord): search over values
// (/api/masking/seen, keeping focus and caret, reporting pre-restart unknown
// values), clear marking on values already on Never mask (dimmed/struck +
// badge, updated right away after right-click Never mask), and a Hide Never
// mask toggle that filters them out across all values. Every language,
// Chromium and WebKit, 1100 and 420px; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const KEY_ALLOW = "{{SECRET_aaaa1111}}", KEY_KEEP = "{{API_KEY_bbbb2222}}", GONE = "{{PERSON_cccc3333}}";
const VAL_ALLOW = "0x1111222233334444", VAL_KEEP = "sk-proj-KeepThisKey99999";
const ago = (ms) => new Date(Date.now() - ms).toISOString();

function serve(lang, sent) {
  const settings = { theme: "light", lang, tray: "panel", currency: "usd", redact: true, redactPersonal: true, redactAllow: [VAL_ALLOW] };
  const baseValues = [
    { p: KEY_ALLOW, kind: "SECRET", by: "rule", head: "0", len: 18, n: 351, requests: 90, last: ago(60e3), allowed: true },
    { p: KEY_KEEP, kind: "API_KEY", by: "rule", head: "sk-p", len: 24, n: 120, requests: 30, last: ago(120e3), allowed: false },
    { p: GONE, kind: "PERSON", by: "model", head: "", len: 3, n: 12, requests: 5, last: ago(300e3), restarted: true, allowed: false },
  ];
  const known = { [KEY_ALLOW]: VAL_ALLOW, [KEY_KEEP]: VAL_KEEP };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname.startsWith("/api/")) sent.push(url.pathname + url.search);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", fields: [] }], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, mine: true, url: "http://127.0.0.1:3999", models: 0, groups: [], calls: [] } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/masking/records") return json({ records: [], more: false });
    if (url.pathname === "/api/masking/summary") {
      return json({
        days: Array.from({ length: 7 }, () => ({ day: "2026-12-19", requests: 10, n: 50, distinct: 3 })),
        requests: 125, n: 483, distinct: 3, blocked: 0, hours: [],
        kinds: [{ name: "SECRET", n: 351, distinct: 1 }, { name: "API_KEY", n: 120, distinct: 1 }, { name: "PERSON", n: 12, distinct: 1 }],
        by: { rule: 2, model: 1 }, agents: [{ name: "claude", n: 483, distinct: 3 }], providers: [], checked: [],
        values: baseValues.map((v) => ({ ...v })), since: ago(7 * 86400e3),
      });
    }
    if (url.pathname === "/api/masking/seen") {
      const q = (url.searchParams.get("q") || "").trim().toLowerCase();
      const hide = url.searchParams.get("hide") === "allowed";
      const kindParam = url.searchParams.get("kind") || "";
      const kinds = kindParam ? kindParam.split(",") : null;
      const by = url.searchParams.get("by") || "";
      let unknown = false;
      const values = baseValues.filter((v) => {
        if (kinds && !kinds.includes(v.kind)) return false;
        if (by && v.by !== by) return false;
        if (hide && v.allowed) return false;
        if (!q) return true;
        if (v.p.toLowerCase() === q) return true;
        if (!known[v.p]) { unknown = true; return false; }
        return known[v.p].toLowerCase().includes(q);
      }).map((v) => ({ ...v }));
      return json({ values, ...(q ? { unknown } : {}) });
    }
    if (url.pathname === "/api/masking/value") {
      const v = known[url.searchParams.get("p")];
      return v ? json({ value: v }) : route.fulfill({ status: 404, body: "404 page not found" });
    }
    if (url.pathname === "/api/masking/allow") {
      const p = JSON.parse(req.postData()).p;
      const item = baseValues.find((v) => v.p === p);
      if (!item || !known[p]) return route.fulfill({ status: 404, body: "404 page not found" });
      item.allowed = true;
      settings.redactAllow = [...settings.redactAllow, known[p]];
      return json(settings);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const wide = (page) => page.evaluate(() => {
  const over = [...document.querySelectorAll("#view-masking *")].filter((n) => n.getClientRects().length && n.getBoundingClientRect().right > innerWidth + 1).map((n) => n.className?.baseVal ?? n.className);
  return { page: document.documentElement.scrollWidth > document.documentElement.clientWidth, over };
});
const english = ["Hide Never mask", "No longer masked", "Find a masked word", "No masked value has", "Only the values these filters show", "All of these values are on Never mask", "values from before it last started"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: By value searches, marks Never mask rows, and hides them`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], sent = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, sent));
        await page.goto("http://magpie.test/?view=masking");

        const list = page.locator("#maskList");
        await list.locator(".msk-bar .segs .opt").nth(1).click();
        const rows = list.locator(".msk-vrow");
        await rows.nth(2).waitFor();

        // Already-allowed value is visibly marked with .allowed and badge
        assert.match(await rows.first().getAttribute("class"), /\ballowed\b/);
        assert.equal(await rows.first().locator(".msk-ign").count(), 1);
        assert.equal(await rows.nth(1).locator(".msk-ign").count(), 0);
        assert.deepEqual(await wide(page), { page: false, over: [] });

        // Translations check on By value bar & badge
        if (lang !== "en") {
          const said = await list.innerText();
          for (const w of english) assert(!said.includes(w), `${w} left in English: ${said}`);
        }

        // Hide Never mask toggle drops the allowed row via /api/masking/seen
        const hideBtn = list.locator(".msk-hide-allow");
        await hideBtn.click();
        await page.waitForFunction(() => document.querySelectorAll("#maskList .msk-vrow").length === 2);
        assert.equal(await hideBtn.getAttribute("aria-pressed"), "true");
        assert(sent.some((s) => s.startsWith("/api/masking/seen?") && s.includes("hide=allowed")), "called /api/masking/seen?hide=allowed");
        assert.equal(await list.locator(".msk-vrow.allowed").count(), 0);

        // Turn Hide Never mask back off: all 3 rows return
        await hideBtn.click();
        await page.waitForFunction(() => document.querySelectorAll("#maskList .msk-vrow").length === 3);

        // Search inside By value: keeps focus and caret, hits /api/masking/seen only
        const q = page.locator("#maskQ");
        await q.waitFor();
        await q.click();
        await page.keyboard.type("KeepThis", { delay: 60 });
        await page.waitForFunction(() => document.querySelectorAll("#maskList .msk-vrow").length === 1);
        assert.equal(await page.evaluate(() => document.activeElement?.id), "maskQ", "search keeps focus");
        assert.deepEqual(await page.evaluate(() => [document.activeElement.selectionStart, document.activeElement.selectionEnd]), [8, 8], "search keeps caret");
        await list.locator(".msk-qnote").waitFor();
        assert(!sent.some((s) => s.startsWith("/api/masking/records?") && s.includes("KeepThis")), "search in By value does not hit /api/masking/records");
        assert.deepEqual(await wide(page), { page: false, over: [] });

        // Right-click the matched value and add to Never mask -> row updates immediately
        await rows.first().click({ button: "right" });
        const menu = page.locator(".row-menu");
        await menu.waitFor();
        await menu.locator(".rm-item").nth(1).click();
        await page.waitForFunction(() => document.querySelector("#maskList .msk-vrow.allowed .msk-ign") !== null);
        assert.deepEqual(await wide(page), { page: false, over: [] });

        // Empty search result with filter active shows sub-hint and unknown note
        await q.fill("nothing-matches-here");
        await list.locator(".msk-qnone").waitFor();
        await list.locator(".msk-qnote").waitFor();
        if (lang !== "en") {
          const said = await list.innerText();
          for (const w of english) assert(!said.includes(w), `${w} left in English: ${said}`);
        }
        assert.deepEqual(await wide(page), { page: false, over: [] });

        // Escape clears search and restores all 3 rows (now 2 are allowed)
        await q.focus();
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => document.querySelectorAll("#maskList .msk-vrow").length === 3);
        assert.equal(await list.locator(".msk-vrow.allowed").count(), 2);
        assert.deepEqual(errors, []);
      });
    }
  }
}
