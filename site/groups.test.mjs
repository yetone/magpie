// node --test site/: shared routing groups (groups.js), on a D1 stood in
// for by node:sqlite.
import { test } from "node:test";
import assert from "node:assert/strict";
import { DatabaseSync } from "node:sqlite";
import { readFileSync } from "node:fs";
import { api, page, prune, ROUTING, RATE, ASK_RATE, MAX_FORMAT, MAX_MEMBERS, MAX_MODELS, MAX_PATTERNS, PER_PAGE } from "./groups.js";
import worker from "./worker.js";

// d1 is the part of D1's API groups.js uses
function d1() {
  const db = new DatabaseSync(":memory:");
  const stmt = (sql, args = []) => ({
    bind: (...a) => {
      if (a.length > 100) throw new Error("D1 binds at most 100 values");
      return stmt(sql, a);
    },
    run: async () => {
      const r = db.prepare(sql).run(...args);
      return { success: true, meta: { changes: Number(r.changes) } };
    },
    first: async () => db.prepare(sql).get(...args) ?? null,
    all: async () => ({ results: db.prepare(sql).all(...args) }),
    async exec() {
      return /^\s*(SELECT|.*RETURNING)/is.test(sql) ? this.all() : this.run();
    },
  });
  return {
    raw: db,
    prepare: (sql) => stmt(sql),
    async batch(list) {
      db.exec("BEGIN");
      try {
        const out = [];
        for (const s of list) out.push(await s.exec());
        db.exec("COMMIT");
        return out;
      } catch (e) {
        db.exec("ROLLBACK");
        throw e;
      }
    },
  };
}

const store = new Map();
globalThis.caches ??= {
  default: {
    match: async (req) => (store.has(req.url) ? new Response(store.get(req.url), { headers: { "Content-Type": "application/json" } }) : undefined),
    put: async (req, res) => void store.set(req.url, await res.text()),
  },
};

function setup() {
  store.clear();
  const env = { SHARES_DB: d1(), SHARE_ADMIN: "admin-secret-token" };
  const waits = [];
  const ctx = { waitUntil: (p) => waits.push(p) };
  return { env, ctx, settle: () => Promise.all(waits.splice(0)) };
}

function req(method, path, { body, token, ip = "198.51.100.7", lang } = {}) {
  const headers = { "CF-Connecting-IP": ip };
  if (token) headers.Authorization = "Bearer " + token;
  if (lang) headers["Accept-Language"] = lang;
  return new Request(`https://usemagpie.ai${path}`, { method, body: body === undefined ? undefined : typeof body === "string" ? body : JSON.stringify(body), headers });
}

const GROUP = {
  magpie: "routing-group",
  version: 2,
  group: {
    id: "coding",
    name: "Coding",
    members: ["anthropic/claude-opus-4-6", "openai/gpt-5.5", "deepseek/deepseek-v4"],
    rules: [{ use: "deepseek/deepseek-v4", intent: "a quick question" }, { use: "openai/gpt-5.5", tokens: 200000 }],
    keys: ["k1"],
    accounts: { "anthropic/claude-opus-4-6": ["me@x"] },
    note: "my own",
  },
};
const meta = (o = {}) => ({ title: "Cheap first", description: "Cheap models first, Opus for hard ones", author: "earayu", public: true, group: GROUP, ...o });

async function share(s, o = {}, ip, now) {
  const r = await api(req("POST", "/api/groups", { body: meta(o), ip }), s.env, s.ctx, now);
  assert.equal(r.status, 201, await r.clone().text());
  return r.json();
}
const DEV = (n) => n.toString(16).padStart(32, "0");

test("groups: a shared group is answered back without what the app never shares, its token kept only hashed", async () => {
  const s = setup();
  const got = await share(s);
  assert.match(got.id, /^[a-z2-7]{12}$/);
  assert.equal(got.url, `https://usemagpie.ai/g/${got.id}`);
  assert.equal(got.version, 1);
  assert.ok(got.token.length >= 40);
  assert.equal(JSON.stringify(s.env.SHARES_DB.raw.prepare("SELECT * FROM groups").all()).includes(got.token), false);

  const r = await api(req("GET", `/api/groups/${got.id}`), s.env, s.ctx);
  assert.equal(r.status, 200);
  assert.match(r.headers.get("Cache-Control"), /public, max-age=60/);
  const one = await r.json();
  assert.equal(one.title, "Cheap first");
  assert.equal(one.author, "earayu");
  assert.equal(one.public, true);
  assert.equal(one.version, 1);
  assert.equal(one.uses, 0);
  assert.equal(one.likes, 0);
  assert.deepEqual(one.group.group.members, GROUP.group.members);
  assert.equal(one.group.magpie, "routing-group");
  assert.equal(one.group.version, 2);
  for (const k of ["keys", "accounts", "note"]) assert.equal(k in one.group.group, false, k);
});

test("groups: an update needs the token, or the admin's to take it down; a group taken down is gone", async () => {
  const s = setup();
  const got = await share(s);
  const put = (token, o = {}) => api(req("PUT", `/api/groups/${got.id}`, { body: meta(o), token }), s.env, s.ctx);
  assert.equal((await put("not-the-token")).status, 403);
  assert.equal((await put()).status, 403);
  const up = await put(got.token, { title: "Cheap first, v2", public: false });
  assert.equal(up.status, 200);
  assert.deepEqual(await up.json(), { id: got.id, url: got.url, version: 2 });
  const one = await (await api(req("GET", `/api/groups/${got.id}`), s.env, s.ctx)).json();
  assert.equal(one.title, "Cheap first, v2");
  assert.equal(one.public, false);
  assert.equal(one.version, 2);

  const other = await share(s);
  // a like and a use are dropped with the group
  await api(req("POST", "/api/groups/like", { body: { id: DEV(1), group: other.id, on: true } }), s.env, s.ctx);
  assert.equal((await api(req("DELETE", `/api/groups/${other.id}`, { token: got.token }), s.env, s.ctx)).status, 403);
  const del = await api(req("DELETE", `/api/groups/${other.id}`, { token: "admin-secret-token" }), s.env, s.ctx);
  assert.deepEqual(await del.json(), { deleted: true });
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM group_likes").get().n, 0);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM group_uses").get().n, 0);
  assert.equal((await api(req("DELETE", `/api/groups/${got.id}`, { token: got.token }), s.env, s.ctx)).status, 200);
  for (const id of [got.id, other.id]) {
    assert.equal((await api(req("GET", `/api/groups/${id}`), s.env, s.ctx)).status, 404);
    assert.equal((await api(req("PUT", `/api/groups/${id}`, { body: meta(), token: got.token }), s.env, s.ctx)).status, 404);
    const p = await page(req("GET", `/g/${id}`), s.env);
    assert.equal(p.status, 404);
    assert.match(await p.text(), /isn’t shared any more/);
  }
});

test("groups: what isn't a routing group, or carries a link, is turned away", async () => {
  const s = setup();
  const bad = async (body, want) => {
    const r = await api(req("POST", "/api/groups", { body }), s.env, s.ctx);
    assert.equal(r.status, 400, JSON.stringify(body).slice(0, 120));
    if (want) assert.match((await r.json()).error, want);
  };
  await bad("{not json");
  await bad(meta({ title: "Best at https://relay.example" }), /no links/);
  await bad(meta({ title: "Buy keys at cheapkeys.xyz" }), /no links/);
  await bad(meta({ description: "see www.example" }), /no links/);
  await bad(meta({ author: "relay.vip" }), /no links/);
  await bad(meta({ title: "   " }), /needs a title/);
  await bad(meta({ title: "x".repeat(81) }), /at most 80/);
  await bad(meta({ description: "x".repeat(301) }), /at most 300/);
  await bad(meta({ author: "x".repeat(41) }), /at most 40/);
  await bad(meta({ group: { ...GROUP, magpie: "plugin" } }), /routing group/);
  await bad(meta({ group: { ...GROUP, version: MAX_FORMAT + 1 } }), /version/);
  await bad(meta({ group: { ...GROUP, version: 0 } }), /version/);
  await bad(meta({ group: { ...GROUP, group: { ...GROUP.group, members: Array.from({ length: MAX_MEMBERS + 1 }, (_, i) => `p/m${i}`) } } }), /at most 64/);
  await bad(meta({ group: { ...GROUP, group: { ...GROUP.group, members: ["p/<script>"] } } }), /member/);
  await bad(meta({ group: { ...GROUP, group: { ...GROUP.group, members: [] } } }), /a member, or a pattern/);
  // a pattern alone is a group too
  const r = await api(req("POST", "/api/groups", { body: meta({ group: { ...GROUP, version: 1, group: { id: "c", name: "C", members: [], match: ["claude-*"] } } }) }), s.env, s.ctx);
  assert.equal(r.status, 201);
  // the list says it, so magpie counts what of it is here, and so does the page
  const [c] = (await (await api(req("GET", "/api/groups?sort=new"), s.env, s.ctx)).json()).groups;
  assert.deepEqual([c.members, c.match, c.named], [[], ["claude-*"], []]);
  // and the models it names of a pattern's provider beside its members
  await share(s, { title: "Named", group: { ...GROUP, group: { id: "d", name: "custom/name", members: ["custom/a"], match: ["free:custom/*"], weights: { "custom/a": 3, "custom/b": 1, "openai/x": 1 }, off: ["custom/c"], rules: [{ use: "custom/d", tokens: 9 }] } } });
  const d = (await (await api(req("GET", "/api/groups?sort=new&q=named"), s.env, s.ctx)).json()).groups[0];
  assert.deepEqual([d.members, d.named], [["custom/a"], ["custom/b", "custom/c", "custom/d"]]);
  // control characters and the marks that turn text around go; a title
  // the app's words have is kept (a model's name with a dot is no link)
  const ok = await share(s, { title: "Opus‮ 4.6 first\u0007", description: "line\none" });
  const one = await (await api(req("GET", `/api/groups/${ok.id}`), s.env, s.ctx)).json();
  assert.equal(one.title, "Opus 4.6 first");
  assert.equal(one.description, "line one");
  // a body over the size is refused before it is read
  const big = await api(req("POST", "/api/groups", { body: JSON.stringify(meta({ description: "x".repeat(70 << 10) })) }), s.env, s.ctx);
  assert.equal(big.status, 413);
});

test("groups: an update says the version it is of, and never goes over a newer one", async () => {
  const s = setup();
  const got = await share(s);
  const put = (o) => api(req("PUT", `/api/groups/${got.id}`, { body: meta(o), token: got.token }), s.env, s.ctx);
  const kept = () => ({ ...s.env.SHARES_DB.raw.prepare("SELECT * FROM groups").get() });
  assert.deepEqual(await (await put({ base: 1, title: "from the Mac" })).json(), { id: got.id, url: got.url, version: 2 });
  // the VPS still has version 1, or can't say which it has
  const was = kept();
  for (const base of [1, 0, 7]) {
    const r = await put({ base, title: "from the VPS" });
    assert.equal(r.status, 409, `base ${base}`);
    const a = await r.json();
    assert.equal(a.version, 2);
    assert.ok(a.error);
    assert.deepEqual(kept(), was, "a refused update changed the group");
  }
  // on purpose, over the version it was told of
  assert.equal((await (await put({ base: 2, title: "from the VPS" })).json()).version, 3);
  assert.equal(kept().title, "from the VPS");
  for (const base of ["3", 1.5, -1, {}, true]) assert.equal((await put({ base })).status, 400, `base ${JSON.stringify(base)}`);
  assert.equal(kept().version, 3);
});

test("groups: an update that only takes the names of the user's own providers off is no new version", async () => {
  const s = setup();
  const own = { ...GROUP.group, match: ["custom/*", "free:mine/*", "re:^mine/x"], weights: { "mine/a": 3, "openai/gpt-5.5": 1 }, off: ["mine/b"], rules: [{ use: "mine/a", tokens: 9 }] };
  const group = (g) => ({ group: { ...GROUP, group: { ...own, ...g } } });
  const got = await share(s, group());
  const put = async (o) => (await api(req("PUT", `/api/groups/${got.id}`, { body: meta(o), token: got.token }), s.env, s.ctx, Date.now() + 60_000)).json();
  const kept = () => ({ ...s.env.SHARES_DB.raw.prepare("SELECT version, title, body, updated FROM groups").get() });
  const clean = { match: ["custom/*", "free:custom/*", "re:^custom/x"], weights: { "custom/a": 3, "openai/gpt-5.5": 1 }, off: ["custom/b"], rules: [{ use: "custom/a", tokens: 9 }] };
  const was = kept();
  assert.match(was.body, /mine\//);
  assert.equal((await put({ base: 1, ...group(clean) })).version, 1);
  assert.doesNotMatch(kept().body, /mine\//);
  assert.deepEqual([kept().version, kept().updated], [1, was.updated]);
  // anything else is a new version
  assert.equal((await put({ base: 1, ...group({ ...clean, weights: { "custom/a": 2, "openai/gpt-5.5": 1 } }) })).version, 2);
  assert.equal((await put({ base: 2, ...group(clean), title: "Another" })).version, 3);
  assert.equal((await put({ base: 3, ...group({ ...clean, off: ["custom/b", "custom/c"] }), title: "Another" })).version, 4);
  assert.equal((await put({ base: 4, ...group({ ...clean, weights: { "custom/a": 3, "custom/gpt-5.5": 1 }, off: ["openai/b"] }), title: "Another" })).version, 5);
  // back to a name of the user's is no cleaning
  assert.equal((await put({ base: 5, ...group({ weights: { "custom/a": 3, "custom/gpt-5.5": 1 }, off: ["openai/b"] }), title: "Another" })).version, 6);
});

test("groups: the models a group's patterns matched are kept beside it, told and found", async () => {
  const s = setup();
  const models = ["bailian-token-plan/qwen4-max", "bailian-token-plan/glm-5.4", "custom/deepseek-v4"];
  const by = (o, g) => ({ group: { ...GROUP, group: { ...GROUP.group, members: [], rules: [], match: ["bailian-token-plan/*", "custom/*"], ...g }, ...o } });
  const got = await share(s, by({ models, unnamed: 2 }));
  const one = await (await api(req("GET", `/api/groups/${got.id}`), s.env, s.ctx)).json();
  assert.deepEqual([one.group.models, one.group.unnamed], [models, 2]);
  assert.equal("models" in one.group.group, false);
  const listed = async (q = "") => (await (await api(req("GET", "/api/groups?q=" + q), s.env, s.ctx)).json()).groups;
  const [card] = await listed();
  assert.deepEqual([card.members, card.match, card.models, card.unnamed], [[], ["bailian-token-plan/*", "custom/*"], models, 2]);
  assert.equal((await listed("GLM-5.4")).length, 1);
  assert.equal((await listed("glm-5.5")).length, 0);

  // the page and the gallery show them as models, the patterns as patterns
  const html = await (await page(req("GET", `/g/${got.id}`, { lang: "zh-CN" }), s.env)).text();
  for (const m of models) assert.ok(html.includes(`title="${m}"`), m);
  assert.match(html, /<h2>模型<span>5<\/span><\/h2>/);
  assert.match(html, /<dt>匹配<\/dt><dd><span class="m">bailian-token-plan\/\*<\/span>/);
  const list = await (await page(req("GET", "/groups"), s.env)).text();
  assert.match(list, /<span class="m">bailian-token-plan\/qwen4-max<\/span>/);
  assert.match(list, /<span class="arr">\+2<\/span>/);
  assert.doesNotMatch(list, /<span class="m">bailian-token-plan\/\*/);

  // one shared before magpie said them shows its patterns, and no count
  const old = await share(s, by({}, { rules: [{ use: "custom/a", tokens: 9 }] }), "198.51.100.8");
  const was = (await listed("cheap")).find((g) => g.id === old.id);
  assert.deepEqual([was.models, was.unnamed], [[], 0]);
  assert.doesNotMatch(await (await page(req("GET", `/g/${old.id}`), s.env)).text(), />0 models|all 0 models/);
  // a group with no pattern has said them all as members
  const plain = await share(s, { group: { ...GROUP, models, unnamed: 2 } }, "198.51.100.9");
  const kept = (await (await api(req("GET", `/api/groups/${plain.id}`), s.env, s.ctx)).json()).group;
  assert.equal("models" in kept || "unnamed" in kept, false);
});

test("groups: what a group's patterns match now is no new version of it", async () => {
  const s = setup();
  const by = (o, g) => ({ group: { ...GROUP, group: { ...GROUP.group, match: ["openai/*"], ...g }, ...o } });
  const got = await share(s, by({}));
  const put = async (o) => (await api(req("PUT", `/api/groups/${got.id}`, { body: meta(o), token: got.token }), s.env, s.ctx, Date.now() + 60_000)).json();
  const kept = () => ({ ...s.env.SHARES_DB.raw.prepare("SELECT version, body, models, updated FROM groups").get() });
  const was = kept();
  for (const o of [{ models: ["openai/gpt-5.5"] }, { models: ["openai/gpt-5.5", "openai/o9"], unnamed: 1 }, { unnamed: 3 }, {}]) {
    assert.equal((await put({ base: 1, ...by(o) })).version, 1, JSON.stringify(o));
    assert.deepEqual([kept().version, kept().updated], [1, was.updated]);
    const { group } = await (await api(req("GET", `/api/groups/${got.id}`), s.env, s.ctx)).json();
    assert.deepEqual([group.models, group.unnamed], [o.models, o.unnamed]);
  }
  await put({ base: 1, ...by({ models: ["openai/o9"] }) });
  assert.match(kept().models, /openai\/o9$/);
  // with a change of the group beside it, it is
  assert.equal((await put({ base: 1, ...by({ models: ["openai/gpt-5.5"] }, { routing: "weights" }) })).version, 2);
});

test("groups: the models a group's patterns matched are names, and only so many", async () => {
  const s = setup();
  const tried = async (o) => (await api(req("POST", "/api/groups", { body: meta({ group: { ...GROUP, group: { ...GROUP.group, match: ["openai/*"] }, ...o } }) }), s.env, s.ctx)).status;
  for (const o of [{ models: "openai/a" }, { models: {} }, { models: [1] }, { models: [""] }, { models: ["a b"] }, { models: ["<b>"] }, { models: ["x".repeat(201)] },
    { models: Array.from({ length: 201 }, (_, i) => "openai/m" + i) }, { unnamed: -1 }, { unnamed: 1.5 }, { unnamed: "3" }, { unnamed: ["mine/a"] }, { unnamed: 1e9 }])
    assert.equal(await tried(o), 400, JSON.stringify(o).slice(0, 60));
  assert.equal(await tried({ models: Array.from({ length: 200 }, (_, i) => "openai/m" + i), unnamed: 40 }), 201);
});

test("groups: two updates of one version at once: one goes up, the other is told of it", async () => {
  const s = setup();
  const got = await share(s);
  // the other computer's update lands between this one's read of the
  // version and its write
  const db = s.env.SHARES_DB, prepare = db.prepare;
  let once = true;
  db.prepare = (sql) => {
    if (once && /^UPDATE groups SET version/.test(sql)) {
      once = false;
      db.raw.prepare("UPDATE groups SET version = 2, title = 'theirs'").run();
    }
    return prepare(sql);
  };
  const r = await api(req("PUT", `/api/groups/${got.id}`, { body: meta({ base: 1 }), token: got.token }), s.env, s.ctx);
  assert.equal(once, false);
  assert.equal(r.status, 409);
  assert.equal((await r.json()).version, 2);
  assert.equal(db.raw.prepare("SELECT title FROM groups").get().title, "theirs");
});

// what a magpie from before base sends, byte for byte (taken from
// v0.1.7598's groupshare.Publish), and what it was answered
test("groups: an update from an older magpie, which sends no base, goes up as it did", async () => {
  const s = setup();
  const got = await share(s);
  const old = String.raw`{"author":"earayu","description":"","group":{"magpie":"routing-group","version":1,"group":{"id":"mine","name":"Mine","members":["custom/x","custom/y"],"routing":"order","rules":[{"use":"custom/y","tokens":200000}]}},"public":true,"title":"Cheap \u003cfirst\u003e"}`;
  for (const version of [2, 3]) {
    const r = await api(req("PUT", `/api/groups/${got.id}`, { body: old, token: got.token }), s.env, s.ctx);
    assert.equal(r.status, 200);
    assert.equal(r.headers.get("Cache-Control"), "no-store");
    assert.equal(await r.text(), `{"id":"${got.id}","url":"https://usemagpie.ai/g/${got.id}","version":${version}}`);
  }
  assert.deepEqual(JSON.parse(s.env.SHARES_DB.raw.prepare("SELECT body FROM groups").get().body), JSON.parse(old).group);
  assert.equal(await (await api(req("PUT", `/api/groups/${got.id}`, { body: old, token: "not-the-token" }), s.env, s.ctx)).text(), `{"error":"that isn't this group's token"}`);
});

test("groups: asked with a token, a group says whether it is its own; the token is never answered", async () => {
  const s = setup();
  const got = await share(s), other = await share(s);
  const get = async (token) => {
    const r = await api(req("GET", `/api/groups/${got.id}`, { token }), s.env, s.ctx);
    assert.equal(r.status, 200);
    const text = await r.text();
    for (const t of [got.token, other.token, "admin-secret-token"]) assert.equal(text.includes(t), false);
    return { cache: r.headers.get("Cache-Control"), one: JSON.parse(text) };
  };
  const mine = await get(got.token);
  assert.equal(mine.one.yours, true);
  assert.equal(mine.one.title, "Cheap first");
  assert.equal(mine.cache, "no-store");
  for (const t of [other.token, got.token.slice(0, -1), "admin-secret-token"]) {
    const a = await get(t);
    assert.equal(a.one.yours, false);
    assert.equal(a.cache, "no-store");
  }
  // anyone else's ask is as it was: no such field, and cached
  const anyone = await get();
  assert.equal("yours" in anyone.one, false);
  assert.equal(anyone.cache, "public, max-age=60");
});

test("groups: an address shares or updates at most RATE times an hour", async () => {
  const s = setup();
  const now = Date.UTC(2026, 10, 26, 10);
  let first;
  for (let i = 0; i < RATE; i++) {
    const r = await api(req("POST", "/api/groups", { body: meta() }), s.env, s.ctx, now);
    assert.equal(r.status, 201);
    first ??= await r.json();
  }
  assert.equal((await api(req("POST", "/api/groups", { body: meta() }), s.env, s.ctx, now)).status, 429);
  assert.equal((await api(req("PUT", `/api/groups/${first.id}`, { body: meta(), token: first.token }), s.env, s.ctx, now)).status, 429);
  // another address, and the next hour, are not held
  assert.equal((await api(req("POST", "/api/groups", { body: meta(), ip: "203.0.113.9" }), s.env, s.ctx, now)).status, 201);
  assert.equal((await api(req("POST", "/api/groups", { body: meta() }), s.env, s.ctx, now + 36e5)).status, 201);
  // reports and likes are counted apart from shares
  assert.equal((await api(req("POST", "/api/groups/report", { body: { id: DEV(1), groups: [first.id] } }), s.env, s.ctx, now)).status, 200);
  // the address itself is kept only hashed
  assert.equal(JSON.stringify(s.env.SHARES_DB.raw.prepare("SELECT * FROM asks").all()).includes("198.51.100.7"), false);
});

test("groups: the list has the listed groups alone, the most used or the newest first, and finds by name or model", async () => {
  const s = setup();
  const now = Date.UTC(2026, 10, 26, 10);
  const a = await share(s, { title: "Alpha" });
  const b = await share(s, { title: "Beta 100% off_peak", group: { ...GROUP, group: { ...GROUP.group, members: ["zhipu/glm-5", "moonshot/kimi-k3"] } } });
  const hidden = await share(s, { title: "Hidden one", public: false });
  // b is used by two apps, a by one
  for (const [d, ids] of [[1, [b.id]], [2, [b.id, a.id, hidden.id]]])
    assert.equal((await api(req("POST", "/api/groups/report", { body: { id: DEV(d), groups: ids } }), s.env, s.ctx, now)).status, 200);
  const list = async (q) => {
    const r = await api(req("GET", "/api/groups" + q), s.env, s.ctx, now);
    assert.equal(r.status, 200);
    return r.json();
  };
  const top = await list("?sort=top");
  assert.deepEqual(top.groups.map((g) => g.title), ["Beta 100% off_peak", "Alpha"]);
  assert.equal(top.groups[0].uses, 2);
  assert.deepEqual(top.groups[0].members, ["zhipu/glm-5", "moonshot/kimi-k3"]);
  assert.equal(top.groups[0].rules, 2);
  assert.equal(top.more, false);
  assert.equal("token" in top.groups[0], false);
  s.env.SHARES_DB.raw.prepare("UPDATE groups SET created = created + 1000 WHERE id = ?").run(a.id);
  store.clear();
  assert.deepEqual((await list("?sort=new")).groups.map((g) => g.title), ["Alpha", "Beta 100% off_peak"]);
  assert.deepEqual((await list("?q=KIMI")).groups.map((g) => g.title), ["Beta 100% off_peak"]);
  assert.deepEqual((await list("?q=100%25")).groups.map((g) => g.title), ["Beta 100% off_peak"]);
  // % and _ are the letters they are, not LIKE's wildcards
  assert.deepEqual((await list("?q=a%25")).groups, []);
  assert.deepEqual((await list("?q=hidden")).groups, []);
  // the version check names any group, listed or not, and nothing else
  const ids = await list(`?ids=${a.id},${hidden.id},aaaaaaaaaaaa`);
  assert.deepEqual(ids.groups.map((g) => g.id).sort(), [a.id, hidden.id].sort());
  assert.ok(ids.groups.every((g) => Object.keys(g).sort().join() === "id,title,updated,version"));
  assert.equal((await api(req("GET", "/api/groups?ids=nope"), s.env, s.ctx, now)).status, 400);
  // pages of PER_PAGE
  for (let i = 0; i < PER_PAGE; i++) await share(s, { title: "More " + i }, "203.0.113." + (i % 3));
  store.clear();
  const p0 = await list("?sort=new");
  assert.equal(p0.groups.length, PER_PAGE);
  assert.equal(p0.more, true);
  const p1 = await list("?sort=new&page=1");
  assert.equal(p1.groups.length, 2);
  assert.equal(p1.more, false);
});

test("groups: Most popular is the most new users and likes this week, Most liked the most likes", async () => {
  const s = setup();
  const now = Date.now();
  const DAY = 864e5;
  const old = await share(s, { title: "Old" });
  const rising = await share(s, { title: "Rising" });
  const loved = await share(s, { title: "Loved" });
  for (const gid of [old.id, rising.id, loved.id]) s.env.SHARES_DB.raw.prepare("UPDATE groups SET created = ? WHERE id = ?").run(now - 30 * DAY, gid);
  const report = (d, groups, t) => api(req("POST", "/api/groups/report", { body: { id: DEV(d), groups } }), s.env, s.ctx, t);
  // Old: three users who began twenty days ago and still use it
  for (const d of [1, 2, 3]) {
    assert.equal((await report(d, [old.id], now - 20 * DAY)).status, 200);
    assert.equal((await report(d, [old.id], now)).status, 200);
  }
  // Rising: one user and one like this week; Loved: three older likes
  assert.equal((await report(4, [rising.id], now)).status, 200);
  const like = (d, group, t, web = true) => api(req("POST", "/api/groups/like", { body: { id: DEV(d), group, on: true, web } }), s.env, s.ctx, t);
  assert.equal((await like(5, rising.id, now - DAY)).status, 200);
  for (const d of [6, 7, 8]) assert.equal((await like(d, loved.id, now - 10 * DAY)).status, 200);
  const list = async (q) => {
    store.clear();
    const r = await api(req("GET", "/api/groups" + q), s.env, s.ctx, now);
    assert.equal(r.status, 200);
    return (await r.json()).groups;
  };
  assert.deepEqual((await list("?sort=top")).map((g) => g.title), ["Old", "Rising", "Loved"]);
  assert.deepEqual((await list("?sort=hot")).map((g) => g.title), ["Rising", "Old", "Loved"]);
  assert.deepEqual((await list("?sort=liked")).map((g) => g.title), ["Loved", "Rising", "Old"]);
  assert.ok((await list("?sort=hot")).every((g) => !("hot" in g)));
  assert.deepEqual((await list("?sort=nope")).map((g) => g.title), ["Old", "Rising", "Loved"]);
  assert.equal((await like(9, loved.id, now, false)).status, 200);
  const row = s.env.SHARES_DB.raw.prepare("SELECT day, first FROM group_uses WHERE device = ? AND gid = ?").get(DEV(9), loved.id);
  assert.equal(row.first, row.day);
  // rows from before the days were kept are new only for a group shared
  // this week
  s.env.SHARES_DB.raw.prepare("UPDATE group_uses SET first = NULL").run();
  s.env.SHARES_DB.raw.prepare("UPDATE group_likes SET day = NULL").run();
  assert.deepEqual((await list("?sort=hot")).map((g) => g.title), ["Old", "Loved", "Rising"]);
  s.env.SHARES_DB.raw.prepare("UPDATE groups SET created = ? WHERE id = ?").run(now - DAY, loved.id);
  assert.deepEqual((await list("?sort=hot")).map((g) => g.title), ["Loved", "Old", "Rising"]);
});

test("groups: tables made before Most popular get its columns, and keep their rows", async () => {
  const s = setup();
  const raw = s.env.SHARES_DB.raw;
  raw.exec("CREATE TABLE group_uses (device TEXT NOT NULL, gid TEXT NOT NULL, day TEXT NOT NULL, PRIMARY KEY (device, gid))");
  raw.exec("CREATE TABLE group_likes (device TEXT NOT NULL, gid TEXT NOT NULL, PRIMARY KEY (device, gid))");
  raw.prepare("INSERT INTO group_likes (device, gid) VALUES (?, ?)").run(DEV(1), "aaaaaaaaaaaa");
  const a = await share(s, { title: "After" });
  const cols = (t) => raw.prepare(`PRAGMA table_info(${t})`).all().map((r) => r.name);
  assert.ok(cols("group_uses").includes("first"));
  assert.ok(cols("group_likes").includes("day"));
  assert.equal(raw.prepare("SELECT COUNT(*) AS n FROM group_likes").get().n, 1);
  const r = await api(req("GET", "/api/groups?sort=hot"), s.env, s.ctx);
  assert.deepEqual((await r.json()).groups.map((g) => g.id), [a.id]);
});

test("groups: the list is kept at the edge; the version check never is", async () => {
  const s = setup();
  await share(s, { title: "First" });
  const r = await api(req("GET", "/api/groups"), s.env, s.ctx);
  assert.match(r.headers.get("Cache-Control"), /max-age=300/);
  await s.settle();
  assert.equal(store.size, 1);
  await share(s, { title: "Second" });
  assert.equal((await (await api(req("GET", "/api/groups?sort=top"), s.env, s.ctx)).json()).groups.length, 1);
  const ids = await api(req("GET", "/api/groups?ids=aaaaaaaaaaaa"), s.env, s.ctx);
  assert.equal(ids.headers.get("Cache-Control"), "no-store");
  await s.settle();
  assert.equal(store.size, 1);
});

test("groups: a report replaces what an app had, and names no group that isn't shared", async () => {
  const s = setup();
  const now = Date.UTC(2026, 10, 26, 10);
  const a = await share(s), b = await share(s);
  const rep = (groups, id = DEV(7)) => api(req("POST", "/api/groups/report", { body: { id, groups } }), s.env, s.ctx, now);
  assert.equal((await rep([a.id, b.id, "aaaaaaaaaaaa"])).status, 200);
  const rows = () => s.env.SHARES_DB.raw.prepare("SELECT gid FROM group_uses WHERE device = ? ORDER BY gid").all(DEV(7)).map((r) => r.gid);
  assert.deepEqual(rows(), [a.id, b.id].sort());
  await rep([b.id]);
  assert.deepEqual(rows(), [b.id]);
  await rep([]);
  assert.deepEqual(rows(), []);
  assert.equal((await rep([a.id], "not-an-id")).status, 400);
  assert.equal((await rep(["UPPER"])).status, 400);
  assert.equal((await rep(Array.from({ length: 51 }, () => a.id))).status, 400);
  assert.equal((await api(req("GET", "/api/groups/report"), s.env, s.ctx)).status, 405);
});

test("groups: a like is once an app, taken back, and counts the app as a user", async () => {
  const s = setup();
  const now = Date.UTC(2026, 10, 26, 10);
  const a = await share(s);
  const like = async (device, on) => {
    const r = await api(req("POST", "/api/groups/like", { body: { id: DEV(device), group: a.id, on } }), s.env, s.ctx, now);
    assert.equal(r.status, 200);
    return (await r.json()).likes;
  };
  assert.equal(await like(1, true), 1);
  assert.equal(await like(1, true), 1);
  assert.equal(await like(2, true), 2);
  assert.equal(await like(1, false), 1);
  const one = await (await api(req("GET", `/api/groups/${a.id}`), s.env, s.ctx, now)).json();
  assert.equal(one.likes, 1);
  assert.equal(one.uses, 2);
  assert.equal((await api(req("POST", "/api/groups/like", { body: { id: DEV(1), group: "aaaaaaaaaaaa", on: true } }), s.env, s.ctx, now)).status, 404);
  // reports and likes are held to ASK_RATE an hour
  for (let i = 0; i < ASK_RATE; i++) await api(req("POST", "/api/groups/like", { body: { id: DEV(3), group: a.id, on: true }, ip: "192.0.2.1" }), s.env, s.ctx, now);
  assert.equal((await api(req("POST", "/api/groups/like", { body: { id: DEV(3), group: a.id, on: true }, ip: "192.0.2.1" }), s.env, s.ctx, now)).status, 429);
});

test("groups: a like from the group's page is a like, not a user", async () => {
  const s = setup();
  const now = Date.UTC(2026, 10, 26, 10);
  const a = await share(s);
  const like = async (device, on) => (await (await api(req("POST", "/api/groups/like", { body: { id: DEV(device), group: a.id, on, web: true } }), s.env, s.ctx, now)).json()).likes;
  assert.equal(await like(1, true), 1);
  assert.equal(await like(2, true), 2);
  assert.equal(await like(2, false), 1);
  const one = await (await api(req("GET", `/api/groups/${a.id}`), s.env, s.ctx, now)).json();
  assert.equal(one.likes, 1);
  assert.equal(one.uses, 0);
});

test("groups: a use counts for a week, and is pruned after a month", async () => {
  const s = setup();
  const now = Date.UTC(2026, 10, 26, 10);
  const a = await share(s, {}, undefined, now);
  await api(req("POST", "/api/groups/report", { body: { id: DEV(1), groups: [a.id] } }), s.env, s.ctx, now);
  const uses = async (t) => (await (await api(req("GET", `/api/groups/${a.id}`), s.env, s.ctx, t)).json()).uses;
  assert.equal(await uses(now + 6 * 864e5), 1);
  assert.equal(await uses(now + 8 * 864e5), 0);
  await prune(s.env, now + 29 * 864e5);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM group_uses").get().n, 1);
  await prune(s.env, now + 31 * 864e5);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM group_uses").get().n, 0);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM asks").get().n, 0);
});

test("groups: a group's page shows its models, routing and rules, escaped, with Open in magpie", async () => {
  const s = setup();
  const got = await share(s, { title: `<script>alert(1)</script> & "quotes"`, description: "<img src=x onerror=alert(1)>", author: "<b>me</b>" });
  const r = await page(req("GET", `/g/${got.id}`), s.env);
  assert.equal(r.status, 200);
  assert.match(r.headers.get("Cache-Control"), /no-transform/);
  const csp = r.headers.get("Content-Security-Policy");
  const nonce = csp.match(/'nonce-([^']+)'/)[1];
  const html = await r.text();
  assert.equal(html.includes("<script>alert(1)"), false);
  assert.equal(html.includes("<img src=x"), false);
  assert.equal(html.includes("<b>me</b>"), false);
  assert.ok(html.includes("&lt;script&gt;alert(1)&lt;/script&gt; &amp; &quot;quotes&quot;"));
  // every script the page runs carries the response's nonce
  const scripts = [...html.matchAll(/<script([^>]*)>/g)].map((m) => m[1]);
  assert.ok(scripts.length >= 2);
  for (const a of scripts) assert.equal(a, ` nonce="${nonce}"`);
  assert.ok(html.includes(`href="magpie://group?id=${got.id}"`));
  // the models, by name with the provider's logo, in their order
  assert.ok(html.includes('<span class="mc" title="anthropic/claude-opus-4-6"><span class="ix">1</span><img class="ic" src="/icons/claude-color.svg" alt=""><span class="mn">claude-opus-4-6</span></span>'));
  // the stage: each rule says what turn it takes and the model it goes to,
  // and whatever no rule takes stays with the routing
  assert.ok(html.includes('<div class="rt-node rt-hub"><img class="bird" src="/img/magpie-small.svg" alt=""><b>magpie</b><i>Rules</i></div>'));
  assert.ok(html.includes('<li data-k="intent" data-turn="a quick question" data-m="deepseek-v4"><i class="no">1</i><b>a quick question</b><em><span class="mc" title="deepseek/deepseek-v4">'));
  assert.ok(html.includes('<b>≥ 200,000 tokens</b>'));
  assert.ok(html.includes('<li data-k="rest" data-turn="Anything else" data-m="Quota first">'));
  assert.ok(html.includes('<span class="mn">Quota first</span><span class="eff">3 models</span>'));
  assert.ok(html.includes("No rule matches, so “Quota first” picks from all 3 models."));
  // the stage's script runs under the page's nonce
  assert.ok(html.includes('document.getElementById("demo")'));
  // a like button, with the count, that the page's script may send
  assert.ok(html.includes(`<p class="counts"><span>0 using it</span><button class="like" id="like" type="button" aria-pressed="false" aria-label="Like" data-g="${got.id}"><svg`));
  assert.ok(html.includes('<span>0</span></button></p>'));
  assert.match(csp, /connect-src 'self'/);
  assert.ok(html.includes('fetch("/api/groups/like"'));
  assert.match(html, /<meta property="og:description" content="A routing group for magpie: anthropic\/claude-opus-4-6 → openai\/gpt-5.5 → deepseek\/deepseek-v4">/);
  assert.match(html, /og:image" content="https:\/\/usemagpie.ai\/img\/og.png"/);
  assert.match(html, /mailto:yetoneful@gmail.com\?subject=Report%20a%20shared%20routing%20group%3A%20/);
  assert.equal(html.includes('name="robots"'), false);
  // the text to copy is the shared group itself, without what the app
  // never shares
  const text = html.match(/<pre id="text">([\s\S]*?)<\/pre>/)[1].replace(/&quot;/g, '"').replace(/&amp;/g, "&").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&#39;/g, "'");
  const shared = JSON.parse(text);
  assert.equal(shared.magpie, "routing-group");
  assert.equal("keys" in shared.group, false);
  // HEAD has no body
  assert.equal(await (await page(req("HEAD", `/g/${got.id}`), s.env)).text(), "");
});

test("groups: a group without rules shows its routing at work on its first models; a long list folds", async () => {
  const s = setup();
  const members = Array.from({ length: 12 }, (_, i) => `openai/gpt-${i}`);
  const got = await share(s, { group: { ...GROUP, group: { ...GROUP.group, members, rules: [], routing: "weight", weights: { "openai/gpt-0": 3, "openai/gpt-1": 2, "openai/gpt-3": 4 }, weightTenths: { "openai/gpt-1": 25, "openai/gpt-2": 5, "openai/gpt-3": 15 } } } });
  const html = await (await page(req("GET", `/g/${got.id}`), s.env)).text();
  assert.match(html, /<section class="sec flow sim" id="demo" data-routing="weight" data-t="[^"]*Requests are spread by each model’s weight\.[^"]*">/);
  assert.equal([...html.matchAll(/<li[^>]* data-m="gpt-\d+">/g)].length, 5);
  assert.ok(html.includes('<li data-w="3" data-m="gpt-0"><i class="no">1</i><b><span class="mc" title="openai/gpt-0">'));
  // a weight with a decimal has its tenths beside it; tenths an older magpie's edit left behind don't count
  for (const [m, w] of [["gpt-1", ' data-w="2.5"'], ["gpt-2", ' data-w="0.5"'], ["gpt-3", ' data-w="4"'], ["gpt-4", ""]]) assert.ok(html.includes(`<li${w} data-m="${m}">`), m);
  assert.match(html, /<div class="models" id="models">/);
  assert.equal([...html.matchAll(/<span class="mc" title="openai\/gpt-\d+">/g)].length, 5 + 12);
  assert.ok(html.includes('<button class="more" id="more" type="button">Show all 12</button>'));
  // a rule's text is the author's: it is escaped like the rest
  const bad = await share(s, { group: { ...GROUP, group: { ...GROUP.group, rules: [{ use: "openai/gpt-5.5", intent: '<img src=x onerror=alert(1)>. "Then" more' }] } } }, "198.51.100.9");
  const b = await (await page(req("GET", `/g/${bad.id}`), s.env)).text();
  assert.equal(b.includes("<img src=x"), false);
  assert.ok(b.includes('data-turn="&lt;img src=x onerror=alert(1)&gt;"'));
});

// The page names a group's routing as the app does: the ways are the app's
// own list for a group (GROUP_ROUTE_OPTS), each by the app's own string,
// so a way added or renamed there without this page goes red here.
test("groups: every routing a group can have is taken as it is, and named as the app names it", async () => {
  const read = (f) => readFileSync(new URL("../internal/gui/assets/" + f, import.meta.url), "utf8");
  const src = read("plugins/routing/client.js");
  const list = (name) => {
    const m = new RegExp(`^  const ${name} = \\[(?:\\.\\.\\.ROUTE_OPTS, )?(.*)\\];$`, "m").exec(src);
    assert.ok(m, `${name} not found in the routing plugin`);
    return JSON.parse(`[${m[1]}]`);
  };
  const ways = [...list("ROUTE_OPTS"), ...list("GROUP_ROUTE_OPTS")];
  assert.ok(ways.length >= 15, `${ways.length} ways`);
  const app = read("i18n.js") + read("plugins/routing/i18n.js");
  const names = (lang, en) => {
    if (lang === "en") return en;
    // both files' tables of the language, "  zh: {" to the next one
    const tables = [...app.matchAll(new RegExp(`^  "?${lang}"?: \\{\\n([^]*?)^  \\},?$`, "gm"))].map((m) => m[1]).join("");
    const at = tables.indexOf(`\n    ${JSON.stringify(en)}: "`);
    assert.ok(at >= 0, `the app has no ${lang} for ${en}`);
    return JSON.parse(/: (".*"),?$/.exec(tables.slice(at + 1).split("\n", 1)[0])[1]);
  };
  const s = setup();
  for (const [i, [way]] of ways.entries()) {
    const got = await share(s, { group: { ...GROUP, group: { ...GROUP.group, rules: [], routing: way } } }, `198.51.100.${i + 20}`);
    const back = await (await api(req("GET", `/api/groups/${got.id}`), s.env, s.ctx)).json();
    assert.equal(back.group.group.routing, way, "a way comes back as it was shared");
    for (const lang of ["en", "zh", "ja"]) {
      const want = names(lang, ways[i][1]);
      const html = await (await page(req("GET", `/g/${got.id}?lang=${lang}`), s.env)).text();
      assert.equal(/<dt>[^<]*<\/dt><dd>([^<]*)<\/dd>/.exec(html)[1], want, `${way || "the default"} in ${lang}`);
      // the stage says what it does, too
      const said = JSON.parse(/ data-t="([^"]*)"/.exec(html)[1].replaceAll("&quot;", '"').replaceAll("&#39;", "'").replaceAll("&lt;", "<").replaceAll("&gt;", ">").replaceAll("&amp;", "&"));
      assert.ok(said.intro.length > said.introSim.length, `${way || "the default"} says nothing in ${lang}`);
    }
  }
  for (const lang of ["en", "zh", "ja"]) assert.deepEqual(Object.keys(ROUTING[lang]).sort(), ways.map(([w]) => w).sort(), `${lang}'s ways are the app's`);
});

test("groups: a routing the page doesn't know is said in words, never by its id or as another", async () => {
  const s = setup();
  const known = new Set(Object.values(ROUTING).flatMap(Object.values));
  for (const [i, [way, want]] of Object.entries({ "someplugin/by-mood": ["Plugin routing", "插件路由", "プラグインのルーティング"], "next-year": ["Another way", "其他方式", "その他の方式"], constructor: ["Another way", "其他方式", "その他の方式"] }).entries())
    for (const rules of [[], GROUP.group.rules]) {
      const got = await share(s, { group: { ...GROUP, group: { ...GROUP.group, rules, routing: way } } }, `198.51.100.${2 * i + (rules.length ? 1 : 0) + 60}`);
      for (const [j, lang] of ["en", "zh", "ja"].entries()) {
        const html = await (await page(req("GET", `/g/${got.id}?lang=${lang}`), s.env)).text();
        assert.equal(/<dt>[^<]*<\/dt><dd>([^<]*)<\/dd>/.exec(html)[1], want[j]);
        assert.equal(known.has(want[j]), false);
        // the group's own text, behind "as text", is the one place with the id
        const seen = html.slice(html.indexOf("<h1>"), html.indexOf("<details>")).replace(/ data-routing="[^"]*"/, "");
        assert.equal(seen.includes(way), false, `${way} shown in ${lang}`);
      }
    }
});

test("groups: identical public shares have one canonical URL and keep their own import links", async () => {
  const s = setup();
  const now = Date.UTC(2026, 11, 27);
  const hidden = await share(s, { public: false }, undefined, now);
  const first = await share(s, {}, undefined, now + 1000);
  const copy = await share(s, {}, undefined, now + 34000);
  const check = async (group, canonical, suffix = "") => {
    const html = await (await worker.fetch(req("GET", `/g/${group.id}${suffix}`), s.env, s.ctx)).text();
    const head = html.split("</head>")[0];
    assert.deepEqual([...head.matchAll(/<link rel="canonical" href="([^"]+)"/g)].map(m => m[1]), [canonical.url]);
    assert.doesNotMatch(head, /noindex/);
    assert.ok(head.includes(`property="og:url" content="${group.url}"`));
    assert.ok(html.includes(`href="magpie://group?id=${group.id}"`));
    assert.ok(!html.includes(hidden.id));
  };
  await check(first, first);
  await check(copy, first, "/?lang=zh&ref=share");
  for (const fields of [{ author: "Other" }, { description: "Other" }, { group: { ...GROUP, group: { ...GROUP.group, routing: "rotate" } } }]) {
    const other = await share(s, fields, undefined, now + 35000);
    await check(other, other);
  }
  const hide = await api(req("PUT", `/api/groups/${first.id}`, { token: first.token, body: meta({ public: false }) }), s.env, s.ctx);
  assert.equal(hide.status, 200);
  await check(copy, copy);
});

test("groups: an unlisted group's page isn't indexed; the page speaks the browser's language", async () => {
  const s = setup();
  const got = await share(s, { public: false, group: { ...GROUP, group: { ...GROUP.group, routing: "rotate", affinity: "turn" } } });
  const html = await (await page(req("GET", `/g/${got.id}`), s.env)).text();
  assert.match(html, /<meta name="robots" content="noindex">/);
  assert.doesNotMatch(html, /rel="canonical"/);
  assert.match(html, /<dt>Routing<\/dt><dd>In turn<\/dd>/);
  // what stays, in words: a turn's tool rounds stay on its model
  assert.match(html, /<dt>Stays<\/dt><dd>Within a turn<\/dd>/);
  // in turn, the models have no order to number
  assert.equal(html.includes('<span class="ix">'), false);
  const zh = await (await page(req("GET", `/g/${got.id}`, { lang: "zh-CN,zh;q=0.9,en;q=0.8" }), s.env)).text();
  assert.match(zh, /在 magpie 中打开/);
  assert.match(zh, /<html lang="zh-CN">/);
  const ja = await (await page(req("GET", `/g/${got.id}?lang=ja`, { lang: "zh-CN" }), s.env)).text();
  assert.match(ja, /magpie で開く/);
  assert.ok(ja.includes('href="/groups?lang=ja"'));
  const en = await (await page(req("GET", `/g/${got.id}`, { lang: "fr-FR,de" }), s.env)).text();
  assert.match(en, /Open in magpie/);
});

test("groups: the gallery lists the listed groups, finds and pages", async () => {
  const s = setup();
  await share(s, { title: "Alpha <x>", author: "ann" });
  // one of patterns alone says them where another says its models
  await share(s, { title: "By name", group: { ...GROUP, group: { id: "c", name: "C", members: [], match: ["claude-*"] } } });
  await share(s, { title: "Hidden", public: false });
  const r = await page(req("GET", "/groups"), s.env);
  assert.equal(r.status, 200);
  const html = await r.text();
  assert.ok(html.includes("Alpha &lt;x&gt;"));
  assert.equal(html.includes("Hidden"), false);
  assert.match(html, /by ann/);
  assert.ok(html.includes('<span class="m">claude-*</span>'));
  assert.match(html, /<form class="find" method="get" action="\/groups"/);
  assert.match(html, /aria-current="page">Popular/);
  const sorted = await (await page(req("GET", "/groups/?sort=new&lang=ja"), s.env)).text();
  for (const h of [html, sorted]) assert.ok(h.includes('<link rel="canonical" href="https://usemagpie.ai/groups">'));
  const none = await (await page(req("GET", "/groups?q=nothing-like-it&sort=new"), s.env)).text();
  assert.match(none, /Nothing here yet/);
  assert.match(none, /aria-current="page">New/);
  assert.match(none, /noindex/);
  assert.doesNotMatch(none, /rel="canonical"/);
  assert.equal(await page(req("POST", "/groups"), s.env), null);
  assert.equal(await page(req("GET", "/g/short"), s.env), null);
});

test("groups: no page puts a nav in its card, which docs.css draws as the site's sticky header", async () => {
  const s = setup();
  await share(s, { title: "Alpha" });
  const id = (await (await page(req("GET", "/groups"), s.env)).text()).match(/href="\/g\/([a-z0-9]+)/)[1];
  for (const path of ["/groups", "/groups?q=nothing-like-it&sort=new", `/g/${id}`]) {
    const html = await (await page(req("GET", path), s.env)).text();
    assert.doesNotMatch(html, /<nav[\s>]/, path);
  }
});

test("groups: the worker routes the pages and the API", async () => {
  const s = setup();
  const r = await worker.fetch(req("POST", "/api/groups", { body: meta({ title: "Via worker" }) }), s.env, s.ctx);
  assert.equal(r.status, 201);
  const got = await r.json();
  assert.match(await (await worker.fetch(req("GET", `/g/${got.id}`), s.env, s.ctx)).text(), /Via worker/);
  assert.match(await (await worker.fetch(req("GET", "/groups"), s.env, s.ctx)).text(), /Via worker/);
  assert.equal((await worker.fetch(req("GET", `/api/groups/${got.id}`), s.env, s.ctx)).status, 200);
  assert.equal((await worker.fetch(req("GET", "/api/groups"), s.env, s.ctx)).status, 200);
  assert.equal((await worker.fetch(req("POST", "/api/groups/like", { body: { id: DEV(1), group: got.id, on: true } }), s.env, s.ctx)).status, 200);
  assert.equal((await worker.fetch(req("POST", "/api/groups/report", { body: { id: DEV(1), groups: [] } }), s.env, s.ctx)).status, 200);
  assert.equal((await worker.fetch(req("GET", "/api/groups/nope"), s.env, s.ctx)).status, 404);
  // no database: sharing says so, and a group's page is gone
  assert.equal((await worker.fetch(req("GET", "/api/groups"), {}, s.ctx)).status, 503);
  assert.equal((await worker.fetch(req("GET", `/g/${got.id}`), {}, s.ctx)).status, 404);
});

test("groups: a rule that pauses a model isn't shown as one that sends turns to it", async () => {
  const s = setup();
  const hours = { from: "08:30", to: "17:30", zone: "Asia/Shanghai" };
  const rules = [
    { use: "anthropic/claude-opus-4-6", pause: true, time: hours },
    { use: "deepseek/deepseek-v4", pause: true, after: { tokens: 1e8, time: hours } },
    { use: "openai/gpt-5.5", images: true },
  ];
  const got = await share(s, { group: { ...GROUP, group: { ...GROUP.group, rules } } });
  const en = await (await page(req("GET", `/g/${got.id}`, { lang: "en-US" }), s.env)).text();
  const turns = [...en.matchAll(/<li data-k="([^"]*)" data-turn="[^"]*" data-m="([^"]*)"/g)].map((m) => m.slice(1));
  assert.deepEqual(turns.map((x) => x[0]), ["when", "rest"]);
  assert.equal(turns[0][1], "gpt-5.5");
});

test("groups: rules with where conditions are shown as conditions, never Always, and fold long patterns (#10283)", async () => {
  const s = setup();
  const longRe = "^/(review|audit|security|performance|refactor|migrate|benchmark|explain|docs)$&<tag>";
  const rules = [
    { use: "openai/gpt-5.5", where: [{ field: "message", op: "matches", value: "^/review" }] },
    { use: "anthropic/claude-opus-4-6", where: { field: "system", op: "contains", value: "title" }, images: true },
    { use: "deepseek/deepseek-v4", where: [{ field: "last", op: "matches", value: longRe }, { field: "tokens", op: "lt", value: "20000" }, { field: "effort", op: "not", value: "off" }, { field: "agent", op: "not", value: "codex,claude" }, { field: "subagent", op: "is" }], folders: ["~/work"], exceptFolders: ["~/work/tmp"] },
    { use: "openai/gpt-5.5", images: true },
  ];
  const got = await share(s, { group: { ...GROUP, group: { ...GROUP.group, rules } } });

  const zh = await (await page(req("GET", `/g/${got.id}`, { lang: "zh-CN" }), s.env)).text();
  assert.equal(zh.includes('data-k="always"'), false, "no rule without conditions should be marked always");
  assert.ok(zh.includes('<li data-k="when" data-turn="消息匹配「^/review」" data-m="gpt-5.5"><i class="no">1</i><b>消息匹配「^/review」</b>'));
  assert.ok(zh.includes('data-k="when" data-turn="带图片 · 系统提示词包含「title」"'));
  // long regex is folded in the headline/data-turn and expanded in <small>, escaped
  assert.equal(zh.includes(`data-turn="最后一条用户消息匹配「${longRe}`), false);
  assert.ok(zh.includes(`最后一条用户消息匹配「${longRe.slice(0, 48)}…」`));
  assert.ok(zh.includes("$&amp;&lt;tag&gt;」"));
  assert.ok(zh.includes("&lt; 20,000 tokens"));
  assert.ok(zh.includes("推理开启"));
  assert.ok(zh.includes("不是 codex / claude"));
  assert.ok(zh.includes("子代理发出"));
  assert.ok(zh.includes("在 ~/work 中"));
  assert.ok(zh.includes("不在 ~/work/tmp 中"));
  // because no rule is always, the fallback rest row is still appended
  assert.ok(zh.includes('<li data-k="rest" data-turn="其他"'));

  const en = await (await page(req("GET", `/g/${got.id}`, { lang: "en-US" }), s.env)).text();
  assert.ok(en.includes('<li data-k="when" data-turn="message matches “^/review”" data-m="gpt-5.5"><i class="no">1</i><b>message matches “^/review”</b>'));
  assert.ok(en.includes('<li data-k="rest" data-turn="Anything else"'));

  const ja = await (await page(req("GET", `/g/${got.id}?lang=ja`), s.env)).text();
  assert.ok(ja.includes('<li data-k="when" data-turn="メッセージが「^/review」にマッチ" data-m="gpt-5.5"><i class="no">1</i><b>メッセージが「^/review」にマッチ</b>'));

  // a genuinely unconditional trailing rule is still marked Always (and no rest row is appended)
  const withAlways = await share(s, {
    group: {
      ...GROUP,
      group: {
        ...GROUP.group,
        rules: [
          { use: "openai/gpt-5.5", where: [{ field: "message", op: "matches", value: "^/review" }] },
          { use: "anthropic/claude-opus-4-6", images: true },
          { use: "deepseek/deepseek-v4" },
        ],
      },
    },
  }, "198.51.100.11");
  const zh2 = await (await page(req("GET", `/g/${withAlways.id}`, { lang: "zh-CN" }), s.env)).text();
  const items = [...zh2.matchAll(/<li data-k="([^"]+)"/g)].map((m) => m[1]);
  assert.deepEqual(items, ["when", "when", "always"]);
  assert.equal(zh2.includes('data-k="rest"'), false);
});

test("a group whose patterns aren't ones, or that is nested without end, is turned away", async () => {
  const s = setup();
  const bad = async (body, re) => {
    const r = await api(req("POST", "/api/groups", { body }), s.env, s.ctx);
    assert.equal(r.status, 400);
    assert.match((await r.json()).error, re);
  };
  // patterns are text, no more and no longer than magpie would match by
  const by = (match) => meta({ group: { ...GROUP, group: { ...GROUP.group, match } } });
  await bad(by(Array.from({ length: MAX_PATTERNS + 1 }, (_, i) => `p${i}/*`)), /at most 64 patterns/);
  await bad(by("custom/*"), /patterns/);
  for (const p of [{ toString: 1, valueOf: 1 }, 5, null, "", "x".repeat(201)]) await bad(by(["custom/*", p]), /pattern is text/);
  // as text: JSON.stringify can't write what is nested 9000 deep either
  const deep = JSON.stringify(meta({ group: { ...GROUP, group: { ...GROUP.group, rules: "@" } } }));
  for (const n of [30, 9000]) await bad(deep.replace('"@"', "[".repeat(n) + "]".repeat(n)), /nested/);
  assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM groups").get().n, 0);
});

test("no group that was shared keeps the list from being given", async () => {
  const s = setup();
  const good = await share(s, { title: "Good" });
  const put = s.env.SHARES_DB.raw.prepare("UPDATE groups SET body = ? WHERE id = ?");
  const text = (group) => JSON.stringify({ magpie: "routing-group", version: 1, group });
  const nest = (n) => '{"a":'.repeat(n) + '"custom/deep"' + "}".repeat(n);
  // as they were kept before a shared group's patterns were looked at
  const odd = [
    text({ id: "a", members: [], match: [{ toString: 1, valueOf: 1 }, "custom/*"] }),
    text({ id: "a", members: [{ toString: 1 }], match: ["custom/*"], weights: { "custom/b": 1 } }),
    text({ id: "a", members: 5, match: { 0: "custom/*" }, routing: {}, rules: "x" }),
    text({ id: "a", match: [null, 5, ["custom/*"]] }),
    `{"group":{"match":["custom/*"],"rules":${nest(5000)}}}`,
    text({ id: "a", match: ["custom/*"], off: Array.from({ length: 3000 }, (_, i) => `custom/m${i}`) }),
    "null",
    "[]",
    '{"group":7}',
    "{",
  ];
  for (const [i, body] of odd.entries()) {
    const { id } = await share(s, { title: `Odd ${i}` });
    put.run(body, id);
  }
  const r = await api(req("GET", "/api/groups?sort=new"), s.env, s.ctx);
  assert.equal(r.status, 200);
  const { groups } = await r.json();
  assert.equal(groups.length, odd.length + 1);
  assert.ok(groups.some((g) => g.id === good.id));
  for (const g of groups) for (const k of ["match", "named"]) assert.ok(g[k].length <= 256 && g[k].every((x) => typeof x === "string"), `${g.title}: ${k}`);
  const named = (t) => groups.find((g) => g.title === t).named;
  assert.deepEqual([named("Odd 1"), named("Odd 4"), named("Odd 5").length], [["custom/b"], ["custom/deep"], 256]);
  const p = await page(req("GET", "/groups"), s.env);
  assert.equal(p.status, 200);
  assert.match(await p.text(), /Good/);
});

// what a share sends is said where it is disclosed: the models a group's
// patterns match went out before the privacy page had them
test("the privacy pages say a share names the models its patterns match", () => {
  for (const [lang, says] of [["", /the models its patterns match/], ["zh/", /模式匹配到的模型/], ["ja/", /パターンに一致したモデル/]]) {
    const html = readFileSync(new URL(`./public/docs/${lang}privacy.html`, import.meta.url), "utf8");
    const line = html.split("\n").find((l) => l.includes("<li><code>/api/groups</code>"));
    assert.ok(line, `${lang}privacy.html has no line for /api/groups`);
    assert.match(line, says, `${lang}privacy.html`);
    assert.match(line, new RegExp(`\\b${MAX_MODELS}\\b`), `${lang}privacy.html: at most ${MAX_MODELS}`);
  }
});
