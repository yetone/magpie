// Discover's counts (the app's internal/stats/plugins.go): how many
// computers use each plugin Discover lists, and how many like it.
//
// Each app that lets its usage stats go reports once a day which of
// Discover's plugins are installed, under its random install id, never an
// account or address. A plugin's users are the ids that reported it in
// the last seven days, and its new users the ones among them whose first
// report of it was in those days, for Discover's Trending. A like is one
// per id, can be taken back, and comes
// only from an app that has the plugin (the app checks; here a like also
// counts as that id having it). The same report names the Library's MCP
// servers the app's market lists, by their market ids (a registry name
// like io.github.owner/repo, or a featured one's short name), kept as
// "mcp:<id>" beside the plugins and counted the same way, with no likes.
// The caller's address is kept only hashed,
// for an hour, to hold each one to RATE asks an hour.
//
// D1 (wrangler.jsonc's PLUGINS) holds three tables; the quarter-hour
// cron prunes what is old.

import { addColumns, madeOnce } from "./groups.js";

const ID = /^[0-9a-f]{32}$/;
const NPM = /^(@[a-z0-9][a-z0-9._~-]*\/)?[a-z0-9][a-z0-9._~-]*$/;
const GIT = /^github:[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;
const SERVER = /^[A-Za-z0-9][A-Za-z0-9._-]*(\/[A-Za-z0-9][A-Za-z0-9._-]*)?$/;
const MCP = "mcp:";
export const MOST = 50; // plugins in one report, as the app's most
export const RATE = 60; // asks an address makes in an hour
const WEEK = 7 * 864e5;
const KEEP = 30 * 864e5;

const SCHEMA = [
  "CREATE TABLE IF NOT EXISTS installs (device TEXT NOT NULL, plugin TEXT NOT NULL, day TEXT NOT NULL, PRIMARY KEY (device, plugin))",
  "CREATE INDEX IF NOT EXISTS installs_day ON installs (day)",
  "CREATE TABLE IF NOT EXISTS likes (device TEXT NOT NULL, plugin TEXT NOT NULL, PRIMARY KEY (device, plugin))",
  "CREATE TABLE IF NOT EXISTS asks (who TEXT NOT NULL, hour INTEGER NOT NULL, n INTEGER NOT NULL, PRIMARY KEY (who, hour))",
];
// columns added since the tables were made: the day an id first reported
// a plugin. Rows from before have none (NULL) and never count as new, so
// Trending starts empty rather than calling every plugin new at once.
const COLUMNS = [["installs", "first", "TEXT"]];
// the tables are made once an isolate, for each database it is given
const made = new WeakSet();
const schema = (db) => madeOnce(made, db, async () => {
  await db.batch(SCHEMA.map((s) => db.prepare(s)));
  await addColumns(db, COLUMNS);
});
// installed puts an id's report of a plugin today, keeping the day it was
// first reported
const INSTALLED = "INSERT INTO installs (device, plugin, day, first) VALUES (?1, ?2, ?3, ?3) ON CONFLICT (device, plugin) DO UPDATE SET day = ?3";

export function validName(n) {
  return typeof n === "string" && n.length <= 214 && (NPM.test(n) || GIT.test(n));
}

export function validServer(n) {
  return typeof n === "string" && n.length <= 200 && SERVER.test(n);
}

const day = (t) => new Date(t).toISOString().slice(0, 10);

function answer(body, status = 200, headers = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store", ...headers },
  });
}

async function who(req) {
  const ip = req.headers.get("CF-Connecting-IP") || "";
  const h = await crypto.subtle.digest("SHA-256", new TextEncoder().encode("magpie-plugins:" + ip));
  return [...new Uint8Array(h).slice(0, 12)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

// held reports whether the caller has made RATE asks this hour already
async function held(db, req, now) {
  const row = await db
    .prepare("INSERT INTO asks (who, hour, n) VALUES (?1, ?2, 1) ON CONFLICT (who, hour) DO UPDATE SET n = n + 1 RETURNING n")
    .bind(await who(req), Math.floor(now / 36e5))
    .first();
  return (row?.n ?? 0) > RATE;
}

async function body(req) {
  if (req.method !== "POST") return null;
  try {
    const text = await req.text();
    if (text.length > 64 << 10) return null;
    return JSON.parse(text);
  } catch {
    return null;
  }
}

// handle answers /api/plugins/*, or null for any other path.
export async function handle(req, env, ctx, now = Date.now()) {
  const path = new URL(req.url).pathname;
  if (!["/api/plugins/report", "/api/plugins/like", "/api/plugins/stats"].includes(path)) return null;
  const db = env.PLUGINS;
  if (!db) return answer({ error: "counts aren't kept here" }, 503);
  await schema(db);
  if (path === "/api/plugins/stats") {
    if (req.method !== "GET" && req.method !== "HEAD") return answer({ error: "GET" }, 405);
    return stats(req, db, ctx, now);
  }
  const b = await body(req);
  if (!b || !ID.test(b.id ?? "")) return answer({ error: "a report needs the app's id" }, 400);
  if (await held(db, req, now)) return answer({ error: "too many asks; try again in an hour" }, 429);
  if (path === "/api/plugins/report") {
    const plugins = Array.isArray(b.plugins) ? [...new Set(b.plugins)] : null;
    if (!plugins || plugins.length > MOST || !plugins.every(validName)) return answer({ error: "plugins: names Discover lists" }, 400);
    // an app from before servers were counted sends none
    const servers = b.servers === undefined ? [] : Array.isArray(b.servers) ? [...new Set(b.servers)] : null;
    if (!servers || servers.length > MOST || !servers.every(validServer)) return answer({ error: "servers: ids the market lists" }, 400);
    const names = [...plugins, ...servers.map((s) => MCP + s)];
    const today = day(now);
    // what this id no longer has, plugins and servers apart: D1 binds at
    // most 100 values a statement
    const gone = (list, kind) =>
      db
        .prepare(
          `DELETE FROM installs WHERE device = ?1 AND substr(plugin, 1, 4) ${kind}${list.length ? ` AND plugin NOT IN (${list.map((_, i) => `?${i + 2}`).join(",")})` : ""}`,
        )
        .bind(b.id, ...list);
    const put = names.map((n) =>
      db
        .prepare(INSTALLED)
        .bind(b.id, n, today),
    );
    await db.batch([gone(plugins, "<> 'mcp:'"), gone(names.slice(plugins.length), "= 'mcp:'"), ...put]);
    return answer({ ok: true });
  }
  // a like, or one taken back
  if (!validName(b.plugin) || typeof b.on !== "boolean") return answer({ error: "which plugin, and on or off?" }, 400);
  const steps = b.on
    ? [
        db.prepare("INSERT INTO likes (device, plugin) VALUES (?1, ?2) ON CONFLICT DO NOTHING").bind(b.id, b.plugin),
        db.prepare(INSTALLED).bind(b.id, b.plugin, day(now)),
      ]
    : [db.prepare("DELETE FROM likes WHERE device = ?1 AND plugin = ?2").bind(b.id, b.plugin)];
  await db.batch(steps);
  const row = await db.prepare("SELECT COUNT(*) AS n FROM likes WHERE plugin = ?1").bind(b.plugin).first();
  return answer({ likes: row?.n ?? 0 });
}

// stats is every plugin's users, new users and likes, and every server's
// users, held at the edge for an hour
async function stats(req, db, ctx, now) {
  const key = new Request(new URL("/api/plugins/stats", req.url).toString());
  const hit = await caches.default.match(key);
  if (hit) return hit;
  const [users, likes] = await db.batch([
    db.prepare("SELECT plugin, COUNT(*) AS n, COUNT(CASE WHEN first >= ?1 THEN 1 END) AS fresh FROM installs WHERE day >= ?1 GROUP BY plugin").bind(day(now - WEEK)),
    db.prepare("SELECT plugin, COUNT(*) AS n FROM likes GROUP BY plugin"),
  ]);
  const plugins = {};
  const servers = {};
  for (const r of users.results) {
    if (r.plugin.startsWith(MCP)) servers[r.plugin.slice(MCP.length)] = { users: r.n };
    else {
      const p = (plugins[r.plugin] ??= {});
      p.users = r.n;
      if (r.fresh) p.new = r.fresh;
    }
  }
  for (const r of likes.results) if (!r.plugin.startsWith(MCP)) (plugins[r.plugin] ??= {}).likes = r.n;
  const res = answer({ plugins, servers }, 200, { "Cache-Control": "public, max-age=3600" });
  ctx.waitUntil(caches.default.put(key, res.clone()));
  return res;
}

// prune drops installs not reported in a month and addresses' old counts
export async function prune(env, now = Date.now()) {
  const db = env.PLUGINS;
  if (!db) return;
  await schema(db);
  await db.batch([
    db.prepare("DELETE FROM installs WHERE day < ?1").bind(day(now - KEEP)),
    db.prepare("DELETE FROM asks WHERE hour < ?1").bind(Math.floor(now / 36e5) - 1),
  ]);
}
