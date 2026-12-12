// Google Drive sync is offered beside WebDAV, S3, GitHub and Azure Blob
// (shangyuan0818 on X), in a build with magpie's Google client only. Its
// one field is the Google account: Sign in with Google opens Google's page
// in the browser, and the form waits for the sign-in to come back. The
// page only ever holds the sign-in's id, which the save posts; its token
// stays in magpie. The folder in My Drive is under Advanced. Once on, the
// row says Google Drive and the account, and editing it again keeps the
// sign-in on the server. The API is faked; this test never reaches Google.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const translationSource = require("node:fs").readFileSync(path.join(assets, "i18n.js"), "utf8");
const dictionary = new Function(translationSource.slice(0, translationSource.indexOf("\n};") + 3) + "; return I18N;")();

const email = "me@example.com";
const googlePage = "https://accounts.google.com/o/oauth2/v2/auth?client_id=fixture&scope=https%3A%2F%2Fwww.googleapis.com%2Fauth%2Fdrive.file";

// signIn: how the fake's sign-in ends, after `polls` unfinished answers
function serve(lang, posts, calls, { drive = true, signIn = { email }, polls = 1 } = {}) {
  const settings = {
    theme: "light", lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  let sync = { on: false, keys: true, agents: true, library: true, ...(drive ? { drive: true } : {}) };
  let asked = 0, n = 0;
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
    if (pathname === "/api/open") { calls.push(["open", request.postDataJSON().url]); return json({}); }
    if (pathname === "/api/davsync/gdrive-signin") {
      n++;
      calls.push(["signin", "s" + n]);
      asked = 0;
      return json({ id: "s" + n, url: googlePage, done: false });
    }
    if (pathname === "/api/davsync/gdrive-signin-status") {
      const { id } = request.postDataJSON();
      calls.push(["status", id]);
      if (asked++ < polls) return json({ id, done: false });
      return json({ id, done: true, ...signIn });
    }
    if (pathname === "/api/davsync/gdrive-signin-cancel") {
      calls.push(["cancel", request.postDataJSON().id]);
      return json({ id: request.postDataJSON().id, done: true });
    }
    if (pathname === "/api/davsync/save") {
      const body = request.postDataJSON();
      posts.push(body);
      // as the server answers: the account, the sign-in only said to be there
      sync = { on: true, kind: "drive", url: body.url, account: body.url.replace(/^gdrive:\/\//, "").split("/")[0], drive: true,
        passwordSet: true, passphraseSet: true, keys: body.keys, agents: body.agents, library: body.library };
      return json(sync);
    }
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, width, t, opts) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-gdrive-sync.png`), fullPage: true }).catch(() => {});
    }
    await browser.close();
  });
  const page = await (await browser.newContext({ viewport: { width, height: 600 }, reducedMotion: "reduce" })).newPage();
  const posts = [], calls = [], errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.route("**/*", serve(lang, posts, calls, opts));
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
  const who = form.locator(".sync-gdrive-who"), go = form.locator(".sync-gdrive-signin");
  const folder = form.locator(".sync-gdrive-folder");
  return { page, first, form, posts, calls, errors, tr, box, who, go, folder, toEnd, toStart };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [900, 420]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang} ${width}px: Google Drive sync, signed in with Google`, { timeout: 60000 }, async (t) => {
      const { page, first, form, posts, calls, errors, tr, box, who, go, folder, toEnd, toStart } = await open(engine, lang, width, t);
      await toEnd();
      assert.equal(await first.locator(".name").textContent(), tr("WebDAV, S3, GitHub, Azure or Google Drive sync"));
      await first.locator(".val button").click();
      await form.waitFor({ state: "visible" });
      assert.equal(await who.isVisible(), false, "WebDAV shows no Google account");

      await form.locator(".segs .opt", { hasText: "Google Drive" }).click();
      const labels = (await form.locator(":scope > label:visible").allTextContents()).filter(Boolean);
      assert.deepEqual(labels, ["Sync to", "Google account", "Passphrase", "What syncs"].map(tr));
      assert.ok((await form.textContent()).includes(tr("magpie sees only the files it makes in your Google Drive: a folder named magpie in My Drive.")));
      assert.equal(await who.textContent(), tr("Not signed in"));
      assert.equal(await go.textContent(), tr("Sign in with Google"));
      assert.equal(await form.locator("select").count(), 0);
      assert.ok(await form.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the form fits the window");
      assert.ok(await form.locator(".segs").evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the five kinds fit their picker");
      for (const l of await form.locator(":scope > label:visible").all()) {
        assert.equal(await l.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), true, await l.textContent());
      }

      // nothing posted till there is a sign-in
      await box("Passphrase").fill("correct horse");
      await toEnd();
      const save = form.locator(".bar .primary");
      await save.click();
      assert.equal(await form.locator(".editor-error").textContent(), tr("Sign in with Google first"));
      assert.equal(posts.length, 0, "a setup with no sign-in posts nothing");

      // Google's page goes to the browser; the form waits for it to come back
      await go.click();
      await page.waitForFunction((s) => document.querySelector(".sync-gdrive-who")?.textContent === s, tr("Signed in as {email}").replace("{email}", email));
      assert.deepEqual(calls.slice(0, 2), [["signin", "s1"], ["open", googlePage]]);
      assert.ok(calls.some(([k]) => k === "status"), "the form asked how the sign-in went");
      assert.equal(await go.textContent(), tr("Use another account"));
      assert.equal(await form.locator(".editor-error").textContent(), "");
      assert.ok(await form.locator(".sync-gdrive").evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the account's row fits the window");

      // the folder in My Drive, under Advanced
      await toEnd();
      await form.locator("details.sync-advanced summary").click();
      assert.equal(await folder.locator("span").textContent(), tr("Folder in My Drive"));
      await folder.locator("input").fill("/team/");
      assert.ok(await folder.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the folder's row fits the window");
      await toEnd();
      await save.click();
      await form.waitFor({ state: "detached" });
      assert.deepEqual(posts, [{ url: "gdrive://" + email + "/team", googleSignIn: "s1", passphrase: "correct horse", keys: true, agents: true, library: true, memory: true }]);
      assert.equal(calls.some(([k]) => k === "cancel"), false, "a sign-in saved is never cancelled");
      await page.waitForFunction((name) => document.querySelector("#syncList .row.pref .name")?.textContent === name, tr("Google Drive sync"));
      assert.equal(await first.locator(".sub").textContent(), tr("Not synced yet · {host}").replace("{host}", email));

      // editing it again: Google Drive picked, the account and folder kept,
      // and saving needs no sign-in
      await toStart();
      await first.locator(".val button").last().click();
      await form.waitFor({ state: "visible" });
      assert.equal(await form.locator(".segs .opt.on").textContent(), tr("{kind} · on").replace("{kind}", "Google Drive"));
      assert.equal(await who.textContent(), tr("Signed in as {email}").replace("{email}", email));
      assert.equal(await form.locator("details.sync-advanced").evaluate((d) => d.open), true);
      assert.equal(await folder.locator("input").inputValue(), "team");
      assert.ok(await form.evaluate((e) => e.scrollWidth <= e.clientWidth + 1), "the form fits the window");
      await toEnd();
      await form.locator(".bar .primary").click();
      await form.waitFor({ state: "detached" });
      assert.deepEqual(posts[1], { url: "gdrive://" + email + "/team", passphrase: "", keys: true, agents: true, library: true, memory: true });
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: a build without magpie's Google client offers no Google Drive`, { timeout: 60000 }, async (t) => {
    const { first, form, tr, toEnd, errors } = await open(engine, "en", 900, t, { drive: false });
    await toEnd();
    assert.equal(await first.locator(".name").textContent(), tr("WebDAV, S3, GitHub or Azure sync"));
    await first.locator(".val button").click();
    await form.waitFor({ state: "visible" });
    assert.deepEqual(await form.locator(".segs .opt").allTextContents(), ["WebDAV", "S3", "GitHub", "Azure Blob"]);
    assert.deepEqual(errors, []);
  });

  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a sign-in turned down says why, and Cancel ends one under way`, { timeout: 60000 }, async (t) => {
      const { page, first, form, posts, calls, errors, tr, who, go, toEnd } = await open(engine, lang, 900, t, { signIn: { error: "the Google sign-in was cancelled" } });
      await toEnd();
      await first.locator(".val button").click();
      await form.locator(".segs .opt", { hasText: "Google Drive" }).click();
      await go.click();
      await page.waitForFunction((s) => document.querySelector(".sync-form .editor-error")?.textContent === s, tr("the Google sign-in was cancelled"));
      assert.equal(await who.textContent(), tr("Not signed in"));
      assert.equal(await go.textContent(), tr("Sign in with Google"));

      // one under way when the form is cancelled is ended on the server,
      // so its port isn't left open
      await go.click();
      await page.waitForFunction((s) => document.querySelector(".sync-gdrive-who")?.textContent === s, tr("Finish signing in in the browser"));
      await toEnd();
      await form.locator(".bar button", { hasText: new RegExp("^" + tr("Cancel") + "$") }).click();
      await form.waitFor({ state: "detached" });
      await expectCall(page, calls, ["cancel", "s2"]);
      assert.equal(posts.length, 0);
      assert.deepEqual(errors, []);
    });
  }
}

async function expectCall(page, calls, call) {
  for (let i = 0; i < 50 && !calls.some((c) => c[0] === call[0] && c[1] === call[1]); i++) await page.waitForTimeout(20);
  assert.ok(calls.some((c) => c[0] === call[0] && c[1] === call[1]), JSON.stringify(calls));
}
