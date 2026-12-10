// node --test site/: the tables each D1 module makes once an isolate
// (madeOnce). Workers drop a promise that settles after the request that
// made it has ended, so a request whose reader hung up mid-setup leaves
// its setup pending for good. A later request on the same isolate must
// still be answered, not wait on that setup (usemagpie.ai's 1101s on
// /api/groups, 12-10).
import { test } from "node:test";
import assert from "node:assert/strict";
import { d1 } from "./d1stub.mjs";
import { madeOnce, api as groupsAPI } from "./groups.js";
import { api as libraryAPI } from "./libshares.js";
import { prune as pluginsPrune } from "./pluginstats.js";
import { schema as sharesSchema } from "./shares.js";

// stalled is a database whose first batch never settles, as the setup
// of a request that ended before it did
function stalled() {
  const db = d1();
  let first = true;
  const batch = db.batch.bind(db);
  db.batch = (list) => {
    if (first) {
      first = false;
      return new Promise(() => {});
    }
    return batch(list);
  };
  return db;
}

// within is p, or a failure once ms have passed
async function within(p, ms, what) {
  let timer;
  try {
    return await Promise.race([p, new Promise((_, no) => (timer = setTimeout(() => no(new Error(`${what}: still waiting after ${ms}ms`)), ms)))]);
  } finally {
    clearTimeout(timer);
  }
}

const ctx = { waitUntil() {} };
const get = (path) => new Request("https://usemagpie.ai" + path);

test("a request is answered when an earlier one's table setup never settled", async (t) => {
  const cases = [
    ["groups", (db) => groupsAPI(get("/api/groups?sort=hot&page=1"), { SHARES_DB: db }, ctx)],
    ["library", (db) => libraryAPI(get("/api/library/rules?sort=new"), { SHARES_DB: db }, ctx)],
    ["plugins", (db) => pluginsPrune({ PLUGINS: db }).then(() => new Response("ok"))],
    ["shares", (db) => sharesSchema(db).then(() => new Response("ok"))],
  ];
  for (const [what, ask] of cases)
    await t.test(what, async () => {
      const db = stalled();
      ask(db); // its request ended while the tables were being made
      const res = await within(ask(db), 2000, what);
      assert.equal(res.status, 200, what);
    });
});

test("madeOnce: done once a run finishes, tried again after a failed one", async () => {
  const done = new WeakSet();
  const db = {};
  let runs = 0;
  await assert.rejects(madeOnce(done, db, async () => { runs++; throw new Error("D1 down"); }), /D1 down/);
  await madeOnce(done, db, async () => { runs++; });
  await madeOnce(done, db, async () => { runs++; });
  assert.equal(runs, 2, "a failed run isn't done; a finished one is never run again");
  // another database is made on its own
  await madeOnce(done, {}, async () => { runs++; });
  assert.equal(runs, 3);
});
