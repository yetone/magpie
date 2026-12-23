// Run with Node's test runner and Playwright on the module path; see README.md.
// On a phone's width, Routing's Accounts and keys laid its one provider in
// the left of two columns: its accounts' names, their plans and the red
// "sign-in needed" were cut at the middle of the card, the right half with
// nothing in it. A provider alone takes the whole line there now. Two
// providers still share it, and what the reader has to do is said in full
// in either: the red words go on to the next line, the name is what
// shortens. A window's width keeps its columns. Every language, in both
// engines, at 390 and 420px, with an email longer than the line.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const LONG = "a-mailbox-longer-than-the-line.at-work@engineering.example.com";
const acct = (provider, name, who, plan) => ({ id: provider + "@" + who, provider, name, who, kind: "account", agent: provider, model: "m-" + provider, plan });
const fine = acct("codex", "Codex", "main@example.com", "Pro");
const out = acct("codex", "Codex", "ivy@example.com", "Plus");
const long = acct("codex", "Codex", LONG, "Business");
const other = acct("copilot", "Copilot", "bo@example.com", "Pro");
const answered = (w) => ({ ...w, tried: 20, ok: 20, fails: {}, last: now - 2e4, models: [w.model] });
const refused = (w) => ({ ...w, tried: 12, ok: 11, fails: { auth: 1 }, last: now - 6e5, authAt: now - 3e5, models: [w.model] });
const lists = { one: [answered(fine), refused(out), refused(long)], two: [answered(fine), refused(out), refused(long), refused(other)] };

function serve(lang, theme, list) {
  const settings = { lang, theme };
  const at = new Date(now - 2e4).toISOString();
  const route = { id: 1, seq: 1, time: at, agent: "codex", model: fine.model, provider: "codex", done: true, status: 200, ms: 4200, order: [fine],
    tries: [{ id: fine.id, model: fine.model, start: at, done: true, ms: 4100, status: 200 }] };
  const tallies = Object.fromEntries(list.map((a) => [JSON.stringify([a.provider, a.who, a.plan.toLowerCase()]), a]));
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [{ day: at.slice(0, 10), requests: 1 }], routes: [], tallies });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/usage/quotas")) return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// each account's row: how wide its provider's box is of the list, and the
// words of it that are cut, or run past the row
const read = () => {
  const acts = document.querySelector(".rt-acts"), list = acts.clientWidth;
  return {
    boxes: [...acts.querySelectorAll(".rt-pgrp")].map((e) => e.getBoundingClientRect().width / list),
    rows: [...acts.querySelectorAll(".rt-act:not(.rt-keys)")].map((row) => {
      const right = row.getBoundingClientRect().right - parseFloat(getComputedStyle(row).paddingRight);
      const cut = (e) => {
        const range = document.createRange();
        range.selectNodeContents(e);
        const w = range.getBoundingClientRect();
        let edge = Math.min(right, acts.getBoundingClientRect().right);
        for (let x = e; x !== row; x = x.parentElement) if (getComputedStyle(x).overflowX !== "visible") edge = Math.min(edge, x.getBoundingClientRect().right);
        return w.width > 0 && w.right > edge + 1;
      };
      const seen = (e) => e.getClientRects().length > 0;
      const said = [...row.querySelectorAll(".tally > span, .st, .fix button")].filter(seen);
      return {
        who: row.querySelector(".nm b").textContent, act: row.classList.contains("act"),
        name: cut(row.querySelector(".nm b")), plan: cut(row.querySelector(".nm span")),
        red: said.filter((e) => e.matches(".bad, .fix button")).map((e) => e.textContent), cut: said.filter(cut).map((e) => e.textContent),
      };
    }),
  };
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: an account on a phone uses the width there is, its red words in full`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const [kind, list] of Object.entries(lists)) {
      await t.test(`${lang}, ${kind}`, async () => {
        const ctx = await browser.newContext({ viewport: { width: 980, height: 1700 }, reducedMotion: "reduce" });
        try {
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.routingKeysOpen", JSON.stringify(["codex/@"])); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(8000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, "light", list));
          await page.goto("http://magpie.test/?view=routing");
          await page.waitForFunction((n) => document.querySelectorAll(".rt-acts .rt-act:not(.rt-keys)").length === n, list.length);
          for (const width of [980, 420, 390]) {
            const on = `${width}px`;
            await page.setViewportSize({ width, height: 1700 });
            await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(r)))));
            const got = await page.evaluate(read);
            if (process.env.ARTIFACT_DIR) {
              await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
              await page.locator(".rt-acts").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `lone-${engine}-${lang}-${kind}-${width}.png`) });
            }
            // a window's width: columns of 240px and up, as they were. On a
            // phone two columns, but one for a provider alone
            const cols = width === 980 ? [3, 4] : kind === "one" ? [1] : [2];
            for (const b of got.boxes) assert.ok(cols.some((n) => Math.abs(b - 1 / n) < .01), `${on}: a provider's box is ${b.toFixed(2)} of the card`);
            if (width === 980) continue;
            assert.deepEqual(got.rows.map((r) => r.act), list.map((a) => !!a.fails.auth), `${on}: which accounts need the reader`);
            for (const r of got.rows) {
              assert.deepEqual(r.cut, [], `${on}: ${r.who}'s words cut`);
              assert.equal(r.red.length, r.act ? 2 : 0, `${on}: ${r.who}'s red words: ${r.red}`);
              if (kind === "one" && r.who !== LONG) assert.deepEqual([r.name, r.plan], [false, false], `${on}: ${r.who} and its plan in full`);
            }
            assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, `${on}: no sideways scroll`);
          }
          assert.deepEqual(errors, []);
        } finally { await ctx.close(); }
      });
    }
  });
}
