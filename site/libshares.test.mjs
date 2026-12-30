// node --test site/: shared rules and instructions (libshares.js), on a D1
// stood in for by node:sqlite.
import { test } from "node:test";
import assert from "node:assert/strict";
import { d1 as stub } from "./d1stub.mjs";
import { api, page, prune, RATE, ASK_RATE, PER_PAGE, MAX_TEXT, MAX_PATHS, MOST_REPORT } from "./libshares.js";
import worker from "./worker.js";

// d1 is d1stub's, holding a statement to D1's 100 bound values
function d1() {
  const db = stub();
  const prepare = db.prepare;
  db.prepare = (sql) => {
    const s = prepare(sql);
    const bind = s.bind;
    s.bind = (...a) => {
      if (a.length > 100) throw new Error("D1 binds at most 100 values");
      return bind(...a);
    };
    return s;
  };
  return db;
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

const RULE = { magpie: "rule", version: 1, rule: { name: "testing", paths: ["src/**/*.ts", "test/**"], body: "# Testing\n\nRun   the\n\ttests with `go test`.\n", note: "mine", seen: 3 } };
const INSTR = { magpie: "instructions", version: 1, instructions: { name: "Work", text: "Answer in short words.\nNever guess.", id: "local-1", enabled: true } };
const ITEM = { rules: RULE, instructions: INSTR };
const meta = (kind, o = {}) => ({ title: "Go tests", description: "How the tests run", author: "earayu", public: true, item: ITEM[kind], ...o });
const withRule = (o) => ({ ...RULE, rule: { ...RULE.rule, ...o } });
const withText = (o) => ({ ...INSTR, instructions: { ...INSTR.instructions, ...o } });

async function share(s, kind, o = {}, ip) {
  const r = await api(req("POST", `/api/library/${kind}`, { body: meta(kind, o), ip }), s.env, s.ctx);
  assert.equal(r.status, 201, await r.clone().text());
  return r.json();
}
const get = async (s, kind, id, now) => api(req("GET", `/api/library/${kind}/${id}`), s.env, s.ctx, now);
const DEV = (n) => n.toString(16).padStart(32, "0");
// FAKE is the n-th of ids no item has
const L32 = "abcdefghijklmnopqrstuvwxyz234567";
const FAKE = (n) => "zzzzzzzzzz" + L32[(n >> 5) & 31] + L32[n & 31];
const count = (s, table) => s.env.SHARES_DB.raw.prepare(`SELECT COUNT(*) AS n FROM ${table}`).get().n;

test("library: a shared rule and instructions are answered back as their fields alone, the token kept only hashed", async () => {
  const s = setup();
  const r = await share(s, "rules");
  assert.match(r.id, /^[a-z2-7]{12}$/);
  assert.equal(r.url, `https://usemagpie.ai/r/${r.id}`);
  assert.equal(r.version, 1);
  assert.ok(r.token.length >= 40);
  assert.equal(JSON.stringify(s.env.SHARES_DB.raw.prepare("SELECT * FROM lib_shares").all()).includes(r.token), false);
  const got = await get(s, "rules", r.id);
  assert.equal(got.status, 200);
  assert.match(got.headers.get("Cache-Control"), /public, max-age=60/);
  const one = await got.json();
  assert.deepEqual(Object.keys(one).sort(), ["author", "created", "description", "id", "item", "kind", "likes", "public", "title", "updated", "url", "uses", "version"]);
  assert.equal(one.kind, "rules");
  assert.equal(one.url, r.url);
  assert.equal(one.title, "Go tests");
  assert.equal(one.public, true);
  assert.equal(one.uses, 0);
  assert.equal(one.likes, 0);
  // the rule's own keys go; the rest is as it came, in its order
  assert.equal(JSON.stringify(one.item), JSON.stringify({ magpie: "rule", version: 1, rule: { name: "testing", paths: ["src/**/*.ts", "test/**"], body: RULE.rule.body } }));

  const i = await share(s, "instructions");
  assert.equal(i.url, `https://usemagpie.ai/i/${i.id}`);
  const io = await (await get(s, "instructions", i.id)).json();
  assert.equal(io.kind, "instructions");
  assert.deepEqual(io.item, { magpie: "instructions", version: 1, instructions: { name: "Work", text: INSTR.instructions.text } });
  // a rule without paths is a rule for every file
  const np = await share(s, "rules", { item: withRule({ paths: undefined }) });
  assert.deepEqual((await (await get(s, "rules", np.id)).json()).item.rule, { name: "testing", body: RULE.rule.body });
  // an id is of one kind: under the other it isn't there
  assert.equal((await get(s, "instructions", r.id)).status, 404);
  assert.equal((await get(s, "rules", i.id)).status, 404);
  assert.match((await (await get(s, "rules", i.id)).json()).error, /no such shared rule/);
  assert.equal((await api(req("PUT", `/api/library/instructions/${r.id}`, { body: meta("instructions"), token: r.token }), s.env, s.ctx)).status, 404);
  assert.equal((await api(req("DELETE", `/api/library/instructions/${r.id}`, { token: r.token }), s.env, s.ctx)).status, 404);
});

test("library: an update needs the token, or the admin's to take one down; one taken down is gone", async () => {
  const s = setup();
  const got = await share(s, "rules");
  const put = (token, o = {}) => api(req("PUT", `/api/library/rules/${got.id}`, { body: meta("rules", o), token }), s.env, s.ctx);
  assert.equal((await put("not-the-token")).status, 403);
  assert.equal((await put()).status, 403);
  const up = await put(got.token, { title: "Go tests, v2", public: false, item: withRule({ body: "new body" }) });
  assert.equal(up.status, 200);
  assert.deepEqual(await up.json(), { id: got.id, url: got.url, version: 2 });
  const one = await (await get(s, "rules", got.id)).json();
  assert.equal(one.title, "Go tests, v2");
  assert.equal(one.public, false);
  assert.equal(one.version, 2);
  assert.equal(one.item.rule.body, "new body");
  // a bad update changes nothing
  assert.equal((await put(got.token, { item: INSTR })).status, 400);
  assert.equal((await (await get(s, "rules", got.id)).json()).version, 2);

  const other = await share(s, "instructions");
  await api(req("POST", "/api/library/like", { body: { id: DEV(1), item: other.id, on: true } }), s.env, s.ctx);
  assert.equal(count(s, "lib_uses"), 1);
  assert.equal((await api(req("DELETE", `/api/library/instructions/${other.id}`, { token: got.token }), s.env, s.ctx)).status, 403);
  const del = await api(req("DELETE", `/api/library/instructions/${other.id}`, { token: "admin-secret-token" }), s.env, s.ctx);
  assert.deepEqual(await del.json(), { deleted: true });
  assert.equal(count(s, "lib_likes"), 0);
  assert.equal(count(s, "lib_uses"), 0);
  assert.equal((await api(req("DELETE", `/api/library/rules/${got.id}`, { token: got.token }), s.env, s.ctx)).status, 200);
  for (const [kind, id, p] of [["rules", got.id, "r"], ["instructions", other.id, "i"]]) {
    assert.equal((await get(s, kind, id)).status, 404);
    assert.equal((await api(req("PUT", `/api/library/${kind}/${id}`, { body: meta(kind), token: got.token }), s.env, s.ctx)).status, 404);
    const pg = await page(req("GET", `/${p}/${id}`), s.env);
    assert.equal(pg.status, 404);
    assert.match(await pg.text(), /(isn’t|aren’t) shared any more/);
  }
});

test("library: what isn't a rule or instructions, carries a link, or holds a key is turned away", async () => {
  const s = setup();
  // each ask from an address of its own, so no share is held for the rate
  let n = 0;
  const ip = () => `10.0.${++n >> 8}.${n & 255}`;
  const bad = async (kind, body, want, status = 400) => {
    const r = await api(req("POST", `/api/library/${kind}`, { body, ip: ip() }), s.env, s.ctx);
    assert.equal(r.status, status, JSON.stringify(body).slice(0, 160));
    if (want) assert.match((await r.json()).error, want);
  };
  await bad("rules", "{not json");
  await bad("rules", meta("rules", { title: "Best at https://relay.example" }), /no links/);
  await bad("rules", meta("rules", { title: "Buy keys at cheapkeys.xyz" }), /no links/);
  await bad("instructions", meta("instructions", { description: "see www.example" }), /no links/);
  await bad("instructions", meta("instructions", { author: "relay.vip" }), /no links/);
  await bad("rules", meta("rules", { title: "   " }), /needs a title/);
  await bad("rules", meta("rules", { title: "x".repeat(81) }), /at most 80/);
  await bad("rules", meta("rules", { description: "x".repeat(301) }), /at most 300/);
  await bad("rules", meta("rules", { author: "x".repeat(41) }), /at most 40/);
  // the item is of the path's kind, at version 1
  await bad("rules", meta("rules", { item: INSTR }), /magpie: "rule"/);
  await bad("instructions", meta("instructions", { item: RULE }), /magpie: "instructions"/);
  await bad("rules", meta("rules", { item: { ...RULE, version: 2 } }), /version is 1/);
  await bad("rules", meta("rules", { item: { ...RULE, version: "1" } }), /version is 1/);
  await bad("rules", meta("rules", { item: { magpie: "rule", version: 1 } }), /isn't an object/);
  // a rule's name, paths and body
  for (const name of ["Testing", "-x", "", "a b", "a".repeat(65), "rule.md", 7]) await bad("rules", meta("rules", { item: withRule({ name }) }), /name/);
  assert.equal((await api(req("POST", "/api/library/rules", { body: meta("rules", { item: withRule({ name: "a".repeat(64) }) }), ip: ip() }), s.env, s.ctx)).status, 201);
  await bad("rules", meta("rules", { item: withRule({ paths: "src/**" }) }), /paths/);
  await bad("rules", meta("rules", { item: withRule({ paths: Array.from({ length: MAX_PATHS + 1 }, (_, i) => `p${i}/**`) }) }), /at most 50/);
  await bad("rules", meta("rules", { item: withRule({ paths: ["x".repeat(501)] }) }), /at most 500/);
  await bad("rules", meta("rules", { item: withRule({ paths: [3] }) }), /pattern/);
  await bad("rules", meta("rules", { item: withRule({ body: "" }) }), /body is needed/);
  await bad("rules", meta("rules", { item: withRule({ body: "  \n " }) }), /body is needed/);
  await bad("rules", meta("rules", { item: withRule({ body: "x".repeat(MAX_TEXT + 1) }) }), /at most 100000/);
  // instructions' name and text
  await bad("instructions", meta("instructions", { item: withText({ name: "x".repeat(81) }) }), /at most 80/);
  await bad("instructions", meta("instructions", { item: withText({ name: 3 }) }), /name is text/);
  await bad("instructions", meta("instructions", { item: withText({ text: undefined }) }), /text is needed/);
  await bad("instructions", meta("instructions", { item: withText({ text: "x".repeat(MAX_TEXT + 1) }) }), /at most 100000/);
  // a key or a token in the text
  for (const secret of [
    "OPENAI_API_KEY=sk-proj-abcdefghijklmnopqrstuvwx",
    "token ghp_abcdefghijklmnopqrstuvwxyz0123456789",
    "github_pat_11ABC",
    "aws AKIAABCDEFGHIJKLMNOP",
    "slack xoxb-123",
    "-----BEGIN OPENSSH PRIVATE KEY-----\nabc",
    "-----BEGIN PRIVATE KEY-----",
  ]) {
    await bad("instructions", meta("instructions", { item: withText({ text: "Use this:\n" + secret }) }), /looks like a key or token; take it out first/);
    await bad("rules", meta("rules", { item: withRule({ body: secret }) }), /looks like a key or token/);
  }
  // a word ending in sk is no key
  assert.equal((await api(req("POST", "/api/library/rules", { body: meta("rules", { item: withRule({ body: "use the flask-sqlalchemy-extension-settings" }) }), ip: ip() }), s.env, s.ctx)).status, 201);
  // an empty instructions' name is fine; control characters go from it
  const ok = await share(s, "instructions", { title: "Short‮ words\u0007", description: "line\none", item: withText({ name: "Wo\u0000rk\n", id: "x" }) });
  const one = await (await get(s, "instructions", ok.id)).json();
  assert.equal(one.title, "Short words");
  assert.equal(one.description, "line one");
  assert.equal(one.item.instructions.name, "Work");
  const empty = await share(s, "instructions", { item: withText({ name: "" }) });
  assert.equal((await (await get(s, "instructions", empty.id)).json()).item.instructions.name, "");
  // a body over 256 KB is refused before it is read
  await bad("rules", JSON.stringify(meta("rules", { description: "x".repeat(260 << 10) })), /at most 256 KB/, 413);
  // another kind, or another path, is no call
  for (const p of ["/api/library", "/api/library/prompts", "/api/library/rules/short", "/api/library/rules/abcdefghijkl/x"])
    assert.equal((await api(req("POST", p, { body: meta("rules"), ip: ip() }), s.env, s.ctx)).status, 404, p);
  assert.equal(await api(req("GET", "/api/libraryx"), s.env, s.ctx), null);
});

test("library: an address shares or updates at most RATE times an hour", async () => {
  const s = setup();
  const now = Date.UTC(2026, 11, 3, 10);
  let first;
  for (let i = 0; i < RATE; i++) {
    const r = await api(req("POST", `/api/library/${i % 2 ? "rules" : "instructions"}`, { body: meta(i % 2 ? "rules" : "instructions") }), s.env, s.ctx, now);
    assert.equal(r.status, 201);
    first ??= await r.json();
  }
  assert.equal((await api(req("POST", "/api/library/rules", { body: meta("rules") }), s.env, s.ctx, now)).status, 429);
  assert.equal((await api(req("PUT", `/api/library/instructions/${first.id}`, { body: meta("instructions"), token: first.token }), s.env, s.ctx, now)).status, 429);
  // another address, and the next hour, are not held
  assert.equal((await api(req("POST", "/api/library/rules", { body: meta("rules"), ip: "203.0.113.9" }), s.env, s.ctx, now)).status, 201);
  assert.equal((await api(req("POST", "/api/library/rules", { body: meta("rules") }), s.env, s.ctx, now + 36e5)).status, 201);
  // reports and likes are counted apart from shares
  assert.equal((await api(req("POST", "/api/library/report", { body: { id: DEV(1), items: [first.id] } }), s.env, s.ctx, now)).status, 200);
  assert.equal(JSON.stringify(s.env.SHARES_DB.raw.prepare("SELECT * FROM asks").all()).includes("198.51.100.7"), false);
});

test("library: each kind's list has its own listed items alone, the most used or the newest first, and finds in the text", async () => {
  const s = setup();
  const now = Date.UTC(2026, 11, 3, 10);
  const a = await share(s, "rules", { title: "Alpha" });
  const b = await share(s, "rules", { title: "Beta 100% off_peak", item: withRule({ name: "style-guide", paths: [], body: "Prefer   tabs.\n\nNever   use a ZEBRA stripe." }) });
  const hidden = await share(s, "rules", { title: "Hidden one", public: false });
  const ins = await share(s, "instructions", { title: "Gamma", item: withText({ text: "Talk like a pirate. ZEBRA" }) });
  for (const [d, ids] of [[1, [b.id]], [2, [b.id, a.id, hidden.id, ins.id]]])
    assert.equal((await api(req("POST", "/api/library/report", { body: { id: DEV(d), items: ids } }), s.env, s.ctx, now)).status, 200);
  const list = async (kind, q) => {
    store.clear();
    const r = await api(req("GET", `/api/library/${kind}` + q), s.env, s.ctx, now);
    assert.equal(r.status, 200);
    return r.json();
  };
  const top = await list("rules", "?sort=top");
  assert.deepEqual(top.items.map((x) => x.title), ["Beta 100% off_peak", "Alpha"]);
  assert.equal(top.more, false);
  const x = top.items[0];
  assert.deepEqual(Object.keys(x).sort(), ["author", "chars", "description", "excerpt", "id", "likes", "name", "paths", "title", "updated", "url", "uses", "version"]);
  assert.equal(x.uses, 2);
  assert.equal(x.name, "style-guide");
  assert.deepEqual(x.paths, []);
  assert.equal(x.excerpt, "Prefer tabs. Never use a ZEBRA stripe.");
  assert.equal(x.chars, "Prefer   tabs.\n\nNever   use a ZEBRA stripe.".length);
  assert.equal(x.url, `https://usemagpie.ai/r/${b.id}`);
  assert.deepEqual(top.items[1].paths, RULE.rule.paths);
  // a rule is never in instructions' list, nor instructions in rules'
  const il = await list("instructions", "");
  assert.deepEqual(il.items.map((x) => x.id), [ins.id]);
  assert.equal("paths" in il.items[0], false);
  assert.equal(il.items[0].url, `https://usemagpie.ai/i/${ins.id}`);
  assert.deepEqual((await list("rules", "?q=zebra")).items.map((x) => x.title), ["Beta 100% off_peak"]);
  assert.deepEqual((await list("instructions", "?q=zebra")).items.map((x) => x.title), ["Gamma"]);
  assert.deepEqual((await list("rules", "?q=STYLE-GUIDE")).items.map((x) => x.title), ["Beta 100% off_peak"]);
  assert.deepEqual((await list("rules", "?q=how%20the")).items.length, 2);
  assert.deepEqual((await list("rules", "?q=100%25")).items.map((x) => x.title), ["Beta 100% off_peak"]);
  // % and _ are the letters they are, not LIKE's wildcards
  assert.deepEqual((await list("rules", "?q=a%25")).items, []);
  assert.deepEqual((await list("rules", "?q=hidden")).items, []);
  s.env.SHARES_DB.raw.prepare("UPDATE lib_shares SET created = created + 1000 WHERE id = ?").run(a.id);
  assert.deepEqual((await list("rules", "?sort=new")).items.map((x) => x.title), ["Alpha", "Beta 100% off_peak"]);
  // a long text's excerpt is its first 280 characters
  const long = await share(s, "instructions", { title: "Long", item: withText({ text: "word ".repeat(200) }) });
  const lo = (await list("instructions", "?sort=new")).items.find((x) => x.id === long.id);
  assert.equal(lo.excerpt.length, 280);
  assert.equal(lo.chars, 1000);
  // the version check names any item of the kind, listed or not, and nothing else
  const ids = await list("rules", `?ids=${a.id},${hidden.id},${ins.id},aaaaaaaaaaaa`);
  assert.deepEqual(ids.items.map((x) => x.id).sort(), [a.id, hidden.id].sort());
  assert.ok(ids.items.every((x) => Object.keys(x).sort().join() === "id,title,updated,version"));
  assert.deepEqual((await list("instructions", `?ids=${ins.id}`)).items.map((x) => x.id), [ins.id]);
  assert.equal((await api(req("GET", "/api/library/rules?ids=nope"), s.env, s.ctx, now)).status, 400);
  assert.equal((await api(req("GET", "/api/library/rules?ids=" + Array.from({ length: 50 }, (_, i) => FAKE(i)).join(",")), s.env, s.ctx, now)).status, 200);
  assert.equal((await api(req("GET", "/api/library/rules?ids=" + Array.from({ length: 51 }, (_, i) => FAKE(i)).join(",")), s.env, s.ctx, now)).status, 400);
  // pages of PER_PAGE
  for (let i = 0; i < PER_PAGE; i++) await share(s, "rules", { title: "More " + i }, "203.0.113." + (i % 3));
  const p0 = await list("rules", "?sort=new");
  assert.equal(p0.items.length, PER_PAGE);
  assert.equal(p0.more, true);
  const p1 = await list("rules", "?sort=new&page=1");
  assert.equal(p1.items.length, 2);
  assert.equal(p1.more, false);
});

test("library: Most popular is the most new users and likes this week, Most liked the most likes", async () => {
  const s = setup();
  const now = Date.now();
  const DAY = 864e5;
  const old = await share(s, "rules", { title: "Old" });
  const rising = await share(s, "rules", { title: "Rising" });
  const loved = await share(s, "rules", { title: "Loved" });
  // Old was shared a month ago: three users began twenty days ago and
  // still report it, so it is the most used, but none of them is new
  for (const sid of [old.id, rising.id, loved.id]) s.env.SHARES_DB.raw.prepare("UPDATE lib_shares SET created = ? WHERE id = ?").run(now - 30 * DAY, sid);
  const report = (d, items, t) => api(req("POST", "/api/library/report", { body: { id: DEV(d), items } }), s.env, s.ctx, t);
  for (const d of [1, 2, 3]) {
    assert.equal((await report(d, [old.id], now - 20 * DAY)).status, 200);
    assert.equal((await report(d, [old.id], now)).status, 200);
  }
  // Rising has one user and one like, both this week
  assert.equal((await report(4, [rising.id], now)).status, 200);
  const like = (d, item, t, web = true) => api(req("POST", "/api/library/like", { body: { id: DEV(d), item, on: true, web } }), s.env, s.ctx, t);
  assert.equal((await like(5, rising.id, now - DAY)).status, 200);
  // Loved has three likes, all from before this week
  for (const d of [6, 7, 8]) assert.equal((await like(d, loved.id, now - 10 * DAY)).status, 200);
  const list = async (q) => {
    store.clear();
    const r = await api(req("GET", "/api/library/rules" + q), s.env, s.ctx, now);
    assert.equal(r.status, 200);
    return (await r.json()).items;
  };
  assert.deepEqual((await list("?sort=top")).map((x) => x.title), ["Old", "Rising", "Loved"]);
  assert.deepEqual((await list("?sort=hot")).map((x) => x.title), ["Rising", "Old", "Loved"]);
  assert.deepEqual((await list("?sort=liked")).map((x) => x.title), ["Loved", "Rising", "Old"]);
  // hot is only an order: the items say what they always have
  assert.ok((await list("?sort=hot")).every((x) => !("hot" in x)));
  // a sort it doesn't know is top
  assert.deepEqual((await list("?sort=nope")).map((x) => x.title), ["Old", "Rising", "Loved"]);
  // a like from the app is a use too, and both are this week's
  assert.equal((await like(9, loved.id, now, false)).status, 200);
  const row = s.env.SHARES_DB.raw.prepare("SELECT day, first FROM lib_uses WHERE device = ? AND sid = ?").get(DEV(9), loved.id);
  assert.equal(row.first, row.day);
  // rows from before the days were kept have none: they are new only
  // for an item shared this week
  s.env.SHARES_DB.raw.prepare("UPDATE lib_uses SET first = NULL").run();
  s.env.SHARES_DB.raw.prepare("UPDATE lib_likes SET day = NULL").run();
  assert.deepEqual((await list("?sort=hot")).map((x) => x.title), ["Old", "Loved", "Rising"]);
  s.env.SHARES_DB.raw.prepare("UPDATE lib_shares SET created = ? WHERE id = ?").run(now - DAY, loved.id);
  assert.deepEqual((await list("?sort=hot")).map((x) => x.title), ["Loved", "Old", "Rising"]);
});

test("library: tables made before Most popular get its columns, and keep their rows", async () => {
  const s = setup();
  const raw = s.env.SHARES_DB.raw;
  raw.exec("CREATE TABLE lib_uses (device TEXT NOT NULL, sid TEXT NOT NULL, day TEXT NOT NULL, PRIMARY KEY (device, sid))");
  raw.exec("CREATE TABLE lib_likes (device TEXT NOT NULL, sid TEXT NOT NULL, PRIMARY KEY (device, sid))");
  raw.prepare("INSERT INTO lib_likes (device, sid) VALUES (?, ?)").run(DEV(1), "aaaaaaaaaaaa");
  const a = await share(s, "instructions", { title: "After" });
  const cols = (t) => raw.prepare(`PRAGMA table_info(${t})`).all().map((r) => r.name);
  assert.ok(cols("lib_uses").includes("first"));
  assert.ok(cols("lib_likes").includes("day"));
  assert.equal(raw.prepare("SELECT COUNT(*) AS n FROM lib_likes").get().n, 1);
  const r = await api(req("GET", "/api/library/instructions?sort=hot"), s.env, s.ctx);
  assert.deepEqual((await r.json()).items.map((x) => x.id), [a.id]);
});

test("library: the list is kept at the edge, apart for each kind; the version check never is", async () => {
  const s = setup();
  await share(s, "rules", { title: "First" });
  const r = await api(req("GET", "/api/library/rules"), s.env, s.ctx);
  assert.match(r.headers.get("Cache-Control"), /max-age=300/);
  await s.settle();
  assert.equal(store.size, 1);
  await share(s, "rules", { title: "Second" });
  assert.equal((await (await api(req("GET", "/api/library/rules?sort=top"), s.env, s.ctx)).json()).items.length, 1);
  await share(s, "instructions", { title: "Third" });
  assert.equal((await (await api(req("GET", "/api/library/instructions"), s.env, s.ctx)).json()).items.length, 1);
  await s.settle();
  assert.equal(store.size, 2);
  const ids = await api(req("GET", "/api/library/rules?ids=aaaaaaaaaaaa"), s.env, s.ctx);
  assert.equal(ids.headers.get("Cache-Control"), "no-store");
  await s.settle();
  assert.equal(store.size, 2);
});

test("library: a report replaces what an app had, both kinds at once, and names nothing that isn't shared", async () => {
  const s = setup();
  const now = Date.UTC(2026, 11, 3, 10);
  const a = await share(s, "rules"), b = await share(s, "instructions");
  const rep = (items, id = DEV(7)) => api(req("POST", "/api/library/report", { body: { id, items } }), s.env, s.ctx, now);
  assert.equal((await rep([a.id, b.id, "aaaaaaaaaaaa"])).status, 200);
  const rows = () => s.env.SHARES_DB.raw.prepare("SELECT sid FROM lib_uses WHERE device = ? ORDER BY sid").all(DEV(7)).map((r) => r.sid);
  assert.deepEqual(rows(), [a.id, b.id].sort());
  assert.equal((await (await get(s, "instructions", b.id, now)).json()).uses, 1);
  await rep([b.id]);
  assert.deepEqual(rows(), [b.id]);
  await rep([]);
  assert.deepEqual(rows(), []);
  // a hundred items is one report, whatever D1's bound values
  const many = [];
  for (let i = 0; i < 30; i++) many.push((await share(s, i % 2 ? "rules" : "instructions", {}, "203.0.113." + (i % 3))).id);
  const all = [...many, ...Array.from({ length: MOST_REPORT - many.length }, (_, i) => FAKE(i))];
  assert.equal(all.length, MOST_REPORT);
  assert.equal((await rep(all)).status, 200);
  assert.equal(rows().length, 30);
  assert.equal((await rep([a.id], "not-an-id")).status, 400);
  assert.equal((await rep(["UPPER"])).status, 400);
  assert.equal((await rep(Array.from({ length: MOST_REPORT + 1 }, () => a.id))).status, 400);
  assert.equal((await api(req("GET", "/api/library/report"), s.env, s.ctx)).status, 405);
});

test("library: a like is once an app, taken back, and counts the app as a user", async () => {
  const s = setup();
  const now = Date.UTC(2026, 11, 3, 10);
  const a = await share(s, "rules");
  const like = async (device, on) => {
    const r = await api(req("POST", "/api/library/like", { body: { id: DEV(device), item: a.id, on } }), s.env, s.ctx, now);
    assert.equal(r.status, 200);
    return (await r.json()).likes;
  };
  assert.equal(await like(1, true), 1);
  assert.equal(await like(1, true), 1);
  assert.equal(await like(2, true), 2);
  assert.equal(await like(1, false), 1);
  const one = await (await get(s, "rules", a.id, now)).json();
  assert.equal(one.likes, 1);
  assert.equal(one.uses, 2);
  assert.equal((await api(req("POST", "/api/library/like", { body: { id: DEV(1), item: "aaaaaaaaaaaa", on: true } }), s.env, s.ctx, now)).status, 404);
  assert.equal((await api(req("POST", "/api/library/like", { body: { id: DEV(1), group: a.id, on: true } }), s.env, s.ctx, now)).status, 400);
  // reports and likes are held to ASK_RATE an hour
  for (let i = 0; i < ASK_RATE; i++) await api(req("POST", "/api/library/like", { body: { id: DEV(3), item: a.id, on: true }, ip: "192.0.2.1" }), s.env, s.ctx, now);
  assert.equal((await api(req("POST", "/api/library/like", { body: { id: DEV(3), item: a.id, on: true }, ip: "192.0.2.1" }), s.env, s.ctx, now)).status, 429);
});

test("library: a like from an item's page is a like, not a user", async () => {
  const s = setup();
  const now = Date.UTC(2026, 11, 3, 10);
  const a = await share(s, "instructions");
  const like = async (device, on) => (await (await api(req("POST", "/api/library/like", { body: { id: DEV(device), item: a.id, on, web: true } }), s.env, s.ctx, now)).json()).likes;
  assert.equal(await like(1, true), 1);
  assert.equal(await like(2, true), 2);
  assert.equal(await like(2, false), 1);
  const one = await (await get(s, "instructions", a.id, now)).json();
  assert.equal(one.likes, 1);
  assert.equal(one.uses, 0);
});

test("library: a use counts for a week, and is pruned after a month", async () => {
  const s = setup();
  const now = Date.UTC(2026, 11, 3, 10);
  const a = await share(s, "rules");
  await api(req("POST", "/api/library/report", { body: { id: DEV(1), items: [a.id] } }), s.env, s.ctx, now);
  const uses = async (t) => (await (await get(s, "rules", a.id, t)).json()).uses;
  assert.equal(await uses(now + 6 * 864e5), 1);
  assert.equal(await uses(now + 8 * 864e5), 0);
  await prune(s.env, now + 29 * 864e5);
  assert.equal(count(s, "lib_uses"), 1);
  // the share's own ask was counted at the real clock, so the last prune
  // is a month past whichever is later
  await prune(s.env, Math.max(now, Date.now()) + 31 * 864e5);
  assert.equal(count(s, "lib_uses"), 0);
  assert.equal(count(s, "asks"), 0);
  // with no database there is nothing to prune
  await prune({});
});

const unesc = (s) => s.replace(/&quot;/g, '"').replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&#39;/g, "'").replace(/&amp;/g, "&");

test("library: a rule's page shows its name, files and text, escaped, with Open in magpie", async () => {
  const s = setup();
  const body = `# Rule\n\n<script>alert(1)</script> [a link](https://evil.example) & "quotes"\n`;
  const got = await share(s, "rules", { title: `<script>alert(1)</script> & "quotes"`, description: "<img src=x onerror=alert(1)>", author: "<b>me</b>", item: withRule({ body, paths: ["src/<x>/**"] }) });
  const r = await page(req("GET", `/r/${got.id}`), s.env);
  assert.equal(r.status, 200);
  assert.match(r.headers.get("Cache-Control"), /no-transform/);
  const csp = r.headers.get("Content-Security-Policy");
  const nonce = csp.match(/'nonce-([^']+)'/)[1];
  const html = await r.text();
  assert.equal(html.includes("<script>alert(1)"), false);
  assert.equal(html.includes("<img src=x"), false);
  assert.equal(html.includes("<b>me</b>"), false);
  assert.equal(html.includes('href="https://evil.example'), false);
  assert.ok(html.includes("&lt;script&gt;alert(1)&lt;/script&gt; &amp; &quot;quotes&quot;"));
  const scripts = [...html.matchAll(/<script([^>]*)>/g)].map((m) => m[1]);
  assert.ok(scripts.length >= 2);
  for (const a of scripts) assert.equal(a, ` nonce="${nonce}"`);
  assert.ok(html.includes(`href="magpie://rule?id=${got.id}"`));
  assert.ok(html.includes('href="/#get"'));
  assert.ok(html.includes('<dt>Name</dt><dd><span class="m">testing</span></dd>'));
  assert.ok(html.includes('<dt>Only for files</dt><dd><span class="m">src/&lt;x&gt;/**</span></dd>'));
  // the text is the body as written, to read and to copy
  assert.equal(unesc(html.match(/<pre id="text" hidden>([\s\S]*?)<\/pre>/)[1]), body);
  assert.ok(html.includes(`id="copy" type="button" data-done="Copied">Copy</button>`));
  assert.ok(html.includes(`<p class="counts"><span>0 using it</span><button class="like" id="like" type="button" aria-pressed="false" aria-label="Like" data-g="${got.id}"><svg`));
  assert.match(csp, /connect-src 'self'/);
  assert.ok(html.includes('fetch("/api/library/like"'));
  assert.ok(html.includes("navigator.clipboard.writeText"));
  assert.match(html, /<meta property="og:description" content="A rule for magpie: Rule &lt;script&gt;/);
  // ...and drawn as markdown, its HTML words and its link no link
  const md = html.match(/<div class="md">([\s\S]*?)<\/div><pre id="text"/)[1];
  assert.equal(md, '<h2>Rule</h2><p>&lt;script&gt;alert(1)&lt;/script&gt; a link <span class="md-url">https://evil.example</span> &amp; &quot;quotes&quot;</p>');
  assert.match(html, new RegExp(`<meta property="og:url" content="https://usemagpie.ai/r/${got.id}">`));
  assert.match(html, /og:image" content="https:\/\/usemagpie.ai\/img\/og.png"/);
  assert.match(html, /mailto:yetoneful@gmail.com\?subject=Report%20shared%20rule%3A%20/);
  assert.equal(html.includes('name="robots"'), false);
  assert.ok(html.includes('href="/rules"'));
  assert.doesNotMatch(html, /<nav[\s>]/);
  assert.equal(await (await page(req("HEAD", `/r/${got.id}`), s.env)).text(), "");
  // under the other kind's path it is gone
  assert.equal((await page(req("GET", `/i/${got.id}`), s.env)).status, 404);
});

test("library: only exact public copies of a rule or instructions share a canonical URL", async () => {
  const s = setup();
  for (const kind of ["rules", "instructions"]) {
    const first = await share(s, kind);
    s.env.SHARES_DB.raw.prepare("UPDATE lib_shares SET updated = 1 WHERE id = ?").run(first.id);
    const copy = await share(s, kind);
    const other = await share(s, kind, { item: kind === "rules" ? withRule({ paths: ["other/**"] }) : withText({ subs: [{ name: "src/style.md", text: "One more rule." }] }) });
    const check = async (item, canonical) => {
      const html = await (await page(new Request(item.url + "/?lang=ja"), s.env)).text();
      assert.ok(html.includes(`<link rel="canonical" href="${canonical.url}">`), kind);
      assert.ok(html.includes(`property="og:url" content="${item.url}"`));
    };
    await check(first, first);
    await check(copy, first);
    await check(other, other);
    const del = await api(req("DELETE", `/api/library/${kind}/${first.id}`, { token: first.token }), s.env, s.ctx);
    assert.equal(del.status, 200);
    await check(copy, copy);
  }
});

test("library: instructions' page speaks the browser's language; an unlisted one isn't indexed", async () => {
  const s = setup();
  const got = await share(s, "instructions", { public: false });
  const html = await (await page(req("GET", `/i/${got.id}`), s.env)).text();
  assert.match(html, /<meta name="robots" content="noindex">/);
  assert.doesNotMatch(html, /rel="canonical"/);
  assert.ok(html.includes(`href="magpie://instructions?id=${got.id}"`));
  assert.ok(html.includes("<dt>Name</dt><dd>Work</dd>"));
  assert.equal(html.includes("Only for files"), false);
  assert.equal(unesc(html.match(/<pre id="text" hidden>([\s\S]*?)<\/pre>/)[1]), INSTR.instructions.text);
  assert.match(html, /Instructions for magpie: Answer in short words\. Never guess\./);
  const zh = await (await page(req("GET", `/i/${got.id}`, { lang: "zh-CN,zh;q=0.9,en;q=0.8" }), s.env)).text();
  assert.match(zh, /在 magpie 中打开/);
  assert.match(zh, /<html lang="zh-CN">/);
  assert.match(zh, /<h2>指令<span>/);
  assert.ok(zh.includes("更多指令"));
  const ja = await (await page(req("GET", `/i/${got.id}?lang=ja`, { lang: "zh-CN" }), s.env)).text();
  assert.match(ja, /magpie で開く/);
  assert.ok(ja.includes('href="/instructions?lang=ja"'));
  const en = await (await page(req("GET", `/i/${got.id}`, { lang: "fr-FR,de" }), s.env)).text();
  assert.match(en, /Open in magpie/);
  // a rule in each language
  const rule = await share(s, "rules");
  for (const [lang, word, more] of [["en", "Rule", "More rules"], ["zh", "规则", "更多规则"], ["ja", "ルール", "他のルール"]]) {
    const h = await (await page(req("GET", `/r/${rule.id}?lang=${lang}`), s.env)).text();
    assert.ok(h.includes(`<h2>${word}<span>`), lang);
    assert.ok(h.includes(more), lang);
  }
  // the gone page in each language
  for (const [lang, want] of [["zh", "这份指令已不再分享"], ["ja", "この指示は共有されていません"], ["en", "These instructions aren’t shared any more"]]) {
    const g = await page(req("GET", `/i/aaaaaaaaaaaa?lang=${lang}`), s.env);
    assert.equal(g.status, 404);
    assert.match(await g.text(), new RegExp(want));
  }
  assert.match(await (await page(req("GET", "/r/aaaaaaaaaaaa?lang=zh"), s.env)).text(), /这条规则已不再分享/);
});

test("library: each market lists its kind's listed items, finds and pages", async () => {
  const s = setup();
  await share(s, "rules", { title: "Alpha <x>", author: "ann", item: withRule({ body: "Keep  the\n\nexcerpt <short>", paths: ["a/**", "b/**", "c/**", "d/**"] }) });
  await share(s, "rules", { title: "Hidden", public: false });
  await share(s, "instructions", { title: "Pirate talk" });
  const r = await page(req("GET", "/rules"), s.env);
  assert.equal(r.status, 200);
  const html = await r.text();
  assert.ok(html.includes("Alpha &lt;x&gt;"));
  assert.equal(html.includes("Hidden"), false);
  assert.equal(html.includes("Pirate talk"), false);
  assert.match(html, /by ann/);
  assert.ok(html.includes('<p class="x">Keep the excerpt &lt;short&gt;</p>'));
  assert.ok(html.includes('<span class="m">testing</span><span class="m">a/**</span><span class="m">b/**</span><span class="m">c/**</span><span class="m">+1</span>'));
  assert.match(html, /<form class="find" method="get" action="\/rules"/);
  assert.match(html, /aria-current="page">Popular/);
  assert.match(html, /<h1>Rules<\/h1>/);
  assert.doesNotMatch(html, /<nav[\s>]/);
  const ins = await (await page(req("GET", "/instructions/"), s.env)).text();
  assert.ok(ins.includes("Pirate talk"));
  assert.equal(ins.includes("Alpha"), false);
  assert.match(ins, /href="\/i\/[a-z2-7]{12}"/);
  assert.match((await (await page(req("GET", "/rules?lang=zh"), s.env)).text()), /<h1>规则市场<\/h1>/);
  assert.match((await (await page(req("GET", "/instructions?lang=zh"), s.env)).text()), /<h1>指令市场<\/h1>/);
  assert.match((await (await page(req("GET", "/rules?lang=ja"), s.env)).text()), /<h1>ルール<\/h1>/);
  assert.match((await (await page(req("GET", "/instructions?lang=ja"), s.env)).text()), /<h1>指示<\/h1>/);
  const found = await (await page(req("GET", "/rules?q=excerpt"), s.env)).text();
  assert.ok(found.includes("Alpha &lt;x&gt;"));
  assert.match(found, /noindex/);
  assert.doesNotMatch(found, /rel="canonical"/);
  assert.ok(ins.includes('<link rel="canonical" href="https://usemagpie.ai/instructions">'));
  const next = await (await page(req("GET", "/instructions?page=1"), s.env)).text();
  assert.match(next, /noindex/);
  assert.doesNotMatch(next, /rel="canonical"/);
  const none = await (await page(req("GET", "/rules?q=nothing-like-it&sort=new"), s.env)).text();
  assert.match(none, /Nothing here yet/);
  assert.match(none, /aria-current="page">New/);
  for (let i = 0; i < PER_PAGE; i++) await share(s, "rules", { title: "More " + i }, "203.0.113." + (i % 3));
  const more = await (await page(req("GET", "/rules?sort=new&lang=ja"), s.env)).text();
  assert.ok(more.includes('<link rel="canonical" href="https://usemagpie.ai/rules">'));
  assert.ok(more.includes('<a class="next" href="/rules?sort=new&amp;page=1&amp;lang=ja">次へ</a>'));
  assert.equal(await page(req("POST", "/rules"), s.env), null);
  assert.equal(await page(req("GET", "/r/short"), s.env), null);
  assert.equal(await page(req("GET", "/r/static/array.js"), s.env), null);
  assert.equal(await page(req("GET", "/rulesx"), s.env), null);
});

test("library: the worker routes the pages and the API, and leaves PostHog's /r/ paths to the relay", async () => {
  const s = setup();
  const r = await worker.fetch(req("POST", "/api/library/rules", { body: meta("rules", { title: "Via worker" }) }), s.env, s.ctx);
  assert.equal(r.status, 201);
  const got = await r.json();
  const i = await (await worker.fetch(req("POST", "/api/library/instructions", { body: meta("instructions", { title: "Instr via worker" }) }), s.env, s.ctx)).json();
  assert.match(await (await worker.fetch(req("GET", `/r/${got.id}`), s.env, s.ctx)).text(), /Via worker/);
  assert.match(await (await worker.fetch(req("GET", `/i/${i.id}/`), s.env, s.ctx)).text(), /Instr via worker/);
  assert.match(await (await worker.fetch(req("GET", "/rules"), s.env, s.ctx)).text(), /Via worker/);
  assert.match(await (await worker.fetch(req("GET", "/instructions"), s.env, s.ctx)).text(), /Instr via worker/);
  assert.equal((await worker.fetch(req("GET", `/api/library/rules/${got.id}`), s.env, s.ctx)).status, 200);
  assert.equal((await worker.fetch(req("GET", "/api/library/instructions"), s.env, s.ctx)).status, 200);
  assert.equal((await worker.fetch(req("POST", "/api/library/like", { body: { id: DEV(1), item: got.id, on: true } }), s.env, s.ctx)).status, 200);
  assert.equal((await worker.fetch(req("POST", "/api/library/report", { body: { id: DEV(1), items: [got.id, i.id] } }), s.env, s.ctx)).status, 200);
  assert.equal((await worker.fetch(req("GET", "/api/library/rules/nope"), s.env, s.ctx)).status, 404);
  assert.equal((await worker.fetch(req("GET", "/api/library"), s.env, s.ctx)).status, 404);
  // no database: sharing says so, and an item's page is gone
  assert.equal((await worker.fetch(req("GET", "/api/library/rules"), {}, s.ctx)).status, 503);
  assert.equal((await worker.fetch(req("GET", `/r/${got.id}`), {}, s.ctx)).status, 404);
  assert.equal((await worker.fetch(req("GET", `/i/${i.id}`), {}, s.ctx)).status, 404);
  const real = globalThis.fetch;
  // the scheduled prune runs with the others; nothing it does reaches the
  // network
  s.env.SHARES_DB.raw.prepare("INSERT INTO lib_uses (device, sid, day) VALUES (?, ?, ?)").run(DEV(9), got.id, "2020-01-01");
  globalThis.fetch = async () => {
    throw new Error("no network in tests");
  };
  try {
    const waits = [];
    const log = console.log;
    console.log = () => {};
    try {
      await worker.scheduled({ cron: "0 3 * * *" }, { SHARES_DB: s.env.SHARES_DB }, { waitUntil: (p) => waits.push(Promise.resolve(p).catch(() => {})) });
      await Promise.all(waits);
    } finally {
      console.log = log;
    }
    assert.equal(s.env.SHARES_DB.raw.prepare("SELECT COUNT(*) AS n FROM lib_uses WHERE device = ?").get(DEV(9)).n, 0);
  } finally {
    globalThis.fetch = real;
  }
  // PostHog's own paths under /r/ go on to the relay, never to a page
  const relayed = [];
  globalThis.fetch = async (u) => {
    relayed.push(String(u));
    return new Response("relayed");
  };
  try {
    for (const p of ["/r/static/array.js", "/r/e/", "/r/flags/", "/r/i/v0/e/", "/r/decide/"]) {
      const res = await worker.fetch(req("GET", p), s.env, s.ctx);
      assert.equal(await res.text(), "relayed", p);
    }
    const post = await worker.fetch(req("POST", `/r/${got.id}`, { body: "{}" }), s.env, s.ctx);
    assert.equal(await post.text(), "relayed");
  } finally {
    globalThis.fetch = real;
  }
  assert.equal(relayed.length, 6);
  assert.ok(relayed.every((u) => u.startsWith("https://us")));
});

test("library: shared instructions keep sub-rules in order, validate and scan them, migrate old tables, and show them on /i/<id>", async () => {
  const s = setup();
  // Simulate a D1 database created before the subs column existed.
  const raw = s.env.SHARES_DB.raw;
  raw.exec("CREATE TABLE lib_shares (id TEXT PRIMARY KEY, kind TEXT NOT NULL, token TEXT NOT NULL, title TEXT NOT NULL, description TEXT NOT NULL, author TEXT NOT NULL, public INTEGER NOT NULL, name TEXT NOT NULL, paths TEXT NOT NULL, text TEXT NOT NULL, excerpt TEXT NOT NULL, chars INTEGER NOT NULL, version INTEGER NOT NULL, created INTEGER NOT NULL, updated INTEGER NOT NULL)");
  raw.prepare("INSERT INTO lib_shares VALUES ('legacyabcdef', 'instructions', 'tok', 'Legacy', '', '', 1, 'Legacy', '[]', 'Main only.', 'Main only.', 10, 1, 1, 1)").run();

  const subs = [
    { name: "guides/testing.md", text: "Run `go test -race`.\nKeep <Tag> literal.", locked: true },
    { name: "style.md", text: "Prefer short names. QUARTZ_SUB" },
    { name: "notes.md", text: "" },
  ];
  const got = await share(s, "instructions", {
    title: "Team Pack",
    item: withText({ name: "Team Pack", text: "# Team\nSee [testing](guides/testing.md).", subs }),
  });
  const cols = raw.prepare("PRAGMA table_info(lib_shares)").all().map((r) => r.name);
  assert.ok(cols.includes("subs"));
  // Legacy row still reads without subs.
  const leg = await (await get(s, "instructions", "legacyabcdef")).json();
  assert.deepEqual(leg.item, { magpie: "instructions", version: 1, instructions: { name: "Legacy", text: "Main only." } });
  // New row keeps sub-rules in order and strips unknown keys like locked.
  const one = await (await get(s, "instructions", got.id)).json();
  assert.deepEqual(one.item, {
    magpie: "instructions",
    version: 1,
    instructions: {
      name: "Team Pack",
      text: "# Team\nSee [testing](guides/testing.md).",
      subs: [
        { name: "guides/testing.md", text: "Run `go test -race`.\nKeep <Tag> literal." },
        { name: "style.md", text: "Prefer short names. QUARTZ_SUB" },
        { name: "notes.md", text: "" },
      ],
    },
  });
  // Search finds text inside a sub-rule.
  store.clear();
  const found = await (await api(req("GET", "/api/library/instructions?q=quartz_sub"), s.env, s.ctx)).json();
  assert.deepEqual(found.items.map((x) => x.id), [got.id]);
  // HTML page renders sub-rule names and markdown safely.
  const html = await (await page(req("GET", `/i/${got.id}`), s.env)).text();
  assert.ok(html.includes("guides/testing.md"), "sub-rule name in page");
  assert.ok(html.includes("style.md"), "second sub-rule name in page");
  assert.ok(html.includes("Keep &lt;Tag&gt; literal."), "sub-rule body escaped");
  // PUT updates sub-rules.
  const up = await api(req("PUT", `/api/library/instructions/${got.id}`, {
    token: got.token,
    body: meta("instructions", {
      title: "Team Pack",
      item: withText({ name: "Team Pack", text: "# Team v2", subs: [{ name: "style.md", text: "Updated." }] }),
    }),
  }), s.env, s.ctx);
  assert.equal(up.status, 200);
  const after = await (await get(s, "instructions", got.id)).json();
  assert.deepEqual(after.item.instructions.subs, [{ name: "style.md", text: "Updated." }]);

  // Validation rejects bad names, duplicates, secrets in sub-rules, and oversized combined text.
  let n = 1;
  const bad = async (item, re) => {
    const r = await api(req("POST", "/api/library/instructions", { body: meta("instructions", { item }), ip: `198.51.100.${50 + n++}` }), s.env, s.ctx);
    assert.equal(r.status, 400);
    assert.match((await r.json()).error, re);
  };
  await bad(withText({ subs: "nope" }), /sub-rules/);
  await bad(withText({ subs: [{ name: "../escape.md", text: "x" }] }), /sub-rule/);
  await bad(withText({ subs: [{ name: ".hidden.md", text: "x" }] }), /sub-rule/);
  await bad(withText({ subs: [{ name: "AGENTS.md", text: "x" }] }), /main rule/);
  await bad(withText({ subs: [{ name: "a/b/c/d.md", text: "x" }] }), /folders/);
  await bad(withText({ subs: [{ name: "CON.md", text: "x" }] }), /sub-rule/);
  await bad(withText({ subs: [{ name: "a.md", text: "1" }, { name: "A.md", text: "2" }] }), /duplicate/);
  await bad(withText({ subs: [{ name: "a.md", text: 42 }] }), /text/);
  await bad(withText({ subs: [{ name: "a.md", text: "OPENAI_API_KEY=sk-proj-abcdefghijklmnopqrstuvwx" }] }), /looks like a key or token/);
  await bad(withText({ text: "a".repeat(MAX_TEXT - 5), subs: [{ name: "a.md", text: "b".repeat(10) }] }), /at most 100000/);
});
