"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { overSockets } = require("./artifact-streams.cjs");

const runtime = fs.readFileSync(path.resolve(__dirname, "../../artifact/runtime.js"), "utf8").replace(/\n+$/, "");
const PAGE_CSP = "sandbox allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads";
function served(page, cfg) {
  const tag = "<script>" + runtime + "(" + JSON.stringify(cfg).replace(/</g, "\\u003c") + ");</script>";
  return page.replace(/<head>/i, "<head>" + tag);
}
const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`Phase 20: db.writeBatch, runTransaction retry, FieldValue, count, and startAfter (${engine})`, async (t) => {
    let txAttempts = 0;
    const store = {
      "acct/a": { id: "a", path: "acct/a", version: 1, data: { bal: 100, tags: ["vip"] } },
      "acct/b": { id: "b", path: "acct/b", version: 1, data: { bal: 50, tags: [] } },
      "acct/c": { id: "c", path: "acct/c", version: 1, data: { bal: 10, tags: [] } },
    };
    const bodyHTML = `<!doctype html><html><head><title>DB Phase 20</title></head><body><script>
      window.runAll = async () => {
        const db = await claude.use("db");
        const dbKeys = Object.keys(db).sort();
        const batch = db.writeBatch();
        batch.update(db.doc("acct/a"), { bal: db.FieldValue.increment(25), tags: db.FieldValue.arrayUnion("pro") });
        batch.set(db.doc("acct/d"), { bal: 5, at: db.FieldValue.serverTimestamp() });
        await batch.commit();

        const txRes = await db.runTransaction(async (tx) => {
          const sa = await tx.get(db.doc("acct/a"));
          const sb = await tx.get(db.doc("acct/b"));
          tx.update(db.doc("acct/a"), { bal: sa.data().bal - 10 });
          tx.update(db.doc("acct/b"), { bal: sb.data().bal + 10 });
          return { a: sa.data().bal - 10, b: sb.data().bal + 10 };
        });

        const total = await db.collection("acct").count();
        const p1 = await db.collection("acct").orderBy("bal", "desc").limit(2).get();
        const p2 = await db.collection("acct").orderBy("bal", "desc").startAfter(p1.docs[1]).limit(2).get();
        return {
          dbKeys,
          txRes,
          total,
          p1: p1.docs.map((d) => d.id),
          p2: p2.docs.map((d) => d.id),
        };
      };
    </script></body></html>`;

    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://127.0.0.1");
      const origin = "http://" + req.headers.host;
      if (req.method === "GET" && url.pathname === "/a/p20/") {
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
        return res.end(served(bodyHTML, { api: origin + "/a/p20/_api", token: "tok", caps: { db: {} }, viewer: { id: "u_me" }, version: 1 }));
      }
      if (req.method === "GET" && url.pathname === "/a/p20/_api/events") {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Access-Control-Allow-Origin": "*" });
        res.write(": ok\n\n");
        req.on("close", () => res.end());
        return;
      }
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", () => {
        const b = raw ? JSON.parse(raw) : {};
        const send = (code, v) => { res.writeHead(code, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" }); res.end(JSON.stringify(v)); };
        if (url.pathname === "/a/p20/_api/db") {
          if (b.op === "get") return send(200, { doc: store[b.path] || null });
          if (b.op === "count") return send(200, { count: Object.keys(store).length });
          if (b.op === "query") {
            let docs = Object.values(store).sort((x, y) => (y.data.bal - x.data.bal));
            if (b.startAfter) {
              const i = docs.findIndex((d) => d.id === b.startAfter);
              docs = i >= 0 ? docs.slice(i + 1) : [];
            }
            if (b.limit) docs = docs.slice(0, b.limit);
            return send(200, { docs });
          }
          if (b.op === "batch") {
            for (const o of b.ops) {
              if (o.op === "set") {
                const d = Object.assign({}, o.data);
                if (d.at && d.at.__magpie_op__ === "serverTimestamp") d.at = "2026-12-24T00:00:00Z";
                store[o.path] = { id: o.path.split("/").pop(), path: o.path, version: 1, data: d };
              } else if (o.op === "update") {
                const cur = store[o.path];
                if (o.data.bal && o.data.bal.__magpie_op__ === "increment") cur.data.bal += o.data.bal.by;
                if (o.data.tags && o.data.tags.__magpie_op__ === "arrayUnion") cur.data.tags = [...new Set(cur.data.tags.concat(o.data.tags.elements))];
                cur.version++;
              }
            }
            return send(200, {});
          }
          if (b.op === "commit_tx") {
            txAttempts++;
            if (txAttempts === 1) return send(409, { error: { code: "aborted", message: "conflict" } });
            for (const o of b.ops) {
              store[o.path].data = Object.assign({}, store[o.path].data, o.data);
              store[o.path].version++;
            }
            return send(200, {});
          }
        }
        res.writeHead(404); res.end();
      });
    });

    t.after(() => server.close());
    overSockets(server);
    await new Promise((r) => server.listen(0, "127.0.0.1", r));
    const base = `http://127.0.0.1:${server.address().port}`;
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await browser.newPage();
    await page.goto(base + "/a/p20/");
    const res = await page.evaluate(() => window.runAll());
    assert.deepEqual(res.dbKeys, ["collection", "doc"]);
    assert.equal(txAttempts, 2, "expected runTransaction to retry once after aborted");
    assert.deepEqual(res.txRes, { a: 115, b: 60 });
    assert.equal(res.total, 4);
    assert.deepEqual(res.p1, ["a", "b"]);
    assert.deepEqual(res.p2, ["c", "d"]);
  });
}
