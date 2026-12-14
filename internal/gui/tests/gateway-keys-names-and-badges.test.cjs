// Run with Node's test runner and Playwright on the module path; see README.md.
// #10221: Gateway populates accountNames on initial load and repaints on
// metadata-only refreshes (without swallowing updates during inline editing).
// #10224: Long composite .limit and .key-out badges shrink and ellipsis on
// narrow key cards instead of overflowing .accts.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: gateway shows accountNames on load, repaints metadata refresh, and fits long badges at 320px/420px`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 420, height: 760 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(6000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));

    let accountNames = {
      "codex/user_opaque_1": "Alice Main Account",
      "codex/user_opaque_2": "Bob Very Long Excluded Account Display Name For Overflow Check",
    };
    const keys = [
      {
        id: "work",
        name: "Work",
        masked: "mgp_...333333",
        accounts: ["codex/user_opaque_1"],
        limit: {
          period: "account",
          account: "codex/user_opaque_1",
          accountWindow: "5h",
          cost: 25,
          models: ["codex/gpt-6.3-astra", "claude/claude-opus-5-5"],
        },
        used: {
          cost: 12.34,
          costLimit: 25,
          costLeft: 12.66,
          spent: true,
          period: "account",
          account: "codex/user_opaque_1",
          accountWindow: "5h",
          models: ["codex/gpt-6.3-astra", "claude/claude-opus-5-5"],
          start: new Date(Date.now() - 3600e3).toISOString(),
          reset: new Date(Date.now() + 3600e3).toISOString(),
        },
      },
      {
        id: "excl",
        name: "Excl",
        masked: "mgp_...444444",
        accounts: ["codex/!user_opaque_2"],
      },
    ];
    const base = fixture("en", "light", [], { lan: true, keys });
    await page.route("**/*", async (route) => {
      const url = new URL(route.request().url());
      if (url.pathname === "/api/caller-keys") {
        return route.fulfill({ json: { keys, accountNames, accountGroups: [] } });
      }
      return base(route);
    });

    await page.goto("http://magpie.test/?view=gateway");
    const row = page.locator('#gatewayKeys .acc[data-key="work"]');
    const exclRow = page.locator('#gatewayKeys .acc[data-key="excl"]');
    await row.waitFor();
    await exclRow.waitFor();

    // #10221 initial load: friendly account names render immediately instead of raw opaque IDs
    const text0 = await row.textContent();
    const exclText0 = await exclRow.textContent();
    assert.ok(text0.includes("Alice Main Account"), `expected Alice Main Account on initial load, got: ${text0}`);
    assert.ok(!text0.includes("user_opaque_1"), `raw ID leaked on initial load: ${text0}`);
    assert.ok(exclText0.includes("Bob Very Long Excluded Account"), `expected excluded account name on initial load, got: ${exclText0}`);
    assert.ok(!exclText0.includes("user_opaque_2"), `raw excluded ID leaked on initial load: ${exclText0}`);

    // #10224 narrow card overflow check at 420px and 320px
    for (const width of [420, 320]) {
      await page.setViewportSize({ width, height: 760 });
      const fit = await page.evaluate(() => {
        const accts = document.querySelector("#gatewayKeys");
        const acctsRect = accts.getBoundingClientRect();
        const checks = [];
        for (const sel of [".amodels.limit", ".amodels.key-out"]) {
          const el = document.querySelector(`#gatewayKeys ${sel}`);
          if (!el) continue;
          const r = el.getBoundingClientRect();
          const st = getComputedStyle(el);
          checks.push({
            sel,
            right: r.right,
            acctsRight: acctsRect.right,
            overflow: st.overflow,
            ellipsis: st.textOverflow,
          });
        }
        return checks;
      });
      assert.ok(fit.length >= 2, `expected both .limit and .key-out badges, got: ${JSON.stringify(fit)}`);
      for (const c of fit) {
        assert.ok(c.right <= c.acctsRight + 1, `${c.sel} overflows #gatewayKeys at ${width}px: ${c.right} > ${c.acctsRight}`);
        assert.equal(c.ellipsis, "ellipsis", `${c.sel} missing text-overflow: ellipsis`);
      }
    }

    // #10221 metadata-only refresh: keys unchanged, accountNames changed
    await page.setViewportSize({ width: 900, height: 760 });
    // Start inline rename so refresh must defer without swallowing the update
    await row.locator(".rename").click();
    await row.locator(".rename-in").waitFor();
    accountNames = {
      "codex/user_opaque_1": "Alice Renamed Live",
      "codex/user_opaque_2": "Bob Renamed Live",
    };
    await page.evaluate(() => refreshGatewayKeys());
    // Still renaming: old text untouched
    await page.keyboard.press("Escape");
    await row.locator(".rename-in").waitFor({ state: "detached" });
    // Next refresh picks up the deferred metadata update
    await page.evaluate(() => refreshGatewayKeys());
    await page.waitForFunction(() => document.querySelector('#gatewayKeys .acc[data-key="work"]')?.textContent?.includes("Alice Renamed Live"));
    assert.deepEqual(errors, []);
  });
}
