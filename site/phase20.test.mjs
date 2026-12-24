import test from "node:test";
import assert from "node:assert/strict";
import { DatabaseSync } from "node:sqlite";
import { Store, parseRules, LEVEL } from "./livedb.js";

function makeStore() {
  const raw = new DatabaseSync(":memory:");
  const sql = {
    exec(q, ...args) {
      const s = raw.prepare(q);
      if (/^\s*(SELECT|PRAGMA)/i.test(q)) {
        const rows = s.all(...args);
        return { toArray: () => rows, one: () => rows[0] };
      }
      s.run(...args);
      return { toArray: () => [] };
    },
  };
  return new Store(sql, (fn) => {
    raw.exec("BEGIN");
    try { const r = fn(); raw.exec("COMMIT"); return r; } catch (e) { raw.exec("ROLLBACK"); throw e; }
  });
}

test("Phase 20 livedb: FieldValue ops, batch, optimistic commit_tx, count, and startAfter", () => {
  const store = makeStore();
  const rules = parseRules({});
  const owner = { id: "u1", level: LEVEL.owner, agent: false };

  // 1. FieldValue operators on set & update
  let r = store.call(owner, rules, {
    op: "set",
    path: "scores/a",
    data: {
      pts: { __magpie_op__: "increment", by: 5 },
      tags: { __magpie_op__: "arrayUnion", elements: ["x", "y"] },
      at: { __magpie_op__: "serverTimestamp" },
    },
  }, 1700000000000);
  assert.equal(r.status, 200);

  r = store.call(owner, rules, {
    op: "update",
    path: "scores/a",
    data: {
      pts: { __magpie_op__: "increment", by: 7 },
      tags: { __magpie_op__: "arrayRemove", elements: ["x"] },
    },
  }, 1700000001000);
  assert.equal(r.status, 200);
  const docA = store.get(owner, rules, "scores/a");
  assert.equal(docA.data.pts, 12);
  assert.deepEqual(docA.data.tags, ["y"]);
  assert.match(docA.data.at, /^2023-/);

  // 2. Optimistic commit_tx aborts on stale version (409) and commits on fresh version (200)
  const stale = store.call(owner, rules, {
    op: "commit_tx",
    reads: [{ path: "scores/a", exists: true, version: 1 }],
    ops: [{ op: "update", path: "scores/a", data: { pts: 999 } }],
  });
  assert.equal(stale.status, 409);
  assert.equal(stale.body.error.code, "aborted");

  const okTx = store.call(owner, rules, {
    op: "commit_tx",
    reads: [{ path: "scores/a", exists: true, version: docA.version }],
    ops: [
      { op: "update", path: "scores/a", data: { pts: 20 } },
      { op: "set", path: "scores/b", data: { pts: 30 } },
      { op: "set", path: "scores/c", data: { pts: 40 } },
    ],
  });
  assert.equal(okTx.status, 200);

  // 3. count + startAfter pagination
  const cnt = store.call(owner, rules, { op: "count", collection: "scores", where: [{ field: "pts", op: ">=", value: 25 }] });
  assert.equal(cnt.status, 200);
  assert.equal(cnt.body.count, 2);

  const page1 = store.call(owner, rules, { op: "query", collection: "scores", orderBy: "pts", limit: 2 });
  assert.deepEqual(page1.body.docs.map((d) => d.id), ["a", "b"]);
  const page2 = store.call(owner, rules, { op: "query", collection: "scores", orderBy: "pts", limit: 2, startAfter: "b" });
  assert.deepEqual(page2.body.docs.map((d) => d.id), ["c"]);
});
