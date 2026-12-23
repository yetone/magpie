import test from "node:test";
import assert from "node:assert/strict";
import { api as shareAPI, page as sharePage, oembed as shareOEmbed } from "./shares.js";
import { api as liveAPI, ShareLive } from "./live.js";
import { d1 } from "./d1stub.mjs";
import { bucket } from "./r2stub.mjs";
import { namespace } from "./livestub.mjs";

function makeEnv() {
  const env = {
    SHARES_DB: d1(),
    SHARES: bucket(),
    LIVE: namespace(),
    LIVE_KEY: "test-live-secret-key-phase17",
  };
  const waits = [];
  const ctx = { waitUntil: (p) => waits.push(p) };
  return { env, ctx, settle: () => Promise.all(waits.splice(0)) };
}

async function publishShare({ env, ctx }, { title, caps, access, html = "<!doctype html><title>Demo</title><p>ok</p>" }) {
  const form = new FormData();
  form.set("meta", JSON.stringify({ title, description: "desc", files: ["index.html"], capabilities: caps || {} }));
  form.set("0", new Blob([html], { type: "text/html" }));
  const req = new Request("https://magpieusercontent.com/api/shares", {
    method: "POST",
    headers: { "CF-Connecting-IP": "198.51.100.17" },
    body: form,
  });
  const res = await shareAPI(req, env, ctx);
  assert.equal(res.status, 201, await res.clone().text());
  const sh = await res.json();
  if (access) {
    const acc = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${sh.id}/access`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json", Authorization: "Bearer " + sh.token },
      body: JSON.stringify({ access }),
    }), env, ctx);
    assert.equal(acc.status, 200, await acc.clone().text());
  }
  return sh;
}

test("Phase 17: oEmbed JSON, ?embed=1 clean mode, and invited frame-ancestors isolation", async () => {
  const s = makeEnv();
  const pub = await publishShare(s, { title: "Public Board", caps: {} });
  const priv = await publishShare(s, { title: "Secret Board", caps: { db: {} }, access: "invited" });

  // 1. oEmbed returns standard 1.0 JSON for public share pointing to ?embed=1.
  const oeRes = await shareOEmbed(new Request(`https://usemagpie.ai/api/oembed?url=${encodeURIComponent(pub.url)}&maxwidth=900&maxheight=500`), s.env);
  assert.equal(oeRes.status, 200);
  const oe = await oeRes.json();
  assert.equal(oe.type, "rich");
  assert.equal(oe.version, "1.0");
  assert.equal(oe.title, "Public Board");
  assert.equal(oe.width, 900);
  assert.equal(oe.height, 500);
  assert.match(oe.html, /\?embed=1/);
  assert.match(oe.thumbnail_url, /\/og\.svg$/);

  // 2. oEmbed refuses invited share with 404 (no metadata leak).
  const oePriv = await shareOEmbed(new Request(`https://usemagpie.ai/api/oembed?url=${encodeURIComponent(priv.url)}`), s.env);
  assert.equal(oePriv.status, 404);

  // 3. ?embed=1 hides <header> on public share and preserves zero-script static shares.
  const embRes = await sharePage(new Request(`${pub.url}?embed=1`), s.env);
  assert.equal(embRes.status, 200);
  const embHTML = await embRes.text();
  assert.ok(!embHTML.includes("<header>"), "embed=1 should omit top header");
  assert.ok(!embHTML.includes("<script"), "static embed share must stay zero-script");
  assert.ok(embHTML.includes('type="application/json+oembed"'), "public page should expose oEmbed discovery link");

  // 4. Invited share sets frame-ancestors 'none' and exposes no oEmbed link.
  const privRes = await sharePage(new Request(priv.url), s.env);
  assert.equal(privRes.status, 200);
  assert.match(privRes.headers.get("Content-Security-Policy") || "", /frame-ancestors 'none'/);
  const privHTML = await privRes.text();
  assert.ok(!privHTML.includes("application/json+oembed"));
});

test("Phase 17: shared rt/reads cross-share read-only snapshots", async () => {
  const s = makeEnv();
  const source = await publishShare(s, { title: "Catalog", caps: { db: {} } });
  const privSource = await publishShare(s, { title: "Private Catalog", caps: { db: {} }, access: "invited" });

  // Seed source share's DB via share bearer token.
  const seedRes = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${source.id}/rt/db`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Authorization: "Bearer " + source.token },
    body: JSON.stringify({ op: "set", path: "items/i1", data: { name: "Shared Seed", price: 19 } }),
  }), s.env, s.ctx);
  assert.equal(seedRes.status, 200, await seedRes.clone().text());

  // Create reader share declaring reads.sources pointing to both public and private shares.
  const reader = await publishShare(s, {
    title: "Reader",
    caps: { db: {}, reads: { sources: { catalog: source.id, secret: privSource.id } } },
  });

  // Read public sibling share via rt/reads (get) -> 200.
  const getRes = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${reader.id}/rt/reads`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Authorization: "Bearer " + reader.token },
    body: JSON.stringify({ alias: "catalog", op: "get", path: "items/i1" }),
  }), s.env, s.ctx);
  assert.equal(getRes.status, 200, await getRes.clone().text());
  const got = await getRes.json();
  assert.equal(got.doc.data.name, "Shared Seed");

  // Attempt write via rt/reads -> 403 not_permitted.
  const writeRes = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${reader.id}/rt/reads`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Authorization: "Bearer " + reader.token },
    body: JSON.stringify({ alias: "catalog", op: "set", path: "items/i2", data: { hack: true } }),
  }), s.env, s.ctx);
  assert.equal(writeRes.status, 403);

  // Attempt reading invited sibling share -> 404.
  const privRead = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${reader.id}/rt/reads`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Authorization: "Bearer " + reader.token },
    body: JSON.stringify({ alias: "secret", op: "get", path: "items/i1" }),
  }), s.env, s.ctx);
  assert.equal(privRead.status, 404);
});

test("rt/reads: a page never reads what its visitor keeps for themselves on another share", async () => {
  const s = makeEnv();
  const post = (path, body) => liveAPI(new Request(`https://magpieusercontent.com${path}`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "CF-Connecting-IP": "198.51.100.18" },
    body: JSON.stringify(body),
  }), s.env, s.ctx);
  const ok = async (r, status = 200) => {
    assert.equal(r.status, status, await r.clone().text());
    return r.json();
  };
  const diary = await publishShare(s, { title: "Diary", caps: { db: { rules: [{ path: "notes", read: "self", write: "self" }, { path: "notes/{self}", read: "view", write: "interact" }] }, user: {} } });
  const nosy = await publishShare(s, { title: "Nosy", caps: { db: {}, user: {}, reads: { sources: { diary: diary.id } } } });

  // one visitor, the same id on both
  const ann = await ok(await post("/api/visitors", { name: "Ann" }), 201);
  const there = await ok(await post(`/api/shares/${diary.id}/session`, { visitor: ann.key }));
  const here = await ok(await post(`/api/shares/${nosy.id}/session`, { visitor: ann.key }));
  const own = `data/users/${ann.id}`;
  await ok(await post(`/api/shares/${diary.id}/rt/db`, { t: there.token, op: "set", path: own + "/d1", data: { text: "private" } }));
  await ok(await post(`/api/shares/${diary.id}/rt/db`, { t: there.token, op: "set", path: "notes/" + ann.id, data: { text: "private too" } }));
  await ok(await post(`/api/shares/${diary.id}/rt/db`, { t: there.token, op: "set", path: "pub/p1", data: { text: "public" } }));
  const mine = await ok(await post(`/api/shares/${diary.id}/rt/db`, { t: there.token, op: "get", path: own + "/d1" }));
  assert.equal(mine.doc.data.text, "private", "Ann reads her own on the page it is on");

  const reads = (c) => post(`/api/shares/${nosy.id}/rt/reads`, { t: here.token, alias: "diary", ...c });
  assert.equal((await ok(await reads({ op: "get", path: "pub/p1" }))).doc.data.text, "public");
  assert.equal((await ok(await reads({ op: "get", path: own + "/d1" }))).doc, null, "another page read the visitor's own document");
  assert.equal((await ok(await reads({ op: "get", path: "notes/" + ann.id }))).doc, null, "another page read the visitor's {self} document");
  assert.deepEqual((await ok(await reads({ op: "query", collection: own }))).docs, [], "another page listed the visitor's own documents");
});
