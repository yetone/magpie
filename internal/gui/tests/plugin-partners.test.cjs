// Run with Node's test runner and Playwright on the module path; see README.md.
// Discover's Partners (yetone: 在插件页也增加一个赞助位…有些合作方不是做 LLM
// provider 的): the sponsors whose product is a plugin, first on the page
// under the add sheet's heading and its Become a sponsor. Who they are
// comes from usemagpie.ai through /api/providers' pluginPartners
// (provider.PluginPartners); one that names its languages is listed in
// those only, and its tagline is its own in the page's language, else its
// English one, on a quiet second line. They split one strip evenly,
// filled to its edge. Each row has the plugin's one button (Install,
// Installed), its site's host beside its name through usemagpie.ai/go, and opens
// the plugin's page. Counted as the add sheet's: shown once a showing,
// opened when opened; an install magpie counts itself (provider.AddPlugin),
// and the page's own openings are counted (provider.CountPage),
// so the page says nothing of it. A kind picked lists the partners of that
// kind, a source picked none, a search those it matches; with no partner
// there is no section. Every language, both engines, 980px and 420px; the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

// A click as a reader's: a control out of the window is wheeled into it
// first. The page puts back a scroll that isn't the reader's, Playwright's
// own at a press among them, so at 420px the Origin menu opened by a bar
// under the window, and a press on Install went unanswered (#11744). One in the
// window is pressed where it is: reach would take the bar held at the top
// for one under itself.
async function press(page, l) {
  await l.waitFor({ state: "visible" });
  const seen = await l.evaluate((e) => {
    const r = e.getBoundingClientRect(), hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
    return r.top >= 0 && r.bottom <= innerHeight && !!hit && (hit === e || e.contains(hit));
  });
  if (!seen) await reach(page, l);
  await l.click();
}

const assets = path.resolve(__dirname, "../assets");

const pluginPartners = [
  { id: "notes", name: "Notes Sync", plugin: "@notes/magpie-sync", icon: "generic",
    notes: { en: "Your notes, in every agent", zh: "笔记进每个 agent", ja: "どのエージェントにもノートを" },
    website: "https://usemagpie.ai/go/notes/site", siteHost: "notes.example" },
  { id: "lens", name: "Lens", plugin: "lens-plugin", icon: "generic", notes: { en: "See every request" } },
  { id: "zhonly", name: "China Only", plugin: "zh-plugin", icon: "generic", langs: ["zh"], notes: { en: "Mainland tools", zh: "国内工具" } },
  { id: "have", name: "Have It", plugin: "have-plugin", icon: "generic" },
];
const listings = [
  { package: "@notes/magpie-sync", name: "Notes Sync", kind: "tools", summary: { en: "Notes for agents" }, npm: { version: "1.0.0", weekly: 10 } },
  { package: "agent-plugin", name: "Some Agent", kind: "agent", summary: { en: "An agent" }, npm: { version: "1.0.0", weekly: 20 } },
  { package: "have-plugin", name: "Have It", kind: "middleware", summary: { en: "A middleware" }, npm: { version: "1.0.0", weekly: 5 } },
];
const npm = Object.fromEntries(listings.map((l) => [l.package, l.npm]));

function server(lang, opts) {
  const state = { bun: true, bunVersion: "1.3.0", plugins: [{ spec: "have-plugin", version: "1.0.0", providers: [], moved: [] }] };
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/api/partner") {
      const c = req.postDataJSON();
      opts.counted.push(c);
      // shown, they are new no more (provider.NoticePartners)
      if (c.what === "shown") opts.partners = opts.partners.map((p) => (c.ids.includes(p.id) ? { ...p, new: false } : p));
      return route.fulfill({ status: 204, body: "" });
    }
    if (url.pathname === "/api/page") { opts.pages.push(req.postDataJSON()); return route.fulfill({ status: 204, body: "" }); }
    if (url.pathname === "/api/open") { opts.opened.push(req.postDataJSON()?.url); return json({}); }
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [], ...(opts.partners.length && { pluginPartners: opts.partners }) });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins") return json(state);
    if (url.pathname === "/api/plugins/listings") return json({ listings });
    if (url.pathname === "/api/plugins/github") return json({ listings: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname === "/api/plugins/add") {
      const spec = req.postDataJSON()?.spec;
      opts.added.push(spec);
      state.plugins.push({ spec, version: "0.1.0", providers: [], moved: [] });
      return json(state);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the rows each language lists, and Notes Sync's and Lens's taglines there
const L = {
  en: { rows: ["Notes Sync", "Lens", "Have It"], notes: ["Your notes, in every agent", "See every request"] },
  zh: { rows: ["Notes Sync", "Lens", "China Only", "Have It"], notes: ["笔记进每个 agent", "See every request", "国内工具"] },
  "zh-TW": { rows: ["Notes Sync", "Lens", "China Only", "Have It"], notes: ["笔记进每个 agent", "See every request", "国内工具"] },
  ja: { rows: ["Notes Sync", "Lens", "Have It"], notes: ["どのエージェントにもノートを", "See every request"] },
  de: { rows: ["Notes Sync", "Lens", "Have It"], notes: ["Your notes, in every agent", "See every request"] },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Discover lists the plugins' partners first", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) for (const width of [980, 420]) {
      await t.test(lang + " " + width, async () => {
        const w = L[lang];
        const opts = { partners: pluginPartners, counted: [], opened: [], added: [], pages: [] };
        const page = await (await browser.newContext({ viewport: { width, height: 820 } })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, opts));
        await page.goto("http://magpie.test/?view=plugins");
        const view = page.locator("#view-plugins");
        const sec = view.locator(".pm-partners");
        // npm's answers in, so the buttons say what they will
        await view.locator('.pm-card[data-pkg="agent-plugin"] .pm-act.get').waitFor();
        await sec.waitFor();
        const tr = (k) => page.evaluate((k) => t(k), k);

        // first in Discover, under the add sheet's heading and its way to join
        assert.equal(await view.locator(".pm-body > *").first().evaluate((e) => e.classList.contains("pm-partners")), true, "first");
        assert.equal(await sec.locator(".pm-sechead h3").textContent(), await tr("Partners"));
        assert.equal((await sec.locator(".sponsor-me").textContent()).trim(), await tr("Become a sponsor"));

        // its rows: in the page's language only, the tagline on a second line
        const rows = sec.locator(".pm-prow");
        assert.deepEqual(await rows.locator(".pm-rwho b").allTextContents(), w.rows);
        assert.deepEqual(await rows.locator(".pm-rwho span").allTextContents(), w.notes);
        const look = await rows.evaluateAll((rs) => rs.map((r) => ({ over: r.scrollWidth > r.clientWidth + 1, h: r.getBoundingClientRect().height, right: r.getBoundingClientRect().right })));
        for (const l of look) {
          assert.equal(l.over, false, "row overflows");
          assert(l.h <= 72, "row " + l.h + "px tall");
          assert(l.right <= width, "row past the window");
        }
        // one strip they split evenly, filled to its right edge however
        // many there are (yetone: 这里的样式有点丑, design A): no half of it
        // left empty
        const fill = await sec.locator(".pm-plist").evaluate((box) => {
          const b = box.getBoundingClientRect();
          const rs = [...box.children].map((r) => r.getBoundingClientRect());
          const first = rs.filter((r) => Math.abs(r.top - rs[0].top) < 1);
          return { gap: b.right - 1 - Math.max(...first.map((r) => r.right)), widths: first.map((r) => Math.round(r.width)) };
        });
        assert(Math.abs(fill.gap) <= 1, "the strip's right " + fill.gap + "px empty");
        assert(Math.max(...fill.widths) - Math.min(...fill.widths) <= 1, "split unevenly: " + fill.widths);
        assert(await view.evaluate((v) => v.scrollWidth <= v.clientWidth + 1), "page scrolls sideways");
        // each its plugin's one button
        const row = (name) => rows.filter({ has: page.locator(".pm-rwho b", { hasText: name }) });
        assert.equal((await row("Lens").locator(".pm-act").textContent()).trim(), await tr("Install"));
        assert.equal((await row("Have It").locator(".pm-act").textContent()).trim(), await tr("Installed"));

        // counted shown once, however often the page is drawn
        const shown = () => opts.counted.filter((c) => c.what === "shown");
        for (let i = 0; i < 80 && !shown().length; i++) await page.waitForTimeout(25);
        assert.deepEqual(shown(), [{ what: "shown", ids: pluginPartners.filter((p) => w.rows.includes(p.name)).map((p) => p.id) }]);

        // a kind picked: the partners of that kind; another: none
        const kinds = view.locator(".pm-kinds .opt");
        await kinds.filter({ hasText: await tr("Tools") }).click();
        // the bar glides to the top first (pluginglide.js)
        await page.waitForFunction(() => !window.pmGlide?.busy);
        assert.deepEqual(await rows.locator(".pm-rwho b").allTextContents(), ["Notes Sync"]);
        await kinds.filter({ hasText: await tr("Agents") }).click();
        await page.waitForFunction(() => !window.pmGlide?.busy);
        await view.locator(".pm-sec[data-kind=ag]").waitFor();
        assert.equal(await sec.count(), 0, "a kind no partner is");
        await kinds.first().click();
        await page.waitForFunction(() => !window.pmGlide?.busy);
        await sec.waitFor();
        assert.equal(shown().length, 1, "counted again on a redraw");
        // the page's opening counted once (provider.CountPage), not each redraw
        assert.deepEqual(opts.pages, [{ page: "plugins" }]);
        // an origin picked: none
        await press(page, view.locator(".pm-bar .pm-pop").first());
        await page.locator(".proto-menu .pm-item", { hasText: await tr("Other authors") }).click();
        await page.locator(".proto-menu").waitFor({ state: "hidden" }).catch(() => {});
        assert.equal(await sec.count(), 0, "an origin picked");
        await press(page, view.locator(".pm-bar .pm-pop").first());
        await page.locator(".proto-menu .pm-item").first().click();
        await page.locator(".proto-menu").waitFor({ state: "hidden" }).catch(() => {});
        await sec.waitFor();
        // Not installed only: a partner whose plugin is installed goes
        const only = async () => {
          await press(page, view.locator(".pm-bar .pm-pop").first());
          await page.locator(".proto-menu .pm-item", { hasText: await tr("Not installed only") }).click();
          await page.locator(".proto-menu").waitFor({ state: "hidden" }).catch(() => {});
        };
        await only();
        await page.waitForFunction(() => ![...document.querySelectorAll("#view-plugins .pm-prow b")].some((b) => b.textContent === "Have It"));
        assert.deepEqual(await rows.locator(".pm-rwho b").allTextContents(), w.rows.filter((n) => n !== "Have It"));
        await only();
        await page.waitForFunction(() => [...document.querySelectorAll("#view-plugins .pm-prow b")].some((b) => b.textContent === "Have It"));

        // a search: the partners it matches, by tagline too
        const q = view.locator(".pm-find input");
        await q.fill(w.notes[0].split(/[ ,]/)[0].slice(0, 6));
        await page.waitForFunction(() => document.querySelectorAll("#view-plugins .pm-partners .pm-prow").length === 1);
        assert.deepEqual(await rows.locator(".pm-rwho b").allTextContents(), ["Notes Sync"]);
        await q.fill("zzqq-nothing");
        await view.locator(".pm-sec").first().waitFor();
        assert.equal(await sec.count(), 0, "a search no partner matches");
        await q.fill("");
        await sec.waitFor();

        // its site, through usemagpie.ai/go, opens no page of its own
        // its site's host, read beside its name
        assert.equal((await row("Notes Sync").locator(".pm-pname .pm-psite").textContent()).trim(), "notes.example");
        assert.equal(await row("Lens").locator(".pm-psite").count(), 0, "no site, no link");
        await press(page, row("Notes Sync").locator(".pm-psite"));
        assert.equal(await row("Notes Sync").locator(".pm-psite").getAttribute("title"), "notes.example");
        for (let i = 0; i < 80 && !opts.opened.length; i++) await page.waitForTimeout(25);
        assert.deepEqual(opts.opened, ["https://usemagpie.ai/go/notes/site"]);
        assert.equal(await page.locator(".pm-detail").count(), 0);

        // Install installs it, and the page counts nothing for it
        await press(page, row("Lens").locator(".pm-act"));
        const installed = await tr("Installed");
        await page.waitForFunction(([n, s]) => [...document.querySelectorAll("#view-plugins .pm-prow")].some((r) => r.querySelector(".pm-rwho b").textContent === n && r.querySelector(".pm-act").textContent.trim() === s), ["Lens", installed]);
        assert.deepEqual(opts.added, ["lens-plugin"]);
        assert.equal(opts.counted.filter((c) => c.what === "added").length, 0);

        // the row opens the plugin's page, counted
        await press(page, row("Notes Sync").locator(".pm-rwho b"));
        await page.locator(".pm-detail").waitFor();
        assert.deepEqual(opts.counted.filter((c) => c.what === "opened"), [{ what: "opened", ids: ["notes"] }]);
        // the page shown again: counted shown again, once
        await page.evaluate(() => window.loadPlugins());
        for (let i = 0; i < 80 && shown().length < 2; i++) await page.waitForTimeout(25);
        assert.equal(shown().length, 2, "a new showing counts again");
        assert.deepEqual(shown()[1], shown()[0]);
        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }
  });

  // a partner Discover hasn't shown, whose plugin isn't installed, dots
  // Plugins in the sidebar and Discover under it (yetone: 插件有新的赞助商上线
  // 的时候…在侧边栏有一个小点), the still dot an update has, until Discover
  // shows it; read again, the list says it was shown. 1280 has the
  // sidebar, 900 the page's own tabs.
  test(engine + ": a new partner dots Plugins and Discover", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) for (const width of [1280, 900]) {
      await t.test(lang + " " + width, async () => {
        const w = L[lang];
        const fresh = pluginPartners.map((p) => ({ ...p, new: p.id !== "have" }));
        const opts = { partners: fresh, counted: [], opened: [], added: [], pages: [] };
        const ctx = await browser.newContext({ viewport: { width, height: 820 } });
        // Plugins opens on Installed, as left last time
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.pluginTab", "installed"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, opts));
        await page.goto("http://magpie.test/?view=agents");
        const nav = page.locator('#nav button[data-view="plugins"]');
        const dotted = () => nav.evaluate((b) => b.classList.contains("has-dot"));
        await page.waitForFunction(() => document.querySelector('#nav button[data-view="plugins"]')?.classList.contains("has-dot"));
        const names = w.rows.filter((n) => n !== "Have It").join(", ");
        const title = await page.evaluate((names) => t("New in Partners: {names}", { names }), names);
        assert.equal(await nav.getAttribute("title"), title);
        const side = await page.evaluate(() => document.body.classList.contains("side-nav"));
        assert.equal(side, width === 1280);
        const dot = await nav.evaluate((b) => { const s = getComputedStyle(b, "::after"); return { w: s.width, pos: s.position, anim: s.animationName }; });
        assert.deepEqual(dot, { w: side ? "6px" : "5px", pos: "absolute", anim: "none" });
        // in the colour of Providers' partner dot (yetone: 跟 provider 的提示点
        // 同样颜色), never red
        const colour = await page.evaluate(() => {
          const b = document.querySelector('#nav button[data-view="providers"]');
          const had = b.classList.contains("has-dot");
          b.classList.add("has-dot");
          const c = getComputedStyle(b, "::after").backgroundColor;
          b.classList.toggle("has-dot", had);
          const probe = document.body.appendChild(document.createElement("i"));
          probe.style.color = "var(--red)";
          const red = getComputedStyle(probe).color;
          probe.remove();
          return { c, red };
        });
        assert.equal(await nav.evaluate((b) => getComputedStyle(b, "::after").backgroundColor), colour.c);
        assert.notEqual(colour.c, colour.red);

        // opened on Installed: still new, and Discover says so
        await nav.click();
        await page.locator('#view-plugins .lib-tabs > [data-sub="installed"].on').waitFor({ state: "attached" });
        assert.equal(await dotted(), true);
        assert.equal(opts.counted.filter((c) => c.what === "shown").length, 0);
        const discover = await page.evaluate(() => t("Discover"));
        let to;
        if (side) {
          const sub = page.locator(".nav-sub .nav-s", { hasText: discover });
          await sub.locator("i.nav-new").waitFor();
          assert.equal(await sub.getAttribute("title"), title);
          const d = await sub.locator("i.nav-new").evaluate((e) => { const s = getComputedStyle(e), r = e.getBoundingClientRect(), b = e.parentElement.getBoundingClientRect(); return { w: s.width, anim: s.animationName, inside: r.right <= b.right && r.left >= b.left }; });
          assert.deepEqual(d, { w: "6px", anim: "none", inside: true });
          assert.equal(await sub.locator("i.nav-new").evaluate((e) => getComputedStyle(e).backgroundColor), colour.c);
          assert.equal(await page.locator(".nav-sub i.nav-new").count(), 1, "only Discover");
          to = sub;
        } else {
          to = page.locator('#view-plugins .lib-tabs > [data-seg="discover"]');
          const d = await to.evaluate((b) => { const s = getComputedStyle(b, "::after"); return { c: s.content, w: s.width, pos: s.position, bg: s.backgroundColor }; });
          assert.deepEqual(d, { c: '""', w: "5px", pos: "absolute", bg: colour.c });
        }

        // Discover shows them: the dots go
        await to.click();
        await page.locator("#view-plugins .pm-partners").waitFor();
        await page.waitForFunction(() => !document.querySelector('#nav button[data-view="plugins"]').classList.contains("has-dot"));
        assert.equal(await nav.getAttribute("title"), null);
        assert.equal(await page.locator(".nav-sub i.nav-new").count(), 0);
        assert.equal(await page.locator("#view-plugins.partner-new").count(), 0);
        assert.equal(await page.locator('#view-plugins .lib-tabs > [data-seg="discover"]').evaluate((b) => getComputedStyle(b, "::after").content), "none");
        assert.deepEqual(opts.counted.filter((c) => c.what === "shown").map((c) => c.ids), [pluginPartners.filter((p) => w.rows.includes(p.name)).map((p) => p.id)]);

        // read again, the list says they were shown: no dot comes back
        const read = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/providers");
        await page.goto("http://magpie.test/?view=agents");
        await read;
        await nav.waitFor();
        await page.waitForFunction(() => typeof window.pluginPartnerDot === "function");
        await page.waitForTimeout(300);
        assert.equal(await dotted(), false);
        assert.equal(await page.locator(".nav-sub i.nav-new, #view-plugins.partner-new").count(), 0);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });

  // two partners on a wide window, as in yetone's screenshot (这里的样式有点
  //丑): they split the whole strip, where they filled its left half
  // before, and a third splits it in three
  test(engine + ": a few partners fill the strip on a wide window", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) for (const n of [1, 2, 3]) {
      const opts = { partners: pluginPartners.filter((p) => !p.langs).slice(0, n), counted: [], opened: [], added: [], pages: [] };
      const page = await (await browser.newContext({ viewport: { width: 1600, height: 900 } })).newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, opts));
      await page.goto("http://magpie.test/?view=plugins");
      const strip = page.locator("#view-plugins .pm-partners .pm-plist");
      // laid out with its n rows: WebKit can show the section a frame
      // before its strip has a width
      await page.waitForFunction((n) => { const b = document.querySelector("#view-plugins .pm-partners .pm-plist"); return b && b.children.length === n && b.getBoundingClientRect().width > 300; }, n);
      const look = await strip.evaluate((box) => {
        const b = box.getBoundingClientRect();
        const rs = [...box.children].map((r) => r.getBoundingClientRect());
        return { boxW: b.width, rows: rs.map((r) => ({ top: Math.round(r.top), w: r.width, right: r.right })), right: b.right - 1 };
      });
      assert.equal(look.rows.length, n, lang + " " + n);
      assert.equal(new Set(look.rows.map((r) => r.top)).size, 1, lang + " " + n + ": one line");
      const inner = look.boxW - 2;
      for (const r of look.rows) assert(Math.abs(r.w - inner / n) <= 1, lang + " " + n + ": " + r.w + "px of " + inner);
      assert(Math.abs(Math.max(...look.rows.map((r) => r.right)) - look.right) <= 1, lang + " " + n + ": right edge empty");
      assert.deepEqual(errors, []);
      await page.context().close();
    }
  });

  // three to a row, a cell has no room for a name and a long host both: the
  // host gives way, the name is read whole (华龙算力 showed as 华龙… beside
  // magpie.hualong…, its name shorter than its host). A name longer than
  // that is cut only once none of the host is left but the site's arrow to
  // press. In every language, since the button beside them is as wide as
  // its word (AIHubMix Cloud has no room at 1200px in Japanese)
  test(engine + ": a partner's name is whole before its host is", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const site = (id) => "https://usemagpie.ai/go/" + id + "/site";
    const partners = [
      { id: "box", name: "box by Simular", plugin: "box-plugin", icon: "generic", website: site("box"), siteHost: "box.simular.ai" },
      { id: "hub", name: "AIHubMix Cloud", plugin: "hub-plugin", icon: "generic", website: site("hub"), siteHost: "aihubmix.com" },
      { id: "hualong", name: "华龙算力", plugin: "hualong-plugin", icon: "generic", website: site("hualong"), siteHost: "magpie.hualong-ai.com" },
      { id: "long", name: "A partner whose own name is longer than any cell of the strip has room for, on a wide window too", plugin: "long-plugin", icon: "generic", website: site("long"), siteHost: "long.example" },
    ];
    for (const lang of Object.keys(L)) {
      const opts = { partners, counted: [], opened: [], added: [], pages: [] };
      const page = await (await browser.newContext({ viewport: { width: 1200, height: 820 } })).newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, opts));
      await page.goto("http://magpie.test/?view=plugins");
      for (const width of [1200, 980, 420]) {
        await page.setViewportSize({ width, height: 820 });
        await page.waitForFunction((n) => { const b = document.querySelector("#view-plugins .pm-partners .pm-plist"); return b && b.children.length === n && b.getBoundingClientRect().width > 300; }, partners.length);
        const cells = await page.locator("#view-plugins .pm-partners .pm-prow").evaluateAll((rs) => rs.map((r) => {
          const top = r.querySelector(".pm-pname"), b = top.querySelector("b"), arrow = top.querySelector(".pm-psite svg").getBoundingClientRect();
          return { name: b.textContent, cut: b.scrollWidth > b.clientWidth, host: top.querySelector(".pm-psite i").getBoundingClientRect().width, over: arrow.right - top.getBoundingClientRect().right, arrow: arrow.width };
        }));
        for (const c of cells) {
          const at = lang + " " + width + ": " + c.name.slice(0, 20);
          if (c.cut) assert(c.host <= 0.5, at + " is cut beside " + c.host + "px of host");
          if (c.name === "华龙算力") assert.equal(c.cut, false, at + " is cut");
          if (c.name.length > 40) assert.equal(c.cut, true, at + " isn't cut");
          assert(c.arrow >= 9, at + ": the site's arrow " + c.arrow + "px");
          assert(c.over <= 0.5, at + ": the site " + c.over + "px past its line");
        }
      }
      assert.deepEqual(errors, []);
      await page.context().close();
    }
  });

  // a last row they don't fill (yetone: 这里的分割线怎么缺胳膊少腿的: four
  // of them, three to a row): the line over it goes from one side of the
  // strip to the other, and its last cell has a right side, in line with the
  // one above it; a cell pointed at keeps its lines. Read off the picture,
  // at every width that wraps them differently, light and dark
  test(engine + ": the lines between partners are whole", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const many = Array.from({ length: 7 }, (_, i) => ({ id: "p" + i, name: "Partner " + i, plugin: "p" + i + "-plugin", icon: "generic", notes: { en: "Tagline " + i } }));
    let short = 0;
    for (const theme of ["light", "dark"]) for (const width of [1600, 1240, 980, 420]) {
      const opts = { partners: many, counted: [], opened: [], added: [], pages: [] };
      const page = await (await browser.newContext({ viewport: { width, height: 900 }, colorScheme: theme })).newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server("en", opts));
      await page.goto("http://magpie.test/?view=plugins");
      const strip = page.locator("#view-plugins .pm-partners .pm-plist");
      // the providers read, and the page drawn with them; the theme after,
      // or the settings read would put theirs back
      await strip.waitFor();
      await page.evaluate((th) => { document.documentElement.dataset.theme = th; }, theme);
      for (const n of [1, 2, 3, 4, 5, 6, 7]) {
        const at = theme + " " + width + " " + n;
        opts.partners = many.slice(0, n);
        await page.evaluate((list) => { providers.pluginPartners = list; return window.loadPlugins(); }, opts.partners);
        await page.waitForFunction((n) => { const b = document.querySelector("#view-plugins .pm-partners .pm-plist"); return b && b.children.length === n && b.getBoundingClientRect().width > 300; }, n);
        for (const hover of [false, true]) {
          // the second of them, or the only one: a line on its left and right
          if (hover) await strip.locator(".pm-prow").nth(n > 1 ? 1 : 0).hover();
          else await page.mouse.move(0, 0);
          const shot = (await strip.screenshot({ animations: "disabled" })).toString("base64");
          const look = await strip.evaluate(async (box, shot) => {
            const img = new Image();
            img.src = "data:image/png;base64," + shot;
            await img.decode();
            const c = Object.assign(document.createElement("canvas"), { width: img.width, height: img.height });
            const g = c.getContext("2d");
            g.drawImage(img, 0, 0);
            const px = (x, y) => [...g.getImageData(x, y, 1, 1).data].slice(0, 3);
            const probe = box.appendChild(document.createElement("i"));
            probe.style.color = "var(--line)";
            const line = getComputedStyle(probe).color.match(/\d+/g).slice(0, 3).map(Number);
            probe.remove();
            const isLine = (x, y) => px(x, y).every((v, i) => Math.abs(v - line[i]) <= 3);
            // the pixel the line is on, whichever side of a fraction it fell
            const b = box.getBoundingClientRect();
            const on = (x, y, dx, dy) => [-1, 0, 1].some((d) => isLine(x + dx * d, y + dy * d));
            const cols = {};
            const rs = [...box.children].map((r) => r.getBoundingClientRect());
            const last = rs.at(-1), gaps = [];
            for (const top of [...new Set(rs.map((r) => r.top))].slice(1)) {
              const y = Math.round(top - b.top) - 1;
              for (let x = 2; x < img.width - 2; x++) if (!on(x, y, 0, 1)) { gaps.push("no line over the row at " + x + "," + y + " of " + img.width); break; }
            }
            // a cell's right side: the next one's left, or the last one's own
            rs.forEach((r, i) => {
              if (b.right - r.right < 3) return;
              const x = Math.round(r.right - b.left);
              for (let y = Math.round(r.top - b.top) + 2; y < Math.min(img.height - 2, r.bottom - b.top - 2); y++) if (!on(x, y, 1, 0)) { gaps.push("no line right of " + i + " at " + x + "," + y); break; }
              const at = [-1, 0, 1].map((d) => x + d).filter((x) => isLine(x, Math.round(r.top - b.top) + 3)).join();
              if (at !== (cols[x] ??= at)) gaps.push("the line right of " + i + " is at " + at + ", above it at " + cols[x]);
            });
            // and none where two rows or cells don't meet: the empty rest
            const empty = b.right - last.right > 3;
            if (empty && isLine(Math.round((last.right + b.right) / 2 - b.left), Math.round((last.top + last.bottom) / 2 - b.top))) gaps.push("a line in the empty rest");
            if (new Set(rs.map((r) => r.top)).size === 1 && isLine(Math.round(rs[0].left - b.left + rs[0].width / 2), 2)) gaps.push("a second line under the strip's top");
            return { gaps, empty, dark: line[0] < 128, over: [...box.children].some((r) => r.scrollWidth > r.clientWidth + 1) || box.scrollWidth > box.clientWidth };
          }, shot);
          assert.deepEqual(look.gaps, [], at + (hover ? " hovered" : ""));
          assert.equal(look.over, false, at + ": overflows");
          assert.equal(look.dark, theme === "dark", at + ": the theme isn't on");
          if (look.empty && !hover) short++;
        }
      }
      assert.deepEqual(errors, []);
      await page.context().close();
    }
    assert(short >= 4, "only " + short + " last rows not filled: the case isn't tested");
  });

  test(engine + ": with no partner there is no section", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      const opts = { partners: [], counted: [], opened: [], added: [], pages: [] };
      const page = await (await browser.newContext({ viewport: { width: 980, height: 820 } })).newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, opts));
      await page.goto("http://magpie.test/?view=plugins");
      const view = page.locator("#view-plugins");
      await view.locator('.pm-card[data-pkg="agent-plugin"] .pm-act.get').waitFor();
      assert.equal(await view.locator(".pm-partners").count(), 0);
      assert.deepEqual(opts.counted, []);
      assert.deepEqual(errors, []);
      await page.context().close();
    }
  });
}
