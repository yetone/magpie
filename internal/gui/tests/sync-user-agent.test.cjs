// Run with Node's test runner and Playwright on the module path; see README.md.
// The User-Agent of S3 and WebDAV sync, for a server that takes a key only
// from the app it was made for (zxg1350480 on X, #11241): under Advanced in
// Sync's form.
// - none set: the server's refusal is said in the page's language, Advanced
//   is folded, the field empty, and Save posts no userAgent;
// - a value the server won't take is refused in the page's language;
// - one typed is posted, trimmed; opened again, Advanced is open with it;
// - WebDAV has its own, GitHub, Azure and Google Drive none;
// - each kind's field there is named in the style of the ticks around it,
//   and as far from the next tick as the form's rows from each other;
// - taken away, it is posted empty;
// - a pasted setup fills it in and opens Advanced.
// The sentences are read from internal/davsync/useragent.go, so one changed
// there without its translations fails here. In all six languages, at 390,
// 420 and 980px, Chromium and WebKit, nothing wider than the window and no
// label cut off. The API is faked; nothing reaches a server.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const { readFileSync } = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, openPart } = require("./reader.cjs");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const tr = (lang, k, vars = {}) => {
  const s = lang === "en" ? k : I18N[lang][k];
  assert.equal(typeof s, "string", `${lang} has ${JSON.stringify(k)}`);
  if (lang !== "en" && k.length > 20) assert.notEqual(s, k, `${lang} leaves ${JSON.stringify(k)} in English`);
  return s.replace(/\{(\w+)\}/g, (_, v) => vars[v]);
};

const source = readFileSync(path.resolve(__dirname, "../../davsync/useragent.go"), "utf8");
const says = (re) => {
  const m = re.exec(source);
  assert.ok(m, `${re} in useragent.go`);
  return m[1];
};
const keyApp = says(/errKeyApp\s*= errors\.New\("([^"]*)"\)/);
const passwordApp = says(/errPasswordApp\s*= errors\.New\("([^"]*)"\)/);
const control = says(/return "", errors\.New\("([^"]*)"\)/);

const RCLONE = "rclone/v1.71.0", ZOTERO = "Zotero/8.0";
const base = { on: true, kind: "s3", url: "s3://backups/magpie", endpoint: "https://s3.cstcloud.cn", region: "us-east-1", user: "AKIAEXAMPLE", pathStyle: true,
  passwordSet: true, passphraseSet: true, keys: true, agents: true, library: true, memory: true, drive: true,
  servers: { webdav: { kind: "webdav", url: "https://data.cstcloud.cn/dav", user: "me@example.com", passwordSet: true } } };
const TEXT = "magpie-sync:v1:AAAABBBBCCCCDDDDEEEEFFFFGGGGHHHH";
const opened = { url: "https://data.cstcloud.cn/dav", user: "me@example.com", password: "app-pw", userAgent: ZOTERO, keys: true, agents: true, library: true, memory: true };

function serve(lang, posts) {
  const settings = {
    theme: "light", lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  let sync = { ...base, error: keyApp };
  return async (route) => {
    const request = route.request();
    const pathname = new URL(request.url()).pathname;
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [] });
    if (pathname === "/api/davsync") return json(sync);
    if (pathname === "/api/davsync/setup-open") return json(opened);
    if (pathname === "/api/davsync/save") {
      const b = request.postDataJSON();
      posts.push(b);
      if (/[\u0000-\u001f\u007f]/.test(b.userAgent || "")) return json({ error: control }, 400);
      sync = { ...sync, userAgent: b.userAgent ?? sync.userAgent, last: new Date(Date.now() - 60000).toISOString() };
      delete sync.error;
      if (!sync.userAgent) delete sync.userAgent;
      return json(sync);
    }
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function fits(page) {
  const wide = await page.evaluate(() => {
    const out = [];
    if (document.scrollingElement.scrollWidth > innerWidth) out.push("page " + document.scrollingElement.scrollWidth);
    for (const r of document.querySelectorAll("#syncList .row.pref, #syncList .row.pref .sub, #syncList .sync-form, #syncList .editor-error, #syncList .sync-user-agent, #syncList .sync-user-agent > *")) {
      const b = r.getBoundingClientRect();
      if (b.width && b.right > innerWidth + 0.5) out.push((r.className || r.tagName) + " " + b.right);
    }
    for (const l of document.querySelectorAll("#syncList .sync-user-agent > span")) if (l.clientWidth && l.scrollWidth > l.clientWidth + 1) out.push("label cut off");
    for (const i of document.querySelectorAll("#syncList .sync-user-agent > input")) if (i.offsetWidth && i.offsetWidth < 140) out.push("field " + i.offsetWidth);
    const say = document.querySelector("#syncList .row.pref .sub");
    if (say.scrollWidth > say.clientWidth + 1) out.push("the row's line cut off");
    return out;
  });
  assert.deepEqual(wide, [], "wider than the window, or cut off");
}

// the rows with a field of their own in Advanced, beside its ticks
async function asTicks(page, kind) {
  const off = await page.evaluate(() => {
    const out = [], stack = document.querySelector("#syncList .sync-advanced > .stack");
    const seen = (e) => e.getClientRects().length > 0;
    const style = (e) => { const s = getComputedStyle(e); return [s.fontSize, s.color, s.fontWeight].join(" "); };
    const rows = [...stack.children].filter(seen);
    const tick = style(rows.find((r) => r.matches("label.tick")).querySelector("span"));
    const gap = parseFloat(getComputedStyle(stack.closest(".sync-form")).rowGap);
    let n = 0;
    rows.forEach((r, i) => {
      const name = r.matches("div:not(.hint)") && r.querySelector(":scope > span");
      if (!name) return;
      n++;
      if (style(name) !== tick) out.push(`${r.className}: ${style(name)}, a tick is ${tick}`);
      const next = rows[i + 1];
      if (!next.matches("label.tick")) return; // GitHub's has its hint under it
      const at = next.getBoundingClientRect().top - Math.max(...[...r.children].map((c) => c.getBoundingClientRect().bottom));
      if (Math.abs(at - gap) > 0.6) out.push(`${r.className}: ${at} to the next tick, the form's rows ${gap}`);
    });
    return n ? out : ["no field"];
  });
  assert.deepEqual(off, [], kind);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [390, 420, 980]) {
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      const w = (k, vars) => tr(lang, k, vars);
      test(`${engine} ${width}px ${lang}: the User-Agent of S3 and WebDAV sync`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const shot = async (name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          // the field clear of the window's foot
          if (await fold.count() && await isOpen()) {
            const field = rows.and(page.locator(":not([hidden])"));
            const { y } = await field.boundingBox();
            if (y > 420) await page.mouse.wheel(0, y - 420);
            await page.waitForTimeout(300);
          }
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-${name}.png`) });
        };
        const waitPost = async (n) => {
          for (let i = 0; i < 250 && posts.length < n; i++) await page.waitForTimeout(20);
          assert.equal(posts.length, n, "saves posted");
          return posts[n - 1];
        };
        const click = async (loc) => { await reach(page, loc); await loc.click(); };
        const exact = (s) => new RegExp("^" + s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$");

        await page.goto("http://magpie.test/");
        await page.locator("#prefs").click();
        await openPart(page, "sync");
        const list = page.locator("#syncList");
        const first = list.locator(".row.pref").first();
        await first.waitFor({ state: "visible" });
        const form = list.locator(".sync-form");
        const fold = form.locator("details.sync-advanced");
        const rows = form.locator(".sync-user-agent");
        const bucket = rows.nth(0), dav = rows.nth(1);
        const edit = async () => {
          await click(first.locator("button", { hasText: exact(w("Edit")) }));
          await form.waitFor({ state: "visible" });
        };
        const isOpen = () => fold.evaluate((d) => d.open);
        const save = () => click(form.locator("button.primary"));
        const hidden = async () => [await bucket.evaluate((e) => e.hidden), await dav.evaluate((e) => e.hidden)];

        // the refusal, in the page's language; nothing set yet
        const line = await first.locator(".sub").textContent();
        assert.doesNotMatch(line, /user-agent=/, "the page names a command");
        assert.ok(line.startsWith(w("Couldn't sync: {error}", { error: w(keyApp) })), line);
        await fits(page);
        await shot("sync-user-agent-refused");
        await edit();
        assert.equal(await isOpen(), false, "Advanced open with none set");
        assert.equal(await bucket.isVisible(), false);
        await save();
        assert.ok(!("userAgent" in await waitPost(1)), "an empty one posted: " + JSON.stringify(posts[0]));
        await form.waitFor({ state: "detached" });

        // one with a tab in it is magpie's to refuse, and said so
        await edit();
        await click(fold.locator("> summary"));
        await bucket.waitFor({ state: "visible" });
        const field = bucket.locator("input");
        assert.equal(await bucket.locator("> span").textContent(), "User-Agent");
        assert.equal(await field.getAttribute("aria-label"), "User-Agent");
        assert.equal(await field.inputValue(), "");
        assert.deepEqual(await hidden(), [false, true], "S3 shows WebDAV's");
        await reach(page, field);
        await fits(page);
        await shot("sync-user-agent-empty");
        await field.fill("rclone\tv1");
        await save();
        await waitPost(2);
        await page.waitForFunction((m) => document.querySelector("#syncList .sync-form .editor-error")?.textContent === m, w(control));
        await fits(page);

        // one typed: posted trimmed
        await field.fill(" " + RCLONE + " ");
        await save();
        assert.equal((await waitPost(3)).userAgent, RCLONE);
        await form.waitFor({ state: "detached" });

        // opened again: shown, Advanced open; each kind has its own or none
        await edit();
        assert.equal(await isOpen(), true, "Advanced folded over a User-Agent");
        assert.equal(await field.inputValue(), RCLONE);
        await reach(page, field);
        await fits(page);
        await shot("sync-user-agent");
        for (const [kind, want] of [["webdav", [true, false]], ["github", [true, true]], ["azure", [true, true]], ["drive", [true, true]], ["s3", [false, true]]]) {
          await click(form.locator(`.segs [data-seg="${kind}"]`));
          assert.deepEqual(await hidden(), want, kind);
          await asTicks(page, kind);
        }
        assert.equal(await dav.locator("input").inputValue(), "", "WebDAV has S3's");

        // taken away
        await field.fill("");
        await save();
        assert.equal((await waitPost(4)).userAgent, "", "taking it away isn't posted");
        await form.waitFor({ state: "detached" });

        // a setup pasted from another computer: WebDAV's is filled in
        await edit();
        assert.equal(await isOpen(), false);
        await form.locator("input[type=password]:visible").last().fill("correct horse");
        await form.locator("input:visible").first().evaluate((i, s) => {
          const dt = new DataTransfer();
          dt.setData("text/plain", s);
          i.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
        }, TEXT);
        await dav.waitFor({ state: "visible" });
        assert.equal(await isOpen(), true, "Advanced folded over a pasted User-Agent");
        assert.equal(await dav.locator("input").inputValue(), ZOTERO);
        assert.deepEqual(await hidden(), [true, false]);
        await fits(page);
        await save();
        const last = await waitPost(5);
        assert.deepEqual([last.url, last.userAgent], ["https://data.cstcloud.cn/dav", ZOTERO]);
        // the sentence a WebDAV server's refusal gets is translated too
        w(passwordApp);
        assert.deepEqual(errors, []);
      });
    }
  }
}
