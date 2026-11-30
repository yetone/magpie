// Run with Node's test runner and Playwright on the module path; see README.md.
// A magpie in a container with an update webhook (Sunwuyuan on Discord):
// the version row's Update asks the webhook, says it's asking, then what
// came back (taken, its status, no answer, unreachable). Settings › About
// folds the webhook under Advanced, in a container only: set with an
// address and a token, refused with the server's reason, shown by its host
// alone, removed in one click. Every language, both engines, narrow; no
// click moves the page, nothing is a native select. No backend, the API is
// faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, openPart } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOST = "watchtower:8080";
const available = (hook) => ({ state: "available", current: "0.1.900", latest: "0.1.901", hook: { host: HOST, ...hook } });

function server(lang, ctl) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status) => route.fulfill({ json: data, status: status || 200 });
    const settings = () => ({ theme: "light", lang, version: "0.1.900", dir: "/config/magpie", gateway: "http://127.0.0.1:3425", lanURLs: [], fx: { rate: 7.2 },
      ...(ctl.show ? { updateHookShow: true } : {}), ...(ctl.host ? { updateHookHost: ctl.host, updateHookTokenSet: ctl.token, updateHookEnv: !!ctl.env } : {}) });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/settings/update-hook") {
      const body = req.postDataJSON();
      ctl.posts.push(["hook", body]);
      if (body.hook && !/^https?:\/\//.test(body.hook)) return json({ error: "an update webhook is an http:// or https:// address, like http://watchtower:8080/v1/update" }, 400);
      ctl.host = body.hook ? new URL(body.hook).host : "";
      ctl.token = !!body.hook && !!body.token;
      return json(settings());
    }
    if (url.pathname === "/api/update/install") {
      ctl.posts.push(["install", req.postDataJSON()]);
      ctl.update = available({ state: "sent" }); // the row's next look
      return json(available({ state: "sending" }));
    }
    if (url.pathname === "/api/update") return json(ctl.update);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const scrolls = (page) => page.evaluate(() => [window.scrollY, document.scrollingElement.scrollTop, ...[...document.querySelectorAll(".view")].map((v) => v.scrollTop)].join(","));
// the reader's own scroll, a wheel: the page holds its scroll against one
// a script makes (scrollOnPurpose)
async function inView(page, loc) {
  const view = page.locator("#view-settings");
  await view.hover();
  for (let i = 0; i < 40; i++) {
    const box = await loc.boundingBox(), v = await view.boundingBox();
    if (box && v && box.y >= v.y + 4 && box.y + box.height <= v.y + v.height - 4) break;
    await page.mouse.wheel(0, box && v && box.y < v.y ? -180 : 180);
    await page.waitForTimeout(16);
  }
  await page.waitForTimeout(250);
}
// Playwright's own scroll to the target is not the page's: it is done,
// and settled, before the scroll is taken. still: what must stay where it
// is on screen, when the page may grow above it (a refusal's longer line
// over the field typed in), which the browser's scroll anchoring holds
async function click(page, loc, still) {
  await inView(page, loc);
  const before = still ? (await still.boundingBox()).y : await scrolls(page);
  await loc.click();
  await page.waitForTimeout(150);
  if (still) assert.ok(Math.abs((await still.boundingBox()).y - before) < 1, "the click moved the field");
  else assert.equal(await scrolls(page), before, "the click must not scroll the page");
}

async function open(browser, lang, ctl, errors, width) {
  const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
  await page.route("**/*", server(lang, ctl));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=settings");
  await settingsDrawn(page);
  await openPart(page, "about");
  await page.locator("#setPage-about").waitFor({ state: "visible" });
  return page;
}

// what the page says, in its language; in any but English, not English
async function says(page, lang, key, vars) {
  const [said, known] = await page.evaluate(([k, v, l]) => [t(k, v), l === "en" || k in (I18N[l] || {})], [key, vars, lang]);
  assert.ok(known, `${lang} doesn't say ${JSON.stringify(key)}`);
  return said;
}

const langs = ["en", "zh", "zh-TW", "ja", "de"];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the version row's Update asks the update webhook, in every language", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of [900, 420]) {
      await t.test(lang + " at " + width + "px", async () => {
        const ctl = { posts: [], show: true, update: available({}) }, errors = [];
        const page = await open(browser, lang, ctl, errors, width);
        const row = page.locator("#about .row.pref").first();
        const sub = row.locator(".sub");
        await sub.filter({ hasText: await says(page, lang, "Update asks {host} to update the container", { host: HOST }) }).waitFor();
        await click(page, row.getByRole("button", { name: await says(page, lang, "Update"), exact: true }));
        assert.deepEqual(ctl.posts, [["install", {}]], "Update asks the webhook once");
        await sub.filter({ hasText: await says(page, lang, "Asking {host} to update the container…", { host: HOST }) }).waitFor();
        // the row looks again and finds it taken
        await sub.filter({ hasText: await says(page, lang, "{host} took it and updates the container to {v}", { host: HOST, v: "0.1.901" }) }).waitFor();
        // what a failed ask says, each way it fails
        for (const [hook, key, vars] of [
          [{ state: "error", code: 401 }, "{host} answered {code}", { host: HOST, code: 401 }],
          [{ state: "error", timeout: true }, "{host} didn't answer in 3 minutes; the update may still be under way there", { host: HOST }],
          [{ state: "error", detail: "connection refused" }, "Couldn't reach {host}: {detail}", { host: HOST, detail: "connection refused" }],
        ]) {
          await page.evaluate((u) => renderUpdate(document.querySelector("#about .row.pref"), u), available(hook));
          await sub.filter({ hasText: await says(page, lang, key, vars) }).waitFor();
          await row.getByRole("button", { name: await says(page, lang, "Try again"), exact: true }).waitFor();
          const box = await row.boundingBox(), s = await sub.boundingBox();
          assert.ok(s.x + s.width <= box.x + box.width + 1, "the line stays inside its row");
        }
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(over <= 0, `the page scrolls sideways by ${over}px`);
        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }
  });

  test(engine + ": Settings › About › Advanced sets the update webhook, in a container only", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    // out of a container: no fold
    await t.test("out of a container", async () => {
      const ctl = { posts: [], update: { state: "latest", current: "0.1.900" } }, errors = [];
      const page = await open(browser, "en", ctl, errors, 900);
      await page.locator("#about .update-mirror-row").waitFor();
      await page.waitForTimeout(300);
      assert.equal(await page.locator(".update-hook-fold").count(), 0);
      assert.deepEqual(errors, []);
      await page.context().close();
    });
    for (const lang of langs) for (const width of [900, 420]) {
      await t.test(lang + " at " + width + "px", async () => {
        const ctl = { posts: [], show: true, update: { state: "latest", current: "0.1.900" } }, errors = [];
        const page = await open(browser, lang, ctl, errors, width);
        const fold = page.locator("#setPage-about > details.update-hook-fold");
        await fold.waitFor();
        assert.equal(await fold.evaluate((d) => d.open), false, "folded at first");
        assert.equal(await fold.evaluate((d) => d.previousElementSibling?.id), "about", "under the page's list");
        await click(page, fold.locator("summary"));
        const row = fold.locator(".row.update-hook-row");
        assert.equal((await row.locator(".name").innerText()).trim(), await says(page, lang, "Update webhook"));
        await row.locator(".sub", { hasText: await says(page, lang, "Update asks it to update this container, as Watchtower's /v1/update does") }).waitFor();
        await click(page, row.getByRole("button", { name: await says(page, lang, "Set up"), exact: true }));
        const addr = row.locator("input.update-hook-input"), tok = row.locator("input.update-hook-token");
        await addr.waitFor();
        assert.equal(await tok.getAttribute("type"), "password");
        assert.equal(await tok.getAttribute("placeholder"), await says(page, lang, "Token (optional)"));
        assert.equal(await addr.getAttribute("aria-label"), await says(page, lang, "Webhook address"));
        const save = row.getByRole("button", { name: await says(page, lang, "Save"), exact: true });
        // a bad address: refused, and why, in the page's language
        await addr.fill("watchtower:8080/v1/update");
        await click(page, save, addr);
        await row.locator(".sub.err", { hasText: await says(page, lang, "an update webhook is an http:// or https:// address, like http://watchtower:8080/v1/update") }).waitFor();
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-update-hook-edit.png`), fullPage: true });
        }
        await addr.fill("http://watchtower:8080/v1/update");
        await tok.fill("s3cr3t-token");
        await click(page, save);
        assert.deepEqual(ctl.posts.at(-1), ["hook", { hook: "http://watchtower:8080/v1/update", token: "s3cr3t-token" }]);
        // shown by its host, never the address or token
        const code = page.locator(".update-hook-fold .update-hook-row code");
        await code.waitFor();
        assert.equal((await code.innerText()).trim(), HOST + " · " + await says(page, lang, "with a token"));
        assert.equal(await page.evaluate(() => document.body.innerHTML.includes("s3cr3t")), false);
        assert.equal(await page.locator(".update-hook-fold").evaluate((d) => d.open), true, "stays open after the save");
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(over <= 0, `the page scrolls sideways by ${over}px`);
        assert.equal(await page.locator("#setPage-about select").count(), 0, "no native select");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-update-hook-set.png`), fullPage: true });
        await click(page, page.locator(".update-hook-fold .update-hook-row").getByRole("button", { name: await says(page, lang, "Remove"), exact: true }));
        assert.deepEqual(ctl.posts.at(-1), ["hook", { hook: "" }]);
        await page.locator(".update-hook-fold .update-hook-row").getByRole("button", { name: await says(page, lang, "Set up"), exact: true }).waitFor();
        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }
    // MAGPIE_UPDATE_HOOK's: said so, and no Remove
    await t.test("from the environment", async () => {
      const ctl = { posts: [], show: true, host: HOST, token: false, env: true, update: { state: "latest", current: "0.1.900" } }, errors = [];
      const page = await open(browser, "en", ctl, errors, 900);
      const fold = page.locator("#setPage-about > details.update-hook-fold");
      await fold.waitFor();
      await click(page, fold.locator("summary"));
      const row = fold.locator(".row.update-hook-row");
      await row.locator(".sub", { hasText: "From MAGPIE_UPDATE_HOOK" }).waitFor();
      assert.equal(await row.getByRole("button", { name: "Remove", exact: true }).count(), 0);
      assert.deepEqual(errors, []);
      await page.context().close();
    });
  });
}
