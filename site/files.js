// A release's files on R2 (the RELEASES bucket), GitHub behind them.
//
// github.com's download address can fail for hours (504 on every file,
// 2026-11-08), so the files the update feed and /download hand out are
// served from R2 here, at /files/<tag>/<file>. GitHub stays the source:
// the cron (mirror) copies the newest release and the Stable one from it
// into R2, and R2 takes a file only when its SHA-256 is the one the
// release's SHA256SUMS gives (put's sha256). A file R2 doesn't have, or
// can't give, is sent on to GitHub's own address (302), and the feed names
// R2 only for files it has with that hash, so nothing is ever only on R2.
// The app checks every file against the feed's hash wherever it came from.
//
// The build provenance goes the same way. Release CI attests every file
// (SLSA, Sigstore; v0.1.3891 on) and GitHub keeps the bundles behind its
// API, which can be down when the files are not. The cron copies them into
// R2 as one file per release, <tag>/attestations.jsonl, a bundle to a line,
// which `gh attestation verify <file> -R yetone/magpie-releases --bundle
// attestations.jsonl` takes offline (ArcticLampyrid on X). It is not a
// release asset, so the release's file count is unchanged.
//
// Each release is about 1 GB; the tags the feeds name and the KEEP newest
// besides are kept, the rest deleted (prune), and an older tag's files go
// to GitHub.

const KEEP = 4;
// a cron run starts no new copy after this long, so the next run (five
// minutes on) doesn't copy the same file beside it
const BUDGET = 4 * 60e3;

// the first release whose files carry a build attestation
const ATTESTED = "0.1.3891";
export const BUNDLES = "attestations.jsonl";

export function githubFile(repo, tag, name) {
  return `https://github.com/${repo}/releases/download/${tag}/${name}`;
}

// singleByteRange reports whether raw is a single syntactically valid RFC 9110
// byte range. R2 ignores multi-range, inverted, and malformed Range headers and
// returns the whole file with obj.range still populated, which would otherwise
// answer 206 with the full file instead of 200.
function singleByteRange(raw) {
  if (!raw) return false;
  const m = raw.trim().match(/^bytes=(\d*)-(\d*)$/i);
  if (!m || (!m[1] && !m[2])) return false;
  if (m[1] && m[2]) {
    const start = Number(m[1]), end = Number(m[2]);
    return Number.isSafeInteger(start) && Number.isSafeInteger(end) && start <= end;
  }
  return Number.isSafeInteger(Number(m[1] || m[2]));
}

// ifRangeMatches checks If-Range against obj per RFC 9110 §13.1.5: strong ETag
// match (weak W/ tags never match), or exact Last-Modified HTTP-date match.
// R2 does not evaluate If-Range, so a stale resume would otherwise get 206.
function ifRangeMatches(raw, obj) {
  const v = raw.trim();
  if (!v || !obj) return false;
  if (v.startsWith('"')) return !!obj.httpEtag && !obj.httpEtag.startsWith("W/") && v === obj.httpEtag;
  if (v.startsWith("W/")) return false;
  return obj.uploaded instanceof Date && v === obj.uploaded.toUTCString();
}

function hexToBase64(hex) {
  let bin = "";
  for (let i = 0; i < hex.length; i += 2) bin += String.fromCharCode(parseInt(hex.slice(i, i + 2), 16));
  return btoa(bin);
}

// serve answers GET and HEAD for /files/<tag>/<name> from R2, a Range
// included, and sends anything R2 can't give to GitHub.
export async function serve(req, env, repo, tag, name) {
  const toGitHub = () => new Response(null, { status: 302, headers: { Location: githubFile(repo, tag, name), "Cache-Control": "no-store" } });
  if (req.method !== "GET" && req.method !== "HEAD") return new Response("method not allowed\n", { status: 405, headers: { Allow: "GET, HEAD" } });
  if (!env.RELEASES) return toGitHub();
  const key = `${tag}/${name}`;
  let obj = null;
  let wantRange = req.method === "GET" && singleByteRange(req.headers.get("Range"));
  const ifRange = wantRange ? req.headers.get("If-Range") : null;
  try {
    if (req.method === "HEAD") {
      obj = await env.RELEASES.head(key);
    } else {
      if (ifRange) {
        const meta = await env.RELEASES.head(key);
        if (!meta) return toGitHub();
        if (!ifRangeMatches(ifRange, meta)) wantRange = false;
      }
      const range = wantRange ? new Headers({ Range: req.headers.get("Range").trim().replace(/^bytes=/i, "bytes=") }) : undefined;
      obj = await env.RELEASES.get(key, range ? { range, onlyIf: req.headers } : { onlyIf: req.headers });
      if (obj && ifRange && wantRange && !ifRangeMatches(ifRange, obj)) {
        if ("body" in obj && obj.body) {
          try { await obj.body.cancel(); } catch {}
        }
        wantRange = false;
        obj = await env.RELEASES.get(key, { onlyIf: req.headers });
      }
    }
  } catch (e) {
    // a Range R2 refuses, or R2 failing: GitHub answers it its own way
    console.log("r2 get", key, String(e));
    return toGitHub();
  }
  if (!obj) return toGitHub();
  const headers = new Headers();
  obj.writeHttpMetadata(headers);
  headers.set("ETag", obj.httpEtag);
  if (obj.uploaded instanceof Date) headers.set("Last-Modified", obj.uploaded.toUTCString());
  const sha256 = obj.customMetadata && obj.customMetadata.sha256;
  if (sha256 && /^[0-9a-f]{64}$/i.test(sha256)) headers.set("Repr-Digest", `sha-256=:${hexToBase64(sha256)}:`);
  headers.set("Accept-Ranges", "bytes");
  // a tag's file never changes; no-transform keeps proxies from altering binary bytes
  headers.set("Cache-Control", "public, max-age=31536000, immutable, no-transform");
  if (req.method === "HEAD") {
    headers.set("Content-Length", String(obj.size));
    return new Response(null, { status: 200, headers });
  }
  // onlyIf not met: the object comes without its body
  if (!("body" in obj) || !obj.body) return new Response(null, { status: req.headers.has("If-None-Match") ? 304 : 412, headers });
  if (wantRange && obj.range) {
    // R2 hands back every key of its range, the ones not asked for as
    // undefined (a suffix range has offset and length undefined, an
    // offset range has suffix undefined), so a key's being there says
    // nothing: only a number does
    const { offset, length: len, suffix } = obj.range;
    const num = (n) => typeof n === "number" && Number.isFinite(n);
    const start = num(suffix) ? Math.max(0, obj.size - suffix) : num(offset) ? offset : 0;
    const length = num(suffix) ? obj.size - start : num(len) ? Math.min(len, obj.size - start) : obj.size - start;
    if (start >= obj.size || length <= 0) {
      // a range this can't state is not sent with a made-up Content-Range
      try { await obj.body.cancel(); } catch {}
      return toGitHub();
    }
    headers.set("Content-Range", `bytes ${start}-${start + length - 1}/${obj.size}`);
    headers.set("Content-Length", String(length));
    return new Response(obj.body, { status: 206, headers });
  }
  headers.set("Content-Length", String(obj.size));
  return new Response(obj.body, { status: 200, headers });
}

// held is what R2 has of tag: {name: sha256}, the hash each was put with.
// null when R2 can't say.
export async function held(env, tag) {
  if (!env.RELEASES) return null;
  const out = {};
  let cursor;
  try {
    do {
      const page = await env.RELEASES.list({ prefix: tag + "/", cursor, include: ["customMetadata"] });
      for (const o of page.objects) out[o.key.slice(tag.length + 1)] = (o.customMetadata && o.customMetadata.sha256) || "";
      cursor = page.truncated ? page.cursor : undefined;
    } while (cursor);
  } catch (e) {
    console.log("r2 list", tag, String(e));
    return null;
  }
  return out;
}

// onR2 is rel with each file R2 holds, with the hash rel gives, at
// site/files/<tag>/<file>; every file also says its github.com address
// (github), which the app takes when the site's fails. have is held's.
export function onR2(rel, have, repo, site) {
  if (!rel || !rel.assets) return rel;
  const tag = "v" + rel.version;
  const assets = {};
  for (const [name, a] of Object.entries(rel.assets)) {
    const github = githubFile(repo, tag, name);
    const sum = a.sha256 ? a.sha256.toLowerCase() : "";
    const there = !!(have && sum && (have[name] || "").toLowerCase() === sum);
    assets[name] = there ? { ...a, url: `${site}/files/${tag}/${encodeURIComponent(name)}`, github } : { ...a, github };
  }
  return { ...rel, assets };
}

// mirror copies into R2 each file of rels (the feeds' releases, with
// their hashes) it doesn't hold yet, then prunes. open(name, asset, tag)
// is the file's bytes from GitHub (a Response), null when GitHub won't
// give them. attest(sha256) is the attestation bundles GitHub holds for a
// digest (an array of objects), null when it can't say. Returns {copied,
// failed}.
export async function mirror(env, rels, open, now = Date.now, attest = null) {
  const done = { copied: [], failed: [] };
  if (!env.RELEASES) return done;
  const until = now() + BUDGET;
  const tags = [];
  for (const rel of rels) {
    if (!rel || !rel.version || !rel.assets) continue;
    const tag = "v" + rel.version;
    if (tags.includes(tag)) continue;
    tags.push(tag);
    const have = await held(env, tag);
    if (!have) continue;
    for (const [name, a] of Object.entries(rel.assets)) {
      if (!a.sha256 || (have[name] || "").toLowerCase() === a.sha256.toLowerCase()) continue;
      if (now() > until) return done;
      if (await copy(env, tag, name, a, open)) done.copied.push(`${tag}/${name}`);
      else done.failed.push(`${tag}/${name}`);
    }
    if (attest && !(BUNDLES in have) && byVersion(tag, "v" + ATTESTED) >= 0 && now() <= until) {
      if (await keepBundles(env, tag, rel, attest)) done.copied.push(`${tag}/${BUNDLES}`);
      else done.failed.push(`${tag}/${BUNDLES}`);
    }
  }
  const kept = await prune(env, tags);
  // a release the feeds named for one run only (the next tag came minutes
  // later) can leave that run with its files copied and its budget spent;
  // its bundles are filled in from the files R2 holds of it, while kept
  for (const tag of kept) {
    if (!attest || byVersion(tag, "v" + ATTESTED) < 0 || now() > until) continue;
    const have = await held(env, tag);
    if (!have || BUNDLES in have) continue;
    const assets = {};
    for (const [name, sha256] of Object.entries(have)) if (sha256) assets[name] = { sha256 };
    if (!Object.keys(assets).length) continue;
    if (await keepBundles(env, tag, { assets }, attest)) done.copied.push(`${tag}/${BUNDLES}`);
    else done.failed.push(`${tag}/${BUNDLES}`);
  }
  return done;
}

// keepBundles puts every attestation GitHub has for rel's files in R2 as
// <tag>/attestations.jsonl. It writes nothing unless every file has one, so
// the next run asks again rather than keep a list with holes in it.
async function keepBundles(env, tag, rel, attest) {
  const lines = new Set();
  // release CI signs every file in one statement, so the first answer
  // covers the rest: GitHub's API is asked once a release, not once a file
  // (unsigned, it allows 60 an hour to an IP the worker shares)
  const covered = new Set();
  for (const [name, a] of Object.entries(rel.assets)) {
    if (!a.sha256 || covered.has(a.sha256)) continue;
    let got = null;
    try {
      got = await attest(a.sha256);
    } catch (e) {
      console.log("r2 attest: github", tag, name, String(e));
    }
    if (!Array.isArray(got) || !got.length) {
      console.log("r2 attest: none for", tag, name);
      return false;
    }
    for (const b of got) {
      lines.add(JSON.stringify(b));
      for (const h of subjects(b)) covered.add(h);
    }
  }
  if (!lines.size) return false;
  try {
    await env.RELEASES.put(`${tag}/${BUNDLES}`, [...lines].join("\n") + "\n", {
      httpMetadata: { contentType: "application/jsonl", contentDisposition: `attachment; filename="${BUNDLES}"` },
    });
    return true;
  } catch (e) {
    console.log("r2 attest: put", tag, String(e));
    return false;
  }
}

// subjects is the sha256 of each file a Sigstore bundle's statement names.
export function subjects(b) {
  try {
    const st = JSON.parse(atob(b.dsseEnvelope.payload));
    return (st.subject || []).map((x) => x.digest && x.digest.sha256).filter(Boolean);
  } catch {
    return [];
  }
}

async function copy(env, tag, name, a, open) {
  let res = null;
  try {
    res = await open(name, a, tag);
  } catch (e) {
    console.log("r2 copy: github", tag, name, String(e));
  }
  if (!res || !res.ok || !res.body) {
    console.log("r2 copy: github", tag, name, res && res.status);
    return false;
  }
  // R2 takes a stream of a known length: GitHub's own (only when not
  // content-encoded, since fetch decompresses the stream), or the feed's size
  const rawLen = res.headers.get("Content-Encoding") ? 0 : Number(res.headers.get("Content-Length"));
  const length = rawLen > 0 ? rawLen : a.size || 0;
  let body = res.body;
  if (length > 0 && typeof FixedLengthStream === "function") {
    const fixed = new FixedLengthStream(length);
    res.body.pipeTo(fixed.writable).catch(() => {});
    body = fixed.readable;
  }
  const sum = a.sha256.toLowerCase();
  try {
    await env.RELEASES.put(`${tag}/${name}`, body, {
      sha256: sum,
      httpMetadata: { contentType: "application/octet-stream", contentDisposition: `attachment; filename="${name}"` },
      customMetadata: { sha256: sum },
    });
    return true;
  } catch (e) {
    // a hash that isn't the release's is refused here, and nothing kept
    console.log("r2 copy: put", tag, name, String(e));
    return false;
  }
}

// prune deletes every tag but keep and the KEEP newest besides, and
// returns those KEEP newest.
async function prune(env, keep) {
  let tags = [], cursor;
  try {
    do {
      const page = await env.RELEASES.list({ delimiter: "/", cursor });
      tags.push(...page.delimitedPrefixes.map((p) => p.replace(/\/$/, "")));
      cursor = page.truncated ? page.cursor : undefined;
    } while (cursor);
  } catch (e) {
    console.log("r2 prune: list", String(e));
    return [];
  }
  const rest = tags.filter((t) => !keep.includes(t)).sort((a, b) => byVersion(b, a));
  for (const tag of rest.slice(KEEP)) {
    const have = await held(env, tag);
    if (!have) continue;
    const keys = Object.keys(have).map((n) => `${tag}/${n}`);
    try {
      if (keys.length) await env.RELEASES.delete(keys);
    } catch (e) {
      console.log("r2 prune: delete", tag, String(e));
    }
  }
  return rest.slice(0, KEEP);
}

function byVersion(a, b) {
  const pa = a.replace(/^v/, "").split(".").map(Number), pb = b.replace(/^v/, "").split(".").map(Number);
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    const d = (pa[i] || 0) - (pb[i] || 0);
    if (d) return d;
  }
  return 0;
}
