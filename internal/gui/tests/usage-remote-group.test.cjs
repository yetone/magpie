// Run with Node's test runner and Playwright on the module path; see README.md.
// A Remote magpie's quotas as a group of their own (huige545 on X: they
// stood merged among this computer's). On the Usage page they are one card
// named for that computer, each of its providers a box there named without
// the computer ("Codex", not "Codex · Office"), the card where it was
// dragged to (one with one provider's cards keeps that card, "GLM · Home"); in the tray panel's Allowances tab they come after this
// computer's, under the computer's name, and its balance is not counted
// among this computer's Balances. A computer that couldn't be read keeps its
// own card saying why. Measured for the gap to the cards beside them, in
// every language at a wide and a narrow width; no backend, the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();

function fixtures(now, panel) {
  const at = iso(now - 5 * 60e3);
  // in the panel, a balance of this computer's last and the remote's first:
  // one run of balances, were they not kept apart
  if (panel) return [
    { provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: "b@x.com", readAt: at, windows: [{ name: "5 hours", used: 50, resetsAt: iso(now + 2 * H) }] },
    { provider: "office/kimi", name: "Kimi · Office", icon: "kimi-color", balance: "¥12.00", from: "Office", kind: "balance", readAt: at, windows: [] },
    { provider: "office/codex", name: "Codex · Office", icon: "openai", plan: "Pro", user: "a@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 30, resetsAt: iso(now + 2 * H) }] },
    { provider: "office/claude", name: "Claude Code · Office", icon: "claude-color", plan: "Max", user: "c@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 12, resetsAt: iso(now + 3 * H) }, { name: "Week", used: 40 }] },
    { provider: "claude", name: "Claude Code", icon: "claude-color", plan: "Pro", user: "d@x.com", readAt: at, windows: [{ name: "5 hours", used: 70, resetsAt: iso(now + H) }] },
    { provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", balance: "$4.00", readAt: at, windows: [] },
  ];
  return [
    { provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: "b@x.com", readAt: at, windows: [{ name: "5 hours", used: 50, resetsAt: iso(now + 2 * H) }] },
    { provider: "office/codex", name: "Codex · Office", icon: "openai", plan: "Pro", user: "a@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 30, resetsAt: iso(now + 2 * H) }] },
    { provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", balance: "$4.00", readAt: at, windows: [] },
    { provider: "office/claude", name: "Claude Code · Office", icon: "claude-color", plan: "Max", user: "c@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 12, resetsAt: iso(now + 3 * H) }, { name: "Week", used: 40 }] },
    { provider: "office/kimi", name: "Kimi · Office", icon: "kimi-color", balance: "¥12.00", from: "Office", kind: "balance", readAt: at, windows: [] },
    { provider: "claude", name: "Claude Code", icon: "claude-color", plan: "Pro", user: "d@x.com", readAt: at, windows: [{ name: "5 hours", used: 70, resetsAt: iso(now + H) }] },
    { provider: "attic", name: "Attic", icon: "magpie", from: "Attic", kind: "subscription", windows: [],
      error: "remote magpie doesn't share its quotas; update magpie on that computer" },
    // one provider's cards: its own card, named for both already
    { provider: "home/zai", name: "GLM · Home", icon: "zai", plan: "Lite", user: "e@x.com", from: "Home", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 5, resetsAt: iso(now + H) }] },
  ];
}

function serve(lang, order, panel) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", usageOrder: order };
  const quotas = fixtures(Date.now(), panel);
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, cost: 0, days: [], agents: [], models: [], keys: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, lang, width, url, order = []) {
  const errors = [];
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, order, url.includes("mode=panel")));
  await page.goto(url);
  return { page, errors };
}

// the Usage page's cards: each card's provider, head, its boxes' names and box
const usageCards = (page) => page.evaluate(() => [...document.querySelectorAll("#subscriptionUsage > .subscription-card")].map((c) => ({
  provider: c.dataset.provider,
  head: c.querySelector(":scope > .subscription-head b").textContent,
  boxes: [...c.querySelectorAll(":scope > .subscription-bound > .subscription-account b")].map((b) => b.textContent),
  text: c.textContent,
  r: c.getBoundingClientRect().toJSON(),
  headBottom: c.querySelector(":scope > .subscription-head").getBoundingClientRect().bottom,
  boxTop: c.querySelector(":scope > .subscription-bound")?.getBoundingClientRect().top,
})));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a Remote magpie's cards on a card of their own`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [1000, 420]) {
        const { page, errors } = await open(browser, lang, width, "http://magpie.test/?view=usage");
        await page.locator('.subscription-card[data-provider="office"]').waitFor();
        await page.waitForFunction(() => !document.querySelector("#subscriptionUsage .skeleton"));
        const cards = await usageCards(page);
        assert.deepEqual(cards.map((c) => c.provider), ["codex", "office", "deepseek", "claude", "attic", "home/zai"], `${width}px`);
        assert.equal(cards.at(-1).head, "GLM · Home");
        const office = cards.find((c) => c.provider === "office");
        assert.equal(office.head, "Office");
        assert.deepEqual(office.boxes, ["Codex", "Claude Code", "Kimi"]);
        assert.ok(!office.text.includes("· Office"), "a box repeats the computer's name");
        // no card of this computer's holds the remote's, and none of the remote's stands alone
        for (const c of cards.filter((c) => c.provider !== "office")) assert.ok(!c.text.includes("Office"), c.provider);
        // a computer not read keeps its card saying why
        assert.equal(await page.locator('.subscription-card[data-provider="attic"] .subscription-error').count(), 1);
        // its first box a head's gap under the computer's name
        const under = office.boxTop - office.headBottom;
        assert.ok(under >= 4 && under <= 12, `head to box ${under}px at ${width}px`);
        // a gap to every card beside it, none on another
        for (const a of cards) for (const b of cards) {
          if (a === b) continue;
          const side = Math.max(a.r.left, b.r.left) < Math.min(a.r.right, b.r.right);
          if (!side || b.r.top < a.r.top) continue;
          const gap = b.r.top - a.r.bottom;
          if (b.r.top >= a.r.bottom - 1) assert.ok(gap >= 6, `${a.provider} → ${b.provider} ${gap}px at ${width}px`);
          else assert.fail(`${a.provider} and ${b.provider} overlap at ${width}px`);
        }
        // its menu has no way to take one of its own out of it
        await page.locator('.subscription-card[data-provider="office"] > .subscription-head').hover();
        await page.locator('.subscription-card[data-provider="office"] > .subscription-head .us-more').click();
        const items = page.locator(".row-menu .rm-item");
        await items.first().waitFor();
        assert.ok(await items.count() >= 1);
        assert.equal(await items.filter({ hasText: /Codex|Claude Code|Kimi/ }).count(), 0);
        await page.keyboard.press("Escape");
        assert.deepEqual(errors, []);
        await page.context().close();
      }
      // dragged first, the computer's card stays first
      const { page, errors } = await open(browser, lang, 1000, "http://magpie.test/?view=usage", ["office", "claude"]);
      await page.locator('.subscription-card[data-provider="office"]').waitFor();
      assert.deepEqual((await usageCards(page)).map((c) => c.provider).slice(0, 2), ["office", "claude"]);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: the panel's Allowances, a Remote magpie's under its name`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [440, 360]) {
        const { page, errors } = await open(browser, lang, width, "http://magpie.test/?mode=panel");
        await page.locator('#ptabs [data-ptab="usage"]').click();
        await page.locator('.panel-quota > .pq-remote[data-from="office"]').waitFor();
        const got = await page.evaluate(() => {
          const kids = [...document.querySelector(".panel-quota").children];
          const sec = kids.find((c) => c.dataset.from === "office");
          return {
            kids: kids.map((c) => c.className.split(" ")[0]),
            at: kids.indexOf(sec),
            head: sec.querySelector(":scope > .pq-rh").textContent,
            groups: [...sec.querySelectorAll(":scope > .pq-group > .pq-gh .pq-gn")].map((n) => n.textContent).filter((n) => n.startsWith("C")),
            bals: [...sec.querySelectorAll(".pq-bal, .pq-group")].map((n) => n.textContent).join("|"),
            local: kids.slice(0, kids.indexOf(sec)).map((c) => c.textContent).join("|"),
            gap: sec.getBoundingClientRect().top - kids[kids.indexOf(sec) - 1].getBoundingClientRect().bottom,
            line: getComputedStyle(sec.querySelector(".pq-rh"), "::after").height,
          };
        });
        assert.equal(got.head, "Office");
        // after every group of this computer's
        assert.ok(got.kids.slice(0, got.at).every((k) => k === "pq-group"), got.kids.join(","));
        assert.ok(!got.kids.slice(got.at + 1).includes("pq-group"), got.kids.join(","));
        assert.deepEqual(got.groups, ["Codex", "Claude Code"]);
        assert.ok(got.bals.includes("Kimi") && !got.bals.includes("· Office"), got.bals);
        // this computer's Balances hold its own alone
        assert.ok(got.local.includes("DeepSeek") && !got.local.includes("Kimi") && !got.local.includes("Office"), got.local);
        assert.ok(got.gap >= 12, `gap above ${got.gap}px at ${width}px`);
        assert.equal(got.line, "1px");
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
