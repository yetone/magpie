// Azure Blob sync is offered beside WebDAV, S3 and GitHub (canlee886 on
// X). The form takes the container's SAS URL, pasted whole, and posts it as
// the container; an account key instead goes under Advanced, its row shown
// for Azure Blob only. Once on, the row says Azure Blob and the container's
// address without its token, and editing it again keeps the secret on the
// server. The API is faked; this test never reaches Azure.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const translationSource = require("node:fs").readFileSync(path.join(assets, "i18n.js"), "utf8");
const dictionary = new Function(translationSource.slice(0, translationSource.indexOf("\n};") + 3) + "; return I18N;")();

const sas = "sv=2022-11-02&ss=b&srt=co&sp=racwdl&se=2027-01-01T00%3A00%3A00Z&spr=https&sig=fixture%2Bsig%3D";
const address = "https://acct.blob.core.windows.net/magpie-sync/team";

function serve(lang, posts) {
  const settings = {
    theme: "light", lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  let sync = { on: false, keys: true, agents: true, library: true };
  return async (route) => {
    const request = route.request();
    const pathname = new URL(request.url()).pathname;
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/davsync") return json(sync);
    if (pathname === "/api/davsync/save") {
      const body = request.postDataJSON();
      posts.push(body);
      // as the server answers: the address without its token, the secret
      // only said to be there
      sync = { on: true, kind: "azure", url: "azure://acct/magpie-sync/team", container: body.container.replace(/\?.*$/, ""),
        passwordSet: true, accountKey: !!body.password, passphraseSet: true, keys: body.keys, agents: body.agents, library: body.library };
      return json(sync);
    }
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, width, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-azure-sync.png`), fullPage: true }).catch(() => {});
    }
    await browser.close();
  });
  const page = await (await browser.newContext({ viewport: { width, height: 600 }, reducedMotion: "reduce" })).newPage();
  const posts = [], errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.route("**/*", serve(lang, posts));
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  await page.goto("http://magpie.test/");
  await page.locator("#prefs").click();
  await page.locator("#setTab-sync").click();
  const list = page.locator("#syncList");
  const first = list.locator(".row.pref").first();
  await first.waitFor({ state: "visible" });
  // magpie moves the page only for the reader (scrollOnPurpose), so a row
  // out of sight is wheeled to, never scrolled into view
  const wheel = async (dy, done) => {
    await page.mouse.move(width / 2, 300);
    for (let i = 0; i < 120 && !(await done()); i++) {
      await page.mouse.wheel(0, dy);
      await page.waitForTimeout(15);
    }
    await page.waitForTimeout(300);
  };
  const view = (f) => page.locator("#view-settings").evaluate(f);
  const toEnd = () => wheel(80, async () => (await view((v) => v.scrollHeight - v.clientHeight - v.scrollTop)) <= 0.5);
  const toStart = () => wheel(-80, async () => (await view((v) => v.scrollTop)) <= 0.5);
  const form = list.locator(".sync-form");
  const tr = (key) => dictionary[lang]?.[key] || key;
  const box = (label) => form.locator(":scope > label:visible", { hasText: new RegExp("^" + tr(label) + "$") }).locator("xpath=following-sibling::div[1]").locator("input");
  const key = form.locator(".sync-azure-key");
  return { page, first, form, posts, errors, tr, box, key, toEnd, toStart };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [900, 420]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang} ${width}px: Azure Blob sync by a container's SAS URL`, { timeout: 60000 }, async (t) => {
      const { page, first, form, posts, errors, tr, box, key, toEnd, toStart } = await open(engine, lang, width, t);
      await toEnd();
      assert.equal(await first.locator(".name").textContent(), tr("WebDAV, S3, GitHub or Azure sync"));
      await first.locator(".val button").click();
      await form.waitFor({ state: "visible" });

      // the account key's row is Azure Blob's alone
      const adv = form.locator("details.sync-advanced");
      await adv.locator("summary").click();
      assert.equal(await key.isVisible(), false, "WebDAV shows no account key");
      await adv.locator("summary").click();

      await form.locator(".segs .opt", { hasText: "Azure Blob" }).click();
      const labels = (await form.locator(":scope > label:visible").allTextContents()).filter(Boolean);
      assert.deepEqual(labels, ["Sync to", "Container", "Passphrase", "What syncs"].map(tr));
      assert.ok((await form.textContent()).includes(tr("The container's SAS URL, with Read, Add, Create, Write, Delete and List. A folder named magpie is made in it.")));
      assert.equal(await form.locator("select").count(), 0);
      assert.ok(await form.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the form fits the window");
      assert.ok(await form.locator(".segs").evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the four kinds fit their picker");
      for (const l of await form.locator(":scope > label:visible").all()) {
        assert.equal(await l.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), true, await l.textContent());
      }

      // nothing posted till there is a container and a way in
      await box("Passphrase").fill("correct horse");
      await toEnd();
      const save = form.locator(".bar .primary");
      await save.click();
      assert.equal(await form.locator(".editor-error").textContent(), tr("Paste the container's SAS URL"));
      await box("Container").fill(address);
      await save.click();
      assert.equal(await form.locator(".editor-error").textContent(), tr("Paste the SAS URL with its token, or give the account key under Advanced"));
      assert.equal(posts.length, 0, "an incomplete setup posts nothing");

      await box("Container").fill(address + "?" + sas);
      await save.click();
      await form.waitFor({ state: "detached" });
      assert.deepEqual(posts, [{ container: address + "?" + sas, password: "", passphrase: "correct horse", keys: true, agents: true, library: true, memory: true }]);
      await page.waitForFunction((name) => document.querySelector("#syncList .row.pref .name")?.textContent === name, tr("Azure Blob sync"));
      assert.equal(await first.locator(".sub").textContent(), tr("Not synced yet · {host}").replace("{host}", address));

      // editing it again: Azure Blob picked, the address without its token,
      // the token said to be kept
      await toStart();
      await first.locator(".val button").last().click();
      await form.waitFor({ state: "visible" });
      assert.equal(await form.locator(".segs .opt.on").textContent(), tr("{kind} · on").replace("{kind}", "Azure Blob"));
      assert.equal(await box("Container").inputValue(), address);
      assert.ok((await form.textContent()).includes(tr("Its SAS token is saved: paste a new SAS URL to replace it.")));
      assert.ok(await form.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the form fits the window");
      assert.deepEqual(errors, []);
    });
  }
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: Azure Blob sync by an account key, under Advanced`, { timeout: 60000 }, async (t) => {
      const { page, first, form, posts, errors, tr, box, key, toEnd, toStart } = await open(engine, lang, 420, t);
      await toEnd();
      await first.locator(".val button").click();
      await form.locator(".segs .opt", { hasText: "Azure Blob" }).click();
      await box("Container").fill(address);
      await box("Passphrase").fill("correct horse");
      await toEnd();
      await form.locator("details.sync-advanced summary").click();
      assert.equal(await key.locator("span").textContent(), tr("Account key"));
      await key.locator("input").fill("ZmFrZS1hY2NvdW50LWtleQ==");
      assert.ok(await key.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the key's row fits the window");
      await toEnd();
      await form.locator(".bar .primary").click();
      await form.waitFor({ state: "detached" });
      assert.deepEqual(posts, [{ container: address, password: "ZmFrZS1hY2NvdW50LWtleQ==", passphrase: "correct horse", keys: true, agents: true, library: true, memory: true }]);
      await page.waitForFunction((name) => document.querySelector("#syncList .row.pref .name")?.textContent === name, tr("Azure Blob sync"));

      // editing it again: Advanced open on the key, which stays on the server
      await toStart();
      await first.locator(".val button").last().click();
      await form.waitFor({ state: "visible" });
      assert.equal(await form.locator("details.sync-advanced").evaluate((d) => d.open), true);
      assert.equal(await key.locator("input").inputValue(), "");
      assert.equal(await key.locator("input").getAttribute("placeholder"), tr("saved · type a new one to replace it"));
      assert.equal((await form.textContent()).includes(tr("Its SAS token is saved: paste a new SAS URL to replace it.")), false);
      assert.deepEqual(errors, []);
    });
  }
}
