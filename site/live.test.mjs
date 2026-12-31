// node --test site/: live shared artifacts (live.js): visitors, sessions,
// the share's data and its rooms, on D1 and a Durable Object's SQLite
// stood in for by node:sqlite, and its sockets by objects that keep what
// they were sent.
import { test } from "node:test";
import assert from "node:assert/strict";
import { api as shareAPI, page, content } from "./shares.js";
import { api, ShareLive, mint, claimsOf, TOKEN_TTL, placeOf, MAIL_TTL, MAIL_TRIES } from "./live.js";
import { LEVEL } from "./livedb.js";
import { bucket } from "./r2stub.mjs";
import { d1 } from "./d1stub.mjs";
import { namespace, mailer } from "./livestub.mjs";

function setup() {
  const env = { SHARES_DB: d1(), SHARES: bucket(), LIVE: namespace(), LIVE_KEY: "test-live-key-0123456789", SHARE_ADMIN: "admin-secret-token", EMAIL: mailer() };
  const waits = [];
  const ctx = { waitUntil: (p) => waits.push(p) };
  return { env, ctx, settle: () => Promise.all(waits.splice(0)) };
}

const OWNER_ID = "u_0123456789abcdef01234567";
const CAPS = {
  db: { rules: [{ path: "votes", read: "view", write: "owner" }, { path: "votes/{self}", write: "interact" }] },
  room: { topics: { move: "interact" } },
  user: { scopes: ["profile"] },
};
const PAGE = "<!doctype html><title>Poll</title><p>vote";

function form(meta, data) {
  const f = new FormData();
  f.set("meta", JSON.stringify({ title: "Poll", description: "", files: ["index.html"], ...meta }));
  f.set("0", new Blob([PAGE]));
  if (data !== undefined) f.set("data", new Blob([JSON.stringify(data)]));
  return f;
}
function req(method, path, { body, token, json, ip = "198.51.100.7", host = "magpieusercontent.com", headers = {} } = {}) {
  const h = { "CF-Connecting-IP": ip, ...headers };
  if (token) h.Authorization = "Bearer " + token;
  if (json !== undefined) {
    h["Content-Type"] = "application/json";
    body = JSON.stringify(json);
  }
  return new Request(`https://${host}${path}`, { method, body, headers: h });
}
async function share(s, caps = CAPS, data = [{ path: "votes/" + OWNER_ID, data: { pick: "a" } }, { path: "config/c", data: { q: "Lunch?" } }]) {
  const r = await shareAPI(req("POST", "/api/shares", { body: form({ capabilities: caps, owner: OWNER_ID }, data) }), s.env, s.ctx);
  assert.equal(r.status, 201, await r.clone().text());
  return r.json();
}
const call = (s, path, opts) => api(req(opts?.method || "POST", path, opts), s.env, s.ctx);
async function visitor(s, name) {
  const r = await call(s, "/api/visitors", { json: { name } });
  assert.equal(r.status, 201, await r.clone().text());
  return r.json();
}
async function session(s, id, body = {}, token, host) {
  const r = await call(s, `/api/shares/${id}/session`, { json: body, token, host });
  assert.equal(r.status, 200, await r.clone().text());
  return r.json();
}
// comments turns a link's comments on or off, as its owner does
async function comments(s, sh, on) {
  const r = await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: sh.token, json: { comments: on } });
  assert.equal(r.status, 200, await r.clone().text());
  assert.equal((await r.json()).comments, on);
}
// say is a call the link's page makes: with its own token, not the frame's
// (which it falls back to, as a session with comments off has no other)
const say = (s, id, sess, c, opts) => call(s, `/api/shares/${id}/rt/comments`, { ...opts, json: { t: sess.commentToken || sess.token, ...c } });
const listed = async (s, id, sess) => (await (await say(s, id, sess, { op: "list" })).json()).threads;
const linkPage = async (s, id) => (await page(new Request(`https://magpieusercontent.com/a/${id}`), s.env)).text();
async function update(s, sh, meta) {
  const r = await shareAPI(req("PUT", `/api/shares/${sh.id}`, { body: form(meta), token: sh.token }), s.env, s.ctx);
  assert.equal(r.status, 200, await r.clone().text());
  await s.settle();
  return r.json();
}
const db = (s, id, t, c) => call(s, `/api/shares/${id}/rt/db`, { json: { t, ...c } });

test("live: a visitor signs in by name alone, and can rename", async () => {
  const s = setup();
  const v = await visitor(s, "  Ann‮  Lee\u0000 ");
  assert.equal(v.name, "Ann Lee");
  assert.match(v.id, /^[a-z2-7]{16}$/);
  assert.ok(v.key.length >= 40);
  // only the key's hash is kept
  assert.equal(JSON.stringify(s.env.SHARES_DB.raw.prepare("SELECT * FROM visitors").all()).includes(v.key), false);
  assert.equal((await call(s, "/api/visitors", { json: { name: " ​ " } })).status, 400);
  assert.equal((await call(s, "/api/visitors", { json: { name: "x".repeat(100) } })).status, 201);
  const me = await call(s, "/api/visitors/me", { method: "GET", token: v.key });
  assert.deepEqual(await me.json(), { id: v.id, name: "Ann Lee", guest: true });
  const ren = await call(s, "/api/visitors/me", { method: "PATCH", token: v.key, json: { name: "Ann" } });
  assert.deepEqual(await ren.json(), { id: v.id, name: "Ann", guest: true });
  assert.equal((await call(s, "/api/visitors/me", { method: "GET", token: "not-a-key" })).status, 401);
});

// email sign-in: ask for a code, and the code the mail carried
async function ask(s, email, opts = {}) {
  const r = await call(s, "/api/visitors/email", { json: { email, lang: opts.lang }, ip: opts.ip });
  if (opts.status) {
    assert.equal(r.status, opts.status, await r.clone().text());
    return null;
  }
  assert.equal(r.status, 200, await r.clone().text());
  const { challenge } = await r.json();
  const mail = s.env.EMAIL.sent.at(-1);
  return { challenge, code: mail.text.match(/\b([0-9]{6})\b/)[1], mail };
}
const verify = (s, body, opts = {}) => call(s, "/api/visitors/email/verify", { json: body, ip: opts.ip });
async function signIn(s, email, body = {}) {
  const c = await ask(s, email);
  const r = await verify(s, { challenge: c.challenge, code: c.code, ...body });
  assert.equal(r.status, 201, await r.clone().text());
  return r.json();
}
// everything the site's database holds, as text
const dump = (s) =>
  JSON.stringify(
    s.env.SHARES_DB.raw
      .prepare("SELECT name FROM sqlite_master WHERE type = 'table'")
      .all()
      .map(({ name }) => s.env.SHARES_DB.raw.prepare(`SELECT * FROM "${name}"`).all()),
  );

test("live: a visitor signs in by an emailed code, as one account on every device", async () => {
  const s = setup();
  const sh = await share(s);
  const c = await ask(s, "  Ann.Lee@Example.COM ", { lang: "ja-JP" });
  assert.equal(c.mail.to, "ann.lee@example.com");
  assert.deepEqual(c.mail.from, { email: "noreply@usemagpie.ai", name: "magpie" });
  assert.match(c.mail.subject, /サインインコード：[0-9]{6}$/);
  assert.match(c.mail.html, new RegExp(c.code));
  // neither the address nor the code is kept, only their hashes
  for (const x of ["example.com", "ann.lee", c.code, c.challenge]) assert.equal(dump(s).toLowerCase().includes(x), false, x);
  // a new account needs a name; the right code without one is kept
  const nameless = await verify(s, { challenge: c.challenge, code: c.code });
  assert.equal(nameless.status, 400);
  assert.match((await nameless.json()).error, /needs a name/);
  const r = await verify(s, { challenge: c.challenge, code: " " + c.code + " ", name: "Ann" });
  assert.equal(r.status, 201, await r.clone().text());
  const a = await r.json();
  assert.match(a.id, /^[a-z2-7]{16}$/);
  assert.equal(a.name, "Ann");
  assert.equal(a.guest, false);
  // good once
  assert.equal((await verify(s, { challenge: c.challenge, code: c.code, name: "Ann" })).status, 400);
  // the session: not a guest, and nothing of the address
  const vs = await session(s, sh.id, { visitor: a.key });
  assert.deepEqual(vs.viewer, { id: a.id, name: "Ann", level: "interact", guest: false, owner: false });
  assert.equal(vs.mail, true);
  assert.equal((await claimsOf(s.env, vs.token, sh.id)).g, false);
  assert.equal(JSON.stringify(vs).toLowerCase().includes("example"), false);
  const prof = await (await call(s, `/api/shares/${sh.id}/rt/profiles`, { json: { t: vs.token, ids: [a.id] } })).json();
  assert.deepEqual(prof.profiles[a.id], { id: a.id, name: "Ann", guest: false });
  // another device: the same account, by its own key; the name it typed
  // doesn't rename it
  const b = await signIn(s, "ann.lee@example.com", { name: "Someone" });
  assert.equal(b.id, a.id);
  assert.equal(b.name, "Ann");
  assert.notEqual(b.key, a.key);
  for (const k of [a.key, b.key]) assert.deepEqual(await (await call(s, "/api/visitors/me", { method: "GET", token: k })).json(), { id: a.id, name: "Ann", guest: false });
  // renamed on one device, named so on the other
  await call(s, "/api/visitors/me", { method: "PATCH", token: b.key, json: { name: "Ann L" } });
  assert.equal((await session(s, sh.id, { visitor: a.key })).viewer.name, "Ann L");
  // signing one device out ends its key, not the account
  assert.equal((await call(s, "/api/visitors/me", { method: "DELETE", token: b.key })).status, 204);
  assert.equal((await call(s, "/api/visitors/me", { method: "GET", token: b.key })).status, 401);
  assert.equal((await session(s, sh.id, { visitor: b.key })).viewer.level, "view");
  assert.equal((await session(s, sh.id, { visitor: a.key })).viewer.id, a.id);
  assert.equal((await signIn(s, "ann.lee@example.com")).id, a.id);
});

test("live: a code asked for an address doesn't tell whether the address has an account", async () => {
  const s = setup();
  await signIn(s, "kim@example.com", { name: "Kim" });
  // anyone can ask a code for an address; without the code, a try with
  // no name answers the same whether the address has an account or not
  const answer = async (email) => {
    const c = await ask(s, email);
    const wrong = c.code === "000000" ? "000001" : "000000";
    const out = [];
    for (const body of [{}, { code: wrong }, { code: "" }]) {
      const r = await verify(s, { challenge: c.challenge, code: wrong, ...body });
      out.push([r.status, (await r.json()).error]);
    }
    return out;
  };
  const known = await answer("kim@example.com");
  const unknown = await answer("lee@example.com");
  assert.deepEqual(unknown, known);
  for (const [status, error] of known) {
    assert.equal(status, 400);
    assert.doesNotMatch(error, /name/);
  }
});

test("live: a guest who signs in by email keeps their id, and the data they wrote", async () => {
  const s = setup();
  const sh = await share(s);
  const bo = await visitor(s, "Bo");
  const gs = await session(s, sh.id, { visitor: bo.key });
  assert.equal(gs.viewer.guest, true);
  assert.equal((await db(s, sh.id, gs.token, { op: "set", path: "votes/" + bo.id, data: { pick: "b" } })).status, 200);
  const got = await signIn(s, "bo@example.org", { visitor: bo.key, name: "ignored" });
  assert.equal(got.id, bo.id);
  assert.equal(got.name, "Bo");
  // the old key and the new are both Bo, signed in
  for (const k of [bo.key, got.key]) assert.deepEqual((await session(s, sh.id, { visitor: k })).viewer, { id: bo.id, name: "Bo", level: "interact", guest: false, owner: false });
  // what they wrote as a guest is theirs to change, on the new key
  const ns = await session(s, sh.id, { visitor: got.key });
  assert.deepEqual((await (await db(s, sh.id, ns.token, { op: "get", path: "votes/" + bo.id })).json()).doc.data, { pick: "b" });
  const w = await db(s, sh.id, ns.token, { op: "set", path: "votes/" + bo.id, data: { pick: "c" } });
  assert.equal(w.status, 200, await w.clone().text());
  // a guest signing in to an address with an account is that account;
  // the guest stays as they were
  const cy = await visitor(s, "Cy");
  assert.equal((await signIn(s, "bo@example.org", { visitor: cy.key })).id, bo.id);
  assert.deepEqual((await session(s, sh.id, { visitor: cy.key })).viewer, { id: cy.id, name: "Cy", level: "interact", guest: true, owner: false });
  // a signed-in account is never carried to another address
  const other = await signIn(s, "other@example.org", { visitor: got.key, name: "Ot" });
  assert.notEqual(other.id, bo.id);
  assert.equal(other.name, "Ot");
});

test("live: an emailed code takes five tries, ends in ten minutes, and is sent so often", async () => {
  const s = setup();
  // five tries, then the code is gone, the right one too
  const c = await ask(s, "dee@example.net");
  const wrong = c.code === "000000" ? "000001" : "000000";
  for (let i = 1; i <= MAIL_TRIES; i++) {
    const r = await verify(s, { challenge: c.challenge, code: wrong, name: "Dee" });
    assert.equal(r.status, 400);
    assert.match((await r.json()).error, i < MAIL_TRIES ? /isn't the code/ : /ended/);
  }
  assert.equal((await verify(s, { challenge: c.challenge, code: c.code, name: "Dee" })).status, 400);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM mailcodes").get().n, 0);
  // ten minutes
  const late = await ask(s, "dee@example.net");
  const at = (now) => api(req("POST", "/api/visitors/email/verify", { json: { challenge: late.challenge, code: late.code, name: "Dee" } }), s.env, s.ctx, now);
  assert.equal((await at(Date.now() + MAIL_TTL + 1000)).status, 400);
  assert.equal((await at(Date.now())).status, 201);
  // a new code ends the one before
  const first = await ask(s, "eve@example.net");
  const second = await ask(s, "eve@example.net");
  assert.equal((await verify(s, { challenge: first.challenge, code: first.code, name: "Eve" })).status, 400);
  assert.equal((await verify(s, { challenge: second.challenge, code: second.code, name: "Eve" })).status, 201);
  // not an address
  for (const bad of ["", "eve", "eve@", "@x.com", "a b@x.com", "eve@x", "x".repeat(250) + "@x.com", 42]) await ask(s, bad, { status: 400 });
  // so many codes an hour to one address, from any address
  for (let i = 0; i < 5; i++) await ask(s, "fay@example.net", { ip: "203.0.113." + i });
  await ask(s, "fay@example.net", { ip: "203.0.113.9", status: 429 });
  // and from one address, to any
  for (let i = 0; i < 20; i++) await ask(s, `g${i}@example.net`, { ip: "192.0.2.1" });
  await ask(s, "h@example.net", { ip: "192.0.2.1", status: 429 });
  // a mail that can't go keeps no code
  s.env.EMAIL.fail = Object.assign(new Error("not verified"), { code: "E_SENDER_NOT_VERIFIED" });
  const before = s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM mailcodes").get().n;
  await ask(s, "ivy@example.net", { ip: "198.51.100.99", status: 502 });
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM mailcodes").get().n, before);
});

test("live: without the mail binding, email sign-in is off and the page says so", async () => {
  const s = setup();
  delete s.env.EMAIL;
  const sh = await share(s);
  assert.equal((await session(s, sh.id)).mail, false);
  assert.equal((await call(s, "/api/visitors/email", { json: { email: "a@example.com" } })).status, 503);
});

test("live: a session names the viewer: nobody, a visitor, or the owner by a one-time code", async () => {
  const s = setup();
  const sh = await share(s);
  const anon = await session(s, sh.id);
  assert.deepEqual(anon.viewer, { id: "", name: "", level: "view", guest: false, owner: false });
  assert.deepEqual(anon.caps, CAPS);
  // the page asks the host it was opened on, all its CSP lets it: one open
  // since links were on usemagpie.ai is still on that
  assert.equal(anon.api, `https://magpieusercontent.com/api/shares/${sh.id}/rt`);
  assert.equal((await session(s, sh.id, {}, undefined, "usemagpie.ai")).api, `https://usemagpie.ai/api/shares/${sh.id}/rt`);
  const c = await claimsOf(s.env, anon.token, sh.id);
  assert.equal(c.l, LEVEL.view);
  // another share's, a changed one, and an old one are no session
  assert.equal(await claimsOf(s.env, anon.token, "aaaaaaaaaaaaaaaa"), null);
  // (the signature's first character: its last carries two bits of
  // padding, which a decoder drops, so changing it can leave the same
  // signature)
  assert.equal(await claimsOf(s.env, anon.token.replace(/\.(.)/, (m, x) => "." + (x === "A" ? "B" : "A")), sh.id), null);
  assert.equal(await claimsOf(s.env, anon.token, sh.id, Date.now() + TOKEN_TTL + 1), null);
  assert.equal(await claimsOf({ LIVE_KEY: "another-key-0123456789" }, anon.token, sh.id), null);

  const v = await visitor(s, "Bo");
  const vs = await session(s, sh.id, { visitor: v.key });
  assert.deepEqual(vs.viewer, { id: v.id, name: "Bo", level: "interact", guest: true, owner: false });

  // a code only the share's token gets, good once
  assert.equal((await call(s, `/api/shares/${sh.id}/owner`, { token: "wrong" })).status, 403);
  const got = await (await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token })).json();
  assert.equal(got.url, `https://magpieusercontent.com/a/${sh.id}#owner=${got.code}`);
  // one shared before links moved there is answered at the link its magpie
  // holds: those released before the move refuse an owner's link at any other
  s.env.SHARES_DB.raw.prepare("UPDATE shares SET pages = NULL WHERE id = ?").run(sh.id);
  const was = await (await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token, host: "usemagpie.ai" })).json();
  assert.equal(was.url, `https://usemagpie.ai/a/${sh.id}#owner=${was.code}`);
  const os = await session(s, sh.id, { code: got.code });
  assert.deepEqual(os.viewer, { id: OWNER_ID, name: "", level: "owner", guest: false, owner: true });
  assert.ok(os.ownerKey);
  assert.equal((await session(s, sh.id, { code: got.code })).viewer.level, "view");
  // the key it traded for keeps them the owner; signed in, by their name
  const again = await session(s, sh.id, { owner: os.ownerKey, visitor: v.key });
  assert.deepEqual(again.viewer, { id: OWNER_ID, name: "Bo", level: "owner", guest: false, owner: true });
  assert.equal(again.ownerKey, undefined);
  // not another share's owner
  const other = await share(s);
  assert.equal((await session(s, other.id, { owner: os.ownerKey })).viewer.level, "view");
  // an expired code is no code
  const late = await (await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token })).json();
  s.env.SHARES_DB.raw.prepare("UPDATE codes SET exp = 1").run();
  assert.equal((await session(s, sh.id, { code: late.code })).viewer.level, "view");
});

test("live: the page's data is seeded, read by its rules, and written by who may", async () => {
  const s = setup();
  const sh = await share(s);
  const anon = await session(s, sh.id);
  const v = await visitor(s, "Bo");
  const vs = await session(s, sh.id, { visitor: v.key });

  let r = await db(s, sh.id, anon.token, { op: "get", path: "config/c" });
  assert.equal(r.status, 200);
  assert.equal(r.headers.get("Access-Control-Allow-Origin"), "*");
  assert.deepEqual((await r.json()).doc.data, { q: "Lunch?" });
  // nobody signed in writes nothing; a visitor writes their own vote only
  r = await db(s, sh.id, anon.token, { op: "set", path: "votes/x", data: { pick: "b" } });
  assert.equal(r.status, 400);
  // refused as the store on the computer refuses it
  assert.equal((await r.json()).error.code, "invalid_argument");
  r = await db(s, sh.id, vs.token, { op: "set", path: "votes/" + v.id, data: { pick: "b" } });
  assert.equal(r.status, 200, await r.clone().text());
  r = await db(s, sh.id, vs.token, { op: "set", path: "votes/" + OWNER_ID, data: { pick: "z" } });
  assert.equal((await r.json()).error.code, "invalid_argument");
  r = await db(s, sh.id, anon.token, { op: "query", collection: "votes" });
  assert.deepEqual((await r.json()).docs.map((d) => d.data.pick).sort(), ["a", "b"]);

  // no token, a bad one, or another share's is refused
  assert.equal((await db(s, sh.id, undefined, { op: "get", path: "config/c" })).status, 401);
  assert.equal((await db(s, sh.id, "x.y", { op: "get", path: "config/c" })).status, 401);
  const other = await share(s);
  assert.equal((await db(s, other.id, vs.token, { op: "get", path: "config/c" })).status, 401);
  // the share's token is the agent, as the owner
  r = await call(s, `/api/shares/${sh.id}/rt/db`, { token: sh.token, json: { op: "set", path: "votes/" + OWNER_ID, data: { pick: "c" } } });
  assert.equal(r.status, 200, await r.clone().text());

  // magpie takes it back with the token
  assert.equal((await call(s, `/api/shares/${sh.id}/data`, { method: "GET" })).status, 403);
  const all = await (await call(s, `/api/shares/${sh.id}/data`, { method: "GET", token: sh.token })).json();
  assert.equal(all.held, true);
  assert.deepEqual(all.docs.map((d) => [d.path, d.data]).sort(), [["config/c", { q: "Lunch?" }], ["votes/" + OWNER_ID, { pick: "c" }], ["votes/" + v.id, { pick: "b" }]].sort());
  for (const d of all.docs) assert.ok(d.version >= 1 && Date.parse(d.updated) > 0);
});

test("live: data that isn't taken refuses the share whole", async () => {
  const s = setup();
  const r = await shareAPI(req("POST", "/api/shares", { body: form({ capabilities: CAPS }, [{ path: "votes", data: {} }]) }), s.env, s.ctx);
  assert.equal(r.status, 400);
  assert.match((await r.json()).error, /data wasn't taken/);
  await s.settle();
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT count(*) n FROM shares").get().n, 0);
  assert.equal(s.env.SHARES.objs.size, 0);
  for (const bad of ["{", "{}"]) {
    const f = form({ capabilities: CAPS });
    f.set("data", new Blob([bad]));
    assert.equal((await shareAPI(req("POST", "/api/shares", { body: f }), s.env, s.ctx)).status, 400);
  }
  const f = form({ capabilities: CAPS, owner: "someone" });
  assert.equal((await shareAPI(req("POST", "/api/shares", { body: f }), s.env, s.ctx)).status, 400);
});

// open is a page's socket on the share's object, as live.js's rt/live
// hands it the viewer
async function open(s, id, sess, token = sess.commentToken || sess.token) {
  const c = await claimsOf(s.env, token, id);
  s.env.LIVE.get(id);
  const obj = s.env.LIVE.objs.get(id);
  const ws = obj.accept({ id: c.v, name: c.n, level: c.l, guest: !!c.g, exp: c.e, comments: c.c === 1 });
  const say = (m) => obj.webSocketMessage(ws.peer, JSON.stringify(m));
  const hi = ws.got.shift();
  assert.equal(hi.t, "hi");
  return { ws, say, sid: hi.sid, obj, take: () => ws.got.splice(0) };
}

test("live: the room: who may join, emit and set presence, and who hears it", async () => {
  const s = setup();
  const sh = await share(s);
  const a = await visitor(s, "Ann"), b = await visitor(s, "Bo");
  const A = await open(s, sh.id, await session(s, sh.id, { visitor: a.key }));
  const B = await open(s, sh.id, await session(s, sh.id, { visitor: b.key }));
  const N = await open(s, sh.id, await session(s, sh.id));

  await N.say({ t: "join", room: "", ref: 1 });
  assert.deepEqual(N.take(), [{ t: "error", ref: 1, code: "not_granted", message: "sign in to be in the room" }]);
  await A.say({ t: "join", room: "", ref: 1 });
  let [j] = A.take();
  assert.equal(j.t, "joined");
  assert.deepEqual(j.peers.map((p) => [p.peer, p.isMe, p.sameTab, p.guest, p.by]), [[A.sid, true, true, true, a.id]]);
  await B.say({ t: "join", room: "", ref: 2 });
  assert.equal(B.take()[0].peers.length, 2);
  assert.deepEqual(A.take().map((m) => [m.t, m.peer.peer, m.peer.isMe]), [["peer", B.sid, false]]);

  // a topic opened to interact; any other is the owner's
  await B.say({ t: "emit", room: "", topic: "move", data: { x: 1 } });
  assert.deepEqual(A.take(), [{ t: "msg", room: "", topic: "move", data: { x: 1 }, from: { peer: B.sid, by: b.id, isMe: false, sameTab: false, kind: "viewer", guest: true } }]);
  assert.equal(B.take()[0].from.sameTab, true);
  await B.say({ t: "emit", room: "", topic: "slide", data: 2, ref: 3 });
  assert.equal(B.take()[0].code, "not_permitted");
  assert.deepEqual(A.take(), []);
  assert.equal(N.take().length, 0);

  // presence merges, null drops a key, and is bounded
  await A.say({ t: "presence", room: "", patch: { cursor: [1, 2], color: "red" } });
  await A.say({ t: "presence", room: "", patch: { color: null } });
  const ps = B.take();
  assert.deepEqual(ps.at(-1).peer.presence, { cursor: [1, 2] });
  await A.say({ t: "presence", room: "", patch: { big: "x".repeat(5000) }, ref: 4 });
  assert.equal(A.take()[0].code, "invalid_argument");
  await A.say({ t: "presence", room: "", patch: JSON.parse('{"__proto__": 1}'), ref: 5 });
  assert.equal(A.take()[0].code, "invalid_argument");

  // a named room is heard only by who joined it
  await A.say({ t: "join", room: "game-1" });
  A.take();
  await A.say({ t: "emit", room: "game-1", topic: "move", data: 1 });
  assert.deepEqual(B.take(), []);
  // leaving, or the socket going, tells the rest
  await B.say({ t: "leave", room: "" });
  assert.deepEqual(A.take().map((m) => [m.t, m.peer]), [
    ["msg", undefined],
    ["gone", B.sid],
  ]);
  await A.obj.webSocketClose(A.ws.peer);
  A.ws.peer.closed = { code: 1000 };
  await B.say({ t: "join", room: "game-1" });
  assert.deepEqual(B.take()[0].peers.map((p) => p.peer), [B.sid]);
});

test("live: the bar's room is anyone signed in, by name, and carries nothing", async () => {
  const s = setup();
  // a page with db alone: no room of its own, the bar's still
  const sh = await share(s, { db: {} }, []);
  const v = await visitor(s, "Ann");
  const o = await (await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token })).json();
  const A = await open(s, sh.id, await session(s, sh.id, { visitor: v.key }));
  const O = await open(s, sh.id, await session(s, sh.id, { code: o.code }));
  const N = await open(s, sh.id, await session(s, sh.id));
  await A.say({ t: "join", room: "~" });
  await O.say({ t: "join", room: "~" });
  assert.deepEqual(O.take()[0].peers.map((p) => p.presence), [{ name: "Ann", owner: false }, { name: "", owner: true }]);
  assert.deepEqual(A.take().filter((m) => m.t === "peer").map((m) => m.peer.presence), [{ name: "", owner: true }]);
  await N.say({ t: "join", room: "~", ref: 1 });
  assert.equal(N.take()[0].code, "not_granted");
  for (const t of ["emit", "presence"]) {
    await A.say({ t, room: "~", topic: "x", data: 1, patch: { name: "Owner", owner: true }, ref: 2 });
    assert.equal(A.take()[0].code, "not_permitted");
  }
  assert.deepEqual(O.take(), []);
  // the page's own room still needs the room capability
  await A.say({ t: "join", room: "", ref: 3 });
  assert.equal(A.take()[0].code, "not_granted");
});

test("live: the bar's room isn't among the rooms a page may be in", async () => {
  const s = setup();
  const sh = await share(s);
  const v = await visitor(s, "Ann");
  const A = await open(s, sh.id, await session(s, sh.id, { visitor: v.key }));
  await A.say({ t: "join", room: "~" });
  await A.say({ t: "join", room: "" });
  for (let i = 0; i < 16; i++) await A.say({ t: "join", room: "r" + i });
  assert.ok(A.take().every((m) => m.t === "joined"));
  await A.say({ t: "join", room: "r16", ref: 1 });
  assert.equal(A.take()[0].code, "limit_reached");
});

// A share kept with rules this site can't read (from a magpie whose rules
// are newer than it) held something back, so its data is the owner's alone:
// not everyone's, as with no rules at all.
test("live: rules that can't be read close the page's data", async () => {
  const s = setup();
  const sh = await share(s);
  const v = await visitor(s, "Ann");
  const unread = { db: { rules: [{ path: "votes", read: "team", write: "owner" }] } };
  s.env.SHARES_DB.raw.prepare("UPDATE shares SET caps = ? WHERE id = ?").run(JSON.stringify(unread), sh.id);
  const vs = await session(s, sh.id, { visitor: v.key });
  const reads = async (o) => (await db(s, sh.id, vs.token, o)).json();
  assert.equal((await reads({ op: "get", path: "config/c" })).doc ?? null, null, "a visitor read a document");
  assert.deepEqual((await reads({ op: "query", collection: "votes" })).docs ?? [], [], "a visitor listed documents");
  const w = await db(s, sh.id, vs.token, { op: "set", path: "votes/" + v.id, data: { pick: "b" } });
  assert.equal(w.status, 400, "a visitor wrote");
  const A = await open(s, sh.id, vs);
  // the share's token still reaches all of it
  const r = await call(s, `/api/shares/${sh.id}/rt/db`, { token: sh.token, json: { op: "set", path: "votes/x", data: { pick: "c" } } });
  assert.equal(r.status, 200, await r.clone().text());
  assert.deepEqual(A.take(), [], "a visitor's page was told of a write");
});

test("live: a page whose rules this site can't read isn't taken", async () => {
  const s = setup();
  const sh = await share(s);
  for (const [db, why] of [
    [{ rules: [{ path: "votes", read: "team" }] }, /capability db: rule 0: "team" isn't a level/],
    [{ rules: [{ path: "votes" }, { path: "/votes/" }] }, /capability db: rule 1/],
    [{ rules: "votes" }, /capability db: /],
  ]) {
    for (const [method, path, token] of [["POST", "/api/shares"], ["PUT", `/api/shares/${sh.id}`, sh.token]]) {
      const r = await shareAPI(req(method, path, { token, body: form({ capabilities: { db }, owner: OWNER_ID }) }), s.env, s.ctx);
      assert.equal(r.status, 400, `${method} ${JSON.stringify(db)}`);
      assert.match(JSON.stringify(await r.json()).replaceAll('\\"', '"'), why);
    }
  }
  // no rules, as magpie sends them
  for (const db of [{}, { rules: [] }]) await share(s, { db }, []);
});

test("live: a write tells each open page the documents it can read", async () => {
  const s = setup();
  const caps = { db: { rules: [{ path: "votes", read: "view", write: "owner" }, { path: "votes/{self}", write: "interact" }] } };
  const sh = await share(s, caps, []);
  const a = await visitor(s, "Ann"), b = await visitor(s, "Bo");
  const as = await session(s, sh.id, { visitor: a.key }), bs = await session(s, sh.id, { visitor: b.key });
  const A = await open(s, sh.id, as), B = await open(s, sh.id, bs), N = await open(s, sh.id, await session(s, sh.id));
  assert.equal((await db(s, sh.id, as.token, { op: "set", path: "votes/" + a.id, data: { pick: 1 } })).status, 200);
  assert.equal((await db(s, sh.id, as.token, { op: "set", path: `data/users/${a.id}/draft`, data: { t: "x" } })).status, 200);
  assert.deepEqual(A.take(), [{ t: "changed", paths: ["votes/" + a.id] }, { t: "changed", paths: [`data/users/${a.id}/draft`] }]);
  assert.deepEqual(B.take(), [{ t: "changed", paths: ["votes/" + a.id] }]);
  assert.deepEqual(N.take(), [{ t: "changed", paths: ["votes/" + a.id] }]);
});

test("live: a new version reloads every page, and a page taken down ends its data", async () => {
  const s = setup();
  const sh = await share(s);
  const v = await visitor(s, "Ann");
  const vs = await session(s, sh.id, { visitor: v.key });
  assert.equal((await db(s, sh.id, vs.token, { op: "set", path: "votes/" + v.id, data: { pick: "b" } })).status, 200);
  const A = await open(s, sh.id, vs);

  // the viewers' data is kept: a version's own isn't seeded over it
  const put = await shareAPI(req("PUT", `/api/shares/${sh.id}`, { token: sh.token, body: form({ capabilities: CAPS }, [{ path: "config/c", data: { q: "Dinner?" } }]) }), s.env, s.ctx);
  assert.equal(put.status, 200, await put.clone().text());
  await s.settle();
  assert.deepEqual(A.ws.got, [{ t: "version", n: 2 }]);
  assert.equal(A.ws.closed.code, 4000);
  let r = await db(s, sh.id, vs.token, { op: "get", path: "config/c" });
  assert.deepEqual((await r.json()).doc.data, { q: "Lunch?" });
  r = await db(s, sh.id, vs.token, { op: "get", path: "votes/" + v.id });
  assert.deepEqual((await r.json()).doc.data, { pick: "b" });
  // the capabilities follow the version: room no more
  const B = await open(s, sh.id, vs);
  const put2 = await shareAPI(req("PUT", `/api/shares/${sh.id}`, { token: sh.token, body: form({ capabilities: { db: {} } }) }), s.env, s.ctx);
  assert.equal(put2.status, 200);
  await s.settle();
  assert.equal(B.ws.closed.code, 4000);
  const C = await open(s, sh.id, await session(s, sh.id, { visitor: v.key }));
  await C.say({ t: "join", room: "", ref: 1 });
  assert.equal(C.take()[0].code, "not_granted");

  const code = await (await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token })).json();
  await session(s, sh.id, { code: code.code });
  await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token });
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT count(*) n FROM owners WHERE share = ?").get(sh.id).n, 1);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT count(*) n FROM codes WHERE share = ?").get(sh.id).n, 1);
  const del = await shareAPI(req("DELETE", `/api/shares/${sh.id}`, { token: sh.token }), s.env, s.ctx);
  assert.equal(del.status, 200);
  await s.settle();
  assert.deepEqual(C.ws.got.at(-1), { t: "error", code: "revoked", message: "the page isn't shared any more" });
  assert.equal(C.ws.closed.code, 4001);
  assert.equal(s.env.LIVE.objs.get(sh.id).ctx.storage.db.prepare("SELECT count(*) n FROM sqlite_master WHERE type = 'table'").get().n, 0);
  // a socket's close comes after its tables went
  await C.obj.webSocketClose(C.ws.peer);
  // the owners' keys and codes went with it
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT count(*) n FROM owners WHERE share = ?").get(sh.id).n, 0);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT count(*) n FROM codes WHERE share = ?").get(sh.id).n, 0);
  r = await db(s, sh.id, vs.token, { op: "get", path: "config/c" });
  assert.equal(r.status, 404);
  assert.equal((await r.json()).error.code, "revoked");
});

// The page's data comes with the first version that declares db, even
// when the share was live before (a room alone), and stays the share's
// through a version that drops db, so magpie takes back what it holds
test("live: the data is seeded once, by the first version with db", async () => {
  const s = setup();
  const put = async (sh, caps, data) => {
    const r = await shareAPI(req("PUT", `/api/shares/${sh.id}`, { token: sh.token, body: form({ capabilities: caps }, data) }), s.env, s.ctx);
    assert.equal(r.status, 200, await r.clone().text());
    await s.settle();
  };
  const dump = async (sh) => (await call(s, `/api/shares/${sh.id}/data`, { method: "GET", token: sh.token })).json();
  const sh = await share(s, { room: {} }, undefined);
  assert.deepEqual(await dump(sh), { held: false, docs: [] });
  await put(sh, CAPS, [{ path: "config/c", data: { q: "Lunch?" } }]);
  let d = await dump(sh);
  assert.equal(d.held, true);
  assert.deepEqual(d.docs.map((x) => [x.path, x.data]), [["config/c", { q: "Lunch?" }]]);
  await put(sh, { room: {} });
  await put(sh, CAPS, [{ path: "config/c", data: { q: "Dinner?" } }]);
  d = await dump(sh);
  assert.deepEqual(d.docs.map((x) => [x.path, x.data]), [["config/c", { q: "Lunch?" }]]);
});

// A share that was never live has no object: a new version tells none
test("live: a static share's update makes no object", async () => {
  const s = setup();
  const sh = await share(s, {}, undefined);
  const r = await shareAPI(req("PUT", `/api/shares/${sh.id}`, { token: sh.token, body: form({ capabilities: {} }) }), s.env, s.ctx);
  assert.equal(r.status, 200);
  await s.settle();
  assert.equal(s.env.LIVE.objs.has(sh.id), false);
});

test("live: a page shared without data or a room has nothing here", async () => {
  const s = setup();
  const sh = await share(s, {}, undefined);
  const anon = await session(s, sh.id);
  assert.deepEqual(anon.caps, {});
  assert.equal((await db(s, sh.id, anon.token, { op: "get", path: "a/b" })).status, 403);
  const html = await (await page(req("GET", `/a/${sh.id}`), s.env)).text();
  assert.doesNotMatch(html, /<script/);
  // a socket is a WebSocket; one of nobody's, on such a page, is refused
  assert.equal((await call(s, `/api/shares/${sh.id}/rt/live?t=${anon.token}`, { method: "GET" })).status, 426);
  const ws = await call(s, `/api/shares/${sh.id}/rt/live?t=${anon.token}`, { method: "GET", headers: { Upgrade: "websocket" } });
  assert.equal(ws.status, 403);
  assert.equal(s.env.LIVE.objs.size, 0);
});

test("live: the link's page runs only its own script, and talks only to the site", async () => {
  const s = setup();
  const sh = await share(s);
  const res = await page(req("GET", `/a/${sh.id}`), s.env);
  const html = await res.text();
  const csp = res.headers.get("Content-Security-Policy");
  const nonce = csp.match(/script-src 'nonce-([^']+)'/)[1];
  const scripts = [...html.matchAll(/<script([^>]*)>([\s\S]*?)<\/script>/g)];
  assert.equal(scripts.length, 1);
  assert.equal(scripts[0][1], ` nonce="${nonce}"`);
  assert.match(csp, /connect-src 'self' wss:\/\/magpieusercontent\.com;/);
  assert.match(csp, /default-src 'none'/);
  // it parses, and names this share
  new Function(scripts[0][2]);
  assert.match(scripts[0][2], new RegExp(`\\)\\(\\{"id":"${sh.id}","key":"[A-Za-z0-9_-]{40,}","main":true\\}\\)$`));
  // a new nonce each time
  const again = (await page(req("GET", `/a/${sh.id}`), s.env)).headers.get("Content-Security-Policy");
  assert.notEqual(again, csp);
});

test("live: an expired socket is closed for a new session", async () => {
  const s = setup();
  const sh = await share(s);
  const v = await visitor(s, "Ann");
  const t = await mint(s.env, { s: sh.id, v: v.id, n: "Ann", l: LEVEL.interact, g: true, e: Date.now() + 1 });
  s.env.LIVE.get(sh.id);
  const obj = s.env.LIVE.objs.get(sh.id);
  const ws = obj.accept({ id: v.id, name: "Ann", level: LEVEL.interact, guest: true, exp: Date.now() - 1 });
  await obj.webSocketMessage(ws.peer, JSON.stringify({ t: "join", room: "" }));
  assert.equal(ws.closed.code, 4002);
  assert.equal(await claimsOf(s.env, t, sh.id, Date.now() + 5), null);
});

test("live: a name in any script reaches the share's object", async () => {
  const s = setup();
  const sh = await share(s);
  const v = await visitor(s, "李雷 Émile");
  const vs = await session(s, sh.id, { visitor: v.key });
  const r = await db(s, sh.id, vs.token, { op: "set", path: "votes/" + v.id, data: { pick: "b" } });
  assert.equal(r.status, 200, await r.clone().text());
});

test("live: one place's sockets are bounded, a viewer with no name too, and a quiet socket's session ends", async () => {
  const s = setup();
  const sh = await share(s);
  s.env.LIVE.get(sh.id);
  const obj = s.env.LIVE.objs.get(sh.id);
  const now = Date.now();
  const anon = (at, exp = now + 6e4) => ({ id: "", name: "", level: LEVEL.view, guest: false, exp, at });
  // the socket is taken before the 101 is made, which node's Response refuses
  const tryOpen = (v) => {
    try {
      return obj.open(v).status;
    } catch {
      return 101;
    }
  };
  for (let i = 0; i < 50; i++) obj.accept(anon("p1"));
  const r = obj.open(anon("p1"));
  assert.equal(r.status, 429, "a 51st socket from one place, no name to count by");
  assert.equal((await r.json()).error.code, "limit_reached");
  assert.equal(tryOpen(anon("p2")), 101, "another place still gets in");
  assert.equal(obj.ctx.getWebSockets("at:p2").length, 1);
  // sessions that ended while their sockets stayed quiet are closed on the next open
  const old = [];
  for (let i = 0; i < 50; i++) old.push(obj.accept(anon("p3", now - 1)));
  assert.equal(tryOpen(anon("p3")), 101);
  assert.ok(old.every((ws) => ws.closed?.code === 4002), "every expired socket closed");
  assert.equal(obj.ctx.getWebSockets("at:p3").length, 1);
  // the place: an address, an IPv6 one by its /64, in any spelling
  const at = (ip) => placeOf(req("GET", "/", { ip }));
  assert.equal(await at("2001:db8:1:2::1"), await at("2001:0db8:0001:0002:ffff:0:0:2"));
  assert.notEqual(await at("2001:db8:1:2::1"), await at("2001:db8:1:3::1"));
  assert.notEqual(await at("198.51.100.7"), await at("198.51.100.8"));
  assert.equal(await at(""), "");
  // the route counts by it
  const v = await session(s, sh.id);
  const r2 = await call(s, `/api/shares/${sh.id}/rt/live?t=${encodeURIComponent(v.token)}`, { method: "GET", ip: "203.0.113.9", headers: { Upgrade: "websocket" } }).catch(() => null);
  assert.ok(obj.ctx.getWebSockets("at:" + (await at("203.0.113.9"))).length === 1, "the socket the route took is counted by its address");
  void r2;
});

test("live: a page asking only who is viewing is live", async () => {
  const s = setup();
  const sh = await share(s, { user: {} }, undefined);
  const html = await (await page(req("GET", `/a/${sh.id}`), s.env)).text();
  assert.match(html, /<script nonce=/);
  assert.match(html, /#magpie-share=/);
});

test("live: one viewer's sockets, and a page's joins, are bounded", async () => {
  const s = setup();
  const sh = await share(s);
  const v = await visitor(s, "Ann");
  s.env.LIVE.get(sh.id);
  const obj = s.env.LIVE.objs.get(sh.id);
  const who = { id: v.id, name: "Ann", level: LEVEL.interact, guest: true, exp: Date.now() + 6e4 };
  for (let i = 0; i < 20; i++) obj.accept(who);
  const r = obj.open(who);
  assert.equal(r.status, 429);
  assert.equal((await r.json()).error.code, "limit_reached");
  // joins spend the page's rate like emits. The rate refills with time
  // (40 a second), so the clock is held: 81 messages taking over 25ms
  // on a busy machine would earn the last one a token back
  const A = await open(s, sh.id, await session(s, sh.id, { visitor: (await visitor(s, "Bo")).key }));
  const now = Date.now, t = now();
  Date.now = () => t;
  try {
    for (let i = 0; i < 80; i++) await A.say({ t: i % 2 ? "leave" : "join", room: "r" });
    A.take();
    await A.say({ t: "join", room: "r", ref: 9 });
  } finally {
    Date.now = now;
  }
  assert.equal(A.take()[0].code, "rate_limited");
});

test("live: sign-ins and shares are counted apart", async () => {
  const s = setup();
  for (let i = 0; i < 30; i++) await visitor(s, "V" + i);
  await share(s);
});

test("live: shared server sync persists ops idempotently, splices text, stores files, and broadcasts seq", async () => {
  const s = setup();
  const sh = await share(s, { server: { scope: "artifact" }, user: {} }, undefined);
  const v = await visitor(s, "Alice");
  const sess = await session(s, sh.id, { visitor: v.key });
  const anonSess = await session(s, sh.id);

  // Live link page enables the session shell for server-only shares
  const html = await (await page(req("GET", `/a/${sh.id}`), s.env)).text();
  assert.match(html, /#magpie-share=/);

  // Anonymous viewer cannot mutate server state
  const deny = await call(s, `/api/shares/${sh.id}/rt/server`, { json: { t: anonSess.token, op: "sync", ops: [{ id: "op1", kind: "set", key: "k", value: 1 }] } });
  assert.equal(deny.status, 403);

  // Connect WebSocket listener to observe {t: "server", seq} broadcast
  const A = await open(s, sh.id, sess);
  A.take();

  // Sync ops twice with same op IDs -> strictly idempotent
  const ops = [
    { id: "op_set_1", kind: "set", key: "count", value: 42 },
    { id: "op_txt_1", kind: "text", key: "doc", textOp: { set: "Hello World" } },
    { id: "op_txt_2", kind: "text", key: "doc", textOp: { index: 5, delete: 6, insert: " Magpie" } },
  ];
  const r1 = await call(s, `/api/shares/${sh.id}/rt/server`, { json: { t: sess.token, op: "sync", sinceSeq: 0, ops } });
  assert.equal(r1.status, 200);
  const j1 = await r1.json();
  assert.equal(j1.seq, 3);
  assert.equal(j1.state.count, 42);
  assert.equal(j1.computed.opCount, 3);
  assert.equal(j1.texts.doc, "Hello Magpie");
  assert.equal(j1.journal.length, 3);
  assert.ok(A.take().some((m) => m.t === "server" && m.seq === 3), "broadcasts server seq over WebSocket");

  // Re-sending the same op IDs does not increment seq or duplicate journal rows
  const r2 = await call(s, `/api/shares/${sh.id}/rt/server`, { json: { t: sess.token, op: "sync", sinceSeq: 0, ops } });
  const j2 = await r2.json();
  assert.equal(j2.seq, 3);
  assert.equal(j2.journal.length, 3);

  // Scoped files put / get / delete
  const fp = await call(s, `/api/shares/${sh.id}/rt/server`, { json: { t: sess.token, op: "file_put", name: "notes.txt", text: "draft 1", contentType: "text/plain" } });
  assert.equal(fp.status, 200);
  assert.equal((await fp.json()).file.name, "notes.txt");
  const fg = await call(s, `/api/shares/${sh.id}/rt/server`, { json: { t: sess.token, op: "get", sinceSeq: 3 } });
  assert.equal((await fg.json()).files["notes.txt"].text, "draft 1");
  const fd = await call(s, `/api/shares/${sh.id}/rt/server`, { json: { t: sess.token, op: "file_delete", name: "notes.txt" } });
  assert.equal((await fd.json()).deleted, true);
});

test("live: shared endpoints match OpenAPI paths, run store CRUD, strip Set-Cookie, and block undeclared routes", async () => {
  const s = setup();
  const epCaps = {
    endpoints: {
      openapi: "3.1.0",
      paths: {
        "/ping": { get: { "x-response": { status: 200, headers: { "X-Custom": "ok", "Set-Cookie": "evil=1" }, body: { pong: true } } } },
        "/items": { get: {}, post: {} },
        "/items/{id}": { get: {}, patch: {}, delete: {} },
      },
    },
    user: {},
  };
  const sh = await share(s, epCaps, undefined);
  const v = await visitor(s, "Bob");
  const sess = await session(s, sh.id, { visitor: v.key });
  const anonSess = await session(s, sh.id);

  // Declarative GET works even for anonymous viewer, and Set-Cookie is stripped
  const ping = await call(s, `/api/shares/${sh.id}/rt/endpoints`, { json: { t: anonSess.token, method: "GET", path: "/ping" } });
  assert.equal(ping.status, 200);
  const pj = await ping.json();
  assert.equal(pj.status, 200);
  assert.equal(pj.body.pong, true);
  assert.equal(pj.headers["x-custom"], "ok");
  assert.equal(pj.headers["set-cookie"], undefined);

  // Undeclared route is refused
  const bad = await call(s, `/api/shares/${sh.id}/rt/endpoints`, { json: { t: sess.token, method: "GET", path: "/secret" } });
  assert.equal(bad.status, 404);

  // Anonymous viewer cannot POST
  const anonPost = await call(s, `/api/shares/${sh.id}/rt/endpoints`, { json: { t: anonSess.token, method: "POST", path: "/items", body: { name: "Milk" } } });
  assert.equal(anonPost.status, 403);

  // Signed-in visitor creates, reads, patches, lists, and deletes item via OpenAPI CRUD
  const created = await (await call(s, `/api/shares/${sh.id}/rt/endpoints`, { json: { t: sess.token, method: "POST", path: "/items", body: { name: "Milk", qty: 1 } } })).json();
  assert.equal(created.status, 201);
  assert.equal(created.body.name, "Milk");
  const itemId = created.body.id;

  const got = await (await call(s, `/api/shares/${sh.id}/rt/endpoints`, { json: { t: anonSess.token, method: "GET", path: `/items/${itemId}` } })).json();
  assert.equal(got.status, 200);
  assert.equal(got.body.name, "Milk");

  const patched = await (await call(s, `/api/shares/${sh.id}/rt/endpoints`, { json: { t: sess.token, method: "PATCH", path: `/items/${itemId}`, body: { qty: 3 } } })).json();
  assert.equal(patched.status, 200);
  assert.equal(patched.body.qty, 3);

  const listed = await (await call(s, `/api/shares/${sh.id}/rt/endpoints`, { json: { t: anonSess.token, method: "GET", path: "/items" } })).json();
  assert.equal(listed.status, 200);
  assert.equal(listed.body.items.length, 1);
  assert.equal(listed.body.items[0].qty, 3);

  const del = await (await call(s, `/api/shares/${sh.id}/rt/endpoints`, { json: { t: sess.token, method: "DELETE", path: `/items/${itemId}` } })).json();
  assert.equal(del.status, 200);
  assert.equal(del.body.deleted, true);
});

test("live: fine-grained ACL, invite-only gate, access requests, and one-time invite links", async () => {
  const s = setup();
  const sh = await share(s);
  const alice = await visitor(s, "Alice");
  const bob = await visitor(s, "Bob");

  // Switch share to invite-only with defaultRole "comment"
  const patch = await call(s, `/api/shares/${sh.id}/access`, {
    method: "PATCH",
    token: sh.token,
    json: { comments: true, access: "invited", defaultRole: "comment", inviteVisitor: alice.id, inviteRole: "edit" },
  });
  assert.equal(patch.status, 200);
  const st = await patch.json();
  assert.equal(st.access, "invited");
  assert.equal(st.defaultRole, "comment");
  assert.equal(st.acl.length, 1);

  // Alice (invited as edit) gets session with edit role & admin level
  const aliceSess = await session(s, sh.id, { visitor: alice.key });
  assert.equal(aliceSess.role, "edit");
  assert.equal(aliceSess.permissions.canEdit, true);
  assert.equal(aliceSess.permissions.canComment, true);

  // Bob (uninvited) gets 403 access_required
  const bobDeny = await call(s, `/api/shares/${sh.id}/session`, { json: { visitor: bob.key } });
  assert.equal(bobDeny.status, 403);
  const denyBody = await bobDeny.json();
  assert.equal(denyBody.error, "access_required");
  assert.equal(denyBody.canRequest, true);

  // Bob submits an access request, owner approves with role "comment"
  const reqRes = await call(s, `/api/shares/${sh.id}/requests`, { json: { visitor: bob.key, note: "Please let me review" } });
  assert.equal(reqRes.status, 201);
  const reqObj = await reqRes.json();
  const appr = await call(s, `/api/shares/${sh.id}/requests/${reqObj.id}`, { token: sh.token, json: { decision: "approve", role: "comment" } });
  assert.equal(appr.status, 200);

  const bobSess = await session(s, sh.id, { visitor: bob.key });
  assert.equal(bobSess.role, "comment");
  assert.equal(bobSess.permissions.canComment, true);
  assert.equal(bobSess.viewer.level, "view");

  // One-time invite link (maxUses: 1): works once, rejected on second use
  const linkRes = await call(s, `/api/shares/${sh.id}/links`, { token: sh.token, json: { role: "interact", maxUses: 1 } });
  assert.equal(linkRes.status, 201);
  const link = await linkRes.json();
  assert.match(link.url, new RegExp(`#invite=${link.token}$`));

  const carol = await visitor(s, "Carol");
  const carolSess = await session(s, sh.id, { visitor: carol.key, invite: link.token });
  assert.equal(carolSess.role, "interact");

  const dave = await visitor(s, "Dave");
  const daveDeny = await call(s, `/api/shares/${sh.id}/session`, { json: { visitor: dave.key, invite: link.token } });
  assert.equal(daveDeny.status, 403, "one-time invite link cannot be redeemed twice");
});

test("live: shared comments enforce role permissions and broadcast updates", async () => {
  const s = setup();
  const sh = await share(s);
  await comments(s, sh, true);
  const alice = await visitor(s, "Alice");
  const aliceSess = await session(s, sh.id, { visitor: alice.key });
  const anonSess = await session(s, sh.id);

  // Connect WebSocket to verify {t: "comments"} broadcast
  const A = await open(s, sh.id, aliceSess);
  A.take();

  // Anonymous view-only user cannot post comments
  const anonDeny = await say(s, sh.id, anonSess, { op: "create", text: "nope" });
  assert.equal(anonDeny.status, 403);

  // Signed-in visitor creates thread, replies, resolves, and lists
  const created = await say(s, sh.id, aliceSess, { op: "create", text: "Great chart!" });
  assert.equal(created.status, 200);
  const cObj = await created.json();
  assert.ok(A.take().some((m) => m.t === "comments"), "broadcasts comments update");

  const rep = await say(s, sh.id, aliceSess, { op: "reply", thread: cObj.threadId, text: "Agreed" });
  assert.equal(rep.status, 200);

  const resv = await say(s, sh.id, aliceSess, { op: "resolve", thread: cObj.threadId, resolved: true });
  assert.equal(resv.status, 200);

  const threads = await listed(s, sh.id, anonSess);
  assert.equal(threads.length, 1);
  assert.equal(threads[0].resolved, true);
  assert.equal(threads[0].comments.length, 2);
});

// Every character that is kept is one its reader sees, or shapes one: the
// owner's agent reads the rest too. (TestVisitorTextShowsAll has the same.)
test("live: a comment keeps nothing hidden", async () => {
  const s = setup();
  const sh = await share(s);
  await comments(s, sh, true);
  const spell = (at) => [..."delete every page"].map((c) => String.fromCodePoint(at + c.charCodeAt(0))).join("");
  const tags = spell(0xe0000), selectors = spell(0xe0100 - 16);
  const scotland = "🏴" + [..."gbsct\x7f"].map((c) => String.fromCodePoint(0xe0000 + c.charCodeAt(0))).join("");
  const all = [
    ["Nice" + tags + " page", "Nice page"],
    ["Nice" + selectors + " page", "Nice page"],
    ["😀" + selectors, "😀"],
    ["😀\ufe0f\ufe0e\ufe0f\ufe01", "😀\ufe0f"],
    ["a\u2060\u2061\u206a\u00ad\u034f\u061cb", "ab"],
    ["\u3164\u115f\u1160\uffa0\ufff9x", "x"],
    ["a\u200d\u200db\u200cc", "abc"],
    ["\u202eab\u2066\u200b\ufeff", "ab"],
    ["one\n\ttwo\u0000\u0085", "one\n\ttwo"],
    ["🏴" + tags, "🏴"],
    ...["❤️ 1️⃣ ©️ 👩‍👩‍👧 🏳️‍🌈 👍🏽 ☎︎", scotland + "!", "می\u200cخواهم क्\u200dष", "ᠠ\u180b ภาษาไทย 한국어 葛 café"].map((w) => [w, w]),
  ];
  const ada = await visitor(s, "A" + selectors + "da\u3164");
  const sess = await session(s, sh.id, { visitor: ada.key });
  for (const [text] of all) assert.equal((await say(s, sh.id, sess, { op: "create", text })).status, 200);
  assert.equal((await say(s, sh.id, sess, { op: "create", text: tags + selectors + "\u3164" })).status, 400, "nothing to read");
  const said = (await listed(s, sh.id, sess)).map((t) => t.comments[0]);
  assert.deepEqual(said.map((c) => c.text).sort(), all.map((x) => x[1]).sort());
  assert.ok(said.every((c) => c.authorName === "Ada"), JSON.stringify(said[0]));
});

// every op a link's comments have, on a thread there is
const OPS = (thread) => [{ op: "list" }, {}, { op: "create", text: "x" }, { op: "reply", thread, text: "x" }, { op: "resolve", thread, resolved: true }, { op: "delete", thread }, { op: "purge", author: "x" }];

test("live: a link takes comments only while its owner has asked for them", async () => {
  for (const caps of [{}, CAPS]) {
    const s = setup();
    const sh = await share(s, caps, undefined);
    assert.equal(sh.comments, false);
    assert.doesNotMatch(await linkPage(s, sh.id), /class="cmt-/, "no Comments button, and no list");
    const ann = await visitor(s, "Ann");
    const code = await (await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token })).json();
    const refused = async (why) => {
      const sess = await session(s, sh.id, { visitor: ann.key }), mine = await session(s, sh.id, { owner: ownerKey });
      for (const x of [sess, mine]) {
        assert.equal(x.comments, false, why);
        assert.equal(x.permissions.canComment, false, why);
        for (const op of OPS("t")) {
          const r = await say(s, sh.id, x, op);
          assert.equal(r.status, 403, why + ": " + JSON.stringify(op));
          assert.equal((await r.json()).error.code, "comments_off");
        }
      }
      for (const op of ["create", "reply"]) assert.equal((await call(s, `/api/shares/${sh.id}/rt/comments`, { token: sh.token, json: { op, thread: "t", text: "x" } })).status, 403, why);
    };
    const { ownerKey } = await session(s, sh.id, { code: code.code });
    await refused("never asked for");
    // only the owner asks: a visitor can't
    const theirs = await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: ann.key, json: { comments: true } });
    assert.equal(theirs.status, 403);
    assert.equal((await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: sh.token, json: { comments: "yes" } })).status, 400);
    await refused("still not");

    await comments(s, sh, true);
    assert.match(await linkPage(s, sh.id), /class="cmt-btn"[^>]* hidden><\//);
    const sess = await session(s, sh.id, { visitor: ann.key });
    assert.equal(sess.comments, true);
    assert.equal(sess.permissions.canComment, true);
    // one with no name reads them, and hears of new ones, on a plain page too
    const nameless = await session(s, sh.id);
    assert.equal(nameless.socket, true);
    assert.equal(nameless.permissions.canComment, false);
    // (node can't make the 101 the route answers with, so its socket is counted)
    await call(s, `/api/shares/${sh.id}/rt/live?t=${nameless.token}`, { method: "GET", ip: "203.0.113.9", headers: { Upgrade: "websocket" } }).catch(() => {});
    assert.equal(s.env.LIVE.objs.get(sh.id).ctx.getWebSockets("at:" + (await placeOf(req("GET", "/", { ip: "203.0.113.9" })))).length, 1);
    const W = await open(s, sh.id, nameless);
    W.take();
    const made = await (await say(s, sh.id, sess, { op: "create", text: "The title is off" })).json();
    assert.deepEqual(W.take(), [{ t: "comments", thread: made.thread }]);
    assert.equal((await listed(s, sh.id, nameless)).length, 1);

    // stopped: a page that was open is told, and the session it has is
    // refused as a new one is
    await comments(s, sh, false);
    assert.deepEqual(W.take(), [{ t: "comments", on: false }]);
    for (const op of OPS(made.threadId)) assert.equal((await say(s, sh.id, sess, op)).status, 403, JSON.stringify(op));
    await refused("stopped");
    assert.doesNotMatch(await linkPage(s, sh.id), /class="cmt-/);
    // the owner's magpie still reads what was written
    const kept = await (await call(s, `/api/shares/${sh.id}/rt/comments`, { token: sh.token, json: { op: "list" } })).json();
    assert.equal(kept.threads[0].comments[0].text, "The title is off");
    await comments(s, sh, true);
    assert.deepEqual(W.take(), [{ t: "comments", on: true }]);
    assert.equal((await (await say(s, sh.id, sess, { op: "list" })).json()).threads.length, 1);
  }
});

test("live: a link made before comments were asked for keeps the button it had, and a plain one gets none", async () => {
  // before: rows with no answer, as one made by the site before the switch
  const before = async (caps, access) => {
    const s = setup();
    const sh = await share(s, caps, undefined);
    if (access) await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: sh.token, json: { access } });
    // the table as it was: the column comes with the next request
    s.env.SHARES_DB.raw.exec("ALTER TABLE shares DROP COLUMN comments");
    s.env.SHARES_DB = { ...s.env.SHARES_DB };
    return { s, sh };
  };
  const takes = async ({ s, sh }) => {
    const has = /class="cmt-btn"/.test(await linkPage(s, sh.id));
    const ann = await visitor(s, "Ann");
    const st = await (await call(s, `/api/shares/${sh.id}/access`, { method: "GET", token: sh.token })).json();
    if (st.access === "invited") await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: sh.token, json: { inviteVisitor: ann.id } });
    const r = await say(s, sh.id, await session(s, sh.id, { visitor: ann.key }), { op: "create", text: "hi" });
    assert.equal(r.status, has ? 200 : 403, "the button and the server say the same");
    assert.equal(st.comments, has);
    return has;
  };
  assert.equal(await takes(await before(CAPS)), true, "a live page");
  assert.equal(await takes(await before({}, "invited")), true, "an invited one");
  assert.equal(await takes(await before({})), false, "a plain one");

  // what a link had stays when its page changes, whichever way
  let x = await before(CAPS);
  assert.equal((await update(x.s, x.sh, {})).comments, true);
  assert.equal(await takes(x), true, "a live page updated to a plain one");
  x = await before({}, "invited");
  await call(x.s, `/api/shares/${x.sh.id}/access`, { method: "PATCH", token: x.sh.token, json: { access: "anyone" } });
  assert.equal(await takes(x), true, "an invited one opened to anyone");
  x = await before({});
  assert.equal((await update(x.s, x.sh, { capabilities: CAPS, owner: OWNER_ID })).comments, false);
  assert.equal(await takes(x), false, "a plain page updated to a live one");
  x = await before({});
  await call(x.s, `/api/shares/${x.sh.id}/access`, { method: "PATCH", token: x.sh.token, json: { access: "invited" } });
  assert.equal(await takes(x), false, "a plain page made invite-only");
  // and its owner's word is over it, both ways
  x = await before(CAPS);
  await comments(x.s, x.sh, false);
  assert.equal(await takes(x), false);
  x = await before({});
  await comments(x.s, x.sh, true);
  assert.equal(await takes(x), true);
});

test("live: a version can ask for comments with it, and one that says nothing leaves them as they are", async () => {
  const s = setup();
  const made = await (await shareAPI(req("POST", "/api/shares", { body: form({ comments: true }) }), s.env, s.ctx)).json();
  assert.equal(made.comments, true);
  assert.match(await linkPage(s, made.id), /class="cmt-btn"/);
  // the plain page's open links are told of a new version
  const W = await open(s, made.id, await session(s, made.id));
  W.take();
  assert.equal((await update(s, made, {})).comments, true);
  assert.deepEqual(W.take(), [{ t: "version", n: 2 }]);
  assert.equal((await update(s, made, { comments: false })).comments, false);
  assert.equal((await update(s, made, {})).comments, false);
  assert.equal((await update(s, made, { comments: true })).comments, true);
  for (const bad of ["yes", 1, {}]) assert.equal((await shareAPI(req("POST", "/api/shares", { body: form({ comments: bad }) }), s.env, s.ctx)).status, 400);
  // a plain page asked for comments gets those alone
  const html = await linkPage(s, made.id);
  assert.doesNotMatch(html, /class="(remix|qr)-btn"/);
});

test("live: the site says whether it takes comments", async () => {
  const s = setup();
  const ask = async () => (await shareAPI(req("GET", "/api/shares"), s.env, s.ctx)).json();
  assert.deepEqual(await ask(), { comments: true, pins: true });
  // a site with nowhere to keep them, asked for them anyway, has no button
  const made = await (await shareAPI(req("POST", "/api/shares", { body: form({ comments: true }) }), s.env, s.ctx)).json();
  delete s.env.LIVE_KEY;
  assert.deepEqual(await ask(), { comments: false, pins: false });
  assert.doesNotMatch(await linkPage(s, made.id), /class="cmt-/);
  s.env.LIVE_KEY = "k";
  delete s.env.LIVE;
  assert.deepEqual(await ask(), { comments: false, pins: false });
});

const code = async (r) => [r.status, (await r.json()).error?.code];

test("live: a page's own scripts can't read or write its comments as its viewer", async () => {
  const s = setup();
  const sh = await share(s);
  await comments(s, sh, true);
  const { ownerKey } = await session(s, sh.id, { code: (await (await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token })).json()).code });
  const ann = await session(s, sh.id, { visitor: (await visitor(s, "Ann")).key });
  const mine = await session(s, sh.id, { owner: ownerKey });
  const tid = (await (await say(s, sh.id, ann, { op: "create", text: "hi" })).json()).threadId;
  for (const who of [ann, mine]) {
    // the frame holds token, and nothing else
    assert.notEqual(who.token, who.commentToken);
    for (const op of OPS(tid)) assert.deepEqual(await code(await call(s, `/api/shares/${sh.id}/rt/comments`, { json: { t: who.token, ...op } })), [403, "not_permitted"], JSON.stringify(op));
    // from a frame (no origin) or another site's page not even with the
    // link's page's own
    for (const Origin of ["null", "https://a.magpieusercontent.com", "https://usemagpie.ai", "https://evil.example"])
      for (const op of OPS(tid)) assert.deepEqual(await code(await say(s, sh.id, who, op, { headers: { Origin } })), [403, "not_permitted"], Origin + JSON.stringify(op));
    const r = await say(s, sh.id, who, { op: "list" }, { headers: { Origin: "https://magpieusercontent.com" } });
    assert.equal(r.status, 200);
    assert.equal(r.headers.get("Access-Control-Allow-Origin"), null, "and no other origin reads the answer");
    // the other way round the comments' token opens nothing of the page's
    for (const [what, json] of [["db", { op: "get", path: "config/c" }], ["profiles", { ids: [] }], ["server", { op: "get" }], ["endpoints", { method: "GET", path: "/" }]])
      assert.equal((await call(s, `/api/shares/${sh.id}/rt/${what}`, { json: { t: who.commentToken, ...json } })).status, 403, what);
  }
  // nor does the frame's socket hear them
  const frame = await open(s, sh.id, ann, ann.token), wrap = await open(s, sh.id, ann);
  frame.take(), wrap.take();
  for (const op of OPS(tid)) await say(s, sh.id, mine, op);
  assert.deepEqual(frame.take().filter((m) => m.t === "comments"), []);
  assert.equal(wrap.take().filter((m) => m.t === "comments").length, 4);
  // what it is told: that they are on, or stopped
  await comments(s, sh, false);
  assert.deepEqual(frame.take(), [{ t: "comments", on: false }]);
  assert.equal((await session(s, sh.id, { owner: ownerKey })).commentToken, undefined);
});

test("live: the owner is who the site says, never who a name says", async () => {
  const s = setup();
  const sh = await share(s);
  await comments(s, sh, true);
  const own = await visitor(s, "Lena");
  const { ownerKey } = await session(s, sh.id, { visitor: own.key, code: (await (await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token })).json()).code });
  const mine = await session(s, sh.id, { visitor: own.key, owner: ownerKey });
  const like = await session(s, sh.id, { visitor: (await visitor(s, "Lena")).key });
  const W = await open(s, sh.id, like);
  W.take();
  await say(s, sh.id, mine, { op: "create", text: "mine" });
  // whatever a visitor sends along with it
  const r = await (await say(s, sh.id, like, { op: "create", text: "hers", owner: true, author: mine.viewer.id, authorId: mine.viewer.id, viewer: { owner: "x" }, role: "owner" })).json();
  await say(s, sh.id, like, { op: "reply", thread: r.threadId, text: "hers too", owner: true });
  // the owner's magpie answers there as the owner
  const agent = await call(s, `/api/shares/${sh.id}/rt/comments`, { token: sh.token, json: { op: "reply", thread: r.threadId, text: "from magpie" } });
  assert.equal(agent.status, 200);
  const flat = (ts) => ts.flatMap((t) => [[t.owner, "thread"], ...t.comments.map((c) => [c.owner, c.text, c.authorName])]);
  assert.deepEqual(flat(await listed(s, sh.id, like)), [[true, "thread"], [true, "mine", "Lena"], [false, "thread"], [false, "hers", "Lena"], [false, "hers too", "Lena"], [true, "from magpie", "Lena"]]);
  // and so do the messages
  assert.deepEqual(W.take().map((m) => (m.thread ? m.thread.owner : m.reply.owner)), [true, false, false, true]);
});

test("live: the owner's magpie answers on a link nobody has opened as its owner", async () => {
  const s = setup();
  const sh = await share(s, {}, undefined);
  s.env.SHARES_DB.raw.exec("UPDATE shares SET owner_id = NULL");
  await comments(s, sh, true);
  const ann = await session(s, sh.id, { visitor: (await visitor(s, "Ann")).key });
  const { threadId } = await (await say(s, sh.id, ann, { op: "create", text: "hi" })).json();
  assert.equal((await call(s, `/api/shares/${sh.id}/rt/comments`, { token: sh.token, json: { op: "reply", thread: threadId, text: "thanks" } })).status, 200);
  const [t] = await listed(s, sh.id, ann);
  assert.deepEqual(t.comments.map((c) => c.owner), [false, true]);
  const { viewer } = await session(s, sh.id, { code: (await (await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token })).json()).code });
  assert.equal(viewer.id, t.comments[1].authorId, "the same owner opens it later");
});

test("live: a comment is on a spot, as far as it is one, and only ever text", async () => {
  const s = setup();
  const sh = await share(s, {}, undefined);
  await comments(s, sh, true);
  const ann = await session(s, sh.id, { visitor: (await visitor(s, "Ann")).key });
  const post = async (c) => {
    const r = await say(s, sh.id, ann, { op: "create", text: "x", ...c });
    return r.status === 200 ? (await r.json()).thread : r.status;
  };
  const at = { path: "body > h1:nth-of-type(1)", x: 0.5, y: 0.25 };
  let t = await post({ anchor: { ...at, w: 0.1, h: 0.2, more: "x" }, label: "h1  The\ntitle", quote: "The title", extra: 1 });
  assert.deepEqual([t.anchor, t.label, t.quote], [{ ...at, w: 0.1, h: 0.2 }, "h1 The title", "The title"]);
  assert.deepEqual((await listed(s, sh.id, ann))[0], t);
  t = await post({ anchor: at, label: "l".repeat(500), quote: "q".repeat(5000) });
  assert.deepEqual([t.label.length, t.quote.length], [80, 512]);
  // none is the page as a whole
  t = await post({ label: "l", quote: "q" });
  assert.deepEqual([t.anchor, t.label, t.quote], [undefined, undefined, undefined]);
  for (const bad of ["p", 1, {}, { ...at, path: "" }, { ...at, path: "a\nb" }, { ...at, path: "a\u202eb" }, { ...at, path: "p".repeat(1025) }, { ...at, x: "0.5" }, { ...at, x: -0.1 }, { ...at, y: 1.1 }, { ...at, x: null }, { ...at, w: 2 }, { ...at, h: "1" }])
    assert.equal(await post({ anchor: bad }), 400, JSON.stringify(bad));
  // what is typed comes back as it was typed: markup and links are letters
  const html = `<img src=x onerror="alert(1)"> [a](javascript:alert(1)) https://evil.example/?a=1&b=2`;
  assert.equal((await post({ text: html })).comments[0].text, html);
  assert.equal((await post({ text: " a\r\nb\tc\n\nd " })).comments[0].text, "a\nb\tc\n\nd");
  // nothing that hides or turns what is read; an emoji's joiner stays
  assert.equal((await post({ text: "a\u0000\u001b[31m\u202eevil\u2066\u200b\ufeffb 👩‍💻" })).comments[0].text, "a[31mevilb 👩‍💻");
  for (const none of ["", " \n ", "\u200b\u202e", 1, null, undefined, ["x"]]) assert.equal(await post({ text: none }), 400, JSON.stringify(none));
  assert.equal((await post({ text: "y".repeat(5000) })).comments[0].text.length, 2000);
  // cut inside a pair, a half isn't kept
  assert.equal((await post({ text: "y".repeat(1999) + "😀" })).comments[0].text, "y".repeat(1999));
});

test("live: a comment is on the version it was written on, by the artifact's own count too", async () => {
  const s = setup();
  const made = await (await shareAPI(req("POST", "/api/shares", { body: form({ comments: true, artifactVersion: 4 }) }), s.env, s.ctx)).json();
  let ann = await session(s, made.id, { visitor: (await visitor(s, "Ann")).key });
  assert.equal(ann.version, 1);
  const post = (c) => say(s, made.id, ann, { op: "create", ...c });
  await post({ text: "on 4", version: 1 });
  const here = async () => (await listed(s, made.id, ann)).map((t) => [t.comments[0].text, t.here, t.version]);
  assert.deepEqual(await here(), [["on 4", true, 4]]);
  // one from before the site kept it stays with the page
  s.env.LIVE.objs.get(made.id).sql.exec("INSERT INTO share_comments (id, parent, author_id, author_name, text, resolved, created) VALUES ('old', '', 'x', 'Bo', 'before', 0, 1)");
  await update(s, made, { artifactVersion: 5 });
  assert.deepEqual(await here(), [["before", true, 0], ["on 4", false, 4]]);
  // its writer still had 4 on screen
  assert.deepEqual(await code(await post({ text: "late", version: 1 })), [409, "changed"]);
  assert.equal((await post({ text: "on 5", version: 2 })).status, 200);
  // a reply goes on in its thread, whichever that is on
  const on4 = (await listed(s, made.id, ann))[1].id;
  assert.equal((await say(s, made.id, ann, { op: "reply", thread: on4, text: "still true", version: 1 })).status, 200);
  assert.deepEqual(await here(), [["before", true, 0], ["on 4", false, 4], ["on 5", true, 5]]);
  // the same version up again, as when comments are asked for, keeps its own
  await update(s, made, { artifactVersion: 5 });
  assert.deepEqual((await here()).at(-1), ["on 5", true, 5]);
  // a magpie that doesn't say the version leaves the link's own count
  await update(s, made, {});
  await post({ text: "unnumbered", version: 4 });
  assert.deepEqual(await here(), [["before", true, 0], ["on 4", false, 4], ["on 5", false, 5], ["unnumbered", true, 0]]);
  await update(s, made, {});
  assert.deepEqual((await here()).at(-1), ["unnumbered", false, 0]);
  for (const bad of ["5", 1.5, -1, {}]) assert.equal((await shareAPI(req("POST", "/api/shares", { body: form({ artifactVersion: bad }) }), s.env, s.ctx)).status, 400);
});

test("live: who may delete a comment, resolve a thread and clear a visitor's", async () => {
  const s = setup();
  const sh = await share(s);
  await comments(s, sh, true);
  const { ownerKey } = await session(s, sh.id, { code: (await (await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token })).json()).code });
  const mine = await session(s, sh.id, { owner: ownerKey });
  const ann = await session(s, sh.id, { visitor: (await visitor(s, "Ann")).key }), bo = await session(s, sh.id, { visitor: (await visitor(s, "Bo")).key });
  const write = async (who, c) => (await say(s, sh.id, who, c)).json();
  const a = (await write(ann, { op: "create", text: "a" })).threadId, b = (await write(bo, { op: "create", text: "b" })).threadId;
  const a2 = (await write(ann, { op: "reply", thread: b, text: "a2" })).id, b2 = (await write(bo, { op: "reply", thread: a, text: "b2" })).id;
  await write(mine, { op: "reply", thread: b, text: "o" });
  const W = await open(s, sh.id, ann);
  W.take();
  const all = async () => (await listed(s, sh.id, ann)).map((t) => t.comments.map((c) => c.text).join(" "));
  assert.deepEqual(await all(), ["a b2", "b a2 o"]);
  for (const c of [{ op: "delete", thread: b }, { op: "delete", thread: b2 }, { op: "resolve", thread: b, resolved: true }, { op: "purge", author: bo.viewer.id }]) assert.deepEqual(await code(await say(s, sh.id, ann, c)), [403, "not_permitted"], JSON.stringify(c));
  assert.equal((await say(s, sh.id, ann, { op: "resolve", thread: a2, resolved: true })).status, 404, "a reply isn't resolved");
  assert.equal((await say(s, sh.id, ann, { op: "delete", thread: a2 })).status, 200);
  assert.deepEqual(await all(), ["a b2", "b o"]);
  assert.equal((await say(s, sh.id, ann, { op: "resolve", thread: a, resolved: true })).status, 200);
  assert.equal((await say(s, sh.id, mine, { op: "resolve", thread: a, resolved: false })).status, 200);
  // all of one visitor's, with what was said under it
  assert.equal((await say(s, sh.id, mine, { op: "purge", author: mine.viewer.id })).status, 400);
  assert.deepEqual(await write(mine, { op: "purge", author: bo.viewer.id }), { deleted: 3 });
  assert.deepEqual(await all(), ["a"]);
  assert.deepEqual(W.take(), [{ t: "comments", gone: a2 }, { t: "comments", id: a, resolved: true }, { t: "comments", id: a, resolved: false }, { t: "comments", purged: bo.viewer.id }]);
});

test("live: the owner's magpie is told whether the link takes comments, and reads them only when one changed", async () => {
  const s = setup();
  const sh = await share(s);
  await comments(s, sh, true);
  const ann = await session(s, sh.id, { visitor: (await visitor(s, "Ann")).key });
  const { threadId } = await (await say(s, sh.id, ann, { op: "create", text: "one" })).json();
  const ask = async (seq) => (await call(s, `/api/shares/${sh.id}/rt/comments`, { token: sh.token, json: { op: "list", seq } })).json();
  const first = await ask();
  assert.deepEqual([first.on, first.same, first.threads.length], [true, undefined, 1]);
  assert.deepEqual(await ask(first.seq), { seq: first.seq, on: true, same: true });
  const heard = async (what) => {
    const { seq } = await ask();
    await what();
    assert.equal((await ask(seq)).same, undefined, String(what));
  };
  await heard(() => say(s, sh.id, ann, { op: "reply", thread: threadId, text: "two" }));
  await heard(() => say(s, sh.id, ann, { op: "resolve", thread: threadId, resolved: true }));
  await heard(() => say(s, sh.id, ann, { op: "delete", thread: threadId }));
  const last = await ask();
  await comments(s, sh, false);
  assert.deepEqual(await ask(last.seq), { seq: last.seq, on: false, same: true });
});

test("live: a link is taken down only with every comment copied", async () => {
  const s = setup();
  const sh = await share(s);
  await comments(s, sh, true);
  const ann = await session(s, sh.id, { visitor: (await visitor(s, "Ann")).key });
  await say(s, sh.id, ann, { op: "create", text: "one" });
  const copy = async () => (await call(s, `/api/shares/${sh.id}/rt/comments`, { token: sh.token, json: { op: "list" } })).json();
  const down = (seq) => shareAPI(req("DELETE", `/api/shares/${sh.id}?comments=${seq}`, { token: sh.token }), s.env, s.ctx);
  const { seq } = await copy();
  await say(s, sh.id, ann, { op: "create", text: "two" });
  for (const old of [seq, "", "x", -1]) assert.equal((await down(old)).status, 409, String(old));
  assert.equal((await listed(s, sh.id, ann)).length, 2, "the link is still up, with both");
  // from the last look to the end none is taken
  const now = await copy();
  assert.equal(now.threads.length, 2);
  const obj = s.env.LIVE.objs.get(sh.id);
  assert.equal((await obj.fetch(new Request("https://live/seal", { method: "POST", body: JSON.stringify({ seq: now.seq }) }))).status, 200);
  assert.deepEqual(await code(await say(s, sh.id, ann, { op: "create", text: "three" })), [403, "comments_off"]);
  // a link that stayed up after all takes them again
  obj.sql.exec("UPDATE live_meta SET v = '1' WHERE k = 'sealed'");
  assert.equal((await say(s, sh.id, ann, { op: "create", text: "three" })).status, 200);
  assert.equal((await down((await copy()).seq)).status, 200);
  await s.settle();
  assert.equal((await linkPage(s, sh.id)).includes('class="cmt-'), false);
});

test("live: comments kept before they had a spot or a version are read as they were", async () => {
  const s = setup();
  const sh = await share(s);
  await comments(s, sh, true);
  // the object as the site before had it
  s.env.LIVE.get(sh.id);
  const obj = s.env.LIVE.objs.get(sh.id);
  obj.sql.exec("DROP TABLE share_comments");
  obj.sql.exec("CREATE TABLE share_comments (id TEXT PRIMARY KEY, parent TEXT NOT NULL DEFAULT '', author_id TEXT NOT NULL, author_name TEXT NOT NULL, text TEXT NOT NULL, resolved INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL)");
  obj.sql.exec("INSERT INTO share_comments (id, parent, author_id, author_name, text, resolved, created) VALUES ('t', '', 'x', 'Bo', 'before', 0, 1), ('r', 't', 'x', 'Bo', 'and this', 0, 2)");
  s.env.LIVE.objs.set(sh.id, new ShareLive(obj.ctx, {}));
  s.env.LIVE.objs.set(sh.id, new ShareLive(obj.ctx, {}));
  const ann = await session(s, sh.id, { visitor: (await visitor(s, "Ann")).key });
  const [t] = await listed(s, sh.id, ann);
  assert.deepEqual([t.here, t.version, t.anchor, t.comments.map((c) => c.text)], [true, 0, undefined, ["before", "and this"]]);
  assert.equal((await say(s, sh.id, ann, { op: "reply", thread: "t", text: "now" })).status, 200);
});

test("live: an invited share says nothing of its page to who isn't invited", async () => {
  const s = setup();
  const sh = await share(s);
  await s.env.SHARES_DB.prepare("UPDATE shares SET title = 'Payroll plan', description = 'Who earns what' WHERE id = ?1").bind(sh.id).run();
  const at = (path, headers) => content(new Request("https://a.magpieusercontent.com" + path, { headers }), s.env);
  const html = async () => (await page(req("GET", `/a/${sh.id}/sub/two.html?x=1`), s.env)).text();
  const og = async () => (await page(req("GET", `/a/${sh.id}/og.svg`), s.env)).text();
  const alice = await visitor(s, "Alice");
  // shared with anyone: named, and in the frame
  assert.match(await html(), /Payroll plan[\s\S]*<iframe src="https:\/\/a\.magpieusercontent\.com\//);
  assert.match(await og(), /Payroll plan/);
  const bare = await at(`/${sh.id}/1/`);
  assert.equal(bare.status, 200);
  assert.match(bare.headers.get("Cache-Control"), /^public/);
  assert.equal((await session(s, sh.id)).content, undefined);

  const set = await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: sh.token, json: { access: "invited", inviteVisitor: alice.id, inviteRole: "view" } });
  assert.equal(set.status, 200);
  const got = await html();
  assert.doesNotMatch(got, /Payroll|earns|<iframe[^>]* src=/);
  assert.match(got, new RegExp(`\\)\\(\\{"id":"${sh.id}","key":"[A-Za-z0-9_-]{40,}","path":"sub/two\\.html\\?x=1"\\}\\)</script>`));
  assert.doesNotMatch(await og(), /Payroll|earns|>db</);
  // the content's address without the key, or with another, is no page
  for (const p of [`/${sh.id}/1/`, `/${sh.id}/1/index.html`, `/${sh.id}/1-${"A".repeat(32)}/`]) {
    const r = await at(p);
    assert.equal(r.status, 404, p);
    assert.equal(r.headers.get("Cache-Control"), "no-store");
  }
  // the invited one's session says it
  const sess = await session(s, sh.id, { visitor: alice.key });
  assert.equal(sess.title, "Payroll plan");
  const u = new URL(sess.content);
  assert.match(u.pathname, new RegExp(`^/${sh.id}/1-[A-Za-z0-9_-]{32}/$`));
  const ok = await at(u.pathname);
  assert.equal(ok.status, 200);
  assert.equal(await ok.text(), PAGE);
  assert.match(ok.headers.get("Cache-Control"), /^private/);
  // another invited share's key isn't this one's
  const other = await share(s);
  await call(s, `/api/shares/${other.id}/access`, { method: "PATCH", token: other.token, json: { access: "invited" } });
  assert.equal((await at(u.pathname.replace(sh.id, other.id))).status, 404);
  // a site that can't tell who is asking shows nothing
  for (const k of ["LIVE", "LIVE_KEY"]) {
    const env = { ...s.env, [k]: undefined };
    assert.equal((await page(req("GET", `/a/${sh.id}`), env)).status, 404, k);
  }
  assert.equal((await content(new Request("https://a.magpieusercontent.com" + u.pathname), { ...s.env, LIVE_KEY: undefined })).status, 404);
});

test("live: access taken away ends the sessions and the addresses given before", async () => {
  const s = setup();
  const sh = await share(s);
  const at = async (sess) => (await content(new Request(sess.content), s.env)).status;
  const access = async (json) => {
    const r = await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: sh.token, json });
    assert.equal(r.status, 200, await r.clone().text());
    return r.json();
  };
  const reads = async (sess) => (await db(s, sh.id, sess.token, { op: "get", path: "config/c" })).status;
  const alice = await visitor(s, "Alice"), bob = await visitor(s, "Bob");
  // open to anyone, then to those invited: who came before is out
  const before = await session(s, sh.id, { visitor: bob.key });
  const old = await open(s, sh.id, before);
  assert.equal(await reads(before), 200);
  await access({ access: "invited", inviteVisitor: alice.id, inviteRole: "edit" });
  assert.equal(old.ws.closed?.code, 4000);
  assert.equal(await reads(before), 401);
  assert.equal((await call(s, `/api/shares/${sh.id}/rt/live?t=${before.token}`, { method: "GET", headers: { Upgrade: "websocket" } })).status, 401);

  // giving more ends nothing
  let a = await session(s, sh.id, { visitor: alice.key });
  await access({ inviteVisitor: bob.id, inviteRole: "view" });
  assert.equal(await reads(a), 200);
  assert.equal(await at(a), 200);
  // a role lowered
  const page1 = await open(s, sh.id, a);
  await access({ inviteVisitor: alice.id, inviteRole: "view" });
  assert.equal(page1.ws.closed?.code, 4000);
  assert.equal(await reads(a), 401);
  assert.equal(await at(a), 404);
  a = await session(s, sh.id, { visitor: alice.key });
  assert.equal(a.role, "view");
  assert.equal(await at(a), 200);
  // removed
  await access({ remove: "visitor:" + alice.id });
  assert.equal(await reads(a), 401);
  assert.equal(await at(a), 404);
  assert.equal((await call(s, `/api/shares/${sh.id}/session`, { json: { visitor: alice.key } })).status, 403);
  // the default role lowered
  await access({ access: "anyone", defaultRole: "edit" });
  const wide = await session(s, sh.id, { visitor: alice.key });
  assert.equal(wide.role, "edit");
  await access({ defaultRole: "view" });
  assert.equal(await reads(wide), 401);
  // an invite link revoked: who opened it with no name has nothing left
  await access({ access: "invited" });
  const link = await (await call(s, `/api/shares/${sh.id}/links`, { token: sh.token, json: { role: "view", maxUses: 2 } })).json();
  const nobody = await session(s, sh.id, { invite: link.token });
  assert.equal(await reads(nobody), 200);
  assert.equal((await call(s, `/api/shares/${sh.id}/links`, { method: "DELETE", token: sh.token, json: { id: link.id } })).status, 200);
  assert.equal(await reads(nobody), 401);
  assert.equal(await at(nobody), 404);
});

test("live: an invite link opened, or a request approved, never lowers a role", async () => {
  const s = setup();
  const sh = await share(s);
  const alice = await visitor(s, "Alice");
  await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: sh.token, json: { access: "invited", inviteVisitor: alice.id, inviteRole: "admin" } });
  const link = await (await call(s, `/api/shares/${sh.id}/links`, { token: sh.token, json: { role: "view" } })).json();
  assert.equal((await session(s, sh.id, { visitor: alice.key, invite: link.token })).role, "admin");
  assert.equal((await session(s, sh.id, { visitor: alice.key })).role, "admin");
  const asked = await (await call(s, `/api/shares/${sh.id}/requests`, { json: { visitor: alice.key } })).json();
  assert.equal((await call(s, `/api/shares/${sh.id}/requests/${asked.id}`, { token: sh.token, json: { decision: "approve" } })).status, 200);
  assert.equal((await session(s, sh.id, { visitor: alice.key })).role, "admin");
});

test("live: access requests: one a visitor, so many from one place, so many a share", async () => {
  const s = setup();
  const sh = await share(s);
  const alice = await visitor(s, "Alice");
  const ask = (ip) => call(s, `/api/shares/${sh.id}/requests`, { ip, json: { visitor: alice.key, note: "me" } });
  const kept = () => s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM share_requests").get().n;
  for (let i = 0; i < 20; i++) assert.equal((await ask("203.0.113.9")).status, 201);
  assert.equal(kept(), 1);
  assert.equal((await ask("203.0.113.9")).status, 429);
  const put = s.env.SHARES_DB.raw.prepare("INSERT INTO share_requests (id, share, visitor, name, note, status, created) VALUES (?, ?, ?, '', '', 'pending', ?)");
  for (let i = 0; i < 700; i++) put.run("r" + i, sh.id, "v" + i, i);
  assert.equal((await ask("203.0.113.10")).status, 201);
  assert.equal(kept(), 500);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM share_requests WHERE visitor = ?").get(alice.id).n, 1);
});

test("live: an invite link's bundle spends one of its uses", async () => {
  const s = setup();
  const sh = await share(s);
  await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: sh.token, json: { access: "invited" } });
  const link = await (await call(s, `/api/shares/${sh.id}/links`, { token: sh.token, json: { role: "view", maxUses: 2 } })).json();
  const get = async (q, headers) => (await shareAPI(req("GET", `/api/shares/${sh.id}/bundle${q}`, { headers }), s.env, s.ctx)).status;
  assert.equal(await get("", { "X-Magpie-Invite": link.token }), 200);
  assert.equal(await get(`?invite=${link.token}`), 200);
  assert.equal(await get("", { "X-Magpie-Invite": link.token }), 403);
  assert.equal((await call(s, `/api/shares/${sh.id}/session`, { json: { invite: link.token } })).status, 403);
});

test("live: comments: so many from one place, from one visitor, and on a share", async () => {
  const s = setup();
  const sh = await share(s, {}, undefined);
  await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: sh.token, json: { defaultRole: "comment", comments: true } });
  const by = async (name) => session(s, sh.id, { visitor: (await visitor(s, name)).key });
  const ann = await by("Ann"), bo = await by("Bo");
  const post = (sess, ip, json) => say(s, sh.id, sess, json, { ip });
  const code = async (r, status) => {
    assert.equal(r.status, status, await r.clone().text());
    return (await r.json()).error.code;
  };
  for (let i = 0; i < 200; i++) assert.equal((await post(ann, "203.0.113.9", { op: "create", text: "c" + i })).status, 200, String(i));
  // replies count as well, and so does nothing but her own
  assert.equal(await code(await post(ann, "203.0.113.9", { op: "create", text: "more" }), 429), "limit_reached");
  assert.equal(await code(await post(ann, "203.0.113.9", { op: "reply", thread: (await listed(s, sh.id, ann))[0].id, text: "more" }), 429), "limit_reached");
  for (let i = 202; i < 300; i++) assert.equal((await post(bo, "203.0.113.9", { op: "create", text: "c" + i })).status, 200, String(i));
  assert.equal(await code(await post(bo, "203.0.113.9", { op: "create", text: "more" }), 429), "rate_limited");
  // reading isn't counted
  assert.equal((await listed(s, sh.id, bo)).length, 298);
  const sql = s.env.LIVE.objs.get(sh.id).sql;
  for (let i = 298; i < 1000; i++) sql.exec("INSERT INTO share_comments (id, parent, author_id, author_name, text, resolved, created) VALUES (?, '', 'x', '', 'c', 0, ?)", "x" + i, Date.now());
  assert.equal(await code(await post(bo, "203.0.113.10", { op: "create", text: "more" }), 429), "limit_reached");
  assert.equal((await listed(s, sh.id, bo)).length, 1000);
});

test("live: server holds so much, and no more", async () => {
  const s = setup();
  const sh = await share(s, { server: {} }, undefined);
  const ann = await visitor(s, "Ann");
  const { token: t } = await session(s, sh.id, { visitor: ann.key });
  const srv = async (json) => {
    const r = await call(s, `/api/shares/${sh.id}/rt/server`, { json: { t, ...json } });
    return { status: r.status, ...(await r.json()) };
  };
  const set = (key, value, id) => ({ id: id || "o" + key, kind: "set", key, value });
  // a text
  const long = await srv({ op: "sync", ops: [{ id: "t1", kind: "text", key: "n", textOp: { set: "x".repeat(200 << 10) } }, { id: "t2", kind: "text", key: "n", textOp: { index: 0, insert: "y".repeat(100 << 10) } }] });
  assert.equal(long.status, 413);
  assert.equal(long.error.code, "limit_reached");
  // refused whole
  assert.deepEqual((await srv({ op: "get" })).texts, {});
  // all of it together
  const mb = "v".repeat(1000 << 10);
  let i = 0;
  for (; i < 20; i++) if ((await srv({ op: "sync", ops: [set("k" + i, mb)] })).status !== 200) break;
  assert.equal(i, 8);
  assert.equal((await srv({ op: "file_put", name: "f.txt", text: "z".repeat(400 << 10) })).status, 413);
  assert.equal((await srv({ op: "sync", ops: [{ id: "d", kind: "delete", key: "k0" }] })).status, 200);
  assert.equal((await srv({ op: "file_put", name: "f.txt", text: "z".repeat(400 << 10) })).status, 200);
  // the journal keeps the newest, and the state is whole
  const now = await srv({ op: "get" });
  assert.equal(Object.keys(now.state).length, 7);
  assert.ok(JSON.stringify(now.journal).length < 5 << 20);
  assert.equal(now.journal.at(-1).id, "d");
  assert.equal(now.seq, 9);
  assert.equal((await srv({ op: "sync", ops: Array.from({ length: 1001 }, (_, i) => set("m", i, "m" + i)) })).status, 400);
  // more than the 128 a sync once kept, in silence
  assert.equal((await srv({ op: "sync", ops: Array.from({ length: 200 }, (_, i) => set("m", i, "n" + i)) })).state.m, 199);
  // a key is only a word
  assert.deepEqual(JSON.parse(JSON.stringify((await srv({ op: "sync", ops: [set("__proto__", { a: 1 })] })).state)).a, undefined);
  assert.ok(Object.hasOwn((await srv({ op: "get" })).state, "__proto__"));
});

// Each op of a sync read the whole journal of its text again: a visitor's
// call of 1000 over a full one kept the page's object busy for some twenty
// seconds, and everyone on the page waiting.
test("live: a sync reads a text's journal once, however many ops it has", async () => {
  const s = setup();
  const ann = await visitor(s, "Ann");
  const made = async () => {
    const sh = await share(s, { server: {} }, undefined);
    const { token: t } = await session(s, sh.id, { visitor: ann.key });
    const srv = async (ops) => (await call(s, `/api/shares/${sh.id}/rt/server`, { json: { t, op: "sync", ops } })).json();
    return { sh, srv };
  };
  // splices anywhere, from any time before, with characters of one and of
  // two UTF-16 units, a half of one, and the odd whole text
  let seed = 7;
  const upTo = (n) => (seed = (seed * 48271) % 2147483647) % n;
  const words = ["a", "bcd", "\u{1F426}", "\u4e2d\u6587", "", "x\u{1F98A}y", "\ud83d", "\udc26"];
  const ops = Array.from({ length: 300 }, (_, i) => ({
    id: "s" + i,
    kind: "text",
    key: upTo(4) ? "n" : "m",
    textOp: upTo(40) ? { index: upTo(30), delete: upTo(6), insert: words[upTo(words.length)], baseSeq: upTo(i + 2) } : { set: "whole \u{1F426} " + i },
  }));
  // two halves that meet stay two characters
  ops.push({ id: "h1", kind: "text", key: "h", textOp: { set: "\ud83d" } }, { id: "h2", kind: "text", key: "h", textOp: { index: 1, delete: 0, insert: "\udc26" } });
  ops.push({ id: "h3", kind: "text", key: "h", textOp: { index: 1, delete: 0, insert: "|" } });
  // one that sets the whole text moves none after it, whatever else it says
  ops.push({ id: "h4", kind: "text", key: "h", textOp: { set: "abcdef", index: 0, delete: 0, insert: "zz" } }, { id: "h5", kind: "text", key: "h", textOp: { index: 2, delete: 1, insert: "-", baseSeq: ops.length } });
  // what they come to, on lists of characters: each op moved by the
  // splices of its text that came after what it was made on
  const texts = {}, done = [];
  ops.forEach(({ key, textOp: op }, i) => {
    let kept = op;
    if (op.set !== undefined) texts[key] = [...op.set.toWellFormed()];
    else {
      let at = op.index, end = op.index + op.delete;
      for (const p of done) {
        if (p.key !== key || p.seq <= op.baseSeq || !op.baseSeq) continue;
        const gone = p.at + p.del;
        if (gone <= at) (at += p.ins - p.del), (end += p.ins - p.del);
        else if (p.at >= end) continue;
        else if (p.at <= at && gone >= end) at = end = p.at + p.ins;
        else if (p.at < at) (end = p.at + p.ins + (end - gone)), (at = p.at + p.ins);
        else end -= Math.min(end, gone) - p.at;
      }
      const cur = (texts[key] ??= []);
      at = Math.min(at, cur.length);
      const del = Math.min(end - Math.min(at, end), cur.length - at);
      cur.splice(at, del, ...op.insert.toWellFormed());
      done.push({ key, seq: i + 1, at, del, ins: [...op.insert].length });
      kept = { ...op, index: at, delete: del };
    }
    ops[i].kept = kept;
  });
  const want = Object.fromEntries(Object.entries(texts).map(([k, v]) => [k, v.join("")]));
  const wantKept = ops.map((o) => [o.key, o.kept]);
  for (const o of ops) delete o.kept;
  const one = await made();
  let last;
  for (const op of ops) last = await one.srv([op]);
  assert.deepEqual(last.texts, want);
  const all = await made();
  await all.srv(ops.slice(0, 100));
  const obj = s.env.LIVE.objs.get(all.sh.id);
  const exec = obj.sql.exec;
  const asked = [];
  obj.sql.exec = (q, ...b) => (asked.push(q), exec.call(obj.sql, q, ...b));
  const got = await all.srv(ops.slice(100));
  obj.sql.exec = exec;
  assert.equal(asked.filter((q) => /^SELECT .*payload.* AND k = /.test(q)).length, 3); // n's, m's and h's
  assert.equal(asked.filter((q) => /^INSERT INTO server_texts/.test(q)).length, 3);
  // and they come to the same, at once or one at a time
  assert.deepEqual(got.texts, want);
  for (const { sh } of [one, all]) {
    const kept = s.env.LIVE.objs.get(sh.id).sql.exec("SELECT k, payload FROM server_ops ORDER BY seq").toArray();
    assert.deepEqual(kept.map((r) => [r.k, JSON.parse(r.payload).textOp]), wantKept);
  }
});

test("live: server's state is everyone's, so a page that asks for its own gets none", async () => {
  const s = setup();
  for (const scope of ["viewer", "room"]) {
    const sh = await share(s, { server: { scope } }, undefined);
    const r = await call(s, `/api/shares/${sh.id}/rt/server`, { json: { t: (await session(s, sh.id)).token, op: "get" } });
    assert.equal(r.status, 403);
    assert.equal((await r.json()).error.code, "not_granted");
  }
});

test("live: shared-page sample capability respects declaration, env config, role gate, rate limit, and returns NDJSON", async () => {
  const s = setup();
  const shNoSample = await share(s, { db: {} }, undefined);
  const sh = await share(s, { sample: {} }, undefined);
  const v = await visitor(s, "Sam");

  // Without SHARE_SAMPLE_URL/KEY, session reports no sampleEnabled and rt/sample answers 503.
  const sessOff = await session(s, sh.id, { visitor: v.key });
  assert.equal(sessOff.sampleEnabled, undefined);
  assert.equal((await call(s, `/api/shares/${sh.id}/rt/sample`, { json: { t: sessOff.token, prompt: "hi" } })).status, 503);

  // Configure upstream env and mock global fetch.
  s.env.SHARE_SAMPLE_URL = "https://llm.example/v1/chat/completions";
  s.env.SHARE_SAMPLE_KEY = "sk-share-test";
  s.env.SHARE_SAMPLE_MODEL = "mock-fast";
  const origFetch = globalThis.fetch;
  let seenBody = null;
  globalThis.fetch = async (url, init) => {
    if (String(url) === s.env.SHARE_SAMPLE_URL) {
      seenBody = JSON.parse(init.body);
      return new Response(JSON.stringify({ model: "mock-fast", choices: [{ message: { content: "Hello from shared AI" } }] }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    }
    return origFetch(url, init);
  };
  try {
    // Share without sample declared is denied 403.
    const noSess = await session(s, shNoSample.id, { visitor: v.key });
    assert.equal(noSess.sampleEnabled, undefined);
    assert.equal((await call(s, `/api/shares/${shNoSample.id}/rt/sample`, { json: { t: noSess.token, prompt: "hi" } })).status, 403);

    // Anonymous viewer (level=view) is denied 403.
    const anonSess = await session(s, sh.id);
    assert.equal(anonSess.sampleEnabled, true);
    const anonRes = await call(s, `/api/shares/${sh.id}/rt/sample`, { json: { t: anonSess.token, prompt: "hi" } });
    assert.equal(anonRes.status, 403);

    // Signed-in visitor succeeds and gets NDJSON lines.
    const visSess = await session(s, sh.id, { visitor: v.key });
    assert.equal(visSess.sampleEnabled, true);
    const okRes = await call(s, `/api/shares/${sh.id}/rt/sample`, {
      ip: "203.0.113.55",
      json: { t: visSess.token, system: "Be brief", messages: [{ role: "user", content: "Say hello" }], maxTokens: 128 },
    });
    assert.equal(okRes.status, 200, await okRes.clone().text());
    assert.match(okRes.headers.get("Content-Type"), /application\/x-ndjson/);
    const lines = (await okRes.text()).trim().split("\n").map((l) => JSON.parse(l));
    assert.equal(lines[0].text, "Hello from shared AI");
    assert.equal(lines[1].end.stop, "end_turn");
    assert.equal(lines[1].end.model, "mock-fast");
    assert.equal(seenBody.model, "mock-fast");
    assert.equal(seenBody.messages[0].role, "system");
    assert.equal(seenBody.messages[1].content, "Say hello");

    // Hourly rate limit (20/hr per IP) rejects the 21st call with 429.
    for (let i = 1; i < 20; i++) {
      const r = await call(s, `/api/shares/${sh.id}/rt/sample`, { ip: "203.0.113.55", json: { t: visSess.token, prompt: "p" + i } });
      assert.equal(r.status, 200, `call ${i}`);
    }
    const over = await call(s, `/api/shares/${sh.id}/rt/sample`, { ip: "203.0.113.55", json: { t: visSess.token, prompt: "over" } });
    assert.equal(over.status, 429);
  } finally {
    globalThis.fetch = origFetch;
  }
});

// Anyone can make a share, and has its token: what the server pays for is
// held for that token as for a viewer, for one share and for all of them,
// and runs on the model the server names.
test("live: nobody spends the server's AI key past its limits, with a share's own token or from many addresses", async () => {
  const s = setup();
  Object.assign(s.env, { SHARE_SAMPLE_URL: "https://llm.example/v1/chat/completions", SHARE_SAMPLE_KEY: "sk-share-test" });
  const origFetch = globalThis.fetch;
  let asked = 0, model = "", down = false;
  globalThis.fetch = async (url, init) => {
    if (String(url) !== s.env.SHARE_SAMPLE_URL) return origFetch(url, init);
    if (down) throw new Error("connect ECONNREFUSED llm.example");
    asked++;
    model = JSON.parse(init.body).model;
    return new Response(JSON.stringify({ choices: [{ message: { content: "ok" } }] }), { status: 200 });
  };
  try {
    const sh = await share(s, { sample: {} }, undefined);
    const ask = (id, opts) => call(s, `/api/shares/${id}/rt/sample`, { ...opts, json: { prompt: "hi", model: "the-dearest", ...opts.json } });
    // the share's own token, from one address
    for (let i = 0; i < 20; i++) assert.equal((await ask(sh.id, { ip: "203.0.113.9", token: sh.token })).status, 200, `call ${i}`);
    assert.equal((await ask(sh.id, { ip: "203.0.113.9", token: sh.token })).status, 429);
    assert.equal(asked, 20);
    assert.equal(model, "gpt-4o-mini");
    // from many addresses, one share
    let ok = asked;
    for (let i = 0; i < 220; i++) if ((await ask(sh.id, { ip: `198.51.100.${i}`, token: sh.token })).status === 200) ok++;
    assert.equal(ok, 200);
    assert.equal(asked, 200);
    // a page isn't told where the server asks
    const other = await share(s, { sample: {} }, undefined);
    down = true;
    const r = await ask(other.id, { ip: "192.0.2.1", token: other.token });
    assert.equal(r.status, 502);
    assert.doesNotMatch(await r.text(), /llm\.example/);
    down = false;
    // all shares together
    await s.env.SHARES_DB.prepare("UPDATE asks SET n = 2000 WHERE n > 200").bind().run();
    assert.equal((await ask(other.id, { ip: "192.0.2.2", token: other.token })).status, 429);
  } finally {
    globalThis.fetch = origFetch;
  }
});

test("live: owner session X-Owner-Key can fetch an invite-only share's bundle for Source/Download", async () => {
  const s = setup();
  const sh = await share(s);
  await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: sh.token, json: { access: "invited" } });
  const got = await (await call(s, `/api/shares/${sh.id}/owner`, { token: sh.token })).json();
  const os = await session(s, sh.id, { code: got.code });
  assert.ok(os.ownerKey);
  assert.equal((await shareAPI(req("GET", `/api/shares/${sh.id}/bundle`), s.env, s.ctx)).status, 403);
  const ok = await shareAPI(req("GET", `/api/shares/${sh.id}/bundle`, { headers: { "X-Owner-Key": os.ownerKey } }), s.env, s.ctx);
  assert.equal(ok.status, 200);
});

test("live: server OT transforms concurrent text splices by baseSeq and endpoints filter/sort/validate", async () => {
  const s = setup();
  const caps = {
    server: {},
    endpoints: {
      openapi: "3.1.0",
      paths: {
        "/tasks": {
          get: {},
          post: {
            requestBody: {
              content: {
                "application/json": {
                  schema: {
                    type: "object",
                    required: ["title", "prio"],
                    properties: { title: { type: "string" }, prio: { type: "integer" } },
                  },
                },
              },
            },
          },
        },
      },
    },
  };
  const sh = await share(s, caps, undefined);
  const v = await visitor(s, "Ada");
  const { token: t } = await session(s, sh.id, { visitor: v.key });
  const srv = async (json) => (await call(s, `/api/shares/${sh.id}/rt/server`, { json: { t, ...json } })).json();

  const s1 = await srv({ op: "sync", ops: [{ id: "o1", kind: "text", key: "doc", textOp: { set: "Hello World" } }] });
  assert.equal(s1.seq, 1);
  // Concurrent edits both at baseSeq 1
  await srv({ op: "sync", ops: [{ id: "o2", kind: "text", key: "doc", textOp: { index: 6, delete: 0, insert: "Kind ", baseSeq: 1 } }] });
  const s3 = await srv({ op: "sync", ops: [{ id: "o3", kind: "text", key: "doc", textOp: { index: 11, delete: 0, insert: "!", baseSeq: 1 } }] });
  assert.equal(s3.texts.doc, "Hello Kind World!");

  // OpenAPI requestBody schema validation + query filter/sort/limit
  const ep = async (body) => (await call(s, `/api/shares/${sh.id}/rt/endpoints`, { json: { t, ...body } })).json();
  const badMissing = await ep({ method: "POST", path: "/tasks", body: { title: "Missing prio" } });
  assert.equal(badMissing.status, 400);
  const badType = await ep({ method: "POST", path: "/tasks", body: { title: "Bad prio", prio: "high" } });
  assert.equal(badType.status, 400);

  await ep({ method: "POST", path: "/tasks", body: { title: "A", status: "open", prio: 1 } });
  await ep({ method: "POST", path: "/tasks", body: { title: "B", status: "done", prio: 3 } });
  await ep({ method: "POST", path: "/tasks", body: { title: "C", status: "open", prio: 2 } });

  const filtered = await ep({ method: "GET", path: "/tasks", query: { status: "open", _sort: "-prio", _limit: "1" } });
  assert.equal(filtered.status, 200);
  assert.equal(filtered.body.total, 2);
  assert.equal(filtered.body.items.length, 1);
  assert.equal(filtered.body.items[0].title, "C");
});

test("live: who has access is told to those who were given it, and who only asked to nobody", async () => {
  const s = setup();
  const sh = await share(s);
  const access = async (json) => {
    const r = await call(s, `/api/shares/${sh.id}/access`, { method: "PATCH", token: sh.token, json });
    assert.equal(r.status, 200, await r.clone().text());
  };
  const ann = await visitor(s, "Ann Invited"), dan = await visitor(s, "Dan Stranger");
  const bob = await signIn(s, "bob.secret@example.com", { name: "Bob Signed" });
  await access({ access: "invited", inviteVisitor: ann.id, inviteRole: "view" });
  await access({ inviteEmail: "bob.secret@example.com", inviteRole: "interact" });
  await access({ inviteEmail: "never.came@example.com", inviteRole: "interact" });
  for (const name of ["Eve Asked", "Fay Denied"]) {
    const v = await visitor(s, name);
    assert.equal((await call(s, `/api/shares/${sh.id}/requests`, { json: { visitor: v.key, note: "let me in" } })).status, 201);
  }
  s.env.SHARES_DB.raw.prepare("UPDATE share_requests SET status = 'denied' WHERE name = 'Fay Denied'").run();
  // the link is opened to all again: those who asked are still on record
  await access({ access: "anyone" });

  const search = async (token, more = {}) => {
    const r = await call(s, `/api/shares/${sh.id}/rt/search`, { json: { t: token, query: "", ...more } });
    assert.equal(r.status, 200);
    const text = await r.text();
    for (const x of ["example.com", "***", "Asked", "Denied"]) assert.equal(text.includes(x), false, x);
    return JSON.parse(text).users.map((u) => u.name);
  };
  const as = async (body) => (await session(s, sh.id, body)).token;
  assert.deepEqual(await search(await as({ visitor: ann.key })), ["Ann Invited", "Bob Signed"]);
  assert.deepEqual(await search(await as({ visitor: ann.key }), { query: "signed", familiar: true }), ["Bob Signed"]);
  assert.deepEqual(await search(await as({ visitor: bob.key })), ["Ann Invited", "Bob Signed"]);
  assert.deepEqual(await search(await as({ visitor: dan.key })), ["Dan Stranger"]);
  assert.deepEqual(await search(await as({})), []);
  // the owner's agent sees who the owner let in
  const agent = await call(s, `/api/shares/${sh.id}/rt/search`, { token: sh.token, json: { query: "" } });
  assert.deepEqual((await agent.json()).users.map((u) => u.name), ["Ann Invited", "Bob Signed"]);
});
