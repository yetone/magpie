// Who magpie's releases came from: the people a commit credits, read from
// what is already public in yetone/magpie's history. Nothing here is made up
// and no email is ever given out:
//
//   - a subject's parenthesised credit: "(hoobnn on Discord)",
//     "(qikamatata on X: …)", "(#2356, detail47)", "(willz, Discord)",
//     "(TJHHHH, luci on Discord)", a lone "(mrwl666)";
//   - the author of an issue or PR such a group names, "(#4532)" (looked up
//     by credits-cli.mjs; a lookup that fails names nobody);
//   - a commit's GitHub author and Co-authored-by names other than the
//     maintainer's and bots', under the GitHub account their noreply
//     address names, or the one GitHub ties their own address to
//     (unlinked, credits-cli.mjs commitLogins);
//   - the reporter a body's sentence names: "Reported on X by
//     @niyezaimenglima: …", "Reported by 教父 on Discord.", "Requested by
//     ssharpcc on X.", "…; reported by FiendSaws.", "Reported by OldSuns,
//     ggggggggggz and track23; …", and a Reported-by: trailer
//     ("Reported-by: gua2100 (Discord)"). Only the names right after the
//     verb count: not who diagnosed or patched it, not an alias in
//     brackets, not a name anywhere else in the body;
//   - the author of an issue a body's sentence calls the same report:
//     "#7078 (Caho1, 11-18) is the same report, on S3", "The same report
//     is #7335 (Beyfish), …" (bodyRefs; looked up as a subject's "(#N)").
//     The bracket's name and anyone else the sentence names are not read.
//
// An X credit is the GitHub person's when that GitHub user's public profile
// names the X account (its twitter_username or an X link among its social
// accounts, which the user sets themselves; looked up by credits-cli.mjs). It goes under the GitHub
// login, via X and GitHub. A Discord credit is the GitHub person's the same
// way: a discord: line of contributors-aliases.txt names the account's id
// and the names it is credited under, and it counts while that login's
// profile lists the account's discord.com/users/<id> link. The other join
// is contributors-same.txt's: the names one Discord account is credited
// under (its display name and its username), each line checked against
// that account. Nothing else joins two names: never a similar spelling,
// never an email.
//
// A lone word in brackets is often code ("(nogui)", "(P3)", "(Codex)"), so it
// counts only when it is shaped like a handle with digits ("mrwl666") or the
// same name is credited plainly somewhere else ("axelburks on Discord").
//
// Used by credits-cli.mjs (the release notes' thanks line, and
// public/contributors.json at deploy) and by worker.js (the contributors
// page). It imports only cards.js (a card's title), so the worker can
// bundle it.

import { titleOf } from "./cards.js";

export const MAINTAINERS = ["yetone"];
export const MAGPIE = "yetone/magpie";
// the community plugins' repository: its commits that reached a version on
// npm are credited too, each under "<package folder>@<version>"
export const PLUGINS = "magpie-community/plugins";
// agents and bots that author or co-author commits
const BOT = /\[bot\]$|^(claude( code| opus.*| sonnet.*| haiku.*)?|amp|codex|copilot|github copilot|cursor( agent)?|devin( ai)?|gemini|opencode|droid|factory-droid|dependabot|github-actions|renovate|jev)$/i;
// agents and machine accounts that co-author commits: "Instinct Agent
// <agent@instinct.com>", "glm-5.3-flash", "magpie-fix <fix@localhost>"
const AGENT_MAIL = /@(anthropic\.com|cursor\.com|openai\.com|instinct\.com|multica\.ai|factory\.ai|ampcode\.com|google\.com|localhost)$|^(noreply|agent|bot)@/i;
const MODEL = /^(claude|gpt|glm|qwen|kimi|deepseek|gemini|grok|minimax|doubao|o\d)\b.*\d|\bagent$|^(admin|root|user|ubuntu|runner|test)$/i;
const PLATFORMS = { discord: "Discord", x: "X", twitter: "X", github: "GitHub", v2ex: "V2EX", wechat: "WeChat", 微信: "WeChat", telegram: "Telegram", reddit: "Reddit", "linux.do": "LINUX DO", 即刻: "Jike", 小红书: "Xiaohongshu" };
// words that sit in brackets beside an issue number and aren't people
const STOP = new Set(("discord x github zh en ja de zh-tw zh-cn high low medium ultra xhigh max min mini pro plus free " +
  "model models folder download review fixes fixed see also and or not windows linux macos mac wsl ios android ci " +
  "main red green beta alpha stable new old test tests api cli gui tui web site docs owner user users the pi spelled " +
  "plugin plugins provider providers agent agents gateway routing usage settings panel tray").split(" "));
const LOGIN = /^[A-Za-z0-9](?:[A-Za-z0-9]|-(?=[A-Za-z0-9])){2,38}$/;
// a Discord-style handle ending in its number: tjhhhh_84378
const NUMBERED = /^_?[A-Za-z][A-Za-z0-9]*(?:_[A-Za-z0-9]+)*_\d{3,}$/;
// a lone bracketed word taken without anything else naming it: mrwl666
const DIGITED = /^[A-Za-z]{3,}\d{2,}$/;

const lower = (s) => s.toLowerCase();

// a word next to an issue number or another credit that may be a person
function handle(w) {
  if (STOP.has(lower(w))) return false;
  if (/^\d+$/.test(w) || /^[0-9a-f]{7,40}$/.test(w) || /^v?\d+(\.\d+)+/.test(w)) return false;
  return LOGIN.test(w) || NUMBERED.test(w);
}

// someone named in front of a platform, "Benjie Zhou on Discord"
// a bracket written in quotes is the text quoted, not who it credits: a
// subject about the credits' own forms, "(@A, @B on X)"
const QUOTES = { '"': '"', "“": "”", "'": "'", "`": "`", "「": "」" };
function quoted(text, m) {
  const open = text[m.index - 1], close = text[m.index + m[0].length];
  return Object.hasOwn(QUOTES, open) && QUOTES[open] === close;
}

function personName(s) {
  s = s.trim().replace(/^@/, "");
  if (!s || s.length > 40 || /[#()\[\]{}<>"“”]/.test(s) || s.split(/\s+/).length > 3) return "";
  if (/^(the|a|an)\s/i.test(s) || STOP.has(lower(s))) return "";
  // who someone is, not their name: "Docker user", "𝕏 user", "𝕏"
  if (/(^|\s)(user|users|someone|reporter|people)$/i.test(s) || !/[\p{L}\p{N}]/u.test(s.replace(/𝕏/gu, ""))) return "";
  return s;
}

// A sentence in a commit's body that says who reported or asked for it.
// It starts a paragraph or follows a sentence's end or a semicolon:
// "a model asked by its bare id" in the middle of a sentence is no credit.
// "Asked for by jwaitq on Discord.", "Thanks to Milktea on Discord for the
// report.", "Credit: axelburks on Discord." say it too.
const BODY_BY = /(?:^|(?<=[.;!?]\s))(?:[-*]\s+)?(?:(?:reported|requested|suggested|asked)(?:\s+for)?(?:\s+on\s+([^\s,.;:()]+))?\s+by|thanks\s+to|credit:)\s+/gimu;
// a body name with no platform after it: one word, never an English one
const BODY_NAME = /^[\p{L}\p{N}][\p{L}\p{N}_.\-]{0,38}$/u;
const NOT_NAME = new Set("default hand name id itself himself herself themselves design mistake email mail them him her this that it".split(" "));

// A paragraph's opener: who, " on <platform>", a channel or a bracket, then
// a colon, a comma or the verb of what they said or saw.
const OPENER = /^(?:[-*]\s+)?([^:]{1,120}?)\s+on\s+([^\s:,.()#]+)(?:\s+#[\w-]+)?(?:\s+\(([^()]*)\))?(:\s|,\s|\s(?=\p{Ll}))/u;
// "NAME (Discord #feedback, 11-27): …": a bracket whose first part is where
const OPENER_BRACKET = /^(?:[-*]\s+)?@?([^\s:()]{1,40})\s+\(([^()]*)\)(:\s|,\s|\s(?=\p{Ll}))/u;
// what opens a paragraph in a name's place: "Reported on X by @…" (read
// above), "Reports on X under the masking demo:"
const OPENER_VERB = /^(?:reported|reports|requested|suggested|asked|posted|seen|said|replies|feedback|thanks)$/i;

function bodyName(s, placed) {
  s = s.trim().replace(/^@/, "");
  // "4 v5 on Discord": a platform after it lets a name have spaces
  if (placed) return personName(s);
  if (!BODY_NAME.test(s) || STOP.has(lower(s)) || NOT_NAME.has(lower(s))) return "";
  if (/^\d{1,5}$/.test(s) || /^v?\d+(\.\d+)+/.test(s)) return "";
  return s;
}

// "(Discord)", "(on Discord)", "(Discord, issue #4420)", "(Discord
// #feedback, …)": where. Any other bracket ("gua2100 (ggbdpq)", "(#5390)",
// "(GitHub MonkeyLeeT)", "(dawei on Discord)") names no platform.
function bracketPlatform(s) {
  const m = String(s).trim().match(/^(?:on\s+)?([^\s,;#]+)(?:$|,|\s+#)/);
  return m ? PLATFORMS[lower(m[1])] || null : null;
}

// One name in a Reported-by: trailer: "linkaww on Discord", "小李
// (Discord)", "Mmx233 <36563672+Mmx233@users.noreply.github.com>",
// "zane668 (#880)". A bracket is where, an issue or an alias, never a
// second person.
function trailerName(part) {
  const m = part.trim().match(/^(.+?)(?:\s*<([^<>]*)>)?(?:\s*\(([^()]*)\))?(?:\s+on\s+(\S+))?$/);
  if (!m) return null;
  const on = m[4] ? PLATFORMS[lower(m[4])] || null : null;
  if (m[4] && !on) return null;
  if (m[2] && AGENT_MAIL.test(m[2]) && !noreply(m[2])) return null;
  // the trailer holds a name and nothing else, so "辰林鸭~" is one too
  const name = bodyName(m[1], true);
  if (!name || STOP.has(lower(name)) || NOT_NAME.has(lower(name)) || /^\d{1,5}$/.test(name)) return null;
  const github = noreply(m[2]);
  return { name, via: on || (m[3] ? bracketPlatform(m[3]) : null) || (github ? "GitHub" : null), sure: true, github };
}

// The reporters a commit's body names (and an older subject's text after
// " — "), each { name, via, sure: true, github? }.
export function parseBody(text) {
  const out = [];
  // "Reported-by: isjiajia01, sounfury": a comma in a bracket is the bracket's
  for (const m of String(text || "").matchAll(/^[ \t]*(?:reported|requested|suggested)-by:[ \t]*(.+)$/gim)) {
    for (const part of m[1].split(/,\s*(?![^()]*\))/)) {
      const n = trailerName(part);
      if (n) out.push(n);
    }
  }
  // a body's lines are wrapped, so a sentence runs on across them
  const flat = String(text || "").split(/\n\s*\n/).map((p) => p.replace(/\s*\n\s*/g, " ").trim()).join("\n");
  for (const m of flat.matchAll(BODY_BY)) {
    const lead = m[1] ? PLATFORMS[lower(m[1])] || null : null; // "Reported on X by @…"
    const rest = flat.slice(m.index + m[0].length).split("\n")[0];
    // the names end at the sentence's end, a colon or semicolon, a bracket
    // or a dash; "ylorn. on Discord" is a name with its dot
    const end = rest.search(/[.;:!?](?=\s|$)(?!\s+on\s+\S)|\s\(|\s[—–-]\s/);
    let clause = end >= 0 ? rest.slice(0, end) : rest;
    const paren = end >= 0 && rest.slice(end).match(/^\s\(([^()]*)\)/);
    const tail = paren ? bracketPlatform(paren[1]) : null;
    // "EncodeTS in #7958", "yetone on #736", "1939323749 with a custom provider …"
    clause = clause.replace(/\s+(?:in|on)\s+[\w./-]*#\d+.*$/, "").replace(/\s+(?:with|for)\s.*$/, "");
    const got = [];
    // a list ends at the first part that isn't a name: "willywang,
    // confirmed again …", "ChangQiu on Discord and filed as #4853 by …"
    for (let part of clause.split(/,\s*|\s+(?:and|&)\s+/)) {
      part = part.trim();
      let via = null;
      const on = part.match(/^(.+?)\s+on\s+(\S+)$/);
      if (on && PLATFORMS[lower(on[2])]) { part = on[1]; via = PLATFORMS[lower(on[2])]; }
      const name = bodyName(part, !!via);
      if (!name) break;
      // "A and B on Discord": both are on Discord
      if (via) for (const g of got) if (!g.via) g.via = via;
      got.push({ name, via });
    }
    for (const g of got) out.push({ name: g.name, via: g.via || lead || tail || null, sure: true });
  }
  for (const p of flat.split("\n")) {
    // a paragraph that opens with who said it: "ZhouYimingsjtu on X: with
    // an Ultra 20x plan, …", "zzstar101 and m0eaki on X: …"; a channel or
    // a bracket may sit before the colon, "buhaodeshiyehao on X (Codex
    // through Lody's ACP): …", "PaulT on Discord #feedback: …"
    const b = p.match(OPENER_BRACKET);
    const bv = b && b[2].split(",")[0].trim().match(/^(?:(?:on\s+)?([^\s#]+)(?:\s+(?:#[\w-]+|DM))?|#[\w-]+\s+on\s+(\S+))$/i);
    const bvia = bv && PLATFORMS[lower(bv[1] || bv[2])];
    if (bvia) {
      // "BigFish (Discord #feedback, 11-27): …", "Passings_z (X) reached …"
      const name = !OPENER_VERB.test(b[1]) && (b[3][0] === ":" ? personName(b[1]) : bodyName(b[1], false));
      if (name) out.push({ name, via: bvia, sure: true });
      continue;
    }
    const m = p.match(OPENER);
    const via = m && PLATFORMS[lower(m[2])];
    if (!via) continue;
    // "Ported for nylesssssssss on X:", "ZeroClover asked on X:"
    const who = m[1].replace(/^(?:reported|requested|suggested|asked|ported)(?:\s+for)?\s+(?:by|for)\s+/i, "").replace(/\s+asked$/i, "");
    // "Asked on X (@xuanbo1889245): …": the bracket's handle said it
    if (OPENER_VERB.test(who)) {
      const h = m[3] && m[3].trim().match(/^@([\w.-]+)$/);
      if (h) out.push({ name: h[1], via, sure: true });
      continue;
    }
    const got = [];
    // "cxzlw (Discord) / cxzlw on GitHub:": a slash parts two names, each
    // credited where its own bracket says (82afc2e330 read one person,
    // "cxzlw / cxzlw")
    for (let part of who.split(/,\s*|\s+(?:and|&)\s+|\s+\/\s+/)) {
      // "elis_pina (LoveEcho1145) on X:": a bracket after a name is an
      // alias or a detail, never a second person; "hatanokokoroyo (#6828)
      // and Nietzsche_Li on X:" names an issue's author, on GitHub
      const issue = /\(#\d+[^()]*\)/.test(part);
      const own = part.match(/\(([^()]*)\)\s*$/);
      const where = own ? bracketPlatform(own[1]) : null;
      part = part.replace(/\s*\([^()]*\)/g, "");
      // with no colon, "jinpwng on X (v0.1.4599) sets up three machines", a
      // name is one word: "Thanks to Milktea on Discord for …" is no opener
      const name = m[4][0] === ":" ? personName(part) : bodyName(part, false);
      if (!name) { got.length = 0; break; }
      got.push({ name, via: issue ? "GitHub" : where || via, sure: true });
    }
    // "Reported by gua2100 (ggbdpq) on GitHub, #2197": BODY_BY read the
    // name above, and the opener says where
    for (const g of got) {
      const had = out.find((o) => o.name === g.name && (!o.via || o.via === g.via));
      if (had) had.via = g.via; else out.push(g);
    }
  }
  // a bracket of handles and nothing else: "(@ZhouYimingsjtu, @Lmohn39 on X)"
  for (const m of flat.matchAll(/\((@[\w.-]+(?:(?:,\s*|\s+(?:and|&)\s+)@[\w.-]+)*)\s+on\s+([^\s()]+)\)/gu)) {
    if (quoted(flat, m)) continue;
    const via = PLATFORMS[lower(m[2])];
    if (via) for (const n of m[1].split(/,\s*|\s+(?:and|&)\s+/)) out.push({ name: n.slice(1), via, sure: true });
  }
  return out;
}

// "#12", "plugins#12", "plugins #12", "magpie-community/plugins#12": the
// issue or PR, in magpie or the plugins repository; home is a bare "#N"'s
const REF = /(?:\b(plugins)\s+|([\w.-]+\/)?([\w.-]+))?#(\d+)\b/g;
function refOf([, spaced, owner, repo, n], home) {
  const r = spaced || (!repo ? home : `${owner || ""}${repo}`);
  const known = { [MAGPIE]: MAGPIE, magpie: MAGPIE, plugins: PLUGINS, [PLUGINS]: PLUGINS }[r];
  return known ? { repo: known, n: +n } : null;
}

// A sentence in a commit's body that says another issue is the same report
// as the one fixed: "#7078 (Caho1, 11-18) is the same report, on S3, and
// 6westboy9 met it on GitHub sync.", "#1513 (sunxwei, native Windows …) is
// the same bug.", "The same report is #7335 (Beyfish), with eisen0419's fork
// branch …". Like BODY_BY it starts a paragraph or follows a sentence's end
// or a semicolon. Only these nouns: "#6423 is the same red", "#2949 and
// #4360 are the same class" and "#5542's port is the same change" are about
// tests, code or a fix, not who reported it.
const ISSUE = String.raw`(?:(?:plugins\s+|[\w.-]+\/)?[\w.-]*#\d+)`;
const SAME = String.raw`the\s+same\s+(?:report|bug|failure|problem|issue|crash)\b`;
const SAME_AFTER = new RegExp(String.raw`(?:^|(?<=[.;!?]\s))(?:[-*]\s+)?(${ISSUE}(?:\s*\([^()]*\))?(?:(?:,\s*|\s+(?:and|&)\s+)${ISSUE}(?:\s*\([^()]*\))?)*)\s+(?:is|was|are|were)\s+(?:also\s+)?${SAME}`, "gimu");
const SAME_BEFORE = new RegExp(String.raw`(?:^|(?<=[.;!?]\s))(?:[-*]\s+)?${SAME}\s+(?:is|was)\s+(${ISSUE})`, "gimu");

// The issues a commit's body (and an older subject's text after " — ")
// calls the same report, as [{ repo, n }]: their authors reported it too.
// Only the issue numbers count, never a name in the bracket beside them.
export function bodyRefs(text, home = MAGPIE) {
  const flat = String(text || "").split(/\n\s*\n/).map((p) => p.replace(/\s*\n\s*/g, " ").trim()).join("\n");
  const out = [];
  for (const re of [SAME_AFTER, SAME_BEFORE]) {
    for (const m of flat.matchAll(re)) {
      for (const r of m[1].replace(/\([^()]*\)/g, " ").matchAll(REF)) {
        const ref = refOf(r, home);
        if (ref && !out.some((o) => refKey(o) === refKey(ref))) out.push(ref);
      }
    }
  }
  return out;
}

// Every issue or PR a commit credits the author of: its subject's brackets
// and the same reports its body names.
export function commitRefs(c) {
  const home = c.repo || MAGPIE;
  const refs = parse(c.subject, home).refs;
  for (const r of bodyRefs(String(c.subject).split(" — ").slice(1).join(" — ") + "\n\n" + (c.body || ""), home)) {
    if (!refs.some((o) => refKey(o) === refKey(r))) refs.push(r);
  }
  return refs;
}

// The credits in one subject: names (sure, or to be taken only if seen
// elsewhere) and the issues or PRs its brackets name. repo is the one a bare
// "#N" is in: the commit's own (magpie-community/plugins for a plugin's).
export function parse(subject, repo = MAGPIE) {
  // older subjects carry their whole body after " — "; credits come before
  const [head, ...rest] = String(subject).split(" — ");
  const out = { names: [], refs: [] };
  for (const m of head.matchAll(/\(([^()]*)\)/g)) if (!quoted(head, m)) group(m[1], out, repo);
  // but a bracket there that says who reported it is one: "(reported by
  // @duanckham on X)", "(spotted by @hezhizhen in #103)"
  const tail = rest.join(" — ");
  for (const m of tail.matchAll(/\(((?:reported|requested|suggested|asked|spotted)\s+by\s+@[^()]*)\)/gi)) if (!quoted(tail, m)) group(m[1], out, repo);
  return out;
}

function group(text, out, home = MAGPIE) {
  const bare = [];
  let parts = 0;
  for (let piece of text.split(/;\s*/)) {
    // a quote after the name: "NAME on X: 打开页面很卡", "#538: …"
    const colon = piece.search(/:(\s|["“「]|$)/);
    if (colon >= 0) piece = piece.slice(0, colon);
    // a piece names someone only when its own words do: "(#615: …; Neon,
    // Notion and Supabase stay)" doesn't
    let context = false;
    const mine = [];
    for (let p of piece.split(/,\s*/)) {
      p = p.trim();
      if (!p) continue;
      parts++;
      // "spotted by @hezhizhen in #103"; "reported by @duanckham on X" is
      // an X account
      const at = p.match(/(?:^|\s)by @([\w-]{1,39})\b(?:\s+on\s+([^\s,;]+))?/);
      const atVia = at && at[2] ? PLATFORMS[lower(at[2])] || null : null;
      const by = at && (atVia || /^[A-Za-z0-9-]+$/.test(at[1])) ? at : null;
      if (by) { out.names.push({ name: by[1], via: atVia || "GitHub", sure: true }); context = true; }
      p = p.replace(REF, (...m) => {
        const r = refOf(m, home);
        if (r) out.refs.push(r);
        context = true;
        return " ";
      }).trim();
      if (!p || by) continue;
      const plat = PLATFORMS[lower(p)];
      if (plat) { // "willz, Discord"
        if (mine.length) { out.names.push({ name: mine.pop(), via: plat, sure: true }); context = true; }
        continue;
      }
      const on = p.match(/^(.+?)\s+on\s+(\S+)$/);
      if (on && PLATFORMS[lower(on[2])]) {
        for (const n of on[1].split(/\s+(?:and|&)\s+/)) {
          const name = personName(n);
          if (name) out.names.push({ name, via: PLATFORMS[lower(on[2])], sure: true });
        }
        context = true;
        continue;
      }
      if (/^@?\S+$/.test(p)) mine.push(p.replace(/^@/, ""));
    }
    for (const b of mine) bare.push({ b, context });
  }
  // a lone word, or one beside a credit or a number ("July, LCorleone",
  // "memory, Osal on Discord", "#860 flake", "#2606 fatcutegg"), is a person
  // only if named plainly elsewhere or shaped like a handle with digits:
  // credit() decides
  for (const { b, context } of bare) {
    if (context ? handle(b) : parts === 1 && (LOGIN.test(b) || NUMBERED.test(b))) out.names.push({ name: b, via: null, sure: false });
  }
}

// the GitHub login in a noreply address; the address itself is never kept
function noreply(email) {
  const m = String(email || "").match(/^(?:\d+\+)?([A-Za-z0-9-]+)@users\.noreply\.github\.com$/i);
  return m ? m[1] : "";
}

export function refKey(r) { return `${r.repo}#${r.n}`; }

// A commit's author or co-author written with their own address, not
// GitHub's noreply one, carries no login. GitHub knows the account an
// address is verified on and names it on the commit (as the web page's
// avatar does), so credits-cli.mjs asks it (commitLogins) for the people
// unlinked() lists, and credit() takes the answers as commitLogins, by
// authorKey. Without that, "如是 <their address>" and the GitHub login
// MiFaZhan were two people on the wall. The key is only ever held in
// memory: no address is written out.
export const authorKey = (name, email) => `${lower(String(name || "").trim())}\n${lower(String(email || "").trim())}`;
export function unlinked(c) {
  if (c.parents != null && c.parents >= 2) return [];
  return [{ name: c.author, email: c.email }, ...(c.coauthors || []).map(coName)]
    .filter((p) => p.email && human(p.name, p.email) && !noreply(p.email) && !MAINTAINERS.includes(lower(String(p.name).trim())));
}

// excluded: maintainer, bots, the people who asked to be left off
function left(name, exclude) {
  const k = lower(name);
  return !k || MAINTAINERS.includes(k) || BOT.test(name) || exclude.has(k) || /^(the |a )?(owner|user|users|maintainer)$/.test(k);
}

// a co-author or commit author who is a person, not an agent or machine
function human(name, email) {
  if (!name || BOT.test(name) || MODEL.test(name) || !/^[\p{L}\p{N}]/u.test(name)) return false;
  return !email || !AGENT_MAIL.test(email) || /@users\.noreply\.github\.com$/i.test(email);
}
const coName = (c) => (typeof c === "string" ? { name: c, email: "" } : c);

// The files that only say who someone is: which X or Discord account is
// which GitHub login, which names are one person, which X names link, who
// is left off. A commit that changes nothing else records an identity,
// not a contribution.
export const IDENTITY_FILES = ["site/contributors-aliases.txt", "site/contributors-same.txt", "site/contributors-x.txt", "site/contributors-exclude.txt"];

// bookkeeping says whether c is about the contributors themselves, not
// work a person's report or patch led to: a "contributors:" subject (an
// alias, a review note in docs/contributors.md), or a commit whose files
// (c.files, when the reader knows them) are all IDENTITY_FILES. Its body
// names the person it is about ("HeavenZhi asked on X …", 70b073db5b),
// which is no credit: the page listed "HeavenZhi on X is HeavenZhi on
// GitHub" as one of HeavenZhi's changes.
export function bookkeeping(c) {
  if (/^contributors:\s/i.test(String(c.subject || ""))) return true;
  return Array.isArray(c.files) && c.files.length > 0 && c.files.every((f) => IDENTITY_FILES.includes(f));
}

// Each commit's people. commits: [{ subject, body, author, email, parents,
// coauthors: [{ name, email }], files? }]; a bookkeeping one has none.
// issueAuthors: Map or object of "repo#n" → login (a bot's ends in "[bot]").
// xAccounts: Map or object of GitHub login → the X handle its public profile
// names, or a list of them ("" for none).
// same: Map or object of lowercased name → the name it is listed under
// (contributors-same.txt), for a name credited without a GitHub login.
// discord: Map or object of lowercased name → the GitHub login whose
// profile lists the Discord account a discord: alias line credits under
// that name (credits-cli.mjs discordJoins). It takes a credit on Discord
// or on no platform, under that name or the one contributors-same.txt
// lists it under.
// commitLogins: Map or object of authorKey(name, address) → the login
// GitHub names for a commit's author or co-author (see unlinked).
// Returns an array beside commits, each [{ key, name, via, github }].
export function credit(commits, { issueAuthors = {}, exclude = [], xAccounts = {}, same = {}, discord = {}, commitLogins = {} } = {}) {
  const authorOf = issueAuthors instanceof Map ? (k) => issueAuthors.get(k) : (k) => issueAuthors[k];
  const cl = commitLogins instanceof Map ? (k) => commitLogins.get(k) : (k) => (Object.hasOwn(commitLogins, k) ? commitLogins[k] : undefined);
  const ghOf = (name, email) => {
    const l = noreply(email) || (email ? cl(authorKey(name, email)) || "" : "");
    return l && !BOT.test(l) ? l : "";
  };
  const sameOf = same instanceof Map ? (k) => same.get(k) : (k) => (Object.hasOwn(same, k) ? same[k] : undefined);
  const dOf = discord instanceof Map ? (k) => discord.get(k) : (k) => (Object.hasOwn(discord, k) ? discord[k] : undefined);
  const onDiscord = (name) => dOf(lower(name)) || dOf(lower(sameOf(lower(name)) || "")) || "";
  const ex = new Set([...exclude].map((s) => lower(String(s).trim())).filter(Boolean));
  const onX = xLogins(xAccounts);
  const books = commits.map(bookkeeping);
  const parsed = commits.map((c, i) => {
    if (books[i]) return { names: [], refs: [] };
    const p = parse(c.subject, c.repo || MAGPIE);
    p.names.push(...parseBody(String(c.subject).split(" — ").slice(1).join(" — ") + "\n\n" + (c.body || "")));
    p.refs = commitRefs(c);
    return p;
  });
  // names credited plainly anywhere, so a lone bracketed one can be trusted
  const known = new Set();
  commits.forEach((c, i) => {
    if (books[i]) return;
    for (const n of parsed[i].names) if (n.sure) known.add(lower(n.name));
    for (const r of parsed[i].refs) { const a = authorOf(refKey(r)); if (a) known.add(lower(a)); }
    if (human(c.author, c.email)) known.add(lower(c.author));
    const gh = ghOf(c.author, c.email);
    if (gh) known.add(lower(gh));
    for (const co of (c.coauthors || []).map(coName)) if (human(co.name, co.email)) known.add(lower(co.name));
  });
  // a body that opens with the subject's lone bracketed name is about that
  // person: "(wowbbs)" over "wowbbs (and shamen_xiaohong) keep check-in
  // free accounts in one group" (00d8aac59), as written, case and all; not
  // a commit's hash ("7d369c217 put each partner's tagline", 1ca965e7d) nor
  // a sponsor ("Kimi (a sponsor) asked", d1436466a)
  const opens = (c, n) => {
    const b = String(c.body || "").trimStart();
    return b.split(/[\s(,:;]/, 1)[0] === n && !/^[0-9a-f]{7,}$/.test(n) && !/^\S+\s+\(a sponsor\)/.test(b);
  };
  return commits.map((c, i) => {
    if (books[i]) return [];
    const people = new Map();
    const add = (name, via, github) => {
      name = String(name || "").trim();
      // a name asked to be left off stays off under the name it joins
      if (!github && !left(name, ex)) name = sameOf(lower(name)) || name;
      if (left(name, ex) || (github && left(github, ex))) return;
      const key = lower(github || name);
      const had = people.get(key);
      if (had) { if (via && !had.via.includes(via)) had.via.push(via); if (github) had.github = github; return; }
      people.set(key, { key, name, via: via ? [via] : [], github: github || "" });
    };
    for (const n of parsed[i].names) {
      if (!(n.sure || known.has(lower(n.name)) || opens(c, n.name) || (DIGITED.test(n.name) && !/^[0-9a-f]+$/i.test(n.name)) || NUMBERED.test(n.name))) continue;
      // an X handle a GitHub profile names is that GitHub person
      const gh = n.via === "X" ? onX.get(lower(n.name)) : (n.via === "Discord" || !n.via) && !n.github ? onDiscord(n.name) : "";
      if (gh) { if (!left(n.name, ex) && !left(sameOf(lower(n.name)) || n.name, ex)) add(gh, n.via, gh); continue; }
      add(n.name, n.via, n.github || "");
    }
    for (const r of parsed[i].refs) {
      const a = authorOf(refKey(r));
      if (a && !BOT.test(a)) add(a, "GitHub", a);
    }
    if (c.parents == null || c.parents < 2) {
      if (human(c.author, c.email)) add(c.author, "GitHub", ghOf(c.author, c.email));
      for (const co of (c.coauthors || []).map(coName)) if (human(co.name, co.email)) add(co.name, "GitHub", ghOf(co.name, co.email));
    }
    return [...people.values()];
  });
}

// lowercased X handle → the GitHub login whose public profile names it. A
// handle two logins both name is nobody's: either could have typed it.
const X_HANDLE = /^[A-Za-z0-9_]{1,15}$/;
function xLogins(xAccounts) {
  const pairs = xAccounts instanceof Map ? [...xAccounts] : Object.entries(xAccounts || {});
  const by = new Map();
  for (const [login, v] of pairs) for (const handle of handlesOf(v)) {
    const h = handle.trim().replace(/^@/, "");
    if (!login || BOT.test(login) || !X_HANDLE.test(h)) continue;
    const k = lower(h);
    by.set(k, by.has(k) && lower(by.get(k) || "") !== lower(login) ? null : login);
  }
  for (const [k, v] of by) if (!v) by.delete(k);
  return by;
}

// an xAccounts value as a list: "a" or ["a", "b"]
export function handlesOf(v) {
  return (Array.isArray(v) ? v : [v]).map((h) => String(h == null ? "" : h)).filter(Boolean);
}

// the GitHub logins credit() found, to look up their X accounts
export function logins(perCommit) {
  const seen = new Map();
  for (const list of perCommit) for (const p of list) if (p.github && !seen.has(lower(p.github))) seen.set(lower(p.github), p.github);
  return [...seen.values()];
}

// every person across commits, merged by key
export function everyone(perCommit) {
  const all = new Map();
  for (const list of perCommit) for (const p of list) {
    const had = all.get(p.key);
    if (!had) { all.set(p.key, { ...p, via: [...p.via] }); continue; }
    for (const v of p.via) if (!had.via.includes(v)) had.via.push(v);
    if (p.github && !had.github) had.github = p.github;
  }
  return [...all.values()];
}

// markdown that shows a name as written: tjhhhh_84378, not tjhhhh84378 in italics
const md = (s) => s.replace(/([\\`*_{}\[\]<>()#+!|~])/g, "\\$1");

export const WALL = { en: "https://usemagpie.ai/docs/contributors", zh: "https://usemagpie.ai/docs/zh/contributors" };

// the release notes' last line, or "" when nobody is credited
export function thanks(people, lang) {
  const names = people.map((p) => md(p.name));
  if (!names.length) return "";
  if (lang === "zh") {
    const list = names.length > 1 ? names.slice(0, -1).join("、") + " 和 " + names.at(-1) : names[0];
    return `感谢 ${list}：这次更新里有${names.length > 1 ? "你们" : "你"}的反馈与代码。所有贡献者见[贡献墙](${WALL.zh})。`;
  }
  const list = names.length > 1 ? names.slice(0, -1).join(", ") + " and " + names.at(-1) : names[0];
  return `Thanks to ${list}, whose reports and code went into this release. Everyone who helped: [contributors](${WALL.en}).`;
}

// The subject as the page shows it: its first part, without the brackets
// that only credit or number it.
export function what(subject) {
  let s = String(subject).split(" — ")[0];
  s = s.replace(/\s*\(([^()]*)\)/g, (all, inner, at, text) => {
    const m = { index: at + all.indexOf("("), 0: all.slice(all.indexOf("(")) };
    if (quoted(text, m)) return all;
    const one = { names: [], refs: [] };
    group(inner, one);
    return one.names.length || one.refs.length ? "" : all;
  }).trim();
  return s.length > 200 ? s.slice(0, 199) + "…" : s;
}

// --- the contributors page ---

const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
const WORDS = {
  en: { name: "Who", led: "What came of it, newest first", more: (n) => `${n} more`, all: (n) => `Show all ${n} contributors`, none: "The list isn't available right now.", find: "Find a name", one: "1 person", many: "{n} people", count: (n) => (n === 1 ? "1 change" : `${n} changes`) },
  zh: { name: "谁", led: "带来的改动，新的在前", more: (n) => `还有 ${n} 项`, all: (n) => `查看全部 ${n} 位贡献者`, none: "名单暂时无法显示。", find: "查找名字", one: "1 人", many: "{n} 人", count: (n) => `${n} 项改动` },
  ja: { name: "誰が", led: "そこから生まれた変更（新しい順）", more: (n) => `ほか ${n} 件`, all: (n) => `全 ${n} 人を表示`, none: "一覧は今は表示できません。", find: "名前で探す", one: "1 人", many: "{n} 人", count: (n) => `${n} 件の変更` },
};
const SHOWN = 3;
const PART = 40;
const HEAD_ROWS = 30;
const RELEASE = (v) => `https://github.com/yetone/magpie-releases/releases/tag/v${encodeURIComponent(v)}`;

// A plugin's release, "zcode@0.1.74": its folder under the plugins
// repository's packages/ and the version npm has; null for magpie's own
// ("0.1.4970").
export function pluginRelease(v) {
  const m = String(v).match(/^([A-Za-z0-9][\w.-]*)@(\d[\w.+-]*)$/);
  return m ? { p: m[1], v: m[2] } : null;
}
const NPM_NAME = /^(?:@[a-z0-9][\w.-]*\/)?[a-z0-9][\w.-]*$/;
// what a release's mark shows and links to: magpie's release page, or the
// plugin's version on npm (plugins: folder → npm package, contributors.json's)
function mark(v, plugins = {}) {
  const pr = pluginRelease(v);
  if (!pr) return { href: RELEASE(v), text: `v${v}` };
  const npm = Object.hasOwn(plugins, pr.p) && NPM_NAME.test(plugins[pr.p]) ? plugins[pr.p] : "";
  const href = npm
    ? `https://www.npmjs.com/package/${npm}/v/${encodeURIComponent(pr.v)}`
    : `https://github.com/${PLUGINS}/tree/main/packages/${encodeURIComponent(pr.p)}`;
  return { href, text: `${pr.p} ${pr.v}` };
}

// contributors-x.txt: lowercased handle → { sn, pic }, the X accounts
// checked to be the people credited under those names (pic: the small
// profile picture's path under pbs.twimg.com/profile_images/, "" for X's
// default one)
export function checkedX(text) {
  const out = new Map();
  for (const l of String(text || "").split("\n")) {
    const [sn, pic = ""] = l.replace(/#.*/, "").trim().split(/\s+/);
    if (!sn || !X_HANDLE.test(sn)) continue;
    out.set(lower(sn), { sn, pic: /^[\w.\-]+\/[\w.\-]+$/.test(pic) ? pic : "" });
  }
  return out;
}

// a person's picture: their GitHub one, their checked X account's, or ""
export function avatar(p, size = 64) {
  if (p.github) return `https://avatars.githubusercontent.com/${encodeURIComponent(p.github)}?s=${size}`;
  // X's small picture is 48px; "_bigger" is the same at 73px, "_400x400"
  // at 400
  if (p.xpic) return `https://pbs.twimg.com/profile_images/${p.xpic.split("/").map(encodeURIComponent).join("/").replace(/_normal(?=\.\w+$|$)/, size > 200 ? "_400x400" : size > 48 ? "_bigger" : "_normal")}`;
  return "";
}

const initial = (name) => (String(name).match(/[\p{L}\p{N}]/u) || ["?"])[0].toUpperCase();

// Each person's row id, so /docs/zh/contributors#lijiho96940561 lands on
// it: their key (GitHub login, else the name as credited), lowercased, any
// run of what isn't a letter, digit, "_", "." or "-" made one "-". Two keys
// that come out the same, or one that is the page's own id ("list"), are
// told apart ("-2"): a key that is its own slug first, then in key order,
// so a row keeps its id while the list grows and reorders. A key with nothing left is "p-" and its hash.
export const PAGE_IDS = ["overview", "list", "how", "claim", "leave", "wall", "langs", "toc", "sx-list", "cw-q", "replay"];
export function slug(key) {
  const s = String(key || "").normalize("NFKC").toLowerCase().replace(/[^\p{L}\p{N}_.-]+/gu, "-").replace(/^-+|-+$/g, "");
  if (s) return s;
  let h = 0x811c9dc5;
  for (const c of String(key || "")) h = Math.imul(h ^ c.codePointAt(0), 16777619) >>> 0;
  return "p-" + h.toString(36);
}
export function anchors(people) {
  const keys = people.map((p) => lower(p.github || p.name || ""));
  const taken = new Set(PAGE_IDS);
  const ids = new Map();
  // a key that is its own slug (a login, a handle) keeps it
  const order = [...new Set(keys)].map((k) => [k, slug(k)]).sort(([a, x], [b, y]) => (a === x) !== (b === y) ? (a === x ? -1 : 1) : a < b ? -1 : a > b ? 1 : 0);
  for (const [k, base] of order) {
    let id = base;
    for (let n = 2; taken.has(id); n++) id = `${base}-${n}`;
    taken.add(id);
    ids.set(k, id);
  }
  return keys.map((k) => ids.get(k));
}

// The table the page shows from contributors.json's data, with the finder
// above it (public/wall.js shows it; without script the list is whole and
// the field stays hidden). A row's data-k holds what else finds it besides
// its name: the GitHub login, the X account that login's profile names and
// the Discord names joined to it (discordNames).
// A row's number beside the name is how many changes it lists (count),
// and the rows go most first; people with as many keep contributors.json's
// order, the most recently credited first. A row's id doesn't depend on
// its place (anchors).
export function count(p) {
  return (p.releases || []).reduce((s, r) => s + (r.what || []).length, 0);
}

function wallOrdered(data) {
  const given = data && Array.isArray(data.people) ? data.people : [];
  if (!given.length) return null;
  const xOf = new Map(Object.entries((data && data.xAccounts) || {}).map(([l, h]) => [lower(l), handlesOf(h)]));
  const dOf = new Map(Object.entries((data && data.discordNames) || {}).map(([l, h]) => [lower(l), handlesOf(h)]));
  const idOf = anchors(given);
  const order = given.map((p, i) => ({ i, n: count(p) })).sort((a, b) => b.n - a.n || a.i - b.i);
  const people = order.map((o) => given[o.i]);
  const ids = order.map((o) => idOf[o.i]);
  const plugins = (data && data.plugins) || {};
  return { people, ids, order, xOf, dOf, plugins };
}

function rowAlso(p, xOf, dOf) {
  const also = [];
  for (const k of [p.github, ...((p.github && xOf.get(lower(p.github))) || []), ...((p.github && dOf.get(lower(p.github))) || [])]) {
    if (k && lower(k) !== lower(p.name) && !also.includes(lower(k))) also.push(lower(k));
  }
  return also;
}

function renderRow(p, id, n, also, plugins, w, lang, lazyMore) {
  const line = (r) => { const k = mark(r.v, plugins); return r.what.map((t) => `<li><a href="${esc(k.href)}"><code>${esc(k.text)}</code></a> ${esc(t)}</li>`).join(""); };
  const href = p.github ? `https://github.com/${encodeURIComponent(p.github)}` : p.x ? `https://x.com/${encodeURIComponent(p.x)}` : "";
  const name = href ? `<a href="${href}">${esc(p.name)}</a>` : esc(p.name);
  const tally = n ? ` <span class="cw-count" title="${esc(w.count(n))}">${n}</span>` : "";
  const via = (p.via || []).length ? `<br><span class="cw-via">${p.via.map(esc).join(" · ")}</span>` : "";
  // not the replay's size (replay() below): a lazy <img> whose URL the
  // replay fetches takes the picture in at once, and each one lays the
  // whole table out again while the replay plays
  const src = avatar(p, 48);
  const pic = src
    ? `<img class="cw-av" src="${esc(src)}" alt="" width="24" height="24" loading="lazy" decoding="async" referrerpolicy="no-referrer" data-i="${esc(initial(p.name))}">`
    : `<span class="cw-av" aria-hidden="true">${esc(initial(p.name))}</span>`;
  const items = [];
  for (const r of p.releases || []) for (const t of r.what || []) items.push({ v: r.v, what: [t] });
  // their card's title (cards.js titleOf), from the same lines
  const lines = items.map((x) => ({ t: x.what[0] }));
  const title = titleOf({ id, lines, ...role(lines) }, lang);
  const head = items.slice(0, SHOWN).map(line).join("");
  const rest = items.slice(SHOWN);
  const more = rest.length
    ? (lazyMore
      ? `<details data-more="${rest.length}"><summary>${esc(w.more(rest.length))}</summary><noscript><p><a href="/c/${esc(encodeURIComponent(id))}">${esc(w.more(rest.length))}</a></p></noscript></details>`
      : `<details><summary>${esc(w.more(rest.length))}</summary><ul>${rest.map(line).join("")}</ul></details>`)
    : "";
  return `<tr id="${esc(id)}"${also.length ? ` data-k="${esc(also.join(" "))}"` : ""}><td><div class="cw-who">${pic}<div><b>${name}</b>${tally}${title ? `<br><span class="cw-t">${esc(title)}</span>` : ""}${via}</div></div></td><td><ul>${head}</ul>${more}</td></tr>`;
}

export function renderWall(data, lang) {
  const w = WORDS[lang] || WORDS.en;
  const o = wallOrdered(data);
  if (!o) return `<p>${esc(w.none)}</p>`;
  const { people, ids, order, xOf, dOf, plugins } = o;
  const rows = people.map((p, i) => renderRow(p, ids[i], order[i].n, rowAlso(p, xOf, dOf), plugins, w, lang, false));
  // The rows go in parts of PART, each its own table (same columns, fixed
  // layout) under content-visibility: auto, so the browser lays out, paints
  // and watches (each lazy picture) only the parts near the screen. One
  // table of ~47,000 elements was walked on every frame the replay above it
  // drew, which held it at half speed. A part's size until it is drawn is
  // guessed from its rows (--h, at a desktop's width; docs.css).
  const parts = [];
  for (let i = 0; i < rows.length; i += PART) {
    let h = 0;
    for (const p of people.slice(i, i + PART)) {
      const n = count(p);
      h += 24 + Math.max(58, Math.min(n, SHOWN) * 46 + (n > SHOWN ? 22 : 0));
    }
    const head = i ? "" : `<thead><tr><th>${esc(w.name)}</th><th>${esc(w.led)}</th></tr></thead>`;
    parts.push(`<div class="cw-part" style="--h:${h}px"><table class="cw"><colgroup><col class="cw-c1"><col></colgroup>${head}<tbody>${rows.slice(i, i + PART).join("")}</tbody></table></div>`);
  }
  const find = `<div class="cw-find" hidden data-one="${esc(w.one)}" data-many="${esc(w.many)}"><input id="cw-q" type="search" placeholder="${esc(w.find)}" aria-label="${esc(w.find)}" autocomplete="off" autocapitalize="off" spellcheck="false"><span class="cw-n" aria-live="polite"></span></div>`;
  return `${find}<div class="table-wrap cw-wrap" data-no-record>${parts.join("")}</div>`;
}

// The lean initial HTML served by default on /docs/*/contributors: only the
// first HEAD_ROWS rows (without collapsed <details> bodies) so the browser
// downloads ~25 KB instead of ~3.5 MB and parses ~700 DOM nodes instead of
// ~82,000. wall.js upgrades .cw-wrap into a virtualized window backed by
// /contributors/wall.json, keeping only the ~25 visible rows in the DOM;
// with script off, a <noscript> link leads to ?all=1 (the full static table).
export function renderWallHead(data, lang, limit = HEAD_ROWS) {
  const w = WORDS[lang] || WORDS.en;
  const o = wallOrdered(data);
  if (!o) return `<p>${esc(w.none)}</p>`;
  const { people, ids, order, xOf, dOf, plugins } = o;
  const take = Math.min(people.length, limit);
  const rows = [];
  for (let i = 0; i < take; i++) {
    rows.push(renderRow(people[i], ids[i], order[i].n, rowAlso(people[i], xOf, dOf), plugins, w, lang, true));
  }
  const find = `<div class="cw-find" hidden data-one="${esc(w.one)}" data-many="${esc(w.many)}"><input id="cw-q" type="search" placeholder="${esc(w.find)}" aria-label="${esc(w.find)}" autocomplete="off" autocapitalize="off" spellcheck="false"><span class="cw-n" aria-live="polite"></span></div>`;
  const attrs = `data-no-record data-wall="/contributors/wall.json" data-total="${people.length}" data-lang="${esc(lang in WORDS ? lang : "en")}" data-more="${esc(w.more("{n}"))}" data-c1="${esc(w.count(1))}" data-cm="${esc(w.count("{n}"))}"`;
  const table = `<table class="cw"><colgroup><col class="cw-c1"><col></colgroup><thead><tr><th>${esc(w.name)}</th><th>${esc(w.led)}</th></tr></thead><tbody>${rows.join("")}</tbody></table>`;
  const more = people.length > take ? `<noscript><p class="cw-all"><a href="?all=1">${esc(w.all(people.length))}</a></p></noscript>` : "";
  return `${find}<div class="table-wrap cw-wrap" ${attrs}>${table}</div>${more}`;
}

// Compact shared JSON for the virtualized wall (/contributors/wall.json):
// all people in display order, with deduplicated platforms and card titles
// across en/zh/ja and only the SHOWN visible items per row. Extra items
// inside <details> are loaded on demand from /contributors/c/<id>.json.
export function wallData(data) {
  const o = wallOrdered(data);
  if (!o) return { p: {}, v: [""], t: [[], [], []], r: [] };
  const { people, ids, order, xOf, dOf, plugins } = o;
  const viaMap = new Map([["", 0]]);
  const vias = [""];
  const titleMap = new Map();
  const titles = [[], [], []];
  const rows = people.map((p, i) => {
    const id = ids[i];
    const n = order[i].n;
    const viaText = (p.via || []).join(" · ");
    let vi = viaMap.get(viaText);
    if (vi === undefined) { vi = vias.length; viaMap.set(viaText, vi); vias.push(viaText); }
    const items = [];
    for (const r of p.releases || []) for (const t of r.what || []) items.push([r.v, t]);
    const lines = items.map((x) => ({ t: x[1] }));
    const r = role(lines);
    const tEn = titleOf({ id, lines, ...r }, "en");
    const tZh = titleOf({ id, lines, ...r }, "zh");
    const tJa = titleOf({ id, lines, ...r }, "ja");
    let ti = -1;
    if (tEn || tZh || tJa) {
      const tk = `${tEn}\0${tZh}\0${tJa}`;
      ti = titleMap.get(tk);
      if (ti === undefined) {
        ti = titles[0].length;
        titleMap.set(tk, ti);
        titles[0].push(tEn);
        titles[1].push(tZh);
        titles[2].push(tJa);
      }
    }
    const keys = rowAlso(p, xOf, dOf).join(" ");
    return [id, p.name, p.github || "", p.x || "", p.xpic || "", vi, n, ti, keys, items.slice(0, SHOWN)];
  });
  return { p: plugins, v: vias, t: titles, r: rows };
}

const vnum = (v) => String(v).split(".").map((x) => parseInt(x, 10) || 0);
export function newer(a, b) {
  const x = vnum(a), y = vnum(b);
  for (let i = 0; i < Math.max(x.length, y.length); i++) if ((x[i] || 0) !== (y[i] || 0)) return (x[i] || 0) > (y[i] || 0);
  return false;
}

// Map or object of release → its time, as a lookup
function timer(times) {
  if (times instanceof Map) return (v) => times.get(v);
  return (v) => (times && Object.hasOwn(times, v) ? times[v] : undefined);
}

// a plugin commit's subject without the "zcode 0.1.74: " its release's mark
// already shows
function plainWhat(text, v) {
  const pr = pluginRelease(v);
  if (!pr) return text;
  const m = text.match(/^([\w.-]+)(?:\s+v?\d+(?:\.\d+)+)?:\s+(?=\S)/);
  return m && lower(m[1]) === lower(pr.p) ? text.slice(m[0].length) : text;
}

// contributors.json's people from released commits ({ ...commit, v }):
// each person with the versions their reports led to, newest first. A
// plugin's commit ({ repo: PLUGINS, v: "zcode@0.1.74" }) counts the same
// way. opts.times (release → Unix seconds: a magpie tag's, a plugin
// version's npm publish) puts magpie's and the plugins' releases in one
// order; without it, versions are compared.
// opts.checkedX (checkedX()): an X credit whose name is a checked handle
// gets that account (x, and xpic for its picture); any other X name stays
// a name.
export function wall(commits, opts = {}) {
  const per = credit(commits, opts);
  const all = new Map();
  commits.forEach((c, i) => {
    if (!c.v) return;
    for (const p of per[i]) {
      let e = all.get(p.key);
      if (!e) all.set(p.key, (e = { name: p.name, via: [], github: "", byV: new Map() }));
      for (const v of p.via) if (!e.via.includes(v)) e.via.push(v);
      if (p.github) e.github = p.github;
      if (!e.byV.has(c.v)) e.byV.set(c.v, []);
      const t = plainWhat(what(c.subject), c.v);
      if (t && !e.byV.get(c.v).includes(t)) e.byV.get(c.v).push(t);
    }
  });
  const at = timer(opts.times);
  const later = (a, b) => {
    const x = at(a), y = at(b);
    if (Number.isFinite(x) && Number.isFinite(y) && x !== y) return x > y;
    return newer(a, b);
  };
  // logins a discord: line joined a Discord account to, on its owner's
  // word; not by a name asked to be left off
  const joins = opts.discord instanceof Map ? [...opts.discord] : Object.entries(opts.discord || {});
  const off = new Set([...(opts.exclude || [])].map((n) => lower(String(n).trim())));
  const onDiscord = new Set(joins.filter(([n]) => !off.has(lower(n))).map(([, login]) => lower(login)));
  const people = [...all.values()].map((e) => {
    // the line under a name says which accounts are joined to it too, not
    // only where its credits came from: "X" alone, over a name that opens
    // the GitHub profile, read as nothing being linked (gandli on X). An X
    // account only the GitHub profile names, with no credit from X, is not
    // said: nobody asked for it here.
    if (e.github) for (const v of onDiscord.has(lower(e.github)) ? ["GitHub", "Discord"] : ["GitHub"]) if (!e.via.includes(v)) e.via.push(v);
    const releases = [...e.byV.entries()].map(([v, w]) => ({ v, what: w })).sort((a, b) => (later(a.v, b.v) ? -1 : later(b.v, a.v) ? 1 : 0));
    const out = { name: e.name, via: e.via, releases };
    if (e.github) out.github = e.github;
    const x = !e.github && e.via.includes("X") && opts.checkedX && opts.checkedX.get(lower(e.name.replace(/^@/, "")));
    if (x) { out.x = x.sn; if (x.pic) out.xpic = x.pic; }
    return out;
  });
  people.sort((a, b) => (later(a.releases[0].v, b.releases[0].v) ? -1 : later(b.releases[0].v, a.releases[0].v) ? 1 : lower(a.name) < lower(b.name) ? -1 : 1));
  return people;
}

// What a person's card calls them (cards.js names it, playfully, in each
// language): the part of magpie most of their lines are about, and for
// agents and providers the one product most of those were for, when one is. A line's own prefix
// ("gateway: …") decides it, unless its words are more about how a page is
// laid out (LAYOUT) than about that part: "plugins: a narrow row puts its
// buttons under its words" is interface work. A line without a prefix is
// read for its words, a tie shared. Someone whose work spreads over four parts or more, none of
// them close to half, at five lines or more, is a polymath; nothing read
// at all, a builder.
export const ROLES = [
  ["privacy", /^(redact|pii|masking|privacy|guard)\b/, /\b(redact\w*|mask|masked|unmasked|pii|privacy|secrets?|email address|phone number)\b/g],
  ["plugins", /^(plugins?|plugin host|plugin pages|zcode|devin|workbuddy|factory|grok|cursor|qoder|kiro|commandcode|zen|agentplug)\b/, /\b(plugins?|npm|opencode)\b/g],
  ["routing", /^(routing|router|groups?|classify|warmup|steady|tune|models|catalog|codexcat|fallback)\b/, /\b(routing|route|routed|fallback|groups?|catalog|failover|models?)\b/g],
  ["usage", /^(usage|budget|quotas?|otel|remote quotas|balance|checkin|cost)\b/, /\b(usage|quotas?|costs?|price|priced|budget|balance|spend|spent|check-in|limits?)\b/g],
  ["library", /^(library|memory|mcpauth|filememo|artifacts|search|skills?|mcp)\b/, /\b(mcp|skills?|library|memory|artifacts?)\b/g],
  ["sessions", /^(sessions|context|edit)\b/, /\b(sessions?|transcript|history|conversation|resume|turn|message)\b/g],
  ["agents", /^(agents?|claude|codex|claudetui|claude-desktop|claude bridge|hermes|goose|pi|dsh|omp|crush|opencode|gemini)\b/, /\b(agents?|claude code|codex|crush|gemini cli|hermes|goose|bridge)\b/g],
  ["providers", /^(providers?|accounts|signin|subscription|copilot|antigravity|zhipu|kimi|minimax)\b/, /\b(providers?|accounts?|sign-?in|signed|subscriptions?|oauth|keys?)\b/g],
  ["gateway", /^(gateway|gateway keys|gateway tests|netproxy|serve|proxy|stream)\b/, /\b(gateway|requests?|streams?|streamed|tools?|tool_\w+|responses?|sse|headers?|proxy|429|retry|retries|effort)\b/g],
  ["interface", /^(gui|gui tests|panel|tray|settings|ui|icons|i18n|draw|web|tui)\b/, /\b(gui|page|button|menu|panel|tray|window|sidebar|dark|theme|scroll|dialog|sheet|tooltip|click|drag|layout|icon|label)\b/g],
  ["platform", /^(update|proc|cli|wsl|windows|docker|daemon|autostart|uninstall|install\.sh|appdir|native|awake|backup|davsync|sync|remote magpie|release|linux|macos|import)\b/, /\b(windows|linux|macos|wsl|docker|install|installer|update|updates|startup|daemon|backup|sync|cli|scheme)\b/g],
  ["quality", /^(tests?|testenv|provider tests|lessons|perf|ci)\b/, /\b(tests?|flaky|race|faster|slow|leak|crash|panic)\b/g],
  ["docs", /^(docs|contributors|site|readme|github)\b/, /\b(docs|readme|documentation|translation|templates?)\b/g],
];
// words that only say how a page is laid out or drawn: not "row", "draws",
// "window" or "page", which a request log, an image model, a quota or a
// docs page use as often
const LAYOUT = /\b(buttons?|columns?|narrow (?:\w+ )?(?:windows?|rows?|lists?|screens?|widths?|views?)|on (?:a |the |your )?phones?|sidebar|tooltips?|scroll\w*|drag\w*|pills?|fonts?|margins?|padding|align\w*|animat\w*)\b/g;
const PRODUCTS = { codex: "Codex", codexcat: "Codex", claude: "Claude", claudetui: "Claude", "claude-desktop": "Claude", "claude bridge": "Claude", hermes: "Hermes", goose: "Goose", crush: "Crush", gemini: "Gemini", opencode: "OpenCode", copilot: "Copilot", antigravity: "Antigravity", kimi: "Kimi", zhipu: "Zhipu", minimax: "MiniMax" };
export function role(lines) {
  const score = new Map(), add = (k, n) => score.set(k, (score.get(k) || 0) + n);
  const made = new Map();
  for (const l of lines) {
    const t = String((l && l.t) || "").toLowerCase();
    const m = /^([a-z][\w .+/-]{0,24}):\s/.exec(t);
    const own = m && ROLES.find(([, p]) => p.test(m[1]));
    if (own) {
      const body = t.slice(m[0].length), n = (w) => (body.match(w) || []).length;
      if (own[0] !== "interface" && n(LAYOUT) > n(own[2])) { add("interface", 1); continue; }
      add(own[0], 1);
      const p = PRODUCTS[m[1].trim()];
      if (p && (own[0] === "agents" || own[0] === "providers")) made.set(`${own[0]}/${p}`, (made.get(`${own[0]}/${p}`) || 0) + 1);
      continue;
    }
    const body = m ? t.slice(m[0].length) : t;
    const read = ROLES.map(([k, , w]) => [k, (body.match(w) || []).length]);
    const top = Math.max(...read.map(([, n]) => n));
    if (!top) continue;
    const best = read.filter(([, n]) => n === top);
    for (const [k] of best) add(k, 1 / best.length);
  }
  const at = (k) => ROLES.findIndex((r) => r[0] === k);
  const ranked = [...score].sort((a, b) => b[1] - a[1] || at(a[0]) - at(b[0]));
  if (!ranked.length) return { role: "builder" };
  if (lines.length >= 5 && ranked.length >= 4 && ranked[0][1] < lines.length * 0.4) return { role: "polymath" };
  const [k, n] = ranked[0];
  const of = [...made].filter(([key, c]) => key.startsWith(k + "/") && c >= n / 2).sort((a, b) => b[1] - a[1])[0];
  return of ? { role: k, focus: of[0].slice(k.length + 1) } : { role: k };
}

// Each person's contributor card (cards.js serves it at /c/<id>): who they
// are, their number among everyone in the order they were first credited
// (a release's time; one with no time known goes after those with one,
// and within a release by name), when that was, and every line they are
// credited with, newest release first as on the wall.
export function cards(people, times, plugins = {}) {
  const ids = anchors(people);
  const timeOf = timer(times);
  const first = people.map((p) => {
    let best = null;
    for (const r of p.releases || []) {
      const t = timeOf(r.v);
      if (Number.isFinite(t) && (!best || t < best.t)) best = { v: r.v, t };
    }
    const last = (p.releases || []).at(-1);
    return best || (last ? { v: last.v, t: null } : null);
  });
  const order = people.map((_, i) => i).sort((a, b) => {
    const x = first[a] && first[a].t, y = first[b] && first[b].t;
    if (Number.isFinite(x) !== Number.isFinite(y)) return Number.isFinite(x) ? -1 : 1;
    if (Number.isFinite(x) && x !== y) return x - y;
    const n = lower(people[a].name), m = lower(people[b].name);
    return n < m ? -1 : n > m ? 1 : ids[a] < ids[b] ? -1 : 1;
  });
  const no = new Array(people.length);
  order.forEach((i, k) => { no[i] = k + 1; });
  return people.map((p, i) => {
    const out = { id: ids[i], name: p.name, no: no[i], of: people.length, n: (p.releases || []).length };
    if (p.github) out.github = p.github;
    if (p.x) out.x = p.x;
    const pic = avatar(p, 400);
    if (pic) out.pic = pic;
    if (first[i]) out.since = { v: mark(first[i].v, plugins).text, ...(Number.isFinite(first[i].t) ? { t: first[i].t } : {}) };
    out.lines = (p.releases || []).flatMap((r) => { const k = mark(r.v, plugins); return r.what.map((t) => ({ v: k.text, href: k.href, t })); });
    Object.assign(out, role(out.lines));
    return out;
  });
}

// The deck (/cards, public/deck.js): every card, numbered order, with no
// more than its two sides draw: the first four lines of its back and how
// many it has in all (count), its title in each language the site has
// (t: en, zh, ja), and its picture at the size a card in the hand shows.
export const DECK_LANGS = ["en", "zh", "ja"];
export function deck(list) {
  return list.slice().sort((a, b) => a.no - b.no).map((c) => {
    const o = { id: c.id, name: c.name, no: c.no, n: c.n };
    if (c.github) o.github = c.github;
    else if (c.x) o.x = c.x;
    if (c.pic) o.pic = c.pic.replace(/\?s=\d+$/, "?s=160").replace(/_400x400(?=\.\w+$|$)/, "_bigger");
    if (c.since) o.since = c.since;
    o.lines = c.lines.slice(0, 4).map((l) => ({ v: l.v, t: l.t }));
    if (c.lines.length > 4) o.count = c.lines.length;
    o.t = DECK_LANGS.map((l) => titleOf(c, l));
    return o;
  });
}

// The replay above the table: when each person was credited, by release.
// people: contributors.json's; tags: [{ v, t }] with t in Unix seconds, one
// for each magpie release. A plugin's release isn't one of them: times
// (release → Unix seconds) places it at the first magpie release at or after
// its publish, the last one when none is, and a release with no time is left
// out.
// Gives { t0, v: versions oldest first, t: each one's minutes after t0,
// p: [[name, picture URL, row id]] in people's order, e: [[version index, person
// index, …]] for the versions that credit someone }.
export function replay(people, tags, times) {
  const seen = new Set();
  const list = [...tags].filter((g) => g && g.v && Number.isFinite(g.t) && !seen.has(g.v) && seen.add(g.v))
    .sort((a, b) => a.t - b.t || (newer(a.v, b.v) ? 1 : newer(b.v, a.v) ? -1 : 0));
  const t0 = list.length ? list[0].t : 0;
  const at = new Map(list.map((g, i) => [g.v, i]));
  const ids = anchors(people);
  const timeOf = timer(times);
  // the first release at or after t
  const after = (t) => {
    if (!list.length || !Number.isFinite(t)) return null;
    let lo = 0, hi = list.length - 1;
    if (t > list[hi].t) return hi;
    while (lo < hi) { const mid = (lo + hi) >> 1; if (list[mid].t >= t) hi = mid; else lo = mid + 1; }
    return lo;
  };
  const by = new Map();
  people.forEach((p, i) => {
    const mine = new Set();
    for (const r of p.releases || []) {
      const vi = at.has(r.v) ? at.get(r.v) : pluginRelease(r.v) ? after(timeOf(r.v)) : null;
      if (vi == null || mine.has(vi)) continue;
      mine.add(vi);
      if (!by.has(vi)) by.set(vi, []);
      by.get(vi).push(i);
    }
  });
  return {
    t0,
    v: list.map((g) => g.v),
    t: list.map((g) => Math.round((g.t - t0) / 60)),
    p: people.map((p, i) => [p.name, avatar(p, 96), ids[i]]),
    e: [...by.entries()].sort((a, b) => a[0] - b[0]).map(([vi, ps]) => [vi, ...ps]),
  };
}
