// The LIVE binding and the mail one, stood in for: a Durable Object's
// SQLite by node:sqlite, its sockets by objects that keep what they were
// sent, for live.test.mjs and linkcomments.browser.mjs.
import { DatabaseSync } from "node:sqlite";
import { ShareLive } from "./live.js";

// a socket's two ends: what the object sends reaches the page's end
class Sock {
  constructor() {
    this.got = [];
    this.closed = null;
    this.att = null;
    this.peer = null;
  }
  send(text) {
    if (this.closed) throw new Error("closed");
    this.peer.got.push(JSON.parse(text));
  }
  close(code, why) {
    this.closed = { code, why };
    this.peer.closed = { code, why };
  }
  serializeAttachment(a) {
    this.att = structuredClone(a);
  }
  deserializeAttachment() {
    return structuredClone(this.att);
  }
}
globalThis.WebSocketPair = function () {
  const a = new Sock(), b = new Sock();
  a.peer = b;
  b.peer = a;
  return [a, b];
};

function doStorage() {
  const db = new DatabaseSync(":memory:");
  return {
    db,
    sql: {
      exec(q, ...b) {
        const st = db.prepare(q);
        const rows = /^\s*(SELECT|PRAGMA|WITH)\b|\bRETURNING\b/i.test(q) ? st.all(...b) : (st.run(...b), []);
        return {
          toArray: () => rows,
          one() {
            if (rows.length !== 1) throw new Error(`Expected exactly one result from SQL query, but got ${rows.length}.`);
            return rows[0];
          },
          [Symbol.iterator]: () => rows[Symbol.iterator](),
        };
      },
    },
    transactionSync(fn) {
      db.exec("BEGIN");
      try {
        const r = fn();
        db.exec("COMMIT");
        return r;
      } catch (e) {
        db.exec("ROLLBACK");
        throw e;
      }
    },
    async deleteAll() {
      for (const { name } of db.prepare("SELECT name FROM sqlite_master WHERE type = 'table'").all()) db.exec(`DROP TABLE "${name}"`);
    },
  };
}

// namespace is the LIVE binding: one object a name, made on first use
export function namespace() {
  const objs = new Map();
  return {
    objs,
    idFromName: (n) => n,
    get(id) {
      if (!objs.has(id)) {
        const socks = [];
        const ctx = {
          storage: doStorage(),
          acceptWebSocket: (ws, tags) => socks.push({ ws, tags }),
          getWebSockets: (tag) => socks.filter((s) => !s.ws.closed && (tag == null || s.tags.includes(tag))).map((s) => s.ws),
        };
        objs.set(id, new ShareLive(ctx, {}));
      }
      return { fetch: (req) => objs.get(id).fetch(req) };
    },
  };
}

// the send_email binding: what it was given to send
export function mailer() {
  const m = { sent: [], fail: null };
  m.send = async (msg) => {
    if (m.fail) throw m.fail;
    m.sent.push(msg);
    return { messageId: "m" + m.sent.length };
  };
  return m;
}
