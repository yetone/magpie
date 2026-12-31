// Live shared artifacts (docs/subsystems/artifacts.md, "Live sharing"): a
// shared page that declares db, room or user keeps its data and its room here,
// so everyone with the link sees the same rows and each other.
//
// Who is viewing:
//   - nobody signed in: reads the page's data where its rules let a
//     viewer (level view), and isn't in the room;
//   - a visitor, signed in by name alone (POST /api/visitors, which
//     answers a key the link's page keeps in its own storage): level
//     interact, guest, in the room;
//   - a visitor signed in by an emailed code (POST /api/visitors/email,
//     then /api/visitors/email/verify): level interact, not a guest, and
//     the same id on every device. An account's sign-ins are its
//     identities (provider, subject): "email" and a hash of the address
//     now, another provider later beside it on the same account. The
//     address itself is never kept, and never reaches a page;
//   - the owner, the magpie user who shared it: magpie asks for a
//     one-time code with the share's token (POST /api/shares/<id>/owner)
//     and opens the link with #owner=<code>; the link's page trades it
//     for an owner key it keeps. The owner's id is the one magpie names
//     its viewer by, so the data/users/<id>/ magpie's own page wrote are
//     still theirs here.
//
// The link's page (shares.js, page) asks POST /api/shares/<id>/session
// with what it keeps, and hands the frame what it answers: the API, a
// token signed with LIVE_KEY good for TOKEN_TTL, the viewer and the
// capabilities. The frame's runtime calls the API with the token:
//   - POST <api>/db, the store's calls, as magpie's own page API answers
//     them (livedb.js); the share's token as Bearer is the agent
//   - POST <api>/profiles, the names of ids, where the page declares
//     user with the profile scope
//   - GET <api>/live?t=<token>, a WebSocket: the room, and which
//     documents changed
// GET /api/shares/<id>/data, with the share's token, is {held, docs}: every
// document, for magpie to take back when the page stops being shared, and
// whether the page's data was ever seeded here (held: false is nothing to
// take back).
//
// Each share has a Durable Object (ShareLive, by the share's id) that
// keeps its documents in its own SQLite and holds its sockets, hibernating
// between messages; who is in which room, and their presence, is kept in
// its tables, since a socket's attachment holds 2 KB.
//
// The room is the room capability's (contract 0.2.99): a peer is one
// open page; emit and presence go to everyone in the room; topics are
// the owner's (level admin) unless the declaration opens one to
// interact; presence is anyone's who is in. Messages from the client:
//   {t: "join", room, ref}       room "" is the lobby; "~" is the link
//                                page's bar, who else has it open: its
//                                presence is the viewer's name, set here,
//                                and nothing is sent in it
//   {t: "leave", room}
//   {t: "emit", room, topic, data}
//   {t: "presence", room, patch}
// and from here:
//   {t: "hi", sid}               the socket's peer label
//   {t: "joined", ref, room, peers}
//   {t: "peer", room, peer}      joined, or their presence changed
//   {t: "gone", room, peer}
//   {t: "msg", room, topic, data, from}
//   {t: "changed", paths}        documents this viewer can read
//   {t: "version", n}            a new version: every view reloads
//   {t: "comments", on}          the owner asked for comments, or stopped them
//   {t: "error", ref?, code, message}
//
// Comments (POST <api>/comments) are the link's page's own, and never the
// frame's: whoever wrote the shared page wrote its scripts, and those hold
// the session's token. The session answers a second token for comments
// (commentToken, the claim c), which the link's page keeps to itself. A
// call without that claim is refused, one from another origin too, and only
// a socket opened with it hears what is written:
//   {t: "comments", thread}         a new one
//   {t: "comments", id, reply}      a reply in thread id
//   {t: "comments", id, resolved}
//   {t: "comments", gone}           a thread's id, or a reply's
//   {t: "comments", purged}         everything by that viewer's id

import { LEVEL, CLOSED, parseRules, canRead, Store } from "./livedb.js";
import { madeOnce, callerOf } from "./groups.js";
import { json, refuse, sha256, randomToken, same, held, schema, capsOf, SITE, PAGES, CONTENT } from "./shares.js";

export const TOKEN_TTL = 12 * 36e5;
const CODE_TTL = 10 * 6e4;
const MAX_NAME = 40;
export const MAIL_TTL = 10 * 6e4; // an emailed code's life
export const MAIL_TRIES = 5; // tries one code takes
const MAIL_ASKS = 5; // codes one address is sent an hour
const MAIL_FROM = { email: "noreply@usemagpie.ai", name: "magpie" };
const MAX_MESSAGE = 64 << 10;
const MAX_DATA = 4096; // an emit's data, and a merged presence, in bytes
const MAX_DEPTH = 8;
const MAX_ROOMS = 16; // named rooms a page is in, the lobby besides
const MAX_PEERS = 200; // in one room
const RATE = 40, BURST = 80; // emits and presence a second, a page's
const TOPIC = /^[a-z][a-z0-9_.-]{0,47}$/;
const ROOM = /^[a-z0-9][a-z0-9_.-]{0,47}$/;
const BAR = "~";
const MAX_SOCKETS = 1000; // a share's open pages
const MAX_VIEWER_SOCKETS = 20; // one signed-in viewer's
// one address's (a /64 for IPv6), signed in or not: a viewer with no
// name has no id to count by, so without it one machine could fill a
// share's MAX_SOCKETS and keep everyone else out
const MAX_PLACE_SOCKETS = 50;
const CORS = { "Access-Control-Allow-Origin": "*", "Cache-Control": "no-store" };

const LIVE_SCHEMA = [
  "CREATE TABLE IF NOT EXISTS visitors (id TEXT PRIMARY KEY, key TEXT NOT NULL UNIQUE, name TEXT NOT NULL, created INTEGER NOT NULL)",
  "CREATE TABLE IF NOT EXISTS owners (share TEXT NOT NULL, key TEXT NOT NULL, created INTEGER NOT NULL, PRIMARY KEY (share, key))",
  "CREATE TABLE IF NOT EXISTS codes (code TEXT PRIMARY KEY, share TEXT NOT NULL, exp INTEGER NOT NULL)",
  // an account's sign-ins: provider ("email"; "github", "wechat" later)
  // and its subject there (for email, a hash of the address), so one
  // account can have several
  "CREATE TABLE IF NOT EXISTS identities (provider TEXT NOT NULL, subject TEXT NOT NULL, visitor TEXT NOT NULL, created INTEGER NOT NULL, PRIMARY KEY (provider, subject))",
  "CREATE INDEX IF NOT EXISTS identities_visitor ON identities (visitor)",
  // a signed-in account's keys, one a device (a name-only visitor has
  // the one in visitors)
  "CREATE TABLE IF NOT EXISTS visitor_keys (key TEXT PRIMARY KEY, visitor TEXT NOT NULL, created INTEGER NOT NULL)",
  // an emailed code, by its challenge: the code's HMAC, never the code,
  // and how many tries it has had
  "CREATE TABLE IF NOT EXISTS mailcodes (id TEXT PRIMARY KEY, subject TEXT NOT NULL, code TEXT NOT NULL, exp INTEGER NOT NULL, tries INTEGER NOT NULL DEFAULT 0)",
  // fine-grained per-share ACL entries (visitor id or hashed email subject)
  "CREATE TABLE IF NOT EXISTS share_acl (share TEXT NOT NULL, subject TEXT NOT NULL, role TEXT NOT NULL, label TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL, PRIMARY KEY (share, subject))",
  // visitor access requests on invite-only shares
  "CREATE TABLE IF NOT EXISTS share_requests (id TEXT PRIMARY KEY, share TEXT NOT NULL, visitor TEXT NOT NULL, name TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'pending', created INTEGER NOT NULL)",
  "CREATE INDEX IF NOT EXISTS share_requests_share ON share_requests (share)",
  // one-time or bounded-use invite links carrying a specific role
  "CREATE TABLE IF NOT EXISTS share_links (id TEXT PRIMARY KEY, share TEXT NOT NULL, token TEXT NOT NULL UNIQUE, role TEXT NOT NULL, max_uses INTEGER NOT NULL DEFAULT 1, uses INTEGER NOT NULL DEFAULT 0, exp INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL)",
  "CREATE INDEX IF NOT EXISTS share_links_share ON share_links (share)",
];

const SHARE_ROLES = {
  view:     { level: "view",     canComment: false, canEdit: false, canManageAccess: false },
  comment:  { level: "view",     canComment: true,  canEdit: false, canManageAccess: false },
  interact: { level: "interact", canComment: true,  canEdit: false, canManageAccess: false },
  edit:     { level: "admin",    canComment: true,  canEdit: true,  canManageAccess: false },
  admin:    { level: "admin",    canComment: true,  canEdit: true,  canManageAccess: true },
  owner:    { level: "owner",    canComment: true,  canEdit: true,  canManageAccess: true },
};
const VALID_ROLES = ["view", "comment", "interact", "edit", "admin"];
const MAX_REQUESTS = 500; // access requests a share keeps
const MAX_COMMENTS = 1000; // comments a share holds, replies among them
const MAX_BY = 200; // of them, one visitor's
const MAX_COMMENT = 2000; // characters in one
const MAX_LABEL = 80, MAX_QUOTE = 512; // characters, of the spot it is on
const MAX_ANCHOR = 1024; // bytes, an element's path
// what server keeps for a share, as magpie does on the user's computer
// (internal/artifact/server_sync.go): state, texts and files together, one
// text, and the journal's newest
const MAX_SERVER_BYTES = 8 << 20;
const MAX_SERVER_TEXT = 256 << 10;
const MAX_SERVER_OPS = 1000; // in a call
const MAX_JOURNAL = 5000;
const MAX_JOURNAL_BYTES = 4 << 20;
const ROLE_RANK = { view: 1, comment: 2, interact: 3, edit: 4, admin: 5, owner: 6 };
function maxRole(a, b) { return (ROLE_RANK[a] || 0) >= (ROLE_RANK[b] || 0) ? a : b; }
const made = new WeakSet();
const liveSchema = (db) => madeOnce(made, db, async () => {
  await schema(db);
  await db.batch(LIVE_SCHEMA.map((s) => db.prepare(s)));
});

const enc = (s) => new TextEncoder().encode(s);

// runesOn is where in s, from at on, n code points end, and how many of
// them there were: fewer at its end.
function runesOn(s, at, n) {
  let i = 0;
  for (; i < n && at < s.length; i++) at += s.codePointAt(at) > 0xffff ? 2 : 1;
  return { at, n: i };
}

// spliceOf is a journaled text op as the ones after it are moved by it:
// where it is, what it takes out and how many code points it puts in. One
// that sets the whole text moves none.
function spliceOf(seq, op) {
  if (!op || typeof op.set === "string") return [];
  return [{ seq, idx: Math.max(0, op.index | 0), del: Math.max(0, op.delete | 0), ins: [...String(op.insert || "")].length }];
}
function b64u(bytes) {
  let s = "";
  for (const b of bytes) s += String.fromCharCode(b);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}
function unb64u(s) {
  const bin = atob(s.replace(/-/g, "+").replace(/_/g, "/"));
  return Uint8Array.from(bin, (c) => c.charCodeAt(0));
}
function viewerID() {
  const a = "abcdefghijklmnopqrstuvwxyz234567";
  return [...crypto.getRandomValues(new Uint8Array(16))].map((b) => a[b & 31]).join("");
}

// the key is kept once imported, never its import while it runs (madeOnce)
const keys = new Map();
async function hmac(env) {
  if (!env.LIVE_KEY) throw new Error("LIVE_KEY isn't set");
  let k = keys.get(env.LIVE_KEY);
  if (!k) {
    k = await crypto.subtle.importKey("raw", enc(env.LIVE_KEY), { name: "HMAC", hash: "SHA-256" }, false, ["sign", "verify"]);
    keys.set(env.LIVE_KEY, k);
  }
  return k;
}

// mint signs a viewer's claims: s the share, v their id ("" for nobody
// signed in), n their name, l their level, g guest, a the agent, e when
// it ends, c for the link's page's own token, which comments take
export async function mint(env, claims) {
  const body = b64u(enc(JSON.stringify(claims)));
  const sig = await crypto.subtle.sign("HMAC", await hmac(env), enc(body));
  return body + "." + b64u(new Uint8Array(sig));
}

// claimsOf is a token's claims when it is ours, for share, and not over
export async function claimsOf(env, token, share, now = Date.now()) {
  if (typeof token !== "string") return null;
  const dot = token.indexOf(".");
  if (dot < 1 || token.length > 2048) return null;
  try {
    const body = token.slice(0, dot);
    const ok = await crypto.subtle.verify("HMAC", await hmac(env), unb64u(token.slice(dot + 1)), enc(body));
    if (!ok) return null;
    const c = JSON.parse(new TextDecoder().decode(unb64u(body)));
    return c && c.s === share && c.e > now ? c : null;
  } catch {
    return null;
  }
}

// contentKey is the part of an invited share's content address that only
// a session says (shares.js content): it opens this version, until the
// share's access is tightened. A token's signed part is base64url, with no
// colon, so neither is ever good as the other.
async function contentKey(env, id, row) {
  const sig = await crypto.subtle.sign("HMAC", await hmac(env), enc(`content:${id}:${row.version}:${row.epoch || 0}`));
  return b64u(new Uint8Array(sig)).slice(0, 32);
}
// opens reports whether key opens the share's content; nothing does where
// the site has no key to sign with
export async function opens(env, id, row, key) {
  return !!env.LIVE_KEY && !!key && same(key, await contentKey(env, id, row));
}

// HIDDEN is every character that is drawn as nothing or turns what is
// around it, and first, kept in $1, those that change how the character
// before them is drawn: a joiner after a letter of a script that joins them,
// or between two emoji; the one that asks for an emoji's look; Mongolian's
// own; and the letters in the flags of England, Scotland and Wales. A tag
// character or a variation selector carries a letter no one sees, and the
// owner's agent would read it. (Shown, internal/artifact/visitors.go.)
const HIDDEN = new RegExp(
  "((?<=[\\u0600-\\u109f\\u1780-\\u18af])(?<!\\p{DI})[\\u200c\\u200d]|(?<=[E]\\ufe0f?)\\u200d(?=[E])|(?<=[E#*0-9©®‼⁉™ℹ〰〽㊗㊙])[\\ufe0e\\ufe0f]|(?<=[\\u1820-\\u18aa])[\\u180b-\\u180f]|(?<=\\u{1f3f4})(?:eng|sct|wls))|(?![\\n\\t])\\p{Cc}|\\p{Co}|[\\ufff9-\\ufffb]|\\p{DI}"
    .replace(/\[E/g, "[\\u2190-\\u2bff\\u{1f000}-\\u{1ffff}")
    .replace(/eng|sct|wls/g, (r) => [..."gb" + r + "\x7f"].map((c) => String.fromCodePoint(0xe0000 + c.charCodeAt(0))).join("")),
  "gu",
);
const shown = (s) => s.replace(HIDDEN, "$1");

function cleanName(s) {
  if (typeof s !== "string") return "";
  // no control, format or private-use characters, and a name's length
  return shown(s).replace(/[\p{Cf}\p{Zl}\p{Zp}]/gu, "").replace(/\s+/g, " ").trim().slice(0, MAX_NAME);
}

// cleanText is a comment as it is kept: plain text, with its lines, and
// nothing that hides or turns around what is read
const cleanText = (s) => typeof s === "string" ? cut(shown(s.replace(/\r\n?/g, "\n")).trim(), MAX_COMMENT) : "";
// cut is s's first n characters, never half of a surrogate pair
const cut = (s, n) => s.slice(0, n).replace(/[\ud800-\udbff]$/, "");
const cleanLine = (s, n) => cut(cleanText(s).replace(/\s+/g, " "), n);

// spotOf is where on the page a new thread is: the element's path and a
// point in it, or an area, with a few words that name it; null for the page
// as a whole, and undefined for one that isn't a spot
function spotOf(b) {
  const a = b.anchor;
  if (a == null) return null;
  if (typeof a !== "object" || typeof a.path !== "string" || !a.path || /[\p{Cc}\p{Cf}]/u.test(a.path) || enc(a.path).length > MAX_ANCHOR) return undefined;
  const at = { path: a.path };
  for (const k of ["x", "y", "w", "h"]) {
    if (a[k] == null && (k === "w" || k === "h")) continue;
    if (typeof a[k] !== "number" || !(a[k] >= 0 && a[k] <= 1)) return undefined;
    at[k] = a[k];
  }
  return { anchor: at, label: cleanLine(b.label, MAX_LABEL), quote: cleanLine(b.quote, MAX_QUOTE) };
}

const bearer = (req) => (req.headers.get("Authorization") || "").match(/^Bearer\s+(\S+)$/)?.[1] || "";

// visitorOf is the visitor a key is: a name-only visitor's own key, or
// one of a signed-in account's device keys; signed when the account has
// an identity (it isn't a guest)
async function visitorOf(db, key) {
  if (!key) return null;
  const h = await sha256(key);
  return db
    .prepare(
      "SELECT v.id, v.name, EXISTS (SELECT 1 FROM identities i WHERE i.visitor = v.id) AS signed FROM visitors v WHERE v.key = ?1 OR v.id = (SELECT visitor FROM visitor_keys WHERE key = ?1)",
    )
    .bind(h)
    .first();
}

// addressOf is an email address as it is compared, or "" for one that
// isn't one
function addressOf(s) {
  if (typeof s !== "string") return "";
  const a = s.trim().toLowerCase();
  return a.length <= 254 && /^[^\s@"<>()\[\],;:\\]{1,64}@[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+$/.test(a) ? a : "";
}
// an address's subject: what is kept of it, a hash
const subjectOf = (address) => sha256("magpie-email:" + address);
async function codeMAC(env, challenge, code) {
  return b64u(new Uint8Array(await crypto.subtle.sign("HMAC", await hmac(env), enc("mailcode:" + challenge + ":" + code))));
}
function sixDigits() {
  // 0..999999 without a bias: 4,294,000,000 is the last multiple of a
  // million a Uint32 reaches
  for (;;) {
    const n = crypto.getRandomValues(new Uint32Array(1))[0];
    if (n < 4294000000) return String(n % 1e6).padStart(6, "0");
  }
}

// the mail with a code, in the viewer's language
const MAIL = {
  en: ["Your magpie sign-in code: %s", "Your code to sign in on magpieusercontent.com is %s.", "It works for 10 minutes. If you didn't ask for it, you can ignore this email."],
  zh: ["你的 magpie 登录验证码：%s", "你在 magpieusercontent.com 登录的验证码是 %s。", "10 分钟内有效。如果不是你本人操作，忽略这封邮件即可。"],
  "zh-tw": ["你的 magpie 登入驗證碼：%s", "你在 magpieusercontent.com 登入的驗證碼是 %s。", "10 分鐘內有效。如果不是你本人操作，忽略這封郵件即可。"],
  ja: ["magpie のサインインコード：%s", "magpieusercontent.com にサインインするコードは %s です。", "10 分間有効です。心当たりがなければ、このメールは無視してください。"],
  de: ["Dein magpie-Anmeldecode: %s", "Dein Code für die Anmeldung auf magpieusercontent.com ist %s.", "Er gilt 10 Minuten. Wenn du ihn nicht angefordert hast, ignoriere diese E-Mail einfach."],
};
function mailLang(lang) {
  const l = typeof lang === "string" ? lang.toLowerCase() : "";
  if (/^zh-(tw|hk|mo|hant)/.test(l)) return "zh-tw";
  return MAIL[l.split("-")[0]] ? l.split("-")[0] : "en";
}
function mailOf(to, code, lang) {
  const [subject, line, note] = MAIL[mailLang(lang)].map((t) => t.replace("%s", code));
  return {
    to,
    from: MAIL_FROM,
    subject,
    text: line + "\n\n" + note + "\n",
    html: `<p>${line.replace(code, `<b style="font-size:20px;letter-spacing:2px">${code}</b>`)}</p><p style="color:#6e6e73">${note}</p>`,
  };
}

async function bodyOf(req, max = 1 << 20) {
  const text = await req.text();
  if (text.length > max) return null;
  try {
    return JSON.parse(text || "{}");
  } catch {
    return null;
  }
}

function cors(res) {
  const h = new Headers(res.headers);
  for (const [k, v] of Object.entries(CORS)) h.set(k, v);
  return new Response(res.body, { status: res.status, headers: h, webSocket: res.webSocket });
}
const rtError = (status, code, message) => cors(json({ error: { code, message } }, status));


// AI requests an hour that shared pages may make on this server's key: from
// one caller, on one share, and on all of them
const SAMPLE_RATE = 20;
const SAMPLE_SHARE_RATE = 200;
const SAMPLE_ALL_RATE = 2000;

// live answers whether a share with these capabilities has anything here
// (user too: a page that asks who is viewing needs the session the link
// page signs in)
export const live = (caps) => !!(caps && (caps.db || caps.room || caps.user || caps.endpoints || caps.server || caps.sample || caps.reads));

// commented answers whether a share's link takes comments. Its owner says
// so (the comments a version or PATCH /access carries), and a link made
// without a word takes none. One from before the switch has no answer in
// its row: it showed the Comments button when it was live or invited, and
// keeps it; a plain page's link never did, so what it takes is nothing.
export const commented = (row) => (row.comments == null ? live(capsOf(row)) || row.access === "invited" : !!row.comments);

function stub(env, id) {
  return env.LIVE.get(env.LIVE.idFromName(id));
}

// toLive is a request to the share's object at path, as viewer, with caps
// placeOf is who a socket comes from, for counting: a hash of the
// address Cloudflare saw, an IPv6 one by its /64 (one machine holds a
// whole /64), "" when there is none
export async function placeOf(req) {
  const from = callerOf(req);
  return from && (await sha256("magpie-live:" + from)).slice(0, 24);
}

function toLive(env, id, path, { viewer, caps, body, headers = {}, method = "POST" } = {}) {
  const h = new Headers(headers);
  // a header carries Latin-1 only, and a name or a rule may hold any text
  if (viewer) h.set("X-Live-Viewer", encodeURIComponent(JSON.stringify(viewer)));
  if (caps) h.set("X-Live-Caps", encodeURIComponent(JSON.stringify(caps)));
  return stub(env, id).fetch(new Request("https://live/" + path, { method, headers: h, body }));
}

// SeedError is data the share's object refused
export class SeedError extends Error {}

// seed, version and drop are what shares.js tells a share's object
export async function seed(env, id, caps, docs) {
  if (!env.LIVE) return;
  const r = await toLive(env, id, "seed", { caps, body: JSON.stringify(docs) });
  if (!r.ok) throw new SeedError((await r.json().catch(() => ({})))?.error?.message || "the data wasn't taken");
}
export async function version(env, id, n, caps) {
  if (!env.LIVE) return;
  await toLive(env, id, "version", { caps, body: JSON.stringify({ n }) });
}
// restrict closes every open page: each opens again with what its viewer
// may still see
async function restrict(env, id) {
  if (!env.LIVE) return;
  await toLive(env, id, "restrict", {});
}
// commenting tells every open page that comments are on, or were stopped
async function commenting(env, id, on) {
  if (!env.LIVE) return;
  await toLive(env, id, "commenting", { body: JSON.stringify({ on }) });
}
// sealed stops a link's comments just before it is taken down, so none is
// written after its owner copied them. seq is what they were told with the
// copy; false says something was written since.
export async function sealed(env, id, seq) {
  if (!env.LIVE) return true;
  return (await toLive(env, id, "seal", { body: JSON.stringify({ seq }) })).ok;
}
export async function drop(env, id) {
  if (!env.LIVE) return;
  await toLive(env, id, "drop", {});
  // the owners' keys and codes go with the share (the tables are there
  // once a link page has been opened)
  const db = env.SHARES_DB;
  if (db)
    await db
      .batch([
        db.prepare("DELETE FROM owners WHERE share = ?1").bind(id),
        db.prepare("DELETE FROM codes WHERE share = ?1").bind(id),
        db.prepare("DELETE FROM share_acl WHERE share = ?1").bind(id),
        db.prepare("DELETE FROM share_requests WHERE share = ?1").bind(id),
        db.prepare("DELETE FROM share_links WHERE share = ?1").bind(id),
      ])
      .catch(() => {});
}

async function shareRow(db, id) {
  return db.prepare("SELECT token, title, version, caps, owner_id, owner_name, access, default_role, epoch, comments, artifact_version, pages FROM shares WHERE id = ?1").bind(id).first();
}
// ownerOf is the id a share's owner has on it: one is made the first time
// they open or answer it
async function ownerOf(db, id, row) {
  if (row.owner_id) return row.owner_id;
  const oid = viewerID();
  await db.prepare("UPDATE shares SET owner_id = ?1 WHERE id = ?2 AND owner_id IS NULL").bind(oid, id).run();
  return (await shareRow(db, id))?.owner_id || oid;
}
// tighter is the write that ends what a share's sessions were given: the
// tokens and the content addresses out there are of an epoch before. It
// goes in one batch with the change it is for, so no session opened
// between the two is of the new epoch and the old access.
const tighter = (db, id) => db.prepare("UPDATE shares SET epoch = epoch + 1 WHERE id = ?1").bind(id);
// aclSet gives a subject a role, in place of the one it had: only the
// owner's own word lowers one, and an invite link opened or a request
// approved passes the higher of the two
function aclSet(db, id, subject, role, label, now) {
  return db
    .prepare("INSERT INTO share_acl (share, subject, role, label, created) VALUES (?1, ?2, ?3, ?4, ?5) ON CONFLICT (share, subject) DO UPDATE SET role = excluded.role")
    .bind(id, subject, role, label, now);
}
const aclRole = async (db, id, subject) => (await db.prepare("SELECT role FROM share_acl WHERE share = ?1 AND subject = ?2").bind(id, subject).first())?.role || "";
async function isShareToken(env, row, token) {
  if (!token) return false;
  if (env.SHARE_ADMIN && same(token, env.SHARE_ADMIN)) return true;
  return same(await sha256(token), row.token);
}

// isManager reports whether the caller holds the share's token or an
// owner's key (X-Owner-Key, or owner in the body). An admin by the ACL
// isn't one: who may open the page stays the owner's to say.
async function isManager(req, env, db, id, row, bodyOwner) {
  if (await isShareToken(env, row, bearer(req))) return true;
  const okKey = req.headers.get("X-Owner-Key") || bodyOwner || "";
  if (okKey && (await db.prepare("SELECT 1 AS y FROM owners WHERE share = ?1 AND key = ?2").bind(id, await sha256(okKey)).first())) return true;
  return false;
}

async function accessStateOf(db, id, row) {
  const acl = (await db.prepare("SELECT subject, role, label, created FROM share_acl WHERE share = ?1 ORDER BY created ASC").bind(id).all()).results || [];
  const requests = (await db.prepare("SELECT id, visitor, name, note, status, created FROM share_requests WHERE share = ?1 ORDER BY created DESC LIMIT 100").bind(id).all()).results || [];
  const links = (await db.prepare("SELECT id, role, max_uses AS maxUses, uses, exp, created FROM share_links WHERE share = ?1 ORDER BY created DESC LIMIT 50").bind(id).all()).results || [];
  return { access: row.access || "anyone", defaultRole: row.default_role || "interact", comments: commented(row), acl, requests, links };
}

// isOwner reports whether key is an owner key issued for share id.
export async function isOwner(db, id, key) {
  if (!key) return false;
  await liveSchema(db);
  return !!(await db.prepare("SELECT 1 AS y FROM owners WHERE share = ?1 AND key = ?2").bind(id, await sha256(key)).first());
}

// redeem spends one use of an invite link, and is the role it gives; ""
// is a link there isn't, one spent, or one past its time
export async function redeem(db, id, token, now) {
  await liveSchema(db);
  const got = await db
    .prepare("UPDATE share_links SET uses = uses + 1 WHERE share = ?1 AND token = ?2 AND uses < max_uses AND (exp = 0 OR exp > ?3) RETURNING role")
    .bind(id, await sha256(token), now)
    .first();
  return VALID_ROLES.includes(got?.role) ? got.role : "";
}

// api answers /api/visitors… and /api/shares/<id>/<more>, or null for
// another path
export async function api(req, env, ctx, now = Date.now()) {
  const url = new URL(req.url);
  const path = url.pathname;
  const vis = /^\/api\/visitors(\/me|\/email|\/email\/verify)?$/.test(path);
  const sm = path.match(/^\/api\/shares\/([a-z2-7]{16})\/(session|owner|data|access|links|requests(?:\/[a-z2-7]+)?|rt\/db|rt\/profiles|rt\/search|rt\/live|rt\/server|rt\/endpoints|rt\/comments|rt\/sample|rt\/reads)$/);
  if (!vis && !sm) return null;
  if (req.method === "OPTIONS")
    return new Response(null, { status: 204, headers: { ...CORS, "Access-Control-Allow-Methods": "GET, POST, PATCH, DELETE", "Access-Control-Allow-Headers": "Authorization, Content-Type, X-Owner-Key", "Access-Control-Max-Age": "86400" } });
  const db = env.SHARES_DB;
  if (!db || !env.LIVE || !env.LIVE_KEY) return refuse(503, "live sharing isn't set up here");
  await liveSchema(db);

  if (path === "/api/visitors") {
    if (req.method !== "POST") return refuse(405, "POST signs a visitor in");
    const b = await bodyOf(req, 4096);
    const name = cleanName(b?.name);
    if (!name) return refuse(400, "a visitor needs a name");
    if (await held(db, req, now, "visitors")) return refuse(429, "too many sign-ins from here this hour; try again later");
    const id = viewerID(), key = randomToken();
    await db.prepare("INSERT INTO visitors (id, key, name, created) VALUES (?1, ?2, ?3, ?4)").bind(id, await sha256(key), name, now).run();
    return json({ id, key, name }, 201);
  }
  if (path === "/api/visitors/me") {
    if (!["GET", "PATCH", "DELETE"].includes(req.method)) return refuse(405, "GET reads, PATCH renames the visitor, DELETE signs this device out");
    const row = await visitorOf(db, bearer(req));
    if (!row) return refuse(401, "no such visitor");
    const guest = !row.signed;
    if (req.method === "GET") return json({ id: row.id, name: row.name, guest });
    // a device key goes; a name-only visitor's one key is all they are,
    // and stays for the device that forgets it
    if (req.method === "DELETE") {
      await db.prepare("DELETE FROM visitor_keys WHERE key = ?1").bind(await sha256(bearer(req))).run();
      return new Response(null, { status: 204 });
    }
    const name = cleanName((await bodyOf(req, 4096))?.name);
    if (!name) return refuse(400, "a visitor needs a name");
    await db.prepare("UPDATE visitors SET name = ?1 WHERE id = ?2").bind(name, row.id).run();
    return json({ id: row.id, name, guest });
  }
  // sign-in by email: a code to the address, then the code back
  if (path === "/api/visitors/email") {
    if (req.method !== "POST") return refuse(405, "POST sends a sign-in code");
    if (!env.EMAIL) return refuse(503, "email sign-in isn't set up here");
    const b = await bodyOf(req, 4096);
    const address = addressOf(b?.email);
    if (!address) return refuse(400, "that isn't an email address");
    if (await held(db, req, now, "mailcodes", 20)) return refuse(429, "too many codes asked for from here this hour; try again later");
    const subject = await subjectOf(address);
    if (await held(db, req, now, "mailto", MAIL_ASKS, subject)) return refuse(429, "too many codes sent to that address this hour; try again later");
    const challenge = randomToken(), code = sixDigits();
    // a new code ends the address's earlier ones, so their tries don't add up
    await db.batch([
      db.prepare("DELETE FROM mailcodes WHERE exp < ?1 OR subject = ?2").bind(now, subject),
      db.prepare("INSERT INTO mailcodes (id, subject, code, exp) VALUES (?1, ?2, ?3, ?4)").bind(await sha256(challenge), subject, await codeMAC(env, challenge, code), now + MAIL_TTL),
    ]);
    try {
      await env.EMAIL.send(mailOf(address, code, b.lang));
    } catch (e) {
      await db.prepare("DELETE FROM mailcodes WHERE id = ?1").bind(await sha256(challenge)).run();
      console.error("sign-in mail:", e?.code || "", e?.message || e);
      return refuse(502, "the code couldn't be sent; try again later");
    }
    return json({ challenge, exp: now + MAIL_TTL });
  }
  if (path === "/api/visitors/email/verify") {
    if (req.method !== "POST") return refuse(405, "POST signs in with the code");
    const b = await bodyOf(req, 4096);
    if (!b || typeof b.challenge !== "string" || typeof b.code !== "string") return refuse(400, "a challenge and its code");
    if (await held(db, req, now, "mailverify", 60)) return refuse(429, "too many tries from here this hour; try again later");
    const cid = await sha256(b.challenge);
    const pending = await db.prepare("SELECT subject FROM mailcodes WHERE id = ?1 AND exp > ?2 AND tries < ?3").bind(cid, now, MAIL_TRIES).first();
    if (!pending) return refuse(400, "that code has ended; ask for a new one");
    // who it signs in, found before the code is spent: an account the
    // address has, or the name-only visitor this device is, who keeps
    // their id; else a new account, which needs a name
    const known = await db.prepare("SELECT visitor FROM identities WHERE provider = 'email' AND subject = ?1").bind(pending.subject).first();
    const guest = !known && typeof b.visitor === "string" ? await visitorOf(db, b.visitor) : null;
    const carry = guest && !guest.signed ? guest : null;
    const name = cleanName(b.name);
    // a try is counted before it is judged, so tries at once can't pass five
    const got = await db.prepare("UPDATE mailcodes SET tries = tries + 1 WHERE id = ?1 AND exp > ?2 AND tries < ?3 RETURNING code, tries").bind(cid, now, MAIL_TRIES).first();
    if (!got) return refuse(400, "that code has ended; ask for a new one");
    if (!/^[0-9]{6}$/.test(b.code.trim()) || !same(await codeMAC(env, b.challenge, b.code.trim()), got.code)) {
      if (got.tries >= MAIL_TRIES) await db.prepare("DELETE FROM mailcodes WHERE id = ?1").bind(cid).run();
      return refuse(400, got.tries >= MAIL_TRIES ? "that code has ended; ask for a new one" : "that isn't the code");
    }
    // a new account needs a name, said only once the code is right: said
    // before, a challenge without a name told anyone who had asked a
    // code for an address whether it has an account. The code is kept
    // for the try with a name.
    if (!known && !carry && !name) {
      if (got.tries >= MAIL_TRIES) await db.prepare("DELETE FROM mailcodes WHERE id = ?1").bind(cid).run();
      return refuse(400, got.tries >= MAIL_TRIES ? "that code has ended; ask for a new one" : "a visitor needs a name");
    }
    if (!(await db.prepare("DELETE FROM mailcodes WHERE id = ?1 RETURNING id").bind(cid).first())) return refuse(400, "that code has ended; ask for a new one");
    let id;
    if (known) id = known.visitor;
    else {
      id = carry ? carry.id : viewerID();
      const writes = [];
      if (!carry) writes.push(db.prepare("INSERT INTO visitors (id, key, name, created) VALUES (?1, ?2, ?3, ?4)").bind(id, await sha256(randomToken()), name, now));
      writes.push(db.prepare("INSERT INTO identities (provider, subject, visitor, created) VALUES ('email', ?1, ?2, ?3) ON CONFLICT DO NOTHING").bind(pending.subject, id, now));
      await db.batch(writes);
      // two sign-ins of one new address at once: the first made it
      id = (await db.prepare("SELECT visitor FROM identities WHERE provider = 'email' AND subject = ?1").bind(pending.subject).first())?.visitor || id;
    }
    const key = randomToken();
    await db.prepare("INSERT INTO visitor_keys (key, visitor, created) VALUES (?1, ?2, ?3)").bind(await sha256(key), id, now).run();
    const v = await db.prepare("SELECT name FROM visitors WHERE id = ?1").bind(id).first();
    return json({ id, key, name: v?.name || name, guest: false }, 201);
  }

  const [, id, what] = sm;
  const row = await shareRow(db, id);
  if (!row) return what.startsWith("rt/") ? rtError(404, "revoked", "the page isn't shared any more") : refuse(404, "no such shared page: it was taken down");
  const caps = capsOf(row);

  if (what === "owner") {
    if (req.method !== "POST") return refuse(405, "POST asks for an owner's code");
    if (!(await isShareToken(env, row, bearer(req)))) return refuse(403, "that isn't this page's token");
    const code = randomToken();
    await db.batch([
      db.prepare("DELETE FROM codes WHERE exp < ?1").bind(now),
      db.prepare("INSERT INTO codes (code, share, exp) VALUES (?1, ?2, ?3)").bind(await sha256(code), id, now + CODE_TTL),
    ]);
    // at the link its magpie holds: one released before links moved to
    // PAGES refuses any other, and SITE sends the browser on (moved)
    return json({ code, url: `${row.pages || SITE}/a/${id}#owner=${code}` });
  }

  if (what === "data") {
    if (req.method !== "GET") return refuse(405, "GET reads the page's data");
    if (!(await isShareToken(env, row, bearer(req)))) return refuse(403, "that isn't this page's token");
    return toLive(env, id, "dump", { method: "GET" });
  }

  if (what === "access") {
    if (req.method === "GET") {
      if (!(await isManager(req, env, db, id, row))) return refuse(403, "only the share's owner may inspect access");
      return json(await accessStateOf(db, id, row));
    }
    if (req.method !== "PATCH") return refuse(405, "GET reads, PATCH updates access");
    const b = (await bodyOf(req, 8192)) || {};
    if (!(await isManager(req, env, db, id, row, b.owner))) return refuse(403, "only the share's owner may change access");
    let nextAccess = row.access || "anyone";
    let nextDefault = row.default_role || "interact";
    if (b.access !== undefined) {
      if (b.access !== "anyone" && b.access !== "invited") return refuse(400, "access must be \"anyone\" or \"invited\"");
      nextAccess = b.access;
    }
    if (b.defaultRole !== undefined) {
      if (!VALID_ROLES.includes(b.defaultRole)) return refuse(400, "defaultRole must be view, comment, interact, edit, or admin");
      nextDefault = b.defaultRole;
    }
    if (b.comments !== undefined && typeof b.comments !== "boolean") return refuse(400, "comments must be true or false");
    // what is taken from anybody ends the sessions they have
    const writes = [];
    // written down with any change of access, which is what tells whether
    // a share from before the switch takes comments
    const had = commented(row);
    const say = b.comments === undefined ? null : +b.comments;
    const comments = db.prepare("UPDATE shares SET comments = COALESCE(?1, comments, ?2) WHERE id = ?3").bind(say, +had, id);
    if (say !== null || row.comments == null) writes.push(comments);
    let less = false;
    if (nextAccess !== (row.access || "anyone") || nextDefault !== (row.default_role || "interact")) {
      writes.push(db.prepare("UPDATE shares SET access = ?1, default_role = ?2 WHERE id = ?3").bind(nextAccess, nextDefault, id));
      less = (nextAccess === "invited" && row.access !== "invited") || ROLE_RANK[nextDefault] < (ROLE_RANK[row.default_role] || ROLE_RANK.interact);
      row.access = nextAccess;
      row.default_role = nextDefault;
    }
    if (b.inviteEmail || b.inviteVisitor) {
      const role = VALID_ROLES.includes(b.inviteRole) ? b.inviteRole : "interact";
      const set = async (subject, label) => {
        less ||= ROLE_RANK[role] < (ROLE_RANK[await aclRole(db, id, subject)] || 0);
        writes.push(aclSet(db, id, subject, role, label, now));
      };
      if (b.inviteEmail) {
        const addr = addressOf(b.inviteEmail);
        if (!addr) return refuse(400, "inviteEmail is not a valid email address");
        await set("email:" + (await subjectOf(addr)), addr.replace(/(^[^@]{2})[^@]*/, "$1***"));
      } else if (typeof b.inviteVisitor === "string" && b.inviteVisitor.trim()) {
        const vid = b.inviteVisitor.trim().slice(0, 64);
        await set("visitor:" + vid, vid);
      }
    }
    if (typeof b.remove === "string" && b.remove) {
      less ||= !!(await aclRole(db, id, b.remove));
      writes.push(db.prepare("DELETE FROM share_acl WHERE share = ?1 AND subject = ?2").bind(id, b.remove));
    }
    if (less) writes.push(tighter(db, id));
    if (writes.length) await db.batch(writes);
    row.comments = say ?? row.comments ?? +had;
    if (less) await restrict(env, id);
    else if (commented(row) !== had) await commenting(env, id, !had);
    return json(await accessStateOf(db, id, row));
  }

  if (what === "links") {
    if (req.method === "POST") {
      const b = (await bodyOf(req, 4096)) || {};
      if (!(await isManager(req, env, db, id, row, b.owner))) return refuse(403, "only the share's owner may create invite links");
      const role = VALID_ROLES.includes(b.role) ? b.role : "interact";
      const maxUses = Math.min(1000, Math.max(1, Number(b.maxUses) || 1));
      const ttlMs = Number(b.ttlMs) > 0 ? Math.min(30 * 864e5, Number(b.ttlMs)) : 0;
      const exp = ttlMs ? now + ttlMs : 0;
      const lid = viewerID(), tok = randomToken();
      await db
        .prepare("INSERT INTO share_links (id, share, token, role, max_uses, uses, exp, created) VALUES (?1, ?2, ?3, ?4, ?5, 0, ?6, ?7)")
        .bind(lid, id, await sha256(tok), role, maxUses, exp, now)
        .run();
      return json({ id: lid, token: tok, url: `${PAGES}/a/${id}#invite=${tok}`, role, maxUses, uses: 0, exp }, 201);
    }
    if (req.method === "DELETE") {
      const b = (await bodyOf(req, 4096)) || {};
      if (!(await isManager(req, env, db, id, row, b.owner))) return refuse(403, "only the share's owner may revoke invite links");
      if (typeof b.id === "string" && b.id) {
        // someone with no name who opened it has only their session, which
        // ends with the link; a visitor is in the ACL, and stays
        const gone = await db.prepare("DELETE FROM share_links WHERE share = ?1 AND id = ?2 RETURNING uses").bind(id, b.id).first();
        if (gone?.uses) {
          await tighter(db, id).run();
          await restrict(env, id);
        }
      }
      return json({ deleted: true });
    }
    return refuse(405, "POST creates an invite link, DELETE revokes one");
  }

  if (what === "requests" || what.startsWith("requests/")) {
    if (req.method !== "POST") return refuse(405, "POST");
    const b = (await bodyOf(req, 4096)) || {};
    if (what === "requests") {
      const vis = typeof b.visitor === "string" ? await visitorOf(db, b.visitor) : null;
      if (!vis) return refuse(401, "sign in first to request access");
      if (await held(db, req, now, "requests", 20)) return refuse(429, "too many requests from here this hour; try again later");
      const rid = viewerID();
      const note = typeof b.note === "string" ? b.note.trim().slice(0, 300) : "";
      // a visitor has one request at a share, the last they made, and a
      // share keeps the newest
      await db.batch([
        db.prepare("DELETE FROM share_requests WHERE share = ?1 AND visitor = ?2").bind(id, vis.id),
        db.prepare("INSERT INTO share_requests (id, share, visitor, name, note, status, created) VALUES (?1, ?2, ?3, ?4, ?5, 'pending', ?6)").bind(rid, id, vis.id, vis.name || "", note, now),
        db.prepare("DELETE FROM share_requests WHERE share = ?1 AND id NOT IN (SELECT id FROM share_requests WHERE share = ?1 ORDER BY (status = 'pending') DESC, created DESC LIMIT ?2)").bind(id, MAX_REQUESTS),
      ]);
      return json({ id: rid, status: "pending" }, 201);
    }
    // Owner approves or denies a pending request
    const rid = what.slice("requests/".length);
    if (!(await isManager(req, env, db, id, row, b.owner))) return refuse(403, "only the share's owner may decide access requests");
    const reqRow = await db.prepare("SELECT id, visitor, name FROM share_requests WHERE id = ?1 AND share = ?2").bind(rid, id).first();
    if (!reqRow) return refuse(404, "no such access request");
    const decision = b.decision === "approve" ? "approved" : "denied";
    await db.prepare("UPDATE share_requests SET status = ?1 WHERE id = ?2").bind(decision, rid).run();
    if (decision === "approved") {
      // a request is for more than they have: approving it takes nothing
      const subject = "visitor:" + reqRow.visitor;
      const role = maxRole(VALID_ROLES.includes(b.role) ? b.role : row.default_role || "interact", await aclRole(db, id, subject));
      await aclSet(db, id, subject, role, reqRow.name || reqRow.visitor, now).run();
    }
    return json({ id: rid, status: decision });
  }

  if (what === "session") {
    if (req.method !== "POST") return refuse(405, "POST opens a session");
    const b = (await bodyOf(req, 4096)) || {};
    let owner = false, ownerKey;
    if (await isShareToken(env, row, bearer(req))) owner = true;
    if (!owner && typeof b.code === "string" && b.code) {
      const c = await db.prepare("DELETE FROM codes WHERE code = ?1 AND share = ?2 RETURNING exp").bind(await sha256(b.code), id).first();
      if (c && c.exp > now) {
        ownerKey = randomToken();
        await db.prepare("INSERT INTO owners (share, key, created) VALUES (?1, ?2, ?3)").bind(id, await sha256(ownerKey), now).run();
        owner = true;
      }
    }
    if (!owner && typeof b.owner === "string" && b.owner)
      owner = !!(await db.prepare("SELECT 1 AS y FROM owners WHERE share = ?1 AND key = ?2").bind(id, await sha256(b.owner)).first());
    const visitor = typeof b.visitor === "string" ? await visitorOf(db, b.visitor) : null;

    // Evaluate fine-grained ACL & one-time invite link redemption
    let inviteRole = "";
    if (!owner && typeof b.invite === "string" && b.invite) {
      inviteRole = await redeem(db, id, b.invite, now);
      if (inviteRole && visitor) {
        const subject = "visitor:" + visitor.id;
        inviteRole = maxRole(inviteRole, await aclRole(db, id, subject));
        await aclSet(db, id, subject, inviteRole, visitor.name || visitor.id, now).run();
      }
    }
    let role = inviteRole;
    if (!owner && visitor) {
      const own = await aclRole(db, id, "visitor:" + visitor.id);
      if (VALID_ROLES.includes(own)) role = maxRole(role, own);
      const idents = (await db.prepare("SELECT provider, subject FROM identities WHERE visitor = ?1").bind(visitor.id).all()).results || [];
      for (const ident of idents) {
        const theirs = await aclRole(db, id, ident.provider + ":" + ident.subject);
        if (VALID_ROLES.includes(theirs)) role = maxRole(role, theirs);
      }
    }

    const accessMode = row.access || "anyone";
    if (!owner && accessMode === "invited" && !role) {
      return json({ error: "access_required", canRequest: true, signedIn: !!visitor, access: accessMode }, 403);
    }

    let viewer, effRole, perms;
    if (owner) {
      const oid = await ownerOf(db, id, row);
      const name = visitor?.name || row.owner_name || "";
      if (visitor && visitor.name !== row.owner_name) await db.prepare("UPDATE shares SET owner_name = ?1 WHERE id = ?2").bind(visitor.name, id).run();
      effRole = "owner";
      perms = { canComment: true, canEdit: true, canManageAccess: true };
      viewer = { id: oid, name, level: "owner", guest: false, owner: true };
    } else if (visitor) {
      effRole = role || (VALID_ROLES.includes(row.default_role) ? row.default_role : "interact");
      const spec = SHARE_ROLES[effRole] || SHARE_ROLES.interact;
      perms = { canComment: spec.canComment, canEdit: spec.canEdit, canManageAccess: spec.canManageAccess };
      viewer = { id: visitor.id, name: visitor.name, level: spec.level, guest: !visitor.signed, owner: false };
    } else if (role) {
      effRole = role;
      const spec = SHARE_ROLES[effRole] || SHARE_ROLES.view;
      perms = { canComment: spec.canComment, canEdit: spec.canEdit, canManageAccess: spec.canManageAccess };
      viewer = { id: "", name: "", level: spec.level, guest: false, owner: false };
    } else {
      effRole = "view";
      perms = { canComment: false, canEdit: false, canManageAccess: false };
      viewer = { id: "", name: "", level: "view", guest: false, owner: false };
    }
    const exp = now + TOKEN_TTL;
    const say = { s: id, v: viewer.id, n: viewer.name, l: LEVEL[viewer.level], r: effRole, g: viewer.guest, e: exp, k: row.epoch || 0 };
    const token = await mint(env, say);
    // an invited share's page says neither its title nor where its content
    // is (shares.js page): who may see it is told here
    const shown = accessMode === "invited" ? { title: row.title, content: `https://${CONTENT}/${id}/${row.version}-${await contentKey(env, id, row)}/` } : {};
    const comments = commented(row);
    perms = { ...perms, canComment: perms.canComment && comments };
    // for the link's page alone, which never hands it to the frame
    const commentToken = comments ? await mint(env, { ...say, c: 1 }) : undefined;
    // a socket is for a page with something live, or a viewer the bar shows
    const socket = live(caps) || comments || !!viewer.id;
    const sampleEnabled = !!(caps.sample && env.SHARE_SAMPLE_URL && env.SHARE_SAMPLE_KEY);
    return json({ ...shown, socket, api: `${url.origin}/api/shares/${id}/rt`, token, commentToken, version: row.version, exp, viewer, role: effRole, permissions: perms, comments, caps, access: accessMode, defaultRole: row.default_role || "interact", mail: !!env.EMAIL, ...(sampleEnabled ? { sampleEnabled: true } : {}), ...(ownerKey ? { ownerKey } : {}) });
  }

  // the frame's runtime: the token in the body, or for the socket in the
  // query; the share's own token as Bearer is the agent. A token of an
  // epoch before the share's access was tightened is over.
  const claims = async (t) => {
    const c = await claimsOf(env, t, id, now);
    return c && (c.k || 0) === (row.epoch || 0) ? c : null;
  };
  if (what === "rt/live") {
    if (req.headers.get("Upgrade") !== "websocket") return rtError(426, "invalid_argument", "this is a WebSocket");
    const c = await claims(url.searchParams.get("t"));
    if (!c) return rtError(401, "expired", "the session ended; open the page again");
    // a signed-in viewer is in the bar's room on any page
    if (!live(caps) && !commented(row) && !c.v) return rtError(403, "not_granted", "the page declares none of db, room and user");
    return toLive(env, id, "live", { method: "GET", viewer: { id: c.v, name: c.n, level: c.l, guest: !!c.g, exp: c.e, at: await placeOf(req), comments: c.c === 1 }, caps, headers: { Upgrade: "websocket" } });
  }
  if (req.method !== "POST") return rtError(405, "invalid_argument", "POST");
  // comments are the link's page's: the frame is of no origin ("null"),
  // and another site's page has its own
  const from = what === "rt/comments" ? req.headers.get("Origin") : null;
  if (from != null && from !== url.origin) return json({ error: { code: "not_permitted", message: "comments are written on the link's page" } }, 403);
  const b = await bodyOf(req);
  if (!b || typeof b !== "object") return rtError(400, "invalid_argument", "the body isn't JSON");
  let viewer;
  if (await isShareToken(env, row, bearer(req))) viewer = { id: row.owner_id || "", name: "", level: LEVEL.owner, role: "owner", guest: false, agent: true };
  else {
    const c = await claims(b.t);
    if (!c) return rtError(401, "expired", "the session ended; open the page again");
    if (what === "rt/comments" && !commented(row)) return rtError(403, "comments_off", "this page doesn't take comments");
    // each token is good for its own: the frame's writes no comment, and
    // the link's page's reaches nothing of the page's
    if ((what === "rt/comments") !== (c.c === 1)) return rtError(403, "not_permitted", what === "rt/comments" ? "comments are written on the link's page; open it again" : "that token is for comments");
    viewer = { id: c.v, name: c.n, level: c.l, role: c.r || (c.l >= LEVEL.interact ? "interact" : "view"), guest: !!c.g };
  }
  if (what === "rt/comments") {
    delete b.t;
    const no = (status, code, message) => json({ error: { code, message } }, status);
    // stopped, a link shows none and takes none. Its own token still reads
    // what was written, and clears it; it adds nothing either.
    if (!commented(row) && !(viewer.agent && ["list", "resolve", "delete", "purge"].includes(b.op || "list"))) return no(403, "comments_off", "this page doesn't take comments");
    // each one written reaches every open page
    if (!viewer.agent && (b.op || "list") !== "list" && (await held(db, req, now, "comments", 300))) return no(429, "rate_limited", "too many comments from here this hour; try again later");
    // the owner answering from their own magpie, before they ever opened it
    if (viewer.agent && !viewer.id && b.op === "reply") viewer.id = row.owner_id = await ownerOf(db, id, row);
    if (viewer.agent) viewer.name = row.owner_name || "";
    // who the owner is and which version is up are the share's row's to say
    Object.assign(viewer, { owner: row.owner_id || "", n: row.version, v: row.artifact_version || 0, on: commented(row) });
    return toLive(env, id, "comments", { viewer, caps, body: JSON.stringify(b) });
  }
  if (what === "rt/profiles") {
    const ids = Array.isArray(b.ids) ? b.ids.filter((x) => typeof x === "string" && x.length <= 64).slice(0, 200) : [];
    const names = !!(caps.user && Array.isArray(caps.user.scopes) && caps.user.scopes.includes("profile"));
    const profiles = {};
    for (const x of ids) profiles[x] = { id: x, name: "", guest: x !== row.owner_id };
    if (ids.length) {
      const got = await db
        .prepare("SELECT id, name, EXISTS (SELECT 1 FROM identities i WHERE i.visitor = v.id) AS signed FROM visitors v WHERE id IN (SELECT value FROM json_each(?1))")
        .bind(JSON.stringify(ids))
        .all();
      for (const r of got.results || []) {
        if (names) profiles[r.id].name = r.name;
        if (r.signed) profiles[r.id].guest = false;
      }
      if (names && row.owner_id && profiles[row.owner_id]) profiles[row.owner_id].name = row.owner_name || "";
    }
    return cors(json({ profiles }));
  }
  if (what === "rt/search") {
    const names = !!(caps.user && Array.isArray(caps.user.scopes) && caps.user.scopes.includes("profile"));
    if (!names) return cors(json({ users: [] }));
    const q = typeof b.query === "string" ? b.query.trim() : "";
    if ([...q].length > 100) return cors(json({ users: [] }));
    const needle = q.toLowerCase();
    const familiarOnly = b.familiar === true;
    const byId = new Map();
    const add = (uid, name, guest, familiar) => {
      if (!uid || !name) return;
      const prev = byId.get(uid);
      if (prev) {
        if (!prev.name) prev.name = name;
        prev.guest = prev.guest && !!guest;
        prev.familiar = prev.familiar || !!familiar;
      } else {
        byId.set(uid, { id: uid, name, guest: !!guest, familiar: !!familiar });
      }
    };
    if (row.owner_id && row.owner_name) add(row.owner_id, row.owner_name, false, true);
    if (viewer.id && viewer.name) add(viewer.id, viewer.name, !!viewer.guest, !viewer.guest || viewer.level >= LEVEL.interact);
    // who else has access is told to those who were given it, as the page's
    // people picker needs; a link's other visitors, and anyone who only
    // asked, see the owner and themselves. An ACL subject is a visitor's or
    // an identity's; its label is the owner's note (an address), not a name.
    const acl = (
      await db
        .prepare(
          "SELECT v.id, v.name, EXISTS (SELECT 1 FROM identities i WHERE i.visitor = v.id) AS signed FROM visitors v WHERE v.id IN (SELECT substr(subject, 9) FROM share_acl WHERE share = ?1 AND subject LIKE 'visitor:%' UNION SELECT i.visitor FROM share_acl a JOIN identities i ON i.provider = substr(a.subject, 1, instr(a.subject, ':') - 1) AND i.subject = substr(a.subject, instr(a.subject, ':') + 1) WHERE a.share = ?1)",
        )
        .bind(id)
        .all()
    ).results || [];
    if (viewer.agent || viewer.level >= LEVEL.owner || acl.some((r) => r.id === viewer.id)) for (const r of acl) add(r.id, r.name || "", !r.signed, true);
    const users = [...byId.values()]
      .filter((u) => (!familiarOnly || u.familiar) && (!needle || u.name.toLowerCase().includes(needle)))
      .sort((a, b2) => a.name.localeCompare(b2.name))
      .slice(0, 50)
      .map((u) => ({ id: u.id, name: u.name, guest: u.guest }));
    return cors(json({ users }));
  }
  if (what === "rt/server") {
    if (!caps.server) return rtError(403, "not_granted", "the page doesn't declare server");
    // a page that asks for each viewer's or room's own would have it seen
    // by everyone
    if ((caps.server.scope || "artifact") !== "artifact") return rtError(403, "not_granted", "server's scope can only be artifact: everyone with the page has the same state");
    delete b.t;
    return cors(await toLive(env, id, "server", { viewer, caps, body: JSON.stringify(b) }));
  }
  if (what === "rt/endpoints") {
    if (!caps.endpoints) return rtError(403, "not_granted", "the page doesn't declare endpoints");
    delete b.t;
    return cors(await toLive(env, id, "endpoints", { viewer, caps, body: JSON.stringify(b) }));
  }
  if (what === "rt/reads") {
    if (!caps.reads) return rtError(403, "not_granted", "the page doesn't declare reads");
    const op = String(b.op || "");
    if (op !== "get" && op !== "query") return rtError(403, "not_permitted", "reads is strictly read-only (get or query)");
    const alias = String(b.alias || "");
    const sources = caps.reads && typeof caps.reads.sources === "object" ? caps.reads.sources : {};
    const rawTarget = String(sources[alias] || "");
    const tm = rawTarget.match(/([a-z2-7]{16})/);
    if (!tm) return rtError(404, "not_found", "reads alias does not point to a shared artifact id");
    const targetID = tm[1];
    const targetRow = await db.prepare("SELECT id, caps, access FROM shares WHERE id = ?1").bind(targetID).first();
    if (!targetRow || targetRow.access === "invited") return rtError(404, "not_found", "target share is not publicly readable");
    const targetCaps = capsOf(targetRow);
    if (!targetCaps.db) return rtError(403, "not_granted", "target share does not declare db");
    const fwd = { op };
    if (op === "get") fwd.path = b.path;
    else {
      fwd.collection = b.collection;
      if (Array.isArray(b.where)) fwd.where = b.where;
      if (b.orderBy) fwd.orderBy = b.orderBy;
      if (b.desc) fwd.desc = true;
      if (b.limit) fwd.limit = b.limit;
    }
    // read as anyone with the other page's link: a visitor has one id on
    // every share, and what they keep there for themselves alone
    // (data/users/<id>, a {self} rule) isn't this page's to read
    return cors(await toLive(env, targetID, "db", { viewer: { id: "", name: "", level: LEVEL.view, role: "view", guest: true }, caps: targetCaps, body: JSON.stringify(fwd) }));
  }
  if (what === "rt/sample") {
    if (!caps.sample) return rtError(403, "not_granted", "the page doesn't declare sample");
    if (!env.SHARE_SAMPLE_URL || !env.SHARE_SAMPLE_KEY) return rtError(503, "sampling_disabled", "shared AI sampling is not configured on this server");
    if (!viewer.agent && viewer.level < LEVEL.interact) return rtError(403, "not_permitted", "sign in to use AI on this shared page");
    // every caller counts, the share's own token too: anyone can make a share
    // and has its token, and these run on this server's key
    for (const [kind, most, by] of [["sample", SAMPLE_RATE, undefined], ["sample-share", SAMPLE_SHARE_RATE, id], ["sample-all", SAMPLE_ALL_RATE, "all"]])
      if (await held(db, req, now, kind, most, by)) return rtError(429, "rate_limited", kind === "sample" ? `at most ${SAMPLE_RATE} AI requests an hour on shared pages; try again later` : "shared pages have asked AI a lot this hour; try again later");
    const turns = Array.isArray(b.messages) ? b.messages : [];
    const prompt = typeof b.prompt === "string" ? b.prompt : "";
    const msgs = [];
    if (typeof b.system === "string" && b.system.trim()) msgs.push({ role: "system", content: b.system.slice(0, 8192) });
    for (const m of turns.slice(-16)) {
      if (!m || (m.role !== "user" && m.role !== "assistant")) continue;
      const txt = typeof m.content === "string" ? m.content : Array.isArray(m.content) ? m.content.filter((c) => c && c.type === "text").map((c) => String(c.text || "")).join("\n") : "";
      if (txt) msgs.push({ role: m.role, content: txt.slice(0, 16384) });
    }
    if (prompt && !msgs.some((m) => m.role === "user")) msgs.push({ role: "user", content: prompt.slice(0, 16384) });
    if (!msgs.length) return rtError(400, "invalid_request", "a prompt or messages array is required");
    const maxTokens = Math.min(2048, Math.max(16, Number(b.maxTokens) || 1024));
    // the server's model, never one the page names: it pays
    const model = String(env.SHARE_SAMPLE_MODEL || "gpt-4o-mini");
    let up;
    try {
      up = await fetch(String(env.SHARE_SAMPLE_URL), {
        method: "POST",
        headers: { "Content-Type": "application/json", Authorization: "Bearer " + String(env.SHARE_SAMPLE_KEY) },
        body: JSON.stringify({ model, max_tokens: maxTokens, messages: msgs }),
      });
    } catch {
      // the error's text would name the upstream to a page
      return rtError(502, "upstream_error", "sampling upstream didn't answer");
    }
    if (!up.ok) return rtError(up.status === 429 ? 429 : 502, up.status === 429 ? "rate_limited" : "upstream_error", "sampling upstream answered " + up.status);
    let data;
    try { data = await up.json(); } catch { return rtError(502, "upstream_error", "sampling upstream returned invalid JSON"); }
    const text = String(data?.choices?.[0]?.message?.content ?? data?.content?.find?.((x) => x.type === "text")?.text ?? "");
    const ndjson = JSON.stringify({ text }) + "\n" + JSON.stringify({ end: { stop: "end_turn", stopReason: "end_turn", model: data?.model || model, tier: typeof b.tier === "string" ? b.tier : "default" } }) + "\n";
    return cors(new Response(ndjson, { status: 200, headers: { "Content-Type": "application/x-ndjson; charset=utf-8", "Cache-Control": "no-store" } }));
  }
  if (!caps.db) return rtError(403, "not_granted", "the page doesn't declare db");
  delete b.t;
  return cors(await toLive(env, id, "db", { viewer, caps, body: JSON.stringify(b) }));
}

// -- the share's object ------------------------------------------------------

function depthOf(v, d = 0) {
  if (d > MAX_DEPTH) return d;
  if (v && typeof v === "object") {
    let m = d + 1;
    for (const k in v) m = Math.max(m, depthOf(v[k], d + 1));
    return m;
  }
  return d;
}
const bytes = (v) => enc(JSON.stringify(v)).length;
const plain = (v) => v && typeof v === "object" && !Array.isArray(v);

class ServerFull extends Error {}

export class ShareLive {
  constructor(ctx, env) {
    this.ctx = ctx;
    this.env = env;
    this.sql = ctx.storage.sql;
    this.store = new Store(this.sql, (fn) => ctx.storage.transactionSync(fn));
    this.sql.exec("CREATE TABLE IF NOT EXISTS live_meta (k TEXT PRIMARY KEY, v TEXT NOT NULL)");
    this.sql.exec("CREATE TABLE IF NOT EXISTS live_members (sid TEXT NOT NULL, room TEXT NOT NULL, presence TEXT NOT NULL, updated INTEGER NOT NULL, PRIMARY KEY (sid, room))");
    this.sql.exec("CREATE TABLE IF NOT EXISTS server_ops (seq INTEGER PRIMARY KEY, id TEXT NOT NULL UNIQUE, kind TEXT NOT NULL, k TEXT NOT NULL DEFAULT '', payload TEXT NOT NULL, by_id TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL)");
    this.sql.exec("CREATE TABLE IF NOT EXISTS server_kv (k TEXT PRIMARY KEY, v TEXT NOT NULL)");
    this.sql.exec("CREATE TABLE IF NOT EXISTS server_texts (k TEXT PRIMARY KEY, v TEXT NOT NULL)");
    this.sql.exec("CREATE TABLE IF NOT EXISTS server_files (name TEXT PRIMARY KEY, content_type TEXT NOT NULL, body TEXT NOT NULL, size INTEGER NOT NULL, updated INTEGER NOT NULL)");
    this.sql.exec("CREATE TABLE IF NOT EXISTS share_comments (id TEXT PRIMARY KEY, parent TEXT NOT NULL DEFAULT '', author_id TEXT NOT NULL, author_name TEXT NOT NULL, text TEXT NOT NULL, resolved INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL)");
    // where a thread is, and on which version: the link's own count (n) and
    // the artifact's (v, 0 when its magpie didn't say). A comment from
    // before has none of them.
    const has = new Set(this.sql.exec("PRAGMA table_info(share_comments)").toArray().map((c) => c.name));
    for (const [c, t] of [["anchor", "TEXT"], ["label", "TEXT"], ["quote", "TEXT"], ["n", "INTEGER"], ["v", "INTEGER"]]) if (!has.has(c)) this.sql.exec(`ALTER TABLE share_comments ADD COLUMN ${c} ${t}`);
    // pages whose socket went while this object was away are gone
    const open = ctx.getWebSockets().map((ws) => ws.deserializeAttachment()?.sid).filter(Boolean);
    this.sql.exec("DELETE FROM live_members WHERE sid NOT IN (SELECT value FROM json_each(?))", JSON.stringify(open));
    this.buckets = new Map();
    this.capsText = this.sql.exec("SELECT v FROM live_meta WHERE k = 'caps'").toArray()[0]?.v || "{}";
    this.rulesFor = null;
  }

  caps() {
    try {
      return JSON.parse(this.capsText);
    } catch {
      return {};
    }
  }
  setCaps(text) {
    if (!text || text === this.capsText) return;
    this.capsText = text;
    this.rulesFor = null;
    this.sql.exec("INSERT INTO live_meta (k, v) VALUES ('caps', ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v", text);
  }
  meta(k, v) {
    if (v === undefined) return this.sql.exec("SELECT v FROM live_meta WHERE k = ?", k).toArray()[0]?.v;
    this.sql.exec("INSERT INTO live_meta (k, v) VALUES (?, ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v", k, v);
  }
  // commentSeq counts what was written to the comments, so a copy of them
  // knows whether it is still all of them
  commentSeq() {
    return +(this.meta("comments") || 0);
  }
  // held: the page's data was seeded here, so the share keeps it
  held() {
    return this.sql.exec("SELECT v FROM live_meta WHERE k = 'held'").toArray().length > 0;
  }
  rules() {
    if (!this.rulesFor) {
      let r = null;
      try {
        r = parseRules(this.caps().db || {});
      } catch {
        r = CLOSED;
      }
      this.rulesFor = r;
    }
    return this.rulesFor;
  }

  async fetch(req) {
    const path = new URL(req.url).pathname.slice(1);
    const header = (k) => {
      try {
        return decodeURIComponent(req.headers.get(k) || "");
      } catch {
        return "";
      }
    };
    this.setCaps(header("X-Live-Caps"));
    let viewer = null;
    try {
      viewer = JSON.parse(header("X-Live-Viewer") || "null");
    } catch {}
    try {
      switch (path) {
        case "db": {
          const c = await req.json();
          const res = this.store.call({ id: viewer.id, level: viewer.level, agent: !!viewer.agent }, this.rules(), c, Date.now());
          if (res.changed && res.changed.length) this.changed(res.changed);
          return new Response(JSON.stringify(res.body), { status: res.status, headers: { "Content-Type": "application/json; charset=utf-8" } });
        }
        case "server":
          return this.handleServer(viewer, await req.json());
        case "endpoints":
          return this.handleEndpoints(viewer, await req.json());
        case "comments":
          return this.handleComments(viewer, await req.json());
        case "live":
          return this.open(viewer);
        case "seed": {
          // the page's data comes here once, with the first version that
          // declares db; after that the share's own, which its viewers
          // write, is kept
          if (this.held()) return json({ ok: true, kept: true });
          this.store.seed(await req.json());
          this.sql.exec("INSERT INTO live_meta (k, v) VALUES ('held', '1') ON CONFLICT (k) DO NOTHING");
          return json({ ok: true });
        }
        case "dump":
          return json({ held: this.held(), docs: this.store.dump() });
        case "version": {
          const { n } = await req.json();
          this.closeAll({ t: "version", n }, 4000, "a new version");
          return json({ ok: true });
        }
        case "restrict":
          this.closeAll({ t: "error", code: "expired", message: "who may see the page changed" }, 4000, "access changed");
          return json({ ok: true });
        case "commenting": {
          const { on } = await req.json();
          this.everyone({ t: "comments", on: !!on });
          return json({ ok: true });
        }
        case "seal": {
          const { seq } = await req.json();
          if (seq !== this.commentSeq()) return json({ error: { code: "changed", message: "a comment was written since" } }, 409);
          // for a minute: a link that wasn't taken down after all takes
          // comments again
          this.meta("sealed", String(Date.now() + 60_000));
          return json({ ok: true });
        }
        case "drop":
          this.closeAll({ t: "error", code: "revoked", message: "the page isn't shared any more" }, 4001, "unshared");
          await this.ctx.storage.deleteAll();
          return json({ ok: true });
      }
    } catch (e) {
      return json({ error: { code: "invalid_argument", message: String(e?.message || e) } }, 400);
    }
    return json({ error: { code: "invalid_argument", message: "no such call" } }, 404);
  }

  open(viewer) {
    this.sweep(Date.now());
    if (this.ctx.getWebSockets().length >= MAX_SOCKETS) return json({ error: { code: "limit_reached", message: `a shared page is open in ${MAX_SOCKETS} places at most` } }, 429);
    if (viewer.id && this.ctx.getWebSockets("v:" + viewer.id).length >= MAX_VIEWER_SOCKETS)
      return json({ error: { code: "limit_reached", message: `one viewer has a page open in ${MAX_VIEWER_SOCKETS} places at most` } }, 429);
    if (viewer.at && this.ctx.getWebSockets("at:" + viewer.at).length >= MAX_PLACE_SOCKETS)
      return json({ error: { code: "limit_reached", message: `the page is open ${MAX_PLACE_SOCKETS} times from here already` } }, 429);
    return new Response(null, { status: 101, webSocket: this.accept(viewer) });
  }
  // accept takes a page's socket, and answers the page's end of it
  accept(viewer) {
    const pair = new WebSocketPair();
    const sid = viewerID();
    const tags = [sid];
    if (viewer.id) tags.push("v:" + viewer.id);
    if (viewer.at) tags.push("at:" + viewer.at);
    this.ctx.acceptWebSocket(pair[1], tags);
    pair[1].serializeAttachment({ sid, id: viewer.id || "", n: cleanName(viewer.name), o: viewer.level >= LEVEL.owner, level: viewer.level | 0, guest: !!viewer.guest, exp: viewer.exp || 0, c: !!viewer.comments });
    pair[1].send(JSON.stringify({ t: "hi", sid }));
    return pair[0];
  }

  closeAll(msg, code, why) {
    const text = JSON.stringify(msg);
    for (const ws of this.ctx.getWebSockets()) {
      try {
        ws.send(text);
        ws.close(code, why);
      } catch {}
    }
    this.sql.exec("DELETE FROM live_members");
  }

  // everyone sends msg to every open page, or to those that hear comments
  everyone(msg, comments) {
    const text = JSON.stringify(msg);
    for (const ws of this.ctx.getWebSockets()) {
      if (comments && !ws.deserializeAttachment()?.c) continue;
      try {
        ws.send(text);
      } catch {}
    }
  }

  // changed tells each page the documents it can read that were written
  changed(paths) {
    const rules = this.rules();
    for (const ws of this.ctx.getWebSockets()) {
      const a = ws.deserializeAttachment();
      if (!a) continue;
      const mine = paths.filter((p) => canRead(rules, { id: a.id, level: a.level }, p));
      if (mine.length)
        try {
          ws.send(JSON.stringify({ t: "changed", paths: mine }));
        } catch {}
    }
  }

  broadcastServer(seq) {
    this.everyone({ t: "server", seq });
  }

  // handleComments is the link's comments. Who wrote one, whether they are
  // the owner, and the version it is about are the server's word; the rest
  // is what a stranger typed, and is only ever text.
  handleComments(viewer, body) {
    const op = String(body?.op || "list");
    const role = viewer?.agent ? "owner" : (viewer?.role || (viewer?.level >= LEVEL.interact ? "interact" : "view"));
    const canComment = !!SHARE_ROLES[role]?.canComment;
    const isAdmin = role === "admin" || role === "owner";
    const no = (status, code, message) => json({ error: { code, message } }, status);
    const tell = (msg) => {
      this.meta("comments", String(this.commentSeq() + 1));
      this.everyone({ t: "comments", ...msg }, true);
    };
    if (op !== "list" && Date.now() < +(this.meta("sealed") || 0)) return no(403, "comments_off", "the page is being taken down");
    const count = (where, ...of) => this.sql.exec("SELECT COUNT(*) AS n FROM share_comments" + where, ...of).one().n;
    const commentOf = (r) => ({ id: r.id, authorId: r.author_id, authorName: r.author_name, owner: !!viewer.owner && r.author_id === viewer.owner, text: r.text, at: r.created });
    const threadOf = (r) => {
      const { text, at, ...who } = commentOf(r);
      const th = { ...who, resolved: !!r.resolved, created: r.created, here: r.n == null || r.n === viewer.n || (!!viewer.v && r.v === viewer.v), version: r.v || 0, comments: [commentOf(r)] };
      if (r.anchor) Object.assign(th, { anchor: JSON.parse(r.anchor), label: r.label || "", quote: r.quote || "" });
      return th;
    };
    if (op === "list") {
      // the owner's magpie asks each minute, with the seq it has
      const said = { seq: this.commentSeq(), on: !!viewer.on };
      if (body.seq === said.seq) return json({ ...said, same: true });
      const threads = [], byId = new Map();
      for (const r of this.sql.exec("SELECT * FROM share_comments ORDER BY created ASC, rowid ASC LIMIT ?", MAX_COMMENTS).toArray()) {
        if (r.parent) byId.get(r.parent)?.comments.push(commentOf(r));
        else {
          const th = threadOf(r);
          byId.set(r.id, th);
          threads.push(th);
        }
      }
      return json({ ...said, threads });
    }
    if (op === "create" || op === "reply") {
      if (!canComment || !viewer?.id) return no(403, "not_permitted", "comment role required");
      const text = cleanText(body.text);
      if (!text) return no(400, "invalid_argument", "comment text is required");
      const parent = op === "reply" ? String(body.thread || "") : "";
      if (op === "reply" && !this.sql.exec("SELECT 1 FROM share_comments WHERE id = ? AND parent = ''", parent).toArray().length) return no(404, "not_found", "thread not found");
      // a spot is on the page its writer saw
      if (!parent && body.version != null && body.version !== viewer.n) return no(409, "changed", "the page has a new version; open it again");
      const spot = parent ? null : spotOf(body);
      if (spot === undefined) return no(400, "invalid_argument", "an anchor is an element's path and a point in it, each 0 to 1");
      if (count("") >= MAX_COMMENTS) return no(429, "limit_reached", `a shared page holds ${MAX_COMMENTS} comments at most; delete some first`);
      if (!isAdmin && count(" WHERE author_id = ?", viewer.id) >= MAX_BY) return no(429, "limit_reached", `one visitor has ${MAX_BY} comments on a page at most`);
      const cid = viewerID(), now = Date.now();
      this.sql.exec(
        "INSERT INTO share_comments (id, parent, author_id, author_name, text, resolved, created, anchor, label, quote, n, v) VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?)",
        cid, parent, viewer.id, cleanName(viewer.name), text, now, spot && JSON.stringify(spot.anchor), spot && spot.label, spot && spot.quote, viewer.n ?? null, viewer.v || 0,
      );
      const row = this.sql.exec("SELECT * FROM share_comments WHERE id = ?", cid).one();
      const said = parent ? { id: parent, reply: commentOf(row) } : { thread: threadOf(row) };
      tell(said);
      return json({ ...said, id: cid, threadId: parent || cid });
    }
    if (op === "resolve" || op === "delete") {
      const tid = String(body.thread || "");
      const row = this.sql.exec("SELECT author_id, parent FROM share_comments WHERE id = ?", tid).toArray()[0];
      if (!row || (op === "resolve" && row.parent)) return no(404, "not_found", op === "resolve" ? "thread not found" : "comment not found");
      if (!isAdmin && row.author_id !== viewer?.id) return no(403, "not_permitted", `only the author or owner may ${op}`);
      if (op === "resolve") {
        this.sql.exec("UPDATE share_comments SET resolved = ? WHERE id = ?", body.resolved ? 1 : 0, tid);
        tell({ id: tid, resolved: !!body.resolved });
        return json({ resolved: !!body.resolved });
      }
      this.sql.exec("DELETE FROM share_comments WHERE id = ? OR parent = ?", tid, tid);
      tell({ gone: tid });
      return json({ deleted: true });
    }
    // everything one visitor wrote, and what was said under it
    if (op === "purge") {
      const who = String(body.author || "");
      if (!isAdmin) return no(403, "not_permitted", "only the owner may delete a visitor's comments");
      if (!who || who === viewer.owner) return no(400, "invalid_argument", "author is a visitor's id");
      const had = count("");
      this.sql.exec("DELETE FROM share_comments WHERE author_id = ?1 OR parent IN (SELECT id FROM share_comments WHERE author_id = ?1)", who);
      const deleted = had - count("");
      if (deleted) tell({ purged: who });
      return json({ deleted });
    }
    return no(400, "invalid_argument", "unknown comments op");
  }

  // serverWrite makes a write to server's tables, all of it or none: one
  // that leaves them holding more than they may is undone, and what comes
  // back is the refusal to answer with. One that makes them smaller stands.
  serverWrite(write) {
    const size = () =>
      this.sql.exec("SELECT (SELECT COALESCE(SUM(LENGTH(CAST(k AS BLOB)) + LENGTH(CAST(v AS BLOB)) + 64), 0) FROM server_kv) + (SELECT COALESCE(SUM(LENGTH(CAST(k AS BLOB)) + LENGTH(CAST(v AS BLOB)) + 64), 0) FROM server_texts) + (SELECT COALESCE(SUM(LENGTH(CAST(name AS BLOB)) + size + 64), 0) FROM server_files) AS n").one().n;
    try {
      this.ctx.storage.transactionSync(() => {
        const before = size();
        write();
        const after = size();
        if (after > MAX_SERVER_BYTES && after > before) throw new ServerFull(`a shared page's server data is at most ${MAX_SERVER_BYTES >> 20} MiB`);
      });
    } catch (e) {
      if (!(e instanceof ServerFull)) throw e;
      return json({ error: { code: "limit_reached", message: e.message } }, 413);
    }
    return null;
  }

  handleServer(viewer, body) {
    const op = String(body?.op || "get");
    const now = Date.now();
    const canWrite = viewer && (viewer.agent || viewer.level >= LEVEL.interact);
    if (op === "file_put") {
      if (!canWrite) return json({ error: { code: "not_permitted", message: "sign in to write server files" } }, 403);
      const name = String(body.name || "").trim();
      if (!name || name.length > 200 || name.includes("..") || name.startsWith("/") || name.includes("\\"))
        return json({ error: { code: "invalid_argument", message: "invalid file name" } }, 400);
      const text = String(body.text || "");
      const ct = String(body.contentType || "text/plain").slice(0, 200);
      if (enc(text).length > 512 << 10) return json({ error: { code: "invalid_argument", message: "file exceeds 512 KiB" } }, 413);
      const over = this.serverWrite(() => this.sql.exec("INSERT INTO server_files (name, content_type, body, size, updated) VALUES (?, ?, ?, ?, ?) ON CONFLICT (name) DO UPDATE SET content_type=excluded.content_type, body=excluded.body, size=excluded.size, updated=excluded.updated", name, ct, text, enc(text).length, now));
      if (over) return over;
      return json({ file: { name, contentType: ct, text, size: enc(text).length, updated: new Date(now).toISOString() } });
    }
    if (op === "file_delete") {
      if (!canWrite) return json({ error: { code: "not_permitted", message: "sign in to delete server files" } }, 403);
      const name = String(body.name || "").trim();
      const had = this.sql.exec("SELECT 1 FROM server_files WHERE name = ?", name).toArray().length > 0;
      if (had) this.sql.exec("DELETE FROM server_files WHERE name = ?", name);
      return json({ deleted: had });
    }
    const ops = Array.isArray(body?.ops) ? body.ops : [];
    if (ops.length > MAX_SERVER_OPS) return json({ error: { code: "invalid_argument", message: `at most ${MAX_SERVER_OPS} ops a sync` } }, 400);
    let advanced = false;
    if ((op === "sync" || op === "push") && ops.length) {
      if (!canWrite) return json({ error: { code: "not_permitted", message: "sign in to sync server operations" } }, 403);
      const over = this.serverWrite(() => {
        // the texts these ops change, and the splices the journal has of
        // each, read once: read again for every op, a call of 1000 over a
        // full journal kept the page's object busy for some twenty seconds,
        // and everyone on the page waiting
        const texts = new Map();
        const textOf = (k) => {
          let t = texts.get(k);
          if (!t) texts.set(k, (t = { v: this.sql.exec("SELECT v FROM server_texts WHERE k = ?", k).toArray()[0]?.v || "", prior: null }));
          return t;
        };
        const priorOf = (t, k) => {
          t.prior ??= this.sql.exec("SELECT seq, payload FROM server_ops WHERE kind = 'text' AND k = ? ORDER BY seq ASC", k).toArray().flatMap((r) => {
            try { return spliceOf(r.seq, JSON.parse(r.payload)?.textOp); } catch { return []; }
          });
          return t.prior;
        };
        for (const item of ops) {
          if (!item || typeof item !== "object") continue;
          const oid = String(item.id || viewerID()).slice(0, 128);
          if (this.sql.exec("SELECT 1 FROM server_ops WHERE id = ?", oid).toArray().length) continue;
          const kind = String(item.kind || "set").slice(0, 32);
          const k = String(item.key || "").slice(0, 200);
          if (kind === "text" && k && item.textOp && typeof item.textOp === "object") {
            const t = textOf(k);
            let effTextOp = item.textOp;
            if (typeof item.textOp.set === "string") t.v = item.textOp.set;
            else {
              let idx = Math.max(0, item.textOp.index | 0);
              let del = Math.max(0, item.textOp.delete | 0);
              const baseSeq = Number(item.textOp.baseSeq) || 0;
              if (baseSeq > 0) {
                for (const po of priorOf(t, k)) {
                  if (!(po.seq > baseSeq)) continue;
                  const pEnd = po.idx + po.del;
                  const myEnd = idx + del;
                  if (pEnd <= idx) idx += po.ins - po.del;
                  else if (po.idx >= myEnd) {}
                  else if (po.idx <= idx && pEnd >= myEnd) { idx = po.idx + po.ins; del = 0; }
                  else if (po.idx < idx) { del = Math.max(0, del - (pEnd - idx)); idx = po.idx + po.ins; }
                  else { del = Math.max(0, del - (Math.min(myEnd, pEnd) - po.idx)); }
                }
              }
              const ins = String(item.textOp.insert || "");
              const from = runesOn(t.v, 0, idx);
              const to = runesOn(t.v, from.at, del);
              t.v = t.v.slice(0, from.at) + ins.toWellFormed() + t.v.slice(to.at);
              effTextOp = { ...item.textOp, index: from.n, delete: to.n, insert: ins };
            }
            if (enc(t.v).length > MAX_SERVER_TEXT) throw new ServerFull(`a text is at most ${MAX_SERVER_TEXT >> 10} KiB`);
            const { seq } = this.sql.exec("INSERT INTO server_ops (id, kind, k, payload, by_id, at) VALUES (?, ?, ?, ?, ?, ?) RETURNING seq", oid, kind, k, JSON.stringify({ ...item, textOp: effTextOp }), viewer.id || "", now).one();
            if (t.prior) t.prior.push(...spliceOf(seq, effTextOp));
            advanced = true;
            continue;
          }
          this.sql.exec("INSERT INTO server_ops (id, kind, k, payload, by_id, at) VALUES (?, ?, ?, ?, ?, ?)", oid, kind, k, JSON.stringify(item), viewer.id || "", now);
          advanced = true;
          if (kind === "set" && k) {
            this.sql.exec("INSERT INTO server_kv (k, v) VALUES (?, ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v", k, JSON.stringify(item.value ?? null));
          } else if (kind === "delete" && k) {
            this.sql.exec("DELETE FROM server_kv WHERE k = ?", k);
          }
        }
        for (const [k, t] of texts) this.sql.exec("INSERT INTO server_texts (k, v) VALUES (?, ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v", k, t.v);
        this.sql.exec("DELETE FROM server_ops WHERE seq <= (SELECT MAX(seq) FROM server_ops) - ?", MAX_JOURNAL);
        // the newest that come to MAX_JOURNAL_BYTES
        this.sql.exec("DELETE FROM server_ops WHERE seq IN (SELECT seq FROM (SELECT seq, SUM(LENGTH(payload)) OVER (ORDER BY seq DESC) AS held FROM server_ops) WHERE held > ?) AND seq < (SELECT MAX(seq) FROM server_ops)", MAX_JOURNAL_BYTES);
      });
      if (over) return over;
    }
    const since = Math.max(0, Number(body?.sinceSeq) || 0);
    const maxSeq = this.sql.exec("SELECT COALESCE(MAX(seq), 0) AS m FROM server_ops").one().m;
    const rows = this.sql.exec("SELECT seq, id, kind, k, payload, by_id, at FROM server_ops WHERE seq > ? ORDER BY seq ASC LIMIT 500", since).toArray();
    const journal = rows.map((r) => {
      let p = {};
      try { p = JSON.parse(r.payload); } catch {}
      return { ...p, id: r.id, seq: r.seq, kind: r.kind, key: r.k, by: r.by_id, at: new Date(r.at).toISOString() };
    });
    // no prototype: a key may be any word, __proto__ among them
    const state = Object.create(null);
    for (const r of this.sql.exec("SELECT k, v FROM server_kv").toArray()) {
      try { state[r.k] = JSON.parse(r.v); } catch { state[r.k] = null; }
    }
    const texts = Object.create(null);
    for (const r of this.sql.exec("SELECT k, v FROM server_texts").toArray()) texts[r.k] = r.v;
    const files = Object.create(null);
    for (const r of this.sql.exec("SELECT name, content_type, body, size, updated FROM server_files").toArray()) {
      files[r.name] = { name: r.name, contentType: r.content_type, text: r.body, size: r.size, updated: new Date(r.updated).toISOString() };
    }
    const computed = { ...state, opCount: maxSeq };
    if (advanced) this.broadcastServer(maxSeq);
    return json({ seq: maxSeq, state, computed, texts, files, journal });
  }

  handleEndpoints(viewer, body) {
    const cfg = this.caps().endpoints;
    if (!plain(cfg)) return json({ error: { code: "not_granted", message: "endpoints not declared" } }, 403);
    const method = String(body?.method || "GET").toUpperCase();
    const reqPath = String(body?.path || "");
    if (!["GET", "POST", "PUT", "PATCH", "DELETE"].includes(method) || !reqPath.startsWith("/")) {
      return json({ error: { code: "invalid_request", message: "invalid method or path" } }, 400);
    }
    const paths = plain(cfg.paths) ? cfg.paths : {};
    let params = {}, matched = Object.keys(paths).length === 0, matchedOp = null;
    const clean = reqPath.length > 1 && reqPath.endsWith("/") ? reqPath.slice(0, -1) : reqPath;
    const segs = clean.slice(1).split("/");
    for (const [tmpl, ops] of Object.entries(paths)) {
      if (!tmpl.startsWith("/") || !plain(ops)) continue;
      const opSpec = ops[method.toLowerCase()] ?? ops[method];
      if (opSpec === undefined) continue;
      const tc = tmpl.length > 1 && tmpl.endsWith("/") ? tmpl.slice(0, -1) : tmpl;
      const ts = tc.slice(1).split("/");
      if (ts.length !== segs.length) continue;
      const p = {};
      let ok = true;
      for (let i = 0; i < ts.length; i++) {
        if (ts[i].startsWith("{") && ts[i].endsWith("}") && ts[i].length > 2) {
          if (!segs[i]) { ok = false; break; }
          p[ts[i].slice(1, -1)] = segs[i];
        } else if (ts[i] !== segs[i]) { ok = false; break; }
      }
      if (ok) { params = p; matched = true; matchedOp = opSpec; break; }
    }
    if (!matched) {
      return json({ error: { code: "invalid_request", message: `no endpoint for ${method} ${reqPath}` } }, 404);
    }
    const minLevel = method === "GET" ? LEVEL.view : LEVEL.interact;
    if (!viewer.agent && viewer.level < minLevel) {
      return json({ error: { code: "not_permitted", message: "sign in to call mutating endpoints" } }, 403);
    }
    // Strip forbidden headers helper
    const cleanHeaders = (raw) => {
      const out = { "content-type": "application/json" };
      if (plain(raw)) {
        for (const [k, v] of Object.entries(raw)) {
          if (typeof v === "string" && !/^set-cookie2?$/i.test(k) && !/[\r\n\0]/.test(v)) out[k.toLowerCase()] = v;
        }
      }
      return out;
    };
    // Declarative static response if operation spec declares x-response
    if (plain(matchedOp) && plain(matchedOp["x-response"])) {
      const r = matchedOp["x-response"];
      return json({ status: Number(r.status) || 200, headers: cleanHeaders(r.headers), body: r.body ?? null });
    }
    // Validate OpenAPI requestBody JSON schema (required + primitive property types) when declared
    if ((method === "POST" || method === "PUT" || method === "PATCH") && plain(matchedOp?.requestBody?.content?.["application/json"]?.schema)) {
      const schema = matchedOp.requestBody.content["application/json"].schema;
      const bVal = body.body;
      if (schema.type === "object" && !plain(bVal)) {
        return json({ status: 400, headers: cleanHeaders(), body: { error: "invalid_request", message: "request body must be a JSON object" } });
      }
      if (Array.isArray(schema.required) && plain(bVal)) {
        for (const reqField of schema.required) {
          if (bVal[reqField] === undefined) {
            return json({ status: 400, headers: cleanHeaders(), body: { error: "invalid_request", message: `missing required field: ${reqField}` } });
          }
        }
      }
      if (plain(schema.properties) && plain(bVal)) {
        for (const [pk, ps] of Object.entries(schema.properties)) {
          if (bVal[pk] === undefined || !plain(ps) || !ps.type) continue;
          const v = bVal[pk];
          const okType =
            (ps.type === "string" && typeof v === "string") ||
            (ps.type === "number" && typeof v === "number") ||
            (ps.type === "integer" && Number.isInteger(v)) ||
            (ps.type === "boolean" && typeof v === "boolean") ||
            (ps.type === "array" && Array.isArray(v)) ||
            (ps.type === "object" && plain(v));
          if (!okType) {
            return json({ status: 400, headers: cleanHeaders(), body: { error: "invalid_request", message: `field ${pk} must be ${ps.type}` } });
          }
        }
      }
    }
    // Store-backed OpenAPI REST dispatch over ShareLive SQLite Store (ep_<collection>/<id>)
    const col = "ep_" + (segs[0] || "root").replace(/[^A-Za-z0-9_-]/g, "_");
    const docId = segs.length >= 2 ? segs.slice(1).join("_").replace(/[^A-Za-z0-9_.-]/g, "_") : "";
    const rules = parseRules({ rules: [{ path: col, read: "view", write: "interact" }] });
    const who = { id: viewer.id || "", level: viewer.agent ? LEVEL.owner : viewer.level, agent: !!viewer.agent };
    const now = Date.now();
    if (method === "GET") {
      if (docId) {
        const res = this.store.call(who, rules, { op: "get", path: `${col}/${docId}` }, now);
        if (!res.body?.doc) return json({ status: 404, headers: cleanHeaders(), body: { error: "not_found", params } });
        return json({ status: 200, headers: cleanHeaders(), body: { id: docId, ...res.body.doc.data } });
      }
      const res = this.store.call(who, rules, { op: "query", collection: col }, now);
      let items = (res.body?.docs || []).map((d) => ({ id: d.id, ...d.data }));
      const q = plain(body.query) ? body.query : {};
      for (const [qk, qv] of Object.entries(q)) {
        if (qk.startsWith("_")) continue;
        items = items.filter((it) => String(it[qk] ?? "") === String(qv));
      }
      if (typeof q._sort === "string" && q._sort) {
        const desc = q._sort.startsWith("-");
        const field = desc ? q._sort.slice(1) : q._sort;
        items.sort((a, b) => {
          const av = a[field] ?? "", bv = b[field] ?? "";
          return (av < bv ? -1 : av > bv ? 1 : 0) * (desc ? -1 : 1);
        });
      }
      const total = items.length;
      const offset = Math.max(0, parseInt(q._offset, 10) || 0);
      const limit = Math.max(0, parseInt(q._limit, 10) || 0);
      if (offset > 0 || limit > 0) items = limit > 0 ? items.slice(offset, offset + limit) : items.slice(offset);
      return json({ status: 200, headers: cleanHeaders(), body: { items, total, query: q, params } });
    }
    if (method === "POST") {
      const id = docId || viewerID();
      const data = plain(body.body) ? body.body : { value: body.body ?? null };
      const res = this.store.call(who, rules, { op: "set", path: `${col}/${id}`, data }, now);
      if (res.status >= 400) return json({ status: res.status, headers: cleanHeaders(), body: res.body });
      return json({ status: 201, headers: cleanHeaders(), body: { id, ...data } });
    }
    if (method === "PUT" || method === "PATCH") {
      if (!docId) return json({ status: 400, headers: cleanHeaders(), body: { error: "document id required" } });
      const data = plain(body.body) ? body.body : { value: body.body ?? null };
      const opName = method === "PUT" ? "set" : "update";
      const res = this.store.call(who, rules, { op: opName, path: `${col}/${docId}`, data }, now);
      if (res.status >= 400) return json({ status: res.status, headers: cleanHeaders(), body: res.body });
      return json({ status: 200, headers: cleanHeaders(), body: { id: docId, ...data } });
    }
    if (method === "DELETE") {
      if (!docId) return json({ status: 400, headers: cleanHeaders(), body: { error: "document id required" } }, 400);
      this.store.call(who, rules, { op: "delete", path: `${col}/${docId}` }, now);
      return json({ status: 200, headers: cleanHeaders(), body: { deleted: true, id: docId } });
    }
    return json({ status: 405, headers: cleanHeaders(), body: { error: "method_not_allowed" } });
  }

  socket(sid) {
    return this.ctx.getWebSockets(sid)[0] || null;
  }
  members(room) {
    return this.sql.exec("SELECT sid, presence, updated FROM live_members WHERE room = ? ORDER BY rowid", room).toArray();
  }
  // peer is how a member shows to the page whose viewer is to
  peer(m, a, to) {
    const by = this.caps().user ? a.id || null : null;
    return { peer: m.sid, by, isMe: !!a.id && a.id === to.id, sameTab: m.sid === to.sid, kind: "viewer", guest: a.guest, presence: JSON.parse(m.presence), updatedAt: m.updated };
  }
  // tell sends each member of room what make(their attachment) gives
  tell(room, make, skip) {
    for (const m of this.members(room)) {
      if (m.sid === skip) continue;
      const ws = this.socket(m.sid);
      const to = ws?.deserializeAttachment();
      if (!to) continue;
      const msg = make(to);
      if (msg)
        try {
          ws.send(JSON.stringify(msg));
        } catch {}
    }
  }

  allowed(sid) {
    const now = Date.now();
    let b = this.buckets.get(sid);
    if (!b) this.buckets.set(sid, (b = { n: BURST, at: now }));
    b.n = Math.min(BURST, b.n + ((now - b.at) / 1000) * RATE);
    b.at = now;
    if (b.n < 1) return false;
    b.n -= 1;
    return true;
  }

  async webSocketMessage(ws, raw) {
    const a = ws.deserializeAttachment();
    if (!a) return;
    const fail = (code, message, ref) => ws.send(JSON.stringify({ t: "error", code, message, ...(ref != null ? { ref } : {}) }));
    if (typeof raw !== "string" || raw.length > MAX_MESSAGE || enc(raw).length > MAX_MESSAGE) return fail("invalid_argument", "a message is text, at most 64 KiB");
    if (a.exp && a.exp < Date.now()) {
      ws.close(4002, "expired");
      return;
    }
    let m;
    try {
      m = JSON.parse(raw);
    } catch {
      return fail("invalid_argument", "a message is JSON");
    }
    if (!plain(m)) return fail("invalid_argument", "a message is an object");
    const ref = typeof m.ref === "number" || typeof m.ref === "string" ? m.ref : undefined;
    if (m.room === BAR) return this.bar(ws, a, m, ref, fail);
    const caps = this.caps();
    if (!caps.room) return fail("not_granted", "the page doesn't declare room", ref);
    if (!a.id) return fail("not_granted", "sign in to be in the room", ref);
    const room = typeof m.room === "string" ? m.room : "";
    if (room && !ROOM.test(room)) return fail("invalid_argument", "a room's name is ^[a-z0-9][a-z0-9_.-]{0,47}$", ref);
    const inRoom = () => this.sql.exec("SELECT presence FROM live_members WHERE sid = ? AND room = ?", a.sid, room).toArray()[0];

    switch (m.t) {
      case "join": {
        if (!this.allowed(a.sid)) return fail("rate_limited", "joins are held to about 40 a second", ref);
        if (!inRoom()) {
          const rooms = this.sql.exec("SELECT COUNT(*) AS n FROM live_members WHERE sid = ? AND room NOT IN ('', ?)", a.sid, BAR).one().n;
          if (room && rooms >= MAX_ROOMS) return fail("limit_reached", `a page is in ${MAX_ROOMS} rooms at most`, ref);
          const n = this.sql.exec("SELECT COUNT(*) AS n FROM live_members WHERE room = ?", room).one().n;
          if (n >= MAX_PEERS) return fail("limit_reached", `a room holds ${MAX_PEERS} pages at most`, ref);
          const now = Date.now();
          this.sql.exec("INSERT INTO live_members (sid, room, presence, updated) VALUES (?, ?, '{}', ?)", a.sid, room, now);
          const me = { sid: a.sid, presence: "{}", updated: now };
          this.tell(room, (to) => ({ t: "peer", room, peer: this.peer(me, a, to) }), a.sid);
        }
        const peers = [];
        for (const mem of this.members(room)) {
          const att = this.socket(mem.sid)?.deserializeAttachment();
          if (att) peers.push(this.peer(mem, att, a));
        }
        ws.send(JSON.stringify({ t: "joined", ref, room, peers }));
        return;
      }
      case "leave": {
        if (!this.allowed(a.sid)) return fail("rate_limited", "leaves are held to about 40 a second", ref);
        if (!inRoom()) return;
        this.sql.exec("DELETE FROM live_members WHERE sid = ? AND room = ?", a.sid, room);
        this.tell(room, () => ({ t: "gone", room, peer: a.sid }));
        return;
      }
      case "presence": {
        const cur = inRoom();
        if (!cur) return fail("invalid_argument", "join the room first", ref);
        if (!plain(m.patch)) return fail("invalid_argument", "a presence patch is an object", ref);
        if (!this.allowed(a.sid)) return fail("rate_limited", "presence is held to about 40 a second", ref);
        const merged = JSON.parse(cur.presence);
        for (const [k, v] of Object.entries(m.patch)) {
          if (k === "__proto__" || k === "constructor" || k === "prototype") return fail("invalid_argument", `${k} can't be a key`, ref);
          if (v === null) delete merged[k];
          else merged[k] = v;
        }
        if (depthOf(merged) > MAX_DEPTH) return fail("invalid_argument", `presence nests ${MAX_DEPTH} deep at most`, ref);
        if (bytes(merged) > MAX_DATA) return fail("invalid_argument", `presence is ${MAX_DATA} bytes of JSON at most`, ref);
        const now = Date.now();
        const text = JSON.stringify(merged);
        this.sql.exec("UPDATE live_members SET presence = ?, updated = ? WHERE sid = ? AND room = ?", text, now, a.sid, room);
        const me = { sid: a.sid, presence: text, updated: now };
        this.tell(room, (to) => ({ t: "peer", room, peer: this.peer(me, a, to) }), a.sid);
        return;
      }
      case "emit": {
        if (!inRoom()) return fail("invalid_argument", "join the room first", ref);
        const topic = m.topic;
        if (typeof topic !== "string" || !TOPIC.test(topic)) return fail("invalid_argument", "a topic is ^[a-z][a-z0-9_.-]{0,47}$", ref);
        const need = (plain(caps.room.topics) && caps.room.topics[topic]) || "admin";
        if (!(a.level >= (LEVEL[need] ?? LEVEL.admin))) return fail("not_permitted", `only ${need} and up send on ${topic}`, ref);
        if (m.data !== undefined && (depthOf(m.data) > MAX_DEPTH || bytes(m.data) > MAX_DATA)) return fail("invalid_argument", `data is ${MAX_DATA} bytes of JSON at most, ${MAX_DEPTH} deep`, ref);
        if (!this.allowed(a.sid)) return fail("rate_limited", "emits are held to about 40 a second", ref);
        const by = caps.user ? a.id : null;
        this.tell(room, (to) => ({ t: "msg", room, topic, data: m.data, from: { peer: a.sid, by, isMe: a.id === to.id, sameTab: a.sid === to.sid, kind: "viewer", guest: a.guest } }));
        return;
      }
    }
    return fail("invalid_argument", "no such message", ref);
  }

  // bar is the link page's own room: who else has the page open, by name
  bar(ws, a, m, ref, fail) {
    if (!a.id) return fail("not_granted", "sign in to be in the room", ref);
    if (!this.allowed(a.sid)) return fail("rate_limited", "the bar's joins are held to about 40 a second", ref);
    const room = BAR;
    const inRoom = this.sql.exec("SELECT 1 AS y FROM live_members WHERE sid = ? AND room = ?", a.sid, room).toArray().length > 0;
    if (m.t === "leave") {
      if (!inRoom) return;
      this.sql.exec("DELETE FROM live_members WHERE sid = ? AND room = ?", a.sid, room);
      this.tell(room, () => ({ t: "gone", room, peer: a.sid }));
      return;
    }
    if (m.t !== "join") return fail("not_permitted", "nothing is sent in the page's bar", ref);
    if (!inRoom) {
      const n = this.sql.exec("SELECT COUNT(*) AS n FROM live_members WHERE room = ?", room).one().n;
      if (n >= MAX_PEERS) return fail("limit_reached", `a room holds ${MAX_PEERS} pages at most`, ref);
      const now = Date.now();
      const presence = JSON.stringify({ name: a.n || "", owner: !!a.o });
      this.sql.exec("INSERT INTO live_members (sid, room, presence, updated) VALUES (?, ?, ?, ?)", a.sid, room, presence, now);
      const me = { sid: a.sid, presence, updated: now };
      this.tell(room, (to) => ({ t: "peer", room, peer: this.peer(me, a, to) }), a.sid);
    }
    const peers = [];
    for (const mem of this.members(room)) {
      const att = this.socket(mem.sid)?.deserializeAttachment();
      if (att) peers.push(this.peer(mem, att, a));
    }
    ws.send(JSON.stringify({ t: "joined", ref, room, peers }));
  }

  // sweep closes the sockets whose session ended: a quiet one sends
  // nothing, so webSocketMessage never finds it expired, and it would
  // count against the limits for good
  sweep(now) {
    for (const ws of this.ctx.getWebSockets()) {
      const a = ws.deserializeAttachment();
      if (!a || !a.exp || a.exp >= now) continue;
      try {
        ws.close(4002, "expired");
      } catch {}
      this.gone(ws);
    }
  }
  async webSocketClose(ws) {
    this.gone(ws);
  }
  async webSocketError(ws) {
    this.gone(ws);
  }
  gone(ws) {
    const a = ws.deserializeAttachment();
    if (!a) return;
    this.buckets.delete(a.sid);
    // after drop the tables are gone with everything else
    if (!this.sql.exec("SELECT 1 FROM sqlite_master WHERE name = 'live_members'").toArray().length) return;
    const rooms = this.sql.exec("SELECT room FROM live_members WHERE sid = ?", a.sid).toArray().map((r) => r.room);
    this.sql.exec("DELETE FROM live_members WHERE sid = ?", a.sid);
    for (const room of rooms) this.tell(room, () => ({ t: "gone", room, peer: a.sid }));
  }
}
