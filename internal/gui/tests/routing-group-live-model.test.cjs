// Run with Node's test runner and Playwright on the module path; see README.md.
// The owner: a routing group folded on the Routing stage said "yetone:
// answered Pi · 135 tok/s" and never which of its 371 models that was, the
// one thing asked of a group. Its heading names the model answering now, or
// that answered last, first on a line of its own under what the group has
// left, then the provider, the account and what it did. With several at
// once it is the newest request's. The line is one line whatever the model,
// so the cards under it stay put from one model to the next. A heading of a
// provider's own route names its model already and doesn't again. The model
// and the provider each have their logo before them, as the rows' have (the
// owner), made once for as long as they are the ones answering: what it did
// counts up beside them about once a second.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const ago = (s) => new Date(Date.now() - s * 1e3).toISOString();
const acct = (p, name, user, model, extra = {}) => ({ id: `${p}@${user}`, provider: p, name, who: user, kind: "account", model, plan: "Pro", ...extra });
const LONG = "a-model-with-quite-a-long-name-of-its-own-preview-2026-12-31-thinking-high";
// one account name at three vendors, as in the report, and a key
const order = [
  acct("zai", "Z.ai", "yetone", "glm-5.3", { icon: "zai" }),
  acct("workbuddy", "WorkBuddy", "yetone", "kimi-k3.2-flash", { icon: "workbuddy-color" }),
  acct("chatgpt", "ChatGPT", "me@x.test", "gpt-6", { fixed: "high", icon: "openai" }),
  acct("claude", "Claude", "yetone", "claude-opus-5-6", { preset: "claude-color" }),
  { id: "relay#k1", provider: "relay", name: "Relay", who: "relay-1", kind: "key", model: LONG },
  acct("zai", "Z.ai", "yetone", "glm-5.3-air", { icon: "zai" }),
  acct("workbuddy", "WorkBuddy", "yetone", "hy-4", { icon: "workbuddy-color" }),
];
const group = { id: "autopilot", name: "Autopilot", routing: "", members: order.map((w) => `${w.provider}/${w.model}${w.fixed ? ":" + w.fixed : ""}`), via: order.map(() => "") };
const to = (i, extra = {}) => ({ id: order[i].id, model: order[i].model, fixed: order[i].fixed, start: ago(1), done: false, ...extra });
const ask = (id, i, extra = {}) => ({ id, seq: id, time: ago(2), agent: "pi", model: "group/autopilot", provider: order[i].provider, done: false, group, order, tries: [to(i)], ...extra });
const answered = (r) => ({ ...r, done: true, status: 200, ms: 900, tokens: 1200, tries: r.tries.map((x) => ({ ...x, done: true, status: 200, ms: 900 })) });
// a provider's own route beside it, so each has its heading: still
// answering, as one that is done leaves the stage 12 seconds later
const jevs = [1, 2, 3, 4, 5, 6].map((i) => ({ id: `typesafe#k${i}`, provider: "typesafe", name: "TypeSafe", who: `jev-${i}`, kind: "key", model: "jev-latest" }));
const jev = () => ({ id: 1, seq: 1, time: ago(3), agent: "claude", model: "typesafe/jev-latest", provider: "typesafe", done: false, order: jevs,
  tries: [{ id: "typesafe#k2", model: "jev-latest", start: ago(3), done: false }] });

async function open(t, engine, lang, { width = 1300, first = [jev(), ask(2, 1)] } = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  recordNavigationErrors(page, engine, errors);
  const live = { pending: [], queued: [], seq: 2 };
  await page.route("**/*", async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "pi", name: "Pi", fields: [] }, { id: "claude", name: "Claude Code", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (!url.searchParams.get("wait")) return json({ mine: true, now: new Date().toISOString(), seq: 2, totals: { requests: 2, rerouted: 0, errors: 0 }, routes: first });
      if (live.queued.length) return json(live.queued.shift());
      live.pending.push(request);
      return;
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  });
  await page.goto("http://magpie.test/?view=routing");
  const heading = (name) => page.locator(".rt-accts li.rt-route", { has: page.locator("b", { hasText: new RegExp(`^${name}$`) }) });
  // folded by the reader, as a click on it folds it
  const fold = async (name) => {
    await heading(name).waitFor();
    if (await heading(name).getAttribute("aria-expanded") === "true") await heading(name).locator(".chev").click();
    await page.waitForFunction((n) => [...document.querySelectorAll(".rt-accts li.rt-route:not(.open) b")].some((e) => e.textContent === n), name);
  };
  await fold("Autopilot");
  const send = (...routes) => {
    const d = { mine: true, now: new Date().toISOString(), seq: ++live.seq, totals: { requests: live.seq }, routes };
    const r = live.pending.shift();
    if (r) r.fulfill({ json: d }); else live.queued.push(d);
  };
  const say = (key, vars = {}) => page.evaluate(([lang, key, vars]) => {
    const s = (lang !== "en" && I18N[lang]?.[key]) || key;
    return s.replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? `{${k}}`);
  }, [lang, key, vars]);
  // says waits for the group's line to start with want, and gives it whole
  const says = async (want) => {
    const line = heading("Autopilot").locator(":scope > .pick");
    await page.waitForFunction(([want]) => [...document.querySelectorAll(".rt-accts li.rt-route")].some((e) => e.querySelector("b").textContent === "Autopilot" && e.querySelector(":scope > .pick")?.textContent.startsWith(want)), [want])
      .catch(async (e) => assert.fail(`wanted "${want}", the heading says "${await heading("Autopilot").innerText()}" (${e.name})`));
    return (await line.textContent()).trim();
  };
  return { page, errors, heading, fold, send, say, says };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine} ${lang}: a folded group names the model answering, and the next one's when another answers`, async (t) => {
      const { page, errors, heading, send, say, says } = await open(t, engine, lang);
      const li = heading("Autopilot");
      await says(`kimi-k3.2-flash · WorkBuddy · yetone: ${await say("answering…")}`);
      // what the group has left stays on the line above it
      assert.equal((await li.locator("em").textContent()).trim(), await say("{n} available", { n: 7 }));
      const box = await li.boundingBox();
      if (process.env.SHOT) await page.locator(".rt-stage").screenshot({ path: `${process.env.SHOT}-${engine}-${lang}.png` });
      send(answered(ask(2, 1)));
      await says(`kimi-k3.2-flash · WorkBuddy · yetone: ${await say("answered {agent}", { agent: "Pi" })}`);
      // the next goes to another vendor's account of the same name, one at
      // an effort of its own, then a key's model too long for the line
      send(answered(ask(2, 1)), ask(3, 0));
      await says("glm-5.3 · Z.ai · yetone: ");
      send(answered(ask(3, 0)), ask(4, 2));
      await says("gpt-6:high · ChatGPT · me@x.test: ");
      send(answered(ask(4, 2)), ask(5, 4));
      await says(`${LONG} · Relay · relay-1: `);
      // one line for each: the heading, and what is under it, kept its place
      const after = await li.boundingBox();
      assert.deepEqual([after.y, after.height], [box.y, box.height]);
      // opened, the row lit under it says it, not the heading
      await li.locator(".chev").click();
      await page.waitForFunction(() => [...document.querySelectorAll(".rt-accts li.rt-route.open b")].some((e) => e.textContent === "Autopilot"));
      assert.equal(await li.locator(":scope > .pick").innerText(), "");
      assert.deepEqual(errors, []);
    });
  }
  for (const width of [1300, 420]) {
    test(`${engine} ${width}: the model and the provider each have their logo, kept while the words after them change`, async (t) => {
      const { page, errors, heading, send, says } = await open(t, engine, "zh", { width, first: [jev(), ask(2, 1)] });
      const line = heading("Autopilot").locator(":scope > .pick");
      // what stands in the line, in order: a logo by its name, words as they are
      const drawn = () => line.evaluate((e) => [...e.childNodes].map((n) => n.classList?.contains("ic") ? "<" + n.dataset.icon + ">" : n.textContent));
      // each logo's picture is in, on the line, no taller than it
      const sound = async () => {
        await page.waitForFunction(() => [...document.querySelectorAll(".rt-accts li.rt-route > .pick .ic img")].every((i) => i.complete && i.naturalWidth));
        const at = await line.evaluate((e) => ({ line: e.getBoundingClientRect().toJSON(), ics: [...e.querySelectorAll(".ic")].map((i) => i.getBoundingClientRect().toJSON()) }));
        assert.equal(at.line.height, 16);
        for (const i of at.ics) assert.ok(i.width === 12 && i.height === 12 && i.top >= at.line.top && i.bottom <= at.line.bottom, JSON.stringify(at));
      };
      await says("kimi-k3.2-flash · WorkBuddy · yetone: ");
      const was = await drawn();
      assert.deepEqual(was.slice(0, 4), ["<kimi>", "kimi-k3.2-flash", " · ", "<workbuddy-color>"]);
      await sound();
      if (process.env.SHOT) await page.locator(".rt-stage").screenshot({ path: `${process.env.SHOT}-logos-${engine}-${width}.png` });
      // it answers: the words are others, the logos the same elements
      await line.evaluate((e) => { for (const i of e.querySelectorAll(".ic")) i.kept = true; });
      send(answered(ask(2, 1)));
      await page.waitForFunction((w) => [...document.querySelectorAll(".rt-accts li.rt-route > .pick")].some((e) => e.textContent.startsWith("kimi-k3.2-flash") && e.lastChild.textContent !== w), was[4]);
      assert.deepEqual(await line.evaluate((e) => [...e.querySelectorAll(".ic")].map((i) => i.kept)), [true, true]);
      // another provider's model has both of its own; the preset's logo
      // stands for a provider with none of its own
      send(answered(ask(2, 1)), ask(3, 3));
      await says("claude-opus-5-6 · Claude · yetone: ");
      assert.deepEqual((await drawn()).slice(0, 4), ["<claude-color>", "claude-opus-5-6", " · ", "<claude-color>"]);
      send(answered(ask(3, 3)), ask(4, 6));
      await says("hy-4 · WorkBuddy · yetone: ");
      assert.deepEqual((await drawn()).slice(0, 4), ["<hunyuan-color>", "hy-4", " · ", "<workbuddy-color>"]);
      await sound();
      // a model of no lab magpie knows has no logo, never a wrong one
      send(answered(ask(4, 6)), ask(5, 4));
      await says(`${LONG} · Relay · relay-1: `);
      assert.deepEqual((await drawn()).slice(0, 3), [LONG, " · ", "<generic>"]);
      await sound();
      // Meta's Muse and Tencent's Hy go by names without the lab's in them
      assert.deepEqual(await page.evaluate(() => ["muse-spark-1.1", "hy3-preview", "amuse-1", "hyper-1"].map((m) => window.ctxLab(m).map((i) => i.dataset.icon).join())), ["meta-color", "hunyuan-color", "", ""]);
      assert.deepEqual(errors, []);
    });
  }
  test(`${engine}: two answering at once, it names the newest request's; that one done, the one still answering`, async (t) => {
    const { errors, send, says } = await open(t, engine, "en", { first: [jev(), ask(2, 5)] });
    await says("glm-5.3-air · Z.ai · yetone: ");
    // the newer one's row is above the older's in the group, then under it
    send(ask(2, 5), { ...ask(3, 1), agent: "claude" });
    await says("kimi-k3.2-flash · WorkBuddy · yetone: ");
    send(ask(2, 5), { ...ask(3, 1), agent: "claude" }, { ...ask(4, 6), agent: "codex" });
    await says("hy-4 · WorkBuddy · yetone: ");
    send(ask(2, 5), answered({ ...ask(3, 1), agent: "claude" }), answered({ ...ask(4, 6), agent: "codex" }));
    await says("glm-5.3-air · Z.ai · yetone: ");
    assert.deepEqual(errors, []);
  });
  test(`${engine}: the model that refused gives way to the one that answers`, async (t) => {
    const { errors, send, says } = await open(t, engine, "en");
    await says("kimi-k3.2-flash · ");
    send({ ...ask(2, 1), tries: [to(1, { done: true, status: 500, fail: "server", ms: 100 }), to(3)] });
    await says("claude-opus-5-6 · Claude · yetone: ");
    assert.deepEqual(errors, []);
  });
  test(`${engine}: a provider's own route doesn't say its model twice`, async (t) => {
    const { page, errors, heading, fold, say } = await open(t, engine, "en");
    const li = heading("TypeSafe");
    await fold("TypeSafe");
    await page.waitForFunction(() => [...document.querySelectorAll(".rt-accts li.rt-route:not(.open) > .pick")].some((e) => e.textContent.includes("jev-2")));
    assert.equal(await li.locator("code.mdl").textContent(), "typesafe/jev-latest");
    assert.equal((await li.locator(":scope > .pick").textContent()).trim(), `TypeSafe · jev-2: ${await say("answering…")}`);
    // its logo is on the heading, above
    assert.equal(await li.locator(":scope > .pick .ic").count(), 0);
    assert.deepEqual(errors, []);
  });
  test(`${engine}: at 420 px the line is cut short in the card, and read whole over it`, async (t) => {
    const { page, errors, heading, says } = await open(t, engine, "zh", { width: 420, first: [jev(), ask(2, 4)] });
    const whole = await says(`${LONG} · Relay · relay-1: `), li = heading("Autopilot"), line = li.locator(":scope > .pick");
    const [a, b] = await Promise.all([li.boundingBox(), line.boundingBox()]);
    assert.ok(b.x >= a.x && b.x + b.width <= a.x + a.width, JSON.stringify([a, b]));
    assert.ok(b.height <= 20, `the line is ${b.height} px tall`);
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth));
    await line.hover();
    assert.equal(await line.getAttribute("title"), whole);
    if (process.env.SHOT) await page.locator(".rt-stage").screenshot({ path: `${process.env.SHOT}-${engine}-420.png` });
    assert.deepEqual(errors, []);
  });
  test(`${engine}: Hide accounts hides the account in the line, not the model`, async (t) => {
    const { page, errors, heading, says } = await open(t, engine, "en", { first: [jev(), ask(2, 2)] });
    await says("gpt-6:high · ChatGPT · me@x.test: ");
    await page.locator("#rtMask").click();
    const line = heading("Autopilot").locator(":scope > .pick");
    await line.locator(".pii").first().waitFor();
    const text = await line.textContent();
    assert.ok(text.startsWith("gpt-6:high · ChatGPT · ") && !text.includes("me@x.test"), text);
    assert.deepEqual(errors, []);
  });
}
