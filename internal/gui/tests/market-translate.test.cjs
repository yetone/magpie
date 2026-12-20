// Run with Node's test runner and Playwright on the module path; see README.md.
// The market's descriptions follow the GUI's language (Yi_timeL on X):
// in English nothing is asked; in another language the cards the reader
// can see are asked for, a few at a time, while the original shows; the
// translation then takes its place in the same height, and a failed ask
// leaves the original. A narrow window, both engines.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/tester";
const skills = Array.from({ length: 60 }, (_, i) => ({
  id: `o${i}/skills/s${i}`, name: `s${i}`, source: `o${i}/skills`, skillId: `s${i}`, installs: 5000 - i, icon: "",
  description: `Skill number ${i} reads files and writes a short report about what it found in them.`,
}));
const servers = Array.from({ length: 40 }, (_, i) => ({
  id: `io.github.o${i}/m${i}`, name: `m${i}`, title: `Server ${i}`, description: `Server number ${i} talks to a service.`, transport: "stdio", runs: "npx", inputs: [],
}));
const zh = (s) => `第${s.match(/\d+/)[0]}号：${s}`;

// fake: asks, each {lang, items}; answer(body) is the reply, or a
// promise of it
function serve(lang, fake) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") {
      return json({
        dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
        agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
        instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
      });
    }
    if (url.pathname === "/api/library/market/servers") return json({ items: structuredClone(servers) });
    if (url.pathname === "/api/library/market/skills") return json({ items: structuredClone(skills) });
    if (url.pathname === "/api/library/market/about") return json({});
    if (url.pathname === "/api/library/market/translate") {
      const body = route.request().postDataJSON();
      fake.asks.push(body);
      const r = await fake.answer(body);
      return r.status ? route.fulfill({ status: r.status, body: r.body || "" }) : json(r);
    }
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

async function open(t, engine, lang, kind, fake) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const context = await browser.newContext({ viewport: { width: 520, height: 760 }, reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  // the asks answered, and the page past what it does with the answer
  let answered = 0;
  page.on("requestfinished", (r) => { if (r.url().includes("/api/library/market/translate")) answered++; });
  const settled = async () => {
    for (let i = 0; i < 100 && answered < fake.asks.length; i++) await page.waitForTimeout(50);
    await page.evaluate(() => new Promise((ok) => setTimeout(() => requestAnimationFrame(() => requestAnimationFrame(ok)))));
  };
  await page.route("**/*", serve(lang, fake));
  // the market is the tab's Discover part
  await page.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.mcpPart", "discover"); localStorage.setItem("magpie.skillPart", "discover"); } catch {} }, kind);
  await page.goto("http://magpie.test/?view=library");
  const box = page.locator(`#view-library .mk[data-market="${kind}"]`);
  await box.locator(".mk-card").first().waitFor();
  return { page, box, errors, settled };
}

// the cards' descriptions, heights and whether each is within reach of
// the window (the 200px the page asks ahead of the reader)
const look = (box) => box.locator(".mk-card").evaluateAll((cs) => {
  return cs.map((c) => {
    // (the page ends above a phone's tab bar, so its own foot, not the window's)
    const foot = Math.min(window.innerHeight, c.closest("main.view")?.getBoundingClientRect().bottom ?? window.innerHeight);
    const r = c.getBoundingClientRect();
    const d = c.querySelector(".mk-desc");
    return { id: c.dataset.id, text: d.textContent, title: d.title, h: r.height, near: r.top < foot + 200 && r.bottom > -200 };
  });
});

const scrollDown = async (page, box) => {
  await box.hover();
  for (let i = 0; i < 4; i++) await page.mouse.wheel(0, 600);
  await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine} en: the market's descriptions are shown as they are, and nothing is asked`, async (t) => {
    const fake = { asks: [], answer: () => ({ texts: [] }) };
    const { page, box, errors } = await open(t, engine, "en", "skills", fake);
    await scrollDown(page, box);
    // past the page's 150ms gathering, with room
    await page.waitForTimeout(800);
    assert.deepEqual(fake.asks, []);
    const cards = await look(box);
    assert.equal(cards[0].text, skills[0].description);
    assert.deepEqual(errors, []);
  });

  test(`${engine} zh: the skills seen are asked for, the original shows meanwhile, and the translation takes its place in the same height`, async (t) => {
    let release;
    const held = new Promise((ok) => { release = ok; });
    const fake = { asks: [], answer: async (b) => { await held; return { texts: b.items.map((it) => zh(it.text)) }; } };
    const { page, box, errors } = await open(t, engine, "zh", "skills", fake);
    await (async () => { for (let i = 0; i < 100 && !fake.asks.length; i++) await page.waitForTimeout(50); })();
    assert(fake.asks.length, "nothing was asked");
    const before = await look(box);
    const asked = fake.asks.flatMap((a) => a.items);
    assert(fake.asks.every((a) => a.lang === "zh" && a.items.length <= 20));
    // only what is within reach: never the whole list
    assert(asked.length < skills.length, `asked for ${asked.length}`);
    const near = new Set(before.filter((c) => c.near).map((c) => skills.find((s) => s.id === c.id).description));
    for (const it of asked) {
      assert(near.has(it.text), `asked for one out of sight: ${it.text}`);
      // the public name and text only
      assert.deepEqual(Object.keys(it).sort(), ["name", "text"]);
      assert.equal(it.name, skills.find((s) => s.description === it.text).name);
    }
    // while it's on its way, the original
    assert.equal(before[0].text, skills[0].description);

    release();
    await page.waitForFunction((want) => document.querySelector("#view-library .mk-card .mk-desc")?.textContent === want, zh(skills[0].description));
    const after = await look(box);
    for (const it of asked) {
      const i = skills.findIndex((s) => s.description === it.text);
      assert.equal(after[i].text, zh(it.text));
      // and says on hover it was translated, and where that is turned off
      assert.equal(after[i].title, zh(it.text) + "\n\n" + "由模型翻译。可在 设置 › 模型 › 高级 › 翻译 关闭。");
      assert.equal(after[i].h, before[i].h, `card ${i} changed height`);
    }

    // further down, the newly seen ones, and none asked twice
    const n = fake.asks.length;
    await scrollDown(page, box);
    for (let i = 0; i < 100 && fake.asks.length === n; i++) await page.waitForTimeout(50);
    assert(fake.asks.length > n, "scrolling asked for nothing");
    const texts = fake.asks.flatMap((a) => a.items.map((it) => it.text));
    assert.equal(new Set(texts).size, texts.length, "a text was asked twice");
    assert.deepEqual(errors, []);
  });

  test(`${engine} zh: a failed ask leaves the servers' originals`, async (t) => {
    const fake = { asks: [], answer: () => ({ status: 500, body: "no model" }) };
    const { page, box, errors, settled } = await open(t, engine, "zh", "mcp", fake);
    for (let i = 0; i < 100 && !fake.asks.length; i++) await page.waitForTimeout(50);
    assert(fake.asks.length, "nothing was asked");
    await settled();
    const cards = await look(box);
    assert.equal(cards[0].text, servers[0].description);
    assert.equal(cards[0].title, servers[0].description);
    assert(fake.asks[0].items.some((it) => it.name === "Server 0" && it.text === servers[0].description));
    assert.deepEqual(errors, []);
  });

  test(`${engine} zh: an answer with nothing translated leaves the originals`, async (t) => {
    const fake = { asks: [], answer: (b) => ({ texts: b.items.map(() => "") }) };
    const { page, box, errors, settled } = await open(t, engine, "zh", "skills", fake);
    for (let i = 0; i < 100 && !fake.asks.length; i++) await page.waitForTimeout(50);
    assert(fake.asks.length, "nothing was asked");
    await settled();
    assert.equal((await look(box))[1].text, skills[1].description);
    assert.deepEqual(errors, []);
  });
}
