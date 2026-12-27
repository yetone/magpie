// node --test site/: the update feed's notes follow the app's language
// (freecss on Discord). GitHub and the edge cache are stood in for.
import { test } from "node:test";
import assert from "node:assert/strict";
import worker, { served, goTarget, sponsorTarget, tablesAsLines, drawsTables, notes as feedNotes } from "./worker.js";
import { readFileSync } from "node:fs";
import { bucket, sha } from "./r2stub.mjs";
import { ogImage, page as cardPage, titleOf, NAMES } from "./cards.js";

const EN = "### Features\n\n- One thing (#1)\n\n### Install\n\nDownload it.";
const ZH = "### 新功能\n\n- 一件事 (#1)";
const BODIES = {
  "v0.1.3": `${EN}\n\n<!-- lang:zh -->\n\n${ZH}\n`,
  "v0.1.2": "### Fixes\n\n- Older, English alone",
  "v0.1.1": "- first",
};

const store = new Map();
globalThis.caches = {
  default: {
    match: async (req) => (store.has(req.url) ? new Response(store.get(req.url)) : undefined),
    put: async (req, res) => void store.set(req.url, await res.text()),
  },
};
// apiDown stands in for GitHub's API limiting the worker's shared IP (#661);
// pagesDown for github.com itself failing too. seen keeps each API ask's
// headers.
let apiDown = false, pagesDown = false;
// downloadsDown: github.com's download address answering 504 while the
// API serves the same files (2026-11-08)
let downloadsDown = false;
const seen = [];
const SIG64 = "OT7nCVnsnONdQsBC4rfHcpqouwWLfavkbv3FCdPOBjGTBdHTefDVHQdZe8w1T5nOwlvA/S5a2EiI9zC9yOOcBQ==";
const FEED = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <id>tag:github.com,2008:Repository/1/v0.1.3</id>
    <updated>2026-10-03T08:54:51Z</updated>
    <link rel="alternate" type="text/html" href="https://github.com/yetone/magpie-releases/releases/tag/v0.1.3"/>
    <title>magpie v0.1.3</title>
    <content type="html">&lt;h3&gt;Features&lt;/h3&gt;
&lt;ul&gt;
&lt;li&gt;One thing (#1)&lt;/li&gt;
&lt;/ul&gt;
&lt;h3&gt;Install&lt;/h3&gt;
&lt;p&gt;Download it.&lt;/p&gt;
&lt;h3&gt;新功能&lt;/h3&gt;
&lt;ul&gt;
&lt;li&gt;一件事 (#1)&lt;/li&gt;
&lt;/ul&gt;</content>
  </entry>
  <entry>
    <id>tag:github.com,2008:Repository/1/v0.1.2</id>
    <updated>2026-10-02T08:54:51Z</updated>
    <link rel="alternate" type="text/html" href="https://github.com/yetone/magpie-releases/releases/tag/v0.1.2"/>
    <content type="html">&lt;h3&gt;Fixes&lt;/h3&gt;
&lt;ul&gt;
&lt;li&gt;Older, &lt;strong&gt;English&lt;/strong&gt; alone, &lt;code&gt;a &amp;amp;lt; b&lt;/code&gt; &lt;a href=&quot;https://x.dev/&quot;&gt;link&lt;/a&gt;&lt;/li&gt;
&lt;/ul&gt;</content>
  </entry>
</feed>`;
// what the worker sent PostHog
const captured = [];
// what the worker passed on to PostHog for the pages' snippet (relay)
const relayed = [];
globalThis.fetch = async (u, init = {}) => {
  u = String(u);
  if (u === "https://us.i.posthog.com/i/v0/e/") {
    captured.push(JSON.parse(init.body));
    return new Response("{}");
  }
  if (/^https:\/\/us(-assets)?\.i\.posthog\.com\//.test(u)) {
    relayed.push({ u, method: init.method, headers: new Headers(init.headers), body: init.body && (await new Response(init.body).text()) });
    return new Response("relayed");
  }
  if (u.startsWith("https://api.github.com/")) {
    seen.push(new Headers(init.headers));
    if (apiDown) return new Response('{"message":"API rate limit exceeded"}', { status: 403 });
    const asset = u.match(/\/releases\/assets\/(\d+)$/);
    if (asset) {
      if (new Headers(init.headers).get("Accept") !== "application/octet-stream") return Response.json({ id: +asset[1] });
      return new Response(null, { status: 302, headers: { Location: `https://release-assets.githubusercontent.com/a/${asset[1]}?sig=1` } });
    }
  } else if (pagesDown) return new Response("unicorn", { status: 503 });
  if (downloadsDown && u.includes("/releases/download/")) return new Response("", { status: 504 });
  if (u === "https://release-assets.githubusercontent.com/a/2?sig=1") return new Response("abc  magpie-linux-amd64\n");
  if (u === "https://github.com/yetone/magpie-releases/releases/latest")
    return new Response(null, { status: 302, headers: { Location: "https://github.com/yetone/magpie-releases/releases/tag/v0.1.3" } });
  if (u.endsWith("/releases.atom")) return new Response(FEED);
  const gh = (tag) => ({ tag_name: tag, body: BODIES[tag], html_url: "https://github.com/r/" + tag, published_at: "2026-10-01T00:00:00Z", draft: false, prerelease: false, assets: [
      { name: "magpie-linux-amd64", size: 1, browser_download_url: "https://dl/x", url: "https://api.github.com/repos/yetone/magpie-releases/releases/assets/1" },
      { name: "SHA256SUMS", size: 1, browser_download_url: "https://dl/sums", url: "https://api.github.com/repos/yetone/magpie-releases/releases/assets/2" },
      { name: "SHA256SUMS.sig", size: 88, browser_download_url: "https://dl/sig", url: "https://api.github.com/repos/yetone/magpie-releases/releases/assets/3" },
    ] });
  if (u.endsWith("/releases/tags/v0.1.3")) return Response.json(gh("v0.1.3"));
  if (u.endsWith("/releases/latest")) return Response.json(gh("v0.1.3"));
  if (u.includes("/releases?per_page=")) return Response.json(Object.keys(BODIES).map(gh));
  if (u.endsWith("/SHA256SUMS")) return new Response("abc  magpie-linux-amd64\n");
  if (u.endsWith("/SHA256SUMS.sig")) return new Response(SIG64 + "\n");
  return new Response("not found", { status: 404 });
};

const ctx = { waitUntil: (p) => p };
const get = async (path) => {
  const res = await worker.fetch(new Request("https://usemagpie.ai" + path), {}, ctx);
  assert.equal(res.status, 200, path);
  return { body: await res.json(), cc: res.headers.get("Cache-Control") };
};

test("shares: a path no handler knows is a 404, not an exception", async () => {
  for (const p of ["/api/shares/aaaaaaaaaaaaaaaaaaaaaaaaaa/rt/live?t=x", "/api/shares/aaaaaaaaaaaaaaaa/nope", "/api/shares/x/session"]) {
    const res = await worker.fetch(new Request("https://usemagpie.ai" + p, { method: "POST" }), { SHARES_DB: {}, SHARES: {}, LIVE: {}, LIVE_KEY: "k" }, ctx);
    assert.ok(res instanceof Response, p);
    assert.equal(res.status, 404, p);
  }
});

test("latest: the English alone without lang, the Chinese with zh", async () => {
  for (const q of ["", "?lang=en", "?lang=fr"]) {
    const { body, cc } = await get("/api/latest" + q);
    assert.equal(body.version, "0.1.3");
    assert.equal(body.notes, EN, q);
    assert.match(cc, /max-age=/);
  }
  for (const q of ["?lang=zh", "?lang=zh-CN", "?lang=zh_Hans"]) {
    assert.equal((await get("/api/latest" + q)).body.notes, ZH, q);
  }
  // asked in Chinese first, the edge's copy still has both
  assert.equal((await get("/api/latest")).body.notes, EN);
});

// The app checks the signature itself (internal/update/signed.go); the feed
// only carries the signed list and the signature, and never lists the
// signature as a file to download.
test("latest: carries SHA256SUMS and its signature, and the signature is no file", async () => {
  const { body } = await get("/api/latest");
  assert.deepEqual(body.signed, { sums: "abc  magpie-linux-amd64\n", sig: SIG64 });
  assert.deepEqual(Object.keys(body.assets), ["magpie-linux-amd64"]);
});

test("notes: each release in the language, English where it has no Chinese", async () => {
  const zh = (await get("/api/notes?after=0.1.1&upto=0.1.3&lang=zh")).body.releases;
  assert.deepEqual(zh.map((r) => [r.version, r.notes]), [["0.1.3", ZH], ["0.1.2", BODIES["v0.1.2"]]]);
  const en = (await get("/api/notes?after=0.1.1&upto=0.1.3")).body.releases;
  assert.deepEqual(en.map((r) => [r.version, r.notes]), [["0.1.3", EN], ["0.1.2", BODIES["v0.1.2"]]]);
  const again = (await get("/api/notes?after=0.1.1&upto=0.1.3&lang=zh")).body.releases;
  assert.equal(again[0].notes, ZH);
});

test("notes: limit keeps the newest that many up to upto", async () => {
  const two = (await get("/api/notes?upto=0.1.3&limit=2")).body.releases;
  assert.deepEqual(two.map((r) => r.version), ["0.1.3", "0.1.2"]);
  const one = (await get("/api/notes?upto=0.1.2&limit=1")).body.releases;
  assert.deepEqual(one.map((r) => r.version), ["0.1.2"]);
  for (const q of ["", "&limit=0", "&limit=x", "&limit=-1"]) {
    assert.equal((await get("/api/notes?upto=0.1.3" + q)).body.releases.length, 3, q);
  }
});

test("i18n: every string the home page marks has its Chinese, and no other", async () => {
  const { readFile } = await import("node:fs/promises");
  const { LANGS } = await import("./i18n.js");
  const html = await readFile(new URL("./public/index.html", import.meta.url), "utf8");
  const keys = new Set();
  for (const [, k] of html.matchAll(/data-i18n="([^"]+)"/g)) keys.add(k);
  for (const [, pairs] of html.matchAll(/data-i18n-attr="([^"]+)"/g))
    for (const p of pairs.split(",")) keys.add(p.split(":")[1]);
  for (const [lang, { dict }] of Object.entries(LANGS)) {
    assert.deepEqual([...keys].filter((k) => !(k in dict)), [], `${lang} lacks`);
    assert.deepEqual(Object.keys(dict).filter((k) => !keys.has(k)), [], `${lang} has unused`);
  }
});

test("home: / sends a browser that prefers Chinese (Simplified or Traditional), Japanese or German to its page, until a language is picked", async () => {
  const env = { ASSETS: { fetch: async () => new Response("<html></html>", { headers: { "Content-Type": "text/plain" } }) } };
  const home = (headers) => worker.fetch(new Request("https://usemagpie.ai/", { headers }), env, ctx);
  const to = async (headers) => {
    const res = await home(headers);
    assert.match(res.headers.get("Vary") || "", /Accept-Language/);
    return res.status === 302 ? res.headers.get("Location") : null;
  };
  assert.equal(await to({}), null);
  assert.equal(await to({ "Accept-Language": "en-US,en;q=0.9,zh;q=0.8" }), null);
  assert.equal(await to({ "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8" }), "/zh/");
  for (const tag of ["zh-TW", "zh-tw,zh;q=0.9", "zh-HK", "zh-MO", "zh-Hant", "zh-Hant-TW,en;q=0.5"]) assert.equal(await to({ "Accept-Language": tag }), "/zh-tw/", tag);
  for (const tag of ["zh", "zh-SG", "zh-Hans-CN"]) assert.equal(await to({ "Accept-Language": tag }), "/zh/", tag);
  assert.equal(await to({ Cookie: "lang=zh-tw" }), "/zh-tw/");
  assert.equal(await to({ "Accept-Language": "zh-TW", Cookie: "lang=zh" }), "/zh/");
  assert.equal(await to({ "Accept-Language": "zh-CN", Cookie: "lang=zh-tw" }), "/zh-tw/");
  assert.equal(await to({ "Accept-Language": "fr-FR,zh;q=0.5,en;q=0.4" }), "/zh/");
  assert.equal(await to({ "Accept-Language": "en;q=0.2,zh;q=0.8" }), "/zh/");
  assert.equal(await to({ "Accept-Language": "zh-CN", Cookie: "a=b; lang=en" }), null);
  assert.equal(await to({ Cookie: "lang=zh" }), "/zh/");
  assert.equal(await to({ "Accept-Language": "ja-JP,ja;q=0.9,en;q=0.8" }), "/ja/");
  assert.equal(await to({ "Accept-Language": "ja", Cookie: "lang=zh" }), "/zh/");
  assert.equal(await to({ Cookie: "lang=ja" }), "/ja/");
  assert.equal(await to({ "Accept-Language": "de-DE,de;q=0.9,en;q=0.8" }), "/de/");
  assert.equal(await to({ "Accept-Language": "de-AT" }), "/de/");
  assert.equal(await to({ "Accept-Language": "de", Cookie: "lang=en" }), null);
  assert.equal(await to({ Cookie: "lang=de" }), "/de/");
  for (const [from, lang] of [["zh", "zh"], ["de", "de"], ["zh-tw", "zh-tw"], ["zh-TW/", "zh-tw"], ["zh-TW", "zh-tw"]]) {
    const res = await worker.fetch(new Request("https://usemagpie.ai/" + from), env, ctx);
    assert.equal(res.status, 301, from);
    assert.equal(new URL(res.headers.get("Location")).pathname, `/${lang}/`, from);
  }
});

test("docs: the bare docs paths open each language's guide", async () => {
  const env = { ASSETS: { fetch: async () => new Response("asset") } };
  for (const [from, to] of [["/docs", "/docs/start"], ["/docs/zh/", "/docs/zh/start"], ["/docs/ja", "/docs/ja/start"]]) {
    const res = await worker.fetch(new Request("https://usemagpie.ai" + from), env, ctx);
    assert.equal(new URL(res.headers.get("Location"), "https://usemagpie.ai").pathname, to, from);
  }
});

test("site: /favicon.ico goes to the icon the pages link", async () => {
  const env = { ASSETS: { fetch: async () => new Response("asset") } };
  const res = await worker.fetch(new Request("https://usemagpie.ai/favicon.ico"), env, ctx);
  assert.equal(res.status, 301);
  assert.equal(res.headers.get("Location"), "https://usemagpie.ai/favicon.png");
});

test("docs: the MCP hub's old pages go to the MCP router's, keeping the query", async () => {
  const env = { ASSETS: { fetch: async () => new Response("asset") } };
  for (const [from, to] of [["/docs/mcp-hub", "/docs/mcp-router"], ["/docs/mcp-hub.html", "/docs/mcp-router"], ["/docs/zh/mcp-hub/", "/docs/zh/mcp-router"], ["/docs/ja/mcp-hub.html?x=1", "/docs/ja/mcp-router?x=1"]]) {
    const res = await worker.fetch(new Request("https://usemagpie.ai" + from), env, ctx);
    assert.equal(res.status, 301, from);
    const got = new URL(res.headers.get("Location"));
    assert.equal(got.pathname + got.search, to, from);
  }
  const res = await worker.fetch(new Request("https://usemagpie.ai/docs/mcp-router"), env, ctx);
  assert.equal(await res.text(), "asset");
});

// #661: the update window showed no notes while GitHub's API limited the
// worker, and the failure was kept for five minutes.
const ask = (path, env = {}) => worker.fetch(new Request("https://usemagpie.ai" + path), env, ctx);

test("latest: with the API limited, the notes come from the releases feed, kept briefly", async () => {
  store.clear();
  apiDown = true;
  try {
    const res = await ask("/api/latest");
    assert.equal(res.status, 200);
    const body = await res.json();
    assert.equal(body.version, "0.1.3");
    assert.match(body.notes, /One thing \(#1\)/);
    assert.doesNotMatch(body.notes, /一件事/);
    assert.equal(body.assets["magpie-linux-amd64"].sha256, "abc");
    assert.equal(res.headers.get("Cache-Control"), "public, max-age=60");
    const zh = await (await ask("/api/latest?lang=zh")).json();
    assert.match(zh.notes, /^### 新功能\n\n- 一件事 \(#1\)$/);
  } finally {
    apiDown = false;
  }
});

test("notes: with the API limited, the releases feed's notes, in either language", async () => {
  store.clear();
  apiDown = true;
  try {
    const res = await ask("/api/notes?after=0.1.1&upto=0.1.3&lang=zh");
    assert.equal(res.status, 200);
    assert.equal(res.headers.get("Cache-Control"), "public, max-age=60");
    const list = (await res.json()).releases;
    assert.deepEqual(list.map((r) => r.version), ["0.1.3", "0.1.2"]);
    assert.equal(list[0].notes, "### 新功能\n\n- 一件事 (#1)");
    assert.equal(list[1].notes, "### Fixes\n\n- Older, **English** alone, `a &lt; b` [link](https://x.dev/)");
    assert.equal(list[0].url, "https://github.com/yetone/magpie-releases/releases/tag/v0.1.3");
  } finally {
    apiDown = false;
  }
});

test("notes and latest: GitHub failing altogether is an error never kept, then the last whole answer", async () => {
  store.clear();
  apiDown = pagesDown = true;
  try {
    for (const path of ["/api/notes?upto=0.1.3", "/api/latest"]) {
      const res = await ask(path);
      assert.equal(res.status, 503, path);
      assert.equal(res.headers.get("Cache-Control"), "no-store", path);
    }
    // a whole answer once, then GitHub fails again: that one, kept briefly
    apiDown = pagesDown = false;
    assert.equal((await ask("/api/notes?upto=0.1.3")).headers.get("Cache-Control"), "public, max-age=300");
    assert.equal((await ask("/api/latest")).status, 200);
    for (const k of ["https://usemagpie.ai/__v2/releases", "https://usemagpie.ai/__v2/latest"]) store.delete(k);
    apiDown = pagesDown = true;
    const res = await ask("/api/notes?upto=0.1.3");
    assert.equal(res.status, 200);
    assert.equal(res.headers.get("Cache-Control"), "public, max-age=60");
    assert.equal((await res.json()).releases[0].notes, EN);
    const lat = await ask("/api/latest");
    assert.equal(lat.status, 200);
    assert.equal((await lat.json()).notes, EN);
  } finally {
    apiDown = pagesDown = false;
  }
});

test("api: a GITHUB_TOKEN secret is sent to GitHub's API, and none without it", async () => {
  store.clear();
  seen.length = 0;
  await ask("/api/notes?upto=0.1.3", { GITHUB_TOKEN: "ghp_x" });
  assert.equal(seen.at(-1).get("Authorization"), "Bearer ghp_x");
  store.clear();
  await ask("/api/notes?upto=0.1.3");
  assert.equal(seen.at(-1).get("Authorization"), null);
});

test("cache: what an older worker kept, in its own shape, is never read as this one's", async () => {
  store.clear();
  store.set("https://usemagpie.ai/__latest", JSON.stringify({ version: "0.1.1", notes: "", assets: {} }));
  store.set("https://usemagpie.ai/__releases", JSON.stringify([{ version: "0.1.1", notes: "old" }]));
  store.set("https://usemagpie.ai/__v2/latest", JSON.stringify({ version: "0.1.1" }));
  store.set("https://usemagpie.ai/__v2/releases", JSON.stringify([{ version: "0.1.1" }]));
  const notes = await ask("/api/notes?upto=0.1.3");
  assert.equal(notes.status, 200);
  assert.equal((await notes.json()).releases[0].version, "0.1.3");
  const lat = await ask("/api/latest");
  assert.equal(lat.status, 200);
  assert.equal((await lat.json()).version, "0.1.3");
});

test("download: a platform's link goes to that asset of the latest release", async () => {
  const res = await ask("/download/linux");
  assert.equal(res.status, 302);
  assert.equal(res.headers.get("Location"), "https://dl/x");
  assert.equal(res.headers.get("Cache-Control"), "no-store");
  assert.equal((await ask("/download/nothing-like-it")).status, 404);
});

test("download: each link followed is counted, with the platform, the country and a browser or a command", async () => {
  captured.length = 0;
  const req = new Request("https://usemagpie.ai/download/linux", { headers: { "User-Agent": "curl/8.7.1" } });
  req.cf = { country: "BR" };
  assert.equal((await worker.fetch(req, {}, ctx)).status, 302);
  await new Promise((ok) => setTimeout(ok, 0));
  assert.equal(captured.length, 1);
  assert.equal(captured[0].event, "magpie site download");
  assert.deepEqual(captured[0].properties, { link: "linux", file: "magpie-linux-amd64", client: "command", country: "BR", $process_person_profile: false });
  captured.length = 0;
  await worker.fetch(new Request("https://usemagpie.ai/download/linux", { headers: { "User-Agent": "Mozilla/5.0 (Macintosh)" } }), {}, ctx);
  await new Promise((ok) => setTimeout(ok, 0));
  assert.equal(captured[0].properties.client, "browser");
  // a HEAD, or a file the release doesn't have, isn't counted
  captured.length = 0;
  await worker.fetch(new Request("https://usemagpie.ai/download/linux", { method: "HEAD" }), {}, ctx);
  await ask("/download/nothing-like-it");
  await new Promise((ok) => setTimeout(ok, 0));
  assert.deepEqual(captured, []);
});

test("install.sh: each fetch is counted", async () => {
  const env = { ASSETS: { fetch: async () => new Response("#!/bin/sh\n", { headers: { "Content-Type": "text/x-sh" } }) } };
  captured.length = 0;
  const res = await worker.fetch(new Request("https://usemagpie.ai/install.sh", { headers: { "User-Agent": "curl/8.7.1" } }), env, ctx);
  assert.equal(await res.text(), "#!/bin/sh\n");
  await new Promise((ok) => setTimeout(ok, 0));
  assert.equal(captured.length, 1);
  assert.equal(captured[0].event, "magpie site install script");
  assert.equal(captured[0].properties.client, "command");
});

test("relay: the snippet's requests reach PostHog with the visitor's address and without the site's cookies", async () => {
  relayed.length = 0;
  const post = new Request("https://usemagpie.ai/r/e/?ip=0&ver=1.442.1", {
    method: "POST",
    body: "gzipped",
    headers: { Cookie: "lang=zh", "CF-Connecting-IP": "203.0.113.7", "Content-Type": "text/plain", "User-Agent": "Mozilla/5.0" },
  });
  assert.equal(await (await worker.fetch(post, {}, ctx)).text(), "relayed");
  await worker.fetch(new Request("https://usemagpie.ai/r/static/array.js"), {}, ctx);
  await worker.fetch(new Request("https://usemagpie.ai/r/array/phc_x/config.js"), {}, ctx);
  await worker.fetch(new Request("https://usemagpie.ai/r/flags/?v=2"), {}, ctx);
  assert.deepEqual(relayed.map((r) => r.u), [
    "https://us.i.posthog.com/e/?ip=0&ver=1.442.1",
    "https://us-assets.i.posthog.com/static/array.js",
    "https://us-assets.i.posthog.com/array/phc_x/config.js",
    "https://us.i.posthog.com/flags/?v=2",
  ]);
  const [e] = relayed;
  assert.equal(e.method, "POST");
  assert.equal(e.body, "gzipped");
  assert.equal(e.headers.get("X-Forwarded-For"), "203.0.113.7");
  assert.equal(e.headers.get("Cookie"), null);
  assert.equal(e.headers.get("User-Agent"), "Mozilla/5.0");
});


test("docs: an English docs page sends a browser that prefers Chinese or Japanese to its own, until a language is picked", async () => {
  const have = new Set(["/docs/start", "/docs/zh/start", "/docs/ja/start", "/docs/only-en"]);
  const env = { ASSETS: { fetch: async (r) => new Response(have.has(new URL(r.url).pathname) ? "<html></html>" : "nf", { status: have.has(new URL(r.url).pathname) ? 200 : 404, headers: { "Content-Type": "text/plain" } }) } };
  const to = async (path, headers) => {
    const res = await worker.fetch(new Request("https://usemagpie.ai" + path, { headers }), env, ctx);
    assert.match(res.headers.get("Vary") || "", /Accept-Language/);
    return res.status === 302 ? res.headers.get("Location") : res.status;
  };
  assert.equal(await to("/docs/start", {}), 200);
  assert.equal(await to("/docs/start", { "Accept-Language": "en-US,en;q=0.9,zh;q=0.8" }), 200);
  assert.equal(await to("/docs/start", { "Accept-Language": "zh-CN,zh;q=0.9" }), "/docs/zh/start");
  assert.equal(await to("/docs/start", { "Accept-Language": "zh-TW" }), "/docs/zh/start");
  assert.equal(await to("/docs/start", { Cookie: "lang=zh-tw" }), "/docs/zh/start");
  assert.equal(await to("/docs/start?omarchy=1", { "Accept-Language": "ja-JP" }), "/docs/ja/start?omarchy=1");
  assert.equal(await to("/docs/start", { "Accept-Language": "zh-CN", Cookie: "lang=en" }), 200);
  assert.equal(await to("/docs/start", { Cookie: "lang=ja" }), "/docs/ja/start");
  // German has no docs: English
  assert.equal(await to("/docs/start", { "Accept-Language": "de-DE" }), 200);
  // a page not written in Chinese yet
  assert.equal(await to("/docs/only-en", { "Accept-Language": "zh-CN" }), 200);
  // a language's own page is never moved
  const res = await worker.fetch(new Request("https://usemagpie.ai/docs/zh/start", { headers: { Cookie: "lang=en" } }), env, ctx);
  assert.equal(res.status, 200);
});

// /api/partners is partners.js, cached ten minutes; every entry keeps the
// rules the app checks (internal/provider/partners.go), so none is dropped
// there unseen.
test("partners", async () => {
  const { PARTNERS } = await import("./partners.js");
  const res = await ask("/api/partners");
  assert.equal(res.status, 200);
  assert.equal(res.headers.get("Cache-Control"), "public, max-age=600");
  const { partners } = await res.json();
  assert.deepEqual(partners, served(PARTNERS, Date.now()));
  // each kind, the add sheet's and the Plugins page's, at most 12
  assert(partners.filter((p) => !p.plugin).length <= 12);
  assert(partners.filter((p) => p.plugin).length <= 12);
  const ids = new Set();
  for (const p of PARTNERS) {
    assert.match(p.id, /^[a-z0-9][a-z0-9-]{1,40}$/, p.id);
    assert(!ids.has(p.id), p.id + " twice");
    ids.add(p.id);
    assert(p.name?.trim(), p.id + " has no name");
    if (p.plugin) {
      // a plugin's partner: an npm package's name and no endpoint
      assert.match(p.plugin, /^(@[a-z0-9][a-z0-9._~-]*\/)?[a-z0-9][a-z0-9._~-]*$/, p.id + ": " + p.plugin);
      assert(p.plugin.length <= 214, p.id);
      assert(!p.chat && !p.responses && !p.anthropic && !p.regions, p.id + " is a plugin's partner with an endpoint");
    } else assert(p.chat || p.responses || p.anthropic || p.regions?.length, p.id + " has no endpoint");
    const urls = [p.chat, p.responses, p.anthropic, p.website, p.keysUrl, p.iconUrl, ...(p.regions || []).flatMap((r) => [r.chat, r.responses, r.anthropic, r.keysUrl, r.website])];
    for (const u of urls.filter(Boolean)) assert.equal(new URL(u).protocol, "https:", p.id + ": " + u);
    for (const t of [p.from, p.until].filter(Boolean)) assert(!isNaN(Date.parse(t)), p.id + ": " + t);
  }
});

// The website and key links the app gets go through /go, which counts the
// click and sends the browser on; one whose term ended leaves the list but
// its links, kept in the providers added from it, still go.
const LIST = [
  { id: "acme", name: "Acme", chat: "https://api.acme.example/v1", website: "https://acme.example/", keysUrl: "https://acme.example/keys", iconUrl: "https://acme.example/i.png",
    regions: [{ id: "cn", name: "China", chat: "https://cn.acme.example/v1", keysUrl: "https://cn.acme.example/keys" }, { id: "us east", name: "US", chat: "https://us.acme.example/v1" }] },
  { id: "plain", name: "Plain", chat: "https://api.plain.example/v1" },
  { id: "gone", name: "Gone", chat: "https://api.gone.example/v1", keysUrl: "https://gone.example/keys", until: "2026-01-01T00:00:00Z" },
];
const NOW = Date.parse("2026-10-10T00:00:00Z");

test("partners: links go through /go", () => {
  const out = served(LIST, NOW);
  assert.deepEqual(out.map((p) => p.id), ["acme", "plain"]);
  const [acme, plain] = out;
  assert.equal(acme.website, "https://usemagpie.ai/go/acme/site");
  assert.equal(acme.keysUrl, "https://usemagpie.ai/go/acme/keys");
  assert.equal(acme.iconUrl, LIST[0].iconUrl);
  assert.equal(acme.chat, LIST[0].chat);
  assert.equal(acme.regions[0].keysUrl, "https://usemagpie.ai/go/acme/keys/cn");
  assert.equal(acme.regions[0].website, undefined);
  // the editor names a /go website by the host it sends the browser to
  assert.equal(acme.siteHost, "acme.example");
  assert.equal(acme.regions[0].siteHost, undefined);
  assert.equal(plain.siteHost, undefined);
  assert.equal(acme.regions[1].keysUrl, undefined);
  assert.deepEqual(plain, LIST[1]);
  // partners.js itself is left as it is
  assert.equal(LIST[0].keysUrl, "https://acme.example/keys");
  assert.equal(served([{ ...LIST[0], until: "2026-10-10T00:00:01Z" }], NOW).length, 1);
});

// a plugin's partner is served as the rest: its website a /go link that
// counts the click, its package as it is
test("partners: a plugin's partner", () => {
  const notes = { id: "notes", name: "Notes", plugin: "@notes/magpie-sync", website: "https://notes.example/?aff=1", iconUrl: "https://notes.example/i.png", notes: { en: "Notes" } };
  const [p] = served([notes], NOW);
  assert.equal(p.plugin, "@notes/magpie-sync");
  assert.equal(p.website, "https://usemagpie.ai/go/notes/site");
  assert.equal(p.siteHost, "notes.example");
  assert.equal(goTarget([notes], "notes", "site"), "https://notes.example/?aff=1&ref=magpie");
  assert.equal(goTarget([notes], "notes", "keys"), "");
});

test("partners: /go sends the browser on, saying it came from magpie", () => {
  assert.equal(goTarget(LIST, "acme", "keys"), "https://acme.example/keys?ref=magpie");
  assert.equal(goTarget(LIST, "acme", "site"), "https://acme.example/?ref=magpie");
  assert.equal(goTarget(LIST, "acme", "keys", "cn"), "https://cn.acme.example/keys?ref=magpie");
  // a region without its own page has the partner's
  assert.equal(goTarget(LIST, "acme", "keys", "us east"), "https://acme.example/keys?ref=magpie");
  assert.equal(goTarget(LIST, "acme", "site", "cn"), "https://acme.example/?ref=magpie");
  // ended, still goes
  assert.equal(goTarget(LIST, "gone", "keys"), "https://gone.example/keys?ref=magpie");
  // the partner's own query and fragment stay; its own ref is its referral code and stays as it is
  const own = [{ id: "own", keysUrl: "https://own.example/keys?aff=7#signup", website: "https://own.example/?ref=abc" }];
  assert.equal(goTarget(own, "own", "keys"), "https://own.example/keys?aff=7&ref=magpie#signup");
  assert.equal(goTarget(own, "own", "site"), "https://own.example/?ref=abc");
  for (const [id, what, region] of [["nobody", "keys"], ["acme", "chat"], ["acme", "keys", "mars"], ["plain", "keys"], ["acme", "constructor"]])
    assert.equal(goTarget(LIST, id, what, region), "", [id, what, region].join(" "));
});

test("partners: /go counts the click", async () => {
  const { PARTNERS } = await import("./partners.js");
  const p = PARTNERS.find((x) => x.keysUrl || x.website);
  if (!p) {
    // nobody listed: every /go is not found, and nothing is sent
    captured.length = 0;
    for (const path of ["/go/acme/keys", "/go/%E0/keys", "/go/"]) assert.equal((await ask(path)).status, 404, path);
    assert.deepEqual(captured, []);
    return;
  }
  const what = p.keysUrl ? "keys" : "site";
  captured.length = 0;
  const res = await worker.fetch(new Request("https://usemagpie.ai/go/" + p.id + "/" + what), {}, ctx);
  assert.equal(res.status, 302);
  assert.equal(res.headers.get("Location"), goTarget(PARTNERS, p.id, what));
  assert.equal(new URL(res.headers.get("Location")).searchParams.has("ref"), true);
  await Promise.resolve();
  assert.equal(captured.length, 1);
  assert.equal(captured[0].event, "magpie partner go");
  assert.equal(captured[0].properties.id, p.id);
  assert.equal(captured[0].properties.what, what);
  assert.equal(captured[0].properties.$process_person_profile, false);
  assert.equal(captured[0].properties.slot, p.plugin ? "plugins" : "providers");
  // a HEAD goes on but isn't counted
  captured.length = 0;
  const head = await worker.fetch(new Request("https://usemagpie.ai/go/" + p.id + "/" + what, { method: "HEAD" }), {}, ctx);
  assert.equal(head.status, 302);
  assert.deepEqual(captured, []);
  assert.equal((await ask("/go/nobody-at-all/keys")).status, 404);
  assert.equal((await ask("/go/%E0/keys")).status, 404);
});

test("partners: the list's fetches are counted, one in ten", async () => {
  const { PARTNERS } = await import("./partners.js");
  const anyLive = PARTNERS.some((p) => (!p.from || Date.parse(p.from) <= Date.now()) && (!p.until || Date.now() < Date.parse(p.until)));
  const random = Math.random;
  try {
    for (const [r, sent] of [[0.05, anyLive], [0.5, false]]) {
      Math.random = () => r;
      captured.length = 0;
      const res = await ask("/api/partners");
      assert.equal(res.status, 200);
      await new Promise((ok) => setTimeout(ok, 0));
      assert.equal(captured.length, sent ? 1 : 0, "random " + r);
      if (sent) {
        assert.equal(captured[0].event, "magpie partners fetch");
        assert.equal(captured[0].properties.weight, 10);
      }
    }
  } finally {
    Math.random = random;
  }
});

// /api/icon fetches a picture for the app so its host sees Cloudflare, not
// the user: nothing of the asker's request goes on, and only a picture
// comes back.
test("icon proxy passes on a picture and nothing of the asker", async () => {
  const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3]);
  const was = globalThis.fetch;
  const asked = [];
  globalThis.fetch = async (u, init = {}) => {
    asked.push({ u: String(u), init });
    if (String(u) === "https://author.example/logo.png") return new Response(PNG);
    if (String(u) === "https://author.example/page") return new Response("<html><script>x</script></html>");
    if (String(u) === "https://author.example/big.png") return new Response(new Uint8Array(2 << 20).fill(0x89));
    if (String(u) === "https://author.example/gone.png") return new Response("no", { status: 404 });
    throw new Error("a test reached " + u); // never the real network
  };
  try {
    const req = new Request("https://usemagpie.ai/api/icon?url=" + encodeURIComponent("https://author.example/logo.png"), {
      headers: { Cookie: "lang=zh", "User-Agent": "magpie/0.1.1168", "X-Forwarded-For": "203.0.113.9", "CF-Connecting-IP": "203.0.113.9" },
    });
    const res = await worker.fetch(req, {}, { waitUntil() {} });
    assert.equal(res.status, 200);
    assert.equal(res.headers.get("Content-Type"), "image/png");
    assert.deepEqual(new Uint8Array(await res.arrayBuffer()), PNG);
    const sent = asked.find((a) => a.u === "https://author.example/logo.png");
    const h = new Headers(sent.init.headers);
    assert.deepEqual([...h.keys()].sort(), ["accept", "user-agent"]);
    assert.doesNotMatch(h.get("user-agent"), /0\.1\.1168/);

    const ask = async (u) => (await worker.fetch(new Request("https://usemagpie.ai/api/icon?url=" + encodeURIComponent(u)), {}, { waitUntil() {} })).status;
    assert.equal(await ask("https://author.example/page"), 415);
    assert.equal(await ask("https://author.example/big.png"), 413);
    assert.equal(await ask("https://author.example/gone.png"), 502);
    assert.equal(await ask("http://author.example/logo.png"), 400);
    assert.equal(await ask("https://u:p@author.example/logo.png"), 400);
    assert.equal(await ask("https://author.example:8443/logo.png"), 400);
    assert.equal(await ask("not a url"), 400);
    assert.equal(await ask("https://usemagpie.ai/api/icon?url=x"), 400);
    assert.equal(await ask("https://www.usemagpie.ai/logo.png"), 400);
    assert.ok(asked.every((a) => !new URL(a.u).hostname.endsWith("usemagpie.ai")), "the worker asked itself");
  } finally {
    globalThis.fetch = was;
  }
});

test("sponsors: /go/<id>/home and /readme send the browser to the sponsor's own link, counted per place", async () => {
  const { SPONSORS } = await import("./sponsors.js");
  const list = [{ id: "acme", home: "https://acme.example/r/HOME", readme: "https://acme.example/r/README?x=1" }, { id: "solo", home: "https://solo.example/" }];
  assert.equal(sponsorTarget(list, "acme", "home"), "https://acme.example/r/HOME");
  assert.equal(sponsorTarget(list, "acme", "readme"), "https://acme.example/r/README?x=1");
  for (const [id, where] of [["solo", "readme"], ["acme", "keys"], ["acme", "id"], ["nobody", "home"]])
    assert.equal(sponsorTarget(list, id, where), "", id + " " + where);
  for (const s of SPONSORS) {
    for (const where of ["home", "readme"]) {
      if (!s[where]) continue;
      assert.equal(new URL(s[where]).protocol, "https:");
      captured.length = 0;
      const res = await worker.fetch(new Request(`https://usemagpie.ai/go/${s.id}/${where}`), {}, ctx);
      assert.equal(res.status, 302);
      assert.equal(res.headers.get("Location"), s[where]);
      await Promise.resolve();
      assert.equal(captured.length, 1);
      assert.equal(captured[0].event, "magpie sponsor go");
      assert.equal(captured[0].properties.id, s.id);
      assert.equal(captured[0].properties.where, where);
      // a HEAD goes on but isn't counted
      captured.length = 0;
      assert.equal((await worker.fetch(new Request(`https://usemagpie.ai/go/${s.id}/${where}`, { method: "HEAD" }), {}, ctx)).status, 302);
      assert.deepEqual(captured, []);
    }
    assert.equal((await ask(`/go/${s.id}/home/x`)).status, 404);
  }
  assert.equal((await ask("/go/nobody-at-all/home")).status, 404);
});

test("sponsors: the home page and the READMEs link every sponsor through /go", async () => {
  const { readFileSync } = await import("node:fs");
  const { SPONSORS } = await import("./sponsors.js");
  const pages = { home: [new URL("./public/index.html", import.meta.url)], readme: [new URL("../README.md", import.meta.url), new URL("../README.zh-CN.md", import.meta.url)] };
  for (const [where, files] of Object.entries(pages))
    for (const f of files) {
      const text = readFileSync(f, "utf8");
      for (const s of SPONSORS) {
        if (s[where]) assert.equal(text.includes(s[where]), false, `${f.pathname} links ${s.id} directly`);
        // the home page links its own /go; a README, on GitHub, the site's
        const go = (where === "home" ? "" : "https://usemagpie.ai") + `/go/${s.id}/${where}`;
        // as an <a href> or a Markdown link (Kimi's thanks line, e6b9d1199)
        if (text.includes(`/go/${s.id}/`)) assert.ok(s[where] && (text.includes(`href="${go}"`) || text.includes(`](${go})`)), `${f.pathname}: ${go}`);
      }
    }
  const home = readFileSync(pages.home[0], "utf8");
  for (const s of SPONSORS.filter((s) => s.home)) assert.equal(home.includes(`href="/go/${s.id}/home"`), !s.homeEnded, s.id);
});

// The home page's own script, run with a stand-in page;
// site/sponsors.browser.mjs runs it in real browsers.
test("sponsors: a home card is counted once when half of it has come on screen, and never without PostHog", async () => {
  const { readFileSync } = await import("node:fs");
  const vm = await import("node:vm");
  const { SPONSORS } = await import("./sponsors.js");
  const html = readFileSync(new URL("./public/index.html", import.meta.url), "utf8");
  const scripts = [...html.matchAll(/<script>([\s\S]*?)<\/script>/g)].map((m) => m[1]).filter((s) => s.includes("magpie sponsor shown"));
  assert.equal(scripts.length, 1);
  const cards = [...html.matchAll(/<a class="card" href="([^"]+)"/g)].map((m) => ({ getAttribute: (a) => (a === "href" ? m[1] : null) }));
  const run = (loaded) => {
    const page = { sent: [], watched: new Set() };
    const posthog = loaded ? { capture: (event, props) => page.sent.push([event, { ...props }]) } : undefined;
    const context = {
      addEventListener: (type, f) => { if (type === "DOMContentLoaded") page.ready = f; },
      document: { querySelectorAll: (sel) => (sel === ".sponsor .card" ? cards : []) },
      IntersectionObserver: class {
        constructor(f, opts) { page.tell = f; assert.equal(opts.threshold, 0.5); }
        observe(c) { page.watched.add(c); }
        unobserve(c) { page.watched.delete(c); }
      },
    };
    context.window = context;
    vm.runInNewContext(scripts[0], context);
    // the worker adds PostHog's snippet below this script
    context.posthog = posthog;
    page.ready();
    return page;
  };
  const page = run(true);
  assert.equal(page.watched.size, cards.length);
  // an observer's first call names every card, one that only peeks in too
  page.tell(cards.map((target) => ({ target, isIntersecting: true, intersectionRatio: 0.2 })));
  assert.deepEqual(page.sent, []);
  for (const target of cards) page.tell([{ target, isIntersecting: true, intersectionRatio: 0.5 }]);
  const live = SPONSORS.filter((s) => s.home && !s.homeEnded).map((s) => s.id);
  assert.deepEqual(page.sent.map(([event, props]) => [event, props.where]), live.map(() => ["magpie sponsor shown", "home"]));
  assert.deepEqual(page.sent.map(([, props]) => props.id).sort(), live.sort());
  assert.equal(page.watched.size, 0, "a card that was counted is still watched");
  // Do Not Track, Global Privacy Control: there is no window.posthog
  assert.equal(run(false).watched.size, 0);
});

// HTMLRewriter is Cloudflare's; this stands in for the two uses here: a
// selector's inner content set, and the body appended to
class FakeRewriter {
  constructor() { this.h = []; }
  on(sel, h) { this.h.push([sel, h]); return this; }
  transform(res) {
    const hs = this.h;
    return new Response(new ReadableStream({
      async start(c) {
        let t = await res.text();
        for (const [sel, h] of hs) {
          let inner, tail = "";
          const tag = (t.match(new RegExp(`<${sel}\\b[^>]*>`)) || [""])[0];
          h.element({ setInnerContent: (x) => (inner = x), append: (x) => (tail += x), hasAttribute: (n) => new RegExp(`\\s${n}[\\s=>]`).test(tag) });
          if (sel === "#wall" && inner !== undefined) t = t.replace(/(<div id="wall">)[\s\S]*?(<\/div>)/, (_, a, b) => a + inner + b);
          if (sel === "body") t = t.replace("</body>", tail + "</body>");
        }
        c.enqueue(new TextEncoder().encode(t));
        c.close();
      },
    }), res);
  }
}

test("contributors: each language's page gets its own table, and keeps its line without one", async () => {
  const { readFileSync } = await import("node:fs");
  const { renderWall } = await import("./credits.mjs");
  const data = { people: [{ name: "packinggoodsllc_07668", via: ["Discord"], releases: [{ v: "0.1.2581", what: ["a contributors page"] }] }] };
  const page = (p) => new URL(`./public${p}.html`, import.meta.url);
  let fragments = true;
  const asked = [];
  const env = {
    ASSETS: {
      fetch: async (r) => {
        const p = new URL(r.url).pathname.replace(/\.html$/, "");
        asked.push(p);
        const m = p.match(/^\/contributors\/(en|zh|ja)$/);
        if (m) return fragments ? new Response(renderWall(data, m[1]), { headers: { "Content-Type": "text/html" } }) : new Response("nf", { status: 404 });
        // nothing else of the wall: a checkout the site was deployed from
        // has the built one on disk
        if (p.startsWith("/contributors/")) return new Response("nf", { status: 404 });
        try { return new Response(readFileSync(page(p), "utf8"), { headers: { "Content-Type": "text/html; charset=utf-8" } }); } catch { return new Response("nf", { status: 404 }); }
      },
    },
  };
  const was = globalThis.HTMLRewriter;
  globalThis.HTMLRewriter = FakeRewriter;
  try {
    const get = async (path) => (await worker.fetch(new Request(`https://usemagpie.ai${path}`, { headers: { Cookie: "lang=en" } }), env, ctx)).text();
    for (const [path, lang, head] of [["/docs/contributors", "en", "What came of it"], ["/docs/zh/contributors", "zh", "带来的改动"], ["/docs/ja/contributors.html", "ja", "そこから生まれた"]]) {
      const html = await get(path);
      assert.match(html, /<div id="wall"><div class="cw-find" hidden [^>]*><input id="cw-q" [^>]*><span class="cw-n" aria-live="polite"><\/span><\/div><div class="table-wrap cw-wrap" data-no-record><div class="cw-part" style="--h:\d+px"><table class="cw"><colgroup><col class="cw-c1"><col><\/colgroup><thead>/, path);
      // the table and the replay stay out of session recordings
      assert.ok(html.includes('<div id="replay" class="replay" data-no-record hidden>'), path);
      assert.ok(html.includes('blockSelector:"[data-no-record]"'), path);
      // the finder's script, and the row a link lands on
      assert.ok(html.includes('<script src="/wall.js"></script>'), `${path} loads the finder`);
      assert.ok(html.includes('<tr id="packinggoodsllc_07668">'), path);
      assert.ok(html.includes(head), `${path} has the ${lang} table`);
      assert.ok(html.includes("packinggoodsllc_07668") && html.includes("v0.1.2581"), path);
      assert.match(html, /posthog\.init\(/, `${path} keeps the analytics`);
      assert.doesNotMatch(html, /cloudflareinsights/, `${path} leaves Cloudflare's beacon to Cloudflare`);
    }
    fragments = false;
    const bare = await get("/docs/zh/contributors");
    assert.ok(!bare.includes('<table class="cw">'));
    assert.match(bare, /<div id="wall"><p>名单在每次部署网站时/);
    // no other page asks for a table
    asked.length = 0;
    await get("/docs/start");
    assert.deepEqual(asked, ["/docs/start"]);
  } finally {
    globalThis.HTMLRewriter = was;
  }
});

test("contributors: prefers the lean head fragment by default, and serves the full static table on ?all=1", async () => {
  const { readFileSync } = await import("node:fs");
  const { renderWall, renderWallHead } = await import("./credits.mjs");
  const data = { people: Array.from({ length: 35 }, (_, i) => ({ name: `user${i}`, via: ["GitHub"], github: `user${i}`, releases: [{ v: "0.1.1", what: ["fix"] }] })) };
  const page = (p) => new URL(`./public${p}.html`, import.meta.url);
  const env = {
    ASSETS: {
      fetch: async (r) => {
        const p = new URL(r.url).pathname.replace(/\.html$/, "");
        const hm = p.match(/^\/contributors\/(en|zh|ja)-head$/);
        if (hm) return new Response(renderWallHead(data, hm[1]), { headers: { "Content-Type": "text/html" } });
        const fm = p.match(/^\/contributors\/(en|zh|ja)$/);
        if (fm) return new Response(renderWall(data, fm[1]), { headers: { "Content-Type": "text/html" } });
        try { return new Response(readFileSync(page(p), "utf8"), { headers: { "Content-Type": "text/html; charset=utf-8" } }); } catch { return new Response("nf", { status: 404 }); }
      },
    },
  };
  const was = globalThis.HTMLRewriter;
  globalThis.HTMLRewriter = FakeRewriter;
  try {
    const get = async (path) => (await worker.fetch(new Request(`https://usemagpie.ai${path}`, { headers: { Cookie: "lang=en" } }), env, ctx)).text();
    const lean = await get("/docs/zh/contributors");
    assert.ok(lean.includes('data-wall="/contributors/wall.json"'));
    assert.ok(lean.includes('rel="preload" href="/contributors/wall.json"'));
    assert.ok(lean.includes('rel="preload" href="/contributors/replay.json"'));
    assert.equal((lean.match(/<tr id="/g) || []).length, 30);
    const full = await get("/docs/zh/contributors?all=1");
    assert.ok(!full.includes('data-wall="/contributors/wall.json"'));
    assert.equal((full.match(/<tr id="/g) || []).length, 35);
  } finally {
    globalThis.HTMLRewriter = was;
  }
});

test("contributors: the pages say how to be left off, and every docs footer links them", async () => {
  const { readFileSync, readdirSync } = await import("node:fs");
  const dir = (d) => new URL(`./public/docs/${d}`, import.meta.url);
  for (const [pre, file] of [["/docs/", "contributors.html"], ["/docs/zh/", "zh/contributors.html"], ["/docs/ja/", "ja/contributors.html"]]) {
    const html = readFileSync(dir(file), "utf8");
    assert.match(html, /<div id="wall">/, file);
    assert.ok(html.includes("site/contributors-exclude.txt"), file);
    for (const l of ["en", "zh", "ja"]) assert.ok(html.includes(`hreflang="${l}" href="https://usemagpie.ai/docs/${l === "en" ? "" : l + "/"}contributors"`), `${file} ${l}`);
    assert.ok(!/privacy" hreflang=|og:url" content="[^"]*privacy/.test(html), `${file} still points at the page it was made from`);
  }
  for (const sub of ["", "zh/", "ja/"]) {
    const pre = `/docs/${sub}`;
    for (const f of readdirSync(dir(sub)).filter((f) => f.endsWith(".html"))) {
      const foot = readFileSync(dir(sub + f), "utf8").split("<footer")[1];
      assert.ok(foot.includes(`<a href="${pre}contributors">`), `${sub}${f}'s footer`);
    }
  }
  assert.ok(readFileSync(new URL("./public/index.html", import.meta.url), "utf8").includes('<a href="/docs/contributors" data-i18n="foot.contrib">'));
});

test("seo: the sitemap lists the home pages and every docs page, each its own canonical", async () => {
  const { readFile, readdir } = await import("node:fs/promises");
  const { LANGS } = await import("./i18n.js");
  const pub = new URL("./public/", import.meta.url);
  const xml = await readFile(new URL("sitemap.xml", pub), "utf8");
  const listed = [...xml.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]);
  const want = ["https://usemagpie.ai/", ...Object.keys(LANGS).map((l) => `https://usemagpie.ai/${l}/`)];
  for (const dir of ["docs/", "docs/zh/", "docs/ja/"])
    for (const f of (await readdir(new URL(dir, pub))).filter((f) => f.endsWith(".html")).sort())
      want.push(`https://usemagpie.ai/${dir}${f.slice(0, -5)}`);
  assert.deepEqual([...listed].sort(), [...want].sort());
  const home = await readFile(new URL("index.html", pub), "utf8");
  assert.match(home, /<link rel="canonical" data-i18n-attr="href:meta.url" href="https:\/\/usemagpie.ai\/">/);
  for (const [l, { dict }] of Object.entries(LANGS)) assert.equal(dict["meta.url"], `https://usemagpie.ai/${l}/`);
  for (const u of listed.filter((u) => u.includes("/docs/"))) {
    const html = await readFile(new URL(u.slice("https://usemagpie.ai/".length) + ".html", pub), "utf8");
    const canon = [...html.matchAll(/<link rel="canonical" href="([^"]+)">/g)].map((m) => m[1]);
    assert.deepEqual(canon, [u], `${u} canonical`);
    assert.ok(html.includes(`<link rel="alternate" hreflang="x-default" href="https://usemagpie.ai/docs/${u.split("/").pop()}">`), `${u} x-default`);
    assert.ok(!/name="robots" content="[^"]*noindex/.test(html), `${u} is noindex`);
    // every alternate is a page that exists, so none is listed as a 404
    for (const [, alt] of html.matchAll(/<link rel="alternate" hreflang="[a-z-]+" href="([^"]+)">/g))
      assert.ok(listed.includes(alt), `${u}: ${alt}`);
  }
});

test("seo: sitemap.xml is current, and each docs page's lastmod moves only when the page changes", async () => {
  const { readFile, writeFile, mkdtemp, cp, rm } = await import("node:fs/promises");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const { pathToFileURL } = await import("node:url");
  const { build } = await import("./sitemap.mjs");
  const pub = new URL("./public/", import.meta.url);
  const xml = await readFile(new URL("sitemap.xml", pub), "utf8");
  // a stale sitemap builds with today's date on what changed, so it differs
  assert.equal(xml, (await build("1999-01-01")).xml, "public/sitemap.xml is stale: run `node llms-full.mjs` in site/");
  assert.equal(await readFile(new URL("./sitemap-dates.tsv", import.meta.url), "utf8"), (await build("1999-01-01")).dates);
  for (const m of xml.matchAll(/<loc>(https:\/\/usemagpie\.ai\/docs\/[^<]+)<\/loc>(<lastmod>[^<]*<\/lastmod>)?/g))
    assert.match(m[2] ?? "", /^<lastmod>\d{4}-\d{2}-\d{2}<\/lastmod>$/, `${m[1]} has no lastmod`);

  // in a copy of site/: an edited page, and only it, takes the new day
  const tmp = await mkdtemp(join(tmpdir(), "sitemap-"));
  try {
    for (const f of ["sitemap.mjs", "sitemap-dates.tsv"]) await cp(new URL(f, import.meta.url), join(tmp, f));
    await cp(new URL("./public/docs", import.meta.url), join(tmp, "public/docs"), { recursive: true });
    await cp(new URL("./public/index.html", import.meta.url), join(tmp, "public/index.html"));
    const copy = await import(pathToFileURL(join(tmp, "sitemap.mjs")).href);
    await writeFile(join(tmp, "public/docs/start.html"), (await readFile(join(tmp, "public/docs/start.html"), "utf8")) + "\n");
    const { xml: after } = await copy.build("2099-12-31");
    const moved = [...after.matchAll(/<loc>([^<]+)<\/loc><lastmod>2099-12-31</g)].map((m) => m[1]);
    assert.deepEqual(moved, ["https://usemagpie.ai/docs/start"]);
  } finally {
    await rm(tmp, { recursive: true, force: true });
  }
});

test("seo: indexnow.mjs sends the pages changed since a day, under the key the site serves", async () => {
  const { readFile } = await import("node:fs/promises");
  const { key, urls, body } = await import("./indexnow.mjs");
  const k = await key();
  assert.equal((await readFile(new URL(`./public/${k}.txt`, import.meta.url), "utf8")).trim(), k);
  const xml = "<url><loc>https://usemagpie.ai/</loc></url>\n<url><loc>https://usemagpie.ai/docs/a</loc><lastmod>2026-12-01</lastmod></url>\n<url><loc>https://usemagpie.ai/docs/b</loc><lastmod>2026-12-12</lastmod></url>";
  assert.deepEqual(urls(xml, "2026-12-12"), ["https://usemagpie.ai/docs/b"]);
  assert.deepEqual(urls(xml, "2026-12-01"), ["https://usemagpie.ai/docs/a", "https://usemagpie.ai/docs/b"]);
  assert.equal(urls(xml, "all").length, 3);
  assert.deepEqual(body(k, ["u"]), { host: "usemagpie.ai", key: k, keyLocation: `https://usemagpie.ai/${k}.txt`, urlList: ["u"] });
});

test("seo: robots.txt names the sitemap and keeps crawlers off the counted links", async () => {
  const { readFile } = await import("node:fs/promises");
  const txt = await readFile(new URL("./public/robots.txt", import.meta.url), "utf8");
  assert.match(txt, /^Sitemap: https:\/\/usemagpie.ai\/sitemap.xml$/m);
  for (const p of ["/api/", "/go/", "/r/", "/download"]) assert.match(txt, new RegExp(`^Disallow: ${p}$`, "m"));
});

test("seo: llms.txt lists every English docs page and links only to listed pages", async () => {
  const { readFile, readdir } = await import("node:fs/promises");
  const pub = new URL("./public/", import.meta.url);
  const txt = await readFile(new URL("llms.txt", pub), "utf8");
  const xml = await readFile(new URL("sitemap.xml", pub), "utf8");
  const listed = new Set([...xml.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]));
  assert.match(txt, /^# magpie\n\n> /);
  const links = [...txt.matchAll(/\]\((https:\/\/usemagpie\.ai\/[^)]*)\)/g)].map((m) => m[1]);
  for (const u of links) assert.ok(listed.has(u), `llms.txt links ${u}, which the sitemap doesn't list`);
  const docs = (await readdir(new URL("docs/", pub))).filter((f) => f.endsWith(".html") && f !== "contributors.html");
  for (const f of docs) assert.ok(links.includes(`https://usemagpie.ai/docs/${f.slice(0, -5)}`), `llms.txt misses docs/${f}`);
});

test("seo: llms-full.txt is current and holds every English docs page", async () => {
  const { readFile, readdir } = await import("node:fs/promises");
  const { build } = await import("./llms-full.mjs");
  const pub = new URL("./public/", import.meta.url);
  const txt = await readFile(new URL("llms-full.txt", pub), "utf8");
  assert.equal(txt, await build(), "public/llms-full.txt is stale: run `node llms-full.mjs` in site/");
  const docs = (await readdir(new URL("docs/", pub))).filter((f) => f.endsWith(".html") && f !== "contributors.html");
  for (const f of docs) assert.ok(txt.includes(`Source: https://usemagpie.ai/docs/${f.slice(0, -5)}\n`), `llms-full.txt misses docs/${f}`);
  assert.doesNotMatch(txt.replace(/^```\n[\s\S]*?\n```$/gm, ""), /<\/?(p|div|span|li|td|code|a)\b/, "llms-full.txt has HTML left outside its code blocks");
});

test("seo: the home page's structured data parses and its title is in every language", async () => {
  const { readFile } = await import("node:fs/promises");
  const { LANGS } = await import("./i18n.js");
  const html = await readFile(new URL("./public/index.html", import.meta.url), "utf8");
  const ld = html.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/);
  const app = JSON.parse(ld[1])["@graph"].find((n) => n["@type"] === "SoftwareApplication");
  assert.equal(app.offers.price, "0");
  assert.match(html, /<title data-i18n="meta.title">[^<]{20,70}<\/title>/);
  for (const [l, { dict }] of Object.entries(LANGS)) assert.ok(dict["meta.title"].startsWith("magpie"), l);
});

// 2026-11-08: github.com answered 504 for every release file for hours,
// while GitHub's API served the same ones. The feed then reads the
// checksums through the API and sends each file by the site's /dl, which
// an app too old to know the api field follows; it is kept a minute, so
// github.com's own address comes back as soon as it answers.
test("latest: github.com's downloads failing, the files go by /dl, through GitHub's API", async () => {
  store.clear();
  downloadsDown = true;
  try {
    const res = await ask("/api/latest");
    assert.equal(res.status, 200);
    assert.equal(res.headers.get("Cache-Control"), "public, max-age=60");
    const a = (await res.json()).assets["magpie-linux-amd64"];
    assert.deepEqual(a, {
      url: "https://usemagpie.ai/dl/v0.1.3/magpie-linux-amd64",
      api: "https://api.github.com/repos/yetone/magpie-releases/releases/assets/1",
      size: 1,
      sha256: "abc",
    });
    seen.length = 0;
    // each ask's writes to the edge's cache are waited for before the next
    const pending = [];
    const keeping = { waitUntil: (p) => void pending.push(p) };
    for (let i = 0; i < 2; i++) {
      const dl = await worker.fetch(new Request("https://usemagpie.ai/dl/v0.1.3/magpie-linux-amd64"), {}, keeping);
      await Promise.all(pending);
      assert.equal(dl.status, 302);
      assert.equal(dl.headers.get("Location"), "https://release-assets.githubusercontent.com/a/1?sig=1");
      assert.equal(dl.headers.get("Cache-Control"), "no-store");
    }
    // the release's files once, where one is once: the second is the edge's
    assert.equal(seen.length, 2);
    assert.equal(seen[1].get("Accept"), "application/octet-stream");
    assert.equal((await ask("/dl/v0.1.3/magpie-nothing")).status, 404);
  } finally {
    downloadsDown = false;
  }
  // github.com answering again: its own address, and api beside it
  store.clear();
  const res = await ask("/api/latest");
  assert.equal(res.headers.get("Cache-Control"), "public, max-age=300");
  const a = (await res.json()).assets["magpie-linux-amd64"];
  assert.equal(a.url, "https://dl/x");
  assert.equal(a.api, "https://api.github.com/repos/yetone/magpie-releases/releases/assets/1");
});

test("dl: a redirect GitHub's API gives anywhere but its asset host is not passed on", async () => {
  store.clear();
  const was = globalThis.fetch;
  globalThis.fetch = async (u, init = {}) =>
    /\/releases\/assets\/\d+$/.test(String(u)) ? new Response(null, { status: 302, headers: { Location: "https://evil.example/x" } }) : was(u, init);
  try {
    const res = await ask("/dl/v0.1.3/magpie-linux-amd64");
    assert.equal(res.status, 502);
    assert.equal(res.headers.get("Cache-Control"), "no-store");
  } finally {
    globalThis.fetch = was;
  }
});

// R2 holding a file under the hash the release gives, as the cron leaves it
const holding = async (b, tag, name, body, hash = sha(body)) =>
  b.put(`${tag}/${name}`, body, { httpMetadata: { contentType: "application/octet-stream" }, customMetadata: { sha256: hash } });

test("r2: the feed and /download name the site's /files for a file R2 holds, with github.com's address beside it", async () => {
  store.clear();
  const env = { RELEASES: bucket() };
  // the fixture's SHA256SUMS says "abc"
  await holding(env.RELEASES, "v0.1.3", "magpie-linux-amd64", "bytes", "abc");
  const res = await ask("/api/latest", env);
  assert.equal(res.status, 200);
  assert.deepEqual((await res.json()).assets["magpie-linux-amd64"], {
    url: "https://usemagpie.ai/files/v0.1.3/magpie-linux-amd64",
    api: "https://api.github.com/repos/yetone/magpie-releases/releases/assets/1",
    size: 1,
    sha256: "abc",
    github: "https://github.com/yetone/magpie-releases/releases/download/v0.1.3/magpie-linux-amd64",
  });
  const dl = await ask("/download/linux", env);
  assert.equal(dl.status, 302);
  assert.equal(dl.headers.get("Location"), "https://usemagpie.ai/files/v0.1.3/magpie-linux-amd64");
  assert.equal(dl.headers.get("Cache-Control"), "no-store");
  const file = await ask("/files/v0.1.3/magpie-linux-amd64", env);
  assert.equal(file.status, 200);
  assert.equal(await file.text(), "bytes");
  // a tag R2 no longer keeps goes to GitHub
  const old = await ask("/files/v0.1.1/magpie-linux-amd64", env);
  assert.equal(old.status, 302);
  assert.equal(old.headers.get("Location"), "https://github.com/yetone/magpie-releases/releases/download/v0.1.1/magpie-linux-amd64");
});

test("r2: bytes R2 holds under another hash than the release's are not named; github.com's address is", async () => {
  store.clear();
  const env = { RELEASES: bucket() };
  await holding(env.RELEASES, "v0.1.3", "magpie-linux-amd64", "older");
  const a = (await (await ask("/api/latest", env)).json()).assets["magpie-linux-amd64"];
  assert.equal(a.url, "https://dl/x");
  assert.equal(a.github, "https://github.com/yetone/magpie-releases/releases/download/v0.1.3/magpie-linux-amd64");
  // R2 failing: the feed as GitHub has it
  store.clear();
  env.RELEASES.fail = true;
  const res = await ask("/api/latest", env);
  assert.equal(res.status, 200);
  assert.equal((await res.json()).assets["magpie-linux-amd64"].url, "https://dl/x");
});

test("r2: the five-minute cron copies the newest release's files from github.com, by GitHub's API when that fails", async () => {
  const body = "the linux build";
  const was = globalThis.fetch;
  const asked = [];
  globalThis.fetch = async (u, init = {}) => {
    u = String(u);
    if (u.endsWith("/SHA256SUMS") || u === "https://release-assets.githubusercontent.com/a/2?sig=1") return new Response(`${sha(body)}  magpie-linux-amd64\n`);
    if (u === "https://github.com/yetone/magpie-releases/releases/download/v0.1.3/magpie-linux-amd64") {
      asked.push("github.com");
      return downloadsDown ? new Response("", { status: 504 }) : new Response(body);
    }
    if (u === "https://release-assets.githubusercontent.com/a/1?sig=1") {
      asked.push("api");
      return new Response(body);
    }
    return was(u, init);
  };
  try {
    for (const down of [false, true]) {
      store.clear();
      downloadsDown = down;
      asked.length = 0;
      const env = { RELEASES: bucket() };
      const pending = [];
      await worker.scheduled({ cron: "*/5 * * * *" }, env, { waitUntil: (p) => void pending.push(p) });
      await Promise.all(pending);
      assert.deepEqual(asked, down ? ["github.com", "api"] : ["github.com"]);
      const o = env.RELEASES.objs.get("v0.1.3/magpie-linux-amd64");
      assert.ok(o, "copied");
      assert.equal(new TextDecoder().decode(o.bytes), body);
      assert.equal(o.customMetadata.sha256, sha(body));
      // the quarter-hour cron is the ledger's, and copies nothing
      const other = { RELEASES: bucket(), LEDGER: { get: async () => null, put: async () => {} } };
      const p2 = [];
      await worker.scheduled({ cron: "*/15 * * * *" }, other, { waitUntil: (p) => void p2.push(p.catch(() => {})) });
      await Promise.all(p2);
      assert.equal(other.RELEASES.objs.size, 0);
    }
  } finally {
    globalThis.fetch = was;
    downloadsDown = false;
    store.clear();
  }
});

test("plugins/tagged: the dist branch's list passed on, jsDelivr and the last copy when it fails", async () => {
  const was = globalThis.fetch;
  const list = { version: 1, plugins: [{ repo: "a/b", spec: "github:a/b", stars: 3 }] };
  let rawDown = false, cdnDown = false;
  globalThis.fetch = async (u) => {
    u = String(u);
    if (u.startsWith("https://raw.githubusercontent.com/magpie-community/plugins/dist/")) return rawDown ? new Response("x", { status: 503 }) : Response.json(list);
    if (u.startsWith("https://cdn.jsdelivr.net/gh/magpie-community/plugins@dist/")) return cdnDown ? new Response("x", { status: 503 }) : Response.json(list);
    throw new Error("a test reached " + u);
  };
  try {
    store.delete("https://usemagpie.ai/__v2/tagged");
    const ask = () => worker.fetch(new Request("https://usemagpie.ai/api/plugins/tagged"), {}, ctx);
    let res = await ask();
    assert.equal(res.status, 200);
    assert.deepEqual((await res.json()).plugins, list.plugins);
    store.delete("https://usemagpie.ai/__v2/tagged");
    rawDown = true;
    assert.equal((await (await ask()).json()).plugins[0].repo, "a/b", "jsDelivr stands in");
    store.delete("https://usemagpie.ai/__v2/tagged");
    cdnDown = true;
    assert.equal((await (await ask()).json()).plugins[0].repo, "a/b", "the last whole copy stands in");
    store.delete("https://usemagpie.ai/__v2/tagged-good");
    assert.equal((await ask()).status, 503);
  } finally {
    globalThis.fetch = was;
  }
});

test("plugins/readme: a plugin's kept README passed on, from jsDelivr when raw fails, 404 when none", async () => {
  const was = globalThis.fetch;
  const asked = [];
  let rawDown = false;
  globalThis.fetch = async (u) => {
    u = String(u);
    asked.push(u);
    const raw = "https://raw.githubusercontent.com/magpie-community/plugins/dist/readmes/";
    const cdn = "https://cdn.jsdelivr.net/gh/magpie-community/plugins@dist/readmes/";
    for (const [base, down] of [[raw, rawDown], [cdn, false]]) {
      if (!u.startsWith(base)) continue;
      if (down) return new Response("x", { status: 503 });
      if (u.endsWith("/rsshub-plugin.md")) return new Response("# kept");
      if (u.endsWith("/%40sc/scoped.md")) return new Response("# scoped");
      if (u.endsWith("/github/o/r.md")) return new Response("# repo");
      return new Response("nope", { status: 404 });
    }
    throw new Error("a test reached " + u);
  };
  try {
    const ask = (n) => worker.fetch(new Request("https://usemagpie.ai/api/plugins/readme?name=" + encodeURIComponent(n)), {}, ctx);
    for (const [n, want] of [["rsshub-plugin", "# kept"], ["@sc/scoped", "# scoped"], ["github:o/r", "# repo"]]) {
      store.delete("https://usemagpie.ai/__v2/readme/" + (n.startsWith("github:") ? "github/" + n.slice(7) : n));
      const res = await ask(n);
      assert.equal(res.status, 200, n);
      assert.equal(await res.text(), want);
    }
    const before = asked.length;
    assert.equal(await (await ask("rsshub-plugin")).text(), "# kept");
    assert.equal(asked.length, before, "the edge keeps it");
    store.delete("https://usemagpie.ai/__v2/readme/rsshub-plugin");
    rawDown = true;
    assert.equal(await (await ask("rsshub-plugin")).text(), "# kept", "jsDelivr stands in");
    assert.equal((await ask("missing-one")).status, 404);
    for (const bad of ["../x", "github:../../x", "", "A B"]) assert.equal((await ask(bad)).status, 400, bad);
  } finally {
    globalThis.fetch = was;
  }
});

test("contributor card: the link preview shows the card itself, drawn once and kept", async () => {
  const card = { id: "ada", name: "Ada", no: 7, n: 1, role: "gateway", lines: [{ v: "0.1.2", t: "gateway: x" }] };
  let look = '"look1"';
  const asked = [];
  const env = { CARDS: bucket(), ASSETS: { fetch: async (r) => {
    const p = new URL(r.url).pathname;
    asked.push(p);
    if (p === "/contributors/c/ada.json") return Response.json(card);
    if (p === "/card.js") return new Response("js", { headers: { ETag: look } });
    return new Response("nf", { status: 404 });
  } } };
  const shots = [];
  const jpeg = new Uint8Array([0xff, 0xd8, 0xff, 1, 2, 3]);
  const shoot = async (_, at) => { shots.push(at); return { bytes: jpeg, look }; };
  const waits = [];
  const ctx = { waitUntil: (p) => { waits.push(p); } };
  const v = async (path) => (await (await cardPage(new Request("https://usemagpie.ai" + path), env, ctx, shoot)).text()).match(/og\.jpg\?lang=\w+&amp;v=([0-9a-f]{12})"/)[1];

  // The browser can reach an instance from the other side of a deploy.
  const mixed = await ogImage(new Request("https://usemagpie.ai/c/ada/og.jpg?lang=zh"), env, ctx,
    async () => ({ bytes: jpeg, look: '"other-worker"' }));
  assert.equal(mixed.status, 302, "a mismatched drawing is not served");
  assert.equal(env.CARDS.objs.size, 0, "a mismatched drawing is not cached");
  // nor one whose card.js the browser couldn't tell
  const untold = await ogImage(new Request("https://usemagpie.ai/c/ada/og.jpg?lang=zh"), env, ctx,
    async () => ({ bytes: jpeg, look: "" }));
  assert.equal(untold.status, 302);
  assert.equal(env.CARDS.objs.size, 0);
  // the browser's card.js came compressed through the edge, its ETag
  // weak: the same bytes, kept
  const weak = await ogImage(new Request("https://usemagpie.ai/c/ada/og.jpg?lang=en"), env, ctx,
    async () => ({ bytes: jpeg, look: "W/" + look }));
  assert.equal(weak.status, 200, "a weak ETag of the same card.js is the same look");
  assert.equal(env.CARDS.objs.size, 1);
  env.CARDS.objs.clear();

  // a view of the page draws its picture in the background, once
  const v1 = await v("/c/ada?lang=zh");
  await Promise.all(waits);
  assert.deepEqual(shots, ["https://usemagpie.ai/c/ada?og=1&lang=zh"]);
  assert.equal(env.CARDS.objs.size, 1);
  // the preview's fetch gets it from R2, not drawn again
  let res = await ogImage(new Request(`https://usemagpie.ai/c/ada/og.jpg?lang=zh&v=${v1}`), env, ctx, shoot);
  assert.equal(res.status, 200);
  assert.equal(res.headers.get("Content-Type"), "image/jpeg");
  assert.match(res.headers.get("Cache-Control"), /max-age=86400/);
  assert.deepEqual(new Uint8Array(await res.arrayBuffer()), jpeg);
  assert.equal(shots.length, 1);
  // another language is another picture, drawn when first asked for, and
  // the request that draws it keeps the drawing going till it is done: a
  // drawing settled after its request ended would never leave the isolate
  waits.length = 0;
  res = await ogImage(new Request("https://usemagpie.ai/c/ADA/og.jpg?lang=ja"), env, ctx, shoot);
  assert.equal(res.status, 200);
  assert.equal(waits.length, 1, "the drawing is handed to waitUntil");
  assert.deepEqual(shots.slice(1), ["https://usemagpie.ai/c/ada?og=1&lang=ja"]);
  // the same again, asked twice at once, is drawn once
  await Promise.all([1, 2].map(() => ogImage(new Request("https://usemagpie.ai/c/ada/og.jpg?lang=en"), env, ctx, shoot)));
  assert.equal(shots.length, 3);
  // a new card.js is a new picture, with a new address
  look = '"look2"';
  assert.notEqual(await v("/c/ada?lang=zh"), v1);
  // the drawing's own load of the page, and a HEAD, draw nothing
  waits.length = 0;
  await cardPage(new Request("https://usemagpie.ai/c/ada?og=1&lang=zh"), env, ctx, shoot);
  await cardPage(new Request("https://usemagpie.ai/c/ada", { method: "HEAD" }), env, ctx, shoot);
  assert.equal(waits.length, 0);
  // no such card: 404, nothing drawn
  const before = shots.length;
  res = await ogImage(new Request("https://usemagpie.ai/c/nobody/og.jpg"), env, ctx, shoot);
  assert.equal(res.status, 404);
  assert.equal(shots.length, before);
  // when it can't be drawn, the site's own picture, and nothing kept
  const n = env.CARDS.objs.size;
  res = await ogImage(new Request("https://usemagpie.ai/c/ada/og.jpg?lang=ja"), env, ctx, async () => { throw new Error("no browser"); });
  assert.equal(res.status, 302);
  assert.equal(res.headers.get("Location"), "https://usemagpie.ai/img/og.png");
  assert.equal(res.headers.get("Cache-Control"), "no-store");
  assert.equal(env.CARDS.objs.size, n);
  env.CARDS.fail = true;
  res = await ogImage(new Request("https://usemagpie.ai/c/ada/og.jpg?lang=en"), env, ctx, shoot);
  assert.equal(res.status, 302);
  // the worker routes it; a deploy with no bucket or browser bound gives the site's picture
  res = await worker.fetch(new Request("https://usemagpie.ai/c/ada/og.jpg"), { ASSETS: env.ASSETS }, ctx);
  assert.equal(res.status, 302);
});

test("contributor card: its title is a joke that names what they built", async () => {
  const c = (role, n, extra = {}) => ({ id: "ada", role, lines: Array.from({ length: n }, () => ({ t: "x" })), ...extra });
  for (const [role, set] of Object.entries(NAMES)) {
    for (const lang of ["en", "zh", "ja"]) assert.equal(set[lang].length, 3, `${role} ${lang}`);
    // one person gets the same joke in every language
    const at = set.en.indexOf(titleOf(c(role, 1), "en"));
    assert.ok(at >= 0, role);
    assert.equal(titleOf(c(role, 1), "zh"), set.zh[at]);
    assert.equal(titleOf(c(role, 1), "ja"), set.ja[at]);
  }
  // ids spread over all three
  assert.equal(new Set("abcdefghijklmnop".split("").map((id) => titleOf({ ...c("gateway", 1), id }, "en"))).size, 3);
  assert.match(titleOf(c("gateway", 10), "en"), /^Chief Gateway /);
  assert.match(titleOf(c("gateway", 50), "zh"), /^传奇网关/);
  assert.match(titleOf(c("polymath", 12), "zh"), /^首席 ?(magpie |全栈)/);
  assert.match(titleOf(c("agents", 1, { focus: "Codex" }), "zh"), /^Codex /);
  assert.match(titleOf(c("providers", 1, { focus: "Kimi" }), "en"), /^Kimi /);
  // the page shows it, and what to post says it
  const card = { id: "ada", name: "Ada", no: 7, n: 1, role: "agents", focus: "Codex", lines: [{ v: "0.1.2", t: "codex: x" }] };
  const env = { ASSETS: { fetch: async (r) => (new URL(r.url).pathname === "/contributors/c/ada.json" ? Response.json(card) : new Response("nf", { status: 404 })) } };
  const html = await (await worker.fetch(new Request("https://usemagpie.ai/c/ada?lang=zh"), env, ctx)).text();
  const t = titleOf({ ...card }, "zh");
  assert.ok(html.includes(`<strong>${t}</strong>`));
  assert.ok(html.includes(encodeURIComponent(`我是 magpie 的第 0007 号贡献者：${t}。`)));
  assert.ok(html.includes(`"role":"${t}"`));
  // a role or product the file shouldn't have is dropped
  for (const bad of [{ role: "__proto__" }, { role: "constructor" }, { role: "agents", focus: "<b>x</b>" }]) {
    Object.assign(card, bad);
    const page = await (await worker.fetch(new Request("https://usemagpie.ai/c/ada"), env, ctx)).text();
    assert.ok(!page.includes("<b>x"), JSON.stringify(bad));
    assert.match(page, /<strong>[^<]+<\/strong>/, JSON.stringify(bad));
  }
});

test("the deck: /cards serves its frame in the reader's language, with leave to fetch its cards", async () => {
  const env = { ASSETS: { fetch: async () => new Response("nf", { status: 404 }) } };
  for (const [path, lang, word] of [["/cards?lang=zh", "zh-CN", "翻阅"], ["/cards/?lang=ja", "ja", "めくる"], ["/cards", "en", "Leaf"]]) {
    const res = await worker.fetch(new Request("https://usemagpie.ai" + path), env, ctx);
    assert.equal(res.status, 200, path);
    const html = await res.text();
    assert.ok(html.includes(`<html lang="${lang}"`), path);
    assert.ok(html.includes(`>${word}</button>`), path);
    // the cards come from deck.json, so the page may fetch its own origin
    assert.match(res.headers.get("content-security-policy"), /connect-src 'self'/);
    assert.match(html, /<script src="\/card\.js" defer><\/script>\s*<script type="module" src="\/deck\.js"><\/script>/);
    // with no script or no WebGL, the way to the contributors page
    assert.match(html, /class="dk-none"><a href="\/docs\/(zh\/|ja\/)?contributors"/);
    const data = JSON.parse(html.match(/id="dk-data">([^<]*)</)[1]);
    assert.ok(data.since);
    assert.ok(data.builds[1].includes("{n}"));
  }
  const head = await worker.fetch(new Request("https://usemagpie.ai/cards", { method: "HEAD" }), env, ctx);
  assert.equal(head.status, 200);
  assert.equal(await head.text(), "");
  // a card's own page keeps its CSP: it fetches nothing
  const card = { id: "ada", name: "Ada", no: 7, n: 1, lines: [{ v: "0.1.2", t: "x" }] };
  const env2 = { ASSETS: { fetch: async (r) => (new URL(r.url).pathname === "/contributors/c/ada.json" ? Response.json(card) : new Response("nf", { status: 404 })) } };
  const one = await worker.fetch(new Request("https://usemagpie.ai/c/ada"), env2, ctx);
  assert.doesNotMatch(one.headers.get("content-security-policy"), /connect-src/);
});

test("contributor card: /c/<id> serves the card in the reader's language, escaped", async () => {
  const card = { id: "ada", name: "Ada <b>", no: 7, of: 9, n: 2, github: "ada", pic: "https://avatars.githubusercontent.com/ada?s=400", since: { v: "0.1.2", t: 2000 },
    lines: [{ v: "0.1.2", href: "https://github.com/yetone/magpie/releases/tag/v0.1.2", t: "gateway: </script><script>alert(1)</script>" }, { v: "0.1.3", href: "javascript:alert(1)", t: "two" }] };
  const asked = [];
  const env = { ASSETS: { fetch: async (r) => {
    const p = new URL(r.url).pathname;
    asked.push(p);
    return p === "/contributors/c/ada.json" ? Response.json(card) : new Response("nf", { status: 404 });
  } } };
  const get = (path, headers = {}) => worker.fetch(new Request("https://usemagpie.ai" + path, { headers }), env, ctx);

  let res = await get("/c/ada");
  assert.equal(res.status, 200);
  assert.match(res.headers.get("Content-Security-Policy"), /script-src 'self' 'nonce-[^']+'/);
  // the card draws no one's picture, so the page may load none from outside
  assert.match(res.headers.get("Content-Security-Policy"), /img-src 'self' data: blob:;/);
  assert.equal(res.headers.get("Vary"), "Accept-Language");
  let html = await res.text();
  assert.ok(!html.includes("avatars.githubusercontent.com"), "the page names a picture it doesn't show");
  assert.match(html, /<html lang="en">/);
  assert.match(html, /Ada &lt;b&gt; · magpie contributor No\. 0007/);
  assert.ok(!html.includes("<b>"), "the name is escaped");
  assert.ok(!html.includes("</script><script>alert"), "a line can't end the data script");
  assert.ok(!html.includes("javascript:"), "a link that isn't https is dropped");
  assert.match(html, /<meta property="og:image" content="https:\/\/usemagpie\.ai\/c\/ada\/og\.jpg\?lang=en&amp;v=[0-9a-f]{12}">/);
  assert.match(html, /<meta name="twitter:card" content="summary_large_image">/);
  // no role in the file: a builder
  assert.ok(NAMES.builder.en.some((t) => html.includes(`<strong>${t}</strong>`)), "no title");
  assert.equal((html.match(/<li>/g) || []).length, 2);

  html = await (await get("/c/ada", { "Accept-Language": "zh-CN,zh;q=0.9" })).text();
  assert.match(html, /<html lang="zh-CN">/);
  assert.match(html, /magpie 第 0007 号贡献者/);
  html = await (await get("/c/ada?lang=ja", { "Accept-Language": "zh-CN" })).text();
  assert.match(html, /<html lang="ja">/);

  res = await get("/c/Ada?lang=zh");
  assert.equal(res.status, 301);
  assert.equal(res.headers.get("Location"), "https://usemagpie.ai/c/ada?lang=zh");

  asked.length = 0;
  for (const path of ["/c/nobody", "/c/a%2Fb", "/c/..%5C..", "/c/%E0%A4%A"]) {
    res = await get(path, { "Accept-Language": "zh" });
    assert.equal(res.status, 404, path);
    assert.match(await res.text(), /href="\/docs\/zh\/contributors"/, path);
  }
  assert.deepEqual(asked, ["/contributors/c/nobody.json"], "only a plain id is looked up");

  res = await worker.fetch(new Request("https://usemagpie.ai/c/ada", { method: "HEAD" }), env, ctx);
  assert.equal(res.status, 200);
  assert.equal(await res.text(), "");
});

// WeltAn_X on X: v0.1.6280's notes, asked from an app before 0.1.6070,
// came as one bullet per table line, header and "| --- |" among them.
// Such an app draws no table, so it gets each row as a bullet of its own,
// labelled with the header; an app that says tables=1 gets the table.
// The body is v0.1.6280's, byte for byte.
const B6280 = readFileSync(new URL("../internal/gui/tests/fixtures/notes-v0.1.6280.md", import.meta.url), "utf8");

test("notes: a table becomes one labelled bullet a row, in order, for an app that draws none", () => {
  const zh = tablesAsLines(B6280.slice(B6280.indexOf("<!-- lang:zh -->")));
  assert.doesNotMatch(zh, /^\|/m);
  const rows = zh.split("\n").filter((l) => /优化前/.test(l));
  assert.deepEqual(rows, [
    "- 一个 424 KB Claude Code 请求的 11 次搜索（Mac，Apple M5 Pro）：优化前 1.27 ms · 优化后 0.78 ms · 变化 **−39%**",
    "- 300 个这样的请求花在搜索上的 CPU（Mac，Apple M5 Pro）：优化前 0.60 s · 优化后 0.36 s · 变化 **−40%**",
    "- 整条网关路径每个请求的进程 CPU（Mac，Apple M5 Pro，8 轮）：优化前 14.29 ms · 优化后 13.54 ms · 变化 **−5.2%**",
    "- 2 MB 的 Responses 请求（Mac，Apple M5 Pro）：优化前 41.8 ms · 优化后 37.1 ms · 变化 **−11%**",
  ]);
  // the paragraph before it and the section after it are kept as they were
  assert.match(zh, /真正最少见的字节上。\n\n- 一个 424 KB/);
  assert.match(zh, /−11%\*\*\n\n### 安装/);
  const en = tablesAsLines(B6280.slice(0, B6280.indexOf("<!-- lang:zh -->")));
  assert.match(en, /^- 2 MB Responses request \(Mac, Apple M5 Pro\): Before 41\.8 ms · After 37\.1 ms · Change \*\*−11%\*\*$/m);
  // notes with no table are left alone
  assert.equal(tablesAsLines(EN), EN);
});

test("notes: tables go as tables to 0.1.6070 on, and to an app that says tables=1", () => {
  assert.equal(drawsTables("0.1.6000", "0.1.6280", false), false);
  assert.equal(drawsTables("0.1.6069", "", false), false);
  assert.equal(drawsTables("", "0.1.6000", false), false);
  assert.equal(drawsTables("0.1.6070", "0.1.6280", false), true);
  assert.equal(drawsTables("0.1.6000", "0.1.6280", true), true);
  assert.equal(drawsTables("", "", false), true);
});

test("notes: /api/notes sends v0.1.6280's table as rows to an old app, whole with tables=1", async () => {
  store.clear();
  BODIES["v0.1.6280"] = B6280;
  try {
    const old = (await get("/api/notes?after=0.1.6000&upto=0.1.6280&lang=zh")).body.releases[0];
    assert.equal(old.version, "0.1.6280");
    assert.doesNotMatch(old.notes, /^\|/m);
    assert.match(old.notes, /^- 一个 424 KB Claude Code 请求的 11 次搜索/m);
    for (const q of ["after=0.1.6000&upto=0.1.6280&lang=zh&tables=1", "after=0.1.6279&upto=0.1.6280&lang=zh"]) {
      const now = (await get("/api/notes?" + q)).body.releases[0];
      assert.match(now.notes, /^\| 指标 \| 优化前 \| 优化后 \| 变化 \|\n\| --- \| --- \| --- \| --- \|$/m, q);
    }
  } finally {
    delete BODIES["v0.1.6280"];
    store.clear();
  }
});

// tw2k on X: a release's notes are grouped by area under each kind
// (notes.mjs). An app from before that drew each ### heading as a section
// of its own, so an entry would lose its kind there: it gets the notes
// with no area heading, and an app that says areas=1 gets them as written.
test("notes: /api/notes takes the area headings out unless the app says areas=1", async () => {
  store.clear();
  const en = "## Features\n### Routing\n- Groups fall back\n### Interface\n- Replays scroll\n\n## Bug Fixes\n### Other\n- A fix\n\n### Install\n\nDownload it.";
  const zh = "## 新功能\n### 路由\n- 分组回退\n### 界面\n- 回放可滚动\n\n### 安装\n\n下载。";
  BODIES["v0.1.7000"] = `${en}\n\n<!-- lang:zh -->\n\n${zh}\n`;
  try {
    const ask = async (q) => (await get("/api/notes?after=0.1.6999&upto=0.1.7000" + q)).body.releases[0].notes;
    assert.equal(await ask(""), "## Features\n- Groups fall back\n- Replays scroll\n\n## Bug Fixes\n- A fix\n\n### Install\n\nDownload it.");
    assert.equal(await ask("&lang=zh&tables=1"), "## 新功能\n- 分组回退\n- 回放可滚动\n\n### 安装\n\n下载。");
    assert.equal(await ask("&areas=1&tables=1"), en);
    assert.equal(await ask("&lang=zh&areas=1"), zh);
  } finally {
    delete BODIES["v0.1.7000"];
    store.clear();
  }
});

test("notes: the releases feed keeps a table, with its alignment", () => {
  const html = '<h3>性能</h3>\n<p>Before.</p>\n<markdown-accessiblity-table><table>\n<thead>\n<tr>\n<th>指标</th>\n<th align="right">优化前</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td>a <code>x|y</code></td>\n<td align="right"><strong>−39%</strong></td>\n</tr>\n</tbody>\n</table></markdown-accessiblity-table>\n<ul>\n<li>after</li>\n</ul>';
  assert.equal(feedNotes(html), "### 性能\n\nBefore.\n\n| 指标 | 优化前 |\n| --- | ---: |\n| a `x\\|y` | **−39%** |\n\n- after");
});

// PostHog is told a page's address with its #, the links clicked and what
// the page shows. An import link's # holds a provider's key.
test("analytics: a page that can hold a key loads none, and no other page tells what follows its #", async () => {
  const { readdirSync } = await import("node:fs");
  const root = new URL("./public/", import.meta.url);
  const pages = readdirSync(root, { recursive: true }).map((f) => String(f).replaceAll("\\", "/")).filter((f) => f.endsWith(".html"));
  // the pages whose script makes an import link of what it was given
  const keyed = pages.filter((f) => /import[#?]["'`]\s*\+/.test(readFileSync(new URL(f, root), "utf8"))).sort();
  assert.deepEqual(keyed, ["docs/import.html", "docs/ja/import.html", "docs/zh/import.html", "import.html"]);
  const env = {
    ASSETS: {
      fetch: async (r) => {
        const f = new URL(r.url).pathname.slice(1).replace(/\.html$/, "") || "index";
        try { return new Response(readFileSync(new URL(f + ".html", root), "utf8"), { headers: { "Content-Type": "text/html; charset=utf-8" } }); } catch { return new Response("nf", { status: 404 }); }
      },
    },
  };
  const was = globalThis.HTMLRewriter;
  globalThis.HTMLRewriter = FakeRewriter;
  try {
    const get = async (path) => {
      const res = await worker.fetch(new Request(`https://usemagpie.ai${path}`, { headers: { Cookie: "lang=en" } }), env, ctx);
      assert.equal(res.status, 200, path);
      return res.text();
    };
    for (const f of keyed)
      for (const path of ["/" + f.replace(/\.html$/, ""), "/" + f])
        assert.doesNotMatch(await get(path), /posthog|\/r\/static/i, path);
    for (const path of ["/docs/start", "/docs/zh/start"]) {
      const html = await get(path);
      assert.match(html, /posthog\.init\(/, path);
      assert.match(html, /[{,]disable_capture_url_hashes:true[,}]/, path);
    }
  } finally {
    globalThis.HTMLRewriter = was;
  }
});
