// Shared instructions and rules: a magpie user's instructions or rule,
// served to anyone with its link, and listed in its market when its author
// chose to list it. It works as shared routing groups do (groups.js), whose
// helpers it uses.
//
// What is shared is the text the Library's Share gives: a rule
// ({magpie: "rule", version: 1, rule: {name, paths, body}}) or instructions
// ({magpie: "instructions", version: 1, instructions: {name, text, subs?}}),
// with a title, a description and an author's name beside it. Only those fields
// are kept; anything else in the rule or the instructions is dropped, and a
// text holding what looks like a key or a token is turned away.
//
// <kind> below is rules or instructions. Ids are one set for both kinds.
//
//   - POST /api/library/<kind> shares one: {title, description, author,
//     public, item}. It answers {id, url, token, version}; the token is
//     given this once, and kept here only hashed.
//   - PUT /api/library/<kind>/<id>, with Authorization: Bearer <token>, puts
//     a new version up in its place, at the same link.
//   - DELETE /api/library/<kind>/<id>, with the token (or the site's admin
//     token, SHARE_ADMIN), takes it down for good.
//   - GET /api/library/<kind>/<id> is one, with its users and likes; GET
//     /api/library/<kind>?sort=top|hot|liked|new&q=&page= the listed ones
//     of that kind, a page at a time, in groups.js's orders; GET
//     /api/library/<kind>?ids=a,b the version of each of these, listed or
//     not.
//   - POST /api/library/report {id, items} is the app's daily report of the
//     shared rules and instructions it has imported and still has, both
//     kinds in one list, under its random install id: an item's users are
//     the ids that reported it in the last seven days.
//   - POST /api/library/like {id, item, on, web} likes one, once an id, or
//     takes the like back. The app's like counts it as a user too; a like
//     from the item's page (web: true) is only a like.
//   - usemagpie.ai/r/<id> is a rule's page and /i/<id> instructions', with
//     Open in magpie (magpie://rule?id=<id>, magpie://instructions?id=<id>);
//     /rules and /instructions are the markets.
//
// SHARES_DB (D1) holds them in lib_shares, their users in lib_uses and
// likes in lib_likes, and each address's asks in the asks table groups.js
// and shares.js keep too, under hashes of their own.

import { mdHTML, mdPlain } from "./md.js";
import { json, refuse, sha256, randomID, randomToken, randomNonce, same, held, day, edge, bodyOf, esc, langOf, HEART, THEME, COPY, headers, addColumns, madeOnce, SORTS, indexTag } from "./groups.js";

const SITE = "https://usemagpie.ai";
export const KINDS = ["rules", "instructions"];
// MARK is what the item says it is, for each kind
export const MARK = { rules: "rule", instructions: "instructions" };
const PATH = { rules: "r", instructions: "i" };
const SCHEME = { rules: "rule", instructions: "instructions" };
export const MAX_BODY = 256 << 10;
export const MAX_TEXT = 100000;
export const MAX_PATHS = 50;
export const MAX_SUBS = 50;
const MAX_PATH = 500;
const MAX_NAME = 80; // instructions' name
const MAX_SUB_NAME = 120; // sub-rule path in bytes, matching library.maxSubName
export const RATE = 20; // shares and updates an address makes in an hour
export const ASK_RATE = 60; // reports and likes an address makes in an hour
export const PER_PAGE = 24;
export const MOST = 50; // items in one ids= ask
export const MOST_REPORT = 100; // items in one report
const EXCERPT = 280;
const MAX_TITLE = 80;
const MAX_DESCRIPTION = 300;
const MAX_AUTHOR = 40;
const MAX_QUERY = 60;
const ID = /^[a-z2-7]{12}$/;
const DEVICE = /^[0-9a-f]{32}$/;
const RULE_NAME = /^[a-z0-9][a-z0-9_-]{0,63}$/;
const MAIN_NAMES = new Set(["agents.md", "claude.md", "gemini.md"]);
const WIN_DEV = /^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\.|$)/i;
const SUB_SEG = /^[\p{L}\p{N}._-]+$/u;
const WEEK = 7 * 864e5;
const KEEP = 30 * 864e5;
const REPORT_TO = "yetoneful@gmail.com";
// as groups.js: the words beside an item are shown on the site's pages,
// so they carry no links
const LINK = /https?:\/\/|www\.|[a-z0-9-]+\.(com|net|org|io|ai|cn|xyz|top|cc|me|app|dev|co|vip|pro|site|shop|link)\b/i;
// what reads as a key or a token in the text: an OpenAI or Anthropic key
// (not the end of a word like "task-"), a GitHub token, an AWS key id, a
// Slack token, a private key
const SECRET = /(?<![A-Za-z0-9])sk-[A-Za-z0-9_-]{20,}|ghp_[A-Za-z0-9]{30,}|github_pat_|AKIA[0-9A-Z]{16}|xox[baprs]-|-----BEGIN [A-Z ]*PRIVATE KEY-----/;

const SCHEMA = [
  "CREATE TABLE IF NOT EXISTS lib_shares (id TEXT PRIMARY KEY, kind TEXT NOT NULL, token TEXT NOT NULL, title TEXT NOT NULL, description TEXT NOT NULL, author TEXT NOT NULL, public INTEGER NOT NULL, name TEXT NOT NULL, paths TEXT NOT NULL, text TEXT NOT NULL, subs TEXT NOT NULL DEFAULT '[]', excerpt TEXT NOT NULL, chars INTEGER NOT NULL, version INTEGER NOT NULL, created INTEGER NOT NULL, updated INTEGER NOT NULL)",
  "CREATE INDEX IF NOT EXISTS lib_shares_listed ON lib_shares (kind, public, created)",
  "CREATE INDEX IF NOT EXISTS lib_shares_canonical ON lib_shares (kind, title, author, updated, id) WHERE public = 1",
  "CREATE TABLE IF NOT EXISTS lib_uses (device TEXT NOT NULL, sid TEXT NOT NULL, day TEXT NOT NULL, PRIMARY KEY (device, sid))",
  "CREATE INDEX IF NOT EXISTS lib_uses_day ON lib_uses (day)",
  "CREATE INDEX IF NOT EXISTS lib_uses_sid ON lib_uses (sid, day)",
  "CREATE TABLE IF NOT EXISTS lib_likes (device TEXT NOT NULL, sid TEXT NOT NULL, PRIMARY KEY (device, sid))",
  "CREATE INDEX IF NOT EXISTS lib_likes_sid ON lib_likes (sid)",
  "CREATE TABLE IF NOT EXISTS asks (who TEXT NOT NULL, hour INTEGER NOT NULL, n INTEGER NOT NULL, PRIMARY KEY (who, hour))",
];
// columns added since the tables were made, as groups.js's: the day a
// user first reported an item and the day a like was given, for Most
// popular
const COLUMNS = [
  ["lib_uses", "first", "TEXT"],
  ["lib_likes", "day", "TEXT"],
  ["lib_shares", "subs", "TEXT"],
];
// the tables are made once an isolate, for each database it is given
const made = new WeakSet();
const schema = (db) => madeOnce(made, db, async () => {
  await db.batch(SCHEMA.map((s) => db.prepare(s)));
  await addColumns(db, COLUMNS);
});

const heldShare = (db, req, now) => held(db, req, now, "magpie-lib:", RATE);
const heldAsk = (db, req, now) => held(db, req, now, "magpie-lib-asks:", ASK_RATE);

export const itemURL = (kind, id) => `${SITE}/${PATH[kind]}/${id}`;

async function authorized(req, env, row) {
  const m = (req.headers.get("Authorization") || "").match(/^Bearer\s+(\S+)$/);
  if (!m) return false;
  if (env.SHARE_ADMIN && same(m[1], env.SHARE_ADMIN)) return true;
  return same(await sha256(m[1]), row.token);
}

// clean is text with control characters and the marks that turn text
// around gone, on one line
const clean = (s) => s.replace(/[\r\n\t]+/g, " ").replace(/[\0-\x1f\x7f‎‏‪-‮⁦-⁩]/g, "").trim();
const count = (s) => [...s].length;

// words is a title, description or author as kept, at most max long, or an
// error
function words(v, max, name, need) {
  if (v == null) v = "";
  if (typeof v !== "string") return { error: `${name} is text` };
  const s = clean(v);
  if (need && !s) return { error: `a shared item needs a ${name}` };
  if (count(s) > max) return { error: `a ${name} is at most ${max} characters` };
  if (LINK.test(s)) return { error: "no links in a shared item's words" };
  return { s };
}

// excerptOf is the start of a text read as words (its markdown's marks
// gone), its whitespace runs one space
function excerptOf(s) {
  return [...mdPlain(s).replace(/\s+/g, " ").trim()].slice(0, EXCERPT).join("");
}
// HEAD is as much of a text as its excerpt is read from: enough for
// EXCERPT characters of words under a lot of marks
const HEAD = 4000;

// textOf is a rule's body or instructions' text as kept, or an error
function textOf(v, name) {
  if (typeof v !== "string" || !v.trim()) return { error: `${name} is needed, as text` };
  if (count(v) > MAX_TEXT) return { error: `${name} is at most ${MAX_TEXT} characters` };
  if (SECRET.test(v)) return { error: "the text holds what looks like a key or token; take it out first" };
  return { s: v };
}

// subNameOf mirrors internal/library.checkSubName: up to two folders deep,
// relative .md path, no hidden/traversal/Windows-device/main-rule names.
function subNameOf(raw) {
  if (typeof raw !== "string") return { error: "a sub-rule's name is text" };
  const parts = raw
    .trim()
    .replaceAll("\\", "/")
    .split("/")
    .map((p) => p.trim().replace(/\s+/g, "-"))
    .filter(Boolean);
  if (!parts.length) return { error: "a sub-rule needs a name" };
  if (!/\.md$/i.test(parts[parts.length - 1])) parts[parts.length - 1] += ".md";
  const n = parts.join("/");
  if (parts.length > 3) return { error: `sub-rule ${n}: at most two folders deep` };
  if (new TextEncoder().encode(n).length > MAX_SUB_NAME) return { error: `sub-rule ${n}: the name is too long` };
  if (parts.length === 1 && MAIN_NAMES.has(n.toLowerCase())) return { error: `sub-rule ${n}: that is the main rule's name` };
  for (const p of parts) {
    if (p.startsWith(".") || WIN_DEV.test(p)) return { error: `sub-rule ${n}: ${p} can't be a file's name` };
    if (!SUB_SEG.test(p)) return { error: `sub-rule ${n}: letters, digits, . _ and - only` };
  }
  return { name: n };
}

function subsOfInput(raw, mainChars) {
  if (raw == null) return { subs: [], chars: mainChars };
  if (!Array.isArray(raw) || raw.length > MAX_SUBS) return { error: `instructions' sub-rules are an array of at most ${MAX_SUBS} entries` };
  const subs = [];
  const seen = new Set();
  let chars = mainChars;
  for (const entry of raw) {
    if (!entry || typeof entry !== "object" || Array.isArray(entry)) return { error: "each sub-rule is an object" };
    const nm = subNameOf(entry.name);
    if (nm.error) return nm;
    const key = nm.name.toLowerCase();
    if (seen.has(key)) return { error: `duplicate sub-rule ${nm.name}` };
    seen.add(key);
    if (typeof entry.text !== "string") return { error: `sub-rule ${nm.name}'s text is text` };
    if (SECRET.test(entry.text)) return { error: "the text holds what looks like a key or token; take it out first" };
    chars += count(entry.text);
    if (chars > MAX_TEXT) return { error: `instructions' text is at most ${MAX_TEXT} characters` };
    subs.push({ name: nm.name, text: entry.text });
  }
  return { subs, chars };
}

// read reads a shared item of kind from the request: its words, whether
// it is listed, and the item's fields as kept, or an error to answer with
async function read(req, kind) {
  const big = { error: `a shared item is at most ${MAX_BODY >> 10} KB`, status: 413 };
  if (+(req.headers.get("Content-Length") || 0) > MAX_BODY) return big;
  const raw = await req.text();
  if (new TextEncoder().encode(raw).length > MAX_BODY) return big;
  let b;
  try {
    b = JSON.parse(raw);
  } catch {
    return { error: "the body isn't JSON", status: 400 };
  }
  if (!b || typeof b !== "object" || Array.isArray(b)) return { error: "the body isn't a JSON object", status: 400 };
  const bad = (error) => ({ error, status: 400 });
  const title = words(b.title, MAX_TITLE, "title", true);
  if (title.error) return bad(title.error);
  const description = words(b.description, MAX_DESCRIPTION, "description");
  if (description.error) return bad(description.error);
  const author = words(b.author, MAX_AUTHOR, "author");
  if (author.error) return bad(author.error);
  const it = b.item;
  const mark = MARK[kind];
  if (!it || typeof it !== "object" || Array.isArray(it) || it.magpie !== mark) return bad(`item isn't ${kind === "rules" ? "a rule" : "instructions"} magpie shared (magpie: "${mark}")`);
  if (it.version !== 1) return bad("item's version is 1");
  const inner = it[mark];
  if (!inner || typeof inner !== "object" || Array.isArray(inner)) return bad(`item.${mark} isn't an object`);
  let name, paths = [], subs = [], text, chars = 0;
  if (kind === "rules") {
    if (typeof inner.name !== "string" || !RULE_NAME.test(inner.name)) return bad("a rule's name is 1 to 64 of a-z, 0-9, - and _, starting with a letter or digit");
    name = inner.name;
    if (inner.paths != null) {
      if (!Array.isArray(inner.paths) || inner.paths.length > MAX_PATHS) return bad(`a rule's paths are at most ${MAX_PATHS} patterns`);
      for (const p of inner.paths) if (typeof p !== "string" || p.length > MAX_PATH) return bad(`a rule's path is a pattern of at most ${MAX_PATH} characters`);
      paths = inner.paths.filter((p) => p.trim());
    }
    text = textOf(inner.body, "a rule's body");
    if (text.error) return bad(text.error);
    chars = count(text.s);
  } else {
    if (inner.name != null && typeof inner.name !== "string") return bad("instructions' name is text");
    name = clean(inner.name || "");
    if (count(name) > MAX_NAME) return bad(`instructions' name is at most ${MAX_NAME} characters`);
    text = textOf(inner.text, "instructions' text");
    if (text.error) return bad(text.error);
    const gotSubs = subsOfInput(inner.subs, count(text.s));
    if (gotSubs.error) return bad(gotSubs.error);
    subs = gotSubs.subs;
    chars = gotSubs.chars;
  }
  return {
    title: title.s,
    description: description.s,
    author: author.s,
    public: b.public === true ? 1 : 0,
    name,
    paths: JSON.stringify(paths),
    subs: JSON.stringify(subs),
    text: text.s,
    excerpt: excerptOf(text.s),
    chars,
  };
}

function pathsOf(r) {
  try {
    const p = JSON.parse(r.paths);
    return Array.isArray(p) ? p : [];
  } catch {
    return [];
  }
}

function subsOf(r) {
  if (!r.subs) return [];
  try {
    const a = JSON.parse(r.subs);
    if (!Array.isArray(a)) return [];
    return a.filter((x) => x && typeof x.name === "string" && typeof x.text === "string").map((x) => ({ name: x.name, text: x.text }));
  } catch {
    return [];
  }
}

// itemOf is a kept item as the app shares it, built again from its fields
function itemOf(kind, r) {
  if (kind === "rules") {
    const rule = { name: r.name };
    const paths = pathsOf(r);
    if (paths.length) rule.paths = paths;
    rule.body = r.text;
    return { magpie: "rule", version: 1, rule };
  }
  const instructions = { name: r.name, text: r.text };
  const subs = subsOf(r);
  if (subs.length) instructions.subs = subs;
  return { magpie: "instructions", version: 1, instructions };
}

// counted is each item's users this week and its likes
const COUNTED = `(SELECT COUNT(*) FROM lib_uses u WHERE u.sid = s.id AND u.day >= ?1) AS uses, (SELECT COUNT(*) FROM lib_likes l WHERE l.sid = s.id) AS likes`;
// popular is how many began to use an item or liked it in the week to
// ?1, the day a week ago; a row from before the days were kept is as new
// as its item when the item was shared since then
const popular = (now) => {
  const fresh = `s.created >= ${Math.floor(now - WEEK)}`;
  return `(SELECT COUNT(*) FROM lib_uses u WHERE u.sid = s.id AND u.day >= ?1 AND (u.first >= ?1 OR (u.first IS NULL AND ${fresh}))) + (SELECT COUNT(*) FROM lib_likes l WHERE l.sid = s.id AND (l.day >= ?1 OR (l.day IS NULL AND ${fresh}))) AS hot`;
};
// ORDER is each sort's order, as groups.js's: the most used this week,
// the most new users and likes this week, the most liked, the newest
const ORDER = {
  top: "uses DESC, likes DESC, s.updated DESC",
  hot: "hot DESC, uses DESC, likes DESC, s.created DESC",
  liked: "likes DESC, uses DESC, s.updated DESC",
  new: "s.created DESC",
};

// listed is a page of the listed items of kind in sort's order (ORDER),
// matching q if there is one
export async function listed(db, kind, { sort = "top", q = "", page = 0 } = {}, now = Date.now()) {
  const args = [day(now - WEEK), kind];
  let where = "s.kind = ?2 AND s.public = 1";
  if (q) {
    args.push("%" + q.toLowerCase().replace(/[\\%_]/g, (c) => "\\" + c) + "%");
    where += " AND (lower(s.title) LIKE ?3 ESCAPE '\\' OR lower(s.description) LIKE ?3 ESCAPE '\\' OR lower(s.name) LIKE ?3 ESCAPE '\\' OR lower(s.text) LIKE ?3 ESCAPE '\\' OR lower(coalesce(s.subs, '')) LIKE ?3 ESCAPE '\\')";
  }
  const order = ORDER[sort] || ORDER.top;
  const { results } = await db
    .prepare(`SELECT s.id, s.title, s.description, s.author, s.version, s.updated, s.created, s.name, s.paths, substr(s.text, 1, ${HEAD}) AS head, s.chars, ${COUNTED}${sort === "hot" ? ", " + popular(now) : ""} FROM lib_shares s WHERE ${where} ORDER BY ${order} LIMIT ${PER_PAGE + 1} OFFSET ${page * PER_PAGE}`)
    .bind(...args)
    .all();
  return {
    items: results.slice(0, PER_PAGE).map((r) => ({
      id: r.id,
      url: itemURL(kind, r.id),
      title: r.title,
      description: r.description,
      author: r.author,
      version: r.version,
      updated: r.updated,
      name: r.name,
      ...(kind === "rules" ? { paths: pathsOf(r) } : {}),
      excerpt: excerptOf(r.head), // from the text, as excerpts kept before they were read as words weren't
      chars: r.chars,
      uses: r.uses,
      likes: r.likes,
    })),
    more: results.length > PER_PAGE,
  };
}

// As in groups.js, compare whole public shares. Before sub-rules, subs
// was absent and those rows read back with NULL in its place.
const CANONICAL = `, CASE WHEN s.public = 1 THEN (
  SELECT d.id FROM lib_shares d WHERE d.public = 1 AND d.kind = s.kind AND d.title = s.title AND d.author = s.author
    AND d.description = s.description AND d.name = s.name AND d.paths = s.paths
    AND d.text = s.text AND coalesce(d.subs, '[]') = coalesce(s.subs, '[]')
  ORDER BY d.updated, d.id LIMIT 1
) END AS canonical`;

// one is an item of kind with its users and likes, or null
async function one(db, kind, id, now, forPage = false) {
  return (await db.prepare(`SELECT s.*, ${COUNTED}${forPage ? CANONICAL : ""} FROM lib_shares s WHERE s.id = ?2 AND s.kind = ?3`).bind(day(now - WEEK), id, kind).first()) || null;
}

// the list's query, as read: sort, q and page, cleaned
function query(url) {
  const p = url.searchParams;
  const sort = SORTS.includes(p.get("sort")) ? p.get("sort") : "top";
  const q = (p.get("q") || "").replace(/[\0-\x1f\x7f]/g, "").trim().slice(0, MAX_QUERY);
  const page = Math.min(Math.max(parseInt(p.get("page") || "0", 10) || 0, 0), 1000);
  return { sort, q, page };
}

// api answers /api/library and what is under it, or null for another path
export async function api(req, env, ctx, now = Date.now()) {
  const url = new URL(req.url);
  const path = url.pathname;
  if (path !== "/api/library" && !path.startsWith("/api/library/")) return null;
  const db = env.SHARES_DB;
  if (!db) return refuse(503, "sharing isn't set up here");
  await schema(db);
  if (path === "/api/library/report") {
    if (req.method !== "POST") return refuse(405, "POST reports the rules and instructions an app has");
    return report(req, db, now);
  }
  if (path === "/api/library/like") {
    if (req.method !== "POST") return refuse(405, "POST likes a rule or instructions");
    return like(req, db, now);
  }
  const m = path.match(/^\/api\/library\/(rules|instructions)(?:\/([a-z2-7]{12}))?$/);
  if (!m) return refuse(404, "no such path");
  const kind = m[1];
  if (!m[2]) {
    if (req.method === "POST") return create(req, env, db, kind, now);
    if (req.method !== "GET" && req.method !== "HEAD") return refuse(405, `POST shares ${kind}, GET lists them`);
    if (url.searchParams.has("ids")) {
      const ids = [...new Set((url.searchParams.get("ids") || "").split(",").map((s) => s.trim()).filter(Boolean))];
      if (ids.length > MOST || ids.some((id) => !ID.test(id))) return refuse(400, `ids is at most ${MOST} ids, comma-separated`);
      if (!ids.length) return json({ items: [] });
      const { results } = await db
        .prepare("SELECT id, version, title, updated FROM lib_shares WHERE kind = ?1 AND id IN (SELECT value FROM json_each(?2))")
        .bind(kind, JSON.stringify(ids))
        .all();
      return json({ items: results.map((r) => ({ id: r.id, version: r.version, title: r.title, updated: r.updated })) });
    }
    const qy = query(url);
    const key = new Request(`${SITE}/api/library/${kind}?sort=${qy.sort}&q=${encodeURIComponent(qy.q)}&page=${qy.page}`);
    const hit = await edge()?.match(key);
    if (hit) return hit;
    const res = json(await listed(db, kind, qy, now), 200, "public, max-age=300");
    if (edge()) ctx.waitUntil(edge().put(key, res.clone()));
    return res;
  }
  const id = m[2];
  const goneMsg = `no such shared ${kind === "rules" ? "rule" : "instructions"}: it was taken down`;
  if (req.method === "GET" || req.method === "HEAD") {
    const r = await one(db, kind, id, now);
    if (!r) return refuse(404, goneMsg);
    return json(
      {
        id,
        url: itemURL(kind, id),
        kind,
        title: r.title,
        description: r.description,
        author: r.author,
        public: !!r.public,
        version: r.version,
        created: r.created,
        updated: r.updated,
        item: itemOf(kind, r),
        uses: r.uses,
        likes: r.likes,
      },
      200,
      "public, max-age=60",
    );
  }
  if (req.method !== "PUT" && req.method !== "DELETE") return refuse(405, "PUT updates a shared item, DELETE takes it down");
  const row = await db.prepare("SELECT token, version FROM lib_shares WHERE id = ?1 AND kind = ?2").bind(id, kind).first();
  if (!row) return refuse(404, goneMsg);
  if (!(await authorized(req, env, row))) return refuse(403, "that isn't this item's token");
  if (req.method === "DELETE") {
    await db.batch([
      db.prepare("DELETE FROM lib_shares WHERE id = ?1").bind(id),
      db.prepare("DELETE FROM lib_uses WHERE sid = ?1").bind(id),
      db.prepare("DELETE FROM lib_likes WHERE sid = ?1").bind(id),
    ]);
    return json({ deleted: true });
  }
  if (await heldShare(db, req, now)) return refuse(429, `at most ${RATE} shares or updates an hour; try again later`);
  const v = await read(req, kind);
  if (v.error) return refuse(v.status, v.error);
  const n = row.version + 1;
  const done = await db
    .prepare("UPDATE lib_shares SET version = ?1, title = ?2, description = ?3, author = ?4, public = ?5, name = ?6, paths = ?7, text = ?8, subs = ?9, excerpt = ?10, chars = ?11, updated = ?12 WHERE id = ?13 AND version = ?14")
    .bind(n, v.title, v.description, v.author, v.public, v.name, v.paths, v.text, v.subs, v.excerpt, v.chars, now, id, row.version)
    .run();
  if (!done.meta?.changes) return refuse(409, "the item changed while this update went up; try again");
  return json({ id, url: itemURL(kind, id), version: n });
}

async function create(req, env, db, kind, now) {
  if (await heldShare(db, req, now)) return refuse(429, `at most ${RATE} shares or updates an hour; try again later`);
  const v = await read(req, kind);
  if (v.error) return refuse(v.status, v.error);
  const token = randomToken();
  const hash = await sha256(token);
  // an id is new across both kinds; one already taken is drawn again
  for (let i = 0; i < 3; i++) {
    const id = randomID();
    const done = await db
      .prepare("INSERT INTO lib_shares (id, kind, token, title, description, author, public, name, paths, text, subs, excerpt, chars, version, created, updated) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, 1, ?14, ?14) ON CONFLICT (id) DO NOTHING")
      .bind(id, kind, hash, v.title, v.description, v.author, v.public, v.name, v.paths, v.text, v.subs, v.excerpt, v.chars, now)
      .run();
    if (done.meta?.changes) return json({ id, url: itemURL(kind, id), token, version: 1 }, 201);
  }
  return refuse(503, "no free id; try again");
}

// report keeps the items an app reported as used by it today, and drops
// the ones it no longer has. The ids go as one JSON value: D1 binds at
// most 100 values to a statement.
async function report(req, db, now) {
  const b = await bodyOf(req);
  if (!b || typeof b.id !== "string" || !DEVICE.test(b.id)) return refuse(400, "id is the app's install id, 32 hex digits");
  const list = b.items ?? [];
  if (!Array.isArray(list) || list.length > MOST_REPORT || list.some((g) => typeof g !== "string" || !ID.test(g)))
    return refuse(400, `items is at most ${MOST_REPORT} shared rules' and instructions' ids`);
  if (await heldAsk(db, req, now)) return refuse(429, `at most ${ASK_RATE} asks an hour; try again later`);
  const ids = [...new Set(list)];
  let have = [];
  if (ids.length) {
    const { results } = await db.prepare("SELECT id FROM lib_shares WHERE id IN (SELECT value FROM json_each(?1))").bind(JSON.stringify(ids)).all();
    have = results.map((r) => r.id);
  }
  const today = day(now);
  await db.batch([
    db.prepare("DELETE FROM lib_uses WHERE device = ?1 AND sid NOT IN (SELECT value FROM json_each(?2))").bind(b.id, JSON.stringify(have)),
    ...have.map((s) => db.prepare("INSERT INTO lib_uses (device, sid, day, first) VALUES (?1, ?2, ?3, ?3) ON CONFLICT (device, sid) DO UPDATE SET day = ?3").bind(b.id, s, today)),
  ]);
  return json({ ok: true });
}

// like likes an item for an app or a page's reader, or takes the like
// back; an app's like counts it as using the item too
async function like(req, db, now) {
  const b = await bodyOf(req);
  if (!b || typeof b.id !== "string" || !DEVICE.test(b.id)) return refuse(400, "id is the app's install id, 32 hex digits");
  if (typeof b.item !== "string" || !ID.test(b.item)) return refuse(400, "item is a shared rule's or instructions' id");
  if (await heldAsk(db, req, now)) return refuse(429, `at most ${ASK_RATE} asks an hour; try again later`);
  const there = await db.prepare("SELECT id FROM lib_shares WHERE id = ?1").bind(b.item).first();
  if (!there) return refuse(404, "no such shared item: it was taken down");
  await db.batch(
    b.on === false
      ? [db.prepare("DELETE FROM lib_likes WHERE device = ?1 AND sid = ?2").bind(b.id, b.item)]
      : [
          db.prepare("INSERT OR IGNORE INTO lib_likes (device, sid, day) VALUES (?1, ?2, ?3)").bind(b.id, b.item, day(now)),
          ...(b.web === true
            ? []
            : [db.prepare("INSERT INTO lib_uses (device, sid, day, first) VALUES (?1, ?2, ?3, ?3) ON CONFLICT (device, sid) DO UPDATE SET day = ?3").bind(b.id, b.item, day(now))]),
        ],
  );
  const row = await db.prepare("SELECT COUNT(*) AS n FROM lib_likes WHERE sid = ?1").bind(b.item).first();
  return json({ likes: row?.n ?? 0 });
}

// prune drops users not reported in a month and the addresses' counts
// from before the hour before
export async function prune(env, now = Date.now()) {
  const db = env.SHARES_DB;
  if (!db) return;
  await schema(db);
  await db.batch([
    db.prepare("DELETE FROM lib_uses WHERE day < ?1").bind(day(now - KEEP)),
    db.prepare("DELETE FROM asks WHERE hour < ?1").bind(Math.floor(now / 36e5) - 1),
  ]);
}

// The pages: a rule's (/r/<id>), instructions' (/i/<id>) and the markets
// (/rules, /instructions), in English, Chinese or Japanese, as ?lang= or
// the browser asks.

const T = {
  en: {
    open: "Open in magpie", download: "Don’t have magpie? Download it", by: "by {}", name: "Name", paths: "Only for files", subs: "Sub-rules",
    uses: "{} using it", likes: "{} likes", copy: "Copy", copied: "Copied", report: "Report", like: "Like", chars: "{} characters",
    search: "Search by name or text", go: "Search", top: "Popular", fresh: "New", none: "Nothing here yet.", next: "More",
  },
  zh: {
    open: "在 magpie 中打开", download: "还没有 magpie？下载", by: "作者 {}", name: "名称", paths: "仅用于文件", subs: "子规则",
    uses: "{} 人在用", likes: "{} 赞", copy: "复制", copied: "已复制", report: "举报", like: "赞", chars: "{} 字",
    search: "按名称或内容搜索", go: "搜索", top: "最热", fresh: "最新", none: "这里还没有内容。", next: "更多",
  },
  ja: {
    open: "magpie で開く", download: "magpie をお持ちでない方はダウンロード", by: "作成者 {}", name: "名前", paths: "対象ファイル", subs: "サブルール",
    uses: "{} 人が使用中", likes: "{} いいね", copy: "コピー", copied: "コピーしました", report: "報告", like: "いいね", chars: "{} 文字",
    search: "名前または本文で検索", go: "検索", top: "人気", fresh: "新着", none: "まだありません。", next: "次へ",
  },
};
// K is what each kind's pages call it
const K = {
  rules: {
    en: { word: "Rule", gallery: "Rules", gallerySub: "Rules magpie users shared. Open one in magpie to add it.", more: "More rules", gone: "This rule isn’t shared any more.", desc: "A rule for magpie: {}", fine: "magpie shows the rule before it adds it." },
    zh: { word: "规则", gallery: "规则市场", gallerySub: "magpie 用户分享的规则。在 magpie 中打开即可添加。", more: "更多规则", gone: "这条规则已不再分享。", desc: "magpie 规则：{}", fine: "magpie 会先显示规则内容，再添加。" },
    ja: { word: "ルール", gallery: "ルール", gallerySub: "magpie ユーザーが共有したルール。magpie で開くと追加できます。", more: "他のルール", gone: "このルールは共有されていません。", desc: "magpie のルール：{}", fine: "magpie は追加する前にルールの内容を表示します。" },
  },
  instructions: {
    en: { word: "Instructions", gallery: "Instructions", gallerySub: "Instructions magpie users shared. Open them in magpie to add them.", more: "More instructions", gone: "These instructions aren’t shared any more.", desc: "Instructions for magpie: {}", fine: "magpie shows the instructions before it adds them." },
    zh: { word: "指令", gallery: "指令市场", gallerySub: "magpie 用户分享的指令。在 magpie 中打开即可添加。", more: "更多指令", gone: "这份指令已不再分享。", desc: "magpie 指令：{}", fine: "magpie 会先显示指令内容，再添加。" },
    ja: { word: "指示", gallery: "指示", gallerySub: "magpie ユーザーが共有した指示。magpie で開くと追加できます。", more: "他の指示", gone: "この指示は共有されていません。", desc: "magpie の指示：{}", fine: "magpie は追加する前に指示の内容を表示します。" },
  },
};
const LANG_NAMES = { en: "en", zh: "zh-CN", ja: "ja" };
const fill = (s, v) => s.replace("{}", v);

const STYLE = `
body { min-height: 100vh; min-height: 100dvh; display: flex; flex-direction: column; }
.stage { flex: 1; display: grid; place-items: center; padding: 48px 16px 64px; }
.card { width: 100%; max-width: 720px; background: var(--card); border: 1px solid var(--line); border-radius: 20px; box-shadow: var(--shadow); padding: 34px 30px 26px; }
.mark { display: flex; justify-content: center; margin-bottom: 20px; }
.mark .tile { width: 52px; height: 52px; border-radius: 14px; border: 1px solid var(--line); display: grid; place-items: center; background: var(--bg); }
.mark .tile img { width: 30px; height: 30px; }
h1 { font-size: 23px; letter-spacing: -.02em; line-height: 1.25; margin: 0 0 6px; font-weight: 660; overflow-wrap: anywhere; text-align: center; }
.sub { color: var(--ink3); font-size: 14px; margin: 0 0 8px; text-align: center; overflow-wrap: anywhere; }
.desc { color: var(--ink2); font-size: 15px; margin: 8px 0 0; text-align: center; overflow-wrap: anywhere; }
dl { margin: 22px 0 0; border-top: 1px solid var(--line); }
dl > div { display: grid; grid-template-columns: 110px minmax(0, 1fr); gap: 12px; padding: 10px 0; border-bottom: 1px solid var(--line); font-size: 14px; }
dt { color: var(--ink3); }
dd { margin: 0; color: var(--ink); overflow-wrap: anywhere; }
.m { display: inline-block; font: 12.5px/1.6 ui-monospace, SFMono-Regular, Menlo, monospace; border: 1px solid var(--line); border-radius: 999px; padding: 0 8px; margin: 2px 4px 2px 0; color: var(--ink2); overflow-wrap: anywhere; }
.sec { margin: 22px 0 0; }
.sec > h2 { font-size: 12.5px; font-weight: 600; color: var(--ink3); margin: 0 0 10px; display: flex; gap: 6px; align-items: center; }
.sec > h2 span { font-weight: 400; }
.sec > h2 .btn { margin-left: auto; height: 28px; font-size: 13px; padding: 0 12px; }
pre { max-height: 520px; overflow: auto; font-size: 12.5px; line-height: 1.55; background: var(--bg); border: 1px solid var(--line); border-radius: 10px; padding: 12px 14px; margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.md { max-height: 560px; overflow: auto; background: var(--bg); border: 1px solid var(--line); border-radius: 10px; padding: 14px 18px; font-size: 14.5px; line-height: 1.7; color: var(--ink); overflow-wrap: anywhere; }
.md > :first-child { margin-top: 0; }
.md > :last-child { margin-bottom: 0; }
.md :is(h2, h3, h4, h5, h6) { margin: 18px 0 6px; line-height: 1.35; font-weight: 640; letter-spacing: -.01em; color: var(--ink); text-wrap: balance; }
.md h2 { font-size: 17px; }
.md h3 { font-size: 15.5px; }
.md :is(h4, h5, h6) { font-size: 14.5px; }
.md p { margin: 0 0 10px; }
.md :is(ul, ol) { margin: 0 0 10px; padding-left: 22px; }
.md li { margin: 2px 0; }
.md li > :is(ul, ol) { margin: 2px 0 4px; }
.md li::marker { color: var(--ink3); }
.md strong { font-weight: 640; }
.md code { font: 12.5px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace; background: var(--card); border: 1px solid var(--line); border-radius: 5px; padding: 0 4px; }
.md pre { max-height: none; background: var(--card); margin: 0 0 10px; }
.md pre code { background: none; border: 0; padding: 0; }
.md blockquote { margin: 0 0 10px; padding: 0 0 0 12px; border-left: 2px solid var(--line); color: var(--ink2); }
.md hr { border: 0; border-top: 1px solid var(--line); margin: 14px 0; }
.md .md-table { overflow-x: auto; margin: 0 0 10px; }
.md table { border-collapse: collapse; font-size: 13.5px; }
.md :is(th, td) { border: 1px solid var(--line); padding: 5px 10px; text-align: left; vertical-align: top; }
.md th { font-weight: 620; }
.md .md-url { color: var(--ink3); font-size: 13px; }
.actions { display: grid; gap: 10px; margin-top: 24px; }
.actions .btn { width: 100%; height: 44px; }
@media (min-width: 640px) { .actions { grid-template-columns: 1fr 1fr; } }
.counts { display: flex; justify-content: center; align-items: center; gap: 12px; color: var(--ink3); font-size: 13px; margin: 14px 0 0; }
.like { display: inline-flex; align-items: center; gap: 6px; height: 28px; padding: 0 11px 0 9px; border: 1px solid var(--line); border-radius: 999px; background: none; font: inherit; color: var(--ink2); font-variant-numeric: tabular-nums; cursor: pointer; transition: border-color .15s ease, color .15s ease, transform .12s cubic-bezier(.23, 1, .32, 1); }
.like svg { width: 15px; height: 15px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linejoin: round; }
.like[aria-pressed="true"] { border-color: var(--ink3); color: var(--ink); }
.like[aria-pressed="true"] svg { fill: currentColor; }
.like.pop svg { animation: pop .28s cubic-bezier(.23, 1, .32, 1); }
@keyframes pop { from { transform: scale(.8); } }
.like:active { transform: scale(.97); }
@media (hover: hover) and (pointer: fine) { .like:hover { border-color: var(--ink3); color: var(--ink); } }
@media (prefers-reduced-motion: reduce) { .like.pop svg { animation: none; } .like:active { transform: none; } }
.fine { color: var(--ink3); font-size: 12.5px; margin: 18px 0 0; line-height: 1.55; text-align: center; }
.fine a, .foot a { color: var(--ink2); text-decoration: none; }
.fine a:hover, .foot a:hover { color: var(--ink); }
.foot { text-align: center; font-size: 13px; color: var(--ink3); padding: 0 16px 28px; }
.wide { max-width: 760px; }
.find { display: flex; gap: 8px; margin: 20px 0 14px; }
.find input { flex: 1; min-width: 0; height: 38px; border: 1px solid var(--line); border-radius: 10px; background: var(--bg); color: var(--ink); font: inherit; font-size: 14px; padding: 0 12px; }
.find .btn { height: 38px; font-size: 14px; }
.tabs { display: flex; gap: 16px; font-size: 14px; margin: 0 0 6px; }
.tabs a { color: var(--ink3); text-decoration: none; padding: 4px 0; }
.tabs a[aria-current] { color: var(--ink); font-weight: 600; }
.list { border-top: 1px solid var(--line); }
.g { display: block; padding: 14px 4px; border-bottom: 1px solid var(--line); text-decoration: none; color: var(--ink); transition: background-color .15s ease; }
@media (hover: hover) and (pointer: fine) { .g:hover { background: var(--bg); } }
.g b { font-weight: 600; font-size: 15px; overflow-wrap: anywhere; }
.g .by { color: var(--ink3); font-size: 13px; margin-left: 6px; }
.g .c { margin-top: 6px; }
.g .x { margin: 6px 0 0; color: var(--ink2); font-size: 13.5px; line-height: 1.5; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
.g .n { color: var(--ink3); font-size: 12.5px; margin-top: 6px; }
.empty { color: var(--ink3); text-align: center; padding: 28px 0; }
.next { display: block; text-align: center; margin: 16px 0 0; color: var(--ink2); text-decoration: none; font-size: 14px; }
@media (max-width: 480px) { .card { padding: 28px 20px 22px; border-radius: 16px; } dl > div { grid-template-columns: 1fr; gap: 4px; } }
`;

function shell({ lang, title, description, nonce, canonical, og, body, script = "" }) {
  return `<!doctype html>
<html lang="${LANG_NAMES[lang]}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${title}</title>
<meta name="description" content="${description}">
<meta name="color-scheme" content="light dark">
<meta name="theme-color" content="#fafafa">
${indexTag(canonical)}
<script nonce="${nonce}">${THEME}</script>
<link rel="icon" href="/favicon.png" type="image/png">
<link rel="stylesheet" href="/docs.css">
<meta property="og:title" content="${og.title}">
<meta property="og:description" content="${description}">
${og.url ? `<meta property="og:url" content="${og.url}">\n` : ""}<meta property="og:image" content="https://usemagpie.ai/img/og.png">
<meta name="twitter:card" content="summary_large_image">
<style>${STYLE}</style>
</head>
<body>
${body}
${script ? `<script nonce="${nonce}">${script}</script>\n` : ""}</body>
</html>
`;
}

function gone(kind, lang) {
  const k = K[kind][lang];
  return new Response(
    `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>${esc(k.gone)}</title>` +
      `<style>:root{color-scheme:light dark}body{margin:0;min-height:100vh;display:grid;place-items:center;font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;background:Canvas;color:CanvasText}p{opacity:.7}a{color:inherit}</style>` +
      `<p>${esc(k.gone)} <a href="/${kind}">${esc(k.more)}</a></p>`,
    { status: 404, headers: { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" } },
  );
}

// LIKE likes the item from its page, under the random id this browser
// keeps (the one groups' pages use), and remembers which items it liked
const LIKE = `(()=>{const b=document.getElementById("like");if(!b)return;const g=b.dataset.g,n=b.querySelector("span"),L="magpie.liked.lib";
const get=(k,d)=>{try{return localStorage.getItem(k)||d}catch(e){return d}},put=(k,v)=>{try{localStorage.setItem(k,v)}catch(e){}};
let me=get("magpie.web","");if(!/^[0-9a-f]{32}$/.test(me)){me=Array.from(crypto.getRandomValues(new Uint8Array(16)),x=>x.toString(16).padStart(2,"0")).join("");put("magpie.web",me)}
const list=()=>{try{const a=JSON.parse(get(L,"[]"));return Array.isArray(a)?a:[]}catch(e){return[]}};
const set=on=>b.setAttribute("aria-pressed",on?"true":"false");set(list().includes(g));let busy=false;
b.addEventListener("click",()=>{if(busy)return;busy=true;const on=b.getAttribute("aria-pressed")!=="true",was=n.textContent;set(on);n.textContent=String(Math.max(0,+was+(on?1:-1)));b.classList.remove("pop");if(on){void b.offsetWidth;b.classList.add("pop")}
fetch("/api/library/like",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({id:me,item:g,on,web:true})}).then(r=>r.ok?r.json():Promise.reject(r.status)).then(j=>{n.textContent=String(j.likes);put(L,JSON.stringify(list().filter(x=>x!==g).concat(on?[g]:[]).slice(-500)))}).catch(()=>{set(!on);n.textContent=was}).finally(()=>{busy=false})})})();`;

const MARK_TILE = `<div class="mark"><div class="tile"><img class="bird" src="/img/magpie-small.svg" alt="magpie"></div></div>`;

// page answers usemagpie.ai/r/<id>, /i/<id>, /rules and /instructions, or
// null for another path
export async function page(req, env, now = Date.now()) {
  const url = new URL(req.url);
  if (req.method !== "GET" && req.method !== "HEAD") return null;
  const m = url.pathname.match(/^\/(r|i)\/([a-z2-7]{12})\/?$/);
  const g = url.pathname.match(/^\/(rules|instructions)\/?$/);
  if (!m && !g) return null;
  const kind = g ? g[1] : m[1] === "r" ? "rules" : "instructions";
  const { lang, pinned } = langOf(req);
  const t = T[lang], k = K[kind][lang];
  const keep = pinned ? `lang=${lang}` : "";
  const db = env.SHARES_DB;
  if (m && !db) return gone(kind, lang);
  if (db) await schema(db);
  const nonce = randomNonce();
  if (g) {
    const qy = query(url);
    const got = db ? await listed(db, kind, qy, now) : { items: [], more: false };
    const link = (o) => {
      const p = new URLSearchParams();
      const v = { ...qy, ...o };
      if (v.sort === "new") p.set("sort", "new");
      if (v.q) p.set("q", v.q);
      if (v.page) p.set("page", String(v.page));
      if (pinned) p.set("lang", lang);
      const s = p.toString();
      return `/${kind}` + (s ? "?" + s : "");
    };
    const cards = got.items
      .map((x) => {
        const counts = [fill(t.uses, x.uses), fill(t.likes, x.likes)].map(esc).join(" · ");
        const chips = kind === "rules" ? `<div class="c"><span class="m">${esc(x.name)}</span>${x.paths.slice(0, 3).map((p) => `<span class="m">${esc(p)}</span>`).join("")}${x.paths.length > 3 ? `<span class="m">+${x.paths.length - 3}</span>` : ""}</div>` : "";
        return `<a class="g" href="/${PATH[kind]}/${x.id}${keep ? "?" + keep : ""}"><b>${esc(x.title)}</b>${x.author ? `<span class="by">${esc(fill(t.by, x.author))}</span>` : ""}${chips}<p class="x">${esc(x.excerpt)}</p><div class="n">${counts}</div></a>`;
      })
      .join("");
    const body = `<div class="stage"><div class="card wide">
${MARK_TILE}
<h1>${esc(k.gallery)}</h1>
<p class="sub">${esc(k.gallerySub)}</p>
<form class="find" method="get" action="/${kind}" role="search">${qy.sort === "new" ? '<input type="hidden" name="sort" value="new">' : ""}${pinned ? `<input type="hidden" name="lang" value="${lang}">` : ""}<input type="search" name="q" value="${esc(qy.q)}" placeholder="${esc(t.search)}" aria-label="${esc(t.search)}" maxlength="${MAX_QUERY}"><button class="btn ghost" type="submit">${esc(t.go)}</button></form>
<div class="tabs"><a href="${esc(link({ sort: "top", page: 0 }))}"${qy.sort === "top" ? ' aria-current="page"' : ""}>${esc(t.top)}</a><a href="${esc(link({ sort: "new", page: 0 }))}"${qy.sort === "new" ? ' aria-current="page"' : ""}>${esc(t.fresh)}</a></div>
<div class="list">${cards || `<p class="empty">${esc(t.none)}</p>`}</div>
${got.more ? `<a class="next" href="${esc(link({ page: qy.page + 1 }))}">${esc(t.next)}</a>` : ""}
</div></div>
<div class="foot"><a href="/">usemagpie.ai</a></div>`;
    const og = { title: esc(k.gallery), url: `${SITE}/${kind}` };
    const html = shell({ lang, title: og.title + " · magpie", description: esc(k.gallerySub), nonce, canonical: !qy.q && !qy.page && og.url, og, body });
    return new Response(req.method === "HEAD" ? null : html, { headers: headers(nonce, "public, max-age=60, no-transform") });
  }
  const id = m[2];
  const r = await one(db, kind, id, now, true);
  if (!r) return gone(kind, lang);
  const paths = kind === "rules" ? pathsOf(r) : [];
  const subs = kind === "instructions" ? subsOf(r) : [];
  const description = esc(fill(k.desc, [...excerptOf(r.text)].slice(0, 160).join("")));
  const report = `mailto:${REPORT_TO}?subject=${encodeURIComponent(`Report shared ${kind === "rules" ? "rule" : "instructions"}: ${id}`)}&body=${encodeURIComponent(itemURL(kind, id) + "\n\nWhat's wrong with it:\n")}`;
  const rows = [];
  if (r.name) rows.push(`<div><dt>${esc(t.name)}</dt><dd>${kind === "rules" ? `<span class="m">${esc(r.name)}</span>` : esc(r.name)}</dd></div>`);
  if (paths.length) rows.push(`<div><dt>${esc(t.paths)}</dt><dd>${paths.map((p) => `<span class="m">${esc(p)}</span>`).join("")}</dd></div>`);
  if (subs.length) rows.push(`<div><dt>${esc(t.subs)}</dt><dd>${subs.map((s) => `<span class="m">${esc(s.name)}</span>`).join("")}</dd></div>`);
  const subSections = subs
    .map((s, i) => `<section class="sec"><h2>${esc(s.name)}<span>${esc(fill(t.chars, count(s.text).toLocaleString("en")))}</span><button class="btn ghost" type="button" data-copy="sub-${i}" data-done="${esc(t.copied)}">${esc(t.copy)}</button></h2><div class="md">${mdHTML(s.text)}</div><pre id="sub-${i}" hidden>${esc(s.text)}</pre></section>`)
    .join("\n");
  const copySubs = subs.length
    ? `(()=>{document.querySelectorAll("[data-copy]").forEach(b=>b.addEventListener("click",()=>{const p=document.getElementById(b.dataset.copy);if(!p)return;navigator.clipboard.writeText(p.textContent).then(()=>{const was=b.textContent;b.textContent=b.dataset.done;setTimeout(()=>{b.textContent=was},1600)})}))})();`
    : "";
  const counts = `<span>${esc(fill(t.uses, r.uses))}</span><button class="like" id="like" type="button" aria-pressed="false" aria-label="${esc(t.like)}" data-g="${id}">${HEART}<span>${Number(r.likes) || 0}</span></button>`;
  const mainChars = subs.length ? count(r.text) : Number(r.chars);
  const body = `<div class="stage"><div class="card">
${MARK_TILE}
<h1>${esc(r.title)}</h1>
${r.author ? `<p class="sub">${esc(fill(t.by, r.author))}</p>\n` : ""}${r.description ? `<p class="desc">${esc(r.description)}</p>\n` : ""}${rows.length ? `<dl>${rows.join("")}</dl>\n` : ""}<section class="sec"><h2>${esc(k.word)}<span>${esc(fill(t.chars, mainChars.toLocaleString("en")))}</span><button class="btn ghost" id="copy" type="button" data-done="${esc(t.copied)}">${esc(t.copy)}</button></h2><div class="md">${mdHTML(r.text)}</div><pre id="text" hidden>${esc(r.text)}</pre></section>
${subSections ? subSections + "\n" : ""}<div class="actions"><a class="btn" href="magpie://${SCHEME[kind]}?id=${id}"><img class="bird-inv" src="/img/magpie-small.svg" alt="">${esc(t.open)}</a><a class="btn ghost" href="/#get">${esc(t.download)}</a></div>
<p class="counts">${counts}</p>
<p class="fine">${esc(k.fine)} <a href="${esc(report)}">${esc(t.report)}</a></p>
</div></div>
<div class="foot"><a href="/${kind}${keep ? "?" + keep : ""}">${esc(k.more)}</a> · <a href="/">usemagpie.ai</a></div>`;
  const html = shell({ lang, title: esc(r.title) + " · magpie", description, nonce, canonical: r.canonical && itemURL(kind, r.canonical), og: { title: esc(r.title), url: itemURL(kind, id) }, body, script: COPY + copySubs + LIKE });
  return new Response(req.method === "HEAD" ? null : html, { headers: headers(nonce, "public, max-age=60, no-transform") });
}
