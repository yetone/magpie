// Run with Node's test runner and Playwright on the module path; see README.md.
// The error red's small text: #d64545 in the light theme was 4.38:1 on a
// card, 3.99:1 on the page and 3.65:1 on a tint of its own, under WCAG AA's
// 4.5:1 on each. Red text reads at 4.5:1 now on every ground it sits on: the
// page, a card, an editor, a hovered row, the tray panel's, and each box a
// style rule draws under red words, read from the stylesheets themselves, so
// a new tint is measured too. Dark keeps its red, and is measured the same
// way. Words on a box filled with the red (Remove outside the confirmation,
// a failed try's tag in Routing) read as well: they were white in both
// themes, 2.39:1 on dark's pale red, and are dark there now, as the
// confirmation's own were; light's buttons keep the colours they had. The
// accent, pale in dark too, is measured with them.
// Then the real thing, in the providers' editor and in Routing: an error
// line, a failed test, Remove under the pointer, its confirmation and the
// red dot, at 980 and 420px. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const AA = 4.5, DOT = 3;

// a tint red lets its ground through, so where it sits counts. One not
// named here is measured on the page, the darkest ground of a light theme
const TINT_ON = {
  ".ag-quiet.red:hover": "card-2", // an agent's open row
  ".ag-tag.del": "card", // a file's box in what disconnecting changes
};

const provider = {
  icon: "generic", id: "relay", preset: "relay", name: "Relay", chat: "https://relay.example/v1", responses: "", anthropic: "https://relay.example", catalog: "",
  agents: [], fallback: [], headers: {}, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", key: { set: true, masked: "sk-…one" },
  models: [{ id: "glm-9", name: "", on: true }],
};
// an account whose sign-in was refused since it last answered: red dot, red line
const now = Date.now();
const seat = { id: "codex@ivy", provider: "codex", name: "Codex", who: "ivy@example.com", kind: "account", agent: "codex", model: "gpt-5.5", plan: "Plus" };
const fine = { ...seat, id: "codex@main", who: "main@example.com", plan: "Pro" };
const tallies = {
  [JSON.stringify(["codex", seat.who, "plus"])]: { ...seat, tried: 2, ok: 1, fails: { auth: 1 }, last: now - 6e5, authAt: now - 3e5, models: ["gpt-5.5"] },
  [JSON.stringify(["codex", fine.who, "pro"])]: { ...fine, tried: 20, ok: 20, fails: {}, last: now - 2e4, models: ["gpt-5.5"] },
};
const at = new Date(now - 2e4).toISOString();
const routes = [{ id: 1, seq: 1, time: at, agent: "codex", model: "gpt-5.5", provider: "codex", done: true, status: 200, ms: 4200, order: [fine, seat],
  tries: [{ id: fine.id, model: "gpt-5.5", start: at, done: true, ms: 4100, status: 200 }] }];

function serve(theme) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    const settings = { lang: "zh", theme };
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"zh",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [provider], presets: [{ id: "relay", name: "Relay", icon: "generic", chat: provider.chat, added: true }], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/provider/test") return json({ results: [{ protocol: "chat", ok: false, status: 404, error: "model_not_found: glm-9" }, { protocol: "anthropic", ok: true, ms: 120, model: "glm-9" }] });
    if (url.pathname === "/api/provider/delete") return json({ error: "open config.yaml: permission denied" }, 400);
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/usage/quotas")) return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [{ day: at.slice(0, 10), requests: 22 }], routes: [], tallies });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 22, rerouted: 0, errors: 1 }, routes });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// colours come back as rgb(…) or, for a mix, color(srgb …) in 0..1
const rgb = (s) => { const m = s.replace(/^color\(srgb/, "").match(/[\d.]+/g).map(Number), k = s.startsWith("color(") ? 255 : 1; return [m[0] * k, m[1] * k, m[2] * k, m[3] ?? 1]; };
const lum = (c) => { const f = (v) => { v /= 255; return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }; return 0.2126 * f(c[0]) + 0.7152 * f(c[1]) + 0.0722 * f(c[2]); };
const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => p - q); return (y + 0.05) / (x + 0.05); };
const over = (top, under) => { const a = top[3] ?? 1; return [0, 1, 2].map((i) => top[i] * a + under[i] * (1 - a)); };

const launch = (engine) => engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" });

async function open(browser, theme, width, where, init = {}) {
  const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce", colorScheme: theme });
  await ctx.addInitScript((kv) => { try { for (const [k, v] of Object.entries(kv)) localStorage.setItem(k, v); } catch {} }, init);
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(theme));
  await page.goto("http://magpie.test/" + where);
  return { ctx, page, errors };
}

const shot = async (page, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
};

// every stylesheet the app ships, but the Skydive window's: a page of its
// own, with tokens of its own
async function sheets(dir = assets) {
  const out = [];
  for (const e of await fs.readdir(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) out.push(...await sheets(p));
    else if (e.name.endsWith(".css") && path.relative(assets, p) !== path.join("plugins", "skydive", "window.css")) out.push(p);
  }
  return out.sort();
}

// a piece of the page as it is drawn: its colour and the box under it, all
// the way down to the page, once nothing over it is mid-fade
async function drawn(loc, prop = "color") {
  await loc.evaluate((e) => new Promise((done) => {
    const still = () => { for (let x = e; x; x = x.parentElement) if (getComputedStyle(x).opacity !== "1") return false; return e.getAnimations().length === 0; };
    const look = () => still() ? done() : requestAnimationFrame(look);
    look();
  }));
  const { ink, under } = await loc.evaluate((e, prop) => {
    const under = [];
    for (let x = prop === "color" ? e : e.parentElement; x; x = x.parentElement) under.push(getComputedStyle(x).backgroundColor);
    return { ink: getComputedStyle(e)[prop], under };
  }, prop);
  let ground = [255, 255, 255];
  for (const c of under.reverse()) ground = over(rgb(c), ground);
  return { ink, r: ratio(over(rgb(ink), ground), ground) };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: red text reads at 4.5:1 on every ground it sits on`, async (t) => {
    const css = await Promise.all((await sheets()).map((f) => fs.readFile(f, "utf8")));
    const browser = await launch(engine);
    t.after(() => browser.close());
    for (const theme of ["light", "dark"]) for (const where of ["?view=providers", "?mode=panel"]) {
      const { ctx, page, errors } = await open(browser, theme, where === "?mode=panel" ? 360 : 980, where);
      await page.waitForFunction((panel) => panel ? document.body.classList.contains("panel") : !!document.querySelector(".row.provider"), where === "?mode=panel");
      const seen = await page.evaluate((css) => {
        const probe = document.createElement("i");
        document.body.append(probe);
        const read = (prop, v) => { probe.style.cssText = ""; probe.style.setProperty(prop, v); return getComputedStyle(probe).getPropertyValue(prop); };
        const k = {};
        for (const n of ["red", "bg", "card", "card-2", "pill", "pill-hover"]) k[n] = read("color", `var(--${n})`);
        // each box a rule draws under words it makes red, and each filled
        // with the red (or the accent) under words of its own colour, the
        // confirmation's in it (.action-confirm), where the red is another
        const boxes = [], fills = [];
        const dialog = document.createElement("div");
        dialog.className = "action-confirm";
        document.body.append(dialog);
        const walk = (rules) => {
          for (const r of rules) {
            const s = r.style;
            const fill = s && (s.getPropertyValue("background") || s.getPropertyValue("background-color")).trim();
            if (/^var\(--(red|confirm-fill|accent)\)$/.test(fill) && s.getPropertyValue("color")) {
              const where = /\.action-confirm/.test(r.selectorText) ? "dialog" : "page";
              if (where === "dialog") dialog.append(probe);
              fills.push({ sel: r.selectorText, where, accent: /accent/.test(fill), bg: read("background-color", fill), ink: read("color", s.getPropertyValue("color")) });
              document.body.append(probe);
            }
            if (s && /var\(--red\)/.test(s.getPropertyValue("color"))) {
              const bg = s.getPropertyValue("background") || s.getPropertyValue("background-color");
              const got = bg ? read("background-color", bg) : "";
              if (got && got !== "rgba(0, 0, 0, 0)") boxes.push({ sel: r.selectorText, bg: got, ink: read("color", s.getPropertyValue("color")) });
            }
            if (r.cssRules?.length) walk(r.cssRules);
          }
        };
        for (const text of css) { const sh = new CSSStyleSheet(); sh.replaceSync(text); walk(sh.cssRules); }
        probe.remove();
        dialog.remove();
        return { k, boxes, fills };
      }, css);
      const on = `${theme} ${where}`, bg = rgb(seen.k.bg), red = rgb(seen.k.red);
      const grounds = Object.fromEntries(Object.entries(seen.k).filter(([n]) => n !== "red").map(([n, c]) => [n, over(rgb(c), bg)]));
      const low = [];
      const say = (what, r) => { if (r < AA) low.push(`${what} ${r.toFixed(2)}`); };
      for (const [n, c] of Object.entries(grounds)) say(`on --${n}`, ratio(red, c));
      assert.ok(seen.boxes.length >= 15, `${on}: the boxes under red words are read, ${seen.boxes.length}`);
      for (const sel of Object.keys(TINT_ON)) assert.ok(seen.boxes.some((b) => b.sel === sel), `${on}: ${sel} is still a rule`);
      for (const b of seen.boxes) { const g = over(rgb(b.bg), grounds[TINT_ON[b.sel] || "bg"]); say(b.sel, ratio(over(rgb(b.ink), g), g)); }
      for (const sel of [".text.danger-fill", ".action-confirm .text.danger-fill", ".rt-accts .tag"]) assert.ok(seen.fills.some((f) => f.sel === sel), `${on}: ${sel} is still filled with the red`);
      for (const f of seen.fills) say(`${f.sel} in the ${f.where}`, ratio(rgb(f.ink), rgb(f.bg)));
      assert.deepEqual(low, [], `${on}: words under ${AA}:1, --red ${seen.k.red}`);
      if (theme === "light") for (const f of seen.fills.filter((f) => !f.accent)) assert.deepEqual([f.bg, f.ink], [f.where === "page" ? "rgb(193, 50, 50)" : "rgb(199, 53, 53)", "rgb(255, 255, 255)"], `${on}: ${f.sel} in the ${f.where} keeps light's colours`);
      assert.deepEqual(errors, [], on);
      await ctx.close();
    }
  });

  test(`${engine}: an error line, a failed test, Remove and the red dot as they are drawn`, async (t) => {
    const browser = await launch(engine);
    t.after(() => browser.close());
    for (const theme of ["light", "dark"]) for (const width of [980, 420]) {
      const on = `${theme} ${width}px`, name = `${engine}-${theme}-${width}`;
      await t.test(on, async () => {
        const low = [];
        const reads = async (what, loc) => { const { ink, r } = await drawn(loc); if (r < AA) low.push(`${what} ${ink} reads at ${r.toFixed(2)}:1`); };
        {
          const { ctx, page, errors } = await open(browser, theme, width, "?view=providers");
          await page.locator(".row.provider", { hasText: "Relay" }).first().click();
          await page.locator(".editor .eps:not(.detect-out) .ep").first().waitFor();
          await page.locator(".editor .eps button[data-tests]").click();
          const bad = page.locator(".editor .eps:not(.detect-out) .ep .res.bad");
          await bad.waitFor();
          await reads("a failed test", bad);
          const del = page.locator(".editor .bar button.danger");
          await del.click();
          const go = page.locator("dialog.action-confirm[open] .danger-fill");
          await reads("the confirmation's Remove", go);
          await shot(page, `${name}-confirm`);
          await go.click();
          const line = page.locator(".editor .editor-error");
          await line.waitFor();
          await reads("an error line", line);
          await del.hover();
          await page.waitForFunction(() => { const e = document.querySelector(".editor .bar button.danger"); return e.matches(":hover") && !e.getAnimations().length; });
          await reads("Remove under the pointer", del);
          await shot(page, `${name}-editor`);
          assert.deepEqual(errors, [], on);
          await ctx.close();
        }
        const { ctx, page, errors } = await open(browser, theme, width, "?view=routing", { "magpie.routingKeysOpen": JSON.stringify(["codex/@"]) });
        const row = page.locator(".rt-acts .rt-act.act", { hasText: "ivy@example.com" });
        await row.waitFor();
        const dot = await drawn(row.locator(".nm .dot"), "backgroundColor");
        if (dot.r < DOT) low.push(`the red dot ${dot.ink} stands out at ${dot.r.toFixed(2)}:1`);
        // tall enough that the row is in sight without a scroll
        await page.setViewportSize({ width, height: 1500 });
        await shot(page, `${name}-routing`);
        assert.deepEqual(low, [], on);
        assert.deepEqual(errors, [], on);
        await ctx.close();
      });
    }
  });
}
