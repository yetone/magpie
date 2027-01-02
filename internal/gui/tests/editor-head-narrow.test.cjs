// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider's editor on a phone's folded screen (jimlee0824v2 on X): the
// head kept its name, its plan, its site and its switch on one line, so the
// plan wrapped word by word and the switch ran off the side. In a narrow
// window the name and the switch are one line and the plan and the site the
// next, everything within the dialog; a wide one keeps the one line. Every
// kind of head: a preset with a plan's note, a partner with its own, a
// custom one with a long name and no note, one being added. In Chromium and
// WebKit. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const own = (id, name, preset) => ({
  id, name, icon: "generic", preset, chat: `https://${id}.example.com/v1`, responses: "", anthropic: "", catalog: "",
  models: [{ id: "m-1", name: "m-1", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
});
const presets = [
  { id: "nexus", name: "Nexus Auto", icon: "generic", kind: "vendor", note: "Pro, Team, Enterprise", website: "https://console.nexus-auto.example.com", chat: "https://nexus.example.com/v1", added: true },
  { id: "partner", name: "Partner Relay", icon: "generic", kind: "partner", notes: { en: "Every model on one key, billed as you go", "zh-TW": "一把金鑰用所有模型，按量計費" }, website: "https://partner.example.com", chat: "https://partner.example.com/v1", added: true },
  { id: "fresh", name: "Fresh Cloud", icon: "generic", kind: "vendor", note: "Pro, Team, Enterprise", website: "https://console.fresh-cloud.example.com", chat: "https://fresh.example.com/v1" },
];
// OpenCode Go as magpie ships it, its note the longest a preset has: it says
// where Zen's free models are listed (weixinzhuyi on Discord)
const goNote = require("node:fs").readFileSync(path.resolve(__dirname, "../../provider/presets.go"), "utf8").match(/Note:\s+"(open coding models, \$10\/month[^"]*OpenCode Zen)"/)[1];
presets.push({ id: "opencode-go", name: "OpenCode Go", icon: "opencode", kind: "relay", note: goNote, website: "https://opencode.ai/docs/go", chat: "https://opencode-go.example.com/v1", added: true });
const LONG = "My-own-relay-for-the-whole-team-in-the-other-office";
const providers = { providers: [own("nexus", "Nexus Auto", "nexus"), own("partner", "Partner Relay", "partner"), own("long", LONG, ""), own("opencode-go", "OpenCode Go", "opencode-go")], presets, excluded: [], gateway: { running: true, window: true } };

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

// the head's parts, and the width its note's text takes on one line
const read = (page) => page.evaluate(() => {
  const r = (e) => { if (!e) return null; const b = e.getBoundingClientRect(); return { top: b.top, bottom: b.bottom, left: b.left, right: b.right, width: b.width }; };
  const h = document.querySelector("#modal .editor.roomy > .ehead");
  const note = h.querySelector(".note");
  let whole = 0;
  if (note) {
    const c = note.cloneNode(true);
    c.style.cssText = "position:fixed;left:0;top:0;white-space:nowrap;width:max-content;flex:none";
    h.append(c);
    whole = c.getBoundingClientRect().width;
    c.remove();
  }
  return {
    head: r(h), dialog: r(h.closest(".dialog")), name: r(h.querySelector("b")), note: r(note), whole, site: r(h.querySelector(".site")), sw: r(h.querySelector(".pswitch")),
    kids: [...h.children].filter((e) => !e.classList.contains("grow")).map((e) => ({ what: e.className || e.tagName, ...r(e) })),
  };
});
const middle = (x) => (x.top + x.bottom) / 2;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine} ${lang}: a provider's head in a narrow window`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [300, 360, 480, 640, 1000]) {
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        for (const name of ["Nexus Auto", "Partner Relay", LONG, "OpenCode Go", "Fresh Cloud"]) {
          const at = `${width}px ${name}`;
          if (name === "Fresh Cloud") {
            await openAdd(page);
            await page.locator("#addSheet .tile", { hasText: name }).click();
          } else await page.locator(".row.provider", { has: page.locator(".name", { hasText: name }) }).click();
          await page.locator("#modal .editor.roomy > .ehead b", { hasText: name }).waitFor();
          const g = await read(page);
          if (name === "OpenCode Go") {
            const said = await page.locator("#modal .ehead .note").textContent();
            assert.ok(said.includes("OpenCode Zen") && (lang === "en") === (said === goNote), `${at}: the note says ${said}`);
          }
          for (const k of g.kids) assert.ok(k.left >= g.dialog.left && k.right <= g.dialog.right - 8, `${at}: ${k.what} runs out of the dialog: ${JSON.stringify(k)} in ${JSON.stringify(g.dialog)}`);
          for (const k of g.kids) assert.ok(k.top >= g.head.top && k.bottom <= g.head.bottom, `${at}: ${k.what} runs out of the head`);
          if (g.sw) assert.ok(middle(g.sw) >= g.name.top && middle(g.sw) <= g.name.bottom, `${at}: the switch isn't beside the name`);
          if (g.sw) assert.ok(g.sw.width >= 24, `${at}: the switch was squeezed to ${g.sw.width}`);
          if (width <= 640) {
            for (const k of [g.note, g.site]) if (k) assert.ok(k.top >= g.name.bottom - 1, `${at}: the plan and the site aren't on their own line`);
            // the whole line is the note's but for the site: it wraps only when that is too little
            if (g.note) assert.ok(g.note.width >= Math.min(g.whole, g.head.width - 36 - g.site.width - 9), `${at}: the note has ${g.note.width} of ${g.whole}`);
          } else for (const k of [g.note, g.site]) if (k) assert.ok(Math.abs(middle(k) - middle(g.name)) < 4, `${at}: a wide head is one line`);
          await page.keyboard.press("Escape");
          await page.locator("#modal .editor").waitFor({ state: "detached" });
        }
        assert.deepEqual(errors, []);
        await page.close();
      }
    });
  }
}
