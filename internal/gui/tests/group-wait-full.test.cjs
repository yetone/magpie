// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group can keep a request waiting for a member that is only at
// its requests at once, instead of handing it to the next member (Goodwu
// on Discord: ZCode's quota to spend, Codex's kept for other work). The
// row sits under the editor's Advanced, off for a group that never set
// it; picked, it is saved as waitFull, the fold opens on it next time,
// the group's card says so, and a save that doesn't touch it keeps it.
// Manual, which sends to one member, has no such row. In five languages,
// Chromium and WebKit, at 1100 and 420, with no native select and nothing
// past the window's side.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "zc/glm", name: "glm", providerName: "ZCode", icon: "generic" },
  { id: "cx/gpt", name: "gpt", providerName: "Codex", icon: "generic" },
];
const members = models.map((m) => m.id);

function serve(lang, posts, st) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  const groups = () => ({
    models, pools: [], deciders: [], found: true, defaults: { sink: false, firstToken: 0, patience: 0 },
    groups: [{ id: "sol", name: "Sol", members, routing: st.routing, pick: st.routing === "manual" ? members[0] : "", ready: true, memberInfo: members.map((id) => ({ id, ready: true })), ...st.group }],
  });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/plan") return json({});
    if (url.pathname.startsWith("/api/groups/") && r.request().method() !== "GET") {
      const body = JSON.parse(r.request().postData() || "{}");
      posts.push({ path: url.pathname, body });
      if (url.pathname === "/api/groups/save") st.group = { waitFull: !!body.waitFull, note: body.note || "" };
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
    test(`${engine} ${lang} ${width}: a group waits for a full member when told to`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width, height: 2000 }, reducedMotion: "reduce" })).newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-group-wait-full.png`), fullPage: true });
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [], st = { routing: "", group: {} };
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts, st));
      await page.goto("http://magpie.test/?view=groups");
      const card = page.locator(".rt-group", { hasText: "Sol" });
      await card.waitFor();
      const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
      // at 420 the page runs past the window's foot, and WebKit doesn't
      // scroll the page's own scroller to a click: wheel it into view
      const reach = async (loc) => {
        await loc.waitFor();
        await page.mouse.move(width / 2, 600);
        for (let i = 0; i < 30; i++) {
          const b = await loc.boundingBox();
          const foot = await page.evaluate(() => document.querySelector(".view-foot")?.getBoundingClientRect().top ?? 2000);
          if (b && b.y >= 0 && b.y + b.height <= Math.min(foot, 2000)) return loc;
          await page.mouse.wheel(0, b && b.y < 0 ? -400 : 400);
          await page.waitForTimeout(50);
        }
        return loc;
      };
      const on = async (row) => (await row.locator(".opt.on").textContent()).trim();
      const ed = page.locator(".rt-gedit");
      const adv = ed.locator(".rt-gadv");
      const label = await tr("Member at its limit");
      const wLab = ed.locator("label", { hasText: new RegExp(`^${label}$`) });
      const row = wLab.locator("xpath=following-sibling::div[1]");
      const edit = async () => {
        await (await reach(card.locator("button", { hasText: await tr("Edit") }))).click();
        await adv.waitFor({ state: "attached" });
      };
      const save = async () => {
        await (await reach(ed.locator("button.primary", { hasText: await tr("Save") }))).click();
        await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
        return posts.filter((p) => p.path === "/api/groups/save").at(-1).body;
      };
      const hintOn = await tr("When a member's requests at once are all out, the request waits for it, within its queue size and queue wait. The next member is asked once those run out, or once the member fails or rests.");
      const hintOff = await tr("When a member's requests at once are all out, the request goes to the next member with room.");
      const tag = card.locator(".tag.waitfull");

      // a group that never set it: Advanced folded, the row on Next member
      assert.equal(await tag.count(), 0, "no tag while it is off");
      await edit();
      assert.equal(await adv.evaluate((e) => e.open), false, "Advanced opens on its own only for a value set");
      await adv.locator(":scope > summary").click();
      await reach(row);
      assert.equal(await on(row), await tr("Next member"));
      assert.equal((await row.locator(".hint").textContent()).trim(), hintOff);
      assert.equal(await page.locator("select").count(), 0, "no native select");

      // picked, its hint says what it does, and it is saved
      await (await reach(row.locator(".opt", { hasText: new RegExp(`^${await tr("Waits for it")}$`) }))).click();
      assert.equal(await on(row), await tr("Waits for it"));
      assert.equal((await row.locator(".hint").textContent()).trim(), hintOn);
      const fits = () => page.evaluate(() => document.scrollingElement.scrollWidth <= document.scrollingElement.clientWidth
        && [...document.querySelectorAll(".rt-gedit .segs")].every((s) => s.getBoundingClientRect().right <= innerWidth + 0.5));
      assert.equal(await fits(), true, "the editor fits at " + width);
      assert.equal((await save()).waitFull, true);

      // the card says so; opened again, Advanced is open on it
      await tag.waitFor();
      assert.equal((await tag.textContent()).trim(), await tr("Waits for a full member"));
      await edit();
      assert.equal(await adv.evaluate((e) => e.open), true, "Advanced open on a value set");
      assert.equal(await on(await reach(row)), await tr("Waits for it"));
      // saved again without touching it, it is kept
      assert.equal((await save()).waitFull, true, "saved again untouched, it is kept");

      // back to Next member: saved off
      await edit();
      await (await reach(row.locator(".opt", { hasText: new RegExp(`^${await tr("Next member")}$`) }))).click();
      assert.equal((await save()).waitFull, false);
      await page.waitForFunction(() => !document.querySelector(".rt-group .tag.waitfull"));

      // Manual sends to one member: no row, no tag
      st.routing = "manual";
      st.group = { waitFull: true };
      await page.reload();
      await card.waitFor();
      assert.equal(await tag.count(), 0, "no tag under Manual");
      await edit();
      if (!(await adv.evaluate((e) => e.open))) await adv.locator(":scope > summary").click();
      assert.equal(await wLab.isVisible(), false, "no row under Manual");
      assert.equal(await row.isVisible(), false, "no row under Manual");

      const missing = await page.evaluate(() => [
        "Member at its limit", "Next member", "Waits for it", "Waits for a full member",
        "When a member's requests at once are all out, the request waits for it, within its queue size and queue wait. The next member is asked once those run out, or once the member fails or rests.",
        "When a member's requests at once are all out, the request goes to the next member with room.",
      ].flatMap((k) => ["zh", "zh-TW", "ja", "de"].filter((l) => !I18N[l][k]).map((l) => l + ": " + k)));
      assert.deepEqual(missing, [], "every string has its zh, zh-TW, ja and de");
      assert.deepEqual(errors, []);
    });
  }
}
