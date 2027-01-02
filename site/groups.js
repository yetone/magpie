// Shared routing groups (docs/subsystems/providers-accounts.md, "Routing
// groups"): a routing group a magpie user shared, served to anyone with its
// link, and listed in the gallery when its author chose to list it.
//
// What is shared is the text the Routing page's Copy as text gives (the
// app's provider.SharedGroup: {magpie: "routing-group", version, group}),
// with a title, a description and an author's name beside it. The group
// holds models by name, its rules and how it routes; never a key, an
// account or a provider's address, which the app leaves out before it
// sends, and which this side drops again if they come.
//
// A group that takes its models by pattern names none of them, so beside
// group the app may say which its patterns matched when it was shared:
// {..., models: ["provider/model", ...], unnamed: 3}, written as members
// are. unnamed is how many more it matched whose names stayed with the
// sharer, a bare number. Both are for showing alone: what a pattern matches
// moves by itself, so an update that changes nothing else is no new version.
//
//   - POST /api/groups shares one: {title, description, author, public,
//     group}. It answers {id, url, token, version}; the token is given
//     this once, and kept here only hashed.
//   - PUT /api/groups/<id>, with Authorization: Bearer <token>, puts a new
//     version up in its place, at the same link (the same version, when
//     all it does is name the user's own providers "custom"). base, when
//     the body has it, is the version the sender's group came from (0: it
//     can't say):
//     when that isn't the newest, another computer with the token updated
//     it since, and the answer is 409 {error, version}, the newest one, with
//     nothing changed. A magpie from before base sends none, and its update
//     goes over whatever is there.
//   - DELETE /api/groups/<id>, with the token (or the site's admin token,
//     SHARE_ADMIN, for a group reported), takes it down for good.
//   - GET /api/groups/<id> is one, with its users and likes; asked with a
//     token in Authorization, it says too whether the token is the group's
//     (yours), for a magpie given one by hand to tell before it keeps it.
//     GET /api/groups?sort=top|hot|liked|new&q=&page= the listed ones, a page
//     at a time: the most used this week, the most new users and likes
//     this week, the most liked, or the newest first;
//     GET /api/groups?ids=a,b the version of each of these, listed or not,
//     for the app to tell an imported group's author changed it.
//   - POST /api/groups/report {id, groups} is the app's daily report of
//     the shared groups it has imported and still has, under its random
//     install id, as Discover's (pluginstats.js): a group's users are the
//     ids that reported it in the last seven days.
//   - POST /api/groups/like {id, group, on, web} likes one, once an id, or
//     takes the like back. The app's like counts it as a user too; a like
//     from the group's page (web: true, under a random id the browser
//     keeps) is only a like.
//   - usemagpie.ai/g/<id> is a group's page, with Open in magpie
//     (magpie://group?id=<id>), and /groups the gallery.
//
// SHARES_DB (D1) holds the groups, their users and likes, and each
// address's asks (the asks table shares.js keeps too, under its own
// hashes), kept only hashed and for an hour, to hold each one to RATE
// shares or updates an hour, and ASK_RATE reports and likes.

const SITE = "https://usemagpie.ai";
export const MARK = "routing-group";
export const MAX_FORMAT = 2; // the newest SharedGroup version this side knows
export const MAX_BODY = 64 << 10;
export const MAX_MEMBERS = 64;
// MAX_MODELS is how many models a group's patterns may say they matched
export const MAX_MODELS = 200;
const MAX_UNNAMED = 1e5;
export const RATE = 20; // shares and updates an address makes in an hour
export const ASK_RATE = 60; // reports and likes an address makes in an hour
export const PER_PAGE = 24;
export const MOST = 50; // groups in one report or one ids= ask
const MAX_TITLE = 80;
const MAX_DESCRIPTION = 300;
const MAX_AUTHOR = 40;
const MAX_MEMBER = 200;
// MAX_PATTERNS are the patterns a group may take models by, and MAX_PATTERN
// how long one is: every magpie that lists the group matches each of them
// against all its models
export const MAX_PATTERNS = 64;
const MAX_PATTERN = 200;
// MAX_DEPTH is how deep a group's objects may be nested. magpie's own are
// four or five deep
const MAX_DEPTH = 24;
// MAX_NAMED is how many models a listed group tells that it names (named)
const MAX_NAMED = 256;
const MAX_QUERY = 60;
const ID = /^[a-z2-7]{12}$/;
const DEVICE = /^[0-9a-f]{32}$/;
const MEMBER = /^[^\s<>"]+$/;
const WEEK = 7 * 864e5;
const KEEP = 30 * 864e5;
const REPORT_TO = "yetoneful@gmail.com";
// a link, or a name that reads as one, in the words beside a group: they
// are shown on the site's own pages, so they carry no ads
const LINK = /https?:\/\/|www\.|[a-z0-9-]+\.(com|net|org|io|ai|cn|xyz|top|cc|me|app|dev|co|vip|pro|site|shop|link)\b/i;
// what the app never shares (provider.ShareGroup and what it leaves out
// before it publishes), dropped if it comes: keys and accounts, the user's
// own note, and the state a group keeps of its own use
const PRIVATE = ["keys", "accounts", "redact", "note", "matched", "auto", "hidden", "disabled", "seen", "template", "former", "placed", "routedAt"];

const SCHEMA = [
  "CREATE TABLE IF NOT EXISTS groups (id TEXT PRIMARY KEY, token TEXT NOT NULL, title TEXT NOT NULL, description TEXT NOT NULL, author TEXT NOT NULL, public INTEGER NOT NULL, body TEXT NOT NULL, models TEXT NOT NULL, version INTEGER NOT NULL, created INTEGER NOT NULL, updated INTEGER NOT NULL)",
  "CREATE INDEX IF NOT EXISTS groups_listed ON groups (public, created)",
  "CREATE INDEX IF NOT EXISTS groups_canonical ON groups (title, author, updated, id) WHERE public = 1",
  "CREATE TABLE IF NOT EXISTS group_uses (device TEXT NOT NULL, gid TEXT NOT NULL, day TEXT NOT NULL, PRIMARY KEY (device, gid))",
  "CREATE INDEX IF NOT EXISTS group_uses_day ON group_uses (day)",
  "CREATE INDEX IF NOT EXISTS group_uses_gid ON group_uses (gid, day)",
  "CREATE TABLE IF NOT EXISTS group_likes (device TEXT NOT NULL, gid TEXT NOT NULL, PRIMARY KEY (device, gid))",
  "CREATE INDEX IF NOT EXISTS group_likes_gid ON group_likes (gid)",
  "CREATE TABLE IF NOT EXISTS asks (who TEXT NOT NULL, hour INTEGER NOT NULL, n INTEGER NOT NULL, PRIMARY KEY (who, hour))",
];
// columns added since the tables were made: the day a user first
// reported a group and the day a like was given, for Most popular. Rows
// from before have neither (NULL): popular counts them only for a group
// shared in the last week, all of whose users and likes are that new.
const COLUMNS = [
  ["group_uses", "first", "TEXT"],
  ["group_likes", "day", "TEXT"],
];
// addColumns adds each of cols ([table, column, type]) a table lacks
export async function addColumns(db, cols) {
  const have = {};
  for (const [table, c, type] of cols) {
    have[table] ??= new Set(((await db.prepare(`PRAGMA table_info(${table})`).all()).results || []).map((r) => r.name));
    if (have[table].has(c)) continue;
    try {
      await db.prepare(`ALTER TABLE ${table} ADD COLUMN ${c} ${type}`).run();
    } catch (e) {
      // another request added it first
      if (!/duplicate column/i.test(String(e?.message))) throw e;
    }
  }
}
// madeOnce runs make for db until one run of it has finished, then never
// again in this isolate. A run still going is never handed to a later
// request: Workers drop a promise that settles after the request that made
// it has ended (its reader hung up mid-setup), and every request awaiting
// it then fails with error 1101, for as long as the isolate lives. Runs at
// the same time are safe, since make only adds what isn't there.
export async function madeOnce(done, db, make) {
  if (done.has(db)) return;
  await make();
  done.add(db);
}

// the tables are made once an isolate, for each database it is given
const made = new WeakSet();
const schema = (db) => madeOnce(made, db, async () => {
  await db.batch(SCHEMA.map((s) => db.prepare(s)));
  await addColumns(db, COLUMNS);
});

export function json(body, status = 200, cache = "no-store") {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json; charset=utf-8", "Cache-Control": cache },
  });
}
export const refuse = (status, error) => json({ error }, status);

function hex(buf) {
  return [...new Uint8Array(buf)].map((b) => b.toString(16).padStart(2, "0")).join("");
}
export async function sha256(s) {
  return hex(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(s)));
}
export function randomID() {
  const a = "abcdefghijklmnopqrstuvwxyz234567";
  return [...crypto.getRandomValues(new Uint8Array(12))].map((b) => a[b & 31]).join("");
}
export function randomToken() {
  return btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(32)))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}
export function randomNonce() {
  return btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(16))));
}

// same is a and b compared in a time that doesn't depend on where they
// differ
export function same(a, b) {
  if (typeof a !== "string" || typeof b !== "string" || a.length !== b.length) return false;
  let d = 0;
  for (let i = 0; i < a.length; i++) d |= a.charCodeAt(i) ^ b.charCodeAt(i);
  return d === 0;
}

// callerOf is where a request comes from, as limits count it: an IPv4
// address, or an IPv6 one's /64, which is one subscriber, whose device
// may take any address in it
export function callerOf(req) {
  const ip = (req.headers.get("CF-Connecting-IP") || "").trim().toLowerCase();
  if (!ip.includes(":")) return ip;
  const [head, tail = ""] = ip.split("::");
  const h = head ? head.split(":") : [], t = tail ? tail.split(":") : [];
  const all = ip.includes("::") ? [...h, ...Array(Math.max(0, 8 - h.length - t.length)).fill("0"), ...t] : h;
  return all.slice(0, 4).map((g) => g.replace(/^0+(?=.)/, "")).join(":") + "::/64";
}

// held counts the caller's ask, under kind, and reports whether it has
// made rate of them this hour already
export async function held(db, req, now, kind, rate) {
  const who = (await sha256(kind + callerOf(req))).slice(0, 24);
  const row = await db
    .prepare("INSERT INTO asks (who, hour, n) VALUES (?1, ?2, 1) ON CONFLICT (who, hour) DO UPDATE SET n = n + 1 RETURNING n")
    .bind(who, Math.floor(now / 36e5))
    .first();
  return (row?.n ?? 0) > rate;
}
const heldShare = (db, req, now) => held(db, req, now, "magpie-groups:", RATE);
const heldAsk = (db, req, now) => held(db, req, now, "magpie-group-asks:", ASK_RATE);

export const day = (t) => new Date(t).toISOString().slice(0, 10);
export const groupURL = (id) => `${SITE}/g/${id}`;

// bearer is the token a request carries, "" for none
const bearer = (req) => (req.headers.get("Authorization") || "").match(/^Bearer\s+(\S+)$/)?.[1] || "";

async function authorized(req, env, row) {
  const token = bearer(req);
  if (!token) return false;
  if (env.SHARE_ADMIN && same(token, env.SHARE_ADMIN)) return true;
  return same(await sha256(token), row.token);
}

// words is a title, description or author as kept: control characters
// and the marks that turn text around gone, at most max long, or an error
function words(v, max, name, need) {
  if (v == null) v = "";
  if (typeof v !== "string") return { error: `${name} is text` };
  const s = v.replace(/[\r\n\t]+/g, " ").replace(/[\0-\x1f\x7f‎‏‪-‮⁦-⁩]/g, "").trim();
  if (need && !s) return { error: `a shared group needs a ${name}` };
  if ([...s].length > max) return { error: `a ${name} is at most ${max} characters` };
  if (LINK.test(s)) return { error: "no links in a shared group's words" };
  return { s };
}

// deeper is whether v holds objects or lists more than max deep. It keeps
// its own list of what to look at, as text of a few KB can be nested deeper
// than a function can call itself
function deeper(v, max) {
  const left = [[v, 0]];
  while (left.length) {
    const [x, at] = left.pop();
    if (!x || typeof x !== "object") continue;
    if (at >= max) return true;
    for (const y of Object.values(x)) left.push([y, at + 1]);
  }
  return false;
}

// read reads a shared group from the request: its words, whether it is
// listed, and the group as kept, or an error to answer with
async function read(req) {
  if (+(req.headers.get("Content-Length") || 0) > MAX_BODY) return { error: `a shared group is at most ${MAX_BODY >> 10} KB`, status: 413 };
  const text = await req.text();
  if (new TextEncoder().encode(text).length > MAX_BODY) return { error: `a shared group is at most ${MAX_BODY >> 10} KB`, status: 413 };
  let b;
  try {
    b = JSON.parse(text);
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
  const s = b.group;
  if (!s || typeof s !== "object" || s.magpie !== MARK) return bad(`group isn't a routing group magpie shared (magpie: "${MARK}")`);
  if (!Number.isInteger(s.version) || s.version < 1 || s.version > MAX_FORMAT) return bad(`group's version is 1 to ${MAX_FORMAT}`);
  const g = s.group;
  if (!g || typeof g !== "object" || Array.isArray(g)) return bad("group.group isn't a group");
  const members = g.members ?? [];
  if (!Array.isArray(members) || members.length > MAX_MEMBERS) return bad(`a group has at most ${MAX_MEMBERS} members`);
  for (const m of members)
    if (typeof m !== "string" || !m || m.length > MAX_MEMBER || !MEMBER.test(m)) return bad("a member is a model's name, \"provider/model\"");
  const match = g.match ?? [];
  if (!Array.isArray(match) || match.length > MAX_PATTERNS) return bad(`a group has at most ${MAX_PATTERNS} patterns`);
  for (const p of match) if (typeof p !== "string" || !p || [...p].length > MAX_PATTERN) return bad(`a pattern is text of at most ${MAX_PATTERN} characters`);
  const models = s.models ?? [], unnamed = s.unnamed ?? 0;
  if (!Array.isArray(models) || models.length > MAX_MODELS) return bad(`a group's patterns name at most ${MAX_MODELS} models`);
  for (const m of models)
    if (typeof m !== "string" || !m || m.length > MAX_MEMBER || !MEMBER.test(m)) return bad("a model is named \"provider/model\"");
  if (!Number.isInteger(unnamed) || unnamed < 0 || unnamed > MAX_UNNAMED) return bad("unnamed is how many models aren't named");
  if (deeper(g, MAX_DEPTH)) return bad("a group isn't nested so deep");
  if (!members.length && !match.length) return bad("a shared group has a member, or a pattern it matches");
  const group = { ...g };
  for (const k of PRIVATE) delete group[k];
  // a group with no pattern has said all its models as members
  const matched = match.length ? { ...(models.length && { models }), ...(unnamed && { unnamed }) } : {};
  const body = JSON.stringify({ magpie: MARK, version: s.version, group, ...matched });
  if (b.base != null && (!Number.isInteger(b.base) || b.base < 0)) return bad("base is the version the update is of, 0 for one it can't say");
  return {
    base: b.base ?? null,
    title: title.s,
    description: description.s,
    author: author.s,
    public: b.public === true ? 1 : 0,
    body,
    models: [...members, ...(matched.models || [])].join(" ").toLowerCase(),
  };
}

// custom is a model's or pattern's name with its provider one the user
// added themselves (provider.publicMember)
const custom = (s) => s.replace(/^((?:free:)?(?:re:\^)?)[^/]+\//, "$1custom/");
// renamed is whether next is was with nothing changed but providers named
// "custom" that was named as their user had
function renamed(was, next) {
  if (typeof was === "string") return next === was || next === custom(was);
  if (!was || !next || typeof was !== "object" || typeof next !== "object") return was === next;
  if (Array.isArray(was) !== Array.isArray(next)) return false;
  const keys = Object.keys(was);
  if (Object.keys(next).length !== keys.length) return false;
  const seen = new Set();
  return keys.every((k) => {
    const to = Object.hasOwn(next, k) ? k : custom(k);
    if (!Object.hasOwn(next, to) || seen.has(to)) return false;
    seen.add(to);
    return renamed(was[k], next[to]);
  });
}
// bare is a shared group without what its patterns matched
const bare = ({ models, unnamed, ...s }) => s;
// onlyNames is whether update v of a shared group (row) does nothing but
// take off it the names of the user's own providers that an older magpie
// left there, or say anew which models its patterns match. Nobody who
// imported it has anything new to look at
function onlyNames(row, v) {
  if (v.body === row.body || v.title !== row.title || v.description !== row.description || v.author !== row.author || v.public !== row.public) return false;
  try {
    return renamed(bare(JSON.parse(row.body)), bare(JSON.parse(v.body)));
  } catch {
    return false;
  }
}

// counted is each group's users this week and its likes
const COUNTED = `(SELECT COUNT(*) FROM group_uses u WHERE u.gid = g.id AND u.day >= ?1) AS uses, (SELECT COUNT(*) FROM group_likes l WHERE l.gid = g.id) AS likes`;
// popular is how many began to use a group or liked it in the week to
// ?1, the day a week ago; a row from before the days were kept is as new
// as its group when the group was shared since then
const popular = (now) => {
  const fresh = `g.created >= ${Math.floor(now - WEEK)}`;
  return `(SELECT COUNT(*) FROM group_uses u WHERE u.gid = g.id AND u.day >= ?1 AND (u.first >= ?1 OR (u.first IS NULL AND ${fresh}))) + (SELECT COUNT(*) FROM group_likes l WHERE l.gid = g.id AND (l.day >= ?1 OR (l.day IS NULL AND ${fresh}))) AS hot`;
};
// ORDER is each sort's order: the most used this week, the most new
// users and likes this week, the most liked, the newest
const ORDER = {
  top: "uses DESC, likes DESC, g.updated DESC",
  hot: "hot DESC, uses DESC, likes DESC, g.created DESC",
  liked: "likes DESC, uses DESC, g.updated DESC",
  new: "g.created DESC",
};
// SORTS are the sorts a list is asked in; any other is top
export const SORTS = Object.keys(ORDER);

function parsed(body) {
  try {
    return JSON.parse(body) || {};
  } catch {
    return {};
  }
}

// texts are the texts of list v, none when it isn't a list
const texts = (v) => (Array.isArray(v) ? v.filter((s) => typeof s === "string") : []);

// taken are the models shared group s says its patterns matched, and how
// many more it matched that it doesn't name. One shared before magpie said
// so has neither
function taken(s) {
  return { models: texts(s.models), unnamed: Number.isInteger(s.unnamed) && s.unnamed > 0 ? s.unnamed : 0 };
}

// named are the models group g names of its patterns' providers, other than
// as its members: in its weights, its rules and the like. magpie tells by
// them which provider here such a pattern is taken from. A group is what
// somebody sent: whatever it holds, it is told of what can be read, and
// never keeps the list it is in from being given
function named(g) {
  const members = texts(g.members);
  const own = new Set(
    [...texts(g.match), ...members]
      .filter((p) => /^(free|re):|\*/.test(p))
      .map((p) => /^(?:free:)?(?:re:\^)?([^/*]+)\//.exec(p)?.[1])
      .filter(Boolean),
  );
  if (!own.size) return [];
  const out = new Set();
  const left = [{ ...g, name: "" }];
  while (left.length && out.size < MAX_NAMED) {
    const v = left.pop();
    if (typeof v === "string") {
      if (v.length <= MAX_MEMBER && own.has(v.split("/", 1)[0]) && MEMBER.test(v) && !v.includes("*") && !members.includes(v)) out.add(v);
    } else if (v && typeof v === "object") {
      // the last is looked at first, so what is named first is told first
      const next = Array.isArray(v) ? v : Object.entries(v).flat();
      for (let i = next.length - 1; i >= 0; i--) left.push(next[i]);
    }
  }
  return [...out];
}

// listed is a page of the listed groups in sort's order (ORDER),
// matching q if there is one
export async function listed(db, { sort = "top", q = "", page = 0 } = {}, now = Date.now()) {
  const args = [day(now - WEEK)];
  let where = "g.public = 1";
  if (q) {
    args.push("%" + q.toLowerCase().replace(/[\\%_]/g, (c) => "\\" + c) + "%");
    where += " AND (lower(g.title) LIKE ?2 ESCAPE '\\' OR lower(g.description) LIKE ?2 ESCAPE '\\' OR g.models LIKE ?2 ESCAPE '\\')";
  }
  const order = ORDER[sort] || ORDER.top;
  const { results } = await db
    .prepare(`SELECT g.id, g.title, g.description, g.author, g.version, g.updated, g.created, g.body, ${COUNTED}${sort === "hot" ? ", " + popular(now) : ""} FROM groups g WHERE ${where} ORDER BY ${order} LIMIT ${PER_PAGE + 1} OFFSET ${page * PER_PAGE}`)
    .bind(...args)
    .all();
  const more = results.length > PER_PAGE;
  return {
    groups: results.slice(0, PER_PAGE).map((r) => {
      const s = parsed(r.body), g = s.group || {};
      return {
        id: r.id,
        url: groupURL(r.id),
        title: r.title,
        description: r.description,
        author: r.author,
        version: r.version,
        updated: r.updated,
        members: texts(g.members),
        // the patterns it takes models by: a group may have no other
        match: texts(g.match),
        // the models those matched when it was shared
        ...taken(s),
        named: named(g),
        routing: typeof g.routing === "string" ? g.routing : "",
        rules: Array.isArray(g.rules) ? g.rules.length : 0,
        uses: r.uses,
        likes: r.likes,
      };
    }),
    more,
  };
}

// The oldest matching public version wins, even as likes and uses change.
// Look it up with the page in one snapshot so an edit or removal takes
// effect on the next render. Only the HTML needs this, never the API.
const CANONICAL = `, CASE WHEN g.public = 1 THEN (
  SELECT d.id FROM groups d WHERE d.public = 1 AND d.title = g.title AND d.author = g.author
    AND d.description = g.description AND d.body = g.body
  ORDER BY d.updated, d.id LIMIT 1
) END AS canonical`;

// one is a group with its users and likes, or null
async function one(db, id, now, forPage = false) {
  const r = await db.prepare(`SELECT g.*, ${COUNTED}${forPage ? CANONICAL : ""} FROM groups g WHERE g.id = ?2`).bind(day(now - WEEK), id).first();
  return r || null;
}

// the list's query, as read: sort, q and page, cleaned
function query(url) {
  const p = url.searchParams;
  const sort = SORTS.includes(p.get("sort")) ? p.get("sort") : "top";
  const q = (p.get("q") || "").replace(/[\0-\x1f\x7f]/g, "").trim().slice(0, MAX_QUERY);
  const page = Math.min(Math.max(parseInt(p.get("page") || "0", 10) || 0, 0), 1000);
  return { sort, q, page };
}

export const edge = () => globalThis.caches?.default;

export async function bodyOf(req, most = 16 << 10) {
  if (+(req.headers.get("Content-Length") || 0) > most) return null;
  const text = await req.text();
  if (text.length > most) return null;
  try {
    const b = JSON.parse(text);
    return b && typeof b === "object" && !Array.isArray(b) ? b : null;
  } catch {
    return null;
  }
}

// api answers /api/groups and what is under it, or null for another path
export async function api(req, env, ctx, now = Date.now()) {
  const url = new URL(req.url);
  const path = url.pathname;
  if (path !== "/api/groups" && !path.startsWith("/api/groups/")) return null;
  const db = env.SHARES_DB;
  if (!db) return refuse(503, "sharing isn't set up here");
  await schema(db);
  if (path === "/api/groups") {
    if (req.method === "POST") return create(req, env, db, now);
    if (req.method !== "GET" && req.method !== "HEAD") return refuse(405, "POST shares a group, GET lists them");
    if (url.searchParams.has("ids")) {
      const ids = [...new Set((url.searchParams.get("ids") || "").split(",").map((s) => s.trim()).filter(Boolean))];
      if (ids.length > MOST || ids.some((id) => !ID.test(id))) return refuse(400, `ids is at most ${MOST} groups' ids, comma-separated`);
      if (!ids.length) return json({ groups: [] });
      const { results } = await db
        .prepare(`SELECT id, version, title, updated FROM groups WHERE id IN (${ids.map((_, i) => "?" + (i + 1)).join(", ")})`)
        .bind(...ids)
        .all();
      return json({ groups: results.map((r) => ({ id: r.id, version: r.version, title: r.title, updated: r.updated })) });
    }
    const qy = query(url);
    const key = new Request(`${SITE}/api/groups?sort=${qy.sort}&q=${encodeURIComponent(qy.q)}&page=${qy.page}`);
    const hit = await edge()?.match(key);
    if (hit) return hit;
    const res = json(await listed(db, qy, now), 200, "public, max-age=300");
    if (edge()) ctx.waitUntil(edge().put(key, res.clone()));
    return res;
  }
  if (path === "/api/groups/report") {
    if (req.method !== "POST") return refuse(405, "POST reports the groups an app has");
    return report(req, db, now);
  }
  if (path === "/api/groups/like") {
    if (req.method !== "POST") return refuse(405, "POST likes a group");
    return like(req, db, now);
  }
  const m = path.match(/^\/api\/groups\/([a-z2-7]{12})$/);
  if (!m) return refuse(404, "no such path");
  const id = m[1];
  if (req.method === "GET" || req.method === "HEAD") {
    const r = await one(db, id, now);
    if (!r) return refuse(404, "no such shared group: it was taken down");
    const token = bearer(req);
    return json(
      {
        id,
        url: groupURL(id),
        title: r.title,
        description: r.description,
        author: r.author,
        public: !!r.public,
        version: r.version,
        created: r.created,
        updated: r.updated,
        group: parsed(r.body),
        uses: r.uses,
        likes: r.likes,
        ...(token && { yours: same(await sha256(token), r.token) }),
      },
      200,
      token ? "no-store" : "public, max-age=60",
    );
  }
  if (req.method !== "PUT" && req.method !== "DELETE") return refuse(405, "PUT updates a shared group, DELETE takes it down");
  const row = await db.prepare("SELECT token, version, title, description, author, public, body, updated FROM groups WHERE id = ?1").bind(id).first();
  if (!row) return refuse(404, "no such shared group: it was taken down");
  if (!(await authorized(req, env, row))) return refuse(403, "that isn't this group's token");
  if (req.method === "DELETE") {
    await db.batch([
      db.prepare("DELETE FROM groups WHERE id = ?1").bind(id),
      db.prepare("DELETE FROM group_uses WHERE gid = ?1").bind(id),
      db.prepare("DELETE FROM group_likes WHERE gid = ?1").bind(id),
    ]);
    return json({ deleted: true });
  }
  if (await heldShare(db, req, now)) return refuse(429, `at most ${RATE} shares or updates an hour; try again later`);
  const v = await read(req);
  if (v.error) return refuse(v.status, v.error);
  const newer = (version) => json({ error: "a newer version of this group was shared since", version }, 409);
  if (v.base !== null && v.base !== row.version) return newer(row.version);
  const as = onlyNames(row, v), n = as ? row.version : row.version + 1;
  const done = await db
    .prepare("UPDATE groups SET version = ?1, title = ?2, description = ?3, author = ?4, public = ?5, body = ?6, models = ?7, updated = ?8 WHERE id = ?9 AND version = ?10")
    .bind(n, v.title, v.description, v.author, v.public, v.body, v.models, as ? row.updated : now, id, row.version)
    .run();
  if (!done.meta?.changes) {
    const at = v.base !== null && (await db.prepare("SELECT version FROM groups WHERE id = ?1").bind(id).first());
    return at ? newer(at.version) : refuse(409, "the group changed while this update went up; try again");
  }
  return json({ id, url: groupURL(id), version: n });
}

async function create(req, env, db, now) {
  if (await heldShare(db, req, now)) return refuse(429, `at most ${RATE} shares or updates an hour; try again later`);
  const v = await read(req);
  if (v.error) return refuse(v.status, v.error);
  const id = randomID(), token = randomToken();
  await db
    .prepare("INSERT INTO groups (id, token, title, description, author, public, body, models, version, created, updated) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, 1, ?9, ?9)")
    .bind(id, await sha256(token), v.title, v.description, v.author, v.public, v.body, v.models, now)
    .run();
  return json({ id, url: groupURL(id), token, version: 1 }, 201);
}

// report keeps the groups an app reported as used by it today, and drops
// the ones it no longer has
async function report(req, db, now) {
  const b = await bodyOf(req);
  if (!b || typeof b.id !== "string" || !DEVICE.test(b.id)) return refuse(400, "id is the app's install id, 32 hex digits");
  const list = b.groups ?? [];
  if (!Array.isArray(list) || list.length > MOST || list.some((g) => typeof g !== "string" || !ID.test(g)))
    return refuse(400, `groups is at most ${MOST} shared groups' ids`);
  if (await heldAsk(db, req, now)) return refuse(429, `at most ${ASK_RATE} asks an hour; try again later`);
  const ids = [...new Set(list)];
  let have = [];
  if (ids.length) {
    const { results } = await db
      .prepare(`SELECT id FROM groups WHERE id IN (${ids.map((_, i) => "?" + (i + 1)).join(", ")})`)
      .bind(...ids)
      .all();
    have = results.map((r) => r.id);
  }
  const today = day(now);
  const steps = [
    have.length
      ? db.prepare(`DELETE FROM group_uses WHERE device = ?1 AND gid NOT IN (${have.map((_, i) => "?" + (i + 2)).join(", ")})`).bind(b.id, ...have)
      : db.prepare("DELETE FROM group_uses WHERE device = ?1").bind(b.id),
    ...have.map((g) =>
      db.prepare("INSERT INTO group_uses (device, gid, day, first) VALUES (?1, ?2, ?3, ?3) ON CONFLICT (device, gid) DO UPDATE SET day = ?3").bind(b.id, g, today),
    ),
  ];
  await db.batch(steps);
  return json({ ok: true });
}

// like likes a group for an app or a page's reader, or takes the like
// back; an app's like counts it as using the group too
async function like(req, db, now) {
  const b = await bodyOf(req);
  if (!b || typeof b.id !== "string" || !DEVICE.test(b.id)) return refuse(400, "id is the app's install id, 32 hex digits");
  if (typeof b.group !== "string" || !ID.test(b.group)) return refuse(400, "group is a shared group's id");
  if (await heldAsk(db, req, now)) return refuse(429, `at most ${ASK_RATE} asks an hour; try again later`);
  const there = await db.prepare("SELECT id FROM groups WHERE id = ?1").bind(b.group).first();
  if (!there) return refuse(404, "no such shared group: it was taken down");
  await db.batch(
    b.on === false
      ? [db.prepare("DELETE FROM group_likes WHERE device = ?1 AND gid = ?2").bind(b.id, b.group)]
      : [
          db.prepare("INSERT OR IGNORE INTO group_likes (device, gid, day) VALUES (?1, ?2, ?3)").bind(b.id, b.group, day(now)),
          ...(b.web === true
            ? []
            : [db.prepare("INSERT INTO group_uses (device, gid, day, first) VALUES (?1, ?2, ?3, ?3) ON CONFLICT (device, gid) DO UPDATE SET day = ?3").bind(b.id, b.group, day(now))]),
        ],
  );
  const row = await db.prepare("SELECT COUNT(*) AS n FROM group_likes WHERE gid = ?1").bind(b.group).first();
  return json({ likes: row?.n ?? 0 });
}

// prune drops users not reported in a month and the addresses' counts
// from before the hour before
export async function prune(env, now = Date.now()) {
  const db = env.SHARES_DB;
  if (!db) return;
  await schema(db);
  await db.batch([
    db.prepare("DELETE FROM group_uses WHERE day < ?1").bind(day(now - KEEP)),
    db.prepare("DELETE FROM asks WHERE hour < ?1").bind(Math.floor(now / 36e5) - 1),
  ]);
}

// The pages: a group's (/g/<id>) and the gallery (/groups), in English,
// Chinese or Japanese, as ?lang= or the browser asks.

// ROUTING is each routing by the name the app has for it (its routing
// plugin's GROUP_ROUTE_OPTS; groups.test.mjs holds both to it)
export const ROUTING = {
  en: { "": "Quota first", order: "In order", drain: "Until used up", "pace-drain": "Before expiry, one by one", rotate: "In turn", usage: "Least used first", pace: "Use before expiry", free: "Free first", fast: "Speed first", cheap: "Cheapest first", expiring: "Free quota by expiry", "free-cheap": "Free, then cheapest", fit: "Small context first", weight: "By weight", manual: "Manual", dynamic: "Smart routing" },
  zh: { "": "额度优先", order: "按顺序", drain: "用完再换", "pace-drain": "到期前逐个用完", rotate: "轮流", usage: "用量少的优先", pace: "到期前用完", free: "免费优先", fast: "速度优先", cheap: "最便宜优先", expiring: "免费额度先到期先用", "free-cheap": "先免费，再最便宜", fit: "小上下文优先", weight: "按权重", manual: "手动", dynamic: "智能路由" },
  ja: { "": "枠優先", order: "順番", drain: "使い切ってから次へ", "pace-drain": "期限前に一つずつ使い切る", rotate: "交互", usage: "使用量が最少のものを優先", pace: "期限前に使い切る", free: "無料優先", fast: "速度優先", cheap: "最安優先", expiring: "無料枠を期限順に", "free-cheap": "無料枠、次に最安", fit: "小さいコンテキスト優先", weight: "重み付け", manual: "手動", dynamic: "スマートルーティング" },
};
// wayOf is a group's routing in words. One this page doesn't know is never
// shown by its id: a gateway plugin's ("<plugin>/<name>") is said to be a
// plugin's, any other, as a newer magpie's, only to be another one.
const OTHER_WAY = {
  en: { plugin: "Plugin routing", other: "Another way" },
  zh: { plugin: "插件路由", other: "其他方式" },
  ja: { plugin: "プラグインのルーティング", other: "その他の方式" },
};
const wayOf = (lang, routing) => Object.hasOwn(ROUTING[lang], routing) ? ROUTING[lang][routing] : OTHER_WAY[lang][routing.includes("/") ? "plugin" : "other"];
const T = {
  en: {
    open: "Open in magpie", download: "Don’t have magpie? Download it", by: "by {}", models: "Models", matches: "Matches", routing: "Routing", rules: "Rules",
    when: "When", otherwise: "Always", tokens: "≥ {} tokens", images: "with images", effort: "reasoning ≥ {}", anyEffort: "any reasoning", compact: "compacting",
    tokensOp: "{op} {n} tokens", effortLte: "reasoning ≤ {}", effortOn: "reasoning on", effortOff: "reasoning is off", effortIs: "reasoning is {}", effortNot: "reasoning is not {}",
    notAgent: "not {}", subagent: "sent by a subagent", notSubagent: "not sent by a subagent", inFolders: "in {}", notInFolders: "not in {}",
    textCond: { message: "message {op} “{text}”", system: "system prompt {op} “{text}”", last: "last user message {op} “{text}”" },
    textOps: { contains: "contains", excludes: "doesn’t have", starts: "starts with", matches: "matches" },
    uses: "{} using it", likes: "{} likes", text: "Copy as text", copy: "Copy", copied: "Copied", report: "Report", like: "Like",
    fine: "magpie shows what it adds, and which of these models you have, before it adds anything.",
    more: "More routing groups", gone: "This routing group isn’t shared any more.",
    gallery: "Routing groups", gallerySub: "Routing groups magpie users shared. Open one in magpie to add it.", search: "Search by name or model", go: "Search",
    top: "Popular", fresh: "New", none: "Nothing here yet.", next: "More", desc: "A routing group for magpie: {}",
    how: "How it routes", rest: "Anything else", nModels: "{} models", all: "Show all {}", stays: "Stays", classifier: "Intent told by", compactTurn: "Compacting the conversation", then: "then {}",
  },
  zh: {
    open: "在 magpie 中打开", download: "还没有 magpie？下载", by: "作者 {}", models: "模型", matches: "匹配", routing: "路由", rules: "规则",
    when: "当", otherwise: "总是", tokens: "≥ {} tokens", images: "带图片", effort: "推理 ≥ {}", anyEffort: "任意推理", compact: "压缩对话时",
    tokensOp: "{op} {n} tokens", effortLte: "推理 ≤ {}", effortOn: "推理开启", effortOff: "推理关闭", effortIs: "推理是 {}", effortNot: "推理不是 {}",
    notAgent: "不是 {}", subagent: "子代理发出", notSubagent: "不是子代理发出", inFolders: "在 {} 中", notInFolders: "不在 {} 中",
    textCond: { message: "消息{op}「{text}」", system: "系统提示词{op}「{text}」", last: "最后一条用户消息{op}「{text}」" },
    textOps: { contains: "包含", excludes: "不包含", starts: "开头是", matches: "匹配" },
    uses: "{} 人在用", likes: "{} 赞", text: "复制为文字", copy: "复制", copied: "已复制", report: "举报", like: "赞",
    fine: "magpie 会先列出要添加的内容，以及其中哪些模型你已经有了，再添加。",
    more: "更多路由组", gone: "这个路由组已不再分享。",
    gallery: "路由组", gallerySub: "magpie 用户分享的路由组。在 magpie 中打开即可添加。", search: "按名称或模型搜索", go: "搜索",
    top: "最热", fresh: "最新", none: "这里还没有内容。", next: "更多", desc: "magpie 路由组：{}",
    how: "怎么路由", rest: "其他", nModels: "{} 个模型", all: "显示全部 {} 个", stays: "会话保持", classifier: "意图判断", compactTurn: "压缩对话", then: "其次 {}",
  },
  ja: {
    open: "magpie で開く", download: "magpie をお持ちでない方はダウンロード", by: "作成者 {}", models: "モデル", matches: "マッチ", routing: "ルーティング", rules: "ルール",
    when: "条件", otherwise: "常に", tokens: "≥ {} トークン", images: "画像あり", effort: "推論 ≥ {}", anyEffort: "推論あり", compact: "会話の圧縮時",
    tokensOp: "{op} {n} トークン", effortLte: "推論 ≤ {}", effortOn: "推論オン", effortOff: "推論オフ", effortIs: "推論が {}", effortNot: "推論が {} 以外",
    notAgent: "{} 以外", subagent: "サブエージェントから", notSubagent: "サブエージェント以外から", inFolders: "{} 内", notInFolders: "{} 以外",
    textCond: { message: "メッセージが「{text}」{op}", system: "システムプロンプトが「{text}」{op}", last: "最後のユーザーメッセージが「{text}」{op}" },
    textOps: { contains: "を含む", excludes: "を含まない", starts: "で始まる", matches: "にマッチ" },
    uses: "{} 人が使用中", likes: "{} いいね", text: "テキストとしてコピー", copy: "コピー", copied: "コピーしました", report: "報告", like: "いいね",
    fine: "magpie は追加する前に、内容とお持ちのモデルを表示します。",
    more: "他のルーティンググループ", gone: "このルーティンググループは共有されていません。",
    gallery: "ルーティンググループ", gallerySub: "magpie ユーザーが共有したルーティンググループ。magpie で開くと追加できます。", search: "名前またはモデルで検索", go: "検索",
    top: "人気", fresh: "新着", none: "まだありません。", next: "次へ", desc: "magpie のルーティンググループ：{}",
    how: "振り分け方", rest: "それ以外", nModels: "{} モデル", all: "{} 件すべて表示", stays: "維持", classifier: "意図の判定", compactTurn: "会話の圧縮", then: "次に {}",
  },
};
const LANG_NAMES = { en: "en", zh: "zh-CN", ja: "ja" };

// SAY is what the stage says as it plays; {x} are filled in on the page
const SAY = {
  en: {
    agent: "Your agent", intro: "Your agent sends each turn to magpie. magpie checks the rules from the top, and the first that matches picks the model.", introSim: "Your agent sends each request to magpie.",
    newTurn: "A new turn: {s}", classifying: "Classifying…", rule: "Rule {n}", matched: "Rule {n} matches, so {m} answers. The rest of the group waits behind it in case it fails.",
    rest: "No rule matches, so “{mode}” picks from all {count} models.", tool: "Tool result", same: "Same turn", stay: "The turn’s tool round stays on {m}; the rules aren’t checked again.",
    req: "Request {k}", goes: "Request {k} goes to {m}.", tag429: "429 · rate limited", limited: "rate limited", limitedCap: "{m} is rate limited. magpie passes the request on; your agent never sees the error.",
    usedUp: "used up", usedUpCap: "{m} is used up, so the next request goes to the next model.",
  },
  zh: {
    agent: "你的 Agent", intro: "你的 Agent 每轮对话都发给 magpie。magpie 从上往下检查规则，第一条匹配的决定用哪个模型。", introSim: "你的 Agent 把每个请求发给 magpie。",
    newTurn: "新的一轮：{s}", classifying: "判断意图…", rule: "规则 {n}", matched: "匹配规则 {n}，由 {m} 回答；组里其他模型排在后面，它失败时接手。",
    rest: "没有规则匹配，按「{mode}」从全部 {count} 个模型中选。", tool: "工具结果", same: "同一轮", stay: "同一轮的工具调用留在 {m}，不再重新匹配规则。",
    req: "第 {k} 个请求", goes: "第 {k} 个请求交给 {m}。", tag429: "429 · 限流", limited: "限流中", limitedCap: "{m} 被限流，magpie 把请求转给下一个模型，你的 Agent 看不到这个错误。",
    usedUp: "已用完", usedUpCap: "{m} 已用完，下一个请求交给下一个模型。",
  },
  ja: {
    agent: "エージェント", intro: "エージェントは各ターンを magpie に送ります。magpie は上からルールを確認し、最初に一致したルールがモデルを決めます。", introSim: "エージェントは各リクエストを magpie に送ります。",
    newTurn: "新しいターン：{s}", classifying: "意図を判定中…", rule: "ルール {n}", matched: "ルール {n} に一致、{m} が応答します。他のモデルは失敗に備えて後ろで待機します。",
    rest: "どのルールにも一致しないため、「{mode}」で {count} モデルから選びます。", tool: "ツール結果", same: "同じターン", stay: "同じターンのツール呼び出しは {m} のまま。ルールは確認し直しません。",
    req: "リクエスト {k}", goes: "リクエスト {k} は {m} へ。", tag429: "429 · レート制限", limited: "レート制限中", limitedCap: "{m} がレート制限中。magpie は次のモデルに回し、エージェントにエラーは見えません。",
    usedUp: "使い切り", usedUpCap: "{m} を使い切ったので、次のリクエストは次のモデルへ。",
  },
};

// MODES is how each routing spreads requests, as the docs' start page says
const MODES = {
  en: { "": "The model with room to spare whose limit resets soonest goes first.", order: "The first model takes every request until it can’t answer.", rotate: "Each request goes to the next model; tool rounds stay.", usage: "The model with the most left goes first.", pace: "The model with the most left per hour until its reset goes first.", weight: "Requests are spread by each model’s weight.", drain: "One model until it’s used up, then the next.", "pace-drain": "Pick by what’s left per hour, use it up, then pick again.", free: "What costs nothing goes first.", fast: "The one that answered fastest lately goes first.", cheap: "The model that costs least right now goes first.", expiring: "Free quota that expires soonest goes first; paid only once it runs out.", "free-cheap": "Free quota first, then the cheapest paid model.", fit: "Each request goes to the smallest context window that holds it.", manual: "The model picked takes every request.", dynamic: "Each turn is judged for how hard it is, then goes to the model that fits it best by speed, health and quota left." },
  zh: { "": "额度有余的模型中，最先重置的先用。", order: "第一个模型接下每个请求，直到它答不了。", rotate: "每个请求交给下一个模型，工具调用不换。", usage: "剩余最多的先用。", pace: "到重置前每小时剩余最多的先用。", weight: "按每个模型的权重分配请求。", drain: "一个模型用完，再换下一个。", "pace-drain": "按每小时剩余挑一个，用完再挑。", free: "不花钱的先用。", fast: "最近回得最快的先用。", cheap: "现在最便宜的模型先用。", expiring: "快到期的免费额度先用，用完才用付费的。", "free-cheap": "先用免费额度，再用最便宜的付费模型。", fit: "每个请求交给上下文刚好装得下它的模型。", manual: "选定的模型接下每个请求。", dynamic: "每一轮先判断难度，再按速度、状态和剩余额度交给最合适的模型。" },
  ja: { "": "余裕のあるモデルのうち、リセットが最も近いものを先に使います。", order: "応答できなくなるまで最初のモデルが全リクエストを受けます。", rotate: "リクエストごとに次のモデルへ。ツール呼び出しは同じまま。", usage: "残りが最も多いモデルを先に使います。", pace: "リセットまでの 1 時間あたりの残りが最も多いモデルを先に使います。", weight: "各モデルの重みでリクエストを配分します。", drain: "使い切るまで 1 つのモデル、その後に次へ。", "pace-drain": "1 時間あたりの残りで選び、使い切ってから選び直します。", free: "無料で使えるものから使います。", fast: "最近いちばん速く応答したものから使います。", cheap: "今いちばん安いモデルから使います。", expiring: "期限が近い無料枠から使い、なくなってから有料を使います。", "free-cheap": "無料枠を先に、次にいちばん安い有料モデルを使います。", fit: "各リクエストを、収まる中でコンテキストがいちばん小さいモデルに送ります。", manual: "選んだモデルが全リクエストを受けます。", dynamic: "ターンごとに難しさを判断し、速度・状態・残りの枠からいちばん合うモデルに送ります。" },
};

// langOf is the page's language: ?lang=, then the browser's first that
// the pages have, then English
export function langOf(req) {
  const url = new URL(req.url);
  const asked = (url.searchParams.get("lang") || "").toLowerCase();
  if (T[asked]) return { lang: asked, pinned: true };
  for (const part of (req.headers.get("Accept-Language") || "").split(",")) {
    const tag = part.split(";")[0].trim().toLowerCase().slice(0, 2);
    if (T[tag]) return { lang: tag, pinned: false };
  }
  return { lang: "en", pinned: false };
}

export const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
const fill = (s, v) => s.replace("{}", () => String(v));

// chain is the members in order, with arrows when the group goes down them
// in order, or dots when it spreads over them; more is how many it has
// besides, not named
function chain(members, routing, most = Infinity, more = 0) {
  const arrow = !routing || routing === "order" || routing === "drain";
  const shown = members.slice(0, most);
  const out = shown.map((m) => `<span class="m">${esc(m)}</span>`).join(arrow ? `<span class="arr">→</span>` : `<span class="arr">·</span>`);
  const rest = members.length - shown.length + more;
  return out + (rest ? `<span class="arr">+${rest}</span>` : "");
}

const STAYS = {
  en: { "": "Auto", auto: "Auto", session: "Session", turn: "Within a turn", off: "Off", strict: "Strict" },
  zh: { "": "自动", auto: "自动", session: "整个会话", turn: "一轮之内", off: "关闭", strict: "严格" },
  ja: { "": "自動", auto: "自動", session: "セッション", turn: "ターン内", off: "オフ", strict: "厳格" },
};

// ICONS is a member's provider's logo in /icons; MONO are the ones drawn
// in currentColor, which an <img> draws black, turned white in the dark
const ICONS = {
  codex: "codex-color.svg", chatgpt: "openai.svg", openai: "openai.svg", claude: "claude-color.svg", anthropic: "claude-color.svg",
  copilot: "githubcopilot.svg", "github-copilot": "githubcopilot.svg", gemini: "gemini-color.svg", google: "gemini-color.svg",
  antigravity: "antigravity-color.svg", deepseek: "deepseek-color.svg", cursor: "cursor.svg", xai: "xai.svg", grok: "xai.svg",
  kimi: "kimi.svg", "kimi-code": "kimi.svg", moonshot: "kimi.svg", zhipu: "zhipu-color.svg", glm: "zhipu-color.svg", qwen: "qwen-color.svg",
  minimax: "minimax-color.svg", mistral: "mistral-color.svg", openrouter: "openrouter.svg", groq: "groq.svg", ollama: "ollama.svg",
  volcengine: "volcengine-color.svg", opencode: "opencode.svg", "opencode-zen": "opencode.svg", factory: "factory.svg", devin: "devin.svg",
  zcode: "zcode.png", vercel: "vercel.svg", nvidia: "nvidia-color.svg", modelscope: "modelscope-color.svg", longcat: "longcat.svg", meta: "meta-color.svg",
};
const MONO = new Set(["openai.svg", "cursor.svg", "xai.svg", "githubcopilot.svg", "openrouter.svg", "groq.svg", "ollama.svg", "opencode.svg", "factory.svg", "devin.svg", "vercel.svg", "kimi.svg", "longcat.svg"]);
const EFFORTS = /^(none|minimal|low|medium|high|xhigh|max)$/;

// split is a member as its provider, its model and the reasoning it is
// fixed at (provider/model:high)
function split(id) {
  const s = String(id);
  const slash = s.indexOf("/");
  let name = slash > 0 ? s.slice(slash + 1) : s;
  let effort = "";
  const c = name.lastIndexOf(":");
  if (c > 0 && EFFORTS.test(name.slice(c + 1))) [name, effort] = [name.slice(0, c), name.slice(c + 1)];
  return { provider: slash > 0 ? s.slice(0, slash) : "", name, effort };
}

// chip is a member as its provider's logo, its model's name and its
// reasoning; the whole id is its title
function chip(id, effort = "", index = 0) {
  const m = split(id);
  const icon = ICONS[m.provider.replace(/^free:/, "").replace(/-plugin$/, "")];
  const ic = icon ? `<img class="ic${MONO.has(icon) ? " bird" : ""}" src="/icons/${icon}" alt="">` : `<span class="ic t">${esc((m.provider || m.name).slice(0, 1).toUpperCase())}</span>`;
  const eff = effort || m.effort;
  return `<span class="mc" title="${esc(id)}">${index ? `<span class="ix">${index}</span>` : ""}${ic}<span class="mn">${esc(m.name)}</span>${eff ? `<span class="eff">${esc(eff)}</span>` : ""}</span>`;
}

// gist is an intent's first sentence, and the rest after it
function gist(s) {
  const m = s.match(/^(.+?[.。!?！？])(\s+|$)/s);
  return m ? [m[1], s.slice(m[0].length)] : [s, ""];
}

const TOKEN_OPS = { gte: "≥", gt: ">", lt: "<", lte: "≤" };
const MAX_WHERE_TEXT = 48;

function clipText(s, max) {
  const chars = [...s];
  return chars.length > max ? chars.slice(0, max).join("") + "…" : s;
}

// whereText formats one condition from r.where as [short, full]; full is
// non-empty only when a long text or regex was folded so opening the row
// shows it whole (#10283).
function whereText(c, t) {
  if (!c || typeof c !== "object") return ["", ""];
  const field = typeof c.field === "string" ? c.field.trim().toLowerCase() : "";
  const op = typeof c.op === "string" ? c.op.trim().toLowerCase() : "";
  const val = c.value == null ? "" : String(c.value).trim();
  if (!field && !op && !val) return ["", ""];
  switch (field) {
    case "tokens": {
      const num = val !== "" ? Number(val) : NaN;
      const n = Number.isFinite(num) ? num.toLocaleString("en") : val;
      if (!n) break;
      return [t.tokensOp.replace("{op}", () => TOKEN_OPS[op] || op).replace("{n}", () => n), ""];
    }
    case "effort": {
      const v = val.toLowerCase();
      if (!v) break;
      if (op === "gte") return [fill(t.effort, v), ""];
      if (op === "lte") return [fill(t.effortLte, v), ""];
      if (v === "off" || v === "on") return [(op === "not") === (v === "on") ? t.effortOff : t.effortOn, ""];
      return [fill(op === "not" ? t.effortNot : t.effortIs, v), ""];
    }
    case "agent": {
      const agents = val.split(/[,|\s]+/).filter(Boolean).join(" / ");
      if (!agents) break;
      return [op === "not" ? fill(t.notAgent, agents) : agents, ""];
    }
    case "subagent":
      return [op === "not" ? t.notSubagent : t.subagent, ""];
    case "message":
    case "system":
    case "last": {
      if (!val) break;
      const fmt = (text) => t.textCond[field].replace("{op}", () => t.textOps[op] || op).replace("{text}", () => text);
      const short = clipText(val, MAX_WHERE_TEXT);
      return short !== val ? [fmt(short), fmt(val)] : [fmt(val), ""];
    }
  }
  const raw = [field, op, val].filter(Boolean).join(" ");
  const short = clipText(raw, MAX_WHERE_TEXT);
  return short !== raw ? [short, raw] : [raw, ""];
}

// row is a rule as a row of the stage: its number, what the turn is, and
// the model it goes to first; the rest of its intent and the models after
// it show when the row is opened. data-turn is what the demo says of a
// turn it takes, data-m the model it names.
function row(r, n, t) {
  const when = [];
  const fullWhere = [];
  if (Number.isFinite(r.tokens) && r.tokens > 0) when.push(fill(t.tokens, r.tokens.toLocaleString("en")));
  if (r.images === true) when.push(t.images);
  if (typeof r.effort === "string" && r.effort) when.push(r.effort === "on" ? t.anyEffort : fill(t.effort, r.effort));
  if (Array.isArray(r.agents)) {
    const agents = r.agents.filter((a) => typeof a === "string" && a);
    if (agents.length) when.push(agents.join(", "));
  }
  if (r.compact === true) when.push(t.compactTurn);
  if (r.time && typeof r.time === "object" && typeof r.time.from === "string" && typeof r.time.to === "string")
    when.push(`${r.time.from}–${r.time.to}` + (Array.isArray(r.time.days) && r.time.days.length ? ` ${r.time.days.join(" ")}` : ""));
  if (Array.isArray(r.folders)) {
    const folders = r.folders.filter((p) => typeof p === "string" && p);
    if (folders.length) when.push(fill(t.inFolders, folders.join(" / ")));
  }
  if (Array.isArray(r.exceptFolders)) {
    const folders = r.exceptFolders.filter((p) => typeof p === "string" && p);
    if (folders.length) when.push(fill(t.notInFolders, folders.join(" / ")));
  }
  const where = Array.isArray(r.where) ? r.where : r.where && typeof r.where === "object" ? [r.where] : [];
  for (const c of where) {
    const [short, full] = whereText(c, t);
    if (short) when.push(short);
    if (full) fullWhere.push(full);
  }
  const intent = typeof r.intent === "string" ? r.intent.trim() : "";
  const [lead, rest] = intent ? gist(intent) : ["", ""];
  const said = [lead.replace(/[.。]$/, ""), ...when].filter(Boolean).join(" · ");
  const to = [r.use, ...(Array.isArray(r.more) ? r.more : [])].filter((m) => typeof m === "string" && m);
  const then = to.slice(1).map((m) => split(m).name);
  const more = [rest, ...fullWhere, then.length ? fill(t.then, then.join(", ")) : ""].filter(Boolean).join(" ");
  const kind = !said ? "always" : intent ? "intent" : "when";
  return {
    always: !said,
    html: `<li data-k="${kind}" data-turn="${esc(said || t.otherwise)}" data-m="${esc(to.length ? split(to[0]).name : "")}"><i class="no">${n}</i><b>${esc(said || t.otherwise)}</b><em>${to.length ? chip(to[0], typeof r.useEffort === "string" ? r.useEffort : "") : ""}</em>${more ? `<small>${esc(more)}</small>` : ""}<span class="tag"></span></li>`,
  };
}

// AGENT is the agent's card's mark: a terminal, in the ink's colour
export const HEART = `<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 20.5s-7.5-4.6-9.3-9.2C1.4 8 3.4 4.5 6.9 4.5c2.1 0 3.6 1.2 5.1 3 1.5-1.8 3-3 5.1-3 3.5 0 5.5 3.5 4.2 6.8-1.8 4.6-9.3 9.2-9.3 9.2z"/></svg>`;
const AGENT = `<svg class="ag" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="4.5" width="18" height="15" rx="3"/><path d="M7.5 10l3 2.5-3 2.5M12.5 15h4"/></svg>`;

// STAGE plays the group as magpie's Routing page plays a request: a magpie
// carries each turn from the agent to magpie, which checks the rules top
// first and sends it on to the first that matches; another brings the
// answer back. A tool round of the same turn stays on its model. A group
// with no rules sends requests as its routing does, and one rate limited
// passes the request on. It rests while out of sight; a row clicked opens
// and is played next. (A string in a template: no backslashes and no
// dollar-brace in it.)
const STAGE = `(()=>{const S=document.getElementById("demo");if(!S)return;
const q=s=>S.querySelector(s),T=JSON.parse(S.dataset.t),NS="http://www.w3.org/2000/svg";
const stage=q(".rt-stage"),svg=q(".rt-wires"),sky=q(".rt-sky"),src=q(".rt-src"),hub=q(".rt-hub"),pill=hub.querySelector("i"),who=src.querySelector("small"),cap=q(".rt-cap"),rows=[...S.querySelectorAll(".rt-accts>li")];
if(!rows.length)return;
const sim=S.classList.contains("sim"),mode=S.dataset.routing||"",still=matchMedia("(prefers-reduced-motion: reduce)").matches;
const f=(s,o)=>Object.keys(o).reduce((a,k)=>a.split("{"+k+"}").join(o[k]),s);
const who0=who.textContent,pill0=pill.textContent;
let t=0,trips=[],seen=false,cue=-1;
const path=()=>{const p=document.createElementNS(NS,"path");svg.appendChild(p);return p};
const wSrc=path();rows.forEach(r=>{r.wire=path()});
const again=(el,c)=>{el.classList.remove(c);void el.offsetWidth;el.classList.add(c)};
const wait=ms=>new Promise(res=>trips.push({t0:t,dur:ms,res}));
const fly=(c,p,rev,ms)=>new Promise(res=>trips.push({c,p,rev,t0:t,dur:still?0:ms,res}));
function layout(){const r=stage.getBoundingClientRect(),box=el=>{const b=el.getBoundingClientRect();return{l:b.left-r.left,r:b.right-r.left,t:b.top-r.top,b:b.bottom-r.top,cx:(b.left+b.right)/2-r.left,cy:(b.top+b.bottom)/2-r.top}};
svg.setAttribute("viewBox","0 0 "+r.width+" "+r.height);sky.setAttribute("viewBox","0 0 "+r.width+" "+r.height);
const s=box(src),h=box(hub);wSrc.setAttribute("d",h.l>s.r?"M"+s.r+" "+s.cy+" L"+h.l+" "+h.cy:"M"+s.cx+" "+s.b+" L"+h.cx+" "+h.t);
for(const x of rows){const b=box(x);if(b.l>h.r){const m=(h.r+b.l)/2;x.wire.setAttribute("d","M"+h.r+" "+h.cy+" C"+m+" "+h.cy+" "+m+" "+b.cy+" "+b.l+" "+b.cy)}
else{const l=b.l-14;x.wire.setAttribute("d","M"+h.cx+" "+h.b+" C"+h.cx+" "+(h.b+26)+" "+l+" "+(h.b+2)+" "+l+" "+(h.b+28)+" L"+l+" "+(b.cy-10)+" Q"+l+" "+b.cy+" "+b.l+" "+b.cy)}}}
const FL='<g class="rt-lift"><g transform="scale(1.2) translate(-6.5 3.2)"><path class="wing far" d="M-14.5 -3.4C-16.5 -9.5 -14.2 -15 -8.6 -18.6C-9.4 -12.6 -9.6 -7.4 -9.2 -3.2Z"/><path class="tail" d="M-31.5 3.1L-18.6 -1.8L-17.4 1.2L-30.8 4.6Z"/><ellipse class="body" cx="-12.2" cy="-1.4" rx="7.6" ry="3.9"/><ellipse class="belly" cx="-12.8" cy="0.4" rx="4.3" ry="1.6"/><circle class="body" cx="-4.9" cy="-3.7" r="3.1"/><path class="body" d="M-2.3 -4.8L1.4 -3.3L-2.3 -2.2Z"/><g class="wing near"><path d="M-15.6 -3.2C-17.8 -10.2 -15.2 -16.4 -8.4 -20.4C-9.3 -13.6 -9.4 -7.8 -8.8 -2.8Z"/><path class="bar" d="M-14.6 -5.6C-15.4 -10.4 -13.8 -14.4 -10.4 -17.2"/></g></g></g>';
function carrier(dot){if(!dot){dot=document.createElementNS(NS,"circle");dot.setAttribute("r",4.5);dot.setAttribute("class","pkt");dot.setAttribute("visibility","hidden");sky.appendChild(dot)}
const b=document.createElementNS(NS,"g");b.setAttribute("class","rt-flier"+(still?" calm":""));b.setAttribute("visibility","hidden");b.innerHTML=FL;sky.appendChild(b);return{dot,b}}
function away(c){const b=c.b;if(!b)return;c.b=null;const w=still?500:0;setTimeout(()=>b.classList.add("away"),w);setTimeout(()=>b.remove(),w+450)}
function pose(tr,e){const p=tr.p,L=p.getTotalLength();if(!L)return;const d=(tr.rev?1-e:e)*L,pt=p.getPointAtLength(d),c=tr.c;
c.dot.setAttribute("cx",pt.x.toFixed(1));c.dot.setAttribute("cy",pt.y.toFixed(1));c.dot.removeAttribute("visibility");
const b=c.b;if(!b)return;const a=p.getPointAtLength(Math.max(0,d-3)),z=p.getPointAtLength(Math.min(L,d+3)),sg=tr.rev?-1:1;
let vx=(z.x-a.x)*sg,vy=(z.y-a.y)*sg;if(Math.abs(vx)+Math.abs(vy)<.01){vx=b._vx||sg;vy=0}b._vx=vx;
const aim=Math.max(-24,Math.min(24,Math.atan2(vy,Math.abs(vx))*180/Math.PI)),flip=vx<0;
b._a=b._a===undefined||b._flip!==flip?aim:b._a+(aim-b._a)*.2;b._flip=flip;b.removeAttribute("visibility");
b.setAttribute("transform","translate("+pt.x.toFixed(1)+" "+pt.y.toFixed(1)+") scale("+(flip?-1:1)+" 1) rotate("+b._a.toFixed(1)+")")}
function show(s){cap.textContent=s;again(cap,"in")}
const said=sim?[T.intro].concat(...rows.map(r=>{const m=r.dataset.m;return[f(T.goes,{k:"999",m}),f(T.limitedCap,{m}),f(T.usedUpCap,{m})]})):[T.intro,T.rest].concat(...rows.map((r,i)=>{const m=r.dataset.m;return[f(T.newTurn,{s:r.dataset.turn}),f(T.matched,{n:String(i+1),m}),f(T.stay,{m})]}));
let fitW=-1;function fit(){const w=cap.offsetWidth;if(!w||w===fitW)return;fitW=w;const z=cap.cloneNode();z.removeAttribute("aria-live");z.style.cssText="position:absolute;visibility:hidden;left:0;top:0;min-height:0;width:"+w+"px";S.appendChild(z);let h=0;for(const s of said){z.textContent=s;h=Math.max(h,z.getBoundingClientRect().height)}z.remove();cap.style.minHeight=Math.ceil(h)+"px"}
function lit(r){rows.forEach(x=>{x.classList.toggle("on",x===r);x.wire.classList.toggle("live",x===r)});wSrc.classList.toggle("live",!!r)}
function tag(r,s){r.querySelector(".tag").textContent=s;r.classList.add("tagged");setTimeout(()=>r.classList.remove("tagged"),1600)}
async function home(c,r){away(c);again(r,"land");await wait(450);const d=carrier(c.dot);d.dot.classList.add("back");d.dot.setAttribute("r",4);await fly(d,r.wire,true,380);await fly(d,wSrc,true,340);away(d);d.dot.remove()}
async function trip(r,at){const c=carrier();again(src,"tick");await fly(c,wSrc,false,420);again(hub,"tick");if(at)await at();lit(r);await fly(c,r.wire,false,460);await home(c,r)}
const last=rows.findIndex(r=>r.dataset.k==="always");
async function turn(i){const r=rows[i],k=r.dataset.k,m=r.dataset.m;who.textContent=who0;pill.textContent=pill0;lit(null);
show(f(T.newTurn,{s:r.dataset.turn}));await wait(900);
await trip(r,async()=>{if(k==="intent"&&S.hasAttribute("data-cls")){pill.textContent=T.classifying;await wait(900)}
for(let j=0;j<i&&!still;j++){rows[j].classList.add("scan");await wait(110);rows[j].classList.remove("scan")}
const n=String(i+1);pill.textContent=k==="rest"?m:f(T.rule,{n});tag(r,k==="rest"?m:"✓ "+f(T.rule,{n}));show(k==="rest"?T.rest:f(T.matched,{n,m}))});
if(k!=="rest"&&S.hasAttribute("data-stays")){await wait(1100);who.textContent=T.tool;pill.textContent=T.same;show(f(T.stay,{m}));await trip(r)}
await wait(1900)}
async function rules(){show(T.intro);await wait(2600);let i=0;for(;;){if(cue>=0){i=cue;cue=-1}await turn(i);i=last>=0&&i>=last?0:(i+1)%rows.length}}
const n=rows.length,U=[.5,.2,.35,.1,.42,.28],left=rows.map((_,j)=>1-j*.15),used=rows.map((_,j)=>U[j%6]),down=rows.map(()=>0),hits=rows.map(()=>0),w=rows.map(r=>Math.round(10*(+r.dataset.w||1))),cw=rows.map(()=>0);
const bars=["","drain","pace","pace-drain","usage"].includes(mode);if(sim&&bars)S.dataset.bars="";
function bar(j){const b=rows[j].querySelector(".bar>i");if(b)b.style.transform="scaleX("+Math.max(0,Math.min(1,mode==="usage"?used[j]:left[j])).toFixed(3)+")"}
function st(j,s){rows[j].querySelector("em").textContent=s||""}
function most(a){let x=-1;a.forEach((v,j)=>{if(!down[j]&&(x<0||v>a[x]))x=j});return x<0?0:x}
function target(){let x;if(mode==="rotate"){for(let j=0;j<n;j++){x=(k+j)%n;if(!down[x])return x}return k%n}
if(mode==="usage")return most(used.map(u=>-u));
if(mode==="weight"){const tot=w.reduce((a,b)=>a+b,0);cw.forEach((_,j)=>cw[j]+=w[j]);x=most(cw);cw[x]-=tot;return x}
if(mode==="manual")return Math.max(0,rows.findIndex(r=>r.hasAttribute("data-pick")));
if(mode==="pace")return most(left);
const lim=mode==="drain"||mode==="pace-drain"?.05:mode?-1:.3;x=left.findIndex((v,j)=>!down[j]&&v>lim);return x<0?most(left):x}
let k=0;
async function req(){k++;down.forEach((d,j)=>{if(d&&!--down[j]){rows[j].classList.remove("rest");rows[j].wire.classList.remove("rest");st(j,"")}});
if(bars&&mode!=="usage"&&Math.max(...left)<.2)left.forEach((_,j)=>{left[j]=1-j*.15;bar(j);st(j,"")});
if(mode==="usage"&&Math.min(...used)>.85)used.forEach((_,j)=>{used[j]=U[j%6];bar(j)});
let x=target();const c=carrier();who.textContent=f(T.req,{k});again(src,"tick");await fly(c,wSrc,false,380);again(hub,"tick");
for(let tries=0;tries<n;tries++){const r=rows[x],m=r.dataset.m;lit(r);if(!tries)show(f(T.goes,{k,m}));await fly(c,r.wire,false,420);
if(mode==="order"&&n>1&&++hits[x]%3===0){again(r,"hit");tag(r,T.tag429);down[x]=3;r.classList.add("rest");r.wire.classList.add("rest");st(x,T.limited);show(f(T.limitedCap,{m}));
c.dot.classList.add("back");await fly(c,r.wire,true,320);c.dot.classList.remove("back");lit(null);await wait(700);x=target();continue}
if(mode==="usage")used[x]+=.14;else left[x]=Math.max(0,left[x]-.16);bar(x);
if(left[x]<=.05&&(mode==="drain"||mode==="pace-drain")){st(x,T.usedUp);show(f(T.usedUpCap,{m}))}
await home(c,r);return}}
async function play(){show(T.intro);await wait(2200);for(;;){await req();await wait(still?900:600)}}
rows.forEach((_,j)=>bar(j));
function step(){const now=trips;trips=[];for(const tr of now){const e=tr.dur?Math.min(1,(t-tr.t0)/tr.dur):1;if(tr.c)pose(tr,e<.5?2*e*e:1-Math.pow(-2*e+2,2)/2);if(e>=1)tr.res();else trips.push(tr)}}
let prev=0;function frame(now){const dt=Math.min(now-(prev||now),50);prev=now;if(seen&&!document.hidden){t+=dt;step()}requestAnimationFrame(frame)}
if(!sim)rows.forEach((r,j)=>r.addEventListener("click",()=>{r.classList.toggle("open");cue=j}));
new IntersectionObserver(es=>{seen=es.some(e=>e.isIntersecting)}).observe(stage);
new ResizeObserver(()=>{layout();fit()}).observe(stage);layout();fit();if(document.fonts)document.fonts.ready.then(()=>{fitW=-1;fit()});
(sim?play:rules)();requestAnimationFrame(frame)})();`;

// MORE shows every model when the reader asks
const MORE = `(()=>{const b=document.getElementById("more"),m=document.getElementById("models");if(!b||!m)return;b.addEventListener("click",()=>{m.classList.add("all");b.remove()})})();`;

// THEME is the site's theme pick, as its pages run it, before the page
// draws
export const THEME = `(()=>{let m="system";try{m=localStorage.getItem("theme")||"system"}catch{}const q=matchMedia("(prefers-color-scheme: dark)");const a=()=>{const t=m==="system"?(q.matches?"dark":"light"):m;document.documentElement.dataset.theme=t;document.querySelector('meta[name="theme-color"]').content=t==="dark"?"#0b0b0c":"#fafafa"};q.addEventListener("change",()=>m==="system"&&a());a()})();`;

const STYLE = `
body { min-height: 100vh; min-height: 100dvh; display: flex; flex-direction: column; }
.stage { flex: 1; display: grid; place-items: center; padding: 48px 16px 64px; }
.card { width: 100%; max-width: 520px; background: var(--card); border: 1px solid var(--line); border-radius: 20px; box-shadow: var(--shadow); padding: 34px 30px 26px; }
.mark { display: flex; justify-content: center; margin-bottom: 20px; }
.mark .tile { width: 52px; height: 52px; border-radius: 14px; border: 1px solid var(--line); display: grid; place-items: center; background: var(--bg); }
.mark .tile img { width: 30px; height: 30px; }
h1 { font-size: 23px; letter-spacing: -.02em; line-height: 1.25; margin: 0 0 6px; font-weight: 660; overflow-wrap: anywhere; text-align: center; }
.sub { color: var(--ink3); font-size: 14px; margin: 0 0 8px; text-align: center; overflow-wrap: anywhere; }
.desc { color: var(--ink2); font-size: 15px; margin: 8px 0 0; text-align: center; overflow-wrap: anywhere; }
dl { margin: 22px 0 24px; border-top: 1px solid var(--line); }
dl > div { display: grid; grid-template-columns: 84px minmax(0, 1fr); gap: 12px; padding: 10px 0; border-bottom: 1px solid var(--line); font-size: 14px; }
dt { color: var(--ink3); }
dd { margin: 0; color: var(--ink); overflow-wrap: anywhere; }
.m { display: inline-block; font-size: 12.5px; border: 1px solid var(--line); border-radius: 999px; padding: 0 8px; margin: 2px 0; color: var(--ink2); overflow-wrap: anywhere; }
.arr { color: var(--ink3); margin: 0 5px; font-size: 12.5px; }
.card.gp { max-width: 820px; }
.sec { margin: 26px 0 0; }
.sec h2 { font-size: 12.5px; font-weight: 600; color: var(--ink3); margin: 0 0 10px; display: flex; gap: 6px; }
.sec h2 span { font-weight: 400; }
.flow { margin-top: 30px; }
.rt-stage { position: relative; display: grid; grid-template-columns: 112px 112px minmax(0, 1fr); column-gap: 52px; align-items: center; padding: 6px 0; }
.rt-wires, .rt-sky { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; pointer-events: none; }
.rt-sky { z-index: 2; }
.rt-wires path { fill: none; stroke: var(--line); stroke-width: 1.5; transition: opacity .3s ease; }
.rt-wires path.live { stroke: var(--ink3); stroke-dasharray: 3 5; animation: rtflow .7s linear infinite; }
.rt-wires path.rest { stroke-dasharray: 2 6; opacity: .45; }
@keyframes rtflow { to { stroke-dashoffset: -8; } }
.rt-sky .pkt { fill: var(--ink); filter: drop-shadow(0 0 3px var(--ink3)); }
.rt-sky .pkt.back { fill: var(--card); stroke: var(--ink); stroke-width: 2.25; }
.rt-flier { color: var(--ink); }
.rt-flier .body, .rt-flier .tail, .rt-flier .wing path:first-child, .rt-flier .wing.far { fill: currentColor; }
.rt-flier .wing.far { opacity: .45; }
.rt-flier .belly { fill: var(--card); }
.rt-flier .wing .bar { fill: none; stroke: var(--card); stroke-width: 1.3; stroke-linecap: round; }
.rt-flier .wing { transform-box: fill-box; transform-origin: 50% 100%; animation: rtflap .42s cubic-bezier(.45, 0, .3, 1) infinite; }
.rt-flier .wing.far { animation-delay: -.03s; }
@keyframes rtflap { 0%, 100% { transform: scaleY(1); } 55% { transform: scaleY(-.62) skewX(-8deg); } }
.rt-flier .rt-lift { animation: rtcome .3s cubic-bezier(.23, 1, .32, 1); transition: transform .45s cubic-bezier(.23, 1, .32, 1), opacity .3s ease; }
.rt-flier.away .rt-lift { transform: translate(14px, -16px) scale(.8); opacity: 0; }
@keyframes rtcome { from { transform: translate(-6px, -10px) scale(.85); opacity: 0; } }
.rt-flier.calm .wing { animation: none; }
.rt-flier.calm .rt-lift { animation: rtfade .2s ease; transition: opacity .25s ease; }
.rt-flier.calm.away .rt-lift { transform: none; opacity: 0; }
@keyframes rtfade { from { opacity: 0; } }
.rt-node { position: relative; z-index: 1; min-width: 0; display: flex; flex-direction: column; align-items: center; gap: 2px; padding: 14px 8px 12px; background: var(--card); border: 1px solid var(--line); border-radius: 14px; text-align: center; }
.rt-node .ag, .rt-node img { width: 28px; height: 28px; margin-bottom: 4px; color: var(--ink); }
.rt-node b { font-size: 13.5px; font-weight: 600; }
.rt-node small { min-height: 18px; max-width: 100%; font-size: 12px; color: var(--ink3); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rt-hub { border-color: var(--ink); box-shadow: 0 0 0 4px var(--bg2); }
.rt-hub i { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-style: normal; font-size: 11.5px; font-weight: 560; margin-top: 6px; padding: 2px 9px; border-radius: 999px; background: var(--ink); color: var(--card); }
.rt-hub.tick, .rt-src.tick { animation: rttick .4s cubic-bezier(.23, 1, .32, 1); }
@keyframes rttick { 40% { transform: scale(1.04); } }
.rt-accts { position: relative; z-index: 1; min-width: 0; list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; }
.rt-accts li { position: relative; display: grid; grid-template-columns: 18px minmax(0, 1fr) auto; align-items: center; column-gap: 10px; row-gap: 6px; padding: 7px 8px 7px 9px; background: var(--card); border: 1px solid var(--line); border-radius: 12px; font-size: 13.5px; transition: border-color .2s ease, background-color .2s ease, opacity .3s ease; }
.flow:not(.sim) .rt-accts li { cursor: pointer; }
.rt-accts .no { width: 18px; height: 18px; border-radius: 50%; border: 1px solid var(--line); display: grid; place-items: center; font-style: normal; font-size: 11px; font-weight: 560; color: var(--ink3); font-variant-numeric: tabular-nums; transition: background-color .2s ease, color .2s ease, border-color .2s ease; }
.rt-accts li > b { min-width: 0; font-weight: 500; color: var(--ink); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rt-accts li > em { min-width: 0; max-width: 210px; display: flex; justify-content: flex-end; font-style: normal; font-size: 12px; color: var(--ink3); white-space: nowrap; font-variant-numeric: tabular-nums; }
.rt-accts li > small { grid-column: 2 / 4; display: none; font-size: 12.5px; line-height: 1.5; color: var(--ink3); overflow-wrap: anywhere; }
.rt-accts li.open > small { display: block; }
.rt-accts li.open > b { white-space: normal; overflow-wrap: anywhere; }
.rt-accts li.scan { background: var(--bg2); }
.rt-accts li.on { border-color: var(--ink); }
.rt-accts li.on .no { background: var(--ink); border-color: var(--ink); color: var(--card); }
.rt-accts li.on .mc { border-color: var(--ink3); color: var(--ink); }
.rt-accts li.land .mc { animation: land .26s cubic-bezier(.23, 1, .32, 1); }
@keyframes land { from { transform: scale(.94); } }
.rt-accts li.rest { border-style: dashed; }
.rt-accts li.rest > :not(.tag) { opacity: .5; }
.rt-accts li.hit { animation: rthit .45s cubic-bezier(.23, 1, .32, 1); }
@keyframes rthit { 20% { transform: translateX(-5px); } 40% { transform: translateX(4px); } 60% { transform: translateX(-2px); } 80% { transform: translateX(1px); } }
.rt-accts .tag { position: absolute; right: 10px; top: -10px; padding: 1px 8px; border-radius: 6px; background: var(--ink); color: var(--card); font: 600 11px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace; opacity: 0; transform: translateY(4px) scale(.95); transition: opacity .2s ease, transform .2s cubic-bezier(.23, 1, .32, 1); pointer-events: none; }
.rt-accts li.tagged .tag { opacity: 1; transform: none; }
.rt-accts .bar { grid-column: 2 / 4; display: none; height: 4px; border-radius: 2px; background: var(--bg2); overflow: hidden; }
.flow[data-bars] .bar { display: block; }
.rt-accts .bar > i { display: block; height: 100%; background: var(--ink3); transform-origin: left; transition: transform .3s cubic-bezier(.23, 1, .32, 1), background-color .2s ease; }
.rt-accts li.on .bar > i { background: var(--ink); }
.rt-cap { box-sizing: border-box; margin: 16px 0 0; padding-top: 12px; border-top: 1px solid var(--line); min-height: calc(3.2em + 13px); font-size: 14px; line-height: 1.6; color: var(--ink); overflow-wrap: anywhere; }
.rt-cap.in { animation: rtin .3s cubic-bezier(.23, 1, .32, 1); }
@keyframes rtin { from { opacity: 0; transform: translateY(4px); } }
.mc { display: inline-flex; align-items: center; gap: 6px; height: 22px; max-width: 100%; padding: 0 9px; border: 1px solid var(--line); border-radius: 999px; background: var(--card); font-size: 12.5px; color: var(--ink2); white-space: nowrap; transition: border-color .2s ease, color .2s ease; }
.mc .ic { width: 14px; height: 14px; flex: none; }
.mc > .ic:first-child { margin-left: -3px; }
.mc .ic.t { display: grid; place-items: center; border-radius: 4px; background: var(--bg2); font-size: 9px; font-weight: 600; }
.mc .mn { overflow: hidden; text-overflow: ellipsis; }
.mc .eff, .mc .ix { color: var(--ink3); font-size: 11.5px; font-variant-numeric: tabular-nums; }
.models { display: flex; flex-wrap: wrap; gap: 6px; }
.models:not(.all) > :nth-child(n+9) { display: none; }
.more { margin: 10px 0 0; padding: 0; border: 0; background: none; font: inherit; font-size: 13px; color: var(--ink2); cursor: pointer; }
@media (hover: hover) and (pointer: fine) { .more:hover { color: var(--ink); } .flow:not(.sim) .rt-accts li:not(.on):hover { background: var(--bg2); } }
.gp dl { margin: 26px 0 24px; }
.gp dd .mc { margin: 0 4px 2px 0; }
@media (prefers-reduced-motion: reduce) {
  .rt-wires path.live, .rt-accts li.hit, .rt-hub.tick, .rt-src.tick, .rt-accts li.land .mc { animation: none; }
  .rt-cap.in { animation: rtfade .2s ease; }
  .rt-accts .tag { transform: none; }
  .rt-accts .bar > i { transition: background-color .2s ease; }
}
@media (max-width: 700px) {
  .rt-stage { grid-template-columns: 1fr 1fr; column-gap: 32px; row-gap: 26px; }
  .rt-accts { grid-column: 1 / -1; padding-left: 26px; }
}
@media (max-width: 520px) { .flow:not(.sim) .rt-accts li { grid-template-columns: 18px minmax(0, 1fr); } .flow:not(.sim) .rt-accts li > em { grid-column: 2; justify-content: flex-start; max-width: none; } .flow:not(.sim) .rt-accts li > small, .flow:not(.sim) .rt-accts .bar { grid-column: 2; } }
.actions { display: grid; gap: 10px; }
.actions .btn { width: 100%; height: 44px; }
@media (min-width: 640px) { .gp .actions { grid-template-columns: 1fr 1fr; } }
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
details { margin: 18px 0 0; border-top: 1px solid var(--line); padding-top: 12px; }
summary { cursor: pointer; color: var(--ink2); font-size: 14px; }
pre { max-height: 260px; overflow: auto; font-size: 12px; line-height: 1.5; background: var(--bg); border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; margin: 10px 0; white-space: pre-wrap; overflow-wrap: anywhere; }
details .btn { height: 34px; font-size: 14px; }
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
.g .n { color: var(--ink3); font-size: 12.5px; margin-top: 6px; }
.empty { color: var(--ink3); text-align: center; padding: 28px 0; }
.next { display: block; text-align: center; margin: 16px 0 0; color: var(--ink2); text-decoration: none; font-size: 14px; }
@media (max-width: 480px) { .card { padding: 28px 20px 22px; border-radius: 16px; } dl > div { grid-template-columns: 1fr; gap: 4px; } }
`;

export function headers(nonce, cache) {
  return {
    "Content-Type": "text/html; charset=utf-8",
    // no-transform: Cloudflare's injected beacon would be a script the
    // CSP below shuts out
    "Cache-Control": cache,
    Vary: "Accept-Language",
    "Content-Security-Policy": `default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'nonce-${nonce}'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'`,
    "X-Content-Type-Options": "nosniff",
    "Referrer-Policy": "strict-origin-when-cross-origin",
  };
}

// A share keeps its own Open Graph and import links even if another
// public share is the canonical result for search.
export function indexTag(canonical) {
  return canonical ? `<link rel="canonical" href="${esc(canonical)}">` : '<meta name="robots" content="noindex">';
}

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

function gone(lang) {
  const t = T[lang];
  return new Response(
    `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>${esc(t.gone)}</title>` +
      `<style>:root{color-scheme:light dark}body{margin:0;min-height:100vh;display:grid;place-items:center;font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;background:Canvas;color:CanvasText}p{opacity:.7}a{color:inherit}</style>` +
      `<p>${esc(t.gone)} <a href="/groups">${esc(t.more)}</a></p>`,
    { status: 404, headers: { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" } },
  );
}

// LIKE likes the group from its page, under a random id this browser
// keeps, and remembers which groups it liked
const LIKE = `(()=>{const b=document.getElementById("like");if(!b)return;const g=b.dataset.g,n=b.querySelector("span"),L="magpie.liked";
const get=(k,d)=>{try{return localStorage.getItem(k)||d}catch(e){return d}},put=(k,v)=>{try{localStorage.setItem(k,v)}catch(e){}};
let me=get("magpie.web","");if(!/^[0-9a-f]{32}$/.test(me)){me=Array.from(crypto.getRandomValues(new Uint8Array(16)),x=>x.toString(16).padStart(2,"0")).join("");put("magpie.web",me)}
const list=()=>{try{const a=JSON.parse(get(L,"[]"));return Array.isArray(a)?a:[]}catch(e){return[]}};
const set=on=>b.setAttribute("aria-pressed",on?"true":"false");set(list().includes(g));let busy=false;
b.addEventListener("click",()=>{if(busy)return;busy=true;const on=b.getAttribute("aria-pressed")!=="true",was=n.textContent;set(on);n.textContent=String(Math.max(0,+was+(on?1:-1)));b.classList.remove("pop");if(on){void b.offsetWidth;b.classList.add("pop")}
fetch("/api/groups/like",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({id:me,group:g,on,web:true})}).then(r=>r.ok?r.json():Promise.reject(r.status)).then(j=>{n.textContent=String(j.likes);put(L,JSON.stringify(list().filter(x=>x!==g).concat(on?[g]:[]).slice(-500)))}).catch(()=>{set(!on);n.textContent=was}).finally(()=>{busy=false})})})();`;

export const COPY = `(()=>{const b=document.getElementById("copy"),p=document.getElementById("text");if(!b||!p)return;b.addEventListener("click",()=>{navigator.clipboard.writeText(p.textContent).then(()=>{const was=b.textContent;b.textContent=b.dataset.done;setTimeout(()=>{b.textContent=was},1600)})})})();`;

// page answers usemagpie.ai/g/<id> and /groups, or null for another path
export async function page(req, env, now = Date.now()) {
  const url = new URL(req.url);
  if (req.method !== "GET" && req.method !== "HEAD") return null;
  const m = url.pathname.match(/^\/g\/([a-z2-7]{12})\/?$/);
  const gallery = url.pathname === "/groups" || url.pathname === "/groups/";
  if (!m && !gallery) return null;
  const { lang, pinned } = langOf(req);
  const t = T[lang];
  const keep = pinned ? `lang=${lang}` : "";
  const db = env.SHARES_DB;
  if (m && !db) return gone(lang);
  if (db) await schema(db);
  const nonce = randomNonce();
  if (gallery) {
    const qy = query(url);
    const got = db ? await listed(db, qy, now) : { groups: [], more: false };
    const link = (o) => {
      const p = new URLSearchParams();
      const v = { ...qy, ...o };
      if (v.sort === "new") p.set("sort", "new");
      if (v.q) p.set("q", v.q);
      if (v.page) p.set("page", String(v.page));
      if (pinned) p.set("lang", lang);
      const s = p.toString();
      return "/groups" + (s ? "?" + s : "");
    };
    const cards = got.groups
      .map((g) => {
        const counts = [fill(t.uses, g.uses), fill(t.likes, g.likes)].map(esc).join(" · ");
        return `<a class="g" href="/g/${g.id}${keep ? "?" + keep : ""}"><b>${esc(g.title)}</b>${g.author ? `<span class="by">${esc(fill(t.by, g.author))}</span>` : ""}<div class="c">${chain(g.members.length + g.models.length ? [...g.members, ...g.models] : g.match, g.routing, 5, g.unnamed)}</div><div class="n">${counts}</div></a>`;
      })
      .join("");
    const body = `<div class="stage"><div class="card wide">
<div class="mark"><div class="tile"><img class="bird" src="/img/magpie-small.svg" alt="magpie"></div></div>
<h1>${esc(t.gallery)}</h1>
<p class="sub">${esc(t.gallerySub)}</p>
<form class="find" method="get" action="/groups" role="search">${qy.sort === "new" ? '<input type="hidden" name="sort" value="new">' : ""}${pinned ? `<input type="hidden" name="lang" value="${lang}">` : ""}<input type="search" name="q" value="${esc(qy.q)}" placeholder="${esc(t.search)}" aria-label="${esc(t.search)}" maxlength="${MAX_QUERY}"><button class="btn ghost" type="submit">${esc(t.go)}</button></form>
<div class="tabs"><a href="${esc(link({ sort: "top", page: 0 }))}"${qy.sort === "top" ? ' aria-current="page"' : ""}>${esc(t.top)}</a><a href="${esc(link({ sort: "new", page: 0 }))}"${qy.sort === "new" ? ' aria-current="page"' : ""}>${esc(t.fresh)}</a></div>
<div class="list">${cards || `<p class="empty">${esc(t.none)}</p>`}</div>
${got.more ? `<a class="next" href="${esc(link({ page: qy.page + 1 }))}">${esc(t.next)}</a>` : ""}
</div></div>
<div class="foot"><a href="/">usemagpie.ai</a></div>`;
    const og = { title: esc(t.gallery), url: `${SITE}/groups` };
    const html = shell({ lang, title: og.title + " · magpie", description: esc(t.gallerySub), nonce, canonical: !qy.q && !qy.page && og.url, og, body });
    return new Response(req.method === "HEAD" ? null : html, { headers: headers(nonce, "public, max-age=60, no-transform") });
  }
  const id = m[1];
  const r = await one(db, id, now, true);
  if (!r) return gone(lang);
  const shared = parsed(r.body);
  const g = shared.group || {};
  const match = texts(g.match);
  // its models: those it names, then those its patterns matched
  const { models: matched, unnamed } = taken(shared);
  const members = [...texts(g.members), ...matched], count = members.length + unnamed;
  const routing = typeof g.routing === "string" ? g.routing : "";
  // a pause sends no turn anywhere: on the stage it would read as one that
  // goes to the very model it leaves out
  const rules = Array.isArray(g.rules) ? g.rules.filter((x) => x && typeof x === "object" && x.pause !== true) : [];
  const shortChain = members.slice(0, 6).join(" → ") + (members.length > 6 ? " …" : "");
  const description = esc(fill(t.desc, shortChain || match.join(", ")));
  const report = `mailto:${REPORT_TO}?subject=${encodeURIComponent("Report a shared routing group: " + id)}&body=${encodeURIComponent(groupURL(id) + "\n\nWhat's wrong with it:\n")}`;
  const how = wayOf(lang, routing);
  const numbered = ["", "order", "drain", "pace-drain"].includes(routing);
  // the stage: the agent, magpie and the rules, each turn carried to the
  // one it matches, or the first few models as the routing spreads
  // requests over them
  let flow = "";
  const shownSim = rules.length ? 0 : Math.min(members.length, 5);
  const say = SAY[lang];
  const stage = (cls, attrs, h2, pill, rows, said) =>
    `<section class="sec flow${cls}" id="demo"${attrs} data-t="${esc(JSON.stringify(said))}"><h2>${esc(t.how)}${h2 ? `<span>${esc(h2)}</span>` : ""}</h2><div class="rt-stage"><svg class="rt-wires" aria-hidden="true"></svg><div class="rt-node rt-src">${AGENT}<b>${esc(say.agent)}</b><small>${esc(match.length ? match[0] + (match.length > 1 ? " …" : "") : "")}</small></div><div class="rt-node rt-hub"><img class="bird" src="/img/magpie-small.svg" alt=""><b>magpie</b><i>${esc(pill)}</i></div><ol class="rt-accts">${rows.join("")}</ol><svg class="rt-sky" aria-hidden="true"></svg></div><p class="rt-cap" aria-live="polite">${esc(said.intro)}</p></section>`;
  if (rules.length) {
    const made = rules.map((x, i) => row(x, i + 1, t));
    const rows = made.map((x) => x.html);
    if (!made.some((x) => x.always))
      rows.push(`<li data-k="rest" data-turn="${esc(t.rest)}" data-m="${esc(how)}"><i class="no">·</i><b>${esc(t.rest)}</b><em><span class="mc"><span class="mn">${esc(how)}</span>${count ? `<span class="eff">${esc(fill(t.nModels, count))}</span>` : ""}</span></em><span class="tag"></span></li>`);
    const cls = typeof g.classifier === "string" && g.classifier && rules.some((x) => typeof x.intent === "string" && x.intent) ? " data-cls" : "";
    const stays = g.affinity !== "off" ? " data-stays" : "";
    const said = { ...say, rest: count ? say.rest.replace("{mode}", how).replace("{count}", String(count)) : how };
    flow = stage("", cls + stays, "", t.rules, rows, said);
  } else if (shownSim > 1) {
    const obj = (v) => v && typeof v === "object" ? v : {}, weights = obj(g.weights), tenths = obj(g.weightTenths);
    // a weight with a decimal has its tenths beside its whole part (provider/weight.go)
    const weightOf = (m) => { const w = Number.isInteger(weights[m]) && weights[m] > 0 ? weights[m] : 0, n = tenths[m];
      return Number.isInteger(n) && n > 0 && n % 10 && Math.max(Math.floor(n / 10), 1) === (w || 1) ? n / 10 : w; };
    const rows = members.slice(0, shownSim).map((m, i) => {
      const w = weightOf(m) ? ` data-w="${weightOf(m)}"` : "";
      const pick = g.pick === m ? " data-pick" : "";
      return `<li${w}${pick} data-m="${esc(split(m).name)}"><i class="no">${i + 1}</i><b>${chip(m)}</b><em></em><i class="bar"><i></i></i><span class="tag"></span></li>`;
    });
    const said = { ...say, intro: [say.introSim, Object.hasOwn(MODES[lang], routing) ? MODES[lang][routing] : ""].filter(Boolean).join(" ") };
    flow = stage(" sim", ` data-routing="${esc(routing)}"`, how, how, rows, said);
  }
  const models = count > shownSim
    ? `<section class="sec"><h2>${esc(t.models)}<span>${count}</span></h2><div class="models${members.length > 8 ? "" : " all"}" id="models">${members.map((m, i) => chip(m, "", numbered ? i + 1 : 0)).join("")}${unnamed ? `<span class="arr">+${unnamed}</span>` : ""}</div>${members.length > 8 ? `<button class="more" id="more" type="button">${esc(fill(t.all, count))}</button>` : ""}</section>`
    : "";
  const rows = [];
  if (match.length) rows.push(`<div><dt>${esc(t.matches)}</dt><dd>${match.map((p) => `<span class="m">${esc(p)}</span>`).join(" ")}</dd></div>`);
  rows.push(`<div><dt>${esc(t.routing)}</dt><dd>${esc(how)}</dd></div>`);
  if (typeof g.affinity === "string" && g.affinity) rows.push(`<div><dt>${esc(t.stays)}</dt><dd>${esc(STAYS[lang][g.affinity] || g.affinity)}</dd></div>`);
  if (typeof g.classifier === "string" && g.classifier && rules.some((x) => typeof x.intent === "string" && x.intent)) rows.push(`<div><dt>${esc(t.classifier)}</dt><dd>${chip(g.classifier)}</dd></div>`);
  const counts = `<span>${esc(fill(t.uses, r.uses))}</span><button class="like" id="like" type="button" aria-pressed="false" aria-label="${esc(t.like)}" data-g="${id}">${HEART}<span>${Number(r.likes) || 0}</span></button>`;
  const body = `<div class="stage"><div class="card gp">
<div class="mark"><div class="tile"><img class="bird" src="/img/magpie-small.svg" alt="magpie"></div></div>
<h1>${esc(r.title)}</h1>
${r.author ? `<p class="sub">${esc(fill(t.by, r.author))}</p>\n` : ""}${r.description ? `<p class="desc">${esc(r.description)}</p>\n` : ""}${flow}${models}<dl>${rows.join("")}</dl>
<div class="actions"><a class="btn" href="magpie://group?id=${id}"><img class="bird-inv" src="/img/magpie-small.svg" alt="">${esc(t.open)}</a><a class="btn ghost" href="/#get">${esc(t.download)}</a></div>
<p class="counts">${counts}</p>
<details><summary>${esc(t.text)}</summary><pre id="text">${esc(JSON.stringify(shared, null, 2))}</pre><button class="btn ghost" id="copy" type="button" data-done="${esc(t.copied)}">${esc(t.copy)}</button></details>
<p class="fine">${esc(t.fine)} <a href="${esc(report)}">${esc(t.report)}</a></p>
</div></div>
<div class="foot"><a href="/groups${keep ? "?" + keep : ""}">${esc(t.more)}</a> · <a href="/">usemagpie.ai</a></div>`;
  const html = shell({ lang, title: esc(r.title) + " · magpie", description, nonce, canonical: r.canonical && groupURL(r.canonical), og: { title: esc(r.title), url: groupURL(id) }, body, script: COPY + LIKE + STAGE + MORE });
  return new Response(req.method === "HEAD" ? null : html, { headers: headers(nonce, "public, max-age=60, no-transform") });
}
