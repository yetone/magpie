// usemagpie.ai. Releases live on GitHub (yetone/magpie-releases); this
// worker turns the newest one into the update feed the app reads and into
// download links that never go stale, and serves their files from R2,
// copied there from GitHub (files.js).
//
//   /api/latest            {version, notes, url, published, assets: {name: {url, api, size, sha256}}}
//   /api/latest?channel=stable
//                          the same for Settings' Stable channel: a release a
//                          week, an urgent one at once ("The Stable channel"
//                          below), with channel and urgent; 503 while unknown
//   /api/latest?channel=daily
//                          the same for the Daily channel: the newest release
//                          with a green CI run and all its files, picked once
//                          a day at 20:00 UTC ("The Daily channel" below)
//   /api/notes?after=&upto=&limit=&tables=&areas= {releases: [{version, notes, url, published}]}, newest
//                          first: what changed since the version an app last ran;
//                          tables as bullets for an app from before it drew them
//                          (TABLES_FROM), unless it says tables=1; area headings
//                          (### Routing, notes.mjs) taken out unless it says areas=1
//                          Both take ?lang=zh for the notes in Chinese, where a
//                          release has them (below its <!-- lang:zh --> marker);
//                          any other lang, or none, is the English alone.
//   /api/partners          {partners: [...]}: the add sheet's and the Plugins
//                          page's Partners (partners.js),
//                          their website and key links through /go
//   /api/scores            how capable each model is, for magpie's Dynamic
//                          groups (scores.mjs): made from Arena's boards once
//                          a day; 503 until the first one is
//   /go/<id>/keys[/<region>], /go/<id>/site[/<region>]
//                          a partner's key page or website, counted
//   /go/<id>/home, /go/<id>/readme
//                          a sponsor's link from the home page or the
//                          READMEs (sponsors.js), counted
//   /api/icon?url=<https URL>
//                          a picture a plugin, market or import link names,
//                          fetched here so its host sees Cloudflare, not the
//                          user (the app fetches every remote icon this way)
//   /docs/contributors, /docs/zh/contributors, /docs/ja/contributors
//                          the contributors page, its table put in from
//                          public/contributors/<lang>.html (credits-cli.mjs
//                          wall, at each deploy)
//   /c/<id>                a contributor's card (cards.js), from
//                          public/contributors/c/<id>.json
//   /cards                 every card at once, a deck in WebGL (cards.js
//                          deckPage, public/deck.js)
//   /c/<id>/og.jpg         its link preview's picture, drawn by headless
//                          Chrome (BROWSER) and kept in R2 (CARDS)
//   /download              the Apple Silicon dmg
//   /download/mac-arm64    the same;  /download/mac-intel  the Intel dmg
//   /download/windows      the Windows app (x64);  /download/windows-arm64
//   /download/linux        the Linux app (x86-64); /download/linux-arm64
//   /download/<file>       any file of the newest release, by name
//   /download/stable, /download/stable/<platform or file>
//                          the same from the Stable channel's release
//   /download/daily, /download/daily/<platform or file>
//                          the same from the Daily channel's release
//   /files/<tag>/<file>    a release's file from R2 (files.js), the feed's
//                          url and /download's for the files R2 holds;
//                          GitHub's own address for any it doesn't
//   /dl/<tag>/<file>       a release's file through GitHub's API, the feed's
//                          url while github.com's download address fails
//   /r/...                 the pages' PostHog snippet, passed on to PostHog
//                          (relay, below) so a blocker that knows its host
//                          doesn't drop the count
//   /docs, /docs/zh, /docs/ja  the getting-started guide: /docs/start, /docs/<lang>/start
//   /zh/, /zh-tw/, /ja/, /de/  the home page in Chinese (Simplified and
//                          Traditional), Japanese, German (i18n.js);
//                          / sends a browser that prefers one of them there,
//                          until a language is picked on the page (the lang
//                          cookie). /zh-tw/'s docs links go to the Chinese
//                          docs, /de/'s to English.
//   /api/shares, /api/shares/<id>
//                          shared artifacts: sharing a page, updating and
//                          taking one down (shares.js). The pages are at
//                          magpieusercontent.com/a/<id>, which answers these
//                          too and nothing else; a.magpieusercontent.com
//                          serves their files. /a/<id> here goes there.
//   /g/<id>, /groups, /api/groups, /api/groups/<id>, /api/groups/report,
//   /api/groups/like       shared routing groups: a group's page and the
//                          gallery, and sharing, listing, counting and
//                          liking them (groups.js)
//   /r/<id>, /i/<id>, /rules, /instructions, /api/library/<kind>,
//   /api/library/<kind>/<id>, /api/library/report, /api/library/like
//                          shared rules and instructions: an item's page and
//                          the markets, and sharing, listing, counting and
//                          liking them (libshares.js); /r/<id> is a rule's
//                          page only for a 12-letter id, so the PostHog
//                          relay's /r/ paths below are not reached
//   /p/<spec>, /plugin?name=<spec>
//                          shared plugin landing page (pluginpage.js): opens
//                          magpie://plugin?name=<spec> automatically and shows
//                          the plugin's details with Open in magpie / Download
//
// Everything else is the static site in public/.

import { LANGS } from "./i18n.js";
import { PARTNERS } from "./partners.js";
import { SPONSORS } from "./sponsors.js";
import { serve as serveFile, held, onR2, mirror, githubFile } from "./files.js";
import { handle as pluginStats, prune as prunePlugins } from "./pluginstats.js";
import { page as pluginPage } from "./pluginpage.js";
import { ICON_MAX, imageType, pictureHeaders } from "./picture.js";
import { api as shareAPI, page as sharePage, content as shareContent, oembed as shareOEmbed, prune as pruneShares, moved as shareMoved, PAGES as SHARE_PAGES, CONTENT as SHARE_HOST } from "./shares.js";
import { api as groupAPI, page as groupPage, prune as pruneGroups } from "./groups.js";
import { api as libraryAPI, page as libraryPage, prune as pruneLibrary } from "./libshares.js";
import { api as liveAPI, ShareLive } from "./live.js";
import { page as cardPage, ogImage as cardPicture, deckPage } from "./cards.js";
import { withoutAreas } from "./notes.mjs";
import { keep as keepScores, table as scoreTable } from "./scores.mjs";

// each shared page's data and room (live.js)
export { ShareLive };

const REPO = "yetone/magpie-releases";
const SITE = "https://usemagpie.ai";
const TTL = 300; // seconds the newest release is remembered

const SHORT = {
  "mac-arm64": "magpie-darwin-arm64.dmg",
  "mac-intel": "magpie-darwin-amd64.dmg",
  "mac-amd64": "magpie-darwin-amd64.dmg",
  windows: "magpie-windows-amd64.exe",
  "windows-amd64": "magpie-windows-amd64.exe",
  "windows-arm64": "magpie-windows-arm64.exe",
  linux: "magpie-linux-amd64",
  "linux-amd64": "magpie-linux-amd64",
  "linux-arm64": "magpie-linux-arm64",
};

// The bare docs paths open the getting-started guide.
const DOCS = { "/docs": "/docs/start", "/docs/zh": "/docs/zh/start", "/docs/ja": "/docs/ja/start" };
// pages that moved, from the old path (no .html) to the new one: the MCP
// hub was renamed the MCP router
const MOVED = { "/docs/mcp-hub": "/docs/mcp-router", "/docs/zh/mcp-hub": "/docs/zh/mcp-router", "/docs/ja/mcp-hub": "/docs/ja/mcp-router" };
// the languages the docs are written in besides English
const DOC_LANGS = ["zh", "ja"];

// shares answers a shared page and what it and its magpie ask, or null for
// another path
async function shares(req, env, ctx, url) {
  if (url.pathname === "/api/oembed") return shareOEmbed(req, env);
  if (url.pathname.startsWith("/api/visitors") || url.pathname.startsWith("/api/shares/")) {
    const got = await liveAPI(req, env, ctx);
    if (got) return got;
  }
  // a path neither knows (a malformed id, an unknown call) is a 404,
  // not a Worker exception
  if (url.pathname === "/api/shares" || url.pathname.startsWith("/api/shares/"))
    return (await shareAPI(req, env, ctx)) || Response.json({ error: "no such call" }, { status: 404 });
  return url.pathname.startsWith("/a/") ? sharePage(req, env) : null;
}

export default {
  async fetch(req, env, ctx) {
    const url = new URL(req.url);
    const gone = shareMoved(req);
    if (gone) return gone;
    // shared artifacts' files have a host that serves nothing else, and
    // their pages a domain with none of the site's own on it
    if (url.hostname === SHARE_HOST) return shareContent(req, env);
    if (url.hostname === new URL(SHARE_PAGES).hostname) {
      if (url.pathname === "/") return Response.redirect(SITE, 302);
      return (await shares(req, env, ctx, url)) || new Response("not found\n", { status: 404 });
    }
    if (url.hostname.startsWith("www.")) {
      url.hostname = url.hostname.slice(4);
      return Response.redirect(url.toString(), 301);
    }
    const share = await shares(req, env, ctx, url);
    if (share) return share;
    if (url.pathname === "/api/groups" || url.pathname.startsWith("/api/groups/")) return groupAPI(req, env, ctx);
    if (url.pathname.startsWith("/g/") || url.pathname === "/groups" || url.pathname === "/groups/") {
      const got = await groupPage(req, env);
      if (got) return got;
    }
    if (url.pathname === "/api/library" || url.pathname.startsWith("/api/library/")) return libraryAPI(req, env, ctx);
    if (/^\/(r|i)\/[a-z2-7]{12}\/?$/.test(url.pathname) || /^\/(rules|instructions)\/?$/.test(url.pathname)) {
      const got = await libraryPage(req, env);
      if (got) return got;
    }
    if (url.pathname === "/cards" || url.pathname === "/cards/") {
      const got = await deckPage(req);
      if (got) return got;
    }
    if (url.pathname.startsWith("/c/")) {
      const got = (await cardPicture(req, env, ctx)) || (await cardPage(req, env, ctx));
      if (got) return got;
    }
    if (url.pathname === "/p" || url.pathname.startsWith("/p/") || url.pathname === "/plugin" || url.pathname === "/plugin/") {
      const got = await pluginPage(req, env, ctx, { tagged: () => taggedData(ctx).then((r) => r?.data || null) });
      if (got) return got;
    }
    if (url.pathname === "/api/plugins/tagged") return taggedPlugins(ctx);
    if (url.pathname === "/api/plugins/readme") return pluginReadme(ctx, url.searchParams.get("name"));
    if (url.pathname.startsWith("/api/plugins/")) {
      const got = await pluginStats(req, env, ctx);
      if (got) return got;
    }
    if (url.pathname === "/api/latest") {
      const lang = url.searchParams.get("lang");
      // Settings' Stable and Daily channels; any other channel, or none,
      // is every version as it comes out
      const ch = url.searchParams.get("channel");
      const found = CHANNELS[ch] ? await CHANNELS[ch](ctx, env, Date.now()) : await latest(ctx, env);
      if (!found) return json({ error: CHANNELS[ch] ? `the ${ch} version isn't known yet` : "no release yet" }, 503, NO_STORE);
      const got = await forMac(ctx, env, found, url.searchParams.get("older"), req.headers.get("User-Agent"));
      if (!got) return json({ error: "the version for an older macOS couldn't be read" }, 503, NO_STORE);
      // who asks decides which release it is, so nothing between keeps one
      // for the other
      return json({ ...(await fromR2(ctx, env, got.rel)), notes: inLang(got.rel.notes, lang) }, 200, { ...cacheFor(got), Vary: "User-Agent" });
    }
    if (url.pathname === "/api/partners") {
      const now = Date.now();
      if (PARTNERS.some((p) => live(p, now)) && Math.random() < 1 / FETCH_SAMPLE)
        ctx.waitUntil(capture("magpie partners fetch", { weight: FETCH_SAMPLE, country: country(req) }));
      return json({ partners: served(PARTNERS, now) }, 200, { "Cache-Control": "public, max-age=600" });
    }
    if (url.pathname === "/api/scores") {
      const got = await scoreTable(env);
      if (!got) return json({ error: "no model scores yet" }, 503, NO_STORE);
      return json(got, 200, { "Cache-Control": "public, max-age=3600" });
    }
    if (url.pathname.startsWith("/go/")) {
      let id, what, region, to, counted;
      try {
        [, , id, what, region] = url.pathname.split("/").map(decodeURIComponent);
        if ((to = goTarget(PARTNERS, id, what, region))) counted = ["magpie partner go", { id, what, region: region || "", slot: PARTNERS.find((p) => p.id === id).plugin ? "plugins" : "providers" }];
        else if (region === undefined && (to = sponsorTarget(SPONSORS, id, what))) counted = ["magpie sponsor go", { id, where: what }];
      } catch {}
      if (!to) return new Response("not found\n", { status: 404 });
      if (req.method === "GET") ctx.waitUntil(capture(counted[0], { ...counted[1], country: country(req) }));
      return new Response(null, { status: 302, headers: { Location: to, "Cache-Control": "no-store" } });
    }
    if (url.pathname === "/api/notes") {
      const got = await releases(ctx, env);
      if (!got) return json({ error: "no releases" }, 503, NO_STORE);
      const after = url.searchParams.get("after"), upto = url.searchParams.get("upto");
      const lang = url.searchParams.get("lang");
      // limit: the newest that many alone (Settings' "this version and the
      // 10 before it", Linka), so an app asking for 11 isn't sent 100
      const limit = parseInt(url.searchParams.get("limit"), 10);
      const within = (r) => (!after || newer(r.version, after)) && (!upto || !newer(r.version, upto));
      let pick = got.list.filter(within);
      // the hundred newest are a day of releases: a range reaching further
      // back (a Stable app's week, an app long unopened) is read on from
      // the ledger
      const oldest = got.list.at(-1);
      const short = after ? !oldest || newer(oldest.version, after) : limit > 0 ? pick.length < limit : !pick.some((r) => r.version === upto);
      if (short && upto) pick = [...pick, ...(await fromLedger(env, oldest && oldest.version, after, upto, limit > 0 ? limit - pick.length : LEDGER_MOST))];
      // an app from before tables gets each table's rows as bullets, and
      // one that doesn't say areas=1 each entry under its kind with no
      // area heading (notes.mjs withoutAreas)
      const tables = drawsTables(after, upto, url.searchParams.has("tables")), areas = url.searchParams.has("areas");
      const told = (md) => (areas ? md : withoutAreas(md));
      pick = pick.slice(0, limit > 0 ? limit : undefined).map((r) => ({ ...r, notes: told(tables ? inLang(r.notes, lang) : tablesAsLines(inLang(r.notes, lang))) }));
      return json({ releases: pick }, 200, cacheFor(got));
    }
    if (url.pathname === "/api/icon") return icon(url.searchParams.get("url"));
    const file = url.pathname.match(/^\/files\/(v[0-9][0-9A-Za-z.+-]*)\/([0-9A-Za-z._+-]+)$/);
    if (file) return serveFile(req, env, REPO, file[1], file[2]);
    const dl = url.pathname.match(/^\/dl\/(v[0-9][0-9A-Za-z.+-]*)\/([0-9A-Za-z._+-]+)$/);
    if (dl) return detour(ctx, env, dl[1], dl[2]);
    if (url.pathname.startsWith(RELAY)) return relay(req, url);
    if (url.pathname === "/download" || url.pathname.startsWith("/download/")) {
      // /download/stable/... and /download/daily/...: the same from that
      // channel's release (the home page's Stable choice, fishmagic80 on X)
      const parts = url.pathname.split("/");
      const ch = CHANNELS[parts[2]] ? parts[2] : "";
      const want = parts[ch ? 3 : 2] || "mac-arm64";
      const got = ch ? await CHANNELS[ch](ctx, env, Date.now()).catch(() => null) : await latest(ctx, env);
      const rel = got && (await fromR2(ctx, env, got.rel));
      const asset = rel && rel.assets && rel.assets[SHORT[want] || want];
      if (!asset) return new Response(ch && !got ? `the ${ch} version isn't known yet\n` : "not found\n", { status: ch && !got ? 503 : 404, headers: NO_STORE });
      if (req.method === "GET") ctx.waitUntil(capture("magpie site download", { link: ch ? ch + "/" + want : want, file: SHORT[want] || want, client: client(req), country: country(req) }));
      return new Response(null, { status: 302, headers: { Location: asset.url, ...NO_STORE } });
    }
    // crawlers and old browsers ask for /favicon.ico whatever the page links
    if (url.pathname === "/favicon.ico") return Response.redirect(new URL("/favicon.png", url).toString(), 301);
    const guide = DOCS[url.pathname.replace(/\/+$/, "")];
    if (guide) return Response.redirect(new URL(guide, url).toString(), 302);
    const moved = MOVED[url.pathname.replace(/(\.html)?\/*$/, "")];
    if (moved) return Response.redirect(new URL(moved + url.search, url).toString(), 301);
    // an English docs page, to a browser whose language has its own: as /
    // does, until a language is picked
    const doc = url.pathname.match(/^\/docs\/([a-z-]+)(\.html)?$/);
    if (doc && !DOC_LANGS.includes(doc[1]) && (req.method === "GET" || req.method === "HEAD")) {
      const lang = LANGS[preferred(req)]?.docs;
      const vary = { Vary: "Accept-Language, Cookie", "Cache-Control": "no-cache" };
      const there = `/docs/${lang}/${doc[1]}`;
      // a page not written in that language yet stays English
      if (DOC_LANGS.includes(lang) && (await env.ASSETS.fetch(new Request(new URL(there, url), { method: "HEAD" }))).ok)
        return new Response(null, { status: 302, headers: { Location: there + url.search, ...vary } });
      const res = beacon(await withWall(await env.ASSETS.fetch(req), env, url));
      const out = new Response(res.body, res);
      out.headers.append("Vary", "Accept-Language, Cookie");
      out.headers.set("Cache-Control", "no-cache");
      return out;
    }
    const home = url.pathname.match(/^\/([a-z]{2}(?:-[a-z]{2})?)(\/(index\.html)?)?$/i);
    if (home && LANGS[home[1].toLowerCase()]) {
      const lang = home[1].toLowerCase();
      if (!home[2] || lang !== home[1]) return Response.redirect(new URL(`/${lang}/`, url).toString(), 301);
      // the English page, fetched afresh: its ETag would also stand for an
      // older dictionary
      const res = await env.ASSETS.fetch(new Request(new URL("/", url), { method: req.method }));
      return beacon(translate(res, lang));
    }
    if (url.pathname === "/" && (req.method === "GET" || req.method === "HEAD")) {
      const lang = preferred(req);
      const vary = { Vary: "Accept-Language, Cookie", "Cache-Control": "no-cache" };
      if (lang !== "en") return new Response(null, { status: 302, headers: { Location: `/${lang}/`, ...vary } });
      const res = beacon(await env.ASSETS.fetch(req));
      const out = new Response(res.body, res);
      out.headers.append("Vary", "Accept-Language, Cookie");
      return out;
    }
    if (url.pathname === "/install.sh" && req.method === "GET")
      ctx.waitUntil(capture("magpie site install script", { client: client(req), country: country(req) }));
    return beacon(await withWall(await env.ASSETS.fetch(req), env, url));
  },
  // the crons (wrangler.jsonc's triggers): every quarter hour the ledger
  // the Stable channel is chosen from, then the day's Daily pick, the
  // day's model scores, and
  // Discover's, shared groups' and the library's old counts pruned; every
  // five minutes the newest, the Stable and the Daily release's files into
  // R2
  async scheduled(event, env, ctx) {
    if (event.cron === MIRROR_CRON) ctx.waitUntil(keepFiles(ctx, env));
    else {
      ctx.waitUntil(keepLedger(env, Date.now()).catch((e) => console.log("ledger", String(e))).then(() => keepDaily(env, Date.now())));
      ctx.waitUntil(keepScores(env, Date.now()).catch((e) => console.log("scores", String(e))));
      ctx.waitUntil(prunePlugins(env));
      ctx.waitUntil(pruneShares(env).catch((e) => console.log("shares", String(e))));
      ctx.waitUntil(pruneGroups(env).catch((e) => console.log("groups", String(e))));
      ctx.waitUntil(pruneLibrary(env).catch((e) => console.log("library", String(e))));
    }
  },
};

// A partner's reach and clicks are counted here, not in the app: the app's
// own counts (provider.CountPartner) go only from users who let the stats
// go, and these are what the server sees anyway. /api/partners hands out
// each partner's website and key page as a /go link, which counts the
// click (event "magpie partner go") and sends the browser on. Each app
// fetches the list every six hours, so the fetches tell how many apps a
// partner can be seen in: one in FETCH_SAMPLE is sent, as "magpie partners
// fetch" with weight FETCH_SAMPLE (sum it), and only while someone is
// listed. No id, address or account goes: a country, at most.
const FETCH_SAMPLE = 10;
const GO = "https://usemagpie.ai/go/";
const POSTHOG = "https://us.i.posthog.com/i/v0/e/";
// the Magpie project's PostHog key, as the app's (internal/stats): it can
// send events and read nothing
const POSTHOG_KEY = "phc_nyDyYyrUTRGvNq5U7FBesCyM2j4GdKeqGp8ko7DBerTC";

// live reports whether a partner's term includes now.
function live(p, now) {
  return (!p.from || Date.parse(p.from) <= now) && (!p.until || now < Date.parse(p.until));
}

// served is the list the app gets: those whose term hasn't ended (an
// ended one stays in partners.js, so the /go links of providers added from
// it keep working), with their website and key page as /go links. A
// website's own host goes beside it as siteHost, for the editor's link to
// read (www.kimi.com, not usemagpie.ai).
export function served(list, now) {
  const go = (p, what, r) => GO + [p.id, what, r && r.id].filter(Boolean).map(encodeURIComponent).join("/");
  const host = (u) => { try { return new URL(u).host; } catch { return ""; } };
  const linked = (o, p, r) => ({ ...o, ...(o.website && { website: go(p, "site", r), siteHost: host(o.website) }), ...(o.keysUrl && { keysUrl: go(p, "keys", r) }) });
  return list
    .filter((p) => !p.until || now < Date.parse(p.until))
    .map((p) => ({ ...linked(p, p), ...(p.regions && { regions: p.regions.map((r) => linked(r, p, r)) }) }));
}

// goTarget is where a /go link sends the browser: the partner's own key
// page or website, the region's where it has one. Only partners.js's own
// addresses, never one the link names. It says it came from magpie, as
// ref=magpie, unless the address names a ref of its own (a referral code).
export function goTarget(list, id, what, region) {
  const p = list.find((x) => x.id === id);
  const field = what === "keys" ? "keysUrl" : what === "site" ? "website" : "";
  if (!p || !field) return "";
  if (!region) return fromMagpie(p[field] || "");
  const r = (p.regions || []).find((x) => x.id === region);
  return r ? fromMagpie(r[field] || p[field] || "") : "";
}

// sponsorTarget is where a sponsor's /go link sends the browser: the link
// sponsors.js has for that place, as it is (its own ref is how the sponsor
// counts us).
export function sponsorTarget(list, id, where) {
  const s = list.find((x) => x.id === id);
  if (!s || (where !== "home" && where !== "readme")) return "";
  return s[where] || "";
}

function fromMagpie(to) {
  if (!to) return "";
  try {
    const u = new URL(to);
    if (!u.searchParams.has("ref")) u.searchParams.set("ref", "magpie");
    return u.toString();
  } catch {
    return to;
  }
}

// client says whether a browser asked, or a command (curl, wget, a script).
function client(req) {
  return /^Mozilla\//.test(req.headers.get("User-Agent") || "") ? "browser" : "command";
}

function country(req) {
  return (req.cf && req.cf.country) || "";
}

// capture sends one event to PostHog, under an id of its own: a count, not
// a person.
async function capture(event, props) {
  try {
    await fetch(POSTHOG, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ api_key: POSTHOG_KEY, event, distinct_id: crypto.randomUUID(), properties: { ...props, $process_person_profile: false } }),
    });
  } catch {}
}

// preferred is the home page's language for this browser: the one picked on
// the page (the lang cookie), else the first of its Accept-Language that the
// site has, else English. Chinese written in Traditional characters (zh-TW,
// zh-HK, zh-MO, zh-Hant) is zh-tw.
export function preferred(req) {
  const picked = (req.headers.get("Cookie") || "").match(/(?:^|;\s*)lang=([a-z]{2}(?:-[a-z]{2})?)/i);
  if (picked) return LANGS[picked[1].toLowerCase()] ? picked[1].toLowerCase() : "en";
  const wants = (req.headers.get("Accept-Language") || "")
    .split(",")
    .map((p, i) => {
      const [tag, ...rest] = p.trim().toLowerCase().split(";");
      const q = rest.map((x) => x.trim()).find((x) => x.startsWith("q="));
      return { lang: /^zh-(tw|hk|mo|hant)\b/.test(tag) ? "zh-tw" : tag.split("-")[0], q: q ? parseFloat(q.slice(2)) || 0 : 1, i };
    })
    .filter((w) => w.lang && w.q > 0)
    .sort((a, b) => b.q - a.q || a.i - b.i);
  for (const w of wants) {
    if (w.lang === "en") return "en";
    if (LANGS[w.lang]) return w.lang;
  }
  return "en";
}

// translate puts a language's strings into the English home page: the
// inner HTML of each data-i18n element, the attributes data-i18n-attr names,
// <html lang>, and links to the docs and home made the language's own.
function translate(res, lang) {
  const { dict, html, docs } = LANGS[lang];
  const out = new Response(res.body, res);
  out.headers.delete("ETag");
  const rw = new HTMLRewriter()
    .on("html", { element: (el) => el.setAttribute("lang", html) })
    .on("[data-i18n]", {
      element: (el) => {
        const v = dict[el.getAttribute("data-i18n")];
        if (v != null) el.setInnerContent(v, { html: true });
      },
    })
    .on("[data-i18n-attr]", {
      element: (el) => {
        for (const pair of el.getAttribute("data-i18n-attr").split(",")) {
          const [attr, key] = pair.split(":");
          if (dict[key] != null) el.setAttribute(attr, dict[key]);
        }
      },
    })
    .on("a.brand", { element: (el) => el.setAttribute("href", `/${lang}/`) });
  // the docs in the language where there are any, else the English ones
  if (docs)
    rw.on('a[href^="/docs/"]', {
      element: (el) => {
        const href = el.getAttribute("href");
        if (!href.startsWith(`/docs/${docs}/`)) el.setAttribute("href", `/docs/${docs}/` + href.slice(6));
      },
    });
  return rw.transform(out);
}

// relay passes a request of the pages' PostHog snippet (under RELAY) on to
// PostHog: the library and its config from the assets host, the rest from
// the ingestion host. The visitor's address goes as X-Forwarded-For, which
// PostHog reads for the country, and the site's cookies stay here.
const RELAY = "/r/";
export async function relay(req, url) {
  const path = url.pathname.slice(RELAY.length - 1);
  const host = /^\/(static|array)\//.test(path) ? "us-assets.i.posthog.com" : "us.i.posthog.com";
  const headers = new Headers(req.headers);
  for (const h of ["Cookie", "Host"]) headers.delete(h);
  const ip = req.headers.get("CF-Connecting-IP");
  if (ip) headers.set("X-Forwarded-For", ip);
  const body = req.method === "GET" || req.method === "HEAD" ? null : req.body;
  try {
    return await fetch(`https://${host}${path}${url.search}`, { method: req.method, headers, body, redirect: "manual" });
  } catch {
    return new Response("", { status: 502 });
  }
}

// beacon adds PostHog's Web Analytics to a page; every page passes through
// this one. Cloudflare Web Analytics is not added here: Cloudflare injects
// its own beacon into worker responses now, and that one reports to this
// site's /cdn-cgi/rum. A second, manual beacon loaded first and won, and
// reported to cloudflareinsights.com, which answers 404 for this site's
// token, so Web Analytics counted no visits at all. PostHog's requests go through RELAY
// on this site. PostHog keeps its visitor id in
// localStorage, never a cookie: these pages vary on Cookie (the lang
// cookie), and a per-visitor cookie would ride on every request. It isn't
// cookieless, since cookieless drops the address before GeoIP and the
// country with it. It sends page views and leaves, clicks (autocapture,
// for heatmaps, dead clicks too), Web Vitals and network timings, uncaught
// errors, and a session recording with every input masked and every
// [data-no-record] element left out (the contributors table's ~47,000
// elements and the replay's canvas, which would otherwise be copied whole
// at load and again at every change, at a cost a visitor feels), and which of
// the home page's sponsor cards came on screen (index.html); the recording
// and the rest of the project's settings come from its remote config, so
// flags aren't turned off. Nothing is loaded under Do Not Track or Global
// Privacy Control. Its project is the daily count's.
// PostHog reports a page's address with what follows its #, the addresses of
// the links clicked and what the page shows, so a page whose address or text
// can hold a key says data-no-analytics on its body and gets none of it:
// /import, whose # carries a provider's key, and the docs page that builds
// those links. Elsewhere the # is left out of every address
// (disable_capture_url_hashes), those a browser kept from before included.
const WEB_ANALYTICS = `<script>if(!(navigator.doNotTrack=="1"||window.doNotTrack=="1"||navigator.globalPrivacyControl)){!function(t,e){var o,n,p,r;e.__SV||(window.posthog&&window.posthog.__loaded)||(window.posthog=e,e._i=[],e.init=function(i,s,a){function g(t,e){var o=e.split(".");2==o.length&&(t=t[o[0]],e=o[1]),t[e]=function(){t.push([e].concat(Array.prototype.slice.call(arguments,0)))}}(p=t.createElement("script")).type="text/javascript",p.crossOrigin="anonymous",p.async=!0,p.src=s.api_host.replace(".i.posthog.com","-assets.i.posthog.com")+"/static/array.js",(r=t.getElementsByTagName("script")[0]).parentNode.insertBefore(p,r);var u=e;for(void 0!==a?u=e[a]=[]:a="posthog",u.people=u.people||[],u.toString=function(t){var e="posthog";return"posthog"!==a&&(e+="."+a),t||(e+=" (stub)"),e},u.people.toString=function(){return u.toString(1)+" (stub)"},o="capture register unregister opt_out_capturing opt_in_capturing has_opted_out_capturing set_config".split(" "),n=0;n<o.length;n++)g(u,o[n]);e._i.push([i,s,a])},e.__SV=1)}(document,window.posthog||[]);posthog.init("${POSTHOG_KEY}",{api_host:location.origin+"/r",ui_host:"https://us.posthog.com",persistence:"localStorage",person_profiles:"identified_only",capture_pageview:true,capture_pageleave:true,autocapture:true,enable_heatmaps:true,capture_dead_clicks:true,capture_exceptions:true,capture_performance:{web_vitals:true,network_timing:true},session_recording:{maskAllInputs:true,blockSelector:"[data-no-record]"},disable_surveys:true,disable_capture_url_hashes:true,respect_dnt:true})}</script>`;
const BEACON = WEB_ANALYTICS;

// The contributors page: its #wall gets the lean head table credits-cli.mjs
// rendered for that language at deploy (upgraded by wall.js with
// /contributors/wall.json into a virtualized window). ?all=1 (or a deploy
// that only has the full fragment) serves the complete static table.
const WALL_PAGE = /^\/docs\/(?:(zh|ja)\/)?contributors(?:\.html)?$/;
export async function withWall(res, env, url) {
  const m = url.pathname.match(WALL_PAGE);
  if (!m || !res.ok || !(res.headers.get("Content-Type") || "").startsWith("text/html")) return res;
  const lang = m[1] || "en";
  const wantAll = url.searchParams.get("all") === "1";
  const tryPaths = wantAll ? [`/contributors/${lang}.html`] : [`/contributors/${lang}-head.html`, `/contributors/${lang}.html`];
  let table = "";
  for (const p of tryPaths) {
    try {
      const got = await env.ASSETS.fetch(new Request(new URL(p, url)));
      if (got.ok) {
        const text = await got.text();
        if (text.includes("<table")) { table = text; break; }
      }
    } catch {}
  }
  if (!table) return res;
  return new HTMLRewriter().on("#wall", { element: (el) => el.setInnerContent(table, { html: true }) }).transform(res);
}

function beacon(res) {
  if (!(res.headers.get("Content-Type") || "").startsWith("text/html")) return res;
  return new HTMLRewriter().on("body", { element: (el) => { if (!el.hasAttribute("data-no-analytics")) el.append(BEACON, { html: true }); } }).transform(res);
}

// How long answers are kept. A whole answer (from GitHub's API) for TTL; a
// degraded one (the API said no, so the release page and the releases feed
// stood in, or the last whole answer did) for BRIEF, so that one bad minute
// at GitHub doesn't leave apps without notes for long (#661). An error is
// never kept: the next ask tries again.
const BRIEF = 60;
const KEEP = 30 * 86400; // the last whole answer, for when GitHub fails
const NO_STORE = { "Cache-Control": "no-store" };

function cacheFor(got) {
  return { "Cache-Control": `public, max-age=${got.degraded ? BRIEF : TTL}` };
}

// cached and remember are the edge's cache (caches.default) by name. The
// names carry a version: an entry an older worker kept in another shape is
// never read as this one's. Anything unreadable is a miss.
const CACHE = "https://usemagpie.ai/__v2/";

async function cached(name) {
  try {
    const hit = await caches.default.match(new Request(CACHE + name));
    return hit ? await hit.json() : null;
  } catch (e) {
    console.log("cache", name, e);
    return null;
  }
}

function remember(ctx, name, v, ttl) {
  ctx.waitUntil(caches.default.put(new Request(CACHE + name), json(v, 200, { "Cache-Control": `max-age=${ttl}` })).catch((e) => console.log("cache put", name, e)));
}

// latest is the newest release, condensed, with each file's SHA-256 taken
// from the release's SHA256SUMS: {rel, degraded}, or null when GitHub can't
// say. GitHub's API gives the notes and sizes but limits anonymous callers
// by IP, and a worker shares its IP with many others (a GITHUB_TOKEN secret
// lifts that: `npx wrangler secret put GITHUB_TOKEN`); when the API says
// no, the release page's redirect gives the version, SHA256SUMS the files
// and the releases feed the notes, which is all an update needs. The last
// whole answer is kept, and stands in for a degraded one of its version.
async function latest(ctx, env) {
  const hit = await cached("latest");
  if (hit && hit.rel && hit.rel.version) return hit;
  const full = await fromAPI(env);
  if (full) {
    // a feed sending the files by /dl is kept briefly: github.com's own
    // address is given again as soon as it answers
    const got = { rel: full, degraded: detoured(full) };
    remember(ctx, "latest", got, got.degraded ? BRIEF : TTL);
    remember(ctx, "latest-good", full, KEEP);
    return got;
  }
  let good = await cached("latest-good");
  if (!good || !good.version || !good.assets) good = null;
  const pages = await fromPages();
  let rel = pages;
  if (good && (!pages || !newer(pages.version, good.version))) rel = good;
  else if (pages && !pages.notes && good && good.version === pages.version) rel = good;
  if (!rel) return null;
  const got = { rel, degraded: true };
  remember(ctx, "latest", got, BRIEF);
  return got;
}

const UA = { "User-Agent": "usemagpie.ai" };

const MIRROR_CRON = "*/5 * * * *";

// fromR2 is rel with the files R2 holds at /files (onR2); what R2 holds
// of a tag is asked once a minute.
async function fromR2(ctx, env, rel) {
  if (!rel || !env.RELEASES) return rel;
  const tag = "v" + rel.version;
  let have = await cached("r2/" + tag);
  if (!have || typeof have !== "object") {
    have = await held(env, tag);
    if (have) remember(ctx, "r2/" + tag, have, BRIEF);
  }
  return onR2(rel, have, REPO, SITE);
}

// keepFiles is the five-minute cron's run: the newest release's files, the
// Stable one's, and the last ones' for an older macOS into R2, each from
// github.com's address or, when that fails, by way of GitHub's API (located).
async function keepFiles(ctx, env) {
  if (!env.RELEASES) return;
  const rels = [];
  const got = await latest(ctx, env);
  if (got) rels.push(got.rel);
  const st = await stable(ctx, env, Date.now()).catch((e) => console.log("r2: stable", String(e)));
  if (st) rels.push(st.rel);
  const dy = await daily(ctx, env, Date.now()).catch((e) => console.log("r2: daily", String(e)));
  if (dy && !rels.some((r) => r.version === dy.rel.version)) rels.push(dy.rel);
  for (let i = 0; i < rels.length && i < 9; i++) {
    const need = macOSNeed(rels[i]);
    if (!need || rels.some((r) => r.version === need.last)) continue;
    const old = await released(ctx, env, need.last).catch((e) => console.log("r2: older macOS", String(e)));
    if (old) rels.push(old.rel);
  }
  const open = async (name, a, tag) => {
    let res = null;
    try {
      res = await fetch(githubFile(REPO, tag, name), { headers: UA });
    } catch (e) {
      console.log("r2: github.com", name, String(e));
    }
    if (res && res.ok) return res;
    const to = a.api && (await located(a.api, env));
    return to ? fetch(to, { headers: UA }) : res;
  };
  // the attestation bundles GitHub holds for a digest, in R2 beside the files
  const attest = async (sha256) => {
    const res = await api(`attestations/sha256:${sha256}`, env);
    if (!res.ok) return null;
    const j = await res.json();
    return (j.attestations || []).map((x) => x.bundle).filter(Boolean);
  };
  const done = await mirror(env, rels, open, Date.now, attest);
  if (done.copied.length || done.failed.length) console.log("r2", JSON.stringify(done));
}

// macOSNeed is the least macOS rel's magpie.app runs on and the last version
// for an older one, {least, last}, or null when rel doesn't say: a comment
// line of SHA256SUMS, which internal/update/macos.go reads too.
export function macOSNeed(rel) {
  const m = /^# magpie\.app needs macOS (\d+(?:\.\d+)*) or newer; the last for an older macOS is (\d+\.\d+\.\d+)\r?$/m.exec((rel && rel.signed && rel.signed.sums) || "");
  return m && { least: m[1], last: m[2] };
}

const MOST_OLDER = 5; // as mostOlder in internal/update/macos.go

// forMac is the release an ask for found's gets, as {rel, degraded}, or null
// when an older one asked for can't be read:
//
//   - a magpie on a Mac whose macOS found's app doesn't run on asks again
//     with older=1, and gets the last release for the macOS before; older=2
//     the one before that, and so on;
//   - a magpie from before that was heeded would install found's app on any
//     macOS, and be left with none that starts. It asks as Go's client does
//     (the ones since say "magpie"), and doesn't say its system. It gets the
//     last release for every macOS, which heeds it, and asks for the newest
//     from there: one update more on its way. When that one can't be read,
//     found's, as before.
//
// Everyone else gets found.
async function forMac(ctx, env, found, older, agent) {
  const asked = /^[1-9]$/.test(older || "") ? Math.min(+older, MOST_OLDER) : 0;
  const unheeding = !asked && /^Go-http-client\//.test(agent || "");
  let got = found;
  for (let n = asked || (unheeding ? MOST_OLDER : 0); n > 0; n--) {
    const need = macOSNeed(got.rel);
    if (!need) break;
    got = await released(ctx, env, need.last);
    if (!got) return unheeding ? found : null;
  }
  return got;
}

// released is version's release, condensed as latest's is and kept: from
// GitHub's API, or, when it says no, from its SHA256SUMS alone.
async function released(ctx, env, version) {
  const name = "release/" + version;
  const hit = await cached(name);
  if (hit && hit.rel && hit.rel.version === version) return hit;
  let rel = await fromAPI(env, "releases/tags/v" + version);
  const degraded = !rel || detoured(rel);
  if (!rel) rel = await fromSums("v" + version);
  if (!rel) return null;
  const got = { rel, degraded };
  remember(ctx, name, got, degraded ? BRIEF : TTL);
  return got;
}

// api asks GitHub's API, with the GITHUB_TOKEN secret where one is set.
function api(path, env) {
  const headers = { ...UA, Accept: "application/vnd.github+json" };
  if (env && env.GITHUB_TOKEN) headers.Authorization = `Bearer ${env.GITHUB_TOKEN}`;
  return fetch(`https://api.github.com/repos/${REPO}/${path}`, { headers });
}

// fromAPI is a release from GitHub's API: the newest, or the one path names
// (releases/tags/v0.1.2), or null.
async function fromAPI(env, path = "releases/latest") {
  let res;
  try {
    res = await api(path, env);
  } catch (e) {
    console.log("github api", e);
    return null;
  }
  if (!res.ok) {
    console.log("github api", res.status, await res.text());
    return null;
  }
  const gh = await res.json();
  const tag = gh.tag_name;
  const listed = gh.assets.find((a) => a.name === "SHA256SUMS");
  const listedSig = gh.assets.find((a) => a.name === SIG);
  const got = await checksums(tag, env, listed && listed.url, listedSig && listedSig.url);
  if (!got) return null;
  const rel = { version: tag.replace(/^v/, ""), notes: gh.body || "", url: gh.html_url, published: gh.published_at, assets: {} };
  if (got.signed) rel.signed = got.signed;
  for (const a of gh.assets) {
    if (a.name === "SHA256SUMS" || a.name === SIG) continue;
    // api: the file's address in GitHub's API, which an app asks when
    // url is busy. With github.com's download address failing (504 for
    // hours on 2026-11-08), url is the site's /dl, which redirects
    // through the API: an app too old to know api follows it, and still
    // checks the file against sha256.
    const url = got.direct ? a.browser_download_url : `${SITE}/dl/${tag}/${encodeURIComponent(a.name)}`;
    rel.assets[a.name] = { url, api: a.url, size: a.size, sha256: got.sums[a.name] || "" };
  }
  return rel;
}

// detoured: whether rel's files go by the site's /dl
function detoured(rel) {
  return Object.values(rel.assets || {}).some((a) => a.url && a.url.startsWith(SITE + "/dl/"));
}

// located is where GitHub's API sends an ask for a release file's bytes
// (Accept: application/octet-stream): a signed address on GitHub's asset
// host, good for some minutes, or null. The redirect is read, not
// followed, so no Authorization goes to the asset host.
async function located(apiURL, env) {
  const headers = { ...UA, Accept: "application/octet-stream" };
  if (env && env.GITHUB_TOKEN) headers.Authorization = `Bearer ${env.GITHUB_TOKEN}`;
  let res;
  try {
    res = await fetch(apiURL, { headers, redirect: "manual" });
  } catch (e) {
    console.log("github asset", e);
    return null;
  }
  const to = res.headers.get("Location") || "";
  let host = "";
  try {
    host = new URL(to).hostname;
  } catch {}
  if (res.status < 300 || res.status > 399 || !to.startsWith("https://") || !(host.endsWith(".githubusercontent.com") || host === "github.com")) {
    console.log("github asset", res.status, to.slice(0, 80));
    return null;
  }
  return to;
}

// detour is /dl/<tag>/<file>: a redirect to the release's file by way of
// GitHub's API (located), for when github.com's download address fails.
// Where GitHub's API sends is kept five minutes, and each release's list
// of files an hour, so a worker IP's 60 anonymous asks an hour go far.
// The file is checked by whoever downloads it, against the feed's hash.
async function detour(ctx, env, tag, name) {
  const key = `dl/${tag}/${name}`;
  let to = await cached(key);
  if (typeof to !== "string" || !to) {
    let files = await cached(`dl-files/${tag}`);
    if (!files || typeof files !== "object") {
      let res = null;
      try {
        res = await api(`releases/tags/${tag}`, env);
      } catch (e) {
        console.log("github api", tag, e);
      }
      if (!res || !res.ok) return new Response("GitHub didn't say where the file is; try again in a minute\n", { status: 502, headers: NO_STORE });
      files = {};
      for (const a of (await res.json()).assets || []) files[a.name] = a.url;
      remember(ctx, `dl-files/${tag}`, files, 3600);
    }
    if (!files[name]) return new Response("not found\n", { status: 404 });
    to = await located(files[name], env);
    if (!to) return new Response("GitHub didn't hand out the file; try again in a minute\n", { status: 502, headers: NO_STORE });
    remember(ctx, key, to, 300);
  }
  return new Response(null, { status: 302, headers: { Location: to, ...NO_STORE } });
}

async function fromPages() {
  let res;
  try {
    res = await fetch(`https://github.com/${REPO}/releases/latest`, { headers: UA, redirect: "manual" });
  } catch (e) {
    console.log("github latest redirect", e);
    return null;
  }
  const tag = (res.headers.get("Location") || "").split("/tag/")[1];
  if (!tag) {
    console.log("github latest redirect", res.status);
    return null;
  }
  const feed = await fromFeed();
  return fromSums(tag, (feed || []).find((r) => r.version === tag.replace(/^v/, "")));
}

// fromSums is tag's release from its SHA256SUMS alone, with its notes and
// date from entry ({notes, published}) where there is one: every file, its
// size unknown (0). null when SHA256SUMS can't be read.
async function fromSums(tag, entry) {
  const got = await checksums(tag);
  if (!got) return null;
  const sums = got.sums;
  const url = `https://github.com/${REPO}/releases/tag/${tag}`;
  const rel = { version: tag.replace(/^v/, ""), notes: entry ? entry.notes : "", url, published: entry ? entry.published : null, assets: {} };
  if (got.signed) rel.signed = got.signed;
  for (const [name, sha256] of Object.entries(sums)) {
    rel.assets[name] = { url: `https://github.com/${REPO}/releases/download/${tag}/${name}`, size: 0, sha256 };
  }
  return rel;
}

// releases is the newest hundred releases' notes, newest first, kept as
// long as the newest release is: {list, degraded}, or null when GitHub
// can't say. Drafts and pre-releases are left out. When the API says no,
// the releases feed (the newest ten, not rate-limited) and the last whole
// list stand in.
async function releases(ctx, env) {
  const hit = await cached("releases");
  if (hit && Array.isArray(hit.list)) return hit;
  let res = null;
  try {
    res = await api("releases?per_page=100", env);
  } catch (e) {
    console.log("github api releases", e);
  }
  if (res && res.ok) {
    const list = (await res.json())
      .filter((r) => !r.draft && !r.prerelease)
      .map((r) => ({ version: r.tag_name.replace(/^v/, ""), notes: r.body || "", url: r.html_url, published: r.published_at }));
    const got = { list, degraded: false };
    remember(ctx, "releases", got, TTL);
    remember(ctx, "releases-good", list, KEEP);
    return got;
  }
  if (res) console.log("github api releases", res.status, await res.text());
  let [good, feed] = await Promise.all([cached("releases-good"), fromFeed()]);
  if (!Array.isArray(good)) good = null;
  if (!good && !feed) return null;
  // the last whole list's notes (markdown, both languages) where it has the
  // release, the feed's for the newer ones
  const have = new Set((good || []).map((r) => r.version));
  const list = [...(feed || []).filter((r) => !have.has(r.version)), ...(good || [])];
  list.sort((a, b) => (newer(a.version, b.version) ? -1 : newer(b.version, a.version) ? 1 : 0));
  const got = { list, degraded: true };
  remember(ctx, "releases", got, BRIEF);
  return got;
}

// The Stable channel (Settings' Update channel, ssharpcc on X): magpie
// releases many times a day, and someone who reads every changelog before
// updating wants fewer, older ones. /api/latest?channel=stable is the
// update feed for them, chosen here from the release list and never by
// hand:
//
//   - once a week, as the week turns (Monday 00:00 UTC), Stable becomes
//     the newest release that was out SOAK (three days) by then;
//   - an urgent release (a security hole, a ban risk, lost data) is Stable
//     as soon as it is out, until a weekly pick passes it.
//
// A release is urgent when its notes have a line that starts with
// URGENT_MARK: "**Urgent release:** why". magpie-releases' release run
// writes it from an `Urgent:` trailer on any commit since the version
// before, and it can be added to a published release's notes by hand
// (gh release edit) within a day, while the release is on the ledger's
// first page. GitHub releases are never marked pre-release for this:
// /download and the Latest mark go by them.
//
// A hundred releases are a day or so of magpie, so the list GitHub's API
// gives in one ask doesn't reach a week back. The ledger does: a KV
// namespace (LEDGER) the cron fills every quarter hour, its "index" every
// release of the last LEDGER_DAYS ({v, p: published, u: urgent, a: how
// many files}, newest first) and "notes:<UTC day>" each day's notes by
// version, which /api/notes reads for a range older than the hundred
// newest. Without the
// ledger, or one that doesn't reach back to the week's cut, Stable isn't
// known and the feed says so (503) rather than guess. The Docker image's
// stable tag follows this feed (.github/workflows/docker-stable.yml).
const DAY = 86400e3;
const SOAK = 3 * DAY;
const LEDGER_DAYS = 45;
const LEDGER_REACH = 21 * DAY; // how far back the cron fills the ledger
const LEDGER_PAGES = 4; // GitHub API asks one cron run makes at most
const LEDGER_MOST = 1500; // releases /api/notes reads from the ledger at most
export const URGENT_MARK = "**Urgent release:**";

// urgentIn says whether a release's notes mark it urgent: a line (or a
// quoted one) that starts with URGENT_MARK, in any case.
export function urgentIn(notes) {
  return /^[ \t]*(?:>[ \t]*)?\*\*urgent release:\*\*/im.test(notes || "");
}

// weekStart is the Monday 00:00 UTC on or before now, in ms.
export function weekStart(now) {
  const d = new Date(now);
  return Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate()) - ((d.getUTCDay() + 6) % 7) * DAY;
}

// stableOf is the Stable release at now among list ([{version, published,
// urgent}], any order): the newer of the newest release out SOAK before
// this week began and the newest urgent one. null when the list doesn't
// reach back to that cut and has no urgent release either: unknown.
export function stableOf(list, now) {
  const cut = weekStart(now) - SOAK;
  let weekly = null, rush = null, reaches = false;
  for (const r of list) {
    const at = Date.parse(r.published);
    if (!(at <= now)) continue; // a date not known, or not yet
    if (at <= cut) {
      reaches = true;
      if (!weekly || newer(r.version, weekly.version)) weekly = r;
    }
    if (r.urgent && (!rush || newer(r.version, rush.version))) rush = r;
  }
  if (!reaches) return rush;
  return rush && newer(rush.version, weekly.version) ? rush : weekly;
}

// readIndex is the ledger's index, null when there is no ledger, and
// undefined when it can't be read: unknown, never an empty one.
async function readIndex(env, cacheTtl) {
  if (!env || !env.LEDGER) return null;
  try {
    const ix = await env.LEDGER.get("index", cacheTtl ? { type: "json", cacheTtl } : { type: "json" });
    if (ix === null) return { list: [] };
    return Array.isArray(ix && ix.list) ? ix : undefined;
  } catch (e) {
    console.log("ledger index", e);
    return undefined;
  }
}

// stable is the Stable release, condensed as latest's is: {rel, degraded},
// or null when it isn't known. rel also says it is Stable's (channel) and
// whether it went there as urgent.
async function stable(ctx, env, now) {
  const hit = await cached("stable");
  if (hit && hit.rel && hit.rel.version) return hit;
  const ix = await readIndex(env, 60);
  if (!ix) return null;
  const pick = stableOf(ix.list.map((r) => ({ version: r.v, published: r.p, urgent: !!r.u })), now);
  if (!pick) return null;
  return channelRelease(ctx, env, "stable", pick);
}

// channelRelease is a channel's pick ({version, published, urgent}) as a
// release, condensed as latest's is and kept under the channel's name:
// from GitHub's API, or, when it says no, the files from SHA256SUMS and
// the notes from the ledger.
async function channelRelease(ctx, env, channel, pick) {
  const tag = "v" + pick.version;
  let rel = await fromAPI(env, "releases/tags/" + tag);
  let degraded = !!rel && detoured(rel);
  if (!rel) {
    // the API said no: the files from SHA256SUMS, the notes from the ledger
    const [entry] = await fromLedger(env, null, null, pick.version, 1);
    rel = await fromSums(tag, entry && entry.version === pick.version ? entry : { notes: "", published: pick.published });
    degraded = true;
  }
  if (!rel) return null;
  const got = { rel: { ...rel, channel, urgent: !!pick.urgent }, degraded };
  remember(ctx, channel, got, degraded ? BRIEF : TTL);
  return got;
}

// The Daily channel (fishmagic80 on X, a Docker user): Stable is a week
// behind, so a plugin that needs a newer magpie doesn't work there, and
// the newest is many releases a day. /api/latest?channel=daily is the
// update feed between them, chosen here and never by hand:
//
//   - once a day, at DAILY_HOUR UTC (04:00 in China), Daily becomes the
//     newest release out by then that has all RELEASE_FILES files and
//     whose own CI run (yetone/magpie's Test workflow, on the push of its
//     tagged commit) has passed by the time the pick is made;
//   - an urgent release is Daily as soon as it is out, as on Stable,
//     until a daily pick passes it.
//
// The quarter-hour cron makes the pick (keepDaily) once the day's cut has
// passed and keeps it in the ledger as "daily": {cut, v}. A release with
// no run of its own (a push of several commits runs the newest alone; a
// newer push replaces a run that hasn't started) or a red one is passed
// over. When nothing in reach qualifies the last pick stays, so Daily
// never goes back. Until the first pick it isn't known (503). The Docker
// image's daily tag follows this feed (.github/workflows/docker-daily.yml).
const DAILY_HOUR = 20;
export const RELEASE_FILES = 31; // the dmgs, zips, apps, CLIs, their patches from the release before and DELTAS.json, SHA256SUMS and its signature
const SOURCE = "yetone/magpie"; // where the tags and their CI runs are
const DAILY_ASKS = 6; // tag lookups (ten versions each) one pick makes at most

// dayCut is the DAILY_HOUR:00 UTC on or before now, in ms.
export function dayCut(now) {
  const d = new Date(now);
  const c = Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate(), DAILY_HOUR);
  return c > now ? c - DAY : c;
}

// dailyOf is the Daily pick at cut among list ([{version, published,
// files, green}], any order): the newest out by cut with every file and a
// green run. null when none is.
export function dailyOf(list, cut) {
  let pick = null;
  for (const r of list) {
    if (!(Date.parse(r.published) <= cut) || !(r.files >= RELEASE_FILES) || !r.green) continue;
    if (!pick || newer(r.version, pick.version)) pick = r;
  }
  return pick;
}

// srcApi asks GitHub's API about yetone/magpie, with the GITHUB_TOKEN
// secret where one is set, and without it when the token isn't let in
// there (a token made for magpie-releases alone).
async function srcApi(path, env) {
  const url = `https://api.github.com/repos/${SOURCE}/${path}`;
  const headers = { ...UA, Accept: "application/vnd.github+json" };
  if (env && env.GITHUB_TOKEN) {
    const res = await fetch(url, { headers: { ...headers, Authorization: `Bearer ${env.GITHUB_TOKEN}` } });
    if (res.ok || ![401, 403, 404].includes(res.status)) return res;
  }
  return fetch(url, { headers });
}

// greenRuns is the commits the Test workflow passed on main, as a Set,
// or null when GitHub can't say.
async function greenRuns(env) {
  try {
    const res = await srcApi("actions/workflows/test.yml/runs?branch=main&event=push&status=success&per_page=100", env);
    if (!res.ok) {
      console.log("daily: runs", res.status);
      return null;
    }
    const j = await res.json();
    return new Set((j.workflow_runs || []).filter((r) => r.conclusion === "success").map((r) => r.head_sha));
  } catch (e) {
    console.log("daily: runs", String(e));
    return null;
  }
}

// keepDaily is the quarter-hour cron's Daily pick, made once a cut: the
// ledger's releases out by the cut, newest first, each looked up as its
// tag's commit (ten tags an ask, at most DAILY_ASKS asks) until one has
// all its files and a green run. Nothing written while GitHub or the
// ledger can't say: the next run tries again.
export async function keepDaily(env, now) {
  const kv = env && env.LEDGER;
  if (!kv) return;
  const cut = dayCut(now);
  let had;
  try {
    had = await kv.get("daily", { type: "json" });
  } catch (e) {
    console.log("daily: read", String(e));
    return;
  }
  if (had && Date.parse(had.cut) >= cut) return;
  const ix = await readIndex(env);
  if (!ix) return;
  const out = ix.list
    .filter((r) => Date.parse(r.p) <= cut && r.a >= RELEASE_FILES && (!had || !had.v || newer(r.v, had.v)))
    .sort((a, b) => (newer(a.v, b.v) ? -1 : newer(b.v, a.v) ? 1 : 0));
  let pick = null;
  if (out.length) {
    const green = await greenRuns(env);
    if (!green) return;
    const shas = new Map(); // version: commit
    const groups = new Set();
    for (const r of out) {
      const group = r.v.slice(0, -1); // 0.1.422 holds 0.1.4220 to 0.1.4229
      if (!groups.has(group)) {
        if (groups.size >= DAILY_ASKS) break;
        groups.add(group);
        let refs;
        try {
          const res = await srcApi(`git/matching-refs/tags/v${group}`, env);
          if (!res.ok) {
            console.log("daily: tags", group, res.status);
            return;
          }
          refs = await res.json();
        } catch (e) {
          console.log("daily: tags", group, String(e));
          return;
        }
        // a lightweight tag names its commit; an annotated one isn't read
        for (const t of refs) if (t.object && t.object.type === "commit") shas.set(t.ref.replace(/^refs\/tags\/v/, ""), t.object.sha);
      }
      const sha = shas.get(r.v);
      pick = dailyOf([{ version: r.v, published: r.p, files: r.a, green: !!sha && green.has(sha) }], cut);
      if (pick) break;
    }
  }
  const v = pick ? pick.version : had && had.v;
  if (!v) {
    console.log("daily: nothing in reach passed", new Date(cut).toISOString());
    return;
  }
  await kv.put("daily", JSON.stringify({ cut: new Date(cut).toISOString(), v, at: new Date(now).toISOString() }));
}

// daily is the Daily release, condensed as latest's is: {rel, degraded},
// or null when it isn't known. An urgent release newer than the day's
// pick is Daily at once.
async function daily(ctx, env, now) {
  const hit = await cached("daily");
  if (hit && hit.rel && hit.rel.version) return hit;
  if (!env || !env.LEDGER) return null;
  let had;
  try {
    had = await env.LEDGER.get("daily", { type: "json", cacheTtl: 60 });
  } catch (e) {
    console.log("daily", String(e));
    return null;
  }
  if (!had || !had.v) return null;
  const ix = await readIndex(env, 60);
  if (!ix) return null;
  let pick = { version: had.v, published: (ix.list.find((r) => r.v === had.v) || {}).p, urgent: false };
  for (const r of ix.list) if (r.u && Date.parse(r.p) <= now && newer(r.v, pick.version)) pick = { version: r.v, published: r.p, urgent: true };
  return channelRelease(ctx, env, "daily", pick);
}

// CHANNELS are the update feed's channels other than every version.
const CHANNELS = { stable, daily };

// fromLedger is the notes of the releases the ledger has older than below
// (every one when null), after after (exclusive, "" for any) up to upto,
// newest first, at most most: [{version, notes, url, published}].
async function fromLedger(env, below, after, upto, most) {
  const ix = await readIndex(env, 300);
  if (!ix || !(most > 0)) return [];
  const want = ix.list
    .filter((r) => (!below || newer(below, r.v)) && (!after || newer(r.v, after)) && !newer(r.v, upto))
    .sort((a, b) => (newer(a.v, b.v) ? -1 : newer(b.v, a.v) ? 1 : 0))
    .slice(0, most);
  const days = [...new Set(want.map((r) => dayOf(r.p)))];
  const books = await Promise.all(days.map((d) => env.LEDGER.get("notes:" + d, { type: "json", cacheTtl: 300 }).catch(() => null)));
  const by = Object.fromEntries(days.map((d, i) => [d, books[i] || {}]));
  return want.map((r) => ({ version: r.v, notes: by[dayOf(r.p)][r.v] || "", url: `https://github.com/${REPO}/releases/tag/v${r.v}`, published: r.p }));
}

function dayOf(iso) {
  return String(iso || "").slice(0, 10);
}

// keepLedger is the cron's run: GitHub's newest hundred releases into the
// ledger (or the releases feed's ten, when the API says no), the pages
// after them while the ledger has a hole or doesn't yet reach
// LEDGER_REACH back, at most LEDGER_PAGES asks. A ledger that can't be
// read is left alone, never written over as an empty one.
export async function keepLedger(env, now) {
  const ix = await readIndex(env);
  if (!ix) return;
  const kv = env.LEDGER;
  const had = new Map(ix.list.map((r) => [r.v, r]));
  const got = new Map(); // version: {version, notes, published}
  let asks = 0, bottom = !!ix.bottom;
  const page = async (n) => {
    asks++;
    let res;
    try {
      res = await api(`releases?per_page=100&page=${n}`, env);
    } catch (e) {
      console.log("ledger page", n, e);
      return null;
    }
    if (!res.ok) {
      console.log("ledger page", n, res.status);
      return null;
    }
    const rels = (await res.json())
      .filter((r) => !r.draft && !r.prerelease)
      .map((r) => ({ version: r.tag_name.replace(/^v/, ""), notes: r.body || "", published: r.published_at, files: (r.assets || []).length }));
    if (rels.length < 100) bottom = true;
    for (const r of rels) got.set(r.version, r);
    return rels;
  };
  const first = await page(1);
  const feed = first ? null : await fromFeed();
  for (const r of feed || []) got.set(r.version, r);
  // a hole (the cron stopped for a day): the pages after the first until
  // one meets what the ledger had
  let n = 1, last = first, read = first;
  while (last && last.length === 100 && had.size && !last.some((r) => had.has(r.version)) && asks < LEDGER_PAGES) if ((last = await page(++n))) read = last;
  // one LEDGER_PAGES asks (or a page that couldn't be read) don't get
  // across, or the feed's ten over a ledger they don't meet, stays a hole
  // (#8864): {v: the oldest release read above it, n: the page to go on
  // from}, and the runs after go on there until a page meets a release
  // the ledger had from under v. A release the ledger has from over v is
  // one these runs read, not the other side of the hole, so v moves down
  // to the oldest each run reads. A second hole over one still open keeps
  // the first's v: going on from the new one reads down through both.
  const under = (rels, v) => rels.some((r) => had.has(r.version) && newer(v, r.version));
  const gone = (rels) => rels.length > 0 && Date.parse(rels[rels.length - 1].published) < now - LEDGER_DAYS * DAY;
  let hole = ix.hole && typeof ix.hole.v === "string" && Number.isInteger(ix.hole.n) && ix.hole.n > 0 ? { v: ix.hole.v, n: ix.hole.n } : null;
  const above = first ? (read.length === 100 ? read : null) : feed && feed.length >= 10 ? feed : null;
  if (above && had.size && !above.some((r) => had.has(r.version))) hole = { v: hole ? hole.v : above[above.length - 1].version, n: !first ? 1 : last ? n + 1 : n };
  else if (hole && first) {
    // the pages this run read may reach under it already; past
    // LEDGER_DAYS there is nothing left to mend; a page that couldn't be
    // read is asked again next run
    let k = Math.max(hole.n, n + 1), v = hole.v, done = under([...got.values()], v);
    while (!done && asks < LEDGER_PAGES) {
      const rels = await page(k);
      if (!rels) break;
      done = rels.length < 100 || under(rels, v) || gone(rels);
      // what this walk read under v is had from the next run on
      const low = rels.length ? rels[rels.length - 1].version : v;
      if (newer(v, low)) v = low;
      n = k++;
    }
    hole = done ? null : { v, n: k };
  }
  // reaching back: the page where the ledger's oldest is, then on
  const oldest = () => {
    let o = null;
    for (const r of [...had.values(), ...[...got.values()].map((g) => ({ v: g.version, p: g.published }))]) if (!o || newer(o.v, r.v)) o = r;
    return o;
  };
  let deep = Math.max(n + 1, Math.floor((had.size || got.size) / 100) + 1);
  while (first && !bottom && asks < LEDGER_PAGES) {
    const o = oldest();
    if (o && Date.parse(o.p) <= now - LEDGER_REACH) break;
    if (!(await page(deep++))) break;
  }
  // the index: what was had, what came, nothing older than LEDGER_DAYS
  const keep = now - LEDGER_DAYS * DAY;
  const merged = new Map(had);
  for (const r of got.values()) {
    // the feed's date is when the release was last edited: the API's, or
    // the one the ledger has, is when it came out
    const was = merged.get(r.version);
    // a: how many files it has, from the API (the feed doesn't say)
    const a = r.files !== undefined ? r.files : was && was.a;
    merged.set(r.version, { v: r.version, p: !first && was ? was.p : r.published, u: urgentIn(r.notes), ...(a !== undefined ? { a } : {}) });
  }
  const list = [...merged.values()]
    .filter((r) => r.v && Date.parse(r.p) >= keep)
    .sort((a, b) => (newer(a.v, b.v) ? -1 : newer(b.v, a.v) ? 1 : 0));
  const next = { list, bottom, ...(hole ? { hole } : {}) };
  // each day's notes, written where they changed
  const days = new Map();
  for (const r of got.values()) {
    // by the day the index has it out (the feed's date is its last edit)
    const p = merged.get(r.version).p;
    if (!p || Date.parse(p) < keep) continue;
    const d = dayOf(p);
    if (!days.has(d)) days.set(d, []);
    days.get(d).push(r);
  }
  // Publish the index only after every day's notes are saved, so a failed
  // bucket is reached again by the next catch-up run (#9113)
  let booksOk = true;
  for (const [d, rels] of days) {
    const key = "notes:" + d;
    let book;
    try {
      book = (await kv.get(key, { type: "json" })) || {};
    } catch (e) {
      console.log("ledger notes", d, e);
      booksOk = false;
      continue;
    }
    let changed = false;
    for (const r of rels) {
      // the feed's notes (HTML made markdown, the Chinese marker guessed)
      // never replace the API's
      if (!first && book[r.version]) continue;
      if (book[r.version] !== r.notes) {
        book[r.version] = r.notes;
        changed = true;
      }
    }
    if (changed) {
      try {
        await kv.put(key, JSON.stringify(book), { expirationTtl: (LEDGER_DAYS + 15) * 86400 });
      } catch (e) {
        console.log("ledger notes", d, e);
        booksOk = false;
      }
    }
  }
  if (booksOk && JSON.stringify(next) !== JSON.stringify({ list: ix.list, bottom: !!ix.bottom, ...(ix.hole ? { hole: ix.hole } : {}) })) await kv.put("index", JSON.stringify(next));
}

// fromFeed is the newest releases from GitHub's releases feed (Atom), which
// isn't the API and so isn't limited by it: [{version, notes, url,
// published}], newest first, or null. The feed has each release's notes as
// HTML, which notes() turns back into the markdown the app draws.
async function fromFeed() {
  let res;
  try {
    res = await fetch(`https://github.com/${REPO}/releases.atom`, { headers: UA });
  } catch (e) {
    console.log("github feed", e);
    return null;
  }
  if (!res.ok) {
    console.log("github feed", res.status);
    return null;
  }
  return parseFeed(await res.text());
}

export function parseFeed(xml) {
  const out = [];
  for (const [, entry] of xml.matchAll(/<entry>([\s\S]*?)<\/entry>/g)) {
    const href = (entry.match(/<link[^>]*href="([^"]*\/releases\/tag\/[^"]+)"/) || [])[1];
    if (!href) continue;
    const url = unxml(href);
    const tag = decodeURIComponent(url.split("/tag/")[1]);
    if (/-/.test(tag)) continue; // a pre-release
    const content = (entry.match(/<content[^>]*>([\s\S]*?)<\/content>/) || [])[1] || "";
    const updated = (entry.match(/<updated>([^<]*)<\/updated>/) || [])[1] || null;
    out.push({ version: tag.replace(/^v/, ""), notes: notes(unxml(content)), url, published: updated });
  }
  return out;
}

function unxml(s) {
  return s.replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&apos;/g, "'").replace(/&amp;/g, "&");
}

function unhtml(s) {
  return s
    .replace(/&#x([0-9a-f]+);/gi, (_, h) => String.fromCodePoint(parseInt(h, 16)))
    .replace(/&#(\d+);/g, (_, d) => String.fromCodePoint(+d))
    .replace(/&nbsp;/g, " ")
    .replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;|&apos;/g, "'")
    .replace(/&amp;/g, "&");
}

// table is an HTML table's rows as a GitHub table: the header row, a
// delimiter row with its alignment, then the rest; a cell's "|" escaped.
// The feed used to lose every table (the performance releases' numbers)
// when GitHub's API was limited.
function table(html) {
  const rows = [...html.matchAll(/<tr\b[^>]*>([\s\S]*?)<\/tr>/g)].map(([, tr]) =>
    [...tr.matchAll(/<(th|td)\b([^>]*)>([\s\S]*?)<\/\1>/g)].map(([, , attrs, c]) => ({
      text: inline(c).replace(/\|/g, "\\|"),
      align: (attrs.match(/\balign="(left|right|center)"/) || [])[1] || "",
    })),
  ).filter((r) => r.length);
  if (!rows.length) return "";
  const line = (cells) => "| " + cells.join(" | ") + " |";
  const mark = { left: ":---", right: "---:", center: ":---:", "": "---" };
  return [line(rows[0].map((c) => c.text)), line(rows[0].map((c) => mark[c.align])), ...rows.slice(1).map((r) => line(r.map((c) => c.text)))].join("\n");
}

// inline is a piece of HTML as markdown text: bold, code and links kept,
// every other tag dropped.
function inline(html) {
  return unhtml(
    html
      .replace(/<(strong|b)>([\s\S]*?)<\/\1>/g, "**$2**")
      .replace(/<code>([\s\S]*?)<\/code>/g, "`$1`")
      .replace(/<a [^>]*href="([^"]*)"[^>]*>([\s\S]*?)<\/a>/g, (_, h, t) => `[${t}](${h})`)
      .replace(/<br\s*\/?>/g, " ")
      .replace(/<[^>]+>/g, ""),
  ).replace(/\s+/g, " ").trim();
}

const HAN = /\p{Script=Han}/u;

// notes turns a release's HTML (as the feed has it) back into markdown:
// headings, bullets, paragraphs and tables. GitHub drops the HTML comment
// the Chinese notes start under, so it goes back before the first heading
// in Chinese that follows an English one.
export function notes(html) {
  const lines = [];
  let english = false, zh = false, prev = "";
  for (const [, tag, body] of html.matchAll(/<(h[1-6]|li|p|pre|table)\b[^>]*>([\s\S]*?)<\/\1>/g)) {
    const text = tag === "pre" ? unhtml(body.replace(/<[^>]+>/g, "")).trim() : tag === "table" ? table(body) : inline(body);
    if (!text) continue;
    if (tag[0] === "h") {
      const isZh = HAN.test(text);
      if (isZh && english && !zh) {
        lines.push("", ZH);
        zh = true;
      }
      if (!isZh) english = true;
      lines.push("", "#".repeat(+tag[1]) + " " + text);
    } else if (tag === "li") {
      if (prev !== "li") lines.push("");
      lines.push("- " + text);
    } else {
      lines.push("", text);
    }
    prev = tag;
  }
  return lines.join("\n").replace(/\n{3,}/g, "\n\n").trim();
}

// A release's notes are in English, then (since the release workflow
// translates them) in Chinese below this marker. The edge keeps the notes
// whole; each answer is cut to one language, and the browser's and the
// edge's caches tell answers apart by their URL, lang and all.
const ZH = "<!-- lang:zh -->";

// inLang is the notes in lang: zh (zh-CN, zh-Hans, ...) the Chinese when
// there is some, else the English, which is everything above the marker.
// An app from before lang asks with none, and gets the English alone.
function inLang(notes, lang) {
  notes = notes || "";
  const i = notes.indexOf(ZH);
  if (i < 0) return notes;
  if (/^zh($|[-_])/i.test(lang || "")) {
    const zh = notes.slice(i + ZH.length).trim();
    if (zh) return zh;
  }
  return notes.slice(0, i).trim();
}

// TABLES_FROM is the first app that draws a markdown table in its release
// notes (whatsnew.js). An app before it showed each table line as a bullet
// of its own: the header and the "| --- |" row among the numbers, and the
// rows reordered by the ones that name your agents (WeltAn_X on X, asked to
// update to v0.1.6280). The update's ask is drawn by the app being
// replaced, so nothing in the new release can mend that; the notes sent to
// it can. An app asking for notes is the one after which they start
// (after; Settings' "this version and 10 before it", upto); an app that
// draws tables says so (tables=1) and gets them as written.
export const TABLES_FROM = "0.1.6070";

export function drawsTables(after, upto, says) {
  const app = after || upto;
  return says || !app || !newer(TABLES_FROM, app);
}

// tablesAsLines is md with each GitHub table (a header row, a delimiter
// row of as many cells, the rows under it, as the app's tableAt reads one)
// written as a bullet per row that names its columns: "a 424 KB request:
// Before 1.27 ms · After 0.78 ms · Change **−39%**". Lines that aren't a
// table stay as they are.
export function tablesAsLines(md) {
  const lines = String(md || "").split(/\r?\n/), out = [];
  for (let i = 0; i < lines.length; i++) {
    const tb = tableAt(lines, i);
    if (!tb) {
      out.push(lines[i]);
      continue;
    }
    const zh = HAN.test(lines.slice(i, tb.end).join(""));
    for (const row of tb.rows) {
      const rest = row.slice(1).map((c, k) => (c ? (tb.cols[k + 1] ? tb.cols[k + 1] + " " : "") + c : "")).filter(Boolean).join(" · ");
      const line = row[0] && rest ? row[0] + (zh ? "：" : ": ") + rest : row[0] || rest;
      if (line) out.push("- " + line);
    }
    i = tb.end - 1;
  }
  return out.join("\n");
}

// tableAt and tableCells are internal/gui/assets/whatsnew.js's, which the
// app draws a table by.
function tableAt(lines, i) {
  const head = lines[i], delim = lines[i + 1];
  if (delim === undefined || !head.includes("|") || !delim.includes("|")) return null;
  const cols = tableCells(head), marks = tableCells(delim);
  if (cols.length !== marks.length || !marks.every((c) => /^:?-+:?$/.test(c))) return null;
  const rows = [];
  let end = i + 2;
  for (; end < lines.length; end++) {
    const l = lines[end];
    if (!l.trim() || /^\s{0,3}(#{1,6}\s|[-*+]\s|>|```|~~~)/.test(l)) break;
    const cells = tableCells(l).slice(0, cols.length);
    while (cells.length < cols.length) cells.push("");
    rows.push(cells);
  }
  return { cols, rows, end };
}

function tableCells(line) {
  const s = line.trim(), cells = [];
  let c = "";
  for (let k = 0; k < s.length; k++) {
    if (s[k] === "\\" && s[k + 1] === "|") c += s[++k];
    else if (s[k] !== "|") c += s[k];
    else if (k > 0) { cells.push(c.trim()); c = ""; }
  }
  if (c.trim() || !s.endsWith("|") || s.endsWith("\\|")) cells.push(c.trim());
  return cells;
}

// newer says whether version a comes after b (x.y.z, a pre-release before
// its release), as the app's update.Newer does.
function newer(a, b) {
  const p = (v) => {
    const [core, pre = ""] = String(v).replace(/^v/, "").split(/-(.*)/s);
    const n = core.split(".").map(Number);
    return n.length === 3 && n.every((x) => Number.isInteger(x) && x >= 0) ? { n, pre } : null;
  };
  const x = p(a), y = p(b);
  if (!x || !y) return false;
  for (let i = 0; i < 3; i++) if (x.n[i] !== y.n[i]) return x.n[i] > y.n[i];
  if (x.pre === y.pre) return false;
  if (!x.pre) return true;
  if (!y.pre) return false;
  return x.pre > y.pre;
}

// SIG is the signature of SHA256SUMS, a release asset (see signed below).
const SIG = "SHA256SUMS.sig";

// checksums reads a release's SHA256SUMS: {sums: {file name: hash},
// direct, signed}, or null. direct says github.com's download address gave
// it; when that fails, viaAPI (the file's address in GitHub's API) is asked.
// signed is {sums, sig}: SHA256SUMS as published and its ed25519 signature
// (base64, the release's SHA256SUMS.sig, viaAPISig in the API), or absent
// for a release with none. The site only carries them; the app checks the
// signature against the key it holds, so nothing here is trusted, this
// worker included.
async function checksums(tag, env, viaAPI, viaAPISig) {
  let r = null;
  try {
    r = await fetch(`https://github.com/${REPO}/releases/download/${tag}/SHA256SUMS`, { headers: UA });
  } catch (e) {
    console.log("SHA256SUMS", e);
  }
  let direct = !!r && r.ok;
  if (!direct) {
    if (r) console.log("SHA256SUMS", r.status);
    const to = viaAPI && (await located(viaAPI, env));
    if (!to) return null;
    try {
      r = await fetch(to, { headers: UA });
    } catch (e) {
      console.log("SHA256SUMS through the API", e);
      return null;
    }
    if (!r.ok) return null;
  }
  const text = await r.text();
  const sums = {};
  for (const line of text.split("\n")) {
    const [hash, name] = line.trim().split(/\s+\*?/);
    // a line that isn't a hash and a file is a comment (macOSNeed)
    if (name && !hash.startsWith("#")) sums[name] = hash;
  }
  const out = { sums, direct };
  const sig = await signature(tag, env, direct, viaAPISig);
  if (sig) out.signed = { sums: text, sig };
  return out;
}

// signature is the release's SHA256SUMS.sig as the base64 line it holds, or
// "" when the release has none (every release before it was signed).
async function signature(tag, env, direct, viaAPI) {
  let r = null;
  if (direct) {
    try {
      r = await fetch(`https://github.com/${REPO}/releases/download/${tag}/${SIG}`, { headers: UA });
    } catch (e) {
      console.log(SIG, e);
    }
  }
  if (!r || !r.ok) {
    const to = viaAPI && (await located(viaAPI, env));
    if (!to) return "";
    try {
      r = await fetch(to, { headers: UA });
    } catch (e) {
      console.log(SIG, "through the API", e);
      return "";
    }
  }
  if (!r.ok) return "";
  const t = (await r.text()).trim();
  return /^[A-Za-z0-9+/=]{80,100}$/.test(t) ? t : "";
}

// ---- icons ------------------------------------------------------------------

// An icon a plugin's package.json, a market listing or an import link names
// is fetched here, not by the app, so its host learns nothing about who
// looks: a plugin author's https picture would otherwise see the IP of
// everyone who opened Discover. Nothing of the asker's request is passed
// on, only the picture comes back, and Cloudflare keeps it a day.
export async function icon(raw) {
  let u;
  try {
    u = new URL(raw);
  } catch {
    return new Response("not a URL\n", { status: 400 });
  }
  if (u.protocol !== "https:" || u.username || u.password || (u.port && u.port !== "443"))
    return new Response("only a public https picture\n", { status: 400 });
  // the app asks for usemagpie.ai's own pictures straight; asking here for
  // one would only send the worker round to itself
  if (u.hostname === "usemagpie.ai" || u.hostname.endsWith(".usemagpie.ai"))
    return new Response("a usemagpie.ai picture is fetched as it is\n", { status: 400 });
  let res;
  try {
    res = await fetch(u.toString(), {
      headers: { Accept: "image/*", "User-Agent": "magpie-icon/1 (+https://usemagpie.ai)" },
      redirect: "follow",
      signal: AbortSignal.timeout(10000),
      // a missing or failing picture is asked for again soon, not in a day
      cf: { cacheEverything: true, cacheTtlByStatus: { "200-299": 86400, "404": 300, "500-599": 0 } },
    });
  } catch (e) {
    return new Response("could not fetch the picture\n", { status: 502 });
  }
  if (!res.ok) return new Response(`the picture's host answered ${res.status}\n`, { status: 502 });
  const b = await readUpTo(res, ICON_MAX + 1);
  if (b.byteLength > ICON_MAX) return new Response("the picture is over 1 MB\n", { status: 413 });
  const type = imageType(new Uint8Array(b));
  if (!type) return new Response("not a picture\n", { status: 415 });
  return new Response(b, { headers: pictureHeaders(type, 86400) });
}

async function readUpTo(res, max) {
  const r = res.body.getReader();
  const parts = [];
  let n = 0;
  while (n < max) {
    const { done, value } = await r.read();
    if (done) break;
    parts.push(value);
    n += value.byteLength;
  }
  r.cancel().catch(() => {});
  const out = new Uint8Array(Math.min(n, max));
  let at = 0;
  for (const p of parts) {
    const take = p.subarray(0, out.length - at);
    out.set(take, at);
    at += take.length;
    if (at >= out.length) break;
  }
  return out.buffer;
}

function json(v, status = 200, headers = {}) {
  return new Response(JSON.stringify(v), {
    status,
    headers: { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*", ...headers },
  });
}

// taggedPlugins is the Plugins page's Discover list, built every half hour
// by the plugins repo's `tagged` workflow onto its dist branch, passed on
// for the desktops that can't reach GitHub (River_WLan on X). The edge
// keeps it ten minutes, and the last whole copy stands in for a failed ask.
const TAGGED = [
  "https://raw.githubusercontent.com/magpie-community/plugins/dist/tagged.json",
  "https://cdn.jsdelivr.net/gh/magpie-community/plugins@dist/tagged.json",
];
export async function taggedData(ctx) {
  const hit = await cached("tagged");
  if (hit && Array.isArray(hit.plugins)) return { data: hit, age: 600 };
  for (const u of TAGGED) {
    try {
      const res = await fetch(u, { headers: UA });
      if (!res.ok) continue;
      const got = await res.json();
      if (got.version !== 1 || !Array.isArray(got.plugins) || !got.plugins.length) continue;
      remember(ctx, "tagged", got, 600);
      remember(ctx, "tagged-good", got, KEEP);
      return { data: got, age: 600 };
    } catch (e) {
      console.log("tagged", u, e);
    }
  }
  const good = await cached("tagged-good");
  if (good && Array.isArray(good.plugins)) return { data: good, age: 60 };
  return null;
}
export async function taggedPlugins(ctx) {
  const got = await taggedData(ctx);
  if (got) return json(got.data, 200, { "Cache-Control": `public, max-age=${got.age}` });
  return json({ error: "no list yet" }, 503, NO_STORE);
}

// pluginReadme is a Discover plugin's README, as the `tagged` workflow keeps
// it on the dist branch (readmes/<key>.md), passed on for the desktops npm's
// human check or GitHub's block holds back (River_WLan on X). name is the
// package's npm name or github:owner/repo, as magpie installs it. The edge
// keeps a README ten minutes; one the branch doesn't have is a 404, which
// magpie answers by asking npm or GitHub itself.
const PKG_NAME = /^(@[a-z0-9][a-z0-9._~-]*\/)?[a-z0-9][a-z0-9._~-]*$/;
export function readmeKey(name) {
  name = String(name ?? "");
  if (name.startsWith("github:")) {
    const repo = name.slice(7).split("#")[0];
    return /^[\w.-]+\/[\w.-]+$/.test(repo) && !repo.includes("..") ? "github/" + repo : "";
  }
  return PKG_NAME.test(name) ? name : "";
}
export async function pluginReadme(ctx, name) {
  const key = readmeKey(name);
  if (!key) return json({ error: "not a plugin name" }, 400, NO_STORE);
  const hit = await cached("readme/" + key);
  if (hit && typeof hit.readme === "string") return readmeText(hit.readme, 600);
  for (const base of [
    "https://raw.githubusercontent.com/magpie-community/plugins/dist/readmes/",
    "https://cdn.jsdelivr.net/gh/magpie-community/plugins@dist/readmes/",
  ]) {
    try {
      const res = await fetch(base + key.split("/").map(encodeURIComponent).join("/") + ".md", { headers: UA });
      if (!res.ok) continue;
      const readme = await res.text();
      if (!readme.trim()) continue;
      remember(ctx, "readme/" + key, { readme }, 600);
      return readmeText(readme, 600);
    } catch (e) {
      console.log("readme", key, e);
    }
  }
  return json({ error: "no README kept" }, 404, NO_STORE);
}
function readmeText(readme, age) {
  return new Response(readme, { status: 200, headers: { "Content-Type": "text/markdown; charset=utf-8", "Cache-Control": `public, max-age=${age}` } });
}
