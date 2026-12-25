// node --test site/: shared artifacts (shares.js), on a D1 stood in for by
// node:sqlite and R2 by r2stub.mjs.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { createHash } from "node:crypto";
import { api, page, content, prune, cleanPath, RATE, MAX_BYTES, PAGES, CONTENT, MAX_BLOBS, BLOB_RATE, qrMatrix } from "./shares.js";
import worker from "./worker.js";
import { bucket } from "./r2stub.mjs";
import { d1 } from "./d1stub.mjs";

function setup() {
  const env = { SHARES_DB: d1(), SHARES: bucket(), SHARE_ADMIN: "admin-secret-token" };
  const waits = [];
  const ctx = { waitUntil: (p) => waits.push(p) };
  const settle = () => Promise.all(waits.splice(0));
  return { env, ctx, settle };
}

function form(meta, files) {
  const f = new FormData();
  f.set("meta", JSON.stringify({ ...meta, files: files.map(([p]) => p) }));
  files.forEach(([, body], i) => f.set(String(i), new Blob([body])));
  return f;
}

function req(method, path, { body, token, ip = "198.51.100.7", host = "usemagpie.ai", dest } = {}) {
  const headers = { "CF-Connecting-IP": ip };
  if (token) headers.Authorization = "Bearer " + token;
  if (dest) headers["Sec-Fetch-Dest"] = dest;
  return new Request(`https://${host}${path}`, { method, body, headers });
}

const PAGE = `<!doctype html><title>Q3</title><link rel="stylesheet" href="app.css"><p>hello</p>`;

async function share(s, files = [["index.html", PAGE], ["app.css", "p{color:red}"]], meta = { title: "Q3 report", description: "Numbers" }) {
  const r = await api(req("POST", "/api/shares", { body: form(meta, files) }), s.env, s.ctx);
  assert.equal(r.status, 201, await r.clone().text());
  return r.json();
}

test("shares: a shared page shows in the frame of its link, its files from the sandboxed host", async () => {
  const s = setup();
  const got = await share(s);
  assert.match(got.id, /^[a-z2-7]{16}$/);
  assert.equal(got.url, `https://magpieusercontent.com/a/${got.id}`);
  assert.equal(got.version, 1);
  assert.ok(got.token.length >= 40);
  // the token is kept only hashed
  const row = s.env.SHARES_DB.raw.prepare("SELECT token FROM shares").get();
  assert.notEqual(row.token, got.token);
  assert.equal(JSON.stringify(s.env.SHARES_DB.raw.prepare("SELECT * FROM shares").all()).includes(got.token), false);

  const w = await page(req("GET", `/a/${got.id}`), s.env);
  assert.equal(w.status, 200);
  const html = await w.text();
  assert.match(html, /<title>Q3 report<\/title>/);
  assert.ok(html.includes(`src="https://${CONTENT}/${got.id}/1/"`), html);
  assert.match(html, /sandbox="allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads"/);
  assert.doesNotMatch(html, /allow-same-origin/);
  assert.match(html, />Report</);
  // the bar shows magpie's bird beside its name, from the site, which the CSP lets in
  const bird = html.match(/<a class="brand" href="https:\/\/usemagpie\.ai\/"[^>]*><img src="(https:\/\/usemagpie\.ai)(\/img\/magpie-small\.svg)" alt="">magpie<\/a>/);
  assert.ok(bird, html);
  assert.ok(existsSync(new URL("./public" + bird[2], import.meta.url)));
  assert.match(w.headers.get("Content-Security-Policy"), new RegExp(`img-src ${bird[1]};`));
  assert.match(w.headers.get("Content-Security-Policy"), /frame-src https:\/\/a\.magpieusercontent\.com;/);
  // Cloudflare's beacon is injected into HTML a worker answers unless it says no-transform
  assert.match(w.headers.get("Cache-Control"), /no-transform/);

  const p = await content(req("GET", `/${got.id}/1/`, { host: CONTENT, dest: "iframe" }), s.env);
  assert.equal(p.status, 200);
  assert.equal(await p.text(), PAGE);
  assert.equal(p.headers.get("Content-Type"), "text/html; charset=utf-8");
  const csp = p.headers.get("Content-Security-Policy");
  assert.match(csp, /^sandbox allow-scripts/);
  assert.doesNotMatch(csp, /allow-same-origin/);
  assert.equal(p.headers.get("X-Content-Type-Options"), "nosniff");
  assert.match(p.headers.get("Cache-Control"), /no-transform/);
  const css = await content(req("GET", `/${got.id}/1/app.css`, { host: CONTENT, dest: "style" }), s.env);
  assert.equal(await css.text(), "p{color:red}");
  assert.equal(css.headers.get("Content-Type"), "text/css; charset=utf-8");
  // a file the page names that isn't there
  assert.equal((await content(req("GET", `/${got.id}/1/nope.js`, { host: CONTENT, dest: "script" }), s.env)).status, 404);
});

// The hashes are of codes macOS' own reader (Core Image's CIDetector) read
// back as these texts, one of each version; the link's QR button showed a
// made-up pattern no phone could read.
test("shares: the link's QR code is one a scanner reads", () => {
  for (const [text, size, sha] of [
    ["https://a.io/b", 21, "043851ec46a42122"],
    ["https://a.example/a/abcdef", 25, "591559deb9b41e3e"],
    ["https://usemagpie.ai/a/abcdefghijklmnop", 29, "756c306308508502"],
    ["https://share.my-company.example/a/abcdefghijklmnop234567", 33, "744d61c02c643177"],
    ["https://artifacts.internal.my-company.example/a/abcdefghijklmnop?x=" + "y".repeat(17), 37, "697323b1965d7892"],
    ["https://usemagpie.ai/a/" + "z".repeat(83), 41, "9136d9403d8fc095"],
    ["http://127.0.0.1:51234/a/名字", 29, "055d849111ff083e"],
  ]) {
    const rows = qrMatrix(text).map((r) => r.map(Number).join(""));
    assert.equal(rows.length, size, text);
    assert.equal(createHash("sha256").update(rows.join("\n")).digest("hex").slice(0, 16), sha, text);
  }
  assert.equal(qrMatrix("z".repeat(107)), null, "over 106 bytes there is none, and the address stands alone");
});

test("shares: the content host opened at the top goes to the link, with the bar", async () => {
  const s = setup();
  const got = await share(s, [["index.html", PAGE], ["docs/more.html", "<p>more"]]);
  const top = await content(req("GET", `/${got.id}/1/`, { host: CONTENT, dest: "document" }), s.env);
  assert.equal(top.status, 302);
  assert.equal(top.headers.get("Location"), got.url);
  const sub = await content(req("GET", `/${got.id}/1/docs/more.html?x=1`, { host: CONTENT, dest: "document" }), s.env);
  assert.equal(sub.headers.get("Location"), `${got.url}/docs/more.html?x=1`);
  const bare = await content(req("GET", `/${got.id}`, { host: CONTENT }), s.env);
  assert.equal(bare.headers.get("Location"), got.url);
  // and the link's page frames that file
  const html = await (await page(req("GET", `/a/${got.id}/docs/more.html?x=1`), s.env)).text();
  assert.ok(html.includes(`src="https://${CONTENT}/${got.id}/1/docs/more.html?x=1"`), html);
});

test("shares: an update shows at the same link, and the version before is served no more", async () => {
  const s = setup();
  const got = await share(s);
  const up = await api(req("PUT", `/api/shares/${got.id}`, { token: got.token, body: form({ title: "Q3 report, v2" }, [["index.html", "<p>two"]]) }), s.env, s.ctx);
  assert.equal(up.status, 200, await up.clone().text());
  assert.deepEqual(await up.json(), { id: got.id, url: got.url, version: 2, comments: false });
  await s.settle();
  assert.ok(!(await page(req("GET", `/a/${got.id}`), s.env).then((r) => r.text())).includes("/1/"));
  assert.match(await page(req("GET", `/a/${got.id}`), s.env).then((r) => r.text()), /Q3 report, v2/);
  assert.equal(await content(req("GET", `/${got.id}/2/`, { host: CONTENT, dest: "iframe" }), s.env).then((r) => r.text()), "<p>two");
  assert.equal((await content(req("GET", `/${got.id}/1/`, { host: CONTENT, dest: "iframe" }), s.env)).status, 404);
  assert.deepEqual([...s.env.SHARES.objs.keys()], [`${got.id}/2/index.html`]);
});

test("shares: only the page's token (or the site's admin token) updates or takes it down", async () => {
  const s = setup();
  const a = await share(s), b = await share(s);
  const body = () => form({ title: "x" }, [["index.html", "<p>x"]]);
  for (const token of [undefined, "", "wrong", b.token]) {
    assert.equal((await api(req("PUT", `/api/shares/${a.id}`, { token, body: body() }), s.env, s.ctx)).status, 403, `PUT with ${token}`);
    assert.equal((await api(req("DELETE", `/api/shares/${a.id}`, { token }), s.env, s.ctx)).status, 403, `DELETE with ${token}`);
  }
  assert.equal((await page(req("GET", `/a/${a.id}`), s.env)).status, 200);
  const del = await api(req("DELETE", `/api/shares/${a.id}`, { token: a.token }), s.env, s.ctx);
  assert.deepEqual(await del.json(), { deleted: true });
  await s.settle();
  const gone = await page(req("GET", `/a/${a.id}`), s.env);
  assert.equal(gone.status, 404);
  assert.match(await gone.text(), /isn't shared any more/);
  assert.equal((await content(req("GET", `/${a.id}/1/`, { host: CONTENT, dest: "iframe" }), s.env)).status, 404);
  assert.ok([...s.env.SHARES.objs.keys()].every((k) => k.startsWith(b.id + "/")));
  // a page reported is taken down with the admin token
  assert.equal((await api(req("DELETE", `/api/shares/${b.id}`, { token: "admin-secret-token" }), s.env, s.ctx)).status, 200);
  await s.settle();
  assert.equal(s.env.SHARES.objs.size, 0);
  // one taken down is gone for its token too
  assert.equal((await api(req("DELETE", `/api/shares/${a.id}`, { token: a.token }), s.env, s.ctx)).status, 404);
});

test("shares: a taken-down page's files left in R2 are served no more", async () => {
  const s = setup();
  const got = await share(s);
  s.env.SHARES_DB.raw.prepare("DELETE FROM shares").run();
  assert.equal((await content(req("GET", `/${got.id}/1/`, { host: CONTENT, dest: "iframe" }), s.env)).status, 404);
});

test("shares: what isn't a page and its plain relative files is refused, and nothing kept", async () => {
  const s = setup();
  const cases = [
    [{ title: "x" }, [["app.css", "a"]], 400], // no page
    [{ title: "" }, [["index.html", "a"]], 400],
    [{ title: "x" }, [["index.html", "a"], ["../up.js", "b"]], 400],
    [{ title: "x" }, [["index.html", "a"], ["/abs.js", "b"]], 400],
    [{ title: "x" }, [["index.html", "a"], ["a//b.js", "b"]], 400],
    [{ title: "x" }, [["index.html", "a"], ["a\\b.js", "b"]], 400],
    [{ title: "x" }, [["index.html", "a"], ["index.html", "b"]], 400],
    [{ title: "x" }, [["index.html", "a"], ["big.bin", new Uint8Array(MAX_BYTES)]], 413],
  ];
  for (const [meta, files, status] of cases) {
    const r = await api(req("POST", "/api/shares", { body: form(meta, files), ip: "203.0.113." + status }), s.env, s.ctx);
    assert.equal(r.status, status, JSON.stringify([meta, files.map((f) => f[0])]));
    assert.ok((await r.json()).error);
  }
  const missing = new FormData();
  missing.set("meta", JSON.stringify({ title: "x", files: ["index.html"] }));
  assert.equal((await api(req("POST", "/api/shares", { body: missing }), s.env, s.ctx)).status, 400);
  assert.equal((await api(req("POST", "/api/shares", { body: "not a form" }), s.env, s.ctx)).status, 400);
  assert.equal((await api(req("PATCH", "/api/shares"), s.env, s.ctx)).status, 405);
  assert.equal(s.env.SHARES.objs.size, 0);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT count(*) n FROM shares").get().n, 0);
  for (const p of ["a/b.js", "img/x y.png", "日本.css"]) assert.equal(cleanPath(p), p);
  for (const p of ["", ".", "a/./b", "a/../b", "/a", "a/", "a\0b"]) assert.equal(cleanPath(p), "", p);
});

test("shares: an address makes RATE shares or updates an hour; another address isn't held", async () => {
  const s = setup();
  const t0 = Date.UTC(2026, 10, 24, 10, 5);
  const one = () => form({ title: "x" }, [["index.html", "a"]]);
  let first;
  for (let i = 0; i < RATE; i++) {
    const r = await api(req("POST", "/api/shares", { body: one() }), s.env, s.ctx, t0);
    assert.equal(r.status, 201, `share ${i + 1}`);
    first ??= await r.json();
  }
  assert.equal((await api(req("POST", "/api/shares", { body: one() }), s.env, s.ctx, t0)).status, 429);
  assert.equal((await api(req("PUT", `/api/shares/${first.id}`, { token: first.token, body: one() }), s.env, s.ctx, t0)).status, 429);
  // taking one down is never held
  assert.equal((await api(req("DELETE", `/api/shares/${first.id}`, { token: first.token }), s.env, s.ctx, t0)).status, 200);
  assert.equal((await api(req("POST", "/api/shares", { body: one(), ip: "192.0.2.1" }), s.env, s.ctx, t0)).status, 201);
  assert.equal((await api(req("POST", "/api/shares", { body: one() }), s.env, s.ctx, t0 + 36e5)).status, 201);
  // the counts are kept hashed, and pruned after the hour after
  const who = s.env.SHARES_DB.raw.prepare("SELECT who FROM asks").all().map((r) => r.who);
  assert.ok(who.every((w) => /^[0-9a-f]{24}$/.test(w)));
  await prune(s.env, t0 + 2 * 36e5);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT count(*) n FROM asks").get().n, 1);
});

test("shares: a title is text in the link's page, never markup", async () => {
  const s = setup();
  const got = await share(s, [["index.html", "a"]], { title: `</title><script>alert(1)</script>"'`, description: `"><img src=x onerror=alert(1)>` });
  const html = await (await page(req("GET", `/a/${got.id}`), s.env)).text();
  // the bar's own bird is the one <img>
  assert.doesNotMatch(html, /<script>|<img src=x/);
  assert.equal(html.match(/<img/g).length, 1);
  assert.match(html, /&lt;\/title&gt;&lt;script&gt;/);
});

test("shares: the worker sends the content host, /a/ and /api/shares to shares.js", async () => {
  const s = setup();
  const r = await worker.fetch(req("POST", "/api/shares", { body: form({ title: "Via worker" }, [["index.html", "<p>w"]]) }), s.env, s.ctx);
  assert.equal(r.status, 201);
  const got = await r.json();
  assert.match(await (await worker.fetch(req("GET", `/a/${got.id}`, { host: new URL(PAGES).host }), s.env, s.ctx)).text(), /Via worker/);
  const file = await worker.fetch(req("GET", `/${got.id}/1/`, { host: CONTENT, dest: "iframe" }), s.env, s.ctx);
  assert.equal(await file.text(), "<p>w");
  // the content host serves nothing of the site's
  assert.equal((await worker.fetch(req("GET", "/", { host: CONTENT }), s.env, s.ctx)).status, 404);
  assert.equal((await worker.fetch(req("GET", "/api/latest", { host: CONTENT }), s.env, s.ctx)).status, 404);
});

// #7649: the page's assets go with its share, and the content host
// serves each at /_blob/<id>, the address the page wrote, by its id alone
const AID = "a".repeat(31) + "b", AID2 = "c".repeat(32);
function blobReq(method, id, aid, { token, body, type, ip } = {}) {
  const r = req(method, `/api/shares/${id}/blobs${aid === undefined ? "" : "/" + aid}`, { token, body, ip });
  if (type) r.headers.set("Content-Type", type);
  return r;
}

test("shares: a shared page's assets go up with its token, and show at /_blob/<id> on the content host", async () => {
  const s = setup();
  const got = await share(s);
  const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 1, 2, 3]);
  // the token, or nothing
  assert.equal((await api(blobReq("PUT", got.id, AID, { body: png, type: "image/png" }), s.env, s.ctx)).status, 403);
  assert.equal((await api(blobReq("PUT", got.id, AID, { token: "nope", body: png, type: "image/png" }), s.env, s.ctx)).status, 403);
  assert.equal((await api(blobReq("GET", got.id, undefined), s.env, s.ctx)).status, 403);
  // a type an asset may be, a valid id, a body
  assert.equal((await api(blobReq("PUT", got.id, AID, { token: got.token, body: png, type: "text/html" }), s.env, s.ctx)).status, 415);
  assert.equal((await api(blobReq("PUT", got.id, "x", { token: got.token, body: png, type: "image/png" }), s.env, s.ctx)).status, 400);
  assert.equal((await api(blobReq("PUT", got.id, AID, { token: got.token, body: new Uint8Array(), type: "image/png" }), s.env, s.ctx)).status, 400);
  assert.equal((await api(blobReq("PUT", got.id, AID, { token: got.token, body: new Uint8Array(2 << 20 | 1), type: "image/svg+xml" }), s.env, s.ctx)).status, 413);
  const put = await api(blobReq("PUT", got.id, AID, { token: got.token, body: png, type: "image/png" }), s.env, s.ctx);
  assert.equal(put.status, 201, await put.clone().text());
  // again is an update, not a second
  assert.equal((await api(blobReq("PUT", got.id, AID, { token: got.token, body: png, type: "image/png" }), s.env, s.ctx)).status, 200);
  const list = await (await api(blobReq("GET", got.id, undefined, { token: got.token }), s.env, s.ctx)).json();
  assert.deepEqual(list.blobs, [{ id: AID, type: "image/png", bytes: png.length }]);
  assert.equal(list.maxFiles, MAX_BLOBS);

  // served as uploaded, sandboxed when opened as a document
  const b = await content(req("GET", `/_blob/${AID}`, { host: CONTENT, dest: "image" }), s.env);
  assert.equal(b.status, 200);
  assert.deepEqual(new Uint8Array(await b.arrayBuffer()), png);
  assert.equal(b.headers.get("Content-Type"), "image/png");
  assert.equal(b.headers.get("X-Content-Type-Options"), "nosniff");
  assert.match(b.headers.get("Content-Security-Policy"), /^sandbox; default-src 'none'/);
  // opened by itself in a tab too: the page may link to it
  assert.equal((await content(req("GET", `/_blob/${AID}`, { host: CONTENT, dest: "document" }), s.env)).status, 200);
  assert.equal((await content(req("GET", `/_blob/${AID2}`, { host: CONTENT, dest: "image" }), s.env)).status, 404);
  // through the worker, on the content host only
  assert.equal((await worker.fetch(req("GET", `/_blob/${AID}`, { host: CONTENT, dest: "image" }), s.env, s.ctx)).status, 200);

  // deleted: gone there
  const del = await (await api(blobReq("DELETE", got.id, AID, { token: got.token }), s.env, s.ctx)).json();
  assert.equal(del.deleted, true);
  assert.equal((await content(req("GET", `/_blob/${AID}`, { host: CONTENT, dest: "image" }), s.env)).status, 404);
  assert.equal(s.env.SHARES.objs.has(`${got.id}/_blob/${AID}`), false);
  assert.equal((await (await api(blobReq("DELETE", got.id, AID, { token: got.token }), s.env, s.ctx)).json()).deleted, false);
});

test("shares: an asset id another share holds is refused, and a takedown takes the assets with it", async () => {
  const s = setup();
  const one = await share(s), two = await share(s);
  const body = new TextEncoder().encode("a,b\n1,2\n");
  assert.equal((await api(blobReq("PUT", one.id, AID, { token: one.token, body, type: "text/csv" }), s.env, s.ctx)).status, 201);
  // first claim wins: another share can't put over it, nor take it down
  assert.equal((await api(blobReq("PUT", two.id, AID, { token: two.token, body: new TextEncoder().encode("x"), type: "text/plain" }), s.env, s.ctx)).status, 409);
  assert.equal((await api(blobReq("DELETE", two.id, AID, { token: two.token }), s.env, s.ctx)).status, 409);
  assert.equal(await (await content(req("GET", `/_blob/${AID}`, { host: CONTENT, dest: "empty" }), s.env)).text(), "a,b\n1,2\n");

  const down = await api(req("DELETE", `/api/shares/${one.id}`, { token: one.token }), s.env, s.ctx);
  assert.equal(down.status, 200);
  await s.settle();
  assert.equal((await content(req("GET", `/_blob/${AID}`, { host: CONTENT, dest: "image" }), s.env)).status, 404);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM blobs").get().n, 0);
  assert.equal([...s.env.SHARES.objs.keys()].some((k) => k.startsWith(`${one.id}/`)), false);
  // the id is free again
  assert.equal((await api(blobReq("PUT", two.id, AID, { token: two.token, body, type: "text/csv" }), s.env, s.ctx)).status, 201);
  // a share gone: its assets' calls are 404s
  assert.equal((await api(blobReq("PUT", one.id, AID2, { token: one.token, body, type: "text/csv" }), s.env, s.ctx)).status, 404);
});

// The content host serves /_blob/<id> by the id alone: an id a share's
// page still names after its asset went (its data, an older copy, one
// refused for its size) must never be another share's to fill, or its
// page shows a stranger's image, or runs their script or SVG.
test("shares: an id a share took down or was refused stays that share's, while it is up", async () => {
  const s = setup();
  const one = await share(s), two = await share(s);
  const js = new TextEncoder().encode("parent.postMessage('owned', '*')");
  const ok = new TextEncoder().encode("console.log(1)");
  const put = (sh, aid, body, type = "text/javascript") => api(blobReq("PUT", sh.id, aid, { token: sh.token, body, type }), s.env, s.ctx);
  assert.equal((await put(one, AID, ok)).status, 201);
  assert.equal((await (await api(blobReq("DELETE", one.id, AID, { token: one.token }), s.env, s.ctx)).json()).deleted, true);
  // taken down: not served, not listed, and not another share's to take
  assert.equal((await content(req("GET", `/_blob/${AID}`, { host: CONTENT, dest: "script" }), s.env)).status, 404);
  assert.deepEqual((await (await api(blobReq("GET", one.id, undefined, { token: one.token }), s.env, s.ctx)).json()).blobs, []);
  assert.equal((await put(two, AID, js)).status, 409);
  assert.equal((await api(blobReq("DELETE", two.id, AID, { token: two.token }), s.env, s.ctx)).status, 409);
  assert.equal((await content(req("GET", `/_blob/${AID}`, { host: CONTENT, dest: "script" }), s.env)).status, 404);
  // refused for its type or size: the same
  assert.equal((await put(one, AID2, ok, "text/html")).status, 415);
  assert.equal((await put(two, AID2, js)).status, 409);
  const id3 = "d".repeat(32);
  assert.equal((await put(one, id3, new Uint8Array(2 << 20 | 1), "image/svg+xml")).status, 413);
  assert.equal((await put(two, id3, js, "image/svg+xml")).status, 409);
  // the share itself puts it up again
  assert.equal((await put(one, AID, ok)).status, 201);
  assert.equal(await (await content(req("GET", `/_blob/${AID}`, { host: CONTENT, dest: "script" }), s.env)).text(), "console.log(1)");
  // a takedown lets them go
  assert.equal((await api(req("DELETE", `/api/shares/${one.id}`, { token: one.token }), s.env, s.ctx)).status, 200);
  await s.settle();
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM blobs").get().n, 0);
});

test("shares: a share's assets keep to its budget and an address's hourly asks", async () => {
  const s = setup();
  const got = await share(s);
  s.env.SHARES_DB.raw.prepare("INSERT INTO blobs (id, share, type, bytes, created) VALUES (?, ?, 'text/plain', ?, 0)").run(AID2, got.id, (100 << 20) - 3);
  const four = new Uint8Array(4);
  const r = await api(blobReq("PUT", got.id, AID, { token: got.token, body: four, type: "text/plain" }), s.env, s.ctx);
  assert.equal(r.status, 413);
  assert.match((await r.json()).error, /at most 256 files, 100 MB together/);
  // replacing one counts its new size, not both
  assert.equal((await api(blobReq("PUT", got.id, AID2, { token: got.token, body: four, type: "text/plain" }), s.env, s.ctx)).status, 200);
  assert.equal((await api(blobReq("PUT", got.id, AID, { token: got.token, body: four, type: "text/plain" }), s.env, s.ctx)).status, 201);

  for (let i = 0; i < BLOB_RATE; i++) await api(blobReq("DELETE", got.id, AID2, { token: got.token, ip: "203.0.113.9" }), s.env, s.ctx);
  assert.equal((await api(blobReq("DELETE", got.id, AID2, { token: got.token, ip: "203.0.113.9" }), s.env, s.ctx)).status, 429);
});

test("shares: links and content addresses from usemagpie.ai go to the domain shared pages are on", async () => {
  const s = setup();
  const ask = (method, url, headers) => worker.fetch(new Request(url, { method, headers }), s.env, s.ctx);
  const got = await share(s);
  for (const [from, to] of [
    [`https://usemagpie.ai/a/${got.id}`, `${PAGES}/a/${got.id}`],
    [`https://www.usemagpie.ai/a/${got.id}`, `https://usemagpie.ai/a/${got.id}`],
    [`http://usemagpie.ai/a/${got.id}/more.html?tab=2`, `${PAGES}/a/${got.id}/more.html?tab=2`],
    [`https://usemagpie.ai/a/${got.id}/og.svg`, `${PAGES}/a/${got.id}/og.svg`],
    // a path that could name another host names none
    ["https://usemagpie.ai/a//evil.example/", `${PAGES}/a//evil.example/`],
    [`https://a.usemagpie.ai/${got.id}/1/app.css?v=1`, `https://${CONTENT}/${got.id}/1/app.css?v=1`],
    ["https://a.usemagpie.ai//evil.example/", `https://${CONTENT}//evil.example/`],
    [`http://magpieusercontent.com/a/${got.id}`, `${PAGES}/a/${got.id}`],
    [`http://${CONTENT}/${got.id}/1/`, `https://${CONTENT}/${got.id}/1/`],
  ])
    for (const method of ["GET", "HEAD"]) {
      const r = await ask(method, from);
      assert.deepEqual([r.status, r.headers.get("Location")], [301, to], from);
    }
  // a page's own fetch of a file follows across the hosts only if told it may
  assert.equal((await ask("GET", `https://a.usemagpie.ai/${got.id}/1/app.css`)).headers.get("Access-Control-Allow-Origin"), "*");
  // and where they go answers
  const w = await ask("GET", `${PAGES}/a/${got.id}`);
  assert.equal(w.status, 200);
  assert.match(await w.text(), /<title>Q3 report<\/title>/);
  assert.equal(await (await ask("GET", `https://${CONTENT}/${got.id}/1/`, { "Sec-Fetch-Dest": "iframe" })).text(), PAGE);
  // the content opened at the top goes to the link
  assert.equal((await ask("GET", `https://${CONTENT}/${got.id}/1/`, { "Sec-Fetch-Dest": "document" })).headers.get("Location"), `${PAGES}/a/${got.id}`);
});

test("shares: the shared pages' domain has none of the site on it, and both answer the API", async () => {
  const s = setup();
  s.env.ASSETS = { fetch: async () => new Response("the site") };
  const ask = (method, url, init) => worker.fetch(new Request(url, { method, ...init }), s.env, s.ctx);
  for (const path of ["/docs", "/install.sh", "/download/mac", "/groups", "/api/groups", "/api/library", "/index.html", "/a/nope", "/img/magpie-small.svg"]) {
    const r = await ask("GET", PAGES + path);
    assert.equal(r.status, 404, path);
    assert.doesNotMatch(await r.text(), /the site/, path);
  }
  const home = await ask("GET", PAGES + "/");
  assert.deepEqual([home.status, new URL(home.headers.get("Location")).href], [302, "https://usemagpie.ai/"]);
  // a magpie shares through usemagpie.ai, never sent elsewhere with its
  // token; the page's own calls go to the page's host
  for (const host of ["https://usemagpie.ai", PAGES]) {
    const made = await ask("POST", host + "/api/shares", { body: form({ title: "T", description: "" }, [["index.html", PAGE]]), headers: { "CF-Connecting-IP": "198.51.100.7" } });
    assert.equal(made.status, 201, host);
    const got = await made.json();
    assert.equal(got.url, `${PAGES}/a/${got.id}`);
    assert.equal((await ask("GET", `${host}/api/shares/${got.id}/bundle`)).status, 200, host);
    assert.equal((await ask("DELETE", `${host}/api/shares/${got.id}`, { headers: { Authorization: "Bearer " + got.token } })).status, 200, host);
    assert.equal((await ask("GET", `${host}/api/shares/nope`)).status, 404, host);
  }
});

test("shares: OpenGraph preview SVG card and Remix portable bundle endpoint", async () => {
  const s = setup();
  const got = await share(s, [["index.html", PAGE], ["app.css", "p{color:blue}"]], { title: "Metrics <Q4>", description: "Quarterly KPIs" });

  // Page includes og:image and twitter:card
  const pg = await page(req("GET", `/a/${got.id}`), s.env);
  const html = await pg.text();
  assert.match(html, new RegExp(`<meta property="og:image" content="https://magpieusercontent\\.com/a/${got.id}/og\\.svg">`));
  assert.match(html, /<meta name="twitter:card" content="summary_large_image">/);

  // /a/<id>/og.svg returns escaped SVG card
  const og = await page(req("GET", `/a/${got.id}/og.svg`), s.env);
  assert.equal(og.status, 200);
  assert.match(og.headers.get("Content-Type"), /image\/svg\+xml/);
  const svg = await og.text();
  assert.match(svg, /<svg /);
  assert.match(svg, /Metrics &lt;Q4&gt;/);
  assert.doesNotMatch(svg, /<Q4>/);

  // /api/shares/<id>/bundle serves base64 files for Remix
  const br = await api(req("GET", `/api/shares/${got.id}/bundle`), s.env, s.ctx);
  assert.equal(br.status, 200);
  const bj = await br.json();
  assert.equal(bj.title, "Metrics <Q4>");
  assert.equal(bj.files.length, 2);
  const idx = bj.files.find((f) => f.path === "index.html");
  assert.equal(Buffer.from(idx.contentBase64, "base64").toString("utf8"), PAGE);

  // Invite-only share blocks unauthenticated bundle fetch
  s.env.SHARES_DB.raw.prepare("UPDATE shares SET access = 'invited' WHERE id = ?").run(got.id);
  const denied = await api(req("GET", `/api/shares/${got.id}/bundle`), s.env, s.ctx);
  assert.equal(denied.status, 403);
  const okWithTok = await api(req("GET", `/api/shares/${got.id}/bundle`, { token: got.token }), s.env, s.ctx);
  assert.equal(okWithTok.status, 200);
});

test("shares: a page is served, and bundled, without its server code", async () => {
  const s = setup();
  const code = "export default 1";
  const files = (...names) => [["index.html", PAGE], ["app.js", "1"], ...names.map((n) => [n, code])];
  for (const [caps, up, own, entries] of [
    [{ endpoints: { paths: {} }, server: {} }, ["_Endpoints.js", "server/endpoints.js", "server.js"], [], { endpoints: "_Endpoints.js", server: "server.js" }],
    [{ endpoints: { entry: "./run//go.js", paths: {} }, db: {} }, ["run/go.js", "_server.js"], ["run/a.js", "server.js"], { endpoints: "run/go.js", db: undefined }],
    [{ server: {} }, [], ["endpoints.js", "api/endpoints.js"], { server: undefined }],
  ]) {
    const got = await share(s, files(...up, ...own), { title: "Q3", capabilities: caps });
    const file = async (n) => (await content(req("GET", `/${got.id}/1/${n}`, { host: CONTENT }), s.env)).status;
    for (const n of up) assert.equal(await file(n), 404, n);
    for (const n of ["", "app.js", ...own]) assert.equal(await file(n), 200, n);
    const b = await (await api(req("GET", `/api/shares/${got.id}/bundle`), s.env, s.ctx)).json();
    assert.deepEqual(b.files.map((f) => f.path).sort(), files(...own).map(([p]) => p).sort());
    // the copy still says which file ran, one that isn't there
    for (const [c, entry] of Object.entries(entries)) assert.equal(b.capabilities[c].entry, entry, c);
  }
});

test("shares: a bundle's files come back as they went up, whatever their size", async () => {
  const s = setup();
  const big = Buffer.alloc(3 * 393216 + 1000);
  for (let i = 0; i < big.length; i++) big[i] = (i * 31 + (i >> 8)) & 255;
  const got = await share(s, [["index.html", PAGE], ["big.bin", big], ["one\"quote.txt", "x"], ["empty.txt", ""]], { title: "Files" });
  const r = await api(req("GET", `/api/shares/${got.id}/bundle`), s.env, s.ctx);
  assert.equal(r.status, 200);
  const files = Object.fromEntries((await r.json()).files.map((f) => [f.path, Buffer.from(f.contentBase64, "base64")]));
  assert.ok(files["big.bin"].equals(big));
  assert.equal(files["index.html"].toString(), PAGE);
  assert.equal(files["empty.txt"].length, 0);
});

test("shares: bundles and shares an address asks for are counted by an IPv6 subscriber, not each address", async () => {
  const s = setup();
  const got = await share(s, [["index.html", PAGE]], { title: "Files" });
  const ask = async (ip) => {
    const r = req("GET", `/api/shares/${got.id}/bundle`);
    r.headers.set("CF-Connecting-IP", ip);
    return (await api(r, s.env, s.ctx)).status;
  };
  for (let i = 0; i < 120; i++) assert.equal(await ask(`2001:db8:1:2::${(i + 1).toString(16)}`), 200, String(i));
  assert.equal(await ask("2001:db8:1:2:ffff::9"), 429);
  assert.equal(await ask("2001:db8:1:3::1"), 200);
  assert.equal(await ask("203.0.113.77"), 200);
});

test("shares: live shared page includes shell parity controls while static page emits zero script", async () => {
  const s = setup();
  // Static non-live share: zero <script>
  const stat = await share(s, [["index.html", PAGE]], { title: "Static" });
  const statHtml = await (await page(req("GET", `/a/${stat.id}`), s.env)).text();
  assert.doesNotMatch(statHtml, /<script/);

  // Live-enabled share: emits theme, width, source, remix, access controls & modals
  s.env.LIVE = { get: () => ({ fetch: async () => new Response("{}") }) };
  s.env.LIVE_KEY = "test-live-key-0123456789";
  const liveShare = await share(s, [["index.html", PAGE]], { title: "Live App", capabilities: { db: {} } });
  const liveHtml = await (await page(req("GET", `/a/${liveShare.id}`), s.env)).text();
  for (const cls of ["theme-btn", "width-btn", "src-btn", "remix-btn", "access-btn", "src-modal", "remix-modal", "access-modal"]) {
    assert.ok(liveHtml.includes(cls), `live page missing ${cls}`);
  }
  assert.ok(liveHtml.includes("X-Owner-Key"), "owner access drawer must authenticate with X-Owner-Key");
  assert.equal(liveHtml.match(/<img/g).length, 1, "brand bird stays the sole <img>");
});
