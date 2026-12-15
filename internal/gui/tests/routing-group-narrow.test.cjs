// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group's row in a narrow list (ethandong06 on X: Linux,
// Hyprland, a half-screen window of ~980px beside the sidebar). The row's
// tags took up to half of it beside the words, so the words were left a
// column that cut a plan's provider to "W…" and "O…", the group's name to a
// letter, and ran the lines up against Quota first, Plan and Edit. Now a
// list narrower than a wide window's puts the tags on a line of their own
// under the words, and narrower still says a plan's figure on its name's
// line with the bar under them. At the reporter's width and around it,
// with the sidebar and without, down to the window's least width: each
// group's name, each plan's provider and figure are whole, no tag runs into
// another, the words or Edit and the switch, nothing runs past the row,
// and Edit stands at one x on every row. en/zh/zh-TW/ja/de, Chromium and
// WebKit; the API is faked. MAGPIE_ASSETS selects older assets to see it
// fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LOGO = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#111"/></svg>';
const provs = [["workbuddy-ai", "WorkBuddy AI"], ["opencode-go", "OpenCode Go"], ["claude", "Claude"], ["codex", "Codex"]];
const models = [
  ...provs.map(([p, n]) => ({ id: `${p}/glm-5.1`, name: "GLM-5.1", provider: p, providerName: n, icon: "file:logo.svg" })),
  ...provs.map(([p, n]) => ({ id: `${p}/kimi-k3`, name: "Kimi K3.1 Pro", provider: p, providerName: n, icon: "file:logo.svg" })),
];
const info = (ids) => ids.map((id) => { const m = models.find((x) => x.id === id); return { id, ready: true, icon: "file:logo.svg", provider: m.provider, name: m.providerName, billing: "plan" }; });
const grp = (id, name, ids, more) => ({ id, name, members: ids, ready: true, memberInfo: info(ids), offers: [], shared: [], ...more });
const glm = models.filter((m) => m.name === "GLM-5.1").map((m) => m.id), kimi = models.filter((m) => m.name !== "GLM-5.1").map((m) => m.id);
const groups = { models, pools: [], deciders: [], found: true, groups: [
  grp("glm", "GLM", glm, { affinity: "session", rules: [{ use: glm[0], tokens: 1000 }, { use: glm[1], tokens: 2000 }] }),
  grp("kimi", "Kimi K3.1 Pro", kimi, { auto: true, ref: "auto/kimi-k3" }),
  grp("mix", "Daily coding", [glm[0], kimi[1], glm[2], kimi[3]], { routing: "order", note: "Plans first, then pay as you go when they run out" }),
] };
const quotas = provs.slice(0, 2).flatMap(([provider, name]) => ["1@example.com", "2@example.com"].map((user) => ({
  provider, name, kind: "subscription", icon: "generic", plan: "Pro", user, readAt: new Date().toISOString(),
  windows: [{ name: "Credits", amount: 400, limit: 500, unit: "credits", used: 20, resetsAt: new Date(Date.now() + 9 * 864e5).toISOString() }],
})));

function serve(lang, web) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname.startsWith("/api/icons/")) return r.fulfill({ contentType: "image/svg+xml", body: LOGO });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/t", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups);
    if (url.pathname === "/api/groups/savings") return json({ glm: { calls: 40, cost: 1.2, alone: 3.4, member: glm[2] } });
    if (url.pathname === "/api/groups/saved") return json({}); // what every group saved, over the page (saved.js)
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

const LAYOUTS = [["side", 1280], ["side", 1100], ["side", 980], ["side", 900], ["side", 760], ["top", 1280], ["top", 640], ["top", 560]];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a routing group's row reads whole in a narrow list", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const [nav, width] of LAYOUTS) {
      await t.test(`${lang} ${nav} ${width}px`, async (st) => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        st.after(() => ctx.close());
        const page = await ctx.newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.addInitScript((nav) => localStorage.setItem("magpie.navLayout", nav), nav);
        // the found groups shown, not folded below the user's (group-pin-found.test.cjs)
        await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
        await page.route("**/*", serve(lang, false));
        await page.goto("http://magpie.test/?view=groups");
        const rows = page.locator(".rt-groups > .rt-group");
        await rows.nth(groups.groups.length - 1).waitFor();
        // every group's plans and the week's savings are drawn
        await page.locator('.rt-group[data-id="mix"] .rt-gquota').nth(1).waitFor();
        await page.locator('.rt-group[data-id="glm"] .rt-gsave').waitFor();
        await page.mouse.move(0, 0);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator(".rt-groups").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `routing-group-narrow-${engine}-${lang}-${nav}-${width}.png`) });
        }
        const seen = await rows.evaluateAll((rs) => rs.map((r) => {
          const box = (e) => e.getBoundingClientRect(), rb = box(r);
          const cut = (e) => e.scrollWidth > e.clientWidth + 0.5;
          const hit = (a, b) => a.width > 0 && b.width > 0 && a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5;
          const id = r.dataset.id, wrong = [];
          const name = r.querySelector(".nm b");
          if (cut(name)) wrong.push(`${id}: its name is cut to ${Math.round(name.clientWidth)}px`);
          for (const l of r.querySelectorAll(".rt-gplan")) {
            const pv = l.querySelector(".pv .n"), fig = l.querySelector(".fig");
            if (cut(pv)) wrong.push(`${id}: ${pv.textContent} is cut to ${Math.round(pv.clientWidth)}px`);
            if (cut(fig)) wrong.push(`${id}: ${pv.textContent}'s "${fig.textContent}" is cut to ${Math.round(fig.clientWidth)}px`);
          }
          const main = box(r.querySelector(".main"));
          // a tag a narrow window leaves out (below) has no box to place
          const ctl = [...r.querySelector(".tags").children, ...[...r.children].filter((e) => e.matches("button.text, .rt-gon"))].filter((e) => e.getClientRects().length);
          ctl.forEach((c, i) => {
            const b = box(c), what = c.textContent || c.className;
            if (hit(b, main)) wrong.push(`${id}: ${what} runs into the words`);
            if (b.left < rb.left - 0.5 || b.right > rb.right + 0.5) wrong.push(`${id}: ${what} runs past the row`);
            for (const d of ctl.slice(i + 1)) if (hit(b, box(d))) wrong.push(`${id}: ${what} runs into ${d.textContent || d.className}`);
          });
          return { id, wrong, editX: box([...r.children].find((e) => e.matches("button.text"))).left };
        }));
        const wrong = seen.flatMap((s) => s.wrong);
        const xs = seen.map((s) => s.editX);
        if (Math.max(...xs) - Math.min(...xs) > 0.5) wrong.push(`Edit stands at ${xs.map((x) => x.toFixed(1)).join(", ")}`);
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        if (over > 0) wrong.push(`the page scrolls sideways by ${over}px`);
        assert.deepEqual(wrong, []);
        assert.deepEqual(errors, []);
      });
    }
  });
}
