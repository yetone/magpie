#!/usr/bin/env node
// The people magpie's history credits (credits.mjs), from git and GitHub.
//
//   node site/credits-cli.mjs thanks <from>..<to>
//     the thanks line for a release's notes: English on the first line,
//     Chinese on the second, nothing when no one is credited. yetone/
//     magpie-releases' release run calls it for the commits since the last
//     tag.
//   node site/credits-cli.mjs wall [out]
//     public/contributors.json (or out) from every tag's commits, and the
//     contributors page's table in each language beside it
//     (public/contributors/en.html, zh, ja), which worker.js puts into the
//     page, and the replay's data (public/contributors/replay.json, read by
//     public/contributors-replay.js). wrangler.jsonc's build runs it at each
//     deploy. A commit of magpie-community/plugins counts when a version of
//     a package it changed was published (pluginCommits); the CLI keeps a
//     bare clone of it in .cache/plugins.git. When that can't be read, the
//     run fails and writes nothing, so the deploy stops: a list without the
//     plugins would take hundreds of people off the page. An X credit links to its account only
//     when the account is in contributors-x.txt.
//
// The reporters a commit's body names ("Reported on X by @…") are credited
// beside its subject's (credits.mjs parseBody).
//
// The issue and PR authors a subject's "(#N)" names, and those of the
// issues a body calls the same report (credits.mjs bodyRefs), are asked of
// GitHub's GraphQL API with GH_TOKEN, GITHUB_TOKEN or `gh auth token`. When that
// can't be read, those people are left out (and `wall` keeps the authors
// its last output knew); the rest still goes out. The same API gives each
// credited GitHub user's public X accounts (twitter_username and the X
// links among the profile's social accounts), so an X credit under such a
// handle is that GitHub person; a user it can't read joins nobody (and
// `wall` keeps the accounts its last output knew). contributors-aliases.txt
// names GitHub logins with no credit of their own whose profiles are read
// too, for the one X account each line names. Its discord: lines join a
// Discord account's credited names to a login while that login's profile
// lists the account's discord.com/users/<id> link (discordJoins).
// contributors-same.txt joins the names one Discord account is credited
// under. A commit author or co-author who wrote their own address is
// credited under the GitHub account GitHub ties that address to
// (commitLogins); the address is never written out. Names in
// contributors-exclude.txt are never given. A commit that only records who
// someone is, a "contributors:" subject or one that changes these lists
// and nothing else (credits.mjs bookkeeping), credits no one.
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync, renameSync, existsSync, mkdirSync, rmSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { credit, everyone, thanks, IDENTITY_FILES, wall, refKey, commitRefs, renderWall, renderWallHead, wallData, logins, handlesOf, checkedX, replay, cards, deck, anchors, unlinked, authorKey, MAGPIE, PLUGINS } from "./credits.mjs";
import { isMain } from "./entry.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const warn = (m) => process.stderr.write(`credits: ${m}\n`);

const SEP = "\x1f", END = "\x1e";
export function log(args, gitDir) {
  const out = execFileSync("git", [...(gitDir ? ["--git-dir", gitDir] : []), "log", `--format=%H${SEP}%P${SEP}%an${SEP}%ae${SEP}%s${SEP}%(trailers:key=Co-authored-by,valueonly,separator=%x1d)${SEP}%D${SEP}%ct${SEP}%b${END}`, ...args], { encoding: "utf8", maxBuffer: 1 << 30 });
  const commits = out.split(END).map((r) => r.replace(/^\n/, "")).filter(Boolean).map((r) => {
    const [sha, parents, author, email, subject, co, refs, time, body] = r.split(SEP);
    return {
      sha, author, email, subject, body: body || "", time: Number(time) || 0,
      parents: parents.trim() ? parents.trim().split(" ").length : 0,
      // the address only tells an agent from a person; it is never written out
      coauthors: (co || "").split("\x1d").map((s) => s.trim()).filter(Boolean).map((s) => {
        const m = s.match(/^(.*?)\s*<([^>]*)>$/);
        return m ? { name: m[1].trim(), email: m[2].trim() } : { name: s, email: "" };
      }),
      tags: (refs || "").split(", ").map((s) => s.replace(/^tag: /, "")).filter((t) => /^v\d+\.\d+\.\d+$/.test(t)),
    };
  });
  return withFiles(commits, args, gitDir);
}

// withFiles gives each commit that touched an identity file (credits.mjs
// IDENTITY_FILES) every file it changed, so credit() can tell a commit
// that only records who someone is (bookkeeping) from work. Only those
// commits are asked, two git calls in all, whatever the history's size.
function withFiles(commits, args, gitDir) {
  const git = (a) => execFileSync("git", [...(gitDir ? ["--git-dir", gitDir] : []), ...a], { encoding: "utf8", maxBuffer: 1 << 30 });
  const shas = git(["log", "--format=%H", ...args, "--", ...IDENTITY_FILES.map((f) => `:(top)${f}`)]).split("\n").filter(Boolean);
  if (!shas.length) return commits;
  const files = new Map();
  for (const r of git(["log", "--no-walk=unsorted", "--format=%x1e%H", "--name-only", ...shas]).split("\x1e").filter((r) => r.trim())) {
    const [sha, ...fs] = r.split("\n").map((l) => l.trim()).filter(Boolean);
    files.set(sha, fs);
  }
  for (const c of commits) if (files.has(c.sha)) c.files = files.get(c.sha);
  return commits;
}

// --- the community plugins (magpie-community/plugins) ---
//
// A plugin's commit is released when a version of a package it changed was
// published: on npm, or, for a package npm has never had, on the plugins'
// dist branch, where magpie installs it from (the repository's
// scripts/dist.mjs). It goes out in the first such version made from a
// commit at or after it: npm's gitHead for the version, the main commit a
// dist commit names ("dist: 577aedc"), else the last commit made by the
// version's publish time. A commit that changes several packages goes under
// the one its subject names ("zcode 0.1.74: …"), else under the first
// published.
export const PLUGINS_GIT = `https://github.com/${PLUGINS}.git`;
export const PLUGINS_DIST = `https://raw.githubusercontent.com/${PLUGINS}/dist/index.json`;

// Where the dist branch's commits are kept, beside the clone at dir. They
// have a clone of their own because they come without files (every tarball
// is there): in one clone, git took main's later fetches for partial ones
// too, and its own repacking then lost dist's head, so nothing could be read
// (12-26).
const distOf = (dir) => dir.replace(/(\.git)?$/, "-dist.git");

// The plugins' main branch in a bare clone at dir, cloned the first time
// and fetched after, and the dist branch's commits beside it; false when
// there is no clone to read.
export function pluginsClone(dir, src = PLUGINS_GIT) {
  const git = (args) => execFileSync("git", args, { stdio: ["ignore", "pipe", "pipe"], timeout: 300000 });
  const why = (e) => String(e.stderr || e.message).trim().split("\n")[0];
  const keep = (at, branch, ...filter) => {
    // one from before dist had its own is partial: made again
    if (!filter.length && existsSync(join(at, "HEAD")) && /partialclonefilter/i.test(readFileSync(join(at, "config"), "utf8"))) rmSync(at, { recursive: true, force: true });
    if (existsSync(join(at, "HEAD"))) {
      try { git(["--git-dir", at, "fetch", "--quiet", "origin", `+refs/heads/${branch}:refs/heads/${branch}`]); }
      catch (e) { warn(`${PLUGINS}'s ${branch} not fetched (${why(e)}); its last fetch is read`); }
      return true;
    }
    try {
      mkdirSync(dirname(at), { recursive: true });
      git(["clone", "--quiet", "--bare", ...filter, "--single-branch", "--branch", branch, src, at]);
      return true;
    } catch (e) {
      warn(`${PLUGINS}'s ${branch} not cloned (${why(e)})`);
      return false;
    }
  };
  if (!keep(dir, "main")) return false;
  if (!keep(distOf(dir), "dist", "--filter=tree:0")) warn("a dist version is placed by its time");
  return true;
}

// The plugins' released commits (pluginCommits) from the clone at dir. One
// that can't be read is cloned again, once. Throws when they still can't be
// read, or a package's versions can't: the wall is then not written.
export async function readPlugins(dir, { src = PLUGINS_GIT, ...opts } = {}) {
  const stop = (why) => Object.assign(new Error(`${PLUGINS} not read (${why}); no list is written`), { stop: true });
  for (let again = false; ; again = true) {
    if (!pluginsClone(dir, src)) throw stop("no clone");
    let got;
    try {
      got = await pluginCommits(dir, opts);
    } catch (e) {
      const why = String(e.message).split("\n")[0];
      if (again) throw stop(why);
      warn(`${PLUGINS} not read (${why}); cloned again`);
      for (const d of [dir, distOf(dir)]) rmSync(d, { recursive: true, force: true });
      continue;
    }
    if (got.missed.length) throw stop(`no versions of ${got.missed.join(", ")}`);
    return got;
  }
}

// npm's versions of a package: [{ v, t (Unix seconds), head }]; [] when npm
// has no such package; throws when npm can't be read
export async function npmVersions(name, { fetchImpl = globalThis.fetch } = {}) {
  const res = await fetchImpl(`https://registry.npmjs.org/${name.replace("/", "%2f")}`, {
    headers: { Accept: "application/json", "User-Agent": "magpie-credits" },
    signal: AbortSignal.timeout(30000),
  });
  if (res.status === 404) return [];
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const doc = await res.json();
  const out = [];
  for (const [v, m] of Object.entries((doc && doc.versions) || {})) {
    const t = Date.parse((doc.time || {})[v]);
    if (!Number.isFinite(t)) continue;
    out.push({ v, t: Math.round(t / 1000), head: m && typeof m.gitHead === "string" ? m.gitHead : "" });
  }
  return out;
}

// the dist branch's index.json: { packages: { <name>: { versions: { <v>:
// { time } } } } }; throws when it can't be read
export async function distIndex({ fetchImpl = globalThis.fetch } = {}) {
  const res = await fetchImpl(PLUGINS_DIST, { headers: { "User-Agent": "magpie-credits" }, signal: AbortSignal.timeout(60000) });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const doc = await res.json();
  if (!doc || typeof doc.packages !== "object") throw new Error("no packages");
  return doc;
}

// The plugins' released commits, each { ...commit, repo: PLUGINS, v:
// "<folder>@<version>" }, with each release's time and the npm package of
// each folder that is on npm (its versions link there), read from the bare
// clone at gitDir, npm and the dist index. A package whose versions can't be
// read, asked three times, is left out and named in missed.
export async function pluginCommits(gitDir, { fetchImpl = globalThis.fetch, versions = npmVersions, dist = distIndex, pause = 2000 } = {}) {
  const git = (args) => execFileSync("git", ["--git-dir", gitDir, ...args], { encoding: "utf8", maxBuffer: 1 << 30, stdio: ["ignore", "pipe", "ignore"] });
  const commits = log(["--topo-order", "--reverse", "main"], gitDir);
  const pos = new Map(commits.map((c, i) => [c.sha, i]));
  const short = new Map(commits.map((c, i) => [c.sha.slice(0, 7), i]));
  // the folders under packages/ each commit changed
  const dirs = new Map();
  for (const r of git(["log", "--format=%x1e%H", "--name-only", "main", "--", "packages/"]).split("\x1e")) {
    const [sha, ...files] = r.trim().split("\n");
    if (!sha) continue;
    const ds = new Set();
    for (const f of files) { const m = f.match(/^packages\/([^/]+)\//); if (m) ds.add(m[1]); }
    dirs.set(sha, ds);
  }
  // each folder's package name, from its package.json on main
  const names = {};
  for (const f of git(["ls-tree", "-r", "--name-only", "main", "packages/"]).split("\n")) {
    const d = (f.match(/^packages\/([^/]+)\/package\.json$/) || [])[1];
    if (!d) continue;
    const text = git(["show", `main:${f}`]);
    try {
      const n = JSON.parse(text).name;
      if (typeof n === "string" && n) names[d] = n;
    } catch {}
  }
  // the dist commits, oldest first: when each was made and the main commit
  // it packed
  let packs = [];
  if (existsSync(join(distOf(gitDir), "HEAD"))) {
    packs = execFileSync("git", ["--git-dir", distOf(gitDir), "log", "--reverse", "--format=%ct %s", "dist"], { encoding: "utf8", maxBuffer: 1 << 30, stdio: ["ignore", "pipe", "ignore"] }).split("\n").map((l) => l.match(/^(\d+) dist: ([0-9a-f]{7,40})$/)).filter(Boolean).map((m) => ({ t: +m[1], at: short.get(m[2].slice(0, 7)) })).filter((p) => p.at != null);
  }
  // where a version is: the commit it was made from, else the last commit
  // made by its time
  const byTime = (t) => { let k = -1; commits.forEach((c, i) => { if (c.time <= t) k = i; }); return k; };
  // a dist version's: the first dist commit made after it was packed, within the hour
  const packed = (t) => { const p = packs.find((x) => x.t >= t); return p && p.t - t < 3600 ? p.at : byTime(t); };
  const rel = {};
  const times = {};
  const onNpm = {};
  const missed = [];
  const tries = async (ask) => {
    for (let n = 1; ; n++) {
      try { return await ask(); } catch (e) { if (n === 3) throw e; }
      await new Promise((go) => setTimeout(go, n * pause));
    }
  };
  let index = null;
  const fromDist = async (name) => {
    if (!index) index = tries(() => dist({ fetchImpl }));
    const doc = await index;
    return Object.entries(((doc.packages[name] || {}).versions) || {}).map(([v, m]) => ({ v, t: Math.round(Date.parse(m && m.time) / 1000) })).filter((x) => Number.isFinite(x.t));
  };
  const list = Object.entries(names);
  for (let i = 0; i < list.length; i += 8) {
    await Promise.all(list.slice(i, i + 8).map(async ([d, name]) => {
      let vs;
      try {
        vs = (await tries(() => versions(name, { fetchImpl }))).map((x) => ({ ...x, at: pos.has(x.head) ? pos.get(x.head) : byTime(x.t) }));
        if (vs.length) onNpm[d] = name;
        else vs = (await fromDist(name)).map((x) => ({ ...x, at: packed(x.t) }));
      } catch (e) {
        warn(`${name}: versions not read (${e.message}); its commits are left out`);
        missed.push(name);
        return;
      }
      rel[d] = vs.filter((x) => x.at >= 0).sort((a, b) => a.at - b.at || a.t - b.t);
      for (const x of rel[d]) times[`${d}@${x.v}`] = x.t;
    }));
  }
  const out = [];
  const plugins = {};
  commits.forEach((c, i) => {
    if (c.parents >= 2) return;
    const hits = [];
    for (const d of dirs.get(c.sha) || []) {
      const x = (rel[d] || []).find((r) => r.at >= i);
      if (x) hits.push({ d, x });
    }
    if (!hits.length) return;
    const named = (c.subject.match(/^([\w.-]+)[\s:]/) || [])[1];
    const pick = hits.find((h) => named && h.d.toLowerCase() === named.toLowerCase()) || hits.sort((a, b) => a.x.t - b.x.t || (a.d < b.d ? -1 : 1))[0];
    if (onNpm[pick.d]) plugins[pick.d] = onNpm[pick.d];
    out.push({ ...c, repo: PLUGINS, v: `${pick.d}@${pick.x.v}` });
  });
  return { commits: out, times, plugins, missed, head: commits.length ? commits.at(-1).sha : "" };
}

// contributors-aliases.txt: "x-handle github-login" a line, an X account
// and the GitHub login its owner says is theirs ({ x, login }), or
// "discord:<id> github-login name…", a Discord account's id, the login
// its owner says is theirs and the names that account is credited under
// ({ discord, login, names }). Only words shaped like each count; lines
// after # are comments.
export function aliases(file = join(here, "contributors-aliases.txt")) {
  let text = "";
  try { text = readFileSync(file, "utf8"); } catch { return []; }
  const out = [];
  for (const l of text.split("\n")) {
    const line = l.replace(/#.*/, "").trim();
    if (!line) continue;
    const m = line.match(/^@?([A-Za-z0-9_]{1,15})\s+([A-Za-z0-9-]{1,39})$/);
    if (m) { out.push({ x: m[1], login: m[2] }); continue; }
    const d = line.match(/^discord:(\d{17,20})\s+([A-Za-z0-9-]{1,39})((?:\s+\S+)+)$/);
    if (d) { out.push({ discord: d[1], login: d[2], names: d[3].trim().split(/\s+/) }); continue; }
    warn(`contributors-aliases.txt: "${l.trim()}" is not "x-handle github-login" or "discord:<id> github-login name…"; left out`);
  }
  return out;
}

// The logins to ask GitHub for: the credited ones, and each alias's.
export function toLookUp(credited, list) {
  const seen = new Map(credited.map((l) => [l.toLowerCase(), l]));
  for (const a of list) if (!seen.has(a.login.toLowerCase())) seen.set(a.login.toLowerCase(), a.login);
  return [...seen.values()];
}

// x (login → the X accounts its profile names) as credit() may use it: a
// login no commit credits counts only for the X accounts an alias line
// pairs with it, and only those its profile names. A line whose login's
// profile doesn't name that X account changes nothing.
export function honoured(x, credited, list) {
  const own = new Set(credited.map((l) => l.toLowerCase()));
  const out = {};
  for (const [login, v] of Object.entries(x || {})) {
    if (own.has(login.toLowerCase())) { out[login] = v; continue; }
    const want = new Set(list.filter((a) => a.x && a.login.toLowerCase() === login.toLowerCase()).map((a) => a.x.toLowerCase()));
    const kept = handlesOf(v).filter((h) => want.has(h.replace(/^@/, "").toLowerCase()));
    if (kept.length) out[login] = kept.length === 1 ? kept[0] : kept;
  }
  return out;
}

// The Discord joins credit() may use, from discord (login → the Discord
// ids its profile lists) and the discord: alias lines: { accounts: login →
// the ids a line pairs with it that its profile lists, names: login → the
// names those lines give, joins: lowercased name → login }. A line whose
// login's profile doesn't list that id joins nothing, and a name two
// logins would take is nobody's.
export function discordJoins(discord, list) {
  const ids = new Map(Object.entries(discord || {}).map(([l, v]) => [l.toLowerCase(), new Set(handlesOf(v))]));
  const accounts = {}, names = {}, by = new Map();
  for (const a of list) {
    if (!a.discord || !(ids.get(a.login.toLowerCase()) || new Set()).has(a.discord)) continue;
    const login = Object.keys(discord).find((l) => l.toLowerCase() === a.login.toLowerCase());
    if (!(accounts[login] || (accounts[login] = [])).includes(a.discord)) accounts[login].push(a.discord);
    for (const n of a.names) {
      const k = n.toLowerCase();
      if (!(names[login] || (names[login] = [])).some((x) => x.toLowerCase() === k)) names[login].push(n);
      by.set(k, by.has(k) && (by.get(k) || "").toLowerCase() !== login.toLowerCase() ? null : login);
    }
  }
  const joins = {};
  for (const [k, v] of by) if (v) joins[k] = v;
  return { accounts, names, joins };
}

// the X handle a social account's link names: "https://x.com/dou_dev"
const X_LINK = /^https?:\/\/(?:www\.|mobile\.)?(?:x|twitter)\.com\/(?:#!\/)?@?([A-Za-z0-9_]{1,15})\/?(?:[?#].*)?$/i;
const X_PATHS = new Set(["home", "i", "intent", "share", "search", "hashtag", "explore", "settings", "login", "signup", "messages", "notifications"]);
export function xOfLink(url) {
  const m = String(url || "").trim().match(X_LINK);
  return m && !X_PATHS.has(m[1].toLowerCase()) ? m[1] : "";
}

// the Discord account a social account's link names, by its id:
// "https://discord.com/users/123456789012345678"
const DISCORD_LINK = /^https?:\/\/(?:www\.|ptb\.|canary\.)?discord(?:app)?\.com\/users\/(\d{17,20})\/?(?:[?#].*)?$/i;
export function discordOfLink(url) {
  const m = String(url || "").trim().match(DISCORD_LINK);
  return m ? m[1] : "";
}

// contributors-same.txt: names one person is credited under, a line, the
// first the one listed; lines after # are comments. Lowercased name → the
// first name. A name already on another line stays on that one.
export function same(file = join(here, "contributors-same.txt")) {
  let text = "";
  try { text = readFileSync(file, "utf8"); } catch { return {}; }
  const out = {};
  for (const l of text.split("\n")) {
    const names = l.replace(/#.*/, "").trim().split(/\s+/).filter(Boolean);
    if (!names.length) continue;
    if (names.length < 2) { warn(`contributors-same.txt: "${l.trim()}" names one name; left out`); continue; }
    for (const n of names) {
      const k = n.toLowerCase();
      if (Object.hasOwn(out, k) && out[k] !== names[0]) { warn(`contributors-same.txt: ${n} is on two lines; the first is kept`); continue; }
      out[k] = names[0];
    }
  }
  return out;
}

export function excluded(file = join(here, "contributors-exclude.txt")) {
  try {
    return readFileSync(file, "utf8").split("\n").map((l) => l.replace(/#.*/, "").trim()).filter(Boolean);
  } catch { return []; }
}

function token() {
  if (process.env.GH_TOKEN) return process.env.GH_TOKEN;
  if (process.env.GITHUB_TOKEN) return process.env.GITHUB_TOKEN;
  try { return execFileSync("gh", ["auth", "token"], { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim(); } catch { return ""; }
}

// "repo#n" → login (a bot's with "[bot]"), "" for no author; refs it
// couldn't read are left out of the map
export async function authors(refs, { known = {}, fetchImpl = globalThis.fetch, tok = token() } = {}) {
  const got = { ...known };
  const want = new Map();
  for (const r of refs) if (!(refKey(r) in got)) want.set(refKey(r), r);
  if (!want.size) return got;
  if (!tok) { warn(`no GitHub token: ${want.size} issue authors left out`); return got; }
  const byRepo = new Map();
  for (const r of want.values()) (byRepo.get(r.repo) || byRepo.set(r.repo, []).get(r.repo)).push(r.n);
  for (const [repo, ns] of byRepo) {
    const [owner, name] = repo.split("/");
    for (let i = 0; i < ns.length; i += 100) {
      const chunk = ns.slice(i, i + 100);
      const who = "author { login __typename }";
      const q = `query { repository(owner: ${JSON.stringify(owner)}, name: ${JSON.stringify(name)}) { ${chunk.map((n) => `i${n}: issueOrPullRequest(number: ${n}) { ... on Issue { ${who} } ... on PullRequest { ${who} } }`).join(" ")} } }`;
      try {
        const res = await fetchImpl("https://api.github.com/graphql", {
          method: "POST",
          headers: { Authorization: `bearer ${tok}`, "Content-Type": "application/json", "User-Agent": "magpie-credits" },
          body: JSON.stringify({ query: q }),
          signal: AbortSignal.timeout(30000),
        });
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const body = await res.json();
        const repoData = body && body.data && body.data.repository;
        if (!repoData) throw new Error(JSON.stringify(body.errors || body).slice(0, 300));
        for (const n of chunk) {
          const item = repoData[`i${n}`];
          if (item === undefined) continue; // not answered: unknown, asked again next time
          const a = item && item.author;
          got[`${repo}#${n}`] = a ? (a.__typename === "Bot" ? `${a.login}[bot]` : a.login) : "";
        }
      } catch (e) {
        warn(`${repo}: issue authors not read (${e.message}); those people are left out`);
      }
    }
  }
  return got;
}

// The logins GitHub names for the commits' authors and co-authors who wrote
// their own address rather than GitHub's noreply one (credits.mjs
// unlinked): one commit is asked about per name and address, the first,
// and GitHub's authors of it (the git author and each Co-authored-by, with
// the account each address is verified on) are matched by address.
// Returns { logins: Map of authorKey → login, asked: "repo@sha" → {
// lowercased name: login, "" for none } }; asked is what the next run
// passes back as known (contributors.json's commitAuthors), so the
// addresses themselves are never written. A commit GitHub doesn't answer
// leaves its people without a login, as before, and is asked again next
// time.
export async function commitLogins(commits, { known = {}, fetchImpl = globalThis.fetch, tok = token() } = {}) {
  const logins = new Map(), asked = {};
  const want = new Map(); // authorKey → { repo, sha, name }
  for (const c of commits) for (const p of unlinked(c)) {
    const k = authorKey(p.name, p.email);
    if (logins.has(k) || want.has(k)) continue;
    const at = `${c.repo || MAGPIE}@${c.sha}`, name = String(p.name).trim().toLowerCase();
    const had = known[at];
    if (had && Object.hasOwn(had, name)) {
      (asked[at] || (asked[at] = {}))[name] = had[name];
      logins.set(k, had[name] || "");
      continue;
    }
    if (c.sha) want.set(k, { repo: c.repo || MAGPIE, sha: c.sha, name, email: String(p.email).trim().toLowerCase(), k });
  }
  if (!want.size) return { logins, asked };
  if (!tok) { warn(`no GitHub token: the accounts of ${want.size} commit authors not read`); return { logins, asked }; }
  const byRepo = new Map();
  for (const w of want.values()) (byRepo.get(w.repo) || byRepo.set(w.repo, []).get(w.repo)).push(w);
  for (const [repo, ws] of byRepo) {
    const [owner, name] = repo.split("/");
    const shas = [...new Set(ws.map((w) => w.sha))];
    for (let i = 0; i < shas.length; i += 50) {
      const chunk = shas.slice(i, i + 50);
      const q = `query { repository(owner: ${JSON.stringify(owner)}, name: ${JSON.stringify(name)}) { ${chunk.map((sha, j) => `c${j}: object(oid: ${JSON.stringify(sha)}) { ... on Commit { authors(first: 20) { nodes { email user { login } } } } }`).join(" ")} } }`;
      try {
        const res = await fetchImpl("https://api.github.com/graphql", {
          method: "POST",
          headers: { Authorization: `bearer ${tok}`, "Content-Type": "application/json", "User-Agent": "magpie-credits" },
          body: JSON.stringify({ query: q }),
          signal: AbortSignal.timeout(30000),
        });
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const body = await res.json();
        const data = body && body.data && body.data.repository;
        if (!data) throw new Error(JSON.stringify((body && body.errors) || body).slice(0, 300));
        chunk.forEach((sha, j) => {
          const o = data[`c${j}`];
          // not answered, or not a commit GitHub has: unknown, asked again
          if (!o || !o.authors) return;
          const nodes = o.authors.nodes || [];
          for (const w of ws) {
            if (w.sha !== sha) continue;
            const n = nodes.find((x) => x && String(x.email || "").trim().toLowerCase() === w.email);
            const login = (n && n.user && /^[A-Za-z0-9-]{1,39}$/.test(n.user.login || "") && n.user.login) || "";
            logins.set(w.k, login);
            (asked[`${repo}@${sha}`] || (asked[`${repo}@${sha}`] = {}))[w.name] = login;
          }
        });
      } catch (e) {
        warn(`${repo}: commit authors' accounts not read (${e.message}); those people keep the name they wrote`);
      }
    }
  }
  return { logins, asked };
}

// What each GitHub login's public profile names, asked fresh each time:
// { x: login → its X handle (twitter_username, and any x.com or
// twitter.com link among its social accounts; a list when they name more
// than one), discord: login → the Discord ids its discord.com/users/<id>
// links name (a list) }. Only logins with one are in each map. A login
// GitHub doesn't answer keeps what known (x) and knownDiscord had for it,
// or is left out: unknown joins nobody.
export async function profiles(users, { known = {}, knownDiscord = {}, fetchImpl = globalThis.fetch, tok = token() } = {}) {
  const x = {}, discord = {};
  const kept = (l) => { if (known[l]) x[l] = known[l]; if (knownDiscord[l]) discord[l] = knownDiscord[l]; };
  const list = [...new Set(users.filter((l) => /^[A-Za-z0-9-]{1,39}$/.test(l)))];
  if (!list.length) return { x, discord };
  if (!tok) { warn(`no GitHub token: X and Discord accounts of ${list.length} people not read`); list.forEach(kept); return { x, discord }; }
  for (let i = 0; i < list.length; i += 100) {
    const chunk = list.slice(i, i + 100);
    const q = `query { ${chunk.map((l, j) => `u${j}: user(login: ${JSON.stringify(l)}) { login twitterUsername socialAccounts(first: 20) { nodes { url } } }`).join(" ")} }`;
    try {
      const res = await fetchImpl("https://api.github.com/graphql", {
        method: "POST",
        headers: { Authorization: `bearer ${tok}`, "Content-Type": "application/json", "User-Agent": "magpie-credits" },
        body: JSON.stringify({ query: q }),
        signal: AbortSignal.timeout(30000),
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const body = await res.json();
      const data = body && body.data;
      if (!data) throw new Error(JSON.stringify((body && body.errors) || body).slice(0, 300));
      chunk.forEach((l, j) => {
        const u = data[`u${j}`];
        if (u === undefined) return kept(l); // not answered
        // null: no such user any more, so no account
        if (!u || String(u.login).toLowerCase() !== l.toLowerCase()) return;
        const hs = [];
        const nodes = (u.socialAccounts && u.socialAccounts.nodes) || [];
        for (const h of [u.twitterUsername, ...nodes.map((n) => xOfLink(n && n.url))]) {
          if (h && !hs.some((k) => k.toLowerCase() === String(h).toLowerCase())) hs.push(String(h));
        }
        if (hs.length) x[l] = hs.length === 1 ? hs[0] : hs;
        const ds = [...new Set(nodes.map((n) => discordOfLink(n && n.url)).filter(Boolean))];
        if (ds.length) discord[l] = ds;
      });
    } catch (e) {
      warn(`X and Discord accounts not read (${e.message}); those people keep their last or none`);
      chunk.forEach(kept);
    }
  }
  return { x, discord };
}

// GitHub login → the X handle its public profile names (profiles().x).
export async function xAccounts(users, opts = {}) {
  return (await profiles(users, opts)).x;
}

async function cmdThanks(range) {
  if (!range) throw new Error("usage: credits-cli.mjs thanks <from>..<to>");
  const commits = log(["--no-merges", range]);
  const refs = commits.flatMap(commitRefs);
  const issueAuthors = await authors(refs);
  const cl = (await commitLogins(commits)).logins;
  const exclude = excluded();
  const sm = same();
  const credited = logins(credit(commits, { issueAuthors, exclude, same: sm, commitLogins: cl }));
  const al = aliases();
  const prof = await profiles(toLookUp(credited, al));
  const x = honoured(prof.x, credited, al);
  const dj = discordJoins(prof.discord, al);
  const people = everyone(credit(commits, { issueAuthors, exclude, xAccounts: x, discord: dj.joins, same: sm, commitLogins: cl }));
  const en = thanks(people, "en");
  if (en) process.stdout.write(en + "\n" + thanks(people, "zh") + "\n");
}

async function cmdWall(out = join(here, "public", "contributors.json")) {
  let before = {};
  try { before = JSON.parse(readFileSync(out, "utf8")); } catch {}
  let commits;
  try {
    commits = log(["--topo-order", "--reverse", "--decorate-refs=refs/tags/v*", "HEAD"]);
  } catch (e) {
    warn(`git log failed (${e.message.split("\n")[0]}); ${existsSync(out) ? "the last list is kept" : "no list is written"}`);
    return;
  }
  // a commit goes out in the first tag at or after it
  let pending = [];
  for (const c of commits) {
    pending.push(c);
    if (c.tags.length) {
      const v = c.tags.map((t) => t.slice(1)).sort((a, b) => a.localeCompare(b, "en", { numeric: true }))[0];
      for (const p of pending) p.v = v;
      pending = [];
    }
  }
  const own = commits.filter((c) => c.v && c.parents < 2);
  // the plugins' released commits beside magpie's
  const plug = await readPlugins(join(here, ".cache", "plugins.git"));
  const released = [...own, ...plug.commits];
  const refs = released.flatMap(commitRefs);
  const issueAuthors = await authors(refs, { known: before.issueAuthors || {} });
  const ca = await commitLogins(released, { known: before.commitAuthors || {} });
  const exclude = excluded();
  const sm = same();
  const credited = logins(credit(released, { issueAuthors, exclude, same: sm, commitLogins: ca.logins }));
  const al = aliases();
  const prof = await profiles(toLookUp(credited, al), { known: before.xAccounts || {}, knownDiscord: before.discordAccounts || {} });
  const x = honoured(prof.x, credited, al);
  const dj = discordJoins(prof.discord, al);
  let checked = new Map();
  try { checked = checkedX(readFileSync(join(here, "contributors-x.txt"), "utf8")); } catch (e) { warn(`contributors-x.txt not read (${e.message}); no X links`); }
  // each release's time: its tagged commit's, a plugin version's npm publish
  const tags = commits.flatMap((c) => c.tags.map((t) => ({ v: t.slice(1), t: c.time })));
  const times = { ...plug.times };
  for (const g of tags) if (!(g.v in times)) times[g.v] = g.t;
  const people = wall(released, { issueAuthors, exclude, xAccounts: x, discord: dj.joins, checkedX: checked, times, same: sm, commitLogins: ca.logins });
  const data = { generated: new Date().toISOString(), head: commits.length ? commits.at(-1).sha : "", pluginsHead: plug.head, plugins: plug.plugins, issueAuthors, commitAuthors: ca.asked, xAccounts: x, discordAccounts: dj.accounts, discordNames: dj.names, people };
  const put = (file, text) => { writeFileSync(file + ".tmp", text); renameSync(file + ".tmp", file); };
  put(out, JSON.stringify(data) + "\n");
  const dir = join(dirname(out), "contributors");
  mkdirSync(dir, { recursive: true });
  for (const lang of ["en", "zh", "ja"]) {
    put(join(dir, `${lang}.html`), renderWall(data, lang) + "\n");
    put(join(dir, `${lang}-head.html`), renderWallHead(data, lang) + "\n");
  }
  put(join(dir, "wall.json"), JSON.stringify(wallData(data)) + "\n");
  put(join(dir, "replay.json"), JSON.stringify(replay(people, tags, times)) + "\n");
  // each person's card, read by cards.js; a card no one has any more goes
  const cdir = join(dir, "c");
  rmSync(cdir, { recursive: true, force: true });
  mkdirSync(cdir, { recursive: true });
  const all = cards(people, times, plug.plugins);
  for (const c of all) put(join(cdir, `${c.id}.json`), JSON.stringify(c) + "\n");
  // and all of them at once, for the deck
  put(join(dir, "deck.json"), JSON.stringify(deck(all)) + "\n");
  warn(`${people.length} people over ${own.length} released commits and ${plug.commits.length} of ${PLUGINS} → ${out}`);
}

if (isMain(import.meta.url)) {
  const [cmd, arg] = process.argv.slice(2);
  const run = cmd === "thanks" ? cmdThanks(arg) : cmd === "wall" ? cmdWall(arg) : Promise.reject(new Error("usage: credits-cli.mjs thanks <range> | wall [out]"));
  run.catch((e) => { warn(e.message); process.exit(cmd === "wall" && !e.stop ? 0 : 1); });
}
