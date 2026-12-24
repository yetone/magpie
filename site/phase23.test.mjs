import test from "node:test";
import assert from "node:assert/strict";
import { api as shareAPI } from "./shares.js";
import { api as liveAPI } from "./live.js";
import { d1 } from "./d1stub.mjs";
import { bucket } from "./r2stub.mjs";
import { namespace } from "./livestub.mjs";

function makeEnv() {
  const env = {
    SHARES_DB: d1(),
    SHARES: bucket(),
    LIVE: namespace(),
    LIVE_KEY: "test-live-secret-key-phase23",
  };
  const waits = [];
  const ctx = { waitUntil: (p) => waits.push(p) };
  return { env, ctx };
}

async function postShare(s, caps, ownerId = "u_0123456789abcdef01234567") {
  const f = new FormData();
  f.set("meta", JSON.stringify({
    title: "Searchable Share",
    description: "desc",
    files: ["index.html"],
    capabilities: caps,
    owner: ownerId,
  }));
  f.set("0", new Blob(["<!doctype html><p>ok</p>"]));
  const res = await shareAPI(new Request("https://magpieusercontent.com/api/shares", {
    method: "POST",
    headers: { "CF-Connecting-IP": "198.51.100.23" },
    body: f,
  }), s.env, s.ctx);
  assert.equal(res.status, 201, await res.clone().text());
  return res.json();
}

async function signVisitor(s, name, ip = "198.51.100.24") {
  const res = await liveAPI(new Request("https://magpieusercontent.com/api/visitors", {
    method: "POST",
    headers: { "Content-Type": "application/json", "CF-Connecting-IP": ip },
    body: JSON.stringify({ name }),
  }), s.env, s.ctx);
  assert.equal(res.status, 201, await res.clone().text());
  return res.json();
}

test("Phase 23: rt/search searches share-scoped collaborators with familiar filter and zero cross-share leakage", async () => {
  const s = makeEnv();
  const sh1 = await postShare(s, { user: { scopes: ["profile"] }, db: {} }, "u_0123456789abcdef01234567");
  const sh2 = await postShare(s, { user: { scopes: ["profile"] }, db: {} }, "u_fedcba9876543210fedcba98");

  const vBob = await signVisitor(s, "Bob Collaborator", "198.51.100.31");
  const vGuest = await signVisitor(s, "Bob PendingGuest", "198.51.100.32");
  const vOther = await signVisitor(s, "Bob UnrelatedShare", "198.51.100.33");

  // Grant vBob ACL on sh1, vOther ACL on sh2, and add vGuest as pending request on sh1.
  await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${sh1.id}/access`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${sh1.token}` },
    body: JSON.stringify({ inviteVisitor: vBob.id, inviteRole: "interact" }),
  }), s.env, s.ctx);

  await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${sh2.id}/access`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${sh2.token}` },
    body: JSON.stringify({ inviteVisitor: vOther.id, inviteRole: "interact" }),
  }), s.env, s.ctx);

  // Set sh1 to invited so vGuest can submit a pending request.
  await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${sh1.id}/access`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${sh1.token}` },
    body: JSON.stringify({ access: "invited" }),
  }), s.env, s.ctx);
  const reqRes = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${sh1.id}/requests`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "CF-Connecting-IP": "198.51.100.32" },
    body: JSON.stringify({ visitor: vGuest.key, note: "please let me in" }),
  }), s.env, s.ctx);
  assert.equal(reqRes.status, 201, await reqRes.clone().text());

  // Obtain session token for vBob on sh1.
  const sessRes = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${sh1.id}/session`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ visitor: vBob.key }),
  }), s.env, s.ctx);
  assert.equal(sessRes.status, 200, await sessRes.clone().text());
  const sess = await sessRes.json();

  // Broad search for "bob" returns both Bob Collaborator and Bob PendingGuest, NEVER Bob UnrelatedShare!
  const rAll = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${sh1.id}/rt/search`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ t: sess.token, query: "bob", familiar: false }),
  }), s.env, s.ctx);
  assert.equal(rAll.status, 200);
  const allUsers = (await rAll.json()).users;
  assert.deepEqual(allUsers.map((u) => u.name), ["Bob Collaborator", "Bob PendingGuest"]);
  assert.ok(!allUsers.some((u) => u.email !== undefined), "must never leak email");

  // Familiar search filters out pending guest requester, keeps ACL collaborator.
  const rFam = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${sh1.id}/rt/search`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ t: sess.token, query: "bob", familiar: true }),
  }), s.env, s.ctx);
  assert.equal(rFam.status, 200);
  const famUsers = (await rFam.json()).users;
  assert.deepEqual(famUsers.map((u) => u.name), ["Bob Collaborator"]);

  // Query > 100 chars returns [].
  const rLong = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${sh1.id}/rt/search`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ t: sess.token, query: "a".repeat(101) }),
  }), s.env, s.ctx);
  assert.deepEqual((await rLong.json()).users, []);

  // Share without profile scope returns [].
  const shNoScope = await postShare(s, { user: {}, db: {} }, "u_111111111111111111111111");
  const sNo = await (await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${shNoScope.id}/session`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  }), s.env, s.ctx)).json();
  const rNo = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${shNoScope.id}/rt/search`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ t: sNo.token, query: "hidden" }),
  }), s.env, s.ctx);
  assert.deepEqual((await rNo.json()).users, []);
});
