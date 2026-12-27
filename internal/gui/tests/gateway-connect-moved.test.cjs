// Connect follows its gateway key when the key changes somewhere else
// (#11684): given a new secret in another window or by the command line,
// Connect went on showing the old one, which the gateway no longer takes,
// until the page was opened again. The page's own 15 second look at the
// keys now reads it again, and only then: a key that has only spent more
// leaves Connect alone. Both engines.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const open = async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(60000);
    await page.addInitScript(() => { try { localStorage.setItem("magpie.gwConnectFolded", "0"); } catch {} });
    const errors = [], events = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const keys = [
      { id: "laptop", name: "Laptop", masked: "sk-magpie-key-…111111" },
      { id: "server", name: "Server", masked: "sk-magpie-key-…222222" },
    ];
    await page.clock.install();
    await page.route("**/*", fixture("en", "light", events, { lan: true, keys }));
    await page.goto("http://magpie.test/?view=gateway");
    const says = (secret) => page.waitForFunction((s) => document.querySelector("#connect .snip")?.textContent.includes(s), secret);
    await page.locator("#connectKey").click();
    await page.locator(".proto-menu .pm-item", { hasText: "Server" }).click();
    await says("fixture-server");
    // the page's timer comes round, and its look at the keys is answered
    const look = async () => {
      const answered = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/caller-keys");
      await page.clock.runFor(15e3);
      await (await answered).finished();
    };
    // what another window or the command line does to a key
    const elsewhere = (action, body) => page.evaluate(([action, body]) =>
      fetch("/api/caller-keys/" + action, { method: "POST", body: JSON.stringify(body) }).then((r) => r.json()), [action, body]);
    const reads = () => events.filter((e) => e.action === "copy-key").length;
    return { page, keys, errors, says, look, elsewhere, reads };
  };

  test(`${engine}: a key's new secret, given elsewhere, is Connect's too`, async (t) => {
    const { page, errors, says, look, elsewhere, reads } = await open(t);
    const { secret } = await elsewhere("rotate-key", { key: "server" });
    assert.match(secret, /^fixture-rotated-/);
    const before = reads();
    await look();
    await says(secret);
    assert(!(await page.locator("#connect .snip").textContent()).includes("fixture-server"), "the old secret is gone");
    assert.equal(reads(), before + 1, "read again once");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a key that only spent more leaves Connect as it is`, async (t) => {
    const { page, keys, errors, look, reads } = await open(t);
    await page.locator("#connect .snip").evaluate((n) => { n.id = "asRead"; });
    const before = reads();
    keys[1].spent = { calls: 3, tokens: 1200, cost: 0.4 };
    await look();
    keys[1].spent = { calls: 4, tokens: 1600, cost: 0.5 };
    await look();
    assert.equal(await page.locator("#asRead").count(), 1, "Connect isn't drawn again under the reader");
    assert.equal(reads(), before, "nor the secret read again");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a look at the keys while the secret is read doesn't lose it`, async (t) => {
    const { page, keys, errors, says, look } = await open(t);
    let letGo, asked;
    const held = new Promise((r) => { letGo = r; }), started = new Promise((r) => { asked = r; });
    await page.route("**/api/caller-keys/copy-key", async (route) => { asked(); await held; await route.fallback(); }, { times: 1 });
    await page.locator("#connectKey").click();
    await page.locator(".proto-menu .pm-item", { hasText: "Laptop" }).click();
    await started;
    keys[0].spent = { calls: 3, tokens: 1200, cost: 0.4 };
    await look();
    letGo();
    await says("fixture-laptop");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a key renamed or switched off elsewhere is followed`, async (t) => {
    const { page, keys, errors, says, look } = await open(t);
    keys[1].name = "Office box";
    await look();
    await page.locator("#connectKey", { hasText: "Office box" }).waitFor();
    await says("fixture-server");
    // at a network address, where only a gateway key is let in
    await page.locator("#connectAddress").click();
    await page.locator(".proto-menu .pm-item", { hasText: "10.0.0.10" }).click();
    await says("fixture-server");
    keys[1].off = true;
    await look();
    await says("fixture-laptop");
    await page.locator("#connectKey", { hasText: "Laptop" }).waitFor();
    assert.deepEqual(errors, []);
  });
}
