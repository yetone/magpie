// A live share's sign-in sheet in real browsers: a guest by name, then the
// same guest by an emailed code (keeping their id), a wrong code, the
// right one, and signing out, in each of the site's languages. The link's
// page and the API are the worker's own (shares.js page, live.js api) on
// D1 stood in for by node:sqlite and a mail binding that keeps what it
// was given. Chromium and WebKit. Not a *.test.mjs, so CI's `node --test
// site/*.test.mjs` (no browsers there) leaves it out; run it by hand where
// Playwright is on NODE_PATH:
//   node site/signin.browser.mjs [screenshot-dir]
import { createRequire } from "node:module";
import { mkdir } from "node:fs/promises";
import assert from "node:assert/strict";
import { api as shareAPI, page } from "./shares.js";
import { api } from "./live.js";
import { d1 } from "./d1stub.mjs";
import { bucket } from "./r2stub.mjs";

const { chromium, webkit } = createRequire(import.meta.url)("playwright");
const shots = process.argv[2];
if (shots) await mkdir(shots, { recursive: true });

// the room isn't what this is about: a page with db and user only
function namespace() {
  return { idFromName: (n) => n, get: () => ({ fetch: async () => new Response(JSON.stringify({ ok: true }), { headers: { "Content-Type": "application/json" } }) }) };
}

const WORDS = {
  en: { locale: "en-US", in: "Sign in", name: "Name others see", send: "Send code", join: "Join", wrong: "That isn't the code" },
  zh: { locale: "zh-CN", in: "登录", name: "别人看到的名字", send: "发送验证码", join: "加入", wrong: "验证码不对" },
  "zh-tw": { locale: "zh-TW", in: "登入", name: "別人看到的名字", send: "傳送驗證碼", join: "加入", wrong: "驗證碼不對" },
  ja: { locale: "ja-JP", in: "サインイン", name: "ほかの人に見える名前", send: "コードを送信", join: "参加", wrong: "コードが違います" },
  de: { locale: "de-DE", in: "Anmelden", name: "Name, den andere sehen", send: "Code senden", join: "Beitreten", wrong: "Das ist nicht der Code" },
};

let fails = 0, runs = 0;
for (const [ename, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  const browser = await engine.launch();
  for (const [lang, w] of Object.entries(WORDS)) {
    runs++;
    const sent = [];
    const env = { SHARES_DB: d1(), SHARES: bucket(), LIVE: namespace(), LIVE_KEY: "browser-live-key-0123456789", EMAIL: { send: async (m) => (sent.push(m), { messageId: "x" }) } };
    const ctx = { waitUntil() {} };
    const f = new FormData();
    f.set("meta", JSON.stringify({ title: "Poll", description: "", files: ["index.html"], capabilities: { db: { rules: [{ path: "votes", read: "view", write: "owner" }] }, user: { scopes: ["profile"] } }, owner: "u_0123456789abcdef01234567" }));
    f.set("0", new Blob(["<!doctype html><title>Poll</title><p>vote"]));
    const made = await (await shareAPI(new Request("https://usemagpie.ai/api/shares", { method: "POST", body: f, headers: { "CF-Connecting-IP": "198.51.100.7" } }), env, ctx)).json();

    const context = await browser.newContext({ locale: w.locale, viewport: { width: 900, height: 600 } });
    const errors = [];
    await context.route("**/*", async (route) => {
      const r = route.request();
      const url = new URL(r.url());
      if (url.host !== "magpieusercontent.com") return route.fulfill({ status: 200, contentType: "text/html", body: "<!doctype html><p>frame" });
      const body = ["GET", "HEAD"].includes(r.method()) ? undefined : r.postDataBuffer();
      const req = new Request(url, { method: r.method(), headers: { ...(await r.allHeaders()), "CF-Connecting-IP": "198.51.100.8" }, body });
      const res = (await api(req, env, ctx)) || (await page(req, env)) || new Response("not found", { status: 404 });
      return route.fulfill({ status: res.status, headers: Object.fromEntries(res.headers), body: Buffer.from(await res.arrayBuffer()) });
    });
    const p = await context.newPage();
    p.on("pageerror", (e) => errors.push(e.message));
    const me = p.locator(".me"), sheet = p.locator(".sheet");
    const nm = p.locator(".sheet .nm"), em = p.locator(".sheet .em"), cd = p.locator(".sheet .cd"), go = p.locator(".sheet [type=submit]");
    const shot = async (n) => {
      if (!shots || ename !== "chromium") return;
      await p.waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running"));
      await p.screenshot({ path: `${shots}/${lang}-${n}.png`, clip: { x: 560, y: 0, width: 340, height: 220 } });
    };
    try {
      await p.goto(`https://magpieusercontent.com/a/${made.id}`);
      await me.filter({ hasText: w.in }).waitFor();
      // a guest by name: the mail field is there, and empty it is a plain join
      await me.click();
      await sheet.waitFor();
      assert.equal(await nm.getAttribute("placeholder"), w.name);
      assert.equal(await em.isVisible(), true);
      assert.equal(await go.textContent(), w.join);
      await shot("1-guest");
      await nm.fill("Bo");
      await go.click();
      await me.filter({ hasText: "Bo" }).waitFor();
      const guest = await p.evaluate(() => JSON.parse(localStorage.getItem("magpie.visitor")));
      const guestID = env.SHARES_DB.raw.prepare("SELECT id FROM visitors").get().id;
      assert.equal(!!guest.signed, false);
      // then by email: a code, a wrong one, the right one
      await me.click();
      await em.fill("bo@example.com");
      assert.equal(await go.textContent(), w.send);
      await shot("2-email");
      await go.click();
      await cd.waitFor();
      assert.equal(await nm.isVisible(), false);
      assert.equal(await em.isVisible(), false);
      assert.equal(await go.textContent(), w.join);
      assert.equal(sent.length, 1);
      assert.equal(sent[0].to, "bo@example.com");
      const code = sent[0].text.match(/\b([0-9]{6})\b/)[1];
      await cd.fill(code === "000000" ? "111111" : "000000");
      await go.click();
      await p.waitForFunction(() => document.querySelector(".sheet .cd").validationMessage !== "");
      assert.equal(await cd.evaluate((e) => e.validationMessage), w.wrong);
      await shot("3-code");
      await cd.fill(code);
      await go.click();
      await p.waitForFunction(() => (JSON.parse(localStorage.getItem("magpie.visitor") || "null") || {}).signed === true);
      await me.filter({ hasText: "Bo" }).waitFor();
      // the guest's id, now signed in; the mail field gone from the sheet
      assert.equal(env.SHARES_DB.raw.prepare("SELECT visitor FROM identities").get().visitor, guestID);
      await me.click();
      await sheet.waitFor();
      assert.equal(await em.isVisible(), false);
      await shot("4-signed");
      // signing out ends this device's key
      assert.equal(env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM visitor_keys").get().n, 1);
      await p.locator(".sheet .out").click();
      await me.filter({ hasText: w.in }).waitFor();
      assert.equal(env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM visitor_keys").get().n, 0);
      assert.equal(await p.evaluate(() => localStorage.getItem("magpie.visitor")), null);
      assert.deepEqual(errors, []);
      console.log(`ok ${ename} ${lang}`);
    } catch (e) {
      fails++;
      console.log(`not ok ${ename} ${lang}: ${e.message}`);
    }
    await context.close();
  }
  await browser.close();
}
console.log(`${runs - fails}/${runs} ok`);
process.exit(fails ? 1 : 0);
