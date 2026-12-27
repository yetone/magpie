// Shared artifacts (docs/subsystems/artifacts.md, "Sharing"): a page an
// agent published with Magpie Artifacts, which its user chose to share,
// served to anyone with its link.
//
// The link is magpieusercontent.com/a/<id> (PAGES): a page of ours, a slim bar
// with the artifact's title and a Report link over a frame. The artifact
// itself is in the frame, served from a host of its own (CONTENT,
// a.magpieusercontent.com/<id>/<version>/<path>) under a CSP sandbox without
// allow-same-origin, as magpie serves it on the user's computer: someone
// else's code, with an opaque origin that reads nothing of the site's. A
// browser that opens the content host's page at the top (a link in a new
// tab, a typed address) is sent to the link instead, so it never shows
// without the bar.
//
//   - POST /api/shares shares one: multipart, a "meta" part
//     ({title, description, files: [path…]}, the page "index.html" among
//     the files) and part i holding files[i]. It answers {id, url, token,
//     version}; the token is given this once, and kept here only hashed.
//   - PUT /api/shares/<id>, with Authorization: Bearer <token>, puts a new
//     version up in its place, at the same link.
//   - DELETE /api/shares/<id>, with the token (or the site's admin token,
//     SHARE_ADMIN, for a page reported), takes it down for good.
//   - GET /api/shares/<id>/blobs, PUT and DELETE /api/shares/<id>/blobs/
//     <asset id>, with the token: the files the page uploaded through
//     claude.use("assets"), which are the artifact's and not a version's.
//     The page shows one at /_blob/<asset id>, an address naming no
//     share, so the content host serves it by its id alone (as magpie
//     does): blobs keeps which share holds each id, and an id another
//     share holds already is refused.
//
// SHARES (R2) holds the files, at <id>/<version>/<path>; SHARES_DB (D1)
// the shares and each address's asks, kept only hashed and for an hour,
// to hold each one to RATE shares or updates an hour. A version's files
// go up before its row points at them, and the version before is deleted
// after, so a viewer never meets half a version.

import * as Live from "./live.js";
import { parseRules } from "./livedb.js";
import { madeOnce, callerOf } from "./groups.js";
import { COMMENTS_CSS, COMMENTS_MARKUP, talk } from "./linkcomments.js";
import { serverCode, nameLeft } from "./servercode.js";

export const SITE = "https://usemagpie.ai";
// Shared pages are strangers' pages, so they are on a domain that holds
// nothing else: one reported as phishing can get its whole domain blocked,
// and usemagpie.ai is the site, the downloads and the mail. The API answers
// on both: a magpie shares through SITE, and the link's page asks its own.
export const PAGES = "https://magpieusercontent.com";
export const CONTENT = "a.magpieusercontent.com";
// where the content was while links were usemagpie.ai/a/<id> (moved)
const OLD_CONTENT = "a.usemagpie.ai";
export const MAX_BYTES = 32 << 20; // a version's files together
export const MAX_FILES = 256; // the page included
export const RATE = 30; // shares and updates an address makes in an hour
// a share's assets (internal/artifact assets.go): each as magpie takes
// it, and together at most MAX_BLOBS files, MAX_BLOB_BYTES
export const MAX_BLOBS = 256;
export const MAX_BLOB_BYTES = 100 << 20;
export const BLOB_RATE = 600; // asset uploads and deletes an address makes in an hour
const BUNDLE_RATE = 120; // bundles an address downloads in an hour, each a whole share
const BLOB_TYPES = {
  "image/png": 20 << 20, "image/jpeg": 20 << 20, "image/gif": 20 << 20, "image/webp": 20 << 20, "image/svg+xml": 2 << 20,
  "video/mp4": 20 << 20, "video/webm": 20 << 20, "application/pdf": 20 << 20,
  "font/woff2": 20 << 20, "font/woff": 20 << 20, "font/ttf": 20 << 20, "font/otf": 20 << 20,
  "text/csv": 20 << 20, "text/markdown": 20 << 20, "application/json": 20 << 20, "text/plain": 20 << 20,
  "text/css": 16 << 20, "text/javascript": 16 << 20,
};
const BLOB_ID = /^[a-z2-7]{32}$/;
// An id a share has held, or asked for, stays the share's while the share
// is up: a row with no type (and no bytes) keeps it when the asset is
// taken down, or was refused. The content host serves /_blob/<id> by the
// id alone, so a page still naming one it no longer has (its data, an
// older copy, an asset refused for its size) would otherwise show
// whatever another share put up under that id next: an image swapped, or
// a script, a stylesheet or an SVG of a stranger's run as this page's.
// A share keeps this many ids in all; past it a taken-down id is let go.
const MAX_KEPT_IDS = 4096;
const MAX_TITLE = 200;
const MAX_DESCRIPTION = 1000;
const MAX_PATH = 512;
const ID = /^[a-z2-7]{16}$/;
const OWNER = /^u_[0-9a-f]{24}$/; // magpie's viewer id (internal/artifact viewerID)
const MAX_CAPS = 64 << 10;
const PAGE = "index.html";
// what the frame lets the page do, as magpie's own artifactPageCSP
const SANDBOX = "allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads";
const REPORT_TO = "yetoneful@gmail.com";

const SCHEMA = [
  "CREATE TABLE IF NOT EXISTS shares (id TEXT PRIMARY KEY, token TEXT NOT NULL, title TEXT NOT NULL, description TEXT NOT NULL, version INTEGER NOT NULL, files TEXT NOT NULL, bytes INTEGER NOT NULL, created INTEGER NOT NULL, updated INTEGER NOT NULL)",
  "CREATE TABLE IF NOT EXISTS asks (who TEXT NOT NULL, hour INTEGER NOT NULL, n INTEGER NOT NULL, PRIMARY KEY (who, hour))",
  "CREATE TABLE IF NOT EXISTS blobs (id TEXT PRIMARY KEY, share TEXT NOT NULL, type TEXT NOT NULL, bytes INTEGER NOT NULL, created INTEGER NOT NULL)",
  "CREATE INDEX IF NOT EXISTS blobs_share ON blobs (share)",
];
// columns added since the table was made: a live share's capabilities,
// and its owner's id and name (live.js)
const COLUMNS = [
  ["caps", "TEXT NOT NULL DEFAULT '{}'"],
  ["owner_id", "TEXT"],
  ["owner_name", "TEXT"],
  ["access", "TEXT NOT NULL DEFAULT 'anyone'"],
  ["default_role", "TEXT NOT NULL DEFAULT 'interact'"],
  // counts the times the share's access was tightened: a session, and an
  // invited share's content address, are good for the epoch they were
  // given in (live.js)
  ["epoch", "INTEGER NOT NULL DEFAULT 0"],
  // whether the link takes comments: 1 or 0, and nothing on a share made
  // before there was a switch (live.js commented)
  ["comments", "INTEGER"],
  // which version of the artifact this one is, as its magpie counts them
  // (the link counts its own from 1); 0 when it didn't say
  ["artifact_version", "INTEGER NOT NULL DEFAULT 0"],
  // the site its link was given on, PAGES by now; nothing on a share made
  // while links were on SITE, whose magpie holds that link and takes an
  // owner's link at no other (live.js "owner")
  ["pages", "TEXT"],
];
async function migrate(db) {
  await db.batch(SCHEMA.map((s) => db.prepare(s)));
  const have = new Set(((await db.prepare("PRAGMA table_info(shares)").all()).results || []).map((r) => r.name));
  for (const [c, t] of COLUMNS) {
    if (have.has(c)) continue;
    try {
      await db.prepare(`ALTER TABLE shares ADD COLUMN ${c} ${t}`).run();
    } catch (e) {
      // another request added it first
      if (!/duplicate column/i.test(String(e?.message))) throw e;
    }
  }
}
const made = new WeakSet();
export const schema = (db) => madeOnce(made, db, () => migrate(db));

const TYPES = {
  html: "text/html; charset=utf-8", htm: "text/html; charset=utf-8", css: "text/css; charset=utf-8",
  js: "text/javascript; charset=utf-8", mjs: "text/javascript; charset=utf-8", jsx: "text/javascript; charset=utf-8", tsx: "text/javascript; charset=utf-8", ts: "text/javascript; charset=utf-8", json: "application/json; charset=utf-8",
  map: "application/json; charset=utf-8", txt: "text/plain; charset=utf-8", md: "text/markdown; charset=utf-8",
  csv: "text/csv; charset=utf-8", xml: "application/xml; charset=utf-8", svg: "image/svg+xml",
  png: "image/png", jpg: "image/jpeg", jpeg: "image/jpeg", gif: "image/gif", webp: "image/webp", avif: "image/avif",
  ico: "image/x-icon", bmp: "image/bmp", woff: "font/woff", woff2: "font/woff2", ttf: "font/ttf", otf: "font/otf",
  mp3: "audio/mpeg", wav: "audio/wav", ogg: "audio/ogg", m4a: "audio/mp4", mp4: "video/mp4", webm: "video/webm",
  mov: "video/quicktime", pdf: "application/pdf", wasm: "application/wasm", glb: "model/gltf-binary", gltf: "model/gltf+json",
};
export function typeOf(path) {
  const ext = path.slice(path.lastIndexOf(".") + 1).toLowerCase();
  return TYPES[ext] || "application/octet-stream";
}

// cleanPath is a file's path as kept, or "" for one that isn't a plain
// relative path (as internal/artifact's CleanPath)
export function cleanPath(p) {
  if (typeof p !== "string" || !p || p.length > MAX_PATH || p.includes("\\") || p.startsWith("/") || /[\0-\x1f\x7f]/.test(p)) return "";
  const parts = p.split("/");
  if (parts.some((s) => s === "" || s === "." || s === "..")) return "";
  return p;
}

export function json(body, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" },
  });
}
export const refuse = (status, error) => json({ error }, status);

function hex(buf) {
  return [...new Uint8Array(buf)].map((b) => b.toString(16).padStart(2, "0")).join("");
}
export async function sha256(s) {
  return hex(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(s)));
}
function randomID() {
  const a = "abcdefghijklmnopqrstuvwxyz234567";
  return [...crypto.getRandomValues(new Uint8Array(16))].map((b) => a[b & 31]).join("");
}
export function randomToken() {
  return btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(32)))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

// same is a and b compared in a time that doesn't depend on where they
// differ
export function same(a, b) {
  if (typeof a !== "string" || typeof b !== "string" || a.length !== b.length) return false;
  let d = 0;
  for (let i = 0; i < a.length; i++) d |= a.charCodeAt(i) ^ b.charCodeAt(i);
  return d === 0;
}

// held counts the caller's ask of a kind (shares, visitors: sign-ins
// don't spend what sharing has), and reports whether it has made most
// (RATE) this hour already. The caller is callerOf, or by: an email
// sign-in counts codes to one mailbox by its hash too
export async function held(db, req, now, kind = "shares", most = RATE, by = callerOf(req)) {
  const who = (await sha256("magpie-" + kind + ":" + by)).slice(0, 24);
  const row = await db
    .prepare("INSERT INTO asks (who, hour, n) VALUES (?1, ?2, 1) ON CONFLICT (who, hour) DO UPDATE SET n = n + 1 RETURNING n")
    .bind(who, Math.floor(now / 36e5))
    .first();
  return (row?.n ?? 0) > most;
}

// version reads a share's version from the request: its meta and files,
// or an error to answer with
async function version(req) {
  const len = +(req.headers.get("Content-Length") || 0);
  if (len > MAX_BYTES + (1 << 20)) return { error: `a shared page and its files hold ${MAX_BYTES >> 20} MB at most`, status: 413 };
  let form;
  try {
    form = await req.formData();
  } catch {
    return { error: "the body isn't multipart/form-data", status: 400 };
  }
  let meta;
  try {
    meta = JSON.parse(form.get("meta"));
  } catch {
    return { error: "no meta part, or it isn't JSON", status: 400 };
  }
  const title = typeof meta?.title === "string" ? meta.title.trim().slice(0, MAX_TITLE) : "";
  const description = typeof meta?.description === "string" ? meta.description.trim().slice(0, MAX_DESCRIPTION) : "";
  if (!title) return { error: "a shared page needs a title", status: 400 };
  if (!Array.isArray(meta.files) || !meta.files.length || meta.files.length > MAX_FILES)
    return { error: `files lists the page and at most ${MAX_FILES - 1} files beside it`, status: 400 };
  const files = [];
  const seen = new Set();
  let bytes = 0;
  for (let i = 0; i < meta.files.length; i++) {
    const path = cleanPath(meta.files[i]);
    if (!path || seen.has(path)) return { error: `files[${i}] isn't a relative path, or is there twice`, status: 400 };
    seen.add(path);
    const part = form.get(String(i));
    if (!part || typeof part === "string") return { error: `no part ${i} for ${path}`, status: 400 };
    const body = new Uint8Array(await part.arrayBuffer());
    bytes += body.length;
    if (bytes > MAX_BYTES) return { error: `a shared page and its files hold ${MAX_BYTES >> 20} MB at most`, status: 413 };
    files.push({ path, body });
  }
  if (!seen.has(PAGE)) return { error: `files has no ${PAGE}, the page`, status: 400 };
  // what the version declares (live.js serves db, room and user), and
  // the magpie user's id, which their own data/users/<id>/ is kept under
  let caps = {};
  if (meta.capabilities != null) {
    const c = meta.capabilities;
    if (typeof c !== "object" || Array.isArray(c) || JSON.stringify(c).length > MAX_CAPS) return { error: `capabilities is an object of at most ${MAX_CAPS >> 10} KiB`, status: 400 };
    // rules this site can't read would be kept for the owner alone (live.js)
    try {
      parseRules(c.db);
    } catch (e) {
      return { error: "capability db: " + e.message, status: 400 };
    }
    caps = c;
  }
  if (meta.owner != null && !(typeof meta.owner === "string" && OWNER.test(meta.owner))) return { error: "owner is magpie's viewer id, u_ and 24 hex digits", status: 400 };
  const owner = meta.owner ?? null;
  // the owner's word on comments; none leaves a share's as it is
  if (meta.comments != null && typeof meta.comments !== "boolean") return { error: "comments is true or false", status: 400 };
  const comments = meta.comments ?? null;
  const made = meta.artifactVersion ?? 0;
  if (!Number.isInteger(made) || made < 0 || made > 1e9) return { error: "artifactVersion is the artifact's version, a whole number", status: 400 };
  // the page's data, for a share that keeps it here: [{path, data,
  // version?, updated?}], as magpie's store dumps it
  let data = null;
  const part = form.get("data");
  if (part != null) {
    const text = typeof part === "string" ? part : await part.text();
    bytes += text.length;
    if (bytes > MAX_BYTES) return { error: `a shared page and its files hold ${MAX_BYTES >> 20} MB at most`, status: 413 };
    try {
      data = JSON.parse(text);
    } catch {
      return { error: "the data part isn't JSON", status: 400 };
    }
    if (!Array.isArray(data)) return { error: "the data part is a list of documents", status: 400 };
  }
  return { title, description, files, bytes, caps, owner, comments, made, data };
}

async function putVersion(bucket, id, n, files) {
  for (let i = 0; i < files.length; i += 16)
    await Promise.all(
      files.slice(i, i + 16).map((f) => bucket.put(`${id}/${n}/${f.path}`, f.body, { httpMetadata: { contentType: typeOf(f.path) } })),
    );
}

async function dropPrefix(bucket, prefix) {
  for (;;) {
    const got = await bucket.list({ prefix, limit: 1000 });
    const keys = got.objects.map((o) => o.key);
    if (keys.length) await bucket.delete(keys);
    if (!got.truncated || !keys.length) return;
  }
}

const shareURL = (id) => `${PAGES}/a/${id}`;

// moved sends an address shared pages had on usemagpie.ai to the one they
// have now, and plain http there to https; null for any other. A browser
// carries the link's #owner= or #invite= along.
export function moved(req) {
  const url = new URL(req.url);
  let to;
  if (url.hostname === OLD_CONTENT) to = `https://${CONTENT}`;
  else if (url.hostname === new URL(SITE).hostname && url.pathname.startsWith("/a/")) to = PAGES;
  else if (url.protocol === "http:" && [CONTENT, new URL(PAGES).hostname].includes(url.hostname)) to = `https://${url.hostname}`;
  if (!to) return null;
  return new Response(null, {
    status: 301,
    // a page open since before asks for its files across the two hosts
    headers: { Location: to + url.pathname + url.search, "Cache-Control": "public, max-age=3600", "Access-Control-Allow-Origin": "*" },
  });
}

// capsOf is a share's row's capabilities, {} when there are none
export function capsOf(row) {
  try {
    const c = JSON.parse(row?.caps || "{}");
    return c && typeof c === "object" && !Array.isArray(c) ? c : {};
  } catch {
    return {};
  }
}

async function authorized(req, env, row) {
  const m = (req.headers.get("Authorization") || "").match(/^Bearer\s+(\S+)$/);
  if (!m) return false;
  if (env.SHARE_ADMIN && same(m[1], env.SHARE_ADMIN)) return true;
  return same(await sha256(m[1]), row.token);
}

// handle answers /api/shares and /api/shares/<id>, or null for another
// path
export async function api(req, env, ctx, now = Date.now()) {
  const path = new URL(req.url).pathname;
  const one = path.match(/^\/api\/shares\/([a-z2-7]{16})$/);
  const bundle = path.match(/^\/api\/shares\/([a-z2-7]{16})\/bundle$/);
  const blob = path.match(/^\/api\/shares\/([a-z2-7]{16})\/blobs(?:\/([^/]*))?$/);
  if (path !== "/api/shares" && !one && !blob && !bundle) return null;
  const db = env.SHARES_DB, bucket = env.SHARES;
  if (!db || !bucket) return refuse(503, "sharing isn't set up here");
  await schema(db);
  if (bundle) return bundleAPI(req, env, now, bundle[1]);
  if (blob) return blobAPI(req, env, ctx, now, blob[1], blob[2]);
  if (!one) {
    // what the site does beyond sharing a page, for a magpie to ask before
    // it offers it: a site from before this answers 405
    if (req.method === "GET") return json({ comments: !!(env.LIVE && env.LIVE_KEY), pins: !!(env.LIVE && env.LIVE_KEY) });
    if (req.method !== "POST") return refuse(405, "POST shares a page");
    if (await held(db, req, now)) return refuse(429, `at most ${RATE} shares or updates an hour; try again later`);
    const v = await version(req);
    if (v.error) return refuse(v.status, v.error);
    const id = randomID(), token = randomToken();
    await putVersion(bucket, id, 1, v.files);
    try {
      // the page's data goes to its object before the share is there to
      // be opened
      if (v.data && v.caps.db) await Live.seed(env, id, v.caps, v.data);
      await db
        .prepare("INSERT INTO shares (id, token, title, description, version, files, bytes, created, updated, caps, owner_id, comments, artifact_version, pages) VALUES (?1, ?2, ?3, ?4, 1, ?5, ?6, ?7, ?7, ?8, ?9, ?10, ?11, ?12)")
        .bind(id, await sha256(token), v.title, v.description, JSON.stringify(v.files.map((f) => f.path)), v.bytes, now, JSON.stringify(v.caps), v.owner, v.comments ? 1 : 0, v.made, PAGES)
        .run();
    } catch (e) {
      ctx.waitUntil(dropPrefix(bucket, `${id}/`));
      ctx.waitUntil(Live.drop(env, id).catch(() => {}));
      if (e instanceof Live.SeedError) return refuse(400, "the page's data wasn't taken: " + e.message);
      throw e;
    }
    return json({ id, url: shareURL(id), token, version: 1, comments: !!v.comments }, 201);
  }
  const id = one[1];
  if (req.method !== "PUT" && req.method !== "DELETE") return refuse(405, "PUT updates a shared page, DELETE takes it down");
  const row = await db.prepare("SELECT token, version, caps, access, comments FROM shares WHERE id = ?1").bind(id).first();
  if (!row) return refuse(404, "no such shared page: it was taken down");
  if (!(await authorized(req, env, row))) return refuse(403, "that isn't this page's token");
  if (req.method === "DELETE") {
    // ?comments=<seq>: only while that is still the last of its comments,
    // which go with it
    const seq = new URL(req.url).searchParams.get("comments");
    if (seq != null && !(await Live.sealed(env, id, /^\d{1,15}$/.test(seq) ? +seq : -1))) return refuse(409, "a comment was written since; read them again");
    await db.batch([db.prepare("DELETE FROM shares WHERE id = ?1").bind(id), db.prepare("DELETE FROM blobs WHERE share = ?1").bind(id)]);
    ctx.waitUntil(dropPrefix(bucket, `${id}/`));
    ctx.waitUntil(Live.drop(env, id));
    return json({ deleted: true });
  }
  if (await held(db, req, now)) return refuse(429, `at most ${RATE} shares or updates an hour; try again later`);
  const v = await version(req);
  if (v.error) return refuse(v.status, v.error);
  // a share that kept no data here before takes the page's now; one that
  // did keeps its own, which its viewers have been writing (the share's
  // object tells them apart: it was seeded or it wasn't), even when a
  // version between declared no db
  if (v.data && v.caps.db) {
    try {
      await Live.seed(env, id, v.caps, v.data);
    } catch (e) {
      if (e instanceof Live.SeedError) return refuse(400, "the page's data wasn't taken: " + e.message);
      throw e;
    }
  }
  const n = row.version + 1;
  await putVersion(bucket, id, n, v.files);
  // whether a share from before the switch takes comments is told by the
  // capabilities this version replaces, so it is written down with it
  const done = await db
    .prepare("UPDATE shares SET version = ?1, title = ?2, description = ?3, files = ?4, bytes = ?5, updated = ?6, caps = ?9, comments = COALESCE(?10, comments, ?11), artifact_version = ?12 WHERE id = ?7 AND version = ?8 RETURNING comments")
    .bind(n, v.title, v.description, JSON.stringify(v.files.map((f) => f.path)), v.bytes, now, id, row.version, JSON.stringify(v.caps), v.comments == null ? null : +v.comments, +Live.commented(row), v.made)
    .first();
  if (!done) {
    // taken down, or another update won, while this one went up
    ctx.waitUntil(dropPrefix(bucket, `${id}/${n}/`));
    return refuse(409, "the page changed while this update went up; try again");
  }
  ctx.waitUntil(dropPrefix(bucket, `${id}/${row.version}/`));
  // every open view reloads to it; a share that has never been live has
  // no object to tell
  if (Live.live(v.caps) || Live.live(capsOf(row)) || row.access === "invited" || Live.commented(row)) ctx.waitUntil(Live.version(env, id, n, v.caps));
  return json({ id, url: shareURL(id), version: n, comments: !!done.comments });
}

// bundleAPI serves a portable JSON bundle of a share's files so users can
// Remix / Copy a shared artifact back into their local Magpie. An invited
// share's takes its token or an invite link, and spends one of the link's
// uses, as opening the page with it does. Its server code isn't in it
// (servercode.js). The files go out one by one: a
// share is as large as a quarter of what a worker may hold, and base64
// makes a third more of it.
async function bundleAPI(req, env, now, id) {
  if (req.method !== "GET") return refuse(405, "GET reads a share's bundle");
  const db = env.SHARES_DB, bucket = env.SHARES;
  const row = await db.prepare("SELECT token, title, description, version, files, caps, access FROM shares WHERE id = ?1").bind(id).first();
  if (!row) return refuse(404, "no such shared page: it was taken down");
  if (await held(db, req, now, "bundles", BUNDLE_RATE)) return refuse(429, `at most ${BUNDLE_RATE} downloads an hour; try again later`);
  if ((row.access || "anyone") === "invited") {
    const okTok = await authorized(req, env, row);
    const okOwn = !okTok && (await Live.isOwner(db, id, req.headers.get("X-Owner-Key") || ""));
    // the query is where magpies released before the header put it
    const inv = req.headers.get("X-Magpie-Invite") || new URL(req.url).searchParams.get("invite") || "";
    const okInv = !okTok && !okOwn && inv && (await Live.redeem(db, id, inv, now));
    if (!okTok && !okOwn && !okInv) return refuse(403, "access_required");
  }
  let fileList = [];
  try { fileList = JSON.parse(row.files || "[]"); } catch {}
  const caps = capsOf(row), left = fileList.filter((p) => serverCode(caps, p));
  const head = JSON.stringify({ id, title: row.title, description: row.description || "", version: row.version, capabilities: nameLeft(caps, left) });
  async function* parts() {
    yield head.slice(0, -1) + ',"files":[';
    let sep = "";
    for (const p of fileList) {
      if (!cleanPath(p) || left.includes(p)) continue;
      const obj = await bucket.get(`${id}/${row.version}/${p}`);
      if (!obj) continue;
      const bytes = new Uint8Array(await new Response(obj.body).arrayBuffer());
      yield `${sep}{"path":${JSON.stringify(p)},"contentBase64":"`;
      // a multiple of 3 at a time, so the parts' base64 joins into the
      // whole's
      for (let i = 0; i < bytes.length; i += 393216) {
        let bin = "";
        for (let j = i; j < Math.min(i + 393216, bytes.length); j += 8192) bin += String.fromCharCode(...bytes.subarray(j, Math.min(j + 8192, i + 393216)));
        yield btoa(bin);
      }
      yield '"}';
      sep = ",";
    }
    yield "]}";
  }
  const it = parts(), enc = new TextEncoder();
  const body = new ReadableStream({
    async pull(c) {
      const { done, value } = await it.next();
      if (done) c.close();
      else c.enqueue(enc.encode(value));
    },
    cancel: () => it.return(),
  });
  return new Response(body, { headers: { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" } });
}

// blobAPI answers a share's assets: GET lists them, PUT puts one up (its
// bytes the body, its type the Content-Type), DELETE takes one down
async function blobAPI(req, env, ctx, now, id, aid) {
  const db = env.SHARES_DB, bucket = env.SHARES;
  if (aid === undefined ? req.method !== "GET" : req.method !== "PUT" && req.method !== "DELETE")
    return refuse(405, aid === undefined ? "GET lists a shared page's assets" : "PUT puts an asset up, DELETE takes it down");
  if (aid !== undefined && !BLOB_ID.test(aid)) return refuse(400, "an asset's id is 32 of a-z and 2-7");
  const row = await db.prepare("SELECT token FROM shares WHERE id = ?1").bind(id).first();
  if (!row) return refuse(404, "no such shared page: it was taken down");
  if (!(await authorized(req, env, row))) return refuse(403, "that isn't this page's token");
  if (aid === undefined) {
    const got = (await db.prepare("SELECT id, type, bytes FROM blobs WHERE share = ?1 AND type != '' ORDER BY created, id").bind(id).all()).results || [];
    return json({ blobs: got, maxFiles: MAX_BLOBS, maxBytes: MAX_BLOB_BYTES });
  }
  if (await held(db, req, now, "blobs", BLOB_RATE)) return refuse(429, `at most ${BLOB_RATE} asset uploads or deletes an hour; try again later`);
  const had = await db.prepare("SELECT share, type FROM blobs WHERE id = ?1").bind(aid).first();
  if (had && had.share !== id) return refuse(409, "another shared page holds that asset");
  if (req.method === "DELETE") {
    if (had) {
      // kept as the share's, with no type, unless it keeps too many
      const kept = await db.prepare("SELECT COUNT(*) AS n FROM blobs WHERE share = ?1").bind(id).first();
      if ((kept?.n ?? 0) < MAX_KEPT_IDS) await db.prepare("UPDATE blobs SET type = '', bytes = 0 WHERE id = ?1 AND share = ?2").bind(aid, id).run();
      else await db.prepare("DELETE FROM blobs WHERE id = ?1 AND share = ?2").bind(aid, id).run();
      await bucket.delete(`${id}/_blob/${aid}`);
    }
    return json({ deleted: !!had?.type });
  }
  // an id refused is still kept for this share: its page names it
  const refused = async (status, message) => {
    await keepID(db, aid, id, now);
    return refuse(status, message);
  };
  const type = req.headers.get("Content-Type") || "";
  const most = BLOB_TYPES[type];
  if (!most) return refused(415, "not a type an asset may be");
  if (+(req.headers.get("Content-Length") || 0) > most) return refused(413, `a ${type} asset is ${most >> 20} MB at most`);
  const body = new Uint8Array(await req.arrayBuffer());
  if (!body.length) return refused(400, "the asset is empty");
  if (body.length > most) return refused(413, `a ${type} asset is ${most >> 20} MB at most`);
  const sum = await db.prepare("SELECT COUNT(*) AS n, COALESCE(SUM(bytes), 0) AS b FROM blobs WHERE share = ?1 AND id != ?2 AND type != ''").bind(id, aid).first();
  if (sum.n + 1 > MAX_BLOBS || sum.b + body.length > MAX_BLOB_BYTES)
    return refused(413, `a shared page's assets are at most ${MAX_BLOBS} files, ${MAX_BLOB_BYTES >> 20} MB together`);
  await bucket.put(`${id}/_blob/${aid}`, body, { httpMetadata: { contentType: type } });
  // the row last, and only while no other share took the id and this
  // share is still up: a takedown that ran meanwhile leaves no row
  const done = await db
    .prepare("INSERT INTO blobs (id, share, type, bytes, created) SELECT ?1, ?2, ?3, ?4, ?5 WHERE EXISTS (SELECT 1 FROM shares WHERE id = ?2) ON CONFLICT (id) DO UPDATE SET type = ?3, bytes = ?4 WHERE share = ?2")
    .bind(aid, id, type, body.length, now)
    .run();
  if (!done.meta?.changes) {
    ctx.waitUntil(bucket.delete(`${id}/_blob/${aid}`));
    return refuse(409, "the page was taken down, or another one holds that asset");
  }
  return json({ id: aid, type, bytes: body.length }, had?.type ? 200 : 201);
}

// keepID keeps aid as share's, with no asset, while the share is up, no
// other share holds it and share keeps fewer than MAX_KEPT_IDS
async function keepID(db, aid, share, now) {
  await db
    .prepare("INSERT INTO blobs (id, share, type, bytes, created) SELECT ?1, ?2, '', 0, ?3 WHERE EXISTS (SELECT 1 FROM shares WHERE id = ?2) AND (SELECT COUNT(*) FROM blobs WHERE share = ?2) < ?4 ON CONFLICT (id) DO NOTHING")
    .bind(aid, share, now, MAX_KEPT_IDS)
    .run();
}

const esc = (s) => s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);

function gone() {
  return new Response(
    `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>Not shared</title>` +
      `<style>:root{color-scheme:light dark}body{margin:0;min-height:100vh;display:grid;place-items:center;font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;background:Canvas;color:CanvasText}p{opacity:.7}</style>` +
      `<p>This page isn't shared any more.</p>`,
    { status: 404, headers: { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" } },
  );
}

// ogCard renders a crisp 1200x630 OpenGraph SVG preview card for a shared artifact.
function ogCard(row) {
  const title = esc((row.title || "Shared Artifact").slice(0, 72));
  const desc = esc((row.description || "Interactive artifact shared with Magpie").slice(0, 140));
  const caps = Object.keys(capsOf(row)).slice(0, 5);
  const pills = caps
    .map((c, i) => `<g transform="translate(${72 + i * 138}, 458)"><rect rx="16" width="124" height="32" fill="#27272a"/><text x="62" y="21" text-anchor="middle" fill="#e4e4e7" font-size="14" font-family="-apple-system,BlinkMacSystemFont,Segoe UI,sans-serif">${esc(c)}</text></g>`)
    .join("");
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="630" viewBox="0 0 1200 630">` +
    `<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#111318"/><stop offset="100%" stop-color="#1c212c"/></linearGradient></defs>` +
    `<rect width="1200" height="630" fill="url(#g)"/>` +
    `<rect x="40" y="40" width="1120" height="550" rx="28" fill="#181b22" stroke="rgba(255,255,255,0.12)"/>` +
    `<text x="72" y="112" fill="#9ca3af" font-size="22" font-weight="600" font-family="-apple-system,BlinkMacSystemFont,Segoe UI,sans-serif">magpie artifacts</text>` +
    `<text x="72" y="250" fill="#f9fafb" font-size="56" font-weight="700" font-family="-apple-system,BlinkMacSystemFont,Segoe UI,sans-serif">${title}</text>` +
    `<text x="72" y="320" fill="#a1a1aa" font-size="26" font-family="-apple-system,BlinkMacSystemFont,Segoe UI,sans-serif">${desc}</text>` +
    `${pills}` +
    `<text x="72" y="548" fill="#71717a" font-size="18" font-family="-apple-system,BlinkMacSystemFont,Segoe UI,sans-serif">usemagpie.ai</text></svg>`;
  return new Response(svg, {
    headers: {
      "Content-Type": "image/svg+xml; charset=utf-8",
      "Cache-Control": "public, max-age=300",
      "X-Content-Type-Options": "nosniff",
    },
  });
}

// HIDDEN is what an invited share's link says to anyone who hasn't opened
// a session: that there is a page, not its name or what it is about
const HIDDEN = { title: "Shared page", description: "", caps: "{}" };

// oembed answers GET /api/oembed?url=... for public link-accessible shares
// (returning standard oEmbed 1.0 JSON pointing to ?embed=1; invited shares
// are never disclosed).
export async function oembed(req, env) {
  if (req.method !== "GET" && req.method !== "HEAD") return refuse(405, "GET /api/oembed");
  const url = new URL(req.url);
  const target = url.searchParams.get("url") || "";
  const m = target.match(/\/a\/([a-z2-7]{16})(?:\/|$|\?|#)/);
  if (!m) return json({ error: "missing or invalid shared artifact url" }, 400);
  if (!env.SHARES_DB) return json({ error: "not found" }, 404);
  await schema(env.SHARES_DB);
  const row = await env.SHARES_DB.prepare("SELECT title, description, access FROM shares WHERE id = ?1").bind(m[1]).first();
  if (!row || row.access === "invited") return json({ error: "not found" }, 404);
  const mw = Math.min(1920, Math.max(240, Number(url.searchParams.get("maxwidth")) || 800));
  const mh = Math.min(1200, Math.max(180, Number(url.searchParams.get("maxheight")) || 600));
  const embedSrc = `${shareURL(m[1])}?embed=1`;
  const payload = {
    type: "rich",
    version: "1.0",
    title: row.title || "Magpie Artifact",
    provider_name: "Magpie",
    provider_url: SITE,
    width: mw,
    height: mh,
    thumbnail_url: `${shareURL(m[1])}/og.svg`,
    thumbnail_width: 1200,
    thumbnail_height: 630,
    html: `<iframe src="${esc(embedSrc)}" width="${mw}" height="${mh}" style="border:0;border-radius:10px" loading="lazy" allowfullscreen></iframe>`,
  };
  return new Response(req.method === "HEAD" ? null : JSON.stringify(payload), {
    status: 200,
    headers: {
      "Content-Type": "application/json; charset=utf-8",
      "Access-Control-Allow-Origin": "*",
      "Cache-Control": "public, max-age=300",
    },
  });
}

// page answers magpieusercontent.com/a/<id>[/<path>]: the bar and the frame, or
// null for another path. An invited share's is the bar alone: its title
// and the address of its content come with the session, which only those
// invited are given.
export async function page(req, env) {
  const url = new URL(req.url);
  const og = url.pathname.match(/^\/a\/([a-z2-7]{16})\/og\.svg$/);
  if (og && (req.method === "GET" || req.method === "HEAD")) {
    if (!env.SHARES_DB) return gone();
    await schema(env.SHARES_DB);
    const row = await env.SHARES_DB.prepare("SELECT title, description, caps, access FROM shares WHERE id = ?1").bind(og[1]).first();
    if (!row) return gone();
    const res = ogCard(row.access === "invited" ? HIDDEN : row);
    return req.method === "HEAD" ? new Response(null, { status: res.status, headers: res.headers }) : res;
  }
  const m = url.pathname.match(/^\/a\/([a-z2-7]{16})(\/.*)?$/);
  if (!m || (req.method !== "GET" && req.method !== "HEAD")) return null;
  if (!env.SHARES_DB) return gone();
  await schema(env.SHARES_DB);
  const row = await env.SHARES_DB.prepare("SELECT title, description, version, caps, access, comments FROM shares WHERE id = ?1").bind(m[1]).first();
  if (!row) return gone();
  const invited = row.access === "invited";
  const embed = !invited && url.searchParams.get("embed") === "1";
  // who may see an invited share is settled by its session, so where none
  // can be opened nothing is shown
  if (invited && !(env.LIVE && env.LIVE_KEY)) return gone();
  // a page with data, room, endpoints, server, user, invite-only access or
  // comments opens a session (live.js)
  const own = !!env.LIVE && (Live.live(capsOf(row)) || invited);
  const comments = !!(env.LIVE && env.LIVE_KEY) && Live.commented(row);
  const live = own || comments;
  const nonce = randomToken();
  // the frame's key: its runtime reads it from the address it was opened
  // at and says it with hello, so a page a link in the frame navigates to
  // (same window, same opaque origin) is never handed the session
  const key = randomToken();
  const sub = (m[2] || "/").slice(1);
  if (sub && !cleanPath(sub)) return gone();
  const rest = sub.split("/").map(encodeURIComponent).join("/") + url.search;
  const src = `https://${CONTENT}/${m[1]}/${row.version}/${rest}`;
  const cfg = invited ? { id: m[1], key, path: rest } : { id: m[1], key };
  // the comments' places are on the page itself, not on a file of its
  if (!sub) cfg.main = true;
  const report = `mailto:${REPORT_TO}?subject=${encodeURIComponent("Report a shared page: " + m[1])}&body=${encodeURIComponent(shareURL(m[1]) + "\n\nWhat's wrong with it:\n")}`;
  const said = invited ? HIDDEN : row;
  const title = esc(said.title), desc = esc(said.description || "");
  const html = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>${title}</title>
${desc ? `<meta name="description" content="${desc}">\n<meta property="og:description" content="${desc}">\n<meta name="twitter:description" content="${desc}">\n` : ""}<meta property="og:title" content="${title}">
<meta property="og:type" content="website">
<meta property="og:url" content="${esc(shareURL(m[1]))}">
<meta property="og:image" content="${esc(shareURL(m[1]) + "/og.svg")}">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:title" content="${title}">
<meta name="robots" content="noindex">
<meta name="referrer" content="no-referrer">
${!invited ? `<link rel="alternate" type="application/json+oembed" href="${esc(SITE + "/api/oembed?url=" + encodeURIComponent(shareURL(m[1])))}">\n` : ""}<link rel="icon" href="${SITE}/favicon.png">
<style>
:root{color-scheme:light dark;--bg:#fff;--fg:#1d1d1f;--mute:#6e6e73;--line:rgba(0,0,0,.1)}
@media (prefers-color-scheme:dark){:root{--bg:#1c1c1e;--fg:#f5f5f7;--mute:#98989d;--line:rgba(255,255,255,.12)}}
html[data-theme="dark"]{color-scheme:dark;--bg:#1c1c1e;--fg:#f5f5f7;--mute:#98989d;--line:rgba(255,255,255,.12)}
html[data-theme="light"]{color-scheme:light;--bg:#fff;--fg:#1d1d1f;--mute:#6e6e73;--line:rgba(0,0,0,.1)}
html,body{margin:0;height:100%;background:var(--bg);color:var(--fg)}
body{display:flex;flex-direction:column;font:13px/1.4 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif}
header{flex:none;display:flex;align-items:center;gap:12px;height:40px;padding:0 16px;border-bottom:1px solid var(--line)}
h1{flex:1;min-width:0;margin:0;font-size:13px;font-weight:600;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
a,.me{color:var(--mute);text-decoration:none;white-space:nowrap;transition:color .15s ease}
a:hover,.me:hover{color:var(--fg)}
.brand{display:flex;align-items:center;gap:6px;color:var(--fg);font-weight:600}
.brand img{width:16px;height:16px}
@media (prefers-color-scheme:dark){.brand img{filter:invert(1)}}
html[data-theme="dark"] .brand img{filter:invert(1)}
html[data-theme="light"] .brand img{filter:none}
iframe{flex:1;width:100%;border:0;margin:0 auto;display:block}
${live ? LIVE_CSS : ""}${comments ? COMMENTS_CSS : ""}</style>
</head>
<body>
${embed ? "" : `<header><h1 title="${title}">${title}</h1>${live ? `<span class="peers" hidden></span><button class="follow-tag" type="button" hidden></button>${comments ? `<button class="cmt-btn" type="button" hidden></button>` : ""}${own ? `<button class="remix-btn" type="button" hidden>Remix</button><button class="qr-btn" type="button" hidden>QR</button>` : ""}<button class="more-btn" type="button" hidden aria-label="More">⋯</button><button class="me" type="button" hidden></button>` : ""}<a class="brand" href="${SITE}/" target="_blank" rel="noopener"><img src="${SITE}/img/magpie-small.svg" alt="">magpie</a><a class="report" href="${esc(report)}">Report</a></header>\n`}${comments && !embed ? `<div class="stage"><div class="view">` : ""}<iframe${invited ? "" : ` src="${esc(live ? src + "#magpie-share=" + key : src)}"`} title="${title}" sandbox="${SANDBOX}" allow="clipboard-write; fullscreen" referrerpolicy="no-referrer"></iframe>
${comments && !embed ? `<div class="pins"></div></div>${COMMENTS_MARKUP}</div>
` : ""}${live ? `<div class="more-menu" hidden><button class="theme-btn" type="button">Theme: Auto</button><button class="width-btn" type="button">Width: Full</button><button class="src-btn" type="button">View source</button><button class="access-btn" type="button" hidden>Manage access</button></div>
<div class="gate" hidden><div class="gate-card"><h2>Access required</h2><p class="gate-msg">This shared artifact is invite-only.</p><form class="gate-form"><input class="gate-note" maxlength="300" placeholder="Note for the owner (optional)"><button type="submit">Request access</button></form></div></div>
<div class="qr-modal" hidden><div class="qr-card"><div class="qr-svg"></div><div class="qr-url"></div><button class="qr-close" type="button">Close</button></div></div>
<div class="src-modal" hidden><div class="src-card"><div class="src-head"><strong class="src-title">Source</strong><div class="src-tabs"></div><button class="src-dl" type="button">Download HTML</button><button class="src-print" type="button">Print</button><button class="src-close" type="button">Close</button></div><pre class="src-code"></pre></div></div>
<div class="remix-modal" hidden><div class="remix-card"><h3>Remix in Magpie</h3><p class="remix-hint">Open directly in your local Magpie or copy the CLI command.</p><code class="remix-cmd"></code><div class="remix-acts"><a class="remix-open" href="#">Open in Magpie</a><button class="remix-copy" type="button">Copy CLI</button><button class="remix-dl" type="button">Download HTML</button><button class="remix-close" type="button">Close</button></div></div></div>
<div class="access-modal" hidden><div class="access-card"><div class="access-head"><strong>Share Access</strong><button class="access-close" type="button">Close</button></div><div class="access-body"></div></div></div>
<form class="sheet" hidden><input class="nm" maxlength="40" autocomplete="nickname" placeholder="Name others see" required><input class="em" type="email" maxlength="254" autocomplete="email" placeholder="Email, to sign in on any device" hidden><input class="cd" maxlength="6" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" placeholder="Code from the email" hidden><button type="submit">Join</button><button class="out" type="button" hidden>Sign out</button></form>
<script nonce="${nonce}">var __name = (f) => f, qrMatrix = ${qrMatrix.toString()}${comments ? `, talk = ${talk.toString()}` : ""};(${shell.toString()})(${JSON.stringify(cfg).replace(/</g, "\\u003c")})</script>
` : ""}</body>
</html>
`;
  return new Response(req.method === "HEAD" ? null : html, {
    headers: {
      "Content-Type": "text/html; charset=utf-8",
      // no-transform: Cloudflare injects its Web Analytics beacon into
      // HTML a worker answers, and skips a response that says this; a shared
      // page is served as its author wrote it, with nothing of the site run
      // in it
      "Cache-Control": "no-cache, no-transform",
      "Content-Security-Policy": `default-src 'none'; script-src 'nonce-${nonce}'; style-src 'unsafe-inline'; img-src ${SITE}; frame-src https://${CONTENT}; connect-src 'self' ${PAGES.replace(/^https:/, "wss:")}; base-uri 'none'; form-action 'none'${invited ? "; frame-ancestors 'none'" : ""}`,
      "X-Content-Type-Options": "nosniff",
      "Referrer-Policy": "no-referrer",
    },
  });
}

const LIVE_CSS = `.me,.cmt-btn,.remix-btn,.qr-btn,.follow-tag,.more-btn{flex:none;font:inherit;background:none;border:0;padding:0;color:var(--mute);cursor:pointer;white-space:nowrap}
.me:hover,.cmt-btn:hover,.remix-btn:hover,.qr-btn:hover,.follow-tag:hover,.more-btn:hover{color:var(--fg)}
.more-menu{position:fixed;top:44px;right:12px;z-index:4;display:flex;flex-direction:column;gap:2px;min-width:168px;padding:6px;border-radius:10px;background:var(--bg);border:1px solid var(--line);box-shadow:0 8px 28px rgba(0,0,0,.16)}
.more-menu[hidden]{display:none}
.more-menu button{font:inherit;text-align:left;padding:6px 10px;border:0;border-radius:6px;background:transparent;color:var(--fg);cursor:pointer}
.more-menu button:hover{background:var(--line)}
.more-menu button[hidden]{display:none}
.follow-tag{padding:2px 8px;border-radius:999px;border:1px solid var(--line);color:var(--fg);font-size:12px}
.peers{display:flex;align-items:center}
.peers button{display:grid;place-items:center;width:22px;height:22px;margin-left:-6px;border-radius:50%;border:2px solid var(--bg);background:var(--line);color:var(--fg);font-size:10px;font-weight:600;padding:0;cursor:pointer}
.peers button.on{outline:2px solid #0a84ff;outline-offset:1px}
.gate button,.qr-modal button,.src-modal button,.remix-modal button,.remix-open,.access-modal button{font:inherit;padding:5px 10px;border-radius:6px;border:1px solid var(--line);background:transparent;color:var(--fg);cursor:pointer;text-decoration:none}
.gate,.qr-modal,.src-modal,.remix-modal,.access-modal{position:fixed;inset:40px 0 0 0;z-index:3;display:grid;place-items:center;background:rgba(0,0,0,.45)}
.gate[hidden],.qr-modal[hidden],.src-modal[hidden],.remix-modal[hidden],.access-modal[hidden]{display:none}
.gate-card,.qr-card,.remix-card,.access-card{width:min(440px,92vw);max-height:84vh;overflow:auto;padding:20px;border-radius:12px;background:var(--bg);border:1px solid var(--line);display:flex;flex-direction:column;gap:10px}
.src-card{width:min(860px,94vw);height:min(78vh,680px);padding:14px;border-radius:12px;background:var(--bg);border:1px solid var(--line);display:flex;flex-direction:column;gap:10px}
.src-head,.access-head{display:flex;align-items:center;gap:8px;flex-wrap:wrap}
.src-tabs{display:flex;gap:6px;margin-right:auto;overflow:auto}
.src-tabs button.on{background:var(--fg);color:var(--bg);border-color:var(--fg)}
.src-code{flex:1;margin:0;padding:12px;overflow:auto;border:1px solid var(--line);border-radius:8px;font:12px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace;white-space:pre-wrap;word-break:break-word}
.remix-cmd{padding:8px 10px;border-radius:6px;border:1px solid var(--line);font:12px ui-monospace,monospace;word-break:break-all}
.remix-acts{display:flex;gap:8px;flex-wrap:wrap}
.remix-open{background:var(--fg);color:var(--bg);border-color:var(--fg)}
.access-row{display:flex;align-items:center;gap:8px;justify-content:space-between;padding:6px 0;border-top:1px solid var(--line);font-size:12px}
.access-card input,.access-card select{font:inherit;padding:5px 8px;border-radius:6px;border:1px solid var(--line);background:transparent;color:var(--fg)}
.gate-card h2,.remix-card h3{margin:0;font-size:16px}
.gate-card input{font:inherit;padding:6px 8px;border-radius:6px;border:1px solid var(--line);background:transparent;color:var(--fg)}
.qr-card{align-items:center;text-align:center}.qr-url{font-size:11px;color:var(--mute);word-break:break-all}
.sheet{position:fixed;top:44px;right:12px;z-index:4;display:flex;flex-wrap:wrap;gap:8px;width:240px;padding:12px;border-radius:10px;background:var(--bg);border:1px solid var(--line);box-shadow:0 8px 28px rgba(0,0,0,.16);transform-origin:top right;transition:opacity .18s cubic-bezier(.23,1,.32,1),transform .18s cubic-bezier(.23,1,.32,1)}
.sheet[hidden]{display:none}
.sheet.in{opacity:0;transform:scale(.95)}
.sheet input[hidden]{display:none}
.sheet input{flex:1 1 100%;font:inherit;padding:6px 8px;border-radius:6px;border:1px solid var(--line);background:transparent;color:var(--fg)}
.sheet button{font:inherit;padding:5px 12px;border-radius:6px;border:1px solid var(--line);background:transparent;color:var(--fg);cursor:pointer}
.sheet button[type=submit]{background:var(--fg);color:var(--bg);border-color:var(--fg)}
.sheet button:active{transform:scale(.97)}
@media (prefers-reduced-motion:reduce){.sheet{transition:opacity .18s ease}.sheet.in{transform:none}}
`;

// A QR code (ISO/IEC 18004) of text: byte mode, error correction M,
// versions 1 to 6, whose blocks are all of one length. Rows of booleans,
// true for a dark module; null when text is over 106 bytes. The page's
// script gets it as source, beside shell's, so it names nothing outside
// itself.
export function qrMatrix(text) {
  const bytes = new TextEncoder().encode(text);
  // by version: error correction codewords a block, blocks, data codewords a block
  const TABLE = [[10, 1, 16], [16, 1, 28], [26, 1, 44], [18, 2, 32], [24, 2, 43], [16, 4, 27]];
  const v = TABLE.findIndex(([, n, d]) => bytes.length + 2 <= n * d);
  if (v < 0) return null;
  const [ec, blocks, per] = TABLE[v], size = 21 + 4 * v;

  const bits = [];
  const put = (val, n) => { for (let i = n - 1; i >= 0; i--) bits.push((val >>> i) & 1); };
  put(4, 4);
  put(bytes.length, 8);
  for (const b of bytes) put(b, 8);
  put(0, 4);
  const data = [];
  for (let i = 0; i < bits.length; i += 8) data.push(parseInt(bits.slice(i, i + 8).join(""), 2));
  for (let pad = 0xec; data.length < blocks * per; pad ^= 0xec ^ 0x11) data.push(pad);

  // Reed-Solomon over GF(256), 0x11d
  const mul = (a, b) => { let r = 0; for (; b; b >>= 1) { if (b & 1) r ^= a; a = (a << 1) ^ ((a >> 7) * 0x11d); } return r; };
  let gen = [1];
  for (let i = 0, root = 1; i < ec; i++, root = mul(root, 2)) {
    const next = [...gen, 0];
    gen.forEach((g, j) => { next[j + 1] ^= mul(g, root); });
    gen = next;
  }
  const parts = Array.from({ length: blocks }, (_, i) => data.slice(i * per, (i + 1) * per));
  const checks = parts.map((part) => {
    const rem = Array(ec).fill(0);
    for (const b of part) {
      const f = b ^ rem.shift();
      rem.push(0);
      for (let j = 0; j < ec; j++) rem[j] ^= mul(gen[j + 1], f);
    }
    return rem;
  });
  const words = [];
  for (let i = 0; i < per; i++) for (const p of parts) words.push(p[i]);
  for (let i = 0; i < ec; i++) for (const c of checks) words.push(c[i]);

  const m = Array.from({ length: size }, () => Array(size).fill(null)); // null: a data module
  const square = (cx, cy, r, light) => {
    for (let y = Math.max(cy - r, 0); y <= Math.min(cy + r, size - 1); y++) for (let x = Math.max(cx - r, 0); x <= Math.min(cx + r, size - 1); x++) {
      m[y][x] = !light.includes(Math.max(Math.abs(x - cx), Math.abs(y - cy)));
    }
  };
  for (let i = 0; i < size; i++) m[6][i] = m[i][6] = i % 2 === 0;
  square(3, 3, 4, [2, 4]);
  square(size - 4, 3, 4, [2, 4]);
  square(3, size - 4, 4, [2, 4]);
  if (v) square(size - 7, size - 7, 2, [1]);
  const format = (to, mask) => {
    let rem = mask; // level M is 00
    for (let i = 0; i < 10; i++) rem = (rem << 1) ^ ((rem >> 9) * 0x537);
    const f = ((mask << 10) | rem) ^ 0x5412;
    for (let i = 0; i < 15; i++) {
      const on = ((f >> i) & 1) === 1;
      if (i < 8) { to[i < 6 ? i : i + 1][8] = on; to[8][size - 1 - i] = on; }
      else { to[8][i === 8 ? 7 : 14 - i] = on; to[size - 15 + i][8] = on; }
    }
    to[size - 8][8] = true;
  };
  format(m, 0);

  const MASKS = [(x, y) => (x + y) % 2, (x, y) => y % 2, (x) => x % 3, (x, y) => (x + y) % 3, (x, y) => (Math.floor(x / 3) + Math.floor(y / 2)) % 2,
    (x, y) => ((x * y) % 2) + ((x * y) % 3), (x, y) => (((x * y) % 2) + ((x * y) % 3)) % 2, (x, y) => (((x + y) % 2) + ((x * y) % 3)) % 2];
  const drawn = MASKS.map((flip, mask) => {
    const out = m.map((r) => r.slice());
    let i = 0;
    for (let right = size - 1; right > 0; right -= 2) {
      if (right === 6) right = 5; // the timing column
      const up = ((right + 1) & 2) === 0;
      for (let k = 0; k < size; k++) for (const x of [right, right - 1]) {
        const y = up ? size - 1 - k : k;
        if (m[y][x] !== null) continue;
        const bit = i < words.length * 8 && ((words[i >> 3] >> (7 - (i & 7))) & 1) === 1;
        i++;
        out[y][x] = bit !== (flip(x, y) === 0);
      }
    }
    format(out, mask);
    return out;
  });
  // the mask with the lowest penalty, as the standard scores it
  const penalty = (q) => {
    let score = 0, dark = 0;
    for (const lines of [q, q.map((_, x) => q.map((r) => r[x]))]) for (const line of lines) {
      const s = line.map((on) => (on ? "1" : "0")).join("");
      for (const run of s.match(/0{5,}|1{5,}/g) || []) score += run.length - 2;
      for (let i = 0; i + 11 <= size; i++) if (/^(10111010000|00001011101)/.test(s.slice(i, i + 11))) score += 40;
    }
    for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) {
      if (q[y][x]) dark++;
      if (y && x && q[y][x] === q[y - 1][x] && q[y][x] === q[y][x - 1] && q[y][x] === q[y - 1][x - 1]) score += 3;
    }
    return score + Math.floor(Math.abs((dark * 20) / (size * size) - 10)) * 10;
  };
  return drawn.map((q) => [penalty(q), q]).reduce((a, b) => (b[0] < a[0] ? b : a))[1];
}

// shell runs in the link's page of a live share, as its own script (its
// source is sent, so it reads nothing from here). It signs the viewer in
// by name, or by a code emailed to them when the site sends mail (the
// session's mail), opens a session (live.js), shows who else has the page open,
// and holds the one socket, which it relays to the frame:
//   frame → here  {magpie: "artifact-share", type: "hello", key, picks} + a port
//   on the port:
//   frame → here  {magpie: "artifact-share", type: "live", msg} a room message
//                 {magpie: "artifact-share", type: "bye"} as it goes
//   here → frame  {magpie: "artifact-share", type: "session", api, token, viewer, caps}
//                 {magpie: "artifact-share", type: "live", msg} from the socket,
//                 and {t: "open"} or {t: "closed"} as it comes and goes
// The session goes to a page that has a use for it (its caps). Comments on
// the link are on the same port, with a runtime that says picks, and say
// nothing of what is written or by whom:
//   here → frame  {type: "mode", on} to pick a place, {type: "pins", list} of
//                 {id, path, x, y}, {type: "reveal", path} to scroll to one
//   frame → here  {type: "compose", anchor, label, quote} the place picked,
//                 {type: "placed", map} where the pins are, {type: "hover"} and
//                 {type: "drag-box"} with a rect or null, {type: "escape"}
// The frame's origin is opaque, and a link in the frame opens another page
// in that same window, at the same opaque origin, so neither the origin
// nor the window tells the page's document from another. The frame is
// opened at #magpie-share=<key>; its runtime says the key with hello and
// hands over a port it made, and nothing is sent but on that port, which
// only that document holds. One that says hello without the key (the page
// reloaded itself, or another page) gets the frame opened again, at a new
// key.
// cfg is {id, key}, path for an invited share, and main when the frame is
// the share's index.html, the one file whose places a comment can name.
// The link's page runs shell's source alone, without the bundle's
// helpers: wrangler keeps names, so esbuild may name each inner function
// with __name, which the page's script defines as nothing.
export function shell(cfg) {
  const ID = cfg.id, TAG = "artifact-share", BAR = "~";
  const frame = document.querySelector("iframe");
  // the content's address: in the frame already, or for an invited share
  // (cfg.path) with the session, which says its title too
  let base = (frame.getAttribute("src") || "").split("#")[0];
  let key = cfg.key, reopened = [];
  const me = document.querySelector(".me"), peersEl = document.querySelector(".peers"), sheet = document.querySelector(".sheet");
  const field = sheet.querySelector(".nm"), mail = sheet.querySelector(".em"), digits = sheet.querySelector(".cd"), submit = sheet.querySelector("[type=submit]");
  // the sheet's words, in the viewer's language (the site's: en, zh,
  // zh-tw, ja, de)
  const WORDS = {
    en: ["Sign in", "Name others see", "Email, to sign in on any device", "Code from the email", "Join", "Save", "Send code", "Sign out", "Couldn't sign in; try again", "That isn't the code", "That code has ended; send a new one", "Too many tries; try again later", "That isn't an email address", "Couldn't send the code; try again later"],
    zh: ["登录", "别人看到的名字", "邮箱，在任何设备上登录", "邮件里的验证码", "加入", "保存", "发送验证码", "退出登录", "登录失败，请重试", "验证码不对", "验证码已失效，请重新发送", "尝试次数太多，请稍后再试", "这不是邮箱地址", "验证码没发出去，请稍后再试"],
    "zh-tw": ["登入", "別人看到的名字", "電子郵件，在任何裝置上登入", "郵件裡的驗證碼", "加入", "儲存", "傳送驗證碼", "登出", "登入失敗，請再試一次", "驗證碼不對", "驗證碼已失效，請重新傳送", "嘗試次數太多，請稍後再試", "這不是電子郵件地址", "驗證碼沒寄出去，請稍後再試"],
    ja: ["サインイン", "ほかの人に見える名前", "メール（どのデバイスでもサインイン）", "メールに届いたコード", "参加", "保存", "コードを送信", "サインアウト", "サインインできませんでした。もう一度お試しください", "コードが違います", "このコードは使えません。新しいコードを送ってください", "試行回数が多すぎます。しばらくしてからお試しください", "メールアドレスではありません", "コードを送れませんでした。しばらくしてからお試しください"],
    de: ["Anmelden", "Name, den andere sehen", "E-Mail, um dich überall anzumelden", "Code aus der E-Mail", "Beitreten", "Speichern", "Code senden", "Abmelden", "Anmelden fehlgeschlagen; versuch es noch einmal", "Das ist nicht der Code", "Der Code gilt nicht mehr; fordere einen neuen an", "Zu viele Versuche; versuch es später noch einmal", "Das ist keine E-Mail-Adresse", "Der Code konnte nicht gesendet werden; versuch es später noch einmal"],
  };
  const LANG = String((navigator.languages && navigator.languages[0]) || navigator.language || "en").toLowerCase();
  const lang = /^zh-(tw|hk|mo|hant)/.test(LANG) ? "zh-tw" : WORDS[LANG.split("-")[0]] ? LANG.split("-")[0] : "en";
  const [IN, NAME, MAIL, CODE, JOIN, SAVE, SEND, OUT, FAIL, WRONG, ENDED, BUSY, BAD, UNSENT] = WORDS[lang];
  field.placeholder = NAME;
  mail.placeholder = MAIL;
  digits.placeholder = CODE;
  sheet.querySelector(".out").textContent = OUT;
  document.querySelector(".report").textContent = { en: "Report", zh: "举报", "zh-tw": "檢舉", ja: "報告", de: "Melden" }[lang];
  let pending = null; // an emailed code's challenge, and the name typed
  // tab keeps what the browser won't (its cookies are blocked, or it has
  // no room) in this history entry: a page loaded again still has it, and
  // nothing but this site can read it
  const tab = {
    get: (k) => (history.state && history.state.magpie && history.state.magpie[k]) || null,
    set(k, v) {
      if (v == null && !tab.get(k)) return;
      const all = Object.assign({}, history.state && history.state.magpie);
      if (v == null) delete all[k];
      else all[k] = v;
      try {
        history.replaceState({ magpie: all }, "");
      } catch {}
    },
  };
  const store = {
    get(k) {
      try {
        return tab.get(k) || JSON.parse(localStorage.getItem(k) || "null");
      } catch {
        return null;
      }
    },
    set(k, v) {
      let kept = v == null;
      try {
        if (v == null) localStorage.removeItem(k);
        else localStorage.setItem(k, JSON.stringify(v));
        kept = true;
      } catch {}
      tab.set(k, kept ? null : v);
    },
  };
  // again loads the page again, with the words typed in the comments
  const again = () => {
    if (comments) comments.stay();
    location.reload();
  };
  const OWNER = "magpie.owner." + ID, VISITOR = "magpie.visitor";
  let code = (location.hash.match(/(?:^#|&)owner=([A-Za-z0-9_-]+)/) || [])[1] || "";
  let invite = (location.hash.match(/(?:^#|&)invite=([A-Za-z0-9_-]+)/) || [])[1] || "";
  if (code || invite) history.replaceState(history.state, "", location.pathname + location.search);
  const remixBtn = document.querySelector(".remix-btn"), qrBtn = document.querySelector(".qr-btn"), followTag = document.querySelector(".follow-tag");
  const moreBtn = document.querySelector(".more-btn"), moreMenu = document.querySelector(".more-menu");
  const themeBtn = document.querySelector(".theme-btn"), widthBtn = document.querySelector(".width-btn"), srcBtn = document.querySelector(".src-btn"), accessBtn = document.querySelector(".access-btn");
  const gate = document.querySelector(".gate"), qrModal = document.querySelector(".qr-modal"), srcModal = document.querySelector(".src-modal"), remixModal = document.querySelector(".remix-modal"), accessModal = document.querySelector(".access-modal");
  let session = null, port = null, ws = null, wait = 1000, timer = 0, renewal = 0, followingPeer = "", cachedBundle = null;
  let curTheme = store.get("magpie.share.theme") || "system";
  const WIDTHS = [0, 1280, 700, 400];
  let widthIdx = 0;
  const toFrame = (m) => port && port.postMessage(Object.assign({ magpie: TAG }, m));
  const applyTheme = () => {
    if (curTheme === "dark" || curTheme === "light") document.documentElement.dataset.theme = curTheme;
    else delete document.documentElement.dataset.theme;
    if (themeBtn) themeBtn.textContent = "Theme: " + (curTheme === "dark" ? "Dark" : curTheme === "light" ? "Light" : "Auto");
    toFrame({ type: "theme", theme: curTheme });
  };
  const applyWidth = () => {
    const px = WIDTHS[widthIdx] || 0;
    frame.style.maxWidth = px ? px + "px" : "";
    if (widthBtn) widthBtn.textContent = "Width: " + (px ? px + "px" : "Full");
  };
  if (moreBtn && moreMenu) {
    moreBtn.addEventListener("click", (e) => { e.stopPropagation(); moreMenu.hidden = !moreMenu.hidden; });
    addEventListener("pointerdown", (e) => !moreMenu.hidden && !moreMenu.contains(e.target) && e.target !== moreBtn && (moreMenu.hidden = true));
    addEventListener("keydown", (e) => { if (e.key === "Escape" && !moreMenu.hidden) moreMenu.hidden = true; });
  }
  applyTheme();
  // a page with no use for a session isn't told who is looking at it
  const give = () => {
    if (session && Object.keys(session.caps || {}).length) toFrame({ type: "session", api: session.api, token: session.token, viewer: session.viewer, caps: session.caps, sampleEnabled: !!session.sampleEnabled });
    toFrame({ type: "theme", theme: curTheme });
  };
  const drop = () => {
    if (port) port.close();
    port = null;
    if (comments) comments.bye();
  };
  // the comments, on a link that takes them (linkcomments.js, whose talk
  // the page has beside this)
  const comments = document.querySelector(".cmt-btn") && window.talk({ id: ID, lang, toFrame, tab, signIn: () => show(true) });

  // the page's address as a QR code; null when it is too long for one
  function drawQR(text) {
    const rows = window.qrMatrix(text);
    if (!rows) return null;
    const NS = "http://www.w3.org/2000/svg", n = rows.length + 8; // 4 modules of quiet zone
    const pic = document.createElementNS(NS, "svg"), path = document.createElementNS(NS, "path");
    for (const [k, v] of [["width", 184], ["height", 184], ["viewBox", `-4 -4 ${n} ${n}`], ["shape-rendering", "crispEdges"], ["role", "img"], ["aria-label", "QR"]]) pic.setAttribute(k, v);
    pic.style.cssText = "background:#fff;border-radius:8px";
    path.setAttribute("fill", "#000");
    path.setAttribute("d", rows.flatMap((r, y) => r.map((on, x) => (on ? `M${x} ${y}h1v1h-1z` : ""))).join(""));
    pic.append(path);
    return pic;
  }

  async function fetchBundle() {
    if (cachedBundle) return cachedBundle;
    const ok = store.get(OWNER);
    const r = await fetch("/api/shares/" + ID + "/bundle", ok ? { headers: { "X-Owner-Key": ok } } : undefined).catch(() => null);
    if (!r || !r.ok) return null;
    cachedBundle = await r.json().catch(() => null);
    return cachedBundle;
  }
  function b64Text(b64) {
    try { return new TextDecoder().decode(Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))); } catch { return ""; }
  }
  async function downloadHTML() {
    const b = await fetchBundle();
    const idx = b && Array.isArray(b.files) ? b.files.find((f) => f.path === "index.html") : null;
    if (!idx) return;
    const blob = new Blob([b64Text(idx.contentBase64)], { type: "text/html;charset=utf-8" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = (document.title || ID).replace(/[^A-Za-z0-9_.-]+/g, "-") + ".html";
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1500);
  }
  if (themeBtn) {
    themeBtn.addEventListener("click", () => {
      curTheme = curTheme === "system" ? "dark" : curTheme === "dark" ? "light" : "system";
      store.set("magpie.share.theme", curTheme);
      applyTheme();
    });
  }
  if (widthBtn) {
    widthBtn.addEventListener("click", () => { widthIdx = (widthIdx + 1) % WIDTHS.length; applyWidth(); });
  }
  if (srcBtn && srcModal) {
    srcBtn.addEventListener("click", async () => {
      if (moreMenu) moreMenu.hidden = true;
      srcModal.hidden = false;
      const codeEl = srcModal.querySelector(".src-code"), tabsEl = srcModal.querySelector(".src-tabs");
      codeEl.textContent = "Loading…"; tabsEl.replaceChildren();
      const b = await fetchBundle();
      if (!b || !Array.isArray(b.files)) { codeEl.textContent = "Source unavailable for this share."; return; }
      const showFile = (f, btn) => {
        for (const x of tabsEl.querySelectorAll("button")) x.classList.toggle("on", x === btn);
        codeEl.textContent = b64Text(f.contentBase64);
      };
      b.files.forEach((f, i) => {
        const tb = document.createElement("button"); tb.type = "button"; tb.textContent = f.path;
        tb.addEventListener("click", () => showFile(f, tb));
        tabsEl.append(tb);
        if (i === 0) showFile(f, tb);
      });
    });
    srcModal.querySelector(".src-dl").addEventListener("click", downloadHTML);
    srcModal.querySelector(".src-print").addEventListener("click", () => { try { frame.contentWindow.print(); } catch { window.print(); } });
    srcModal.querySelector(".src-close").addEventListener("click", () => { srcModal.hidden = true; });
  }
  if (remixBtn && remixModal) {
    remixBtn.addEventListener("click", () => {
      const pageUrl = location.origin + "/a/" + ID;
      const cmd = "magpie artifacts import " + pageUrl;
      remixModal.querySelector(".remix-cmd").textContent = cmd;
      remixModal.querySelector(".remix-open").href = "magpie://artifacts/import?url=" + encodeURIComponent(pageUrl);
      remixModal.hidden = false;
    });
    remixModal.querySelector(".remix-copy").addEventListener("click", async (e) => {
      const cmd = remixModal.querySelector(".remix-cmd").textContent;
      try { if (navigator.clipboard && navigator.clipboard.writeText) await navigator.clipboard.writeText(cmd); } catch {}
      e.target.textContent = "Copied";
      setTimeout(() => { e.target.textContent = "Copy CLI"; }, 1400);
    });
    remixModal.querySelector(".remix-dl").addEventListener("click", downloadHTML);
    remixModal.querySelector(".remix-close").addEventListener("click", () => { remixModal.hidden = true; });
  }
  if (accessBtn && accessModal) {
    const loadAccess = async () => {
      const body = accessModal.querySelector(".access-body");
      body.textContent = "Loading…";
      const ok = store.get(OWNER);
      if (!ok) { body.textContent = "Owner session required."; return; }
      const r = await fetch("/api/shares/" + ID + "/access", { headers: { "X-Owner-Key": ok } }).catch(() => null);
      if (!r || !r.ok) { body.textContent = "Could not load access settings."; return; }
      const st = await r.json();
      body.replaceChildren();
      const mkBtn = (label, fn) => { const b = document.createElement("button"); b.type = "button"; b.textContent = label; b.addEventListener("click", fn); return b; };
      const modeRow = document.createElement("div"); modeRow.className = "access-row";
      modeRow.append(document.createTextNode("Visibility: " + st.access), mkBtn(st.access === "invited" ? "Switch to Anyone" : "Switch to Invite-only", async () => {
        await send("/api/shares/" + ID + "/access", { owner: ok, access: st.access === "invited" ? "anyone" : "invited" }, "PATCH");
        loadAccess();
      }));
      body.append(modeRow);
      const linkRow = document.createElement("div"); linkRow.className = "access-row";
      linkRow.append(document.createTextNode("Invite links (" + (st.links || []).length + ")"), mkBtn("New 1-time link", async () => {
        const lr = await send("/api/shares/" + ID + "/links", { owner: ok, role: st.defaultRole || "interact", maxUses: 1 }, "POST");
        if (lr && lr.ok) {
          const lj = await lr.json();
          // as it is sent to someone: the page's title in front of the
          // address, on one line
          const name = document.title.replace(/\s+/g, " ").trim();
          try { if (navigator.clipboard) await navigator.clipboard.writeText(name && name !== "Untitled" ? name + " " + lj.url : lj.url); } catch {}
        }
        loadAccess();
      }));
      body.append(linkRow);
      for (const rq of (st.requests || []).filter((x) => x.status === "pending")) {
        const rr = document.createElement("div"); rr.className = "access-row";
        rr.append(document.createTextNode((rq.name || rq.visitor) + (rq.note ? ": " + rq.note : "")), mkBtn("Approve", async () => {
          await send("/api/shares/" + ID + "/requests/" + encodeURIComponent(rq.id), { owner: ok, decision: "approve", role: st.defaultRole || "interact" }, "POST");
          loadAccess();
        }), mkBtn("Deny", async () => {
          await send("/api/shares/" + ID + "/requests/" + encodeURIComponent(rq.id), { owner: ok, decision: "deny" }, "POST");
          loadAccess();
        }));
        body.append(rr);
      }
      for (const ac of st.acl || []) {
        const ar = document.createElement("div"); ar.className = "access-row";
        ar.append(document.createTextNode((ac.label || ac.subject) + " (" + ac.role + ")"), mkBtn("Remove", async () => {
          await send("/api/shares/" + ID + "/access", { owner: ok, remove: ac.subject }, "PATCH");
          loadAccess();
        }));
        body.append(ar);
      }
    };
    accessBtn.addEventListener("click", () => { if (moreMenu) moreMenu.hidden = true; accessModal.hidden = false; loadAccess(); });
    accessModal.querySelector(".access-close").addEventListener("click", () => { accessModal.hidden = true; });
  }
  if (qrBtn && qrModal) {
    qrBtn.addEventListener("click", () => {
      const u = location.origin + "/a/" + ID;
      qrModal.querySelector(".qr-svg").replaceChildren(...[drawQR(u)].filter(Boolean));
      qrModal.querySelector(".qr-url").textContent = u;
      qrModal.hidden = false;
    });
    qrModal.querySelector(".qr-close").addEventListener("click", () => { qrModal.hidden = true; });
  }
  if (followTag) {
    followTag.addEventListener("click", () => { followingPeer = ""; followTag.hidden = true; showPeers(); });
  }
  if (gate) {
    gate.querySelector(".gate-form").addEventListener("submit", async (e) => {
      e.preventDefault();
      const v = store.get(VISITOR);
      if (!v) return show(true);
      const note = gate.querySelector(".gate-note").value.trim();
      const r = await send("/api/shares/" + ID + "/requests", { visitor: v.key, note });
      if (r && r.ok) gate.querySelector(".gate-msg").textContent = "Access request sent to the owner.";
    });
  }

  async function open() {
    const v = store.get(VISITOR);
    let r;
    try {
      r = await fetch("/api/shares/" + ID + "/session", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ visitor: v && v.key, owner: store.get(OWNER) || undefined, code: code || undefined, invite: invite || undefined }),
      });
    } catch {
      return later(open);
    }
    code = "";
    invite = "";
    if (r.status === 404) return again();
    if (r.status === 403) {
      // shown before, and not to be seen any more
      if (base) return again();
      if (gate) gate.hidden = false;
      me.textContent = (v && v.name) || IN;
      me.hidden = false;
      return;
    }
    if (!r.ok) return later(open);
    const got = await r.json();
    // access changed since this page was made: it is made again. An
    // invited share's content is at the address its session says, others'
    // at the one the page came with.
    if (base ? !!got.content && !base.startsWith(got.content) : !got.content) return again();
    if (gate) gate.hidden = true;
    session = got;
    if (!base) {
      const h = document.querySelector("h1");
      document.title = h.textContent = h.title = frame.title = got.title;
      base = got.content + cfg.path;
      frame.src = base + "#magpie-share=" + key;
    }
    if (moreBtn) moreBtn.hidden = false;
    if (accessBtn) accessBtn.hidden = !session.viewer.owner;
    if (remixBtn) remixBtn.hidden = false;
    if (qrBtn) qrBtn.hidden = false;
    if (session.ownerKey) store.set(OWNER, session.ownerKey);
    if (v && !session.viewer.id) store.set(VISITOR, null); // a visitor no more
    else if (v && !v.signed && !session.viewer.owner && !session.viewer.guest) store.set(VISITOR, Object.assign({}, v, { signed: true }));
    bar();
    give();
    if (comments && !session.comments) comments.off();
    else if (comments) comments.session(session);
    // the token ends at exp: a new one ten minutes before, and a socket
    // that carries it (the old one's claims end with it)
    clearTimeout(renewal);
    renewal = setTimeout(open, Math.max(60000, (session.exp || 0) - Date.now() - 600000));
    if (ws) {
      ws.onclose = null;
      ws.close();
      ws = null;
      seen.clear();
      showPeers();
      toFrame({ type: "live", msg: { t: "closed" } });
    }
    connect();
  }
  // lapsed: the token is past or about to be, so a socket can't open on it
  const lapsed = () => !session || (session.exp || 0) - Date.now() < 60000;
  function later(fn) {
    clearTimeout(timer);
    timer = setTimeout(fn, wait);
    wait = Math.min(wait * 2, 30000);
  }

  function connect() {
    if (session.socket === false) return comments && comments.down();
    let up = false;
    const url = (location.protocol === "https:" ? "wss://" : "ws://") + location.host + "/api/shares/" + ID + "/rt/live?t=" + encodeURIComponent(session.commentToken || session.token);
    try {
      ws = new WebSocket(url);
    } catch {
      return later(connect);
    }
    ws.onopen = () => {
      up = true;
      wait = 1000;
      if (session.viewer.id) ws.send(JSON.stringify({ t: "join", room: BAR }));
      toFrame({ type: "live", msg: { t: "open" } });
      if (comments) comments.up();
    };
    ws.onmessage = (e) => {
      let m;
      try {
        m = JSON.parse(e.data);
      } catch {
        return;
      }
      if (m.t === "version") return again();
      if (m.t === "comments") {
        // the owner asked for comments on a page opened without, or
        // stopped them
        if (m.on && !(comments && session.comments)) return again();
        if (comments) typeof m.on === "boolean" ? m.on || comments.off() : comments.heard(m);
        return;
      }
      if (m.room === BAR) return heard(m);
      toFrame({ type: "live", msg: m });
    };
    ws.onclose = (e) => {
      ws = null;
      seen.clear();
      showPeers();
      toFrame({ type: "live", msg: { t: "closed" } });
      if (comments) comments.down();
      if (e.code === 4000) return again();
      if (e.code === 4001) return again();
      // refused at once: the session may have been ended, so another is
      // asked for
      if (e.code === 4002 || lapsed() || !up) return later(open);
      later(connect);
    };
  }

  function reopen() {
    // at most three times a minute: a page that loses its key at once
    // isn't loaded over and over
    const now = Date.now();
    reopened = reopened.filter((t) => now - t < 60000);
    if (reopened.length >= 3) return;
    reopened.push(now);
    const b = new Uint8Array(18);
    crypto.getRandomValues(b);
    key = btoa(String.fromCharCode(...b)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
    frame.src = base + "#magpie-share=" + key;
  }
  addEventListener("message", (e) => {
    if (e.source !== frame.contentWindow || !e.data || e.data.magpie !== TAG || e.data.type !== "hello") return;
    drop();
    if (e.data.key !== key || !e.ports[0]) return reopen();
    port = e.ports[0];
    port.onmessage = (p) => {
      const d = p.data;
      if (!d || d.magpie !== TAG || p.target !== port) return;
      if (d.type === "bye") return drop();
      if (d.type !== "live") return comments && comments.framed(d);
      const m = d.msg;
      if (!m || typeof m !== "object" || m.room === BAR || !ws || ws.readyState !== 1) return;
      ws.send(JSON.stringify(m));
    };
    give();
    if (ws && ws.readyState === 1) toFrame({ type: "live", msg: { t: "open" } });
    if (comments) comments.hello(!!e.data.picks && !!cfg.main);
  });

  // who else has the page open, by the names they signed in with
  const seen = new Map();
  function heard(m) {
    if (m.t === "joined") {
      seen.clear();
      for (const p of m.peers) if (!p.sameTab) seen.set(p.peer, p.presence || {});
    } else if (m.t === "peer" && !m.peer.sameTab) seen.set(m.peer.peer, m.peer.presence || {});
    else if (m.t === "gone") seen.delete(m.peer);
    showPeers();
  }
  function showPeers() {
    const names = new Map();
    for (const [pid, p] of seen.entries()) names.set((p.owner ? "o:" : "v:") + (p.name || ""), Object.assign({ peer: pid }, p));
    peersEl.replaceChildren();
    const all = [...names.values()];
    for (const p of all.slice(0, 4)) {
      const s = document.createElement("button");
      s.type = "button";
      s.className = followingPeer === p.peer ? "on" : "";
      s.textContent = ([...(p.name || "?")][0] || "?").toUpperCase();
      s.title = "Follow " + (p.name || "viewer");
      s.addEventListener("click", () => {
        followingPeer = followingPeer === p.peer ? "" : p.peer;
        if (followTag) {
          followTag.hidden = !followingPeer;
          followTag.textContent = followingPeer ? "Following " + (p.name || "viewer") + " ×" : "";
        }
        showPeers();
      });
      peersEl.append(s);
    }
    if (all.length > 4) {
      const s = document.createElement("button");
      s.type = "button";
      s.textContent = "+" + (all.length - 4);
      peersEl.append(s);
    }
    peersEl.hidden = !all.length;
  }

  function bar() {
    const v = session.viewer;
    me.textContent = v.name || IN;
    me.hidden = false;
  }
  // the sheet's two steps: a name, and an email for a guest when the
  // site sends mail; then the emailed code
  function step(code) {
    const v = store.get(VISITOR);
    if (!code) pending = null;
    field.hidden = !!code;
    field.required = !code;
    mail.hidden = !!code || !(session && session.mail) || !!(v && v.signed);
    digits.hidden = !code;
    digits.required = !!code;
    digits.value = "";
    label();
    (code ? digits : field).focus();
  }
  function label() {
    const v = store.get(VISITOR);
    submit.textContent = pending ? JOIN : !mail.hidden && mail.value.trim() ? SEND : v ? SAVE : JOIN;
  }
  mail.addEventListener("input", label);
  function show(on) {
    if (on === !sheet.hidden) return;
    if (!on) return (sheet.hidden = true);
    const v = store.get(VISITOR);
    field.value = (v && v.name) || "";
    mail.value = "";
    sheet.querySelector(".out").hidden = !v && !store.get(OWNER);
    sheet.classList.add("in");
    sheet.hidden = false;
    step(false);
    requestAnimationFrame(() => requestAnimationFrame(() => sheet.classList.remove("in")));
  }
  me.addEventListener("click", () => show(sheet.hidden));
  addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || e.isComposing) return;
    if (!sheet.hidden) show(false);
    else if (comments) comments.esc();
  });
  addEventListener("pointerdown", (e) => !sheet.hidden && !sheet.contains(e.target) && e.target !== me && show(false));
  const say = (input, words) => {
    input.setCustomValidity(words);
    input.reportValidity();
    input.addEventListener("input", () => input.setCustomValidity(""), { once: true });
  };
  const send = (path, body, method, key) =>
    fetch(path, {
      method: method || "POST",
      headers: Object.assign({ "Content-Type": "application/json" }, key ? { Authorization: "Bearer " + key } : {}),
      body: JSON.stringify(body),
    }).catch(() => null);
  const why = async (r) => String(((r && (await r.json().catch(() => null))) || {}).error || "");
  sheet.addEventListener("submit", async (e) => {
    e.preventDefault();
    const v = store.get(VISITOR);
    if (pending) {
      // the code back: this device's guest, if it is one, keeps its id
      const r = await send("/api/visitors/email/verify", { challenge: pending.challenge, code: digits.value.trim(), name: pending.name, visitor: (v && v.key) || undefined });
      if (!r || !r.ok) {
        if (r && r.status === 400 && /ended/.test(await why(r))) {
          step(false);
          return say(mail, ENDED);
        }
        return say(digits, !r ? FAIL : r.status === 429 ? BUSY : r.status === 400 ? WRONG : FAIL);
      }
      const got = await r.json();
      store.set(VISITOR, { key: got.key, name: got.name, signed: true });
      return again();
    }
    const name = field.value.trim();
    if (!name) return;
    const address = !mail.hidden && mail.value.trim();
    if (address) {
      const r = await send("/api/visitors/email", { email: address, lang: LANG });
      if (!r || !r.ok) return say(mail, r && r.status === 400 ? BAD : r && r.status === 429 ? BUSY : UNSENT);
      pending = { challenge: (await r.json()).challenge, name };
      return step(true);
    }
    const r = await send(v ? "/api/visitors/me" : "/api/visitors", { name }, v ? "PATCH" : "POST", v && v.key);
    if (!r || !r.ok) return say(field, FAIL);
    const got = await r.json();
    store.set(VISITOR, { key: v ? v.key : got.key, name: got.name, signed: !!(v && v.signed) });
    if (comments && session && session.comments) comments.named();
    again();
  });
  sheet.querySelector(".out").addEventListener("click", async () => {
    const v = store.get(VISITOR);
    // a signed-in device's key ends here; the account stays
    if (v && v.signed) await fetch("/api/visitors/me", { method: "DELETE", headers: { Authorization: "Bearer " + v.key } }).catch(() => null);
    store.set(VISITOR, null);
    store.set(OWNER, null);
    again();
  });

  open();
}

// content answers every request to the content host: a version's file,
// in the sandbox, at /<id>/<version>/<path>. An invited share's is at
// /<id>/<version>-<key>/<path>, the key in the session of who may see it
// (live.js contentKey), so what the page names beside itself has it too.
// The page's server code is no file of it here (servercode.js).
export async function content(req, env) {
  const url = new URL(req.url);
  const m = url.pathname.match(/^\/([a-z2-7]{16})\/([1-9][0-9]{0,8})(?:-([A-Za-z0-9_-]{32}))?\/(.*)$/);
  if (req.method !== "GET" && req.method !== "HEAD") return new Response("not found", { status: 404 });
  const b = url.pathname.match(/^\/_blob\/([a-z2-7]{32})$/);
  if (b) return blobContent(req, env, b[1]);
  const bare = url.pathname.match(/^\/([a-z2-7]{16})\/?$/);
  if (bare) return Response.redirect(shareURL(bare[1]), 302);
  if (!m) return new Response("not found", { status: 404 });
  const [, id, n, key] = m;
  let path;
  try {
    path = m[4] === "" ? PAGE : decodeURIComponent(m[4]);
  } catch {
    return new Response("not found", { status: 404 });
  }
  if (path.endsWith("/")) path += PAGE;
  if (!cleanPath(path)) return new Response("not found", { status: 404 });
  // opened at the top, out of the frame: the link's page shows it, with
  // the bar
  if (req.headers.get("Sec-Fetch-Dest") === "document") {
    const sub = path === PAGE ? "" : "/" + path.split("/").map(encodeURIComponent).join("/");
    return Response.redirect(shareURL(id) + sub + url.search, 302);
  }
  if (!env.SHARES_DB || !env.SHARES) return new Response("not found", { status: 404 });
  await schema(env.SHARES_DB);
  // a page taken down, or a version since replaced, is served no more,
  // whatever of its files is still being deleted
  const row = await env.SHARES_DB.prepare("SELECT version, access, epoch, caps FROM shares WHERE id = ?1").bind(id).first();
  const invited = row?.access === "invited";
  if (!row || row.version !== +n || (invited && !(await Live.opens(env, id, row, key)))) return new Response("not found", { status: 404, headers: { "Cache-Control": "no-store" } });
  const obj = serverCode(capsOf(row), path) ? null : await env.SHARES.get(`${id}/${n}/${path}`);
  if (!obj) return new Response("not found", { status: 404 });
  return new Response(req.method === "HEAD" ? null : obj.body, {
    headers: {
      "Content-Type": typeOf(path),
      // a version's files never change: a new version is a new address
      "Cache-Control": `${invited ? "private" : "public"}, max-age=3600, no-transform`,
      "Content-Security-Policy": `sandbox ${SANDBOX}`,
      "X-Content-Type-Options": "nosniff",
      "Referrer-Policy": "no-referrer",
      "Cross-Origin-Resource-Policy": "cross-origin",
      "Access-Control-Allow-Origin": "*",
    },
  });
}

// blobContent serves an asset at /_blob/<id>, from the share holding it,
// as magpie's artifactBlob does: its own type, and opened as a document
// sandboxed (no scripts, not even an SVG's), a PDF left to the browser.
// The page names it from the content host's root, where no share's key is:
// an asset's id, 160 random bits that only the page's own files and data
// say, is what opens an invited share's.
async function blobContent(req, env, aid) {
  if (!env.SHARES_DB || !env.SHARES) return new Response("not found", { status: 404 });
  await schema(env.SHARES_DB);
  const row = await env.SHARES_DB.prepare("SELECT b.share, b.type, s.access FROM blobs b JOIN shares s ON s.id = b.share WHERE b.id = ?1 AND b.type != ''").bind(aid).first();
  if (!row) return new Response("not found", { status: 404, headers: { "Cache-Control": "no-store" } });
  const obj = await env.SHARES.get(`${row.share}/_blob/${aid}`);
  if (!obj) return new Response("not found", { status: 404, headers: { "Cache-Control": "no-store" } });
  const h = {
    "Content-Type": row.type,
    "Cache-Control": `${row.access === "invited" ? "private" : "public"}, max-age=3600, no-transform`,
    "X-Content-Type-Options": "nosniff",
    "Referrer-Policy": "no-referrer",
    "Cross-Origin-Resource-Policy": "cross-origin",
    "Access-Control-Allow-Origin": "*",
  };
  if (row.type !== "application/pdf")
    h["Content-Security-Policy"] = "sandbox; default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; font-src 'self'; media-src 'self'";
  return new Response(req.method === "HEAD" ? null : obj.body, { headers: h });
}

// prune drops the addresses' counts from before the hour before
export async function prune(env, now = Date.now()) {
  const db = env.SHARES_DB;
  if (!db) return;
  await schema(db);
  await db.prepare("DELETE FROM asks WHERE hour < ?1").bind(Math.floor(now / 36e5) - 1).run();
}
