// Run with Node's test runner and Playwright on the module path; see README.md.
// "How the last request was routed" wrote out every member of the routing
// group the agent asked for: with dozens of them, 11 lines before the story
// began (skingstyle48487 on X, QingLong-C on GitHub). A list of more members
// than fit on a line says how many they are, and the group's line which one
// answered; a click on the line, or Enter on the count, opens the list. A
// few members are written out as before.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const NAMES = ["claude-sonnet-5", "gpt-6-sol", "gemini-3-pro", "deepseek-v4-pro", "kimi-k3", "glm-6"];
const ids = (n) => Array.from({ length: n }, (_, i) => `relay-${i + 1}/${NAMES[i % NAMES.length]}`);
const MANY = ids(26), FEW = ids(3);
const seat = (id, i, more) => ({ id: "s" + i, provider: id.split("/")[0], name: id.split("/")[0], kind: "key", model: id.split("/")[1], known: true, ...more });
function req(id, members, state, more = {}) {
  const t0 = now - 60000 + id * 1000;
  const order = members.map((m, i) => seat(m, i));
  const ran = (i, x) => ({ id: "s" + i, model: order[i].model, start: iso(t0 + i * 20), done: true, ms: 20, ...x });
  const tries = [ran(0, { status: 429, error: "429 slow down, said to request " + id }), state === "wait"
    ? { id: "s1", model: order[1].model, start: iso(t0 + 20) }
    : ran(1, state === "ok" ? { status: 200, ms: 800 } : { status: 500, error: "500 broken" })];
  const done = state !== "wait";
  return { id, seq: id, time: iso(t0), agent: "codex", model: "auto", provider: "group", order, tries, done, status: { ok: 200, bad: 500 }[state], ms: done ? 900 : 0, tokens: done ? 1500 : 0, group: { id: "auto", name: "auto", members }, ...more };
}
const rested = Array.from({ length: 12 }, (_, i) => ({ id: "acct" + i, provider: "codex", name: "ChatGPT", kind: "account", who: `person-${i + 1}@example.com`, model: "gpt-6-sol", known: true, routing: "order", ...(i ? { rest: { status: 429, why: "rate", until: iso(now + 600000) } } : {}) }));
// newest first in the list: the plain ones under the group's
const routes = [
  { ...req(1, FEW, "ok"), group: undefined, model: "gpt-lone", provider: "codex", order: rested, tries: [{ id: "acct0", model: "gpt-6-sol", start: iso(now), done: true, status: 200, ms: 500 }] },
  req(2, MANY, "ok", { rule: { n: 2, turn: 5, use: MANY[0], when: [], more: MANY.slice(1, 13) } }),
  req(3, MANY, "bad"), req(4, MANY, "wait"), req(5, FEW, "ok"), req(6, MANY, "ok"),
];

async function open(t, engine, lang, theme, width) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, colorScheme: theme, reducedMotion: "reduce", deviceScaleFactor: 2, hasTouch: width === 390 })).newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url()), json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: iso(Date.now()), seq: 6, totals: { requests: 0, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  });
  await page.goto("http://magpie.test/?view=routing");
  const rows = page.locator(".rt-req");
  await rows.nth(routes.length - 1).waitFor({ timeout: 60000 });
  const line = page.locator(".rt-steps > li").first();
  // pick opens a request's story, drawn once the click's play is over: its
  // first try's error names the request
  const pick = async (id, has = "said to request " + id) => {
    await rows.nth(routes.length - id).click();
    await page.locator(".rt-steps > li", { hasText: has }).first().waitFor();
  };
  // see brings the line into view as a reader does, by the wheel: the page
  // puts back any other scroll (backToReader)
  const see = async () => {
    for (let i = 0; i < 12; i++) {
      const y = (await line.boundingBox()).y;
      if (y > 60 && y < 420) break;
      const v = await page.locator("#view-routing").boundingBox();
      await page.mouse.move(v.x + 3, v.y + 200);
      await page.mouse.wheel(0, y - 240);
      await page.waitForTimeout(150);
      if ((await line.boundingBox()).y === y) break; // the page's end
    }
  };
  return { page, errors, line, pick, see, shot: async (name) => {
    if (!process.env.SHOTS) return;
    await see();
    await page.waitForTimeout(400);
    const b = await page.locator(".rt-steps").boundingBox(), y = Math.max(0, b.y - 60);
    await page.screenshot({ clip: { x: 0, y, width, height: Math.min(420, 900 - y) }, path: path.join(process.env.SHOTS, `story-${engine}-${lang}-${theme}-${width}-${name}.png`) });
  } };
}
const lines = (li) => li.evaluate((e) => Math.round(e.getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight)));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, theme, width] of [["zh", "light", 980], ["en", "dark", 980], ["zh-TW", "dark", 420], ["ja", "light", 420], ["de", "dark", 420], ["ko", "light", 390], ["zh", "dark", 390]]) {
    test(`${engine} ${lang} ${theme} ${width}: a routing group's many members are folded in the request's story`, async (t) => {
      const { page, errors, line, pick, see, shot } = await open(t, engine, lang, theme, width);
      const say = (k, v) => page.evaluate(([k, v]) => window.t(k, v), [k, v]);
      const asked = (members) => say("{agent} asked for the routing group {name}: {members}", { agent: "Codex", name: "auto", members });
      await page.locator(".rt-steps > li", { hasText: "said to request 6" }).first().waitFor();
      await shot("many");
      if (process.env.SHOTS) console.log(engine, lang, width, "lines of the group's line:", await lines(line));

      // the count and the model that answered, on a line or two
      const n = await say("{n} models", { n: MANY.length });
      const b = line.locator("button.rt-memb"), box = line.locator(".rt-mems");
      assert.equal((await b.textContent()).trim(), n);
      assert.equal(await line.evaluate((e) => { const c = e.cloneNode(true); c.querySelector(".rt-mems").remove(); return c.textContent; }), (await asked(n)) + " → " + MANY[1]);
      assert(await lines(line) <= 2, "the group's line is short");
      assert.equal(await box.isVisible(), false, "folded");
      assert.equal(await b.getAttribute("aria-expanded"), "false");

      // a click on the line opens it, whole, and another folds it; nothing scrolls
      const top = () => page.evaluate(() => [scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop && !e.closest(".rt-reqs")).map((e) => e.className + e.scrollTop)].join());
      await see();
      const at = await top(), high = (await line.boundingBox()).height;
      await line.click({ position: { x: 24, y: 8 } });
      assert.equal(await box.isVisible(), true, "a click on the line opens it");
      assert.equal(await box.textContent(), MANY.join(", "));
      assert.equal(await b.getAttribute("aria-expanded"), "true");
      assert.equal(await top(), at, "nothing scrolls");
      assert(await box.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the list stays inside its line");
      await shot("open");
      // the list itself is for reading and copying
      await box.click({ position: { x: 30, y: 8 } });
      assert.equal(await box.isVisible(), true, "a click in the list leaves it open");

      // another request of the same group keeps it as the reader left it
      await pick(4);
      assert.equal(await line.locator(".rt-mems").isVisible(), true, "still open in the group's next request");
      assert.equal((await line.textContent()).includes("→"), false, "none answered yet, none named");
      await pick(6);
      await line.click({ position: { x: 24, y: 8 } });
      assert.equal(await box.isVisible(), false, "and folds it");
      await page.waitForFunction((h) => Math.abs(document.querySelector(".rt-steps > li").getBoundingClientRect().height - h) < 1, high);

      // by the keyboard
      await b.focus();
      await page.keyboard.press("Enter");
      assert.equal(await box.isVisible(), true, "Enter opens it");
      assert.equal(await b.evaluate((e) => e === document.activeElement), true, "and the focus stays");
      await page.keyboard.press("Space");
      assert.equal(await box.isVisible(), false, "Space folds it");

      // no member answered: none named
      await pick(3);
      assert.equal((await line.textContent()).includes("→"), false, "a request that failed names no model that answered");

      // a rule's line, which names those after the first
      await pick(2);
      const why = page.locator(".rt-steps > li.why").first();
      assert.equal((await why.locator("button.rt-memb").textContent()).trim(), await say("{n} models", { n: 12 }));
      assert((await why.textContent()).includes(MANY[0]), "the one that goes first is said");
      await why.locator("button.rt-memb").click();
      assert.equal(await why.locator(".rt-mems").textContent(), MANY.slice(1, 13).join(", "));

      // the accounts resting, in a request with no group
      await pick(1, "gpt-lone");
      await shot("rest");
      const rest = page.locator(".rt-steps > li.why").first();
      assert.equal((await rest.locator("button.rt-memb").textContent()).trim(), await say("{n} accounts", { n: 11 }));

      // a few members are written out
      await pick(5);
      assert.equal(await line.textContent(), await asked(FEW.join(", ")));
      assert.equal(await page.locator(".rt-steps .rt-memb").count(), 0, "no fold for a few");
      await shot("few");

      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "nothing wider than the window");
      assert.deepEqual(errors, []);
    });
  }
}
