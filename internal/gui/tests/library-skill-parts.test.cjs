// Run with Node's test runner and Playwright on the module path; see README.md.
// The Library's Skills tab in parts, as the MCP tab (the owner, 12-20: not
// everything on one page). A segment over the tab picks one: Skill router,
// first and open at first (the router's row and the tab's Advanced), In
// the library · n (the list and its heading's New skill, Select and ⋯), In your agents · n (the skills the agents have that the library
// doesn't and the ones by a library skill's name, only while there are
// some) and Discover (the market, in place of the head's Discover
// button). Each part shows only its own; the pick is kept over a reload,
// apart from the MCP tab's; a Select ends with its part; an empty library
// offers the agents' part; with no agent there is no agents' part. In
// every language, both engines, light and dark, wide and narrow: no
// sideways scroll, the segment on one line. No backend: the API is faked
// here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/mg";
const fixture = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  skillRouter: true, skillRouterName: "magpie-skills",
  agents: st.agentless ? [] : [
    { id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, skillRouter: "on" },
    { id: "codex", name: "Codex", icon: "codex-color", skills: `${HOME}/.codex/skills`, skillRouter: "on" },
  ],
  instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], problems: [],
  foundSkills: st.found ? [
    { name: "mine", description: "Its own", agents: ["claude"] },
    { name: "notes", description: "Take notes", agents: ["codex"] },
  ] : [],
  skills: st.empty ? [] : [
    { name: "pdf", description: st.pdf || "Read PDFs", kind: "folder", agents: ["claude", "codex"] },
    { name: "deploy", description: "Ship it", kind: "folder", agents: ["claude"] },
    { name: "review", description: "Review a diff", kind: "folder", agents: ["codex"] },
  ],
});

let I18N;
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

function server(lang, theme, st) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:${st.web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme, gateway: "http://127.0.0.1:3425", publicURL: "https://mac.tail0.ts.net" } });
    if (url.pathname === "/api/library") return json(fixture(st));
    if (url.pathname === "/api/library/market/skills") return json({ items: [{ id: "anthropics/skills/pdf-tools", name: "pdf-tools", source: "anthropics/skills", installs: 1200 }] });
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

const shot = async (page, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `skill-parts-${name}.png`) });
};

// no sideways scroll, and the segment's options each on one line, inside it
const laidOut = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  const bar = document.querySelector("#view-library .lib-skillparts");
  const b = bar.getBoundingClientRect();
  if (b.right > w + 0.5 || b.left < -0.5) over.push("segment " + Math.round(b.left) + "–" + Math.round(b.right));
  for (const o of bar.querySelectorAll(".opt")) {
    const r = o.getBoundingClientRect();
    if (r.height > 30) over.push("option on two lines: " + o.textContent);
    if (Math.abs(r.top - b.top) > 4) over.push("option off the segment's line: " + o.textContent);
  }
  const on = bar.querySelector(".opt.on")?.getBoundingClientRect();
  if (on && (on.left < b.left - 0.5 || on.right > b.right + 0.5)) over.push("the part shown out of the segment's sight");
  return over;
});

// the segment's thumb comes to rest under the part picked
const settled = async (page) => {
  // the part is brought into sight in the frame after a redraw, before it is
  // painted: read once that frame has run
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(r)));
  await page.waitForFunction(() => {
    const bar = document.querySelector("#view-library .lib-skillparts");
    const on = bar?.querySelector(".opt.on")?.getBoundingClientRect(), th = bar?.querySelector(".thumb")?.getBoundingClientRect();
    return on && (!th || (Math.abs(th.left - on.left) < 1.5 && Math.abs(th.width - on.width) < 1.5));
  });
};

const parts = (page) => page.locator("#view-library .lib-skillparts .opt").evaluateAll((os) => os.map((o) => [o.dataset.seg, o.textContent.trim(), o.getAttribute("aria-pressed")]));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Skills tab in parts", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const [width, theme] of [[1100, "light"], [390, "dark"], [1100, "dark"]]) {
      for (const lang of (width === 1100 && theme === "dark" ? ["en"] : ["en", "zh", "zh-TW", "ja", "de", "ko"])) await t.test(`${lang} ${width} ${theme}`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const st = { found: true, empty: false, agentless: false, web: width < 800 };
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", colorScheme: theme });
        // the tab, once: what the page keeps after is its own
        await ctx.addInitScript(() => { try { if (!sessionStorage.getItem("seeded")) { sessionStorage.setItem("seeded", "1"); localStorage.setItem("magpie.libTab", "skills"); localStorage.removeItem("magpie.skillPart"); localStorage.setItem("magpie.mcpPart", "discover"); } } catch {} });
        t.after(() => ctx.close());
        const page = await ctx.newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, theme, st));
        const v = page.locator("#view-library");
        const load = async () => {
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          await v.locator(".lib-skillparts").waitFor();
        };
        await load();

        // the router's part first, and open at first, the MCP tab's pick
        // apart: the router's row and the tab's Advanced
        assert.deepEqual(await parts(page), [
          ["router", w("Skill router"), "true"],
          ["library", w("In the library") + " · 3", "false"],
          ["found", w("In your agents") + " · 2", "false"],
          ["discover", w("Discover"), "false"],
        ]);
        await v.locator(".lib-skillrouter .lib-hub").waitFor();
        assert.equal(await v.locator(".lib-skillmore").count(), 1, "Advanced");
        for (const x of [".lib-install", ".lib-skillshead", ".lib-groups", ".lib-foundhead", ".mk", ".lib-intro"]) assert.equal(await v.locator(x).count(), 0, x + " in the router's part");
        assert.equal(await page.locator("#view-library .lib-head .lib-discover:not(.lib-tomarket)").count(), 0, "a Discover in the head too");
        await settled(page);
        assert.deepEqual(await laidOut(page), [], "laid out, router");
        await shot(page, `${engine}-${lang}-${width}-${theme}-router`);

        // the library's part: the list alone
        await v.locator('.lib-skillparts .opt[data-seg="library"]').click();
        await v.locator(".lib-skillshead").waitFor();
        assert.equal(await v.locator(".lib-install").count(), 0, "skills are looked for in Discover");
        assert.equal(await v.locator('.lib-skillshead [data-lib="new-skill"]').count(), 1, "New skill");
        assert.equal(await v.locator(".lib-skillshead .label").count(), 0, "the segment names the part, not a heading under it too");
        assert.ok(await v.locator(".lib-skillshead .lib-select").count(), "Select");
        assert.ok(await v.locator(".lib-skillshead .lib-barmore").count(), "⋯");
        for (const x of [".lib-skillrouter", ".lib-skillmore", ".lib-foundhead", ".mk"]) assert.equal(await v.locator(x).count(), 0, x + " in the library's part");
        await settled(page);
        assert.deepEqual(await laidOut(page), [], "laid out, library");
        await shot(page, `${engine}-${lang}-${width}-${theme}-library`);

        // kept over a reload
        await load();
        await v.locator(".lib-skillshead").waitFor();
        assert.equal(await v.locator('.lib-skillparts .opt[data-seg="library"]').getAttribute("aria-pressed"), "true");
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.mcpPart")), "discover", "the MCP tab's pick its own");

        // a Select ends with its part
        await v.locator(".lib-skillshead .lib-select").click();
        await v.locator(".lib-pickbar").waitFor();

        // the agents' part: their own skills, Bring in all
        await v.locator('.lib-skillparts .opt[data-seg="found"]').click();
        await v.locator(".lib-foundhead").waitFor();
        assert.equal(await v.locator(".lib-pickbar").count(), 0, "the Select ended");
        assert.equal(await v.locator(".lib-foundhead .label").count(), 0, "the segment names the part");
        assert.equal((await v.locator(".lib-foundhead .note").textContent()).trim(), w("not in the library — bring one in to give it to the others"));
        assert.ok(await v.locator(".lib-foundhead .note").evaluate((n) => n.scrollWidth <= n.clientWidth + 1 && getComputedStyle(n).display !== "none"), "the note whole, not cut off");
        assert.equal(await v.locator(".lib-foundhead .lib-importall").count(), 1, "Bring in all");
        assert.equal(await v.locator(".lib-found").count(), 2);
        for (const x of [".lib-skillrouter", ".lib-skillshead", ".lib-install", ".mk"]) assert.equal(await v.locator(x).count(), 0, x + " in the agents' part");
        await settled(page);
        assert.deepEqual(await laidOut(page), [], "laid out, agents");
        await shot(page, `${engine}-${lang}-${width}-${theme}-agents`);

        // Discover: the market alone
        await v.locator('.lib-skillparts .opt[data-seg="discover"]').click();
        await v.locator('.mk[data-market="skills"] .mk-card').first().waitFor();
        for (const x of [".lib-skillrouter", ".lib-skillshead", ".lib-foundhead"]) assert.equal(await v.locator(x).count(), 0, x + " in Discover");
        assert.equal(await v.locator(".lib-install").isVisible(), false, "nothing found at an address yet");
        assert.equal(await v.locator('.mk[data-market="skills"] > .row-head > .label').isVisible(), false, "a Discover heading under the segment's Discover");
        await settled(page);
        assert.deepEqual(await laidOut(page), [], "laid out, discover");
        await shot(page, `${engine}-${lang}-${width}-${theme}-discover`);

        // none left in the agents: no such part, and the library's shows,
        // the pick kept for when there are some again
        await v.locator('.lib-skillparts .opt[data-seg="found"]').click();
        st.found = false;
        await load();
        await v.locator(".lib-skillshead").waitFor();
        assert.deepEqual((await parts(page)).map(([k]) => k), ["router", "library", "discover"]);
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.skillPart")), "found");

        // an empty library offers what the agents have
        st.found = true;
        st.empty = true;
        await load();
        await v.locator('.lib-skillparts .opt[data-seg="library"]').click();
        await v.locator(".lib-todiscover").waitFor();
        assert.equal((await parts(page))[1][1], w("In the library"));
        const go = v.locator(".lib-tofound");
        assert.equal((await go.textContent()).trim(), w("In your agents") + " · 2");
        await go.click();
        await v.locator(".lib-found").first().waitFor();
        assert.equal(await v.locator('.lib-skillparts .opt[data-seg="found"]').getAttribute("aria-pressed"), "true");

        // no agent here: no agents' part
        st.agentless = true;
        await load();
        assert.deepEqual((await parts(page)).map(([k]) => k), ["router", "library", "discover"]);
        assert.deepEqual(errors, []);
      });
    }
    // the library changed meanwhile (an agent brought a skill in), so coming
    // back to the page redraws it: when that is before the scroll that
    // brought Discover into sight is heard, the segment stays there
    await t.test("zh 390: a redraw before the scroll is heard", async () => {
      const st = { found: true, empty: false, agentless: false, web: true };
      const ctx = await browser.newContext({ viewport: { width: 390, height: 900 }, reducedMotion: "reduce", colorScheme: "dark" });
      await ctx.addInitScript(() => {
        localStorage.setItem("magpie.libTab", "skills");
        addEventListener("scroll", (e) => { if (!window.heard && e.target.matches?.(".lib-skillparts")) e.stopImmediatePropagation(); }, true);
      });
      t.after(() => ctx.close());
      const page = await ctx.newPage();
      page.setDefaultTimeout(15000);
      await page.route("**/*", server("zh", "dark", st));
      const v = page.locator("#view-library");
      const redraw = async (pdf) => {
        st.pdf = pdf;
        await page.evaluate(() => { window.dispatchEvent(new Event("focus")); });
        await page.waitForFunction(() => !first.isConnected && document.querySelector("#view-library .lib-skillparts"));
        await settled(page);
      };
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      await v.locator('.lib-skillparts .opt[data-seg="discover"]').click();
      await v.locator('.mk[data-market="skills"] .mk-card').first().waitFor();
      await page.waitForFunction(() => {
        window.first = document.querySelector("#view-library .lib-skillparts");
        return first.scrollLeft > 0 && first.querySelector('.on[data-seg="discover"]');
      });
      await redraw("Read any PDF");
      assert.deepEqual(await laidOut(page), [], "redrawn with the scroll unheard");
      // the first bar's scroll, heard once it is gone
      await page.evaluate(() => { heard = true; first.dispatchEvent(new Event("scroll")); heard = false; first = document.querySelector("#view-library .lib-skillparts"); });
      await redraw("Read every PDF");
      assert.deepEqual(await laidOut(page), [], "redrawn after a gone segment's scroll");
    });
  });
}
