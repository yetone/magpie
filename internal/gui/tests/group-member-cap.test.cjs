// Run with Node's test runner and Playwright on the module path; see README.md.
// A group's model may be held to some of the group's requests at once
// (Group.Caps, sloceanxc on X); one more goes to the next model in the
// group's order with room. The group editor's Advanced has a Requests at
// once row whose button says "No limit" until the app's menu picks a
// member; its number is asked right there, and the member's row then shows
// "2 at once", which a click edits in place (out of 1 to 1000 is refused,
// empty takes it off). Save sends the caps of the members it still has; a
// group that has one opens Advanced on it. In every language, Chromium and
// WebKit, at a wide and a narrow window; nothing sticks out of the editor,
// and no click scrolls the page.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, leftStill } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "rl/glm-5", name: "glm-5", provider: "rl", providerName: "Relay", icon: "generic" },
  { id: "rl/kimi-k2-thinking-with-a-long-name", name: "kimi-k2-thinking-with-a-long-name", provider: "rl", providerName: "Relay", icon: "generic" },
];
const BIG = "rl/kimi-k2-thinking-with-a-long-name";
const groups = (caps) => ({
  models, pools: [], accounts: {}, gatewayKeys: [],
  groups: [{ id: "work", name: "Work", members: models.map((m) => m.id), routing: "order", ready: true, accounts: [], ...(caps ? { caps } : {}),
    memberInfo: models.map((m) => ({ id: m.id, ready: true })) }],
});
const langs = ["en", "zh", "zh-TW", "ja", "de", "ko"];

function serve(lang, posts, caps) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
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
    if (url.pathname === "/api/groups") return json(groups(caps));
    // the editor's dry plan of where requests would go: a read, not a save
    if (url.pathname === "/api/groups/plan") return json({});
    if (r.request().method() !== "GET" && url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
      return json(groups(caps));
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, width, caps, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1600 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-group-member-cap.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, posts, caps));
  await page.goto("http://magpie.test/?view=groups");
  const card = page.locator(".rt-group", { hasText: "Work" });
  await card.waitFor();
  const tr = (k, v = {}) => page.evaluate(([lang, k, v]) => (lang === "en" ? k : I18N[lang][k] || k).replace(/\{(\w+)\}/g, (_, n) => v[n]), [lang, k, v]);
  await card.locator("button", { hasText: await tr("Edit") }).click();
  const ed = page.locator(".rt-gedit");
  await ed.locator(".rt-gadv").waitFor();
  return { page, ed, tr, errors, posts };
}

const option = (page, text) => page.locator("#pop:not([hidden]) #list li:not(.group)", { has: page.locator(".v", { hasText: new RegExp("^" + text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$") }) });
const saved = (posts) => posts.filter((p) => p.path === "/api/groups/save").at(-1)?.body;
const row = (page, name) => page.locator(".rt-gedit .fbrow", { has: page.locator(".n", { hasText: new RegExp("^" + name) }) });

async function save(page, tr) {
  const b = page.locator(".rt-gedit button.primary", { hasText: await tr("Save") });
  await b.scrollIntoViewIfNeeded();
  await b.click();
  await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
}

// the nearest scroller's offset: what a click must leave alone
const scrolled = (page, sel) => page.evaluate((sel) => { let e = document.querySelector(sel); while ((e = e.parentElement) && !(e.scrollHeight > e.clientHeight + 2 && getComputedStyle(e).overflowY !== "visible")); return e ? e.scrollTop : scrollY; }, sel);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: a group holds a model to some requests at once`, async (t) => {
        const { page, ed, tr, errors, posts } = await open(engine, lang, width, null, t);
        if (!(await ed.locator(".rt-gadv").evaluate((d) => d.open))) await ed.locator(".rt-gadv > summary").click();
        const label = ed.locator(".rt-gadv > .inner > label", { hasText: await tr("Requests at once") });
        await label.waitFor();
        const chip = ed.locator("button.rt-gcaps-b");
        assert.equal((await chip.textContent()).trim(), await tr("No limit"));
        assert.doesNotMatch((await chip.getAttribute("class")) || "", /\bon\b/);
        assert.equal(await ed.locator("button.rt-mcap").count(), 0, "no member shows a cap before one is set");
        assert.equal(await ed.locator("select").count(), 0);

        await reach(page, chip);
        const was = await scrolled(page, ".rt-gcaps-b");
        await chip.click();
        await option(page, "glm-5").waitFor();
        assert.equal(await scrolled(page, ".rt-gcaps-b"), was, "opening the menu scrolled the page");
        assert.deepEqual(await page.locator("#pop #list li:not(.group) .v").allTextContents(), ["glm-5", models[1].name]);
        await option(page, "glm-5").click();
        await page.waitForFunction(() => document.querySelector("#pop").hidden);
        // its number is asked where the reader is, the field focused
        const ask = ed.locator(".rt-gcaps input.rt-cap-in");
        await ask.waitFor();
        assert.equal(await ask.getAttribute("aria-label"), await tr("Requests at once for {name}", { name: "glm-5" }));
        await page.waitForFunction(() => document.activeElement?.classList.contains("rt-cap-in"));
        assert.equal(await scrolled(page, ".rt-gcaps"), was, "asking the number scrolled the page");
        await ask.fill("2");
        await ask.press("Enter");
        await chip.waitFor();
        assert.equal((await chip.textContent()).trim(), await tr("1 model limited"));
        assert.match((await chip.getAttribute("class")) || "", /\bon\b/);
        const cap = row(page, "glm-5").locator("button.rt-mcap");
        assert.equal((await cap.textContent()).trim(), await tr("{n} at once", { n: 2 }));
        assert.equal(await row(page, "kimi").locator("button.rt-mcap").count(), 0);

        assert.equal(await leftStill(page, cap), 0, "leaving the box moved the page");

        // on the row, edited in place: out of 1 to 1000 is refused
        await reach(page, cap);
        await cap.click();
        const inRow = row(page, "glm-5").locator("input.rt-cap-in");
        await inRow.fill("1001");
        await inRow.press("Enter");
        assert.equal((await cap.textContent()).trim(), await tr("{n} at once", { n: 2 }));
        assert(await page.locator("body", { hasText: await tr("Requests at once is 1 to 1000, or empty for no limit") }).count(), "the refusal is said");
        await cap.click();
        await inRow.fill("3");
        await inRow.press("Escape");
        assert.equal((await cap.textContent()).trim(), await tr("{n} at once", { n: 2 }), "Escape puts it back");

        // the menu says each one's number; the second gets one too
        await reach(page, chip);
        await chip.click();
        await option(page, models[1].name).click();
        await ask.fill("1");
        await ask.press("Enter");
        await chip.waitFor();
        assert.equal((await chip.textContent()).trim(), await tr("{n} models limited", { n: 2 }));

        const over = await page.evaluate(() => {
          const ed = document.querySelector(".rt-gedit").getBoundingClientRect();
          const out = [...document.querySelectorAll(".rt-gedit .rt-mcap, .rt-gedit .rt-gcaps-b")].filter((e) => e.getBoundingClientRect().right > ed.right + 1).map((e) => e.className);
          if (document.documentElement.scrollWidth > document.documentElement.clientWidth) out.push("page " + document.documentElement.scrollWidth);
          return out;
        });
        assert.deepEqual(over, [], "nothing sticks out at " + width);
        const border = await page.evaluate(() => [...document.querySelectorAll(".rt-mcap, .rt-gcaps-b")].map((e) => getComputedStyle(e))
          .filter((c) => c.borderLeftWidth !== c.borderRightWidth || c.borderLeftColor !== c.borderRightColor));
        assert.equal(border.length, 0, "no left-border accent");

        await save(page, tr);
        assert.deepEqual(saved(posts).caps, { "rl/glm-5": 2, [BIG]: 1 });
        assert.deepEqual(errors, []);
      });

      if (width === 1100) {
        test(`${engine} ${lang}: a group's cap opens Advanced, Save keeps it, empty takes it off`, async (t) => {
          const { page, ed, tr, errors, posts } = await open(engine, lang, width, { "rl/glm-5": 4 }, t);
          assert.equal(await ed.locator(".rt-gadv").evaluate((d) => d.open), true, "Advanced opens on a cap");
          const cap = row(page, "glm-5").locator("button.rt-mcap");
          assert.equal((await cap.textContent()).trim(), await tr("{n} at once", { n: 4 }));
          assert.equal((await ed.locator("button.rt-gcaps-b").textContent()).trim(), await tr("1 model limited"));
          await save(page, tr);
          assert.deepEqual(saved(posts).caps, { "rl/glm-5": 4 }, "the editor's Save keeps it");

          await page.locator(".rt-group", { hasText: "Work" }).locator("button", { hasText: await tr("Edit") }).click();
          await cap.click();
          const inRow = row(page, "glm-5").locator("input.rt-cap-in");
          await inRow.fill("");
          await inRow.press("Enter");
          assert.equal(await row(page, "glm-5").locator(".rt-mcap, .rt-cap-in").count(), 0, "empty takes it off");
          assert.equal((await ed.locator("button.rt-gcaps-b").textContent()).trim(), await tr("No limit"));
          await save(page, tr);
          assert.deepEqual(saved(posts).caps, {});

          const missing = await page.evaluate(() => [
            "{n} at once", "No limit", "Requests at once", "Requests at once for {name}", "Requests at once is 1 to 1000, or empty for no limit", "1 model limited", "{n} models limited",
            "At most {n} of this group's requests at once",
            "A model at its limit is full: as Member at its limit says, the request goes to the next model with room or waits for it. With every model at its limit, the request waits as for a full account.",
          ].filter((k) => ["zh", "zh-TW", "ja", "de", "ko"].some((l) => !I18N[l]?.[k])));
          assert.deepEqual(missing, [], "every string has its translations");
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
