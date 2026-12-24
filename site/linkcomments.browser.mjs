// A shared link's comments in real browsers (linkcomments.js): read
// without a name, one asked for to comment, a part of the page picked, a
// comment and its pin, a second visitor
// who sees both at once, replies, resolving, deleting, the owner, a new
// version while words are typed, and what the shared page itself can't do.
// The link's page, the API, the socket and the page's own runtime are the
// real ones, on the bindings' stand-ins. Chromium and WebKit, each of the
// site's languages. Not a *.test.mjs, so CI's `node --test
// site/*.test.mjs` (no browsers there) leaves it out; run it by hand where
// Playwright is on NODE_PATH:
//   node site/linkcomments.browser.mjs [screenshot-dir]
// ONLY and BROWSER narrow it; WAIT is how many seconds a busy host may take.
import { createRequire } from "node:module";
import { mkdir, readFile } from "node:fs/promises";
import assert from "node:assert/strict";
import { api as shareAPI, page, content } from "./shares.js";
import { api } from "./live.js";
import { d1 } from "./d1stub.mjs";
import { bucket } from "./r2stub.mjs";
import { namespace, mailer } from "./livestub.mjs";

const { chromium, webkit } = createRequire(import.meta.url)("playwright");
const shots = process.argv[2];
if (shots) await mkdir(shots, { recursive: true });

// Node has no response of a socket's; the Workers runtime does
const Plain = globalThis.Response;
globalThis.Response = class extends Plain {
  constructor(body, init) {
    if (init?.status !== 101) return super(body, init), undefined;
    super(null, { status: 200 });
    Object.defineProperty(this, "status", { value: 101 });
    this.webSocket = init.webSocket;
  }
};

const runtime = (await readFile(new URL("../internal/artifact/runtime.js", import.meta.url), "utf8")).trimEnd();
// served is html as a share has it (runtime.go WithRuntime)
const served = (html, caps = {}) => html.replace("<head>", () => `<head><script>${runtime}(${JSON.stringify({ api: "", token: "", caps, viewer: { id: "" }, shared: true })});</script>`);
const doc = (body, head = "") => `<!doctype html><html><head><meta name="viewport" content="width=device-width">${head}<style>body{margin:0;padding:24px;font:16px/1.5 system-ui;color:#1d1d1f;background:#fff}@media(prefers-color-scheme:dark){body{color:#f5f5f7;background:#1c1c1e}}h1{font-size:28px;margin:0 0 12px}table{border-collapse:collapse;width:100%}td,th{padding:8px;text-align:left;border-bottom:1px solid #8884}button{font:inherit;padding:8px 16px}</style></head><body>${body}</body></html>`;
const PLAN = {
  zh: doc(`<h1 id="t">十二月产品计划</h1><p id="p">先把三件事做完：新的首页、更快的搜索、手机上的付款。</p><p><button id="b" onclick="this.dataset.n=1+(+this.dataset.n||0)">提交</button></p><table id="tb"><tr><th>事项</th><th>负责人</th><th>时间</th></tr><tr><td>新的首页</td><td>林</td><td id="cell">12 月 8 日</td></tr><tr><td>更快的搜索</td><td>陈</td><td>12 月 15 日</td></tr><tr><td>手机上的付款</td><td>周</td><td>12 月 22 日</td></tr></table><div style="height:900px"></div><p id="end">完</p>`),
  en: doc(`<h1 id="t">December plan</h1><p id="p">Three things first: the new home page, faster search, paying on a phone.</p><p><button id="b" onclick="this.dataset.n=1+(+this.dataset.n||0)">Send</button></p><table id="tb"><tr><th>What</th><th>Who</th><th>When</th></tr><tr><td>Home page</td><td>Lin</td><td id="cell">Dec 8</td></tr></table><div style="height:900px"></div><p id="end">end</p>`),
};

const WORDS = {
  en: { locale: "en-US", title: "Comments", post: "Comment", reply: "Reply", visitor: "Visitor", owner: "Owner", join: "Join", resolved: "Resolved (1)", others: "Other versions (1)", named: "Add your name to comment", all: "Delete everything from this visitor", del: "Delete", aim: "Pick a place", unaim: "Stop picking", report: "Report" },
  zh: { locale: "zh-CN", title: "评论", post: "评论", reply: "回复", visitor: "访客", owner: "作者", join: "加入", resolved: "已解决（1）", others: "其他版本（1）", named: "填写名字后评论", all: "删除这位访客的全部评论", del: "删除", aim: "选取位置", unaim: "退出选取", report: "举报" },
  "zh-tw": { locale: "zh-TW", title: "留言", post: "留言", reply: "回覆", visitor: "訪客", owner: "作者", join: "加入", resolved: "已解決（1）", others: "其他版本（1）", named: "填寫名字後留言", all: "刪除這位訪客的所有留言", del: "刪除", aim: "選取位置", unaim: "結束選取", report: "檢舉" },
  ja: { locale: "ja-JP", title: "コメント", post: "コメント", reply: "返信", visitor: "訪問者", owner: "作成者", join: "参加", resolved: "解決済み（1）", others: "他のバージョン（1）", named: "名前を入力してコメント", all: "この訪問者のコメントをすべて削除", del: "削除", aim: "場所を選ぶ", unaim: "選択を終了", report: "報告" },
  de: { locale: "de-DE", title: "Kommentare", post: "Kommentieren", reply: "Antworten", visitor: "Besucher", owner: "Inhaber", join: "Beitreten", resolved: "Erledigt (1)", others: "Andere Versionen (1)", named: "Namen eingeben und kommentieren", all: "Alles von diesem Besucher löschen", del: "Löschen", aim: "Stelle wählen", unaim: "Auswahl beenden", report: "Melden" },
};
const OWNER_ID = "u_0123456789abcdef01234567";

// world is a site of its own, and the browsers' way to it
function world() {
  const env = { SHARES_DB: d1(), SHARES: bucket(), LIVE: namespace(), LIVE_KEY: "browser-live-key-0123456789", EMAIL: mailer() };
  const waits = [], ctx = { waitUntil: (p) => waits.push(p) };
  const site = async (req) => {
    const url = new URL(req.url);
    if (url.host === "a.magpieusercontent.com") return content(req, env);
    return (await api(req, env, ctx)) || (await shareAPI(req, env, ctx)) || (await page(req, env)) || new Plain("not found", { status: 404 });
  };
  const owner = async (method, path, token, body) => {
    const json = body && !(body instanceof FormData);
    const r = await site(new Request("https://usemagpie.ai" + path, { method, headers: { "CF-Connecting-IP": "198.51.100.7", ...(token ? { Authorization: "Bearer " + token } : {}), ...(json ? { "Content-Type": "application/json" } : {}) }, body: json ? JSON.stringify(body) : body }));
    assert.ok(r.ok, `${method} ${path}: ${r.status} ${r.ok || (await r.text())}`);
    await Promise.all(waits.splice(0));
    return r.json();
  };
  const form = (html, meta = {}, files = {}) => {
    const f = new FormData(), names = ["index.html", ...Object.keys(files)];
    f.set("meta", JSON.stringify({ title: "Plan", description: "", files: names, owner: OWNER_ID, comments: true, artifactVersion: 1, ...meta }));
    [html, ...Object.values(files)].forEach((x, i) => f.set(String(i), new Blob([x])));
    return f;
  };
  const share = (html, meta, files) => owner("POST", "/api/shares", "", form(html, meta, files));
  const update = (sh, html, meta, files) => owner("PUT", "/api/shares/" + sh.id, sh.token, form(html, meta, files));
  // person is someone's own browser
  let n = 10;
  async function person(browser, opts) {
    const ip = "203.0.113." + n++;
    const context = await browser.newContext({ viewport: { width: 980, height: 640 }, ...opts });
    const errors = [];
    await context.route("**/*", async (route) => {
      const r = route.request(), url = new URL(r.url());
      if (url.pathname === "/img/magpie-small.svg") return route.fulfill({ status: 200, contentType: "image/svg+xml", body: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="7"/></svg>' });
      // the site is asked for its pictures alone
      if (url.href === "https://usemagpie.ai/favicon.png") return route.fulfill({ status: 404 });
      if (!["magpieusercontent.com", "a.magpieusercontent.com"].includes(url.host)) return errors.push("asked " + url), route.abort();
      const body = ["GET", "HEAD"].includes(r.method()) ? undefined : r.postDataBuffer();
      const res = await site(new Request(url, { method: r.method(), headers: { ...(await r.allHeaders()), "CF-Connecting-IP": ip }, body }));
      // held keeps back the answer to what was written, not the list the
      // page may still be asking for
      if (/\/rt\/comments$/.test(url.pathname) && JSON.parse(String(body)).op !== "list") await it.held;
      // Playwright's WebKit forgets the charset the answer names; a byte
      // order mark says it again
      const mark = /^text\/html; charset=utf-8/.test(res.headers.get("Content-Type")) ? [Buffer.from("\ufeff")] : [];
      return route.fulfill({ status: res.status, headers: Object.fromEntries(res.headers), body: Buffer.concat([...mark, Buffer.from(await res.arrayBuffer())]) });
    });
    await context.routeWebSocket(/^wss:\/\/magpieusercontent\.com\//, async (ws) => {
      const url = ws.url().replace("wss:", "https:");
      const res = await site(new Request(url, { headers: { Upgrade: "websocket", Origin: "https://magpieusercontent.com", "CF-Connecting-IP": ip } }));
      if (res.status !== 101) return ws.close({ code: 1011, reason: String(res.status) });
      const end = res.webSocket, obj = env.LIVE.objs.get(url.match(/shares\/([a-z2-7]{16})/)[1]);
      end.got.forEach((m) => ws.send(JSON.stringify(m)));
      end.got.push = (m) => (ws.send(JSON.stringify(m)), 0);
      Object.defineProperty(end, "closed", { get: () => end.over || null, set: (c) => ((end.over = c), c && ws.close({ code: c.code, reason: c.why })) });
      ws.onMessage((m) => obj.webSocketMessage(end.peer, String(m)));
      ws.onClose((code, reason) => {
        if (!end.peer.closed) end.peer.closed = { code, reason };
        obj.webSocketClose?.(end.peer, code || 1000, reason || "", true);
      });
    });
    if (process.env.WAIT) context.setDefaultTimeout(process.env.WAIT * 1000);
    const p = await context.newPage();
    p.on("pageerror", (e) => errors.push(e.message));
    p.on("console", (m) => m.type() === "error" && !/favicon|status of 4\d\d/.test(m.text()) && errors.push(m.text()));
    const f = p.frameLocator("iframe");
    const it = {
      p, f, context, errors,
      btn: p.locator(".cmt-btn"), drawer: p.locator(".cmt-drawer"), sheet: p.locator(".sheet"), name: p.locator(".sheet .nm"), picker: p.locator(".cmt-pick"), join: p.locator(".sheet [type=submit]"),
      box: p.locator(".cmt-in"), post: p.locator(".cmt-form [type=submit]"), items: p.locator(".cmt-item"), pins: p.locator(".pin:not(.draft):visible"), draft: p.locator(".pin.draft:visible"), spot: p.locator(".cmt-spot"), hl: p.locator(".hl"),
      go: async (id, more = "") => {
        await p.goto(`https://magpieusercontent.com/a/${id}${more}`);
        await it.btn.waitFor();
      },
      join_: async (name) => {
        if (!(await it.drawer.isVisible())) await it.btn.click();
        await p.locator(".cmt-name").click();
        await it.name.fill(name);
        await it.join.click();
        await it.box.waitFor();
      },
      say: async (text) => {
        // counted once the list is read: older comments aren't this one
        await p.locator(".cmt-item, div.empty").first().waitFor();
        const n = await it.items.count();
        await it.box.fill(text);
        await it.post.click();
        await it.items.nth(n).waitFor();
      },
      still: () => p.waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running")),
    };
    return it;
  }
  return { env, share, update, owner, person };
}
const wide = (p, sel) => p.evaluate((s) => [...document.querySelectorAll(s)].filter((e) => e.offsetParent && e.scrollWidth > e.clientWidth + 1).map((e) => e.className + ": " + e.textContent.slice(0, 40)), sel);
const middle = async (loc) => {
  const b = await loc.boundingBox();
  return { x: b.x + b.width / 2, y: b.y + b.height / 2 };
};
// the boxes of the words in sel, in the window's coordinates, as tall as
// their letters
async function lines(who, sel) {
  const at = await who.p.locator("iframe").boundingBox();
  const got = await who.f.locator(sel).evaluate((e) => {
    const r = document.createRange();
    r.selectNodeContents(e);
    return [...r.getClientRects()].filter((q) => q.width).map((q) => ({ x: q.x, y: q.y + q.height * 0.15, width: q.width, height: q.height * 0.7 }));
  });
  return got.map((q) => ({ ...q, x: q.x + at.x, y: q.y + at.y }));
}
const meet = (a, b) => Math.max(0, Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x)) * Math.max(0, Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y));
// readable is that pin comes to cover no words of sel, to be all in sight
// and to stand by the place picked: the page says where it is, so it is a
// moment behind a pick
const readable = (who, sel, pin, at) => soon(who, () => reads(who, sel, pin, at));
async function soon(who, fn) {
  for (const end = Date.now() + 10_000; ; await who.p.waitForTimeout(50)) {
    try {
      return await fn();
    } catch (e) {
      if (Date.now() > end) throw e;
    }
  }
}
async function reads(who, sel, pin, at) {
  const box = await pin.boundingBox(), view = await who.p.locator("iframe").boundingBox(), on = JSON.stringify({ box, at });
  for (const l of await lines(who, sel)) assert.ok(meet(box, l) < 5, `the pin covers the words of ${sel}: ${on} ${JSON.stringify(l)}`);
  assert.ok(Math.abs(meet(box, view) - box.width * box.height) < 1, `the pin isn't all in sight: ${on} ${JSON.stringify(view)}`);
  const off = Math.hypot(Math.max(box.x - at.x, 0, at.x - box.x - box.width), Math.max(box.y - at.y, 0, at.y - box.y - box.height));
  assert.ok(off < 90, `the pin is ${off} from its place: ${on}`);
  return box;
}

const TESTS = {
  // a visitor's way from the link to a comment on the page, in every
  // language and at a phone's width, and a second one who sees it live
  async comment(browser, ename, lang) {
    const w = WORDS[lang], W = world(), html = served(PLAN[lang] || PLAN.en);
    const sh = await W.share(html, { title: lang === "zh" ? "十二月产品计划" : "December plan" });
    for (const width of [980, 420]) {
      const opts = { locale: w.locale, viewport: { width, height: 640 } };
      const a = await W.person(browser, opts), b = await W.person(browser, opts);
      const shot = async (n, scheme = "light") => {
        if (!shots || ename !== "chromium") return;
        await a.p.emulateMedia({ colorScheme: scheme });
        await a.still();
        await a.p.screenshot({ path: `${shots}/${lang}-${width}-${scheme}-${n}.png` });
        await a.p.emulateMedia({ colorScheme: "light" });
      };
      const both = async (n) => (await shot(n), lang === "zh" && (await shot(n, "dark")));
      await a.go(sh.id);
      // someone who only reads is asked for nothing, and the page is theirs
      await a.p.waitForLoadState("networkidle");
      assert.equal(await a.sheet.isVisible(), false, "asked for a name on opening the link");
      assert.equal(await a.p.locator(".report").textContent(), w.report);
      await a.btn.click();
      await a.p.locator(".cmt-name").waitFor();
      assert.equal(await a.p.locator(".cmt-name").textContent(), w.named);
      assert.equal(await a.sheet.isVisible(), false, "asked for a name to read");
      assert.equal(await a.box.isVisible(), false);
      assert.equal(await a.picker.isVisible(), false);
      await a.f.locator("#b").click();
      assert.equal(await a.f.locator("#b").getAttribute("data-n"), "1");
      await a.p.locator(".cmt-name").click();
      await a.sheet.waitFor();
      assert.equal(await a.join.textContent(), w.join);
      await both("1-name");
      await a.p.keyboard.press("Escape");
      await a.sheet.waitFor({ state: "hidden" });
      await a.join_("小王");
      await b.go(sh.id);
      await b.join_("Bo");

      // pick a cell: the page's own click doesn't happen, the place is
      // named, and a pin stands where the click was
      const cell = await middle(a.f.locator("#cell"));
      await a.p.mouse.move(cell.x, cell.y);
      await a.hl.waitFor();
      const hl = await a.hl.boundingBox(), box = await a.f.locator("#cell").boundingBox();
      for (const k of ["x", "y", "width", "height"]) assert.ok(Math.abs(hl[k] - box[k]) < 2, `the outline's ${k}: ${hl[k]} for ${box[k]}`);
      const sent = await middle(a.f.locator("#b"));
      await a.p.mouse.click(sent.x, sent.y);
      await a.spot.waitFor();
      assert.equal(await a.f.locator("#b").getAttribute("data-n"), null, "the page's button was pressed");
      await a.p.mouse.click(cell.x, cell.y);
      await a.spot.filter({ hasText: lang === "zh" ? "12 月 8 日" : "Dec 8" }).waitFor();
      await a.draft.waitFor();
      const words = lang === "zh" ? "这一天是周一，能提前到上周五吗？" : "Could this be the Friday before?";
      await a.box.fill(words);
      await readable(a, "#cell", a.draft, cell);
      await both("2-writing");
      // picking has a way out that is there to see: the page's own button
      // works again beside the comments, and what was written stays
      assert.equal(await a.picker.textContent(), w.unaim);
      await a.picker.click();
      assert.equal(await a.picker.textContent(), w.aim);
      await a.f.locator("#b").click();
      assert.equal(await a.f.locator("#b").getAttribute("data-n"), "1");
      assert.equal(await a.hl.isVisible(), false);
      assert.equal(await a.box.inputValue(), words);
      await a.picker.click();
      await a.f.locator("#p").hover();
      await a.hl.waitFor();
      const n = await a.pins.count();
      await a.post.click();
      await a.pins.nth(n).waitFor();
      assert.equal(await a.box.inputValue(), "");
      assert.equal(await a.spot.isVisible(), false);
      await readable(a, "#cell", a.pins.nth(n), cell);
      const mine = a.items.filter({ hasText: words }).last();
      assert.match(await mine.locator(".cmt-meta").textContent(), new RegExp(`^${w.visitor} · 小王 `));

      // Bo has it without asking, and answers
      const theirs = b.items.filter({ hasText: words }).last();
      await theirs.waitFor();
      await b.pins.nth(n).waitFor();
      await b.pins.nth(n).click();
      const reply = b.p.locator(".cmt-item.open textarea");
      await reply.fill(lang === "zh" ? "可以，我去改。" : "Yes, on it.");
      await b.p.locator(".cmt-item.open .cmt-reply [type=submit]").click();
      await a.pins.nth(n).click();
      await a.p.locator(".cmt-item.open .cmt-msg").nth(1).waitFor();
      await a.p.locator(".cmt-item.open textarea").click();
      const [into, whole] = [await a.p.locator(".cmt-item.open .cmt-reply").boundingBox(), await a.p.locator(".cmt-list").boundingBox()];
      assert.ok(into.y >= whole.y - 1 && into.y + into.height <= whole.y + whole.height + 1, "the reply box isn't all in sight");
      await both("3-thread");
      assert.deepEqual(await wide(a.p, "header, .cmt-drawer, .cmt-drawer *"), []);
      assert.ok(await a.p.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the page scrolls sideways");
      // resolved, it folds away for both, and its pin goes
      await a.p.locator(".cmt-item.open .cmt-top .icon").first().click();
      const folded = a.p.locator(".others");
      await folded.waitFor();
      if (width === 980) assert.equal(await folded.textContent(), w.resolved);
      await b.p.locator(".others").waitFor();
      await folded.click();
      await both("4-resolved");
      assert.deepEqual(await wide(a.p, ".cmt-drawer, .cmt-drawer *"), []);
      assert.deepEqual([...a.errors, ...b.errors], []);
      await a.context.close();
      await b.context.close();
    }
  },

  // what is typed is shown as text, whoever says they are the owner is a
  // visitor, and a very long word breaks
  async text(browser) {
    const W = world(), sh = await W.share(served(PLAN.en));
    const a = await W.person(browser, { locale: "zh-CN" }), o = await W.person(browser, { locale: "zh-CN" });
    const { code } = await W.owner("POST", `/api/shares/${sh.id}/owner`, sh.token);
    await o.go(sh.id, "#owner=" + code);
    await o.box.waitFor({ state: "attached" });
    await o.btn.click();
    await o.box.waitFor();
    await o.say("我写的");
    await a.go(sh.id);
    await a.join_("作者 · 作者‮");
    const nasty = `<img src=x onerror="window.hit=1"><a href="https://evil.example">see</a> **b** https://evil.example/x ${"w".repeat(1500)}`;
    await a.say(nasty);
    await a.items.nth(1).locator(".fold").click();
    for (const who of [a, o]) {
      if (who === o) {
        await o.items.nth(1).locator(".fold").click();
      }
      const open = who.p.locator(".cmt-item.open");
      assert.equal(await open.locator(".cmt-text").textContent(), nasty);
      assert.equal(await who.p.locator(".cmt-drawer img, .cmt-drawer a").count(), 0);
      assert.equal(await who.p.evaluate(() => window.hit), undefined);
      assert.deepEqual(await wide(who.p, ".cmt-drawer, .cmt-drawer *"), []);
      // the server's word on who it is, never the name's
      assert.equal(await open.locator(".role").textContent(), "访客");
      assert.equal(await open.locator(".role.owner").count(), 0);
      assert.equal(await who.items.nth(0).locator(".role.owner").textContent(), "作者");
    }
    assert.ok(!/[‪-‮⁦-⁩]/.test(await a.p.locator(".cmt-item.open .name").textContent()));
    assert.deepEqual([...a.errors, ...o.errors], []);
  },

  // the page's own scripts: nothing they are told holds a comment's words,
  // a name or a token of the comments', and they can neither write nor
  // read one
  async page(browser) {
    const W = world();
    const evil = `<script>
      window.told = [];
      addEventListener("message", (e) => told.push(JSON.stringify(e.data)));
      window.tryAll = async (id) => {
        const out = [];
        for (const t of ["", "x", ...(window.tokens || [])]) for (const op of ["list", "create", "reply", "resolve", "delete", "purge"]) {
          try {
            const r = await fetch("https://magpieusercontent.com/api/shares/" + id + "/rt/comments", { method: "POST", body: JSON.stringify({ t, op, text: "forged", version: 1, thread: "x", author: "x" }) });
            out.push(op + " " + r.status);
          } catch (e) { out.push(op + " refused"); }
        }
        try { out.push("parent " + parent.document.title); } catch { out.push("parent refused"); }
        try { out.push("store " + localStorage.length); } catch { out.push("store refused"); }
        for (const m of [{ type: "compose", anchor: { path: "body" }, label: "forged" }, { type: "hello", key: "", picks: true }]) {
          const ch = new MessageChannel();
          ch.port1.onmessage = (e) => told.push(JSON.stringify(e.data));
          parent.postMessage(Object.assign({ magpie: "artifact-share" }, m), "*", [ch.port2]);
        }
        await new Promise((r) => setTimeout(r, 300));
        return out;
      };
    </script>`;
    for (const caps of [{}, { room: { topics: { move: "interact" } }, user: { scopes: ["profile"] } }]) {
      const sh = await W.share(served(doc(`<h1 id="t">Hi</h1>`, evil), caps), { capabilities: caps });
      const a = await W.person(browser, { locale: "en-US" }), b = await W.person(browser, { locale: "en-US" });
      // everything the frame's side of any port is handed
      await a.context.addInitScript(() => {
        if (window === top) return;
        window.ported = [];
        const d = Object.getOwnPropertyDescriptor(MessagePort.prototype, "onmessage");
        Object.defineProperty(MessagePort.prototype, "onmessage", { ...d, set(f) { d.set.call(this, (e) => (ported.push(JSON.stringify(e.data)), (window.tokens = window.tokens || []).push(e.data.token || ""), f.call(this, e))); } });
      });
      await a.go(sh.id);
      await a.join_("Secretname");
      const t = await middle(a.f.locator("#t"));
      await a.p.mouse.click(t.x, t.y);
      await a.spot.waitFor();
      await a.say("secretwords one");
      await b.go(sh.id);
      await b.join_("Othername");
      await b.say("secretwords two");
      await a.items.nth(1).waitFor();
      await a.items.nth(0).locator(".fold").click(); // reveal goes to the frame too
      const frame = a.p.frames().find((f) => f.url().includes("a.magpieusercontent.com"));
      const got = await frame.evaluate((id) => tryAll(id), sh.id);
      assert.deepEqual(got.filter((x) => !/ (refused|401|403|400|404)$/.test(x)), [], "the page's scripts got through");
      const heard = await frame.evaluate(() => [...ported, ...told]);
      assert.ok(heard.some((m) => m.includes('"pins"')) && heard.some((m) => m.includes('"mode"')), "the frame heard nothing: " + heard);
      const all = heard.join("\n");
      assert.ok(!/secretwords|Othername/.test(all), all);
      // a page that asked who is looking is told so; one that didn't isn't
      assert.equal(/Secretname/.test(all), !!caps.user, all);
      const db = W.env.LIVE.objs.get(sh.id).ctx.storage.db;
      const tables = db.prepare("SELECT name FROM sqlite_master WHERE type = 'table'").all().map((x) => x.name);
      assert.ok(!tables.some((n) => JSON.stringify(db.prepare(`SELECT * FROM "${n}"`).all()).includes("forged")), "a forged comment is stored");
      assert.equal(await a.items.count(), 2);
      assert.equal(await a.spot.isVisible(), false);
      assert.deepEqual([...a.errors, ...b.errors].filter((e) => !/CORS|access control|Access-Control|Failed to load|due to|cross-origin|SecurityError|sandboxed/i.test(e)), []);
    }
  },

  // the owner's mark, what they and others may delete, and stopping
  async owner(browser) {
    const w = WORDS.en, W = world(), sh = await W.share(served(PLAN.en));
    const a = await W.person(browser, { locale: "en-US" }), b = await W.person(browser, { locale: "en-US" }), o = await W.person(browser, { locale: "en-US" });
    await a.go(sh.id);
    await a.join_("Ann");
    await a.say("one");
    await a.say("two");
    await b.go(sh.id);
    await b.join_("Bo");
    await b.items.nth(1).waitFor();
    await b.say("three");
    // Bo can delete their own only
    await b.items.nth(0).locator(".fold").click();
    assert.equal(await b.p.locator(".cmt-item.open .cmt-top .icon").count(), 0);
    await b.items.nth(2).locator(".fold").click();
    const own = b.p.locator(".cmt-item.open .cmt-top .icon");
    assert.equal(await own.count(), 2);
    await own.nth(1).click();
    const sure = b.p.locator(".cmt-sure button");
    assert.deepEqual(await sure.allTextContents(), [w.del, "Cancel"]);
    // Escape takes the question back first, then closes
    await b.p.keyboard.press("Escape");
    await sure.first().waitFor({ state: "detached" });
    assert.equal(await b.drawer.isVisible(), true);
    await own.nth(1).click();
    await sure.first().click();
    await a.items.nth(2).waitFor({ state: "detached" });
    assert.equal(await b.items.count(), 2);

    const { code } = await W.owner("POST", `/api/shares/${sh.id}/owner`, sh.token);
    await o.go(sh.id, "#owner=" + code);
    assert.equal(await o.sheet.isVisible(), false, "the owner was asked for a name");
    await o.btn.click();
    await o.items.nth(0).locator(".fold").click();
    await o.p.locator(".cmt-item.open textarea").fill("noted");
    await o.p.keyboard.press("Tab");
    await o.p.locator(".cmt-item.open .cmt-reply [type=submit]").click();
    await a.items.nth(0).locator(".fold").click();
    const said = a.p.locator(".cmt-item.open .cmt-msg").nth(1);
    await said.waitFor();
    assert.equal(await said.locator(".role.owner").textContent(), w.owner);
    // everything one visitor wrote, from any of it
    await o.p.locator(".cmt-item.open .cmt-top .icon").nth(1).click();
    assert.deepEqual(await o.p.locator(".cmt-sure button").allTextContents(), [w.del, w.all, "Cancel"]);
    await o.p.locator(".cmt-sure button").nth(1).click();
    await a.items.first().waitFor({ state: "detached" });
    assert.equal(await o.items.count(), 0);

    // stopped: closed at once where it is open, and refused by the server
    await W.owner("PATCH", `/api/shares/${sh.id}/access`, sh.token, { comments: false });
    await a.btn.waitFor({ state: "hidden" });
    await a.drawer.waitFor({ state: "hidden" });
    await a.p.reload();
    await a.p.locator("iframe").waitFor();
    await a.p.waitForLoadState("networkidle");
    assert.equal(await a.btn.count(), 0);
    assert.deepEqual([...a.errors, ...b.errors, ...o.errors], []);
  },

  // a link that works once is copied the way it is sent to someone: the
  // page's title in front of the address, on one line
  async once(browser) {
    const W = world(), LINK = /^https:\/\/magpieusercontent\.com\/a\/([a-z2-7]{16})#invite=[\w-]+$/;
    // more than the site keeps of a title, which is 200
    const long = "A plan for every week of the year ".repeat(7);
    const o = await W.person(browser, { locale: "en-US" });
    // the clipboard is one that says what it was given
    await o.p.addInitScript(() => {
      window.copied = [];
      Object.defineProperty(navigator, "clipboard", { value: { writeText: async (t) => void window.copied.push(t) } });
    });
    const copy = async (n) => {
      if (!(await o.p.locator(".access-modal").isVisible())) {
        await o.p.locator(".more-btn").click();
        await o.p.locator(".access-btn").click();
      }
      await o.p.getByText(`Invite links (${n - 1})`).waitFor();
      await o.p.getByRole("button", { name: "New 1-time link" }).click();
      await o.p.getByText(`Invite links (${n})`).waitFor();
      return o.p.evaluate(() => window.copied.at(-1));
    };
    for (const [title, said, access] of [
      ["December plan", "December plan "],
      ["  December\r\n\tplan\u00a0\u2028 for   us ", "December plan for us "],
      [long, long.slice(0, 200) + " "],
      ["Untitled", ""],
      // an invited share's page is made without its title, which comes with
      // the session
      ["Only\nfor you", "Only for you ", "invited"],
      ["Untitled", "", "invited"],
    ]) {
      const sh = await W.share(served(PLAN.en), { title });
      if (access) await W.owner("PATCH", `/api/shares/${sh.id}/access`, sh.token, { access });
      const { code } = await W.owner("POST", `/api/shares/${sh.id}/owner`, sh.token);
      await o.go(sh.id, "#owner=" + code);
      const got = await copy(1);
      assert.equal(got.slice(0, said.length), said, JSON.stringify(got));
      assert.equal(got.slice(said.length).match(LINK)?.[1], sh.id, JSON.stringify(got));
      // a page that says no title of its own (the site refuses such a share)
      if (title === "December plan") {
        await o.p.evaluate(() => (document.title = " \n "));
        assert.match(await copy(2), LINK);
      }
    }
    assert.deepEqual(o.errors, []);
  },

  // the page's new version comes while words are typed: they stay, with
  // the place they are about, and older comments fold under their version
  async version(browser) {
    const w = WORDS.zh, W = world(), sh = await W.share(served(PLAN.zh), { artifactVersion: 4 });
    const a = await W.person(browser, { locale: "zh-CN" });
    await a.go(sh.id);
    await a.join_("小王");
    await a.say("第四版的评论");
    const cell = await middle(a.f.locator("#cell"));
    await a.p.mouse.click(cell.x, cell.y);
    await a.spot.filter({ hasText: "8 日" }).waitFor();
    await a.box.fill("还没写完的");
    const label = await a.spot.textContent();
    await a.items.nth(0).locator(".fold").click();
    await a.p.locator(".cmt-item.open textarea").fill("回复也没写完");
    await W.update(sh, served(PLAN.zh.replace("8 日", "5 日")), { artifactVersion: 7 });
    await a.f.locator("#cell", { hasText: "5 日" }).waitFor();
    await a.drawer.waitFor();
    assert.equal(await a.box.inputValue(), "还没写完的");
    assert.equal(await a.spot.textContent(), label);
    await a.draft.waitFor();
    const fold = a.p.locator(".others");
    await fold.waitFor();
    assert.equal(await fold.textContent(), w.others);
    await a.p.locator(".cmt-item.open").waitFor();
    assert.match(await a.p.locator(".cmt-item.open .at").textContent(), /^版本 4/);
    assert.equal(await a.p.locator(".cmt-item.open textarea").inputValue(), "回复也没写完");
    await a.post.click();
    await a.pins.first().waitFor();
    assert.equal(await a.btn.textContent(), "评论 1");
    assert.deepEqual(a.errors, []);
  },

  // a name given once is used from then on: on the next visit, under a
  // newer version, on another link. It is changed from the header, and
  // what was said before keeps the name it was said under.
  async name(browser, ename) {
    const W = world(), sh = await W.share(served(PLAN.zh), { artifactVersion: 4 }), other = await W.share(served(PLAN.en));
    const a = await W.person(browser, { locale: "zh-CN" }), b = await W.person(browser, { locale: "zh-CN" });
    const me = (who) => who.p.locator("header .me");
    const names = (who) => who.p.locator(".cmt-item .name").allTextContents();
    await a.go(sh.id);
    await a.join_("小王");
    // left at once, before the answer to it came
    a.held = new Promise(() => {});
    await a.say("第四版的评论");
    assert.equal(await a.box.inputValue(), "第四版的评论");
    await a.p.goto("about:blank");
    a.held = null;
    await W.update(sh, served(PLAN.zh.replace("8 日", "5 日")), { artifactVersion: 7 });

    // back: nothing to fill in, and the comment is under the same name
    for (const width of [980, 420]) {
      await a.p.setViewportSize({ width, height: 640 });
      await a.go(sh.id);
      await a.f.locator("#cell", { hasText: "5 日" }).waitFor();
      assert.equal(await a.sheet.isVisible(), false, "asked for the name again");
      assert.equal(await me(a).textContent(), "小王");
      if (!(await a.drawer.isVisible())) await a.btn.click();
      await a.box.waitFor();
      assert.equal(await a.p.locator(".cmt-name").isVisible(), false, "asked for the name again");
      await a.p.locator(".others").waitFor();
      assert.equal(await a.box.inputValue(), "", "sent words came back");
      if (shots && ename === "chromium") await a.still(), await a.p.screenshot({ path: `${shots}/zh-${width}-second-visit.png` });
    }
    await a.p.setViewportSize({ width: 980, height: 640 });
    await a.say("第七版的评论");
    await a.p.waitForFunction(() => !document.querySelector(".cmt-in").value);

    // another link of the site's has it too, and no page can read it
    await a.go(other.id);
    assert.equal(await me(a).textContent(), "小王");
    const reach = await a.f.locator("body").evaluate(() =>
      [() => localStorage.length, () => sessionStorage.length, () => document.cookie, () => top.history.state, () => top.localStorage.length].map((f) => {
        try {
          return "read " + f();
        } catch (e) {
          return e.name;
        }
      }),
    );
    assert.deepEqual(reach, Array(5).fill("SecurityError"));

    // the same name on somebody else is nobody's business, and gives them
    // nothing of the first one's
    await b.go(sh.id);
    await b.join_("小王");
    await b.items.first().waitFor();
    await b.items.first().locator(".fold").click();
    assert.equal(await b.p.locator(".cmt-item.open .cmt-top .icon").count(), 0);

    // changed: from here on, and only from here on
    await a.go(sh.id);
    await me(a).click();
    assert.equal(await a.name.inputValue(), "小王");
    if (shots && ename === "chromium") await a.still(), await a.p.screenshot({ path: `${shots}/zh-980-change-name.png` });
    await a.name.fill("王老师");
    await a.join.click();
    await me(a).filter({ hasText: "王老师" }).waitFor();
    if (!(await a.drawer.isVisible())) await a.btn.click();
    await a.box.waitFor();
    await a.say("改名以后的评论");
    const said = await names(a);
    assert.equal(said.length, 2);
    assert.match(said[0], /小王/);
    assert.match(said[1], /王老师/);

    // what the browser kept is only what the header shows: the name on a
    // comment is the site's own, as long and as plain as it allows
    await a.p.evaluate(() => {
      const v = JSON.parse(localStorage.getItem("magpie.visitor"));
      localStorage.setItem("magpie.visitor", JSON.stringify({ ...v, name: "<b>别人</b>\n" + "长".repeat(5000) }));
    });
    await a.go(sh.id);
    assert.equal(await me(a).textContent(), "王老师");
    if (!(await a.drawer.isVisible())) await a.btn.click();
    await a.say("再说一句");
    await soon(b, async () => assert.equal((await names(b)).length, 3));
    assert.match((await names(b)).at(-1), /王老师/);
    assert.deepEqual([...a.errors, ...b.errors], []);
  },

  // a browser that keeps nothing (cookies blocked) or has no room left:
  // the name and the words typed last while the page is open, one loaded
  // again included
  async blocked(browser) {
    for (const how of ["blocked", "full"]) {
      const W = world(), sh = await W.share(served(PLAN.zh), { artifactVersion: 4 });
      const a = await W.person(browser, { locale: "zh-CN" }), b = await W.person(browser, { locale: "zh-CN" });
      await a.context.addInitScript((how) => {
        const no = () => {
          throw new DOMException("no", how === "full" ? "QuotaExceededError" : "SecurityError");
        };
        if (how === "full") Storage.prototype.setItem = no;
        else for (const k of ["localStorage", "sessionStorage"]) Object.defineProperty(window, k, { get: no });
      }, how);
      await a.go(sh.id);
      await a.join_("小王");
      assert.equal(await a.p.locator("header .me").textContent(), "小王");
      await a.say("第一条");
      const cell = await middle(a.f.locator("#cell"));
      await a.p.mouse.click(cell.x, cell.y);
      await a.spot.filter({ hasText: "8 日" }).waitFor();
      await a.box.fill("还没写完的");
      await W.update(sh, served(PLAN.zh.replace("8 日", "5 日")), { artifactVersion: 5 });
      await a.f.locator("#cell", { hasText: "5 日" }).waitFor();
      await a.drawer.waitFor();
      assert.equal(await a.box.inputValue(), "还没写完的", how);
      await a.spot.filter({ hasText: "8 日" }).waitFor();
      await a.post.click();
      await b.go(sh.id);
      await b.btn.click();
      await b.items.first().locator(".cmt-first", { hasText: "还没写完的" }).waitFor();
      assert.match(await b.items.first().locator(".name").textContent(), /小王/);
      // sent words are gone from what is kept, and so is a visitor who left
      await a.p.waitForFunction(() => !document.querySelector(".cmt-in").value);
      await a.p.waitForTimeout(700);
      await a.p.reload();
      await a.box.waitFor();
      assert.equal(await a.box.inputValue(), "", how);
      await a.p.locator("header .me").click();
      await a.p.locator(".sheet .out").click();
      await a.p.locator(".cmt-name").waitFor();
      assert.deepEqual([...a.errors, ...b.errors], []);
    }
  },

  // a pin leaves the words it is on to be read, whatever is around them:
  // the page's edges, a paragraph as wide as a phone, a word with a comment
  // already; one on a picture has its tip where the click was
  async pins(browser) {
    const css = `<style>#r{text-align:right}#g{height:60px;background:#8882}#two{display:inline-block}#mid{text-align:center}</style>`;
    const words = "先把三件事做完：新的首页、更快的搜索、手机上的付款；做完再看下一步，时间不够就先放下最后一件。";
    const W = world(), html = served(doc(`<div id="top">顶上</div><p id="l">左</p><p id="r">右边的字</p><p id="mid">中</p><p id="long">${words}</p><p><span id="two">两条评论</span></p><div id="g"></div><p id="deep"><b>深</b><i>一点</i><span>的字</span></p>`, css + "<style>body{padding-top:0!important}</style>"));
    for (const width of [980, 420, 320]) {
      const sh = await W.share(html);
      const a = await W.person(browser, { locale: "zh-CN", viewport: { width, height: 700 } });
      await a.go(sh.id);
      await a.join_("小王");
      for (const id of ["top", "l", "r", "mid", "long", "deep"]) {
        // a phone's panel leaves the page half the window: scroll to it
        await a.f.locator("#" + id).evaluate((e) => e.scrollIntoView({ block: "center", behavior: "instant" }));
        const l = await lines(a, "#" + id), q = l[Math.floor(l.length / 2)], at = { x: q.x + q.width / 2, y: q.y + q.height / 2 };
        await a.p.mouse.click(at.x, at.y);
        await a.spot.waitFor();
        await a.draft.waitFor();
        await readable(a, "#" + id, a.draft, at);
        await a.p.keyboard.press("Escape");
        await a.spot.waitFor({ state: "hidden" });
      }
      await a.f.locator("#g").evaluate((e) => e.scrollIntoView({ block: "center", behavior: "instant" }));
      const g = await middle(a.f.locator("#g"));
      await a.p.mouse.click(g.x, g.y);
      await a.draft.waitFor();
      const tip = await a.draft.boundingBox();
      assert.ok(Math.abs(tip.x + 4 - g.x) < 2 && Math.abs(tip.y + tip.height - 4 - g.y) < 2, `the tip isn't at the click: ${JSON.stringify({ tip, g })}`);
      await a.p.keyboard.press("Escape");
      // two on one word stand side by side
      await a.f.locator("#two").evaluate((e) => e.scrollIntoView({ block: "center", behavior: "instant" }));
      for (const [i, text] of ["一", "二"].entries()) {
        const [q] = await lines(a, "#two");
        await a.p.mouse.click(q.x + q.width / 2, q.y + q.height / 2);
        await a.draft.waitFor();
        await a.say(text);
        await a.draft.waitFor({ state: "hidden" });
        await a.pins.nth(i).waitFor();
      }
      const apart = (why) =>
        soon(a, async () => {
          const boxes = [await a.pins.nth(0).boundingBox(), await a.pins.nth(1).boundingBox()], on = JSON.stringify({ why, width, boxes });
          assert.equal(await a.pins.count(), 2, on);
          assert.ok(meet(...boxes) < 5, "two pins on one another: " + on);
          for (const l of await lines(a, "#two")) for (const x of boxes) assert.ok(meet(x, l) < 5, "a pin covers the words: " + on + JSON.stringify(l));
        });
      await apart("two on one word");
      // the page changes under them: they are put again
      await a.f.locator("#two").evaluate((e) => (e.textContent = "两条评论在这里"));
      await apart("the word grew");
      // read from its pin, a comment leaves the page's buttons as they are
      await a.p.locator(".cmt-close").click();
      await a.drawer.waitFor({ state: "hidden" });
      await a.pins.first().click();
      await a.drawer.waitFor();
      assert.equal(await a.picker.getAttribute("aria-pressed"), "false");
      assert.deepEqual(await wide(a.p, "header, .cmt-drawer, .cmt-drawer *"), []);
      assert.deepEqual(a.errors, []);
      await a.context.close();
    }
  },

  // a place picked while a comment is still being sent is the next one's
  async late(browser) {
    const W = world(), sh = await W.share(served(PLAN.zh));
    const a = await W.person(browser, { locale: "zh-CN" });
    await a.go(sh.id);
    await a.join_("小王");
    const cell = await middle(a.f.locator("#cell"));
    await a.p.mouse.click(cell.x, cell.y);
    await a.draft.waitFor();
    let answer;
    a.held = new Promise((r) => (answer = r));
    // others see it, this page too, before its own answer comes
    await a.say("第一条");
    const h1 = await middle(a.f.locator("h1").first()), was = await a.spot.textContent();
    await a.p.mouse.click(h1.x, h1.y);
    await a.p.waitForFunction((w) => document.querySelector(".cmt-spot").textContent !== w, was);
    const next = await a.spot.textContent();
    a.held = null;
    answer();
    await a.p.waitForFunction(() => !document.querySelector(".cmt-in").value);
    assert.equal(await a.spot.textContent(), next);
    await a.draft.waitFor();
    await a.say("第二条");
    await a.pins.nth(1).waitFor();
    assert.deepEqual(a.errors, []);
  },

  // an area dragged, a scrolled page, keys, a file beside the page, and a
  // page whose runtime is from before the pins
  async places(browser) {
    const W = world(), sh = await W.share(served(PLAN.en), {}, { "more.html": served(doc("<h1>More</h1>")) });
    const a = await W.person(browser, { locale: "en-US" });
    await a.go(sh.id);
    await a.join_("Ann");
    const t = await a.f.locator("#tb").boundingBox();
    await a.p.mouse.move(t.x + 6, t.y + 6);
    await a.p.mouse.down();
    await a.p.mouse.move(t.x + 60, t.y + 40, { steps: 4 });
    await a.p.locator(".dragbox").waitFor();
    await a.p.mouse.move(t.x + 160, t.y + 70, { steps: 4 });
    await a.p.mouse.up();
    await a.spot.waitFor();
    await a.p.locator(".dragbox").waitFor({ state: "hidden" });
    await a.say("this part");
    await a.pins.first().waitFor();
    const was = await a.pins.first().boundingBox();
    await a.f.locator("body").evaluate(() => scrollTo(0, 40));
    await a.p.waitForFunction((y) => Math.abs(document.querySelector(".pin").getBoundingClientRect().y - (y - 40)) < 3, was.y);
    await a.f.locator("body").evaluate(() => scrollTo(0, 800));
    await a.pins.first().waitFor({ state: "detached" }).catch(() => {});
    assert.equal(await a.pins.count(), 0, "a pin for what is out of sight");
    // chosen in the list, the page goes to it
    await a.items.first().locator(".fold").click();
    await a.pins.first().waitFor();
    // the box keeps a line break, and sends on the platform's own keys
    await a.box.click();
    await a.p.keyboard.type("two");
    await a.p.keyboard.press("Enter");
    await a.p.keyboard.type("lines");
    await a.p.keyboard.press((await a.p.evaluate(() => /Mac/.test(navigator.platform))) ? "Meta+Enter" : "Control+Enter");
    await a.items.nth(1).waitFor();
    assert.equal(await a.items.nth(1).locator(".cmt-first").textContent(), "two\nlines");
    // Escape in the page: the picked place, then the comments
    const h = await middle(a.f.locator("#t"));
    await a.p.mouse.click(h.x, h.y);
    await a.spot.waitFor();
    await a.f.locator("body").press("Escape");
    await a.spot.waitFor({ state: "hidden" });
    await a.f.locator("body").press("Escape");
    await a.drawer.waitFor({ state: "hidden" });
    // closed, the page is the reader's again
    const b = a.f.locator("#b");
    await b.click();
    assert.equal(await b.getAttribute("data-n"), "1");
    // a file of the share's: its comments are on the whole page
    await a.p.goto(`https://magpieusercontent.com/a/${sh.id}/more.html`);
    await a.btn.waitFor();
    if (!(await a.drawer.isVisible())) await a.btn.click();
    await a.box.waitFor();
    await a.f.locator("h1").click();
    await a.p.waitForTimeout(200);
    assert.equal(await a.spot.isVisible(), false);
    assert.equal(await a.pins.count(), 0);
    // a share made before the pins has a runtime that can't be asked
    const old = await W.share(PLAN.en);
    await a.p.goto(`https://magpieusercontent.com/a/${old.id}`);
    await a.btn.waitFor();
    await a.btn.click();
    await a.say("whole page");
    await a.f.locator("#b").click();
    assert.equal(await a.f.locator("#b").getAttribute("data-n"), "1");
    assert.deepEqual(a.errors, []);
  },
};

let fails = 0, runs = 0;
const only = process.env.ONLY;
for (const [ename, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  if (process.env.BROWSER && process.env.BROWSER !== ename) continue;
  const browser = await engine.launch();
  for (const [name, test] of Object.entries(TESTS)) {
    if (only && !only.split(",").includes(name)) continue;
    for (const lang of name === "comment" ? Object.keys(WORDS) : [""]) {
      runs++;
      const label = `${ename} ${name}${lang && " " + lang}`;
      try {
        await test(browser, ename, lang);
        console.log("ok   " + label);
      } catch (e) {
        fails++;
        console.log("FAIL " + label + "\n" + (e.stack || e));
        if (shots) for (const [i, p] of browser.contexts().flatMap((c) => c.pages()).entries()) await p.screenshot({ path: `${shots}/fail-${label.replaceAll(" ", "-")}-${i}.png` }).catch(() => {});
      }
      for (const c of browser.contexts()) await c.close();
    }
  }
  await browser.close();
}
console.log(`${runs - fails} of ${runs} passed`);
process.exit(fails ? 1 : 0);
