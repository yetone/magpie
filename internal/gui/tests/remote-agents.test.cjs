// Run with Node's test runner and Playwright on the module path; see README.md.
// #8318 (AGI_on_the_way on X, wangtx-wtx, sandro1123): one gateway, agents
// on several computers. The Agents page's second tab, Other computers
// (a row under Agents beside the sidebar), lists who called this gateway
// from another computer, by device: two Claude Codes on two computers are
// two rows, each with the model it last used and its gateway key; a
// service that is no agent is read-only. With none the tab says how to
// pair one (AGI_on_the_way on X couldn't find it); one line when the log
// can't be read; the tab picked is kept. A gateway that hides the Agents
// page (in a container) has it on the Gateway page, a section shown once
// a computer has called. Every language, Chromium and WebKit, wide and narrow; no
// sideways scroll, no two cards touching, no native <select>, no left
// border. The section's head, each device's name and the Profiles after it
// start their words on one line, 2px in from the card's edge as every
// section's head is (Guanran928 on X: the head sat on the card's edge, the
// names 4px in). No backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { cardsTouching } = require("./card-cramp.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const ago = (m) => new Date(now - m * 60e3).toISOString();
const REMOTE = {
  agents: [
    { addr: "192.168.1.11", device: "192.168.1.11", agent: "python-httpx", name: "python-httpx", keyId: "k2", keyName: "memory-svc", last: ago(5), model: "gpt-5-mini", provider: "openai", calls: 4, readOnly: true },
    { addr: "192.168.1.11", device: "192.168.1.11", agent: "claude", name: "Claude Code", icon: "claudecode-color", keyId: "k1", keyName: "team", last: ago(10), model: "deepseek-chat", provider: "deepseek", calls: 9 },
    { addr: "192.168.1.10", device: "studio", agent: "claude", name: "Claude Code", icon: "claudecode-color", keyId: "k1", keyName: "team", last: ago(20), model: "claude-opus-4-5", provider: "anthropic", calls: 30 },
    { addr: "127.0.0.1", fwd: "203.0.113.9", device: "203.0.113.9", agent: "opencode", name: "OpenCode", icon: "opencode", keyId: "k4", keyName: "vps", last: ago(90), model: "gpt-5.1", provider: "openai", calls: 2 },
  ],
};

// #8318 phase 2: computers whose magpie reports their agents. gpu-1's
// Claude Code is set to group/fast and its calls here last used
// group/smart; its OpenCode called but wasn't reported; two computers
// named box are told apart by the account magpie runs as; one reports no
// agent; studio never reported.
const REPORTED = {
  devices: [
    { id: "r1", keyId: "k1", keyName: "servers", device: "gpu-1", user: "ops", os: "linux", at: ago(2), agents: [
      { agent: "claude", name: "Claude Code", icon: "claudecode-color", model: "group/fast", remote: true },
      { agent: "codex", name: "Codex", icon: "openai", model: "gpt-5.1", effort: "high" },
    ] },
    { id: "r2aaaaaa", keyId: "k1", keyName: "servers", device: "box", user: "a", at: ago(3), agents: [] },
    { id: "r3bbbbbb", keyId: "k1", keyName: "servers", device: "box", user: "b", at: ago(4), agents: [{ agent: "pi", name: "Pi", model: "x" }] },
  ],
  agents: [
    { addr: "10.0.0.5", via: "gpu-1", device: "gpu-1", agent: "claude", name: "Claude Code", icon: "claudecode-color", keyId: "k1", keyName: "servers", last: ago(5), model: "group/smart", provider: "office", calls: 3, reported: "r1" },
    { addr: "10.0.0.5", via: "gpu-1", device: "gpu-1", agent: "opencode", name: "OpenCode", icon: "opencode", keyId: "k1", keyName: "servers", last: ago(6), model: "m-1", provider: "office", calls: 1, reported: "r1" },
    { addr: "192.168.1.10", device: "studio", agent: "claude", name: "Claude Code", icon: "claudecode-color", keyId: "k1", keyName: "team", last: ago(20), model: "claude-opus-4-5", provider: "anthropic", calls: 30 },
  ],
};

// agents to install and a catalog: the Agents page puts these sections
// right after its list too, where the section of other computers sat.
// Their answer is held until the test lets it go: a real one is slow
// (it asks the package managers), so it lands after the section is drawn.
const INSTALLS = {
  packageManager: "npm",
  agents: [{ id: "kimi", name: "Kimi Code", icon: "kimi", commands: [{ via: "npm", command: "npm install -g @moonshot-ai/kimi-cli" }] }],
  catalog: [{ id: "zed", name: "Zed", icon: "zed" }],
};

function server(lang, remote, { gateway = "", installs = null } = {}) {
  const asked = { n: 0 };
  let release;
  const held = new Promise((r) => { release = r; });
  const handler = async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    const boot = `window.bootPrefs = {lang:"${lang}",theme:"light",web:true${gateway ? `,gateway:true,gatewayWhy:"${gateway}"` : ""}};`;
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: boot });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", path: "/u/.local/bin/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", guideHidden: true } });
    if (url.pathname === "/api/agents/remote") { asked.n++; return json(remote); }
    if (url.pathname === "/api/agents/install" && installs) { await held; return json(installs); }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", calls: [] } });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
  return { handler, asked, release };
}

// how many times the page asks for the list while fn runs, counted as the
// page calls fetch, after every import it started has run: the two
// renderAgents in one tick, or one off the Agents page, can't hide behind
// a reply still on its way
const asksDuring = (page, fn) => page.evaluate(async (src) => {
  let n = 0;
  const f = window.fetch;
  window.fetch = (u, ...a) => (String(u).includes("agents/remote") && n++, f(u, ...a));
  try {
    (0, eval)(src)();
    await import("./remoteagents.js");
    await new Promise((r) => setTimeout(r, 0));
  } finally { window.fetch = f; }
  return n;
}, fn.toString());

// the section drew the answer it was given (paintRemote), shown or not
const answered = (page) => page.waitForFunction(() => document.querySelector("#agents + .remote-agents")?._said);

// where the words of the section's head, each device's name and the label
// after the section (Profiles) start, against the card's edge
const starts = (page, at) => page.evaluate((at) => {
  const sec = document.querySelector(at + " + .remote-agents");
  const words = (e) => { const r = document.createRange(); r.selectNodeContents(e); return +r.getClientRects()[0].left.toFixed(1); };
  const card = +sec.querySelector(".ra-device .list").getBoundingClientRect().left.toFixed(1);
  // the Agents page's Other computers tab names the section: no head there
  const head = sec.querySelector(".row-head .label");
  const out = [...(head ? [["head", words(head)]] : []), ...[...sec.querySelectorAll(".ra-device-name")].map((d) => ["device " + d.textContent, words(d)])];
  const after = sec.nextElementSibling?.matches(".profiles") ? sec.nextElementSibling.querySelector(".label") : null;
  if (after?.getClientRects().length) out.push(["Profiles", words(after)]);
  return { card, out };
}, at);
const lineUp = async (page, at) => {
  const { card, out } = await starts(page, at);
  for (const [what, left] of out) assert.ok(Math.abs(left - (card + 2)) <= 0.6, `${what} starts at ${left}, not 2px in from the card's edge (${card}): ${JSON.stringify(out)}`);
  return out;
};

// what the page says of the section: its heading, then each device and its rows
const read = (page, at) => page.evaluate((at) => {
  const sec = document.querySelector(at + " + .remote-agents");
  if (!sec || sec.hidden || !sec.getClientRects().length) return null;
  return {
    head: sec.querySelector(".row-head .label")?.textContent.trim(),
    note: sec.querySelector(".usage-note")?.textContent.trim() || "",
    devices: [...sec.querySelectorAll(".ra-device")].map((d) => ({
      name: d.querySelector(".ra-device-name").textContent.trim(),
      title: d.querySelector(".ra-device-name").title,
      rows: [...d.querySelectorAll(".ra-row")].map((r) => ({
        agent: r.dataset.agent, readOnly: "readonly" in r.dataset,
        name: r.querySelector(".name").textContent.trim(), sub: r.querySelector(".sub")?.textContent.trim() || "",
        seen: r.querySelector(".ra-seen").textContent.trim(), stamp: r.querySelector(".ra-seen").title,
        generic: !!r.querySelector(".ic.generic"),
        leftBorder: parseFloat(getComputedStyle(r).borderLeftWidth) || 0,
      })),
    })),
  };
}, at);

// Other computers, the Agents page's second tab: a row under Agents beside
// the sidebar, else the page's own strip
async function others(page) {
  await page.locator("#view-agents > .ra-head .opt").first().waitFor({ state: "attached" });
  const name = await page.evaluate(() => t("Other computers"));
  if (await page.evaluate(() => document.body.classList.contains("side-nav"))) await page.locator(".nav-sub .nav-s", { hasText: name }).click();
  else await page.locator('#view-agents > .ra-head .opt[data-seg="others"]').click();
}
// the tabs' words, as the strip has them (the sidebar's rows split a count off)
const tabWords = (page) => page.locator("#view-agents > .ra-head .opt").evaluateAll((bs) => bs.map((b) => b.textContent.trim()));

const tr = (page, lang, k) => page.evaluate(([k, lang]) => (lang === "en" ? k : I18N[lang]?.[k]), [k, lang]);

async function opened(browser, width, handler, view) {
  const ctx = await browser.newContext({ viewport: { width, height: 1200 }, reducedMotion: "reduce" });
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", handler);
  await page.goto("http://magpie.test/?view=" + view);
  return { page, errors, ctx };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": agents on other computers, by device", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"])) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} ${width}px`, async () => {
          const { handler, asked } = server(lang, REMOTE);
          const { page, errors, ctx } = await opened(browser, width, handler, "agents");
          try {
            await answered(page);
            const here = await tr(page, lang, "This computer"), other = await tr(page, lang, "Other computers"), ro = await tr(page, lang, "Read only");
            assert.ok(here && other && ro, `${lang} has the words`);
            // its own tab, counting its computers; This computer's list first
            assert.deepEqual(await tabWords(page), [here, other + " · 3"]);
            assert.equal(await page.locator("#agents + .remote-agents").isVisible(), false, "This computer's tab shows only its own");
            assert.equal(await page.locator("#agents").isVisible(), true);
            if (width > 1024) {
              await page.waitForFunction(() => document.querySelectorAll(".nav-sub .nav-s").length === 2);
              assert.deepEqual(await page.locator(".nav-sub .nav-s > span").allTextContents(), [here, other], "the sidebar lists both under Agents");
            }
            await others(page);
            await page.locator("#agents + .remote-agents .ra-row").first().waitFor();
            assert.equal(await page.locator("#agents").isVisible(), false, "Other computers' tab shows only theirs");
            const got = await read(page, "#agents");
            assert.equal(got.head, undefined, "the tab names it: no heading of its own");
            // by device, the one called from last first
            const via = (await tr(page, lang, "{client} via {proxy}")).replace("{client}", "203.0.113.9").replace("{proxy}", "127.0.0.1");
            assert.deepEqual(got.devices.map((d) => d.name), ["192.168.1.11", "studio", via]);
            assert.equal(got.devices[1].title, "192.168.1.10", "a named device says its address on hover");
            const [b, a] = got.devices;
            // two Claude Codes on two computers: two rows, each its own model
            assert.deepEqual(b.rows.map((r) => r.agent), ["python-httpx", "claude"]);
            assert.equal(b.rows[1].sub, "team · deepseek-chat");
            assert.deepEqual(a.rows.map((r) => [r.agent, r.sub]), [["claude", "team · claude-opus-4-5"]]);
            assert.equal(a.rows[0].name, "Claude Code");
            assert.ok(!a.rows[0].generic && !a.rows[0].readOnly);
            // the service: read-only, no agent's icon
            assert.ok(b.rows[0].readOnly && b.rows[0].generic, "the service is a read-only caller");
            assert.equal(b.rows[0].sub, `${ro} · memory-svc · gpt-5-mini`);
            for (const d of got.devices) for (const r of d.rows) {
              assert.ok(r.seen && r.stamp, `${r.agent} says when it was last seen`);
              assert.equal(r.leftBorder, 0, "no left border");
            }
            assert.equal(await page.locator("select").count(), 0, "no native select");
            const wide = await page.evaluate(() => document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth);
            assert.ok(wide <= 0, `the page scrolls sideways by ${wide}px`);
            for (const sel of [".ra-device-name", ".ra-row .name", ".ra-row .sub", ".ra-seen"]) {
              const over = await page.locator("#agents + .remote-agents " + sel).evaluateAll((es) => es.filter((e) => e.getBoundingClientRect().right > document.documentElement.clientWidth + 0.5).length);
              assert.equal(over, 0, `${sel} runs past the window`);
            }
            const cramp = await page.evaluate(`(${cardsTouching.toString()})(document.body)`);
            assert.deepEqual(cramp.out, [], "no two cards touch");
            const lined = await lineUp(page, "#agents");
            assert.ok(lined.some(([w]) => w.startsWith("device ")), "the device names are measured");
            assert.ok(!lined.some(([w]) => w === "Profiles"), "Profiles stays with This computer's tab");
            // drawn again, the page asks no more than every 30s
            assert.equal(await asksDuring(page, () => { renderAgents(); renderAgents(); }), 0, "asked again within 30s");
            assert.equal(asked.n, 1, "asked once");
            assert.deepEqual(errors, []);
          } finally { await ctx.close(); }
        });
      }
    }

    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const width of [1100, 420]) {
      await t.test(`${lang} ${width}px: no other computer: the tab says how to pair one`, async () => {
        const { handler, asked } = server(lang, { agents: [] });
        const { page, errors, ctx } = await opened(browser, width, handler, "agents");
        try {
          await page.locator(".row.agent").first().waitFor();
          await answered(page);
          assert.ok(asked.n >= 1);
          assert.deepEqual(await tabWords(page), [await tr(page, lang, "This computer"), await tr(page, lang, "Other computers")], "no count with none");
          await others(page);
          const hint = page.locator("#agents + .remote-agents .ra-pair");
          await hint.waitFor();
          const said = (await tr(page, lang, "On another computer, add this magpie in Providers as a Remote magpie and tick “{tick}”.")).replace("{tick}", await tr(page, lang, "List this computer's agents on this remote"));
          assert.ok(!said.includes("undefined"), `${lang} has the words`);
          assert.equal(await hint.textContent(), said);
          assert.equal(await page.locator("#agents + .remote-agents .ra-device").count(), 0);
          const over = await hint.evaluate((e) => e.getBoundingClientRect().right - document.documentElement.clientWidth);
          assert.ok(over <= 0.5, `the line runs ${over}px past the window`);
          const wide = await page.evaluate(() => document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth);
          assert.ok(wide <= 0, `the page scrolls sideways by ${wide}px`);
          assert.deepEqual(errors, []);
        } finally { await ctx.close(); }
      });
    }

    await t.test("the tab picked is kept", async () => {
      const { handler } = server("en", REMOTE);
      const { page, errors, ctx } = await opened(browser, 420, handler, "agents");
      try {
        await answered(page);
        await others(page);
        await page.locator("#agents + .remote-agents .ra-row").first().waitFor();
        await page.reload();
        await page.locator("#agents + .remote-agents .ra-row").first().waitFor();
        assert.equal(await page.locator("#agents").isVisible(), false, "opened again on Other computers");
        await page.locator('#view-agents > .ra-head .opt[data-seg="here"]').click();
        await page.locator(".row.agent").first().waitFor();
        assert.equal(await page.locator("#agents + .remote-agents").isVisible(), false);
        assert.deepEqual(errors, []);
      } finally { await ctx.close(); }
    });

    await t.test("another page asks nothing; opening Agents does", async () => {
      const { handler, asked } = server("en", REMOTE);
      const { page, errors, ctx } = await opened(browser, 1100, handler, "settings");
      try {
        await page.waitForFunction(() => typeof view === "string" && view === "settings" && load.done);
        assert.equal(await asksDuring(page, () => { renderAgents(); renderAgents(); }), 0, "no ask while Agents isn't open");
        assert.equal(asked.n, 0);
        await page.evaluate(() => show("agents"));
        await others(page);
        await page.locator("#agents + .remote-agents .ra-row").first().waitFor();
        assert.equal(asked.n, 1);
        assert.deepEqual(errors, []);
      } finally { await ctx.close(); }
    });

    await t.test("an unknown answer: as none", async () => {
      // a route this magpie doesn't have (an older server) answers {}
      const { handler } = server("en", {});
      const { page, errors, ctx } = await opened(browser, 1100, handler, "agents");
      try {
        await answered(page);
        await others(page);
        await page.locator("#agents + .remote-agents .ra-pair").waitFor();
        assert.deepEqual((await read(page, "#agents")).devices, []);
        assert.deepEqual(errors, []);
      } finally { await ctx.close(); }
    });

    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      await t.test(`${lang}: a log that can't be read says so`, async () => {
        const { handler } = server(lang, { agents: [], unknown: "Couldn't read the usage log" });
        const { page, errors, ctx } = await opened(browser, 420, handler, "agents");
        try {
          await others(page);
          await page.locator("#agents + .remote-agents .usage-note").waitFor();
          const got = await read(page, "#agents");
          const said = await tr(page, lang, "Couldn't read the usage log");
          assert.ok(said, `${lang} has the words`);
          assert.equal(got.note, said);
          assert.deepEqual(got.devices, []);
          assert.deepEqual(errors, []);
        } finally { await ctx.close(); }
      });
    }

    await t.test("a gateway in a container: on the Gateway page", async () => {
      const { handler } = server("en", REMOTE, { gateway: "container" });
      const { page, errors, ctx } = await opened(browser, 1100, handler, "gateway");
      try {
        await page.locator("#gatewayKeysBlock + .remote-agents .ra-row").first().waitFor();
        const got = await read(page, "#gatewayKeysBlock");
        assert.deepEqual(got.devices.map((d) => d.rows.length), [2, 1, 1]);
        await lineUp(page, "#gatewayKeysBlock");
        const cramp = await page.evaluate(`(${cardsTouching.toString()})(document.body)`);
        assert.deepEqual(cramp.out, [], "no two cards touch");
        assert.deepEqual(errors, []);
      } finally { await ctx.close(); }
    });
  });

  test(engine + ": computers that report their agents", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"])) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} ${width}px`, async () => {
          const { handler } = server(lang, REPORTED);
          const { page, errors, ctx } = await opened(browser, width, handler, "agents");
          try {
            await others(page);
            await page.locator("#agents + .remote-agents .ra-device[data-reported]").first().waitFor();
            const got = await page.evaluate(() => [...document.querySelectorAll("#agents + .remote-agents .ra-device")].map((d) => ({
              id: d.dataset.reported || "",
              name: d.querySelector(".ra-device-name > span").textContent.trim(),
              when: d.querySelector(".ra-device-name .ra-seen")?.textContent.trim() || "",
              stamp: d.querySelector(".ra-device-name .ra-seen")?.title || "",
              note: d.querySelector(":scope > .usage-note")?.textContent.trim() || "",
              rows: [...d.querySelectorAll(".ra-row")].map((r) => ({ agent: r.dataset.agent, sub: r.querySelector(".sub")?.textContent.trim() || "", seen: !!r.querySelector(".ra-seen") })),
            })));
            const w = async (k, v = {}) => {
              let s = await tr(page, lang, k);
              assert.ok(s, `${lang} has "${k}"`);
              for (const [a, b] of Object.entries(v)) s = s.replace(`{${a}}`, b);
              return s;
            };
            // the computers that report, the one heard from last first, then the others
            assert.deepEqual(got.map((d) => [d.id, d.name]), [["r1", "gpu-1"], ["r2aaaaaa", "box · a"], ["r3bbbbbb", "box · b"], ["", "studio"]]);
            const reported = await w("Reported {when}");
            for (const d of got.slice(0, 3)) {
              assert.ok(d.when && d.stamp, `${d.name} says when it reported`);
              const [pre, post] = reported.split("{when}");
              assert.ok(d.when.startsWith(pre) && d.when.endsWith(post), `${d.name}: "${d.when}" is "${reported}"`);
            }
            assert.equal(got[3].when, "", "a computer that never reported says nothing of it");
            // set to there, and last used here
            const [g] = got;
            assert.deepEqual(g.rows.map((r) => r.agent), ["claude", "codex", "opencode"]);
            assert.equal(g.rows[0].sub, ["servers", await w("Set to {model}", { model: "group/fast" }), await w("Last used {model}", { model: "group/smart" })].join(" · "));
            assert.ok(g.rows[0].seen, "an agent that called says when");
            assert.equal(g.rows[1].sub, ["servers", await w("Set to {model}", { model: "gpt-5.1 · high" })].join(" · "));
            assert.ok(!g.rows[1].seen, "an agent that never called here has no time");
            assert.equal(g.rows[2].sub, "servers · m-1", "a caller it didn't report is its computer's too");
            assert.equal(got[1].note, await w("No agents found"));
            assert.equal(got[1].rows.length, 0);
            assert.deepEqual(got[3].rows.map((r) => r.sub), ["team · claude-opus-4-5"]);
            assert.equal(await page.locator("select").count(), 0, "no native select");
            const wide = await page.evaluate(() => document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth);
            assert.ok(wide <= 0, `the page scrolls sideways by ${wide}px`);
            for (const sel of [".ra-device-name", ".ra-device-name .ra-seen", ".ra-row .name", ".ra-row .sub", ".ra-seen"]) {
              const over = await page.locator("#agents + .remote-agents " + sel).evaluateAll((es) => es.filter((e) => e.getBoundingClientRect().right > document.documentElement.clientWidth + 0.5).length);
              assert.equal(over, 0, `${sel} runs past the window`);
            }
            const lb = await page.locator("#agents + .remote-agents .ra-row").evaluateAll((es) => es.filter((e) => parseFloat(getComputedStyle(e).borderLeftWidth) > 0).length);
            assert.equal(lb, 0, "no left border");
            const cramp = await page.evaluate(`(${cardsTouching.toString()})(document.body)`);
            assert.deepEqual(cramp.out, [], "no two cards touch");
            assert.deepEqual(errors, []);
          } finally { await ctx.close(); }
        });
      }
    }

    await t.test("only reports, no calls: the section shows", async () => {
      const { handler } = server("en", { agents: [], devices: [REPORTED.devices[0]] });
      const { page, errors, ctx } = await opened(browser, 1100, handler, "agents");
      try {
        await others(page);
        await page.locator("#agents + .remote-agents .ra-device[data-reported] .ra-row").first().waitFor();
        assert.equal(await page.locator("#agents + .remote-agents .ra-row").count(), 2);
        assert.deepEqual(errors, []);
      } finally { await ctx.close(); }
    });

    // the real two-magpie run: with agents to install beside the list, the
    // page drew a second section under them on its next render, the
    // computer twice, the second time under a head of its own
    await t.test("agents to install beside the list: each computer once, on every render", async () => {
      const { handler, release } = server("en", REPORTED, { installs: INSTALLS });
      const { page, errors, ctx } = await opened(browser, 1100, handler, "agents");
      try {
        await others(page);
        await page.locator("#agents + .remote-agents .ra-device[data-reported]").first().waitFor();
        release();
        await page.locator("#agentsInstall").waitFor({ state: "attached" });
        await page.locator("#agentsCatalog").waitFor({ state: "attached" });
        for (let i = 0; i < 3; i++) await page.evaluate(async () => { renderAgents(); await import("./remoteagents.js"); await new Promise((r) => setTimeout(r, 0)); });
        const got = await page.evaluate(() => ({
          sections: document.querySelectorAll("#view-agents > .remote-agents").length,
          devices: [...document.querySelectorAll("#view-agents .ra-device")].filter((d) => d.getClientRects().length).length,
          heads: [...document.querySelectorAll("#view-agents .remote-agents > .row-head")].filter((h) => h.getClientRects().length).length,
        }));
        assert.deepEqual(got, { sections: 1, devices: 4, heads: 0 });
        assert.deepEqual(errors, []);
      } finally { await ctx.close(); }
    });

    await t.test("reports that can't be read say so; the calls are still listed", async () => {
      const { handler } = server("zh", { agents: REMOTE.agents, devices: [], devicesUnknown: "Couldn't read what other computers reported" });
      const { page, errors, ctx } = await opened(browser, 420, handler, "agents");
      try {
        await others(page);
        await page.locator("#agents + .remote-agents .ra-row").first().waitFor();
        const got = await read(page, "#agents");
        assert.equal(got.note, await tr(page, "zh", "Couldn't read what other computers reported"));
        assert.equal(got.devices.length, 3);
        assert.deepEqual(errors, []);
      } finally { await ctx.close(); }
    });
  });
}
