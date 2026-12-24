// The page runtime (docs/subsystems/artifacts.md, "Page runtime"): the
// window.claude.use(name) a page written for claude.ai's artifact runtime
// (contract 0.2.110) calls, served by magpie. It goes into the page's
// <head> ahead of the page's own scripts, with its config: the API it
// calls, the token that names this artifact's page, the capabilities the
// version declares, the viewer, who on this computer is the artifact's
// owner, and the version the page is (pinned: its address names it).
(function (C) {
  "use strict";
  if (window.claude && window.claude.use) return;
  // -- theme sync ---------------------------------------------------------
  var themeSet = false;
  function applyTheme(t) {
    var root = document.documentElement;
    if (!root) return;
    if (t === "light" || t === "dark") {
      root.dataset.theme = t;
      root.style.colorScheme = t;
      themeSet = true;
    } else if (themeSet) {
      delete root.dataset.theme;
      root.style.colorScheme = "";
      themeSet = false;
    }
  }
  applyTheme(C.theme);
  // a shared copy (usemagpie.ai) is served its data, its room and who is
  // viewing there, once the link's page hands it a session (adopt); every
  // other capability resolves null, as it does for a page's visitor that
  // claude.ai can't serve
  var publishing = !!(C.caps.artifact || C.caps.self);
  var sockets = typeof WebSocket === "function";
  var DEVICE_CAPS = ["camera", "microphone", "geolocation", "midi", "motion", "screenshare", "speech"];
  var declaredDevices = DEVICE_CAPS.filter(function (dc) { return !!C.caps[dc]; });
  var served = C.shared ? { permissions: true } : {
    db: !!C.caps.db, user: true, permissions: true, artifact: publishing, self: publishing,
    assets: !!C.caps.assets, sample: !!C.caps.sample,
    comments: !!C.caps.comments && !!C.origin, downloads: !!C.caps.downloads && !!C.origin,
    tts: !!C.caps.tts && !!C.origin && typeof Audio === "function",
    dictation: !!C.caps.dictation && !!C.origin && typeof MediaRecorder === "function",
    mcp: !!C.caps.mcp && !!C.origin && window.parent !== window,
    files: !!C.caps.files && !!C.origin && window.parent !== window,
    room: !!C.caps.room && sockets,
    paste: !!C.caps.paste && !!C.origin && window.parent !== window,
    network: !!C.caps.network,
    reads: !!C.caps.reads,
    embed: !!C.caps.embed,
    ui: !!C.caps.ui && !!C.origin && window.parent !== window,
    trace: !!C.caps.trace,
    session: !!C.caps.session,
    endpoints: !!C.caps.endpoints,
    server: !!C.caps.server,
    call: !!C.caps.call && !!C.origin && window.parent !== window,
    desktop: !!C.caps.desktop && !!C.origin && window.parent !== window,
  };
  if (!C.shared) {
    DEVICE_CAPS.forEach(function (dc) { served[dc] = !!C.caps[dc] && !!C.origin && window.parent !== window; });
  }
  // levels, as the store and the room rank them
  var LEVELS = { view: 0, interact: 1, admin: 2, owner: 3 };
  var level = LEVELS.owner;

  // -- the shared copy's session -----------------------------------------
  // The link's page (site/shares.js) signs the viewer in and asks
  // usemagpie.ai for a session: the API, a token, the viewer and the
  // capabilities. The frame says hello to its parent, which answers with
  // the session, again when the token is renewed; it relays the room's
  // socket too ({type: "live"}). Only the parent is heard. Comments on a
  // link use the same port: {type: "mode", on}, "pins" and "reveal" come in
  // from the link's page, "compose", "placed", "hover", "drag-box" and
  // "escape" go out, all as the shell has them.
  var ST = "artifact-share", session = null, sessionWait = [], fromShare = null, onSharedServer = null;
  // linked: a shared copy in a frame, its link's page's or one the page
  // made. It says hello even when it needs no session, since the link's page
  // may take comments on it.
  var linked = !!C.shared && window.parent !== window;
  var waitsSession = linked && !!(C.caps.db || C.caps.room || C.caps.user || C.caps.endpoints || C.caps.server || C.caps.sample || C.caps.reads);
  function adopt(s) {
    if (!s || typeof s.api !== "string" || typeof s.token !== "string" || !s.viewer || typeof s.viewer !== "object") return;
    C.api = s.api;
    C.token = s.token;
    var first = !session;
    session = s;
    if (!first) return;
    var caps = s.caps && typeof s.caps === "object" ? s.caps : {};
    C.caps = Object.assign({}, C.caps, { db: caps.db, room: caps.room, user: caps.user, endpoints: caps.endpoints, server: caps.server, sample: caps.sample, reads: caps.reads });
    ["db", "room", "user", "endpoints", "server", "sample", "reads"].forEach(function (k) { if (!C.caps[k]) delete C.caps[k]; });
    C.viewer = { id: typeof s.viewer.id === "string" ? s.viewer.id : "", name: typeof s.viewer.name === "string" ? s.viewer.name : "", owner: !!s.viewer.owner, guest: !!s.viewer.guest };
    level = LEVELS[s.viewer.level] != null ? LEVELS[s.viewer.level] : LEVELS.view;
    served.db = !!C.caps.db;
    served.user = !!C.caps.user;
    // nobody signed in isn't in the room
    served.room = !!C.caps.room && !!C.viewer.id;
    served.endpoints = !!C.caps.endpoints;
    served.server = !!C.caps.server;
    served.sample = !!C.caps.sample && !!s.sampleEnabled;
    served.reads = !!C.caps.reads;
    syncReadsAliases();
    whoAmI();
    sessionWait.splice(0).forEach(function (f) { f(); });
  }
  // whenSession resolves once a session is here, or after ms without one
  function whenSession(ms) {
    if (session || !waitsSession) return Promise.resolve();
    return new Promise(function (res) {
      sessionWait.push(res);
      setTimeout(res, ms);
    });
  }
  // the link's page opened this frame at #magpie-share=<key>: hello says
  // it, so a page navigated to in this window never gets the session. It
  // leaves the address before the page's own scripts read it.
  var shareKey = "";
  if (linked) {
    var km = /(^#|&)magpie-share=([A-Za-z0-9_-]+)&?/.exec(location.hash);
    if (km) {
      shareKey = km[2];
      var rest = location.hash.replace(km[0], km[1] === "#" ? "#" : km[1]).replace(/[#&]$/, "");
      try { history.replaceState(history.state, "", location.pathname + location.search + rest); } catch (e) {}
    }
  }
  // hello hands over a port this document made: the link's page answers
  // on it alone, so whatever it sends reaches this document and no other,
  // even one loaded into the frame before word of the change arrived
  var sharePort = null;
  function sayHello() {
    try {
      var ch = new MessageChannel();
      if (sharePort) sharePort.close();
      sharePort = ch.port1;
      sharePort.onmessage = function (e) {
        var d = e.data;
        if (!d || d.magpie !== ST) return;
        if (d.type === "session") adopt(d);
        else if (d.type === "theme") {
          var th = d.theme === "dark" || d.theme === "light" ? d.theme : "";
          if (th) document.documentElement.dataset.theme = th;
          else delete document.documentElement.dataset.theme;
        }
        else if (d.type === "live" && fromShare && d.msg && typeof d.msg === "object") fromShare(d.msg);
        else pinsFromLink(d);
      };
      window.parent.postMessage({ magpie: ST, type: "hello", key: shareKey, picks: true }, "*", [ch.port2]);
    } catch (e) {}
  }
  function toLink(m) {
    if (!sharePort) return false;
    try { sharePort.postMessage(Object.assign({ magpie: ST }, m)); } catch (e) { return false; }
    return true;
  }
  // One that needs no session says hello only with a key: without one it is
  // a page the first led to, and the answer would be the first again.
  if (waitsSession || shareKey) {
    window.addEventListener("pagehide", function () { toLink({ type: "bye" }); });
    window.addEventListener("pageshow", function (e) { if (e.persisted) sayHello(); });
    sayHello();
  }
  var freeze = Object.freeze;
  function deepFreeze(v) {
    if (v && typeof v === "object" && !Object.isFrozen(v)) {
      freeze(v);
      for (var k in v) deepFreeze(v[k]);
    }
    return v;
  }
  function later(fn) {
    return new Promise(function (res) { setTimeout(function () { res(fn()); }, 0); });
  }
  function dbError(code, message) {
    var e = new Error(message || code);
    e.name = "DbError";
    e.code = code;
    return e;
  }

  // -- the API ------------------------------------------------------------
  // a POST to <api>/<what>, as text/plain so it needs no preflight; a
  // refusal rejects with mkErr(code, message, the error's other fields),
  // and magpie out of reach with down
  function post(what, body, mkErr, down) {
    var text;
    try {
      text = JSON.stringify(body);
    } catch (e) {
      return Promise.reject(mkErr("transform_error", "the arguments aren't JSON: " + e.message));
    }
    return fetch(C.api + "/" + what, { method: "POST", body: text, headers: { "Content-Type": "text/plain" }, cache: "no-store" })
      .then(function (r) {
        return r.json().catch(function () { return { error: { code: down, message: "magpie answered " + r.status } }; });
      }, function (e) {
        throw mkErr(down, "magpie can't be reached: " + e.message);
      })
      .then(function (j) {
        if (j && j.error) throw mkErr(j.error.code || down, j.error.message, j.error);
        return j;
      });
  }
  function call(op, body) {
    var t = C.token;
    return post("db", Object.assign({ t: t, op: op }, body), dbError, "unavailable").catch(function (e) {
      // a shared copy's session ended: the link's page opens another
      if (e.code !== "expired" || !C.shared) throw e;
      return renewed(t).then(function () {
        if (C.token === t) throw dbError("unavailable", "the page's session ended");
        return post("db", Object.assign({ t: C.token, op: op }, body), dbError, "unavailable");
      });
    });
  }
  // renewed resolves once the token isn't t, or after 10 s
  function renewed(t) {
    return new Promise(function (res) {
      var n = 0, h = setInterval(function () {
        if (C.token !== t || ++n >= 40) { clearInterval(h); res(); }
      }, 250);
    });
  }

  // -- paths --------------------------------------------------------------
  var segRe = /^[A-Za-z0-9_\-.~:@+]+$/;
  function checkPath(p, doc) {
    if (typeof p !== "string") throw new TypeError("a path is a string, not " + (p === null ? "null" : typeof p) + (p && typeof p.then === "function" ? " (await the id first)" : ""));
    var segs = p.split("/");
    if (p.length > 1000) throw new TypeError("a path is at most 1000 bytes");
    if (!p || segs.length > 16) throw new TypeError("a path has 1 to 16 segments; " + JSON.stringify(p) + " has " + (p ? segs.length : 0));
    for (var i = 0; i < segs.length; i++) {
      var s = segs[i];
      if (!s) throw new TypeError("a path has no empty segment: " + JSON.stringify(p));
      if (s === "." || s === "..") throw new TypeError(JSON.stringify(s) + " can't be a segment");
      if (new TextEncoder().encode(s).length > 200) throw new TypeError("a segment is at most 200 bytes");
      if (!segRe.test(s)) throw new TypeError("segment " + JSON.stringify(s) + ": segments use letters, digits and _ - . ~ : @ + only");
    }
    if (doc && segs.length % 2) throw new TypeError(JSON.stringify(p) + " has " + segs.length + " segments, so it is a collection: a document's path has an even number");
    if (!doc && !(segs.length % 2)) throw new TypeError(JSON.stringify(p) + " has " + segs.length + " segments, so it is a document: a collection's path has an odd number");
    return p;
  }
  function newId() {
    var a = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789", b = new Uint8Array(20), s = "";
    crypto.getRandomValues(b);
    for (var i = 0; i < b.length; i++) s += a[b[i] % 62];
    return s;
  }
  function parentOf(p) { return p.slice(0, p.lastIndexOf("/")); }

  // -- snapshots ----------------------------------------------------------
  var meta = { cached: freeze({ fromCache: false, hasPendingWrites: false }), pending: freeze({ fromCache: false, hasPendingWrites: true }) };
  function docSnap(id, d, pending) {
    var data = d ? deepFreeze(d.data) : undefined;
    return freeze({ id: id, exists: !!d, data: function () { return data; }, metadata: pending ? meta.pending : meta.cached });
  }
  function key(d) { return d ? d.version + "@" + d.updated : ""; }

  // -- live updates -------------------------------------------------------
  // one stream for the page; each listener reads again when a write it
  // can see is made, and every 30 s while the stream is down. A page that
  // publishes itself (artifact) hears each new version on it too, and
  // reloads to it, unless its address names its version
  var listeners = new Set(), source = null, poll = null;
  var version = C.version || 0, mine = new Set(), leaving = false;
  // a version heard while this view's own publish is on its way may be
  // that publish's: it waits for the answer
  var inflight = 0, heldN = 0;
  var follows = served.artifact && !C.pinned && version > 0;
  function heard(paths) {
    listeners.forEach(function (l) { if (!paths || l.touches(paths)) l.refresh(); });
  }
  function newer(n) {
    if (!follows) return;
    if (inflight) heldN = Math.max(heldN, n);
    else if (n > version && !mine.has(n)) reload();
  }
  function settled() {
    if (--inflight || !heldN) return;
    var n = heldN;
    heldN = 0;
    newer(n);
  }
  // the view goes to the newest version: a pinned one to the artifact's
  // own address
  function reload() {
    if (leaving) return;
    leaving = true;
    setTimeout(function () {
      if (C.pinned && C.home) location.assign(C.home);
      else location.reload();
    }, 30);
  }
  // stream hears an artifact's events, each a JSON object, at path until it
  // is closed: got has each, up every opening (again: after a loss, so what
  // came meanwhile is asked for), down each loss. It is a WebSocket: a
  // browser keeps six other connections to a host, for all its tabs
  // together, and an EventSource holds one of them. That one is for where
  // no WebSocket gets through (pageStream in the gateway's
  // artifacts_stream.go). runtime.js and shell.js have the same function.
  function stream(path, got, up, down) {
    var conn, timer = 0, wait = 1000, socket = false, lost = false, over = false;
    function address() {
      var u = new URL(C.api + path, location.href);
      u.searchParams.set("t", C.token);
      return u;
    }
    function hear(e) {
      var m;
      try { m = JSON.parse(e.data); } catch (_) { return; }
      if (m && typeof m === "object") got(m);
    }
    function opened() {
      var again = lost;
      lost = false;
      wait = 1000;
      if (up) up(again);
    }
    function gone() {
      if (over) return;
      lost = true;
      if (down) down();
      timer = setTimeout(dial, wait);
      wait = Math.min(wait * 2, 10000);
    }
    function dial() {
      var u = address();
      u.protocol = u.protocol === "https:" ? "wss:" : "ws:";
      try { conn = new WebSocket(u.href); } catch (_) { return events(); }
      conn.onopen = function () { socket = true; opened(); };
      conn.onmessage = hear;
      // one that has opened here will again: it is magpie that is away
      conn.onclose = function () { if (socket) gone(); else events(); };
    }
    function events() {
      if (over) return;
      if (typeof EventSource !== "function") return gone();
      lost = true;
      conn = new EventSource(address().href);
      conn.onopen = opened;
      conn.onmessage = hear;
      conn.onerror = function () { conn.close(); gone(); };
    }
    dial();
    return { close: function () { over = true; clearTimeout(timer); if (conn) conn.close(); } };
  }
  function connect() {
    // a shared copy hears its writes on the room's socket (live)
    if (C.shared) return;
    if (source || !(listeners.size || follows)) return;
    // v: magpie tells a version newer than it on opening, so one that came
    // while the stream was down is heard too
    source = stream("/events" + (follows ? "?v=" + version : ""), function (m) {
      if (m.version) return newer(+m.version);
      heard(m.paths || null);
    }, function (again) {
      if (poll) { clearInterval(poll); poll = null; }
      if (again) heard(null);
    }, function () {
      if (!poll) poll = setInterval(function () { heard(null); }, 30000);
    });
  }
  function disconnect() {
    if (listeners.size || follows) return;
    if (source) { source.close(); source = null; }
    if (poll) { clearInterval(poll); poll = null; }
  }
  function listen(l, error) {
    if (listeners.size >= 64) {
      setTimeout(function () { fail(error, dbError("resource_exhausted", "a page has at most 64 subscriptions")); }, 0);
      return function () {};
    }
    listeners.add(l);
    connect();
    l.refresh();
    return function () { l.dead = true; listeners.delete(l); disconnect(); };
  }
  function fail(error, e) {
    if (error) error(e);
    else if (typeof reportError === "function") reportError(e);
    else setTimeout(function () { throw e; }, 0);
  }
  // listener: reads one at a time, again when asked mid-read, with write-storm
  // detection (>50 refreshes/sec warns once per burst and debounces to 50ms)
  function reader(read, error) {
    var l = { busy: false, again: false, dead: false };
    var winStart = 0, winCount = 0, stormWarned = false, stormTimer = 0;
    function runRead() {
      if (l.dead) return;
      if (l.busy) { l.again = true; return; }
      l.busy = true;
      read().then(function () {
        l.busy = false;
        if (l.again) { l.again = false; l.refresh(); }
      }, function (e) {
        l.busy = false;
        if (l.dead) return;
        if (e.code === "unavailable") { l.again = false; return; } // the next event or poll reads again
        l.dead = true;
        listeners.delete(l);
        disconnect();
        fail(error, e);
      });
    }
    l.refresh = function () {
      if (l.dead) return;
      var now = Date.now();
      if (now - winStart >= 1000) { winStart = now; winCount = 0; stormWarned = false; }
      winCount++;
      if (winCount > 50) {
        if (!stormWarned) {
          stormWarned = true;
          try { console.warn("db.onSnapshot: high-frequency refresh storm detected (>50/sec); throttling listener"); } catch (e) {}
        }
        if (!stormTimer) {
          stormTimer = setTimeout(function () { stormTimer = 0; runRead(); }, 50);
        }
        return;
      }
      runRead();
    };
    return l;
  }

  // -- offline db write queue (IndexedDB with in-memory fallback) ---------
  var dbOfflineQueue = [], dbFlushing = false, dbIDBName = "magpie-dbq-" + (C.id || "local");
  function openQueueIDB() {
    return new Promise(function (resolve) {
      try {
        if (typeof indexedDB === "undefined" || !indexedDB || !indexedDB.open) return resolve(null);
        var req = indexedDB.open(dbIDBName, 1);
        req.onupgradeneeded = function () {
          if (!req.result.objectStoreNames.contains("ops")) req.result.createObjectStore("ops", { keyPath: "qid", autoIncrement: true });
        };
        req.onsuccess = function () { resolve(req.result); };
        req.onerror = function () { resolve(null); };
      } catch (e) { resolve(null); }
    });
  }
  function persistOfflineQueue() {
    openQueueIDB().then(function (idb) {
      if (!idb) return;
      try {
        var tx = idb.transaction("ops", "readwrite"), st = tx.objectStore("ops");
        st.clear();
        dbOfflineQueue.forEach(function (item) { st.add(item); });
      } catch (e) {}
    });
  }
  function enqueueOfflineDB(op, body) {
    if (dbOfflineQueue.length >= 200) throw dbError("limit_reached", "offline write queue is full (200 ops)");
    dbOfflineQueue.push({ op: op, body: body, at: Date.now() });
    pendingDocs.set(body.path, (pendingDocs.get(body.path) || 0) + 1);
    persistOfflineQueue();
  }
  function flushOfflineDB() {
    if (dbFlushing || !dbOfflineQueue.length) return Promise.resolve({ flushed: 0, remaining: dbOfflineQueue.length });
    dbFlushing = true;
    var flushed = 0;
    function step() {
      if (!dbOfflineQueue.length) {
        dbFlushing = false;
        persistOfflineQueue();
        return Promise.resolve({ flushed: flushed, remaining: 0 });
      }
      var next = dbOfflineQueue[0];
      return call(next.op, next.body).then(function () {
        dbOfflineQueue.shift();
        flushed++;
        var p = next.body.path;
        var n = (pendingDocs.get(p) || 1) - 1;
        if (n > 0) pendingDocs.set(p, n); else pendingDocs.delete(p);
        heard([p]);
        return step();
      }, function (err) {
        dbFlushing = false;
        persistOfflineQueue();
        if (err && err.code === "unavailable") return { flushed: flushed, remaining: dbOfflineQueue.length };
        throw err;
      });
    }
    return step();
  }
  if (typeof window !== "undefined" && window.addEventListener) {
    window.addEventListener("online", function () { flushOfflineDB().catch(function () {}); });
    openQueueIDB().then(function (idb) {
      if (!idb) return;
      try {
        var req = idb.transaction("ops", "readonly").objectStore("ops").getAll();
        req.onsuccess = function () {
          var rows = Array.isArray(req.result) ? req.result : [];
          if (!rows.length) return;
          rows.forEach(function (r) {
            if (r && r.op && r.body && r.body.path) {
              dbOfflineQueue.push({ op: r.op, body: r.body, at: r.at || Date.now() });
              pendingDocs.set(r.body.path, (pendingDocs.get(r.body.path) || 0) + 1);
            }
          });
          if (typeof navigator === "undefined" || navigator.onLine !== false) flushOfflineDB().catch(function () {});
        };
      } catch (e) {}
    });
  }

  // -- refs ---------------------------------------------------------------
  var pendingDocs = new Map(); // path → count of this page's writes in flight
  function written(path, p) {
    pendingDocs.set(path, (pendingDocs.get(path) || 0) + 1);
    var done = function () {
      var n = pendingDocs.get(path) - 1;
      if (n) pendingDocs.set(path, n); else pendingDocs.delete(path);
      heard([path]);
    };
    return p.then(function (v) { done(); return v; }, function (e) { done(); throw e; });
  }
  function docRef(path) {
    checkPath(path, true);
    var id = path.slice(path.lastIndexOf("/") + 1);
    var self;
    var optimistic = new Set();
    function write(op, data, opts) {
      if (op !== "delete" && (data === null || typeof data !== "object" || Array.isArray(data))) {
        return Promise.reject(dbError("invalid_argument", "a document's body is a JSON object"));
      }
      var body = { path: path };
      if (op !== "delete") {
        try { body.data = JSON.parse(JSON.stringify(data)); } catch (e) { return Promise.reject(dbError("transform_error", e.message)); }
      }
      optimistic.forEach(function (f) { f(op, body.data); });
      var wantQueue = !!(opts && opts.offlineQueue);
      if (wantQueue && typeof navigator !== "undefined" && navigator.onLine === false) {
        try { enqueueOfflineDB(op, body); return Promise.resolve(); } catch (e) { return Promise.reject(e); }
      }
      return written(path, call(op, body)).then(function () {}, function (e) {
        if (e && e.code === "unavailable" && (wantQueue || (typeof navigator !== "undefined" && navigator.onLine === false))) {
          enqueueOfflineDB(op, body);
          return;
        }
        throw e;
      });
    }
    self = {
      id: id,
      path: path,
      get: function () {
        return call("get", { path: path }).then(function (j) { return docSnap(id, j.doc, false); });
      },
      set: function (data, opts) { return write("set", data, opts); },
      update: function (data, opts) { return write("update", data, opts); },
      delete: function (opts) { return write("delete", undefined, opts); },
      acquire: function (o) {
        o = o || {};
        return call("acquire", { path: path, holder: String(o.holder == null ? "" : o.holder), ttlMs: o.ttlMs | 0, data: o.data || {} })
          .then(function (j) { heard([path]); return freeze(j.lease); });
      },
      onSnapshot: function (next, error) {
        var last = null, lastKey = null, l;
        l = reader(function () {
          return call("get", { path: path }).then(function (j) {
            if (l.dead) return;
            var k = key(j.doc) + (pendingDocs.has(path) ? "*" : "");
            if (k === lastKey) return;
            lastKey = k;
            last = docSnap(id, j.doc, pendingDocs.has(path));
            next(last);
          });
        }, error);
        l.touches = function (paths) { return paths.indexOf(path) >= 0; };
        // this page's own writes show at once, marked pending
        var mine = function (op, data) {
          if (l.dead || !last) return;
          var base = last.exists ? last.data() : null, d;
          if (op === "delete") d = null;
          else if (op === "set") d = { data: data };
          else if (base) d = { data: merge(base, data) };
          else return;
          lastKey = null;
          last = docSnap(id, d, true);
          next(last);
        };
        optimistic.add(mine);
        var off = listen(l, error);
        return function () { optimistic.delete(mine); off(); };
      },
      collection: function (sub) { return collRef(path + "/" + checkSegs(sub)); },
    };
    return freeze(self);
  }
  function checkSegs(p) {
    if (typeof p !== "string") throw new TypeError("a path is a string");
    return p;
  }
  function merge(base, patch) {
    var out = {};
    for (var k in base) out[k] = base[k];
    for (var k2 in patch) {
      var b = out[k2], p = patch[k2];
      out[k2] = p && b && typeof p === "object" && typeof b === "object" && !Array.isArray(p) && !Array.isArray(b) ? merge(b, p) : p;
    }
    return out;
  }
  function query(coll, q) {
    var self = {
      where: function (field, op, value) {
        return query(coll, Object.assign({}, q, { where: q.where.concat([{ field: String(field), op: String(op), value: value }]) }));
      },
      orderBy: function (field, dir) {
        return query(coll, Object.assign({}, q, { orderBy: q.orderBy.concat([{ field: String(field), desc: dir === "desc" }]) }));
      },
      limit: function (n) { return query(coll, Object.assign({}, q, { limit: n })); },
      get: function () {
        return run().then(function (docs) { return querySnap(docs.map(function (d) { return docSnap(d.id, d, pendingDocs.has(d.path)); }), null); });
      },
      onSnapshot: function (next, error) {
        var prev = null, byPath = new Map(), l;
        l = reader(function () {
          return run().then(function (docs) {
            if (l.dead) return;
            var now = new Map(), changed = !prev || prev.docs.length !== docs.length;
            var snaps = docs.map(function (d, i) {
              var k = key(d) + (pendingDocs.has(d.path) ? "*" : ""), was = byPath.get(d.path);
              var s = was && was.k === k ? was.s : docSnap(d.id, d, pendingDocs.has(d.path));
              now.set(d.path, { k: k, s: s, i: i });
              if (!prev || prev.docs[i] !== s) changed = true;
              return s;
            });
            if (!changed) return;
            var changes = [];
            byPath.forEach(function (v, p) {
              if (!now.has(p)) changes.push(freeze({ type: "removed", doc: v.s, oldIndex: v.i, newIndex: -1 }));
            });
            now.forEach(function (v, p) {
              var was = byPath.get(p);
              if (!was) changes.push(freeze({ type: "added", doc: v.s, oldIndex: -1, newIndex: v.i }));
              else if (was.s !== v.s || was.i !== v.i) changes.push(freeze({ type: "modified", doc: v.s, oldIndex: was.i, newIndex: v.i }));
            });
            byPath = now;
            prev = querySnap(snaps, freeze(changes));
            next(prev);
          });
        }, error);
        l.touches = function (paths) {
          return paths.some(function (p) { return parentOf(p) === coll; });
        };
        return listen(l, error);
      },
    };
    function run() {
      if (q.orderBy.length > 1) return Promise.reject(dbError("invalid_argument", "a query has at most one orderBy"));
      var o = q.orderBy[0] || {};
      var lim = q.limit;
      if (lim !== undefined && (typeof lim !== "number" || lim !== Math.floor(lim) || lim < 1 || lim > 1000)) {
        return Promise.reject(dbError("invalid_argument", "a limit is 1 to 1000"));
      }
      return call("query", { collection: coll, where: q.where, orderBy: o.field || "", desc: !!o.desc, limit: lim || 0, startAfter: q.startAfter || "" }).then(function (j) { return j.docs; });
    }
    Object.defineProperties(self, {
      startAfter: {
        value: function (docOrId) {
          var id = docOrId && typeof docOrId === "object" && typeof docOrId.id === "string" ? docOrId.id : String(docOrId || "");
          return query(coll, Object.assign({}, q, { startAfter: id }));
        },
        enumerable: false,
      },
      count: {
        value: function () {
          return call("count", { collection: coll, where: q.where }).then(function (j) { return Number(j && j.count) || 0; });
        },
        enumerable: false,
      },
    });
    return self;
  }
  function querySnap(docs, changes) {
    var all = changes || freeze(docs.map(function (d, i) { return freeze({ type: "added", doc: d, oldIndex: -1, newIndex: i }); }));
    var pending = docs.some(function (d) { return d.metadata.hasPendingWrites; });
    return freeze({ docs: freeze(docs), size: docs.length, empty: !docs.length, docChanges: function () { return all; }, metadata: pending ? meta.pending : meta.cached });
  }
  function collRef(path) {
    checkPath(path, false);
    var q = query(path, { where: [], orderBy: [] });
    var obj = Object.assign({}, q, {
      path: path,
      doc: function (id) { return docRef(path + "/" + (id === undefined ? newId() : checkSegs(id))); },
      add: function (data) {
        var ref = docRef(path + "/" + newId());
        return ref.set(data).then(function () { return ref; });
      },
    });
    Object.defineProperties(obj, {
      startAfter: { value: q.startAfter, enumerable: false },
      count: { value: q.count, enumerable: false },
    });
    return freeze(obj);
  }
  var FieldValue = freeze({
    increment: function (n) {
      if (typeof n !== "number" || !isFinite(n)) throw new TypeError("FieldValue.increment requires a finite number");
      return freeze({ __magpie_op__: "increment", by: n });
    },
    arrayUnion: function () {
      return freeze({ __magpie_op__: "arrayUnion", elements: Array.prototype.slice.call(arguments) });
    },
    arrayRemove: function () {
      return freeze({ __magpie_op__: "arrayRemove", elements: Array.prototype.slice.call(arguments) });
    },
    serverTimestamp: function () { return freeze({ __magpie_op__: "serverTimestamp" }); },
    deleteField: function () { return freeze({ __magpie_op__: "delete" }); },
  });
  function refPathOf(ref) {
    if (!ref || typeof ref.path !== "string") throw new TypeError("expected a document reference");
    return checkPath(ref.path, true);
  }
  function clonePlainDoc(data) {
    if (data === null || typeof data !== "object" || Array.isArray(data)) {
      throw dbError("invalid_argument", "a document's body is a JSON object");
    }
    try { return JSON.parse(JSON.stringify(data)); } catch (e) { throw dbError("transform_error", e.message); }
  }
  function writeBatch() {
    var ops = [], committed = false;
    function push(op, ref, data) {
      if (committed) throw dbError("invalid_argument", "batch has already been committed");
      var p = refPathOf(ref);
      if (op !== "delete") ops.push({ op: op, path: p, data: clonePlainDoc(data) });
      else ops.push({ op: "delete", path: p });
      return batchObj;
    }
    var batchObj = freeze({
      set: function (ref, data) { return push("set", ref, data); },
      update: function (ref, data) { return push("update", ref, data); },
      delete: function (ref) { return push("delete", ref); },
      commit: function () {
        if (committed) return Promise.reject(dbError("invalid_argument", "batch has already been committed"));
        committed = true;
        if (!ops.length) return Promise.resolve();
        var paths = ops.map(function (o) { return o.path; });
        return call("batch", { ops: ops }).then(function () { heard(paths); });
      },
    });
    return batchObj;
  }
  function runTransaction(updateFn, opts) {
    if (typeof updateFn !== "function") return Promise.reject(new TypeError("runTransaction takes a function"));
    var maxAttempts = Math.min(10, Math.max(1, (opts && opts.maxAttempts) || 5));
    function attempt(n) {
      var reads = new Map(), ops = [];
      var tx = freeze({
        get: function (ref) {
          var p = refPathOf(ref);
          var id = p.slice(p.lastIndexOf("/") + 1);
          return call("get", { path: p }).then(function (j) {
            var d = j && j.doc;
            if (!reads.has(p)) reads.set(p, { path: p, exists: !!d, version: d ? Number(d.version) || 0 : 0 });
            return docSnap(id, d, false);
          });
        },
        set: function (ref, data) { ops.push({ op: "set", path: refPathOf(ref), data: clonePlainDoc(data) }); return tx; },
        update: function (ref, data) { ops.push({ op: "update", path: refPathOf(ref), data: clonePlainDoc(data) }); return tx; },
        delete: function (ref) { ops.push({ op: "delete", path: refPathOf(ref) }); return tx; },
      });
      return Promise.resolve().then(function () { return updateFn(tx); }).then(function (result) {
        var readList = Array.from(reads.values());
        if (!readList.length && !ops.length) return result;
        var paths = ops.map(function (o) { return o.path; });
        return call("commit_tx", { reads: readList, ops: ops }).then(function () {
          if (paths.length) heard(paths);
          return result;
        }, function (err) {
          if ((err && (err.code === "aborted" || err.code === "conflict")) && n < maxAttempts) {
            return new Promise(function (res) { setTimeout(res, 15 * n + Math.floor(Math.random() * 20)); }).then(function () { return attempt(n + 1); });
          }
          throw err;
        });
      });
    }
    return attempt(1);
  }
  var dbObj = {
    doc: function (p) { return docRef(checkPath(p, true)); },
    collection: function (p) { return collRef(checkPath(p, false)); },
  };
  Object.defineProperties(dbObj, {
    pendingCount: { value: function () { return dbOfflineQueue.length; }, enumerable: false },
    flush: { value: flushOfflineDB, enumerable: false },
    FieldValue: { value: FieldValue, enumerable: false },
    writeBatch: { value: writeBatch, enumerable: false },
    runTransaction: { value: runTransaction, enumerable: false },
  });
  var db = freeze(dbObj);

  // -- user ---------------------------------------------------------------
  // on this computer the viewer is the artifact's owner, with no name or
  // picture magpie may give a page; on a shared copy, whoever the
  // session names: the owner, a visitor signed in by name (a guest), or
  // nobody signed in, at their level
  var palette = ["#5E81AC", "#A3785F", "#6F8F72", "#8E6C8A", "#B0884A", "#5F8A8B", "#9C6B6B", "#7A7F8C"];
  function colorOf(id) {
    var h = 0;
    for (var i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) >>> 0;
    return palette[h % palette.length];
  }
  function avatar(color) {
    return "data:image/svg+xml," + encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="16" fill="' + color + '"/><circle cx="16" cy="12.5" r="5.5" fill="#fff" fill-opacity=".85"/><path d="M6.5 27a9.5 9.5 0 0 1 19 0" fill="#fff" fill-opacity=".85"/></svg>');
  }
  function scoped(name) {
    var u = C.caps.user;
    return !!(u && Array.isArray(u.scopes) && u.scopes.indexOf(name) >= 0);
  }
  var uid = null, me = null, can = null, profileCache = new Map();
  function whoAmI() {
    var v = C.viewer || {};
    uid = C.caps.user ? v.id || null : null;
    var color = uid ? colorOf(uid) : "#8E8E93";
    var owner = !C.shared || !!v.owner;
    me = freeze({ id: uid, name: C.shared && scoped("profile") ? v.name || "" : "", avatarUrl: avatar(color), color: color, email: null, isOwner: owner, canEdit: level >= LEVELS.admin });
    can = {
      "data.write": level >= LEVELS.interact,
      "files.write": !C.shared || level >= LEVELS.admin,
      "assets.write": !C.shared || level >= LEVELS.admin,
      "people.add": !C.shared || level >= LEVELS.admin,
    };
    profileCache = new Map();
  }
  whoAmI();
  function profile(id, name, guest, roles) {
    var c = colorOf(id);
    return freeze({ id: id, name: name || "", avatarUrl: avatar(c), color: c, email: null, isMe: id === uid, guest: !!guest, roles: roles !== undefined ? roles : null });
  }
  // the names of ids, as usemagpie.ai knows them; reads never reject
  function sharedProfiles(ids) {
    var want = ids.filter(function (id) { return !profileCache.has(id); });
    var got = !want.length ? Promise.resolve({}) : fetch(C.api + "/profiles", { method: "POST", body: JSON.stringify({ t: C.token, ids: want.slice(0, 200) }), headers: { "Content-Type": "text/plain" }, cache: "no-store" })
      .then(function (r) { return r.json(); })
      .then(function (j) { return j && j.profiles && typeof j.profiles === "object" ? j.profiles : {}; }, function () { return null; });
    return got.then(function (ps) {
      var out = {};
      ids.forEach(function (id) {
        if (profileCache.has(id)) return (out[id] = profileCache.get(id));
        var p = ps && ps[id];
        var one = profile(id, p && typeof p.name === "string" ? p.name : "", p ? p.guest : id !== uid);
        if (ps) profileCache.set(id, one); // a failed read is asked again
        out[id] = one;
      });
      return freeze(out);
    });
  }
  function sharedSearch(query, familiar) {
    return whenSession(4000).then(function () {
      if (!C.api || !C.token) return freeze([]);
      var attempt = function (retried) {
        var tok = C.token;
        return fetch(C.api + "/search", {
          method: "POST",
          body: JSON.stringify({ t: tok, query: query, familiar: !!familiar }),
          headers: { "Content-Type": "text/plain" },
          cache: "no-store",
        }).then(function (r) {
          if (r.status === 401 && !retried) return renewed(tok).then(function (ok) { return ok ? attempt(true) : null; });
          return r.ok ? r.json() : null;
        });
      };
      return attempt(false).then(function (j) {
        var rows = j && Array.isArray(j.users) ? j.users : [];
        var out = [];
        for (var i = 0; i < rows.length; i++) {
          var u = rows[i];
          if (!u || typeof u.id !== "string" || !u.id) continue;
          var one = profile(u.id, typeof u.name === "string" ? u.name : "", !!u.guest, null);
          profileCache.set(u.id, one);
          out.push(one);
        }
        return freeze(out);
      }, function () { return freeze([]); });
    });
  }
  var user = freeze({
    isOwner: function () { return Promise.resolve(me.isOwner); },
    canEdit: function () { return Promise.resolve(me.canEdit); },
    can: function (name) { return Promise.resolve(can[name] === true); },
    me: function () { return Promise.resolve(me); },
    id: function () { return Promise.resolve(uid); },
    name: function () { return Promise.resolve(me.name); },
    avatarUrl: function () { return Promise.resolve(uid ? me.avatarUrl : null); },
    email: function () { return Promise.resolve(null); },
    profiles: function (ids, opts) {
      if (!C.caps.user) return Promise.resolve(freeze({}));
      var raw = typeof ids === "string" ? [ids] : Array.isArray(ids) ? ids : [];
      var seen = {}, list = [];
      for (var i = 0; i < raw.length; i++) {
        var s = String(raw[i]);
        if (!seen[s]) { seen[s] = true; list.push(s); }
      }
      if (!list.length) return Promise.resolve(freeze({}));
      if (C.shared) return sharedProfiles(list);
      var wantRoles = !!(opts && typeof opts === "object" && opts.roles === true) && list.length <= 32;
      var out = {};
      list.forEach(function (id) {
        if (!profileCache.has(id)) profileCache.set(id, profile(id, "", false, null));
        var p = profileCache.get(id);
        out[id] = wantRoles && id === uid ? profile(id, p.name, p.guest, freeze(["owner"])) : p;
      });
      return Promise.resolve(freeze(out));
    },
    search: function (query, opts) {
      if (!C.caps.user || !scoped("profile")) return Promise.resolve(freeze([]));
      var q = typeof query === "string" ? query : "";
      if (Array.from(q).length > 100) return Promise.resolve(freeze([]));
      if (!C.shared) return Promise.resolve(freeze([]));
      return sharedSearch(q, !!(opts && typeof opts === "object" && opts.familiar === true));
    },
  });

  // -- artifact -----------------------------------------------------------
  // the page publishes itself: its whole page, or the files that changed,
  // as the artifact's newest version, which every open view reloads to
  function artifactError(code, message, more) {
    var e = new Error(message || code);
    e.name = "ArtifactError";
    e.code = code;
    if (more) ["live", "paths", "changed", "limit"].forEach(function (k) { if (more[k] !== undefined) e[k] = deepFreeze(more[k]); });
    return e;
  }
  function declared(name) {
    var c = C.caps[name];
    return c && typeof c === "object" ? c : null;
  }
  // {publish: false} on either name keeps the page from saving itself
  var mayPublish = [declared("artifact"), declared("self")].every(function (c) { return !c || c.publish !== false; });
  var maySearch = [declared("artifact"), declared("self")].some(function (c) { return !!(c && c.search === true); });
  var artifactKind = (declared("artifact") && declared("artifact").kind) || (declared("self") && declared("self").kind) || "";
  function bytes64(buf) {
    var u = new Uint8Array(buf), s = "";
    for (var i = 0; i < u.length; i += 0x8000) s += String.fromCharCode.apply(null, u.subarray(i, i + 0x8000));
    return btoa(s);
  }
  function blobBytes(b) {
    return (typeof b.arrayBuffer === "function" ? b.arrayBuffer() : new Response(b).arrayBuffer()).then(bytes64);
  }
  function isBlob(v) { return typeof Blob === "function" && v instanceof Blob; }
  function bare(t) { return String(t || "").split(";")[0].trim().toLowerCase(); }
  // one entry of a files publish, as magpie reads it
  function fileEntry(name, v) {
    if (v === null) return Promise.resolve(null);
    if (typeof v === "string") return Promise.resolve({ text: v });
    if (isBlob(v)) return blobBytes(v).then(function (b) { var e = { base64: b }; if (bare(v.type)) e.contentType = bare(v.type); return e; });
    if (v && typeof v === "object" && !Array.isArray(v)) {
      var e = {};
      if (Object.prototype.hasOwnProperty.call(v, "ifMatch")) {
        if (v.ifMatch !== null && typeof v.ifMatch !== "string") return Promise.reject(artifactError("invalid_content", name + ": ifMatch is a sha256 or null"));
        e.ifMatch = v.ifMatch;
      }
      if (v.delete === true) { e.delete = true; return Promise.resolve(e); }
      if (v.contentType !== undefined) e.contentType = String(v.contentType);
      if (typeof v.content === "string") { e.text = v.content; return Promise.resolve(e); }
      if (isBlob(v.content)) {
        return blobBytes(v.content).then(function (b) {
          e.base64 = b;
          if (e.contentType === undefined && bare(v.content.type)) e.contentType = bare(v.content.type);
          return e;
        });
      }
    }
    return Promise.reject(artifactError("invalid_content", name + ": a file is a string, a Blob, {content, contentType, ifMatch}, {delete: true} or null"));
  }
  function publish(what) {
    if (!mayPublish) return Promise.reject(artifactError("not_granted", "the artifact declares artifact with publish: false"));
    inflight++;
    return sendPublish(what).then(function (r) { settled(); return r; }, function (e) { settled(); throw e; });
  }
  function sendPublish(what) {
    if (typeof what === "string") {
      return post("publish", { t: C.token, base: version, html: what }, artifactError, "upstream_error").then(function (j) {
        // every open view, this one too, goes to it
        mine.add(+j.version);
        reload();
        return freeze({ version: j.version });
      }, lost);
    }
    if (!what || typeof what !== "object" || Array.isArray(what) || isBlob(what)) {
      return Promise.reject(artifactError("invalid_content", "publish takes the page's whole html, or its files by path"));
    }
    var names = Object.keys(what);
    if (!names.length) return Promise.reject(artifactError("invalid_content", "name the files that changed"));
    return Promise.all(names.map(function (n) { return fileEntry(n, what[n]); })).then(function (entries) {
      var files = {};
      names.forEach(function (n, i) { files[n] = entries[i]; });
      return post("publish", { t: C.token, base: version, files: files }, artifactError, "upstream_error");
    }).then(function (j) {
      // this view goes on, on the version it made; one that landed over
      // another's save reloads to bring theirs
      var n = +j.version;
      mine.add(n);
      version = Math.max(version, n);
      if (j.changed && j.changed.length) reload();
      var out = { version: j.version };
      if (j.changed) out.changed = j.changed;
      if (j.shas) out.shas = j.shas;
      return deepFreeze(out);
    }, lost);
  }
  // a conflict: another's version won, and the view goes to it
  function lost(e) {
    if (e && e.code === "conflict") reload();
    throw e;
  }
  function serializeLiveDoc() {
    var clone = document.documentElement.cloneNode(true);
    var rm = clone.querySelectorAll("artifact-local, [data-artifact-local], style[data-magpie-sync], [data-magpie-trace-ui]");
    for (var i = 0; i < rm.length; i++) rm[i].remove();
    var scripts = clone.querySelectorAll("script");
    for (var j = 0; j < scripts.length; j++) {
      var t = scripts[j].textContent || "";
      if (t.indexOf("window.claude && window.claude.use") >= 0) scripts[j].remove();
    }
    return "<!doctype html>\n" + clone.outerHTML;
  }
  var artifactNS = {
    publish: publish,
    edit: function (spec) {
      if (!arguments.length || spec == null) return Promise.reject(artifactError("not_granted", "a page here changes itself with publish"));
      if (!mayPublish) return Promise.reject(artifactError("not_granted", "the artifact declares artifact with publish: false"));
      var edits = Array.isArray(spec) ? spec : (spec && Array.isArray(spec.edits) ? spec.edits : null);
      if (!edits || !edits.length) return Promise.reject(artifactError("invalid_content", "edit takes an array of {old_str, new_str, path?, replace_all?} patches"));
      var body = { t: C.token, base: version, edits: edits };
      if (spec && typeof spec.label === "string" && spec.label) body.label = spec.label;
      inflight++;
      return post("publish", body, artifactError, "upstream_error").then(function (j) {
        mine.add(+j.version);
        settled();
        reload();
        return freeze({ version: j.version });
      }, function (e) {
        settled();
        return lost(e);
      });
    },
    sync: function (fn) {
      if (typeof fn !== "function") return Promise.reject(artifactError("transform_error", "sync takes a function"));
      if (!mayPublish) return Promise.resolve().then(function () { return fn(); }).then(function () { throw artifactError("not_granted", "the artifact declares artifact with publish: false"); });
      var beforeRegions = {};
      if (artifactKind === "live_doc") {
        var rNodes = document.querySelectorAll("artifact-sync[id], [artifact-sync][id]");
        for (var i = 0; i < rNodes.length; i++) {
          var rid = rNodes[i].getAttribute("id");
          if (rid) beforeRegions[rid] = rNodes[i].outerHTML;
        }
      }
      return Promise.resolve().then(function () { return fn(); }).then(function () {
        if (artifactKind === "live_doc") {
          var edits = [];
          var keys = Object.keys(beforeRegions);
          for (var j = 0; j < keys.length; j++) {
            var el = document.getElementById(keys[j]);
            if (el && el.outerHTML !== beforeRegions[keys[j]]) {
              edits.push({ old_str: beforeRegions[keys[j]], new_str: el.outerHTML });
            }
          }
          if (edits.length > 0) {
            return artifactNS.edit({ edits: edits, label: "sync" }).catch(function () {
              return publish(serializeLiveDoc());
            });
          }
          return publish(serializeLiveDoc());
        }
        if (document.querySelector("artifact-sync, [artifact-sync]")) throw artifactError("invalid_content", "artifact-sync saves nothing: publish the page instead");
      });
    },
    metadata: function (refs) {
      var list = [].concat(refs == null ? [] : refs).map(String);
      var empty = function () {
        var out = {};
        list.forEach(function (r) { out[r] = freeze({ id: "", title: "", type: null }); });
        return freeze(out);
      };
      if (!list.length) return Promise.resolve(freeze({}));
      return post("meta", { t: C.token, refs: list }, artifactError, "upstream_error").then(function (j) {
        var out = {}, got = (j && j.artifacts) || {};
        list.forEach(function (r) {
          var e = got[r] || {};
          out[r] = freeze({ id: String(e.id || ""), title: String(e.title || ""), type: typeof e.type === "string" ? e.type : null });
        });
        return freeze(out);
      }, empty);
    },
  };
  if (maySearch) {
    artifactNS.search = function (query, opts) {
      var o = opts && typeof opts === "object" ? opts : {};
      var type = o.type === "" || o.type == null ? undefined : o.type;
      var cursor = o.cursor === "" || o.cursor == null ? undefined : o.cursor;
      var fallback = freeze(cursor !== undefined ? { entries: freeze([]), cursor: cursor } : { entries: freeze([]) });
      if (typeof query !== "string" || query.length > 100) return Promise.resolve(freeze({ entries: freeze([]) }));
      if ((type !== undefined && typeof type !== "string") || (cursor !== undefined && typeof cursor !== "string")) return Promise.resolve(freeze({ entries: freeze([]) }));
      var body = { t: C.token, query: query };
      if (type !== undefined) body.type = type;
      if (cursor !== undefined) body.cursor = cursor;
      return post("search", body, artifactError, "upstream_error").then(function (j) {
        var list = Array.isArray(j && j.entries) ? j.entries : [];
        var entries = [];
        for (var i = 0; i < list.length; i++) {
          var e = list[i];
          if (e && typeof e.id === "string" && e.id) entries.push(freeze({ id: e.id, title: typeof e.title === "string" ? e.title : "", type: typeof e.type === "string" && e.type ? e.type : null }));
        }
        var out = { entries: freeze(entries) };
        if (typeof j.cursor === "string" && j.cursor) out.cursor = j.cursor;
        return freeze(out);
      }, function () { return fallback; });
    };
  }
  var artifact = freeze(artifactNS);
  if (served.artifact) {
    // claude.ai's elements for a sync no page here uses take no box
    var css = document.createElement("style");
    css.setAttribute("data-magpie-sync", "1");
    css.textContent = "artifact-sync,artifact-local{display:contents}";
    (document.head || document.documentElement).appendChild(css);
    connect();
  }
  // Real-visit runtime error telemetry (local views only, capped at 10 beacons/session)
  if (!C.shared && C.api && C.token && typeof addEventListener === "function") {
    var telSent = 0;
    var sendTel = function (kind, msg, src, line, col) {
      if (telSent >= 10 || !msg) return;
      telSent++;
      try {
        fetch(C.api + "/telemetry", {
          method: "POST",
          headers: { "Content-Type": "text/plain" },
          body: JSON.stringify({ t: C.token, kind: kind, message: String(msg).slice(0, 1000), source: String(src || "").slice(0, 300), line: line | 0, col: col | 0, version: version | 0 }),
          keepalive: true,
        }).catch(function () {});
      } catch (e) {}
    };
    addEventListener("error", function (ev) {
      sendTel("error", (ev && ev.message) || (ev && ev.error && ev.error.message) || "Script error", ev && ev.filename, ev && ev.lineno, ev && ev.colno);
    });
    addEventListener("unhandledrejection", function (ev) {
      var r = ev && ev.reason;
      sendTel("unhandledrejection", (r && r.message) ? r.message : String(r || "Unhandled rejection"), "", 0, 0);
    });
  }

  // -- assets -------------------------------------------------------------
  // files the page uploads, kept with the artifact and served at
  // /_blob/<id> to every version of it
  function assetsError(code, message) {
    var e = new Error(message || code);
    e.name = "AssetsError";
    // the artifact gone, or the version: the state half of quota_or_state
    e.code = code === "revoked" ? "quota_or_state" : code;
    return e;
  }
  var assets = freeze({
    upload: function (blob, opts) {
      if (!isBlob(blob)) return Promise.reject(assetsError("invalid_request", "upload takes a Blob or a File"));
      if (!blob.size) return Promise.reject(assetsError("invalid_request", "the file is empty"));
      if (opts != null && (typeof opts !== "object" || opts.type !== undefined && typeof opts.type !== "string")) return Promise.reject(assetsError("invalid_request", "options is {type}, a media type"));
      var t = opts && opts.type !== undefined ? opts.type : blob.type;
      if (!t) return Promise.reject(assetsError("invalid_request", "the file has no type: pass {type}, e.g. image/png"));
      var url = C.api + "/upload?t=" + encodeURIComponent(C.token) + "&type=" + encodeURIComponent(t);
      // as text/plain, so it needs no preflight; its real type is in the url
      return fetch(url, { method: "POST", body: blob, headers: { "Content-Type": "text/plain" }, cache: "no-store" })
        .then(function (r) {
          return r.json().catch(function () { return { error: { code: r.status === 413 ? "too_large" : "upstream_error", message: "magpie answered " + r.status } }; });
        }, function (e) {
          throw assetsError("upstream_error", "magpie can't be reached: " + e.message);
        })
        .then(function (j) {
          if (j && j.error) throw assetsError(j.error.code || "upstream_error", j.error.message);
          return freeze({ id: j.id, url: j.url, sizeBytes: j.sizeBytes, contentType: j.contentType });
        });
    },
    list: function () {
      var all = [];
      function page(cursor, depth) {
        var body = { t: C.token, op: "list" };
        if (cursor) body.cursor = cursor;
        return post("assets", body, assetsError, "upstream_error").then(function (j) {
          var items = Array.isArray(j && j.assets) ? j.assets : [];
          for (var i = 0; i < items.length; i++) all.push(items[i]);
          if (typeof j.next === "string" && j.next) {
            if (depth + 1 >= 16) throw assetsError("upstream_error", "asset listing did not terminate");
            return page(j.next, depth + 1);
          }
          return deepFreeze({ assets: all, usage: j.usage });
        });
      }
      return page("", 0);
    },
    delete: function (ref) {
      if (typeof ref !== "string" || !ref) return Promise.reject(assetsError("invalid_request", "delete takes an asset's id or its url"));
      return post("assets", { t: C.token, op: "delete", ref: ref }, assetsError, "upstream_error").then(function (j) {
        return freeze({ deleted: !!j.deleted });
      });
    },
  });

  // a browser signed in to magpie web from another computer: Chrome sends
  // a sandboxed frame's requests without its sign-in, so /_blob/<id> is
  // refused there. Its assets are served at the page's own folder
  // (C.blobs), whose path carries the sign-in: an element showing
  // /_blob/<id>, and a fetch of one, go there instead.
  if (C.blobs && !C.shared) {
    var BLOB = "/_blob/", BLOB_ATTRS = ["src", "href", "poster", "data"];
    var toBlobs = function (v) { return typeof v === "string" && v.lastIndexOf(BLOB, 0) === 0 ? C.blobs + v.slice(BLOB.length) : v; };
    var mendBlobs = function (el) {
      if (!el.getAttribute) return;
      for (var i = 0; i < BLOB_ATTRS.length; i++) {
        var v = el.getAttribute(BLOB_ATTRS[i]), to = toBlobs(v);
        if (v && to !== v) el.setAttribute(BLOB_ATTRS[i], to);
      }
    };
    var mendTree = function (n) {
      if (n.nodeType !== 1) return;
      mendBlobs(n);
      var all = n.querySelectorAll("[src^='/_blob/'],[href^='/_blob/'],[poster^='/_blob/'],[data^='/_blob/']");
      for (var i = 0; i < all.length; i++) mendBlobs(all[i]);
    };
    if (typeof MutationObserver === "function") {
      new MutationObserver(function (ms) {
        for (var i = 0; i < ms.length; i++) {
          if (ms[i].type === "attributes") mendBlobs(ms[i].target);
          else for (var j = 0; j < ms[i].addedNodes.length; j++) mendTree(ms[i].addedNodes[j]);
        }
      }).observe(document, { subtree: true, childList: true, attributes: true, attributeFilter: BLOB_ATTRS });
    }
    if (typeof window.fetch === "function") {
      var fetch0 = window.fetch;
      window.fetch = function (input, init) { return fetch0.call(window, toBlobs(input), init); };
    }
  }

  // -- sample -------------------------------------------------------------
  // the page asking a model: each round goes to <api>/sample and its
  // answer streams back as lines of JSON; a call with tools runs them
  // here, between rounds, and sends their results back
  var sampleLim = { prompt: 262144, images: 8, imageInput: 20000000, imageSide: 10000, imagePixels: 64e6, imageTarget: 1.2e6, imageOut: 5 << 20, tools: 32, rounds: 8, toolResult: 32768, toolTime: 150000, gcMost: 864e5 };
  var sampleTypes = ["image/jpeg", "image/png", "image/webp", "image/gif"];
  var sampleTiers = ["default", "complex", "quick"];
  var sampleImages = !!(C.caps.sample && C.caps.sample.images);
  var sampleWebSearch = (function () {
    var ws = C.caps.sample && C.caps.sample.webSearch;
    if (ws === true) return 5;
    if (ws && typeof ws === "object" && !Array.isArray(ws)) {
      var n = ws.maxSearches === undefined ? 5 : Number(ws.maxSearches);
      if (Math.floor(n) === n && n >= 1 && n <= 20) return n;
    }
    return null;
  })();
  function sampleErr(code, message, text, extra) {
    var e = { code: code, message: message || code };
    if (text) e.text = text;
    if (extra && extra.reason) e.reason = extra.reason;
    return freeze(e);
  }
  function isPlain(v) {
    if (!v || typeof v !== "object") return false;
    var p = Object.getPrototypeOf(v);
    return p === Object.prototype || p === null;
  }
  function sampleTurns(input) {
    var turns = [];
    if (typeof input === "string") {
      if (!input.trim()) throw sampleErr("invalid_request", "the input is empty");
      turns.push({ role: "user", content: input });
    } else if (Array.isArray(input)) {
      if (!input.length) throw sampleErr("invalid_request", "the input has no turns");
      input.forEach(function (t, i) {
        if (!isPlain(t) || (t.role !== "user" && t.role !== "assistant")) throw sampleErr("invalid_request", "turn " + i + " is {role: \"user\" | \"assistant\", content}");
        if (typeof t.content !== "string" || !t.content.trim()) throw sampleErr("invalid_request", "turn " + i + "'s content is a string with text in it");
        var last = turns[turns.length - 1];
        if (last && last.role === t.role) last.content += "\n\n" + t.content;
        else turns.push({ role: t.role, content: t.content });
      });
      if (turns[0].role !== "user" || turns[turns.length - 1].role !== "user") throw sampleErr("invalid_request", "the turns start and end on a user turn");
    } else {
      throw sampleErr("invalid_request", "the input is a string or a list of {role, content} turns");
    }
    var n = 0, enc = new TextEncoder();
    turns.forEach(function (t) { n += enc.encode(t.content).length; });
    if (n > sampleLim.prompt) throw sampleErr("prompt_too_large", "the input is " + Math.ceil(n / 1024) + " KiB; a call takes at most 256 KiB");
    return turns;
  }
  // the options, checked: what the round sends and what the page keeps
  function sampleOpts(o, verbJSON) {
    if (o == null) o = {};
    if (!isPlain(o)) throw sampleErr("invalid_request", "options is an object");
    var out = { body: { json: verbJSON }, tools: null, images: null };
    if (o.onText !== undefined && typeof o.onText !== "function") throw sampleErr("invalid_request", "onText is a function");
    out.onText = o.onText;
    if (o.signal !== undefined && !(typeof AbortSignal === "function" && o.signal instanceof AbortSignal)) throw sampleErr("invalid_request", "signal is an AbortSignal");
    out.signal = o.signal;
    if (o.modelTier !== undefined) {
      if (o.modelTier !== "inherit" && sampleTiers.indexOf(o.modelTier) < 0) throw sampleErr("invalid_request", "modelTier is \"default\", \"complex\" or \"quick\"");
      out.body.modelTier = o.modelTier === "inherit" ? "default" : o.modelTier;
    }
    if (o.model !== undefined) {
      if (typeof o.model !== "string") throw sampleErr("invalid_request", "model is a string");
      out.body.model = o.model;
    }
    if (o.effort !== undefined) {
      if (["low", "medium", "high"].indexOf(o.effort) >= 0) out.body.effort = o.effort;
      else console.warn("claude.use(\"sample\"): effort is low, medium or high; " + JSON.stringify(o.effort) + " is left out");
    }
    if (o.fast !== undefined) {
      if (o.fast === false) out.body.fast = "off";
      else if (o.fast !== "auto") console.warn('claude.use("sample"): fast is "auto" or false; ignored');
    }
    if (o.webSearch !== undefined) {
      if (o.webSearch === true && sampleWebSearch !== null) out.body.webSearch = true;
      else if (o.webSearch) console.warn('claude.use("sample"): webSearch ignored' + (sampleWebSearch !== null ? "" : " (not declared)"));
    }
    if (o.tools !== undefined) {
      if (!Array.isArray(o.tools)) throw sampleErr("invalid_request", "tools is a list");
      if (o.tools.length > sampleLim.tools) throw sampleErr("invalid_request", "a call offers at most " + sampleLim.tools + " tools");
      var names = {};
      out.tools = {};
      out.body.tools = o.tools.map(function (t, i) {
        if (!isPlain(t)) throw sampleErr("invalid_request", "tools[" + i + "] is {name, description, inputSchema?, execute}");
        if (typeof t.name !== "string" || !/^[A-Za-z0-9_-]{1,128}$/.test(t.name) || names[t.name]) throw sampleErr("invalid_request", "tools[" + i + "]'s name is 1-128 of A-Z a-z 0-9 _ -, unique in the list");
        names[t.name] = true;
        if (typeof t.description !== "string" || !t.description.trim() || t.description.length > 1024) throw sampleErr("invalid_request", "tools[" + i + "] (" + t.name + ") needs a description of at most 1 KB");
        if (typeof t.execute !== "function") throw sampleErr("invalid_request", "tools[" + i + "] (" + t.name + ")'s execute is a function");
        var schema;
        if (t.inputSchema !== undefined) {
          var s;
          try { s = JSON.stringify(t.inputSchema); } catch (e) { s = ""; }
          if (!isPlain(t.inputSchema) || t.inputSchema.type !== "object" || !s || s.length > 4096) throw sampleErr("invalid_request", "tools[" + i + "] (" + t.name + ")'s inputSchema is a JSON Schema of type object, at most 4 KB");
          schema = t.inputSchema;
        }
        out.tools[t.name] = t.execute;
        return { name: t.name, description: t.description, inputSchema: schema };
      });
      if (!o.tools.length) { out.tools = null; delete out.body.tools; }
    }
    var cache = o.cache;
    if (cache !== undefined) {
      if (out.tools && cache !== false) throw sampleErr("invalid_request", "a call with tools isn't cached: leave cache out");
      if (cache === false) out.body.cache = { off: true };
      else if (cache === true) out.body.cache = {};
      else if (isPlain(cache)) {
        if (cache.gcTime !== undefined && !(typeof cache.gcTime === "number" && cache.gcTime >= 0)) throw sampleErr("invalid_request", "cache.gcTime is a number of milliseconds");
        if (cache.refresh !== undefined && typeof cache.refresh !== "boolean") throw sampleErr("invalid_request", "cache.refresh is true or false");
        out.body.cache = { gcTime: cache.gcTime === undefined ? 0 : Math.min(Math.round(cache.gcTime), sampleLim.gcMost), refresh: !!cache.refresh };
      } else throw sampleErr("invalid_request", "cache is true, false or {gcTime, refresh}");
    }
    if (out.tools) out.body.cache = { off: true };
    if (o.images !== undefined) {
      if (!Array.isArray(o.images)) throw sampleErr("invalid_request", "images is a list of Blobs");
      if (o.images.length) {
        if (!sampleImages) throw sampleErr("images_unavailable", "the page doesn't declare {sample: {images: true}}");
        if (o.images.length > sampleLim.images) throw sampleErr("image_rejected", "a call carries at most " + sampleLim.images + " images");
        o.images.forEach(function (b, i) {
          if (!isBlob(b)) throw sampleErr("invalid_request", "images[" + i + "] is a Blob");
          if (sampleTypes.indexOf(bare(b.type)) < 0) throw sampleErr("image_rejected", "images[" + i + "] is " + (b.type || "of no type") + "; an image is JPEG, PNG, WebP or GIF");
          if (!b.size || b.size > sampleLim.imageInput) throw sampleErr("image_rejected", "images[" + i + "] is " + (b.size ? "over 20 MB" : "empty"));
        });
        out.images = o.images.slice();
      }
    }
    return out;
  }
  function blobB64(b) {
    return new Promise(function (res, rej) {
      var r = new FileReader();
      r.onload = function () { var s = String(r.result); res(s.slice(s.indexOf(",") + 1)); };
      r.onerror = function () { rej(r.error); };
      r.readAsDataURL(b);
    });
  }
  // an image as a round sends it: read, checked, and downsized to about
  // 1.2 megapixels, turned the way the image says
  function sampleImage(b, i) {
    var t = bare(b.type);
    var fail = function (m) { return sampleErr("image_rejected", "images[" + i + "] " + m); };
    if (typeof createImageBitmap !== "function") return Promise.reject(fail("can't be read in this browser"));
    return createImageBitmap(b, { imageOrientation: "from-image" }).catch(function () { throw fail("isn't an image this browser reads"); }).then(function (bm) {
      var w = bm.width, h = bm.height;
      if (!w || !h) throw fail("is empty");
      if (w > sampleLim.imageSide || h > sampleLim.imageSide || w * h > sampleLim.imagePixels) throw fail("is " + w + "×" + h + "; an image is at most 10,000 px a side and 64 megapixels");
      var k = Math.min(1, Math.sqrt(sampleLim.imageTarget / (w * h)));
      if (k === 1 && b.size <= sampleLim.imageOut && t !== "image/gif") {
        bm.close && bm.close();
        return blobB64(b).then(function (d) { return { type: t, data: d }; });
      }
      var cw = Math.max(1, Math.round(w * k)), ch = Math.max(1, Math.round(h * k));
      var cv = document.createElement("canvas");
      cv.width = cw;
      cv.height = ch;
      cv.getContext("2d").drawImage(bm, 0, 0, cw, ch);
      bm.close && bm.close();
      var out = t === "image/jpeg" ? "image/jpeg" : t === "image/webp" ? "image/webp" : "image/png";
      var enc = function (type, q) { return new Promise(function (res) { cv.toBlob(res, type, q); }); };
      return enc(out, 0.85).then(function (o) {
        if (o && o.type === out && o.size <= sampleLim.imageOut) return o;
        return enc("image/jpeg", 0.85);
      }).then(function (o) {
        if (!o || o.size > sampleLim.imageOut) throw fail("is too large once downsized");
        return blobB64(o).then(function (d) { return { type: bare(o.type), data: d }; });
      });
    });
  }
  // sample.json's reading of a reply: the whole of it, else one fenced
  // block's body, else from the first { or [ to the last } or ]
  function sampleParse(text) {
    var t = text.trim();
    try { return { ok: true, v: JSON.parse(t) }; } catch (e) {}
    var fences = t.match(/```[A-Za-z0-9_-]*\s*\n([\s\S]*?)\n?```/g);
    if (fences && fences.length === 1) {
      var m = /```[A-Za-z0-9_-]*\s*\n([\s\S]*?)\n?```/.exec(fences[0]);
      try { return { ok: true, v: JSON.parse(m[1].trim()) }; } catch (e) {}
    }
    var i = t.search(/[{[]/), j = Math.max(t.lastIndexOf("}"), t.lastIndexOf("]"));
    if (i >= 0 && j > i) {
      try { return { ok: true, v: JSON.parse(t.slice(i, j + 1)) }; } catch (e) {}
    }
    return { ok: false };
  }
  // one round: its text to on(delta) as it comes; resolves its end
  function sampleRound(body, ctl, on) {
    return fetch(C.api + "/sample", { method: "POST", body: JSON.stringify(body), headers: { "Content-Type": "text/plain" }, cache: "no-store", signal: ctl.signal })
      .then(function (r) {
        if (!r.ok || !r.body || !/ndjson/.test(r.headers.get("Content-Type") || "")) {
          return r.json().catch(function () { return { error: { code: r.status === 429 ? "rate_limited" : "upstream_error", message: "magpie answered " + r.status } }; }).then(function (j) {
            var e = (j && j.error) || { code: "upstream_error", message: "magpie answered " + r.status };
            throw sampleErr(e.code || "upstream_error", e.message, "", e);
          });
        }
        var reader = r.body.getReader(), dec = new TextDecoder(), buf = "", end = null;
        function line(l) {
          if (!l.trim()) return;
          var m;
          try { m = JSON.parse(l); } catch (e) { return; }
          if (m.text) on(m.text);
          else if (m.end) end = m.end;
          else if (m.error) throw sampleErr(m.error.code || "upstream_error", m.error.message, "", m.error);
        }
        function pump() {
          return reader.read().then(function (x) {
            if (x.done) {
              buf += dec.decode();
              line(buf);
              if (!end) throw sampleErr("upstream_error", "the answer ended before it finished");
              return end;
            }
            buf += dec.decode(x.value, { stream: true });
            var k;
            while ((k = buf.indexOf("\n")) >= 0) {
              var l = buf.slice(0, k);
              buf = buf.slice(k + 1);
              line(l);
            }
            return pump();
          });
        }
        return pump();
      }, function (e) {
        if (ctl.signal.aborted) throw e;
        throw sampleErr("upstream_error", "magpie can't be reached: " + e.message);
      });
  }
  // a tool's result as the next round reads it
  function toolResult(id, v, err) {
    var s;
    if (err) s = "Error: " + (err && err.message ? err.message : String(err));
    else if (typeof v === "string") s = v;
    else {
      try { s = JSON.stringify(v === undefined ? null : v); } catch (e) { s = "Error: the tool's result isn't JSON: " + e.message; err = true; }
    }
    if (s.length > sampleLim.toolResult) { s = "Error: the tool's result is over 32 KB; return less"; err = true; }
    return { type: "tool_result", tool_use_id: id, content: s, is_error: !!err };
  }
  function runSample(input, o, verbJSON) {
    var turns, opts;
    try {
      turns = sampleTurns(input);
      opts = sampleOpts(o, verbJSON);
    } catch (e) {
      return Promise.reject(e);
    }
    if (opts.signal && opts.signal.aborted) return Promise.reject(sampleErr("cancelled", "the call was cancelled before it started"));
    var ctl = new AbortController(), settled = false, text = "", roundText = "";
    var stop = function () { ctl.abort(); };
    if (opts.signal) opts.signal.addEventListener("abort", stop);
    var said = function (delta) {
      if (settled || !delta) return;
      if (!roundText && text) delta = "\n\n" + delta;
      roundText += delta;
      text += delta;
      if (opts.onText) {
        try { opts.onText({ text: text, delta: delta }); } catch (e) { setTimeout(function () { throw e; }); }
      }
    };
    var finish = function () {
      settled = true;
      if (opts.signal) opts.signal.removeEventListener("abort", stop);
      ctl.abort();
    };
    var cancelled = function () { return sampleErr("cancelled", "the call was cancelled", text); };
    return Promise.resolve().then(function () {
      if (!opts.images) return null;
      return Promise.all(opts.images.map(sampleImage));
    }).then(function (ims) {
      if (ctl.signal.aborted) throw cancelled();
      var msgs = turns.slice(), round = 0;
      function next() {
        var body = Object.assign({ t: C.token, messages: msgs, last: round === sampleLim.rounds - 1 }, opts.body);
        if (ims) body.images = ims;
        roundText = "";
        return sampleRound(body, ctl, said).then(function (end) {
          var uses = (end.content || []).filter(function (b) { return b.type === "tool_use"; });
          if (end.stop !== "tool_use" || !opts.tools || !uses.length || body.last) return end;
          msgs = msgs.concat([{ role: "assistant", content: end.content }]);
          var tc = new AbortController(), timer = setTimeout(function () { tc.abort(); }, sampleLim.toolTime);
          var off = function () { tc.abort(); };
          ctl.signal.addEventListener("abort", off);
          return Promise.all(uses.map(function (u) {
            var fn = opts.tools[u.name];
            if (!fn) return toolResult(u.id, null, new Error("there is no tool named " + u.name));
            return new Promise(function (res) { res(fn(u.input || {}, { signal: tc.signal })); }).then(function (v) { return toolResult(u.id, v); }, function (e) { return toolResult(u.id, null, e || new Error("the tool failed")); });
          })).then(function (results) {
            clearTimeout(timer);
            ctl.signal.removeEventListener("abort", off);
            tc.abort();
            if (ctl.signal.aborted) throw cancelled();
            msgs = msgs.concat([{ role: "user", content: results }]);
            round++;
            return next();
          });
        });
      }
      return next();
    }).then(function (end) {
      var out = text;
      finish();
      if (end.stop === "refusal") throw sampleErr("refused", "the model declined to answer");
      if (!out.trim()) throw sampleErr("empty_completion", "the model's answer was empty");
      var res = { text: out, truncated: !!end.truncated, modelTierApplied: end.tier || "default" };
      if (end.model) res.modelApplied = end.model;
      if (!verbJSON) return freeze(res);
      if (res.truncated) throw sampleErr("invalid_json", "the answer was cut off before its JSON ended", out);
      var p = sampleParse(out);
      if (!p.ok) throw sampleErr("invalid_json", "the answer isn't JSON", out);
      return p.v;
    }, function (e) {
      var was = ctl.signal.aborted && !settled;
      finish();
      if (was || e && e.name === "AbortError") throw cancelled();
      if (e && e.code && !e.text && text) throw sampleErr(e.code, e.message, text, e);
      throw e && e.code ? e : sampleErr("upstream_error", e && e.message ? e.message : String(e), text);
    });
  }
  var sample = function (input, opts) { return runSample(input, opts, false); };
  sample.sample = sample;
  sample.json = function (input, opts) { return runSample(input, opts, true); };
  sample.limits = function () {
    var l = { maxPromptBytes: sampleLim.prompt, tools: freeze({ maxCount: sampleLim.tools }), modelTiers: freeze(sampleTiers.slice()) };
    if (sampleImages) l.images = freeze({ maxCount: sampleLim.images, maxInputBytes: sampleLim.imageInput, mediaTypes: freeze(sampleTypes.slice()) });
    if (sampleWebSearch !== null) l.webSearch = freeze({ maxSearches: sampleWebSearch });
    return Promise.resolve(freeze(l));
  };
  freeze(sample);

  // -- the viewer shell ---------------------------------------------------
  // In a tab, magpie frames the page in its viewer shell (shell.js), which
  // draws the comments over it. The page tells the shell where things
  // are; the shell tells it the comment mode and the threads' anchors.
  // Messages go to magpie's origin alone, and come from the parent at it.
  var SH = "artifact-shell", framed = !C.shared && !!C.origin && window.parent !== window;
  var shellUp = false, shellWait = [], cmode = false, cpins = [], cstyle = null, creq = 0, cwait = {};
  var askers = [], asking = {};
  var pgrant = "prompt", devGrants = {}, devDelegated = {}, pasteWait = {}, pasteReq = 0;
  var uiLastState = {}, uiListeners = new Set();
  function applyGrants(g, delegated) {
    if (g) {
      if (typeof g.dictation === "string") dgrant = g.dictation;
      if (typeof g.files === "string") fgrant = g.files;
      if (typeof g.comments === "string") cgrant = g.comments;
      if (typeof g.paste === "string") pgrant = g.paste;
      if (g.devices && typeof g.devices === "object") {
        DEVICE_CAPS.forEach(function (dc) {
          if (typeof g.devices[dc] === "string") devGrants[dc] = g.devices[dc];
        });
      }
      mGrants(g.mcp);
    }
    if (Array.isArray(delegated)) {
      devDelegated = {};
      delegated.forEach(function (dc) { if (typeof dc === "string") devDelegated[dc] = true; });
    }
  }
  // -- hot reload state & scroll/focus handoff ----------------------------
  var SECRET_TYPES = { password: 1, hidden: 1, file: 1 };
  var SECRET_AUTO = /(^|\s)(cc-|one-time-code|current-password|new-password)/i;
  function isSecretInput(el) {
    if (!el || el.tagName !== "INPUT") return false;
    if (SECRET_TYPES[String(el.type || "").toLowerCase()]) return true;
    var ac = (el.getAttribute("autocomplete") || "") + " " + (el.autocomplete || "");
    if (SECRET_AUTO.test(ac)) return true;
    try { if (el.matches(":autofill") || el.matches(":-webkit-autofill")) return true; } catch (e) {}
    return false;
  }
  function captureScrollFocus() {
    var scroll = { x: window.scrollX || 0, y: window.scrollY || 0 };
    var focus = null;
    try {
      var ae = document.activeElement;
      if (ae && ae.nodeType === 1 && ae !== document.body && ae !== document.documentElement && ae.isConnected && !isSecretInput(ae)) {
        focus = { path: pathOf(ae) };
        if (ae.tagName === "TEXTAREA" || ae.tagName === "INPUT") {
          try {
            if (typeof ae.selectionStart === "number") focus.start = ae.selectionStart;
            if (typeof ae.selectionEnd === "number") focus.end = ae.selectionEnd;
          } catch (e) {}
        }
      }
    } catch (e) {}
    return { scroll: scroll, focus: focus };
  }
  function restoreScrollFocus(scroll, focus) {
    var apply = function () {
      try {
        if (scroll && (scroll.x || scroll.y) && !location.hash) {
          window.scrollTo({ left: Number(scroll.x) || 0, top: Number(scroll.y) || 0, behavior: "instant" });
        }
      } catch (e) {}
      try {
        if (focus && typeof focus.path === "string") {
          var el = find(focus.path);
          if (el && !isSecretInput(el) && typeof el.focus === "function") {
            el.focus({ preventScroll: true });
            if (typeof focus.start === "number" && typeof el.setSelectionRange === "function") {
              try { el.setSelectionRange(focus.start, typeof focus.end === "number" ? focus.end : focus.start); } catch (e) {}
            }
          }
        }
      } catch (e) {}
    };
    if (document.readyState === "loading") {
      document.addEventListener("DOMContentLoaded", function () { apply(); requestAnimationFrame(apply); }, { once: true });
    } else {
      apply();
      requestAnimationFrame(apply);
    }
  }
  var hotData = {}, hotFrom = null, hotGen = 0, hotRestored = false, hotReadyRan = false;
  var hotAC = new AbortController(), hotSnapFn = null, hotReadyFn = null, hotAcceptFn = null;
  var HOT_RESTART = freeze({ restart: true });
  function runHotReady() {
    if (!hotReadyFn || !hotRestored || hotReadyRan) return;
    hotReadyRan = true;
    var fn = hotReadyFn, data = hotData;
    Promise.resolve().then(function () { fn(data); }).catch(function (e) { fail(null, e); });
  }
  function handleHotSnapshot(d) {
    try { hotAC.abort(); } catch (e) {}
    var sf = captureScrollFocus();
    var gen = d.gen | 0;
    var finish = function (handoff, data) {
      toShell({ type: "hot-snapshotted", gen: gen, handoff: handoff, data: data, scroll: sf.scroll, focus: sf.focus });
    };
    if (!hotSnapFn) return finish("empty", {});
    var done = false;
    var ms = typeof d.timeoutMs === "number" && d.timeoutMs >= 0 ? Math.min(d.timeoutMs, 10000) : 800;
    var timer = setTimeout(function () { if (!done) { done = true; finish("snapshot_timeout", {}); } }, ms);
    var ctx = freeze({ handoff: d.handoff !== false, timeoutMs: ms, deadline: freeze({ until: null, now: false }) });
    Promise.resolve().then(function () { return hotSnapFn(ctx); }).then(function (val) {
      if (done) return;
      done = true;
      clearTimeout(timer);
      var str;
      try { str = JSON.stringify(val); } catch (e) { return finish("unclonable", {}); }
      if (typeof str !== "string") return finish("unclonable", {});
      if (new TextEncoder().encode(str).length > 262144) return finish("oversize", {});
      finish("ok", JSON.parse(str));
    }, function () {
      if (done) return;
      done = true;
      clearTimeout(timer);
      finish("snapshot_error", {});
    });
  }
  function handleHotUpdate(d) {
    if (!hotAcceptFn) return toShell({ type: "hot-verdict", id: d.id, verdict: "restart" });
    var chosen = null, closed = false, done = false;
    var pick = function (v) { if (closed || chosen !== null) return false; chosen = v; return true; };
    var u = freeze({
      from: freeze(d.from || { ver: String(version), seq: version }),
      to: freeze(d.to || { ver: String(version), seq: version }),
      changed: Array.isArray(d.changed) ? freeze(d.changed) : null,
      required: d.required || "hot-restart",
      deadline: freeze(d.deadline || { until: null, now: false }),
      adopt: function () { if (pick("adopt") && d.required !== "none") chosen = "restart"; },
      defer: function () { pick("defer"); return HOT_RESTART; },
      restart: function () { pick("restart"); return HOT_RESTART; },
    });
    var send = function (how) {
      if (done) return;
      done = true;
      closed = true;
      clearTimeout(timer);
      var v = how === "threw" || chosen === null || chosen === "restart" ? "restart" : chosen === "adopt" ? "applied" : "deferred";
      toShell({ type: "hot-verdict", id: d.id, verdict: v });
    };
    var timer = setTimeout(function () { send("timeout"); }, typeof d.verdictTimeoutMs === "number" ? d.verdictTimeoutMs : 1500);
    Promise.resolve().then(function () { return hotAcceptFn(u); }).then(function () { send("settled"); }, function () { send("threw"); });
  }
  var hot = freeze({
    get data() { return hotData; },
    get from() { return hotFrom; },
    get gen() { return hotGen; },
    signal: hotAC.signal,
    snapshot: function (fn) { if (typeof fn === "function") hotSnapFn = fn; },
    ready: function (fn) { if (typeof fn === "function" && !hotReadyFn) { hotReadyFn = fn; runHotReady(); } },
    accept: function (fn) { if (typeof fn === "function") hotAcceptFn = fn; },
    restart: function (o) {
      toShell({ type: "hot-restart", note: o && typeof o.note === "string" ? o.note : undefined, required: o && o.required === "hard-reload" ? "hard-reload" : undefined });
    },
  });
  function toShell(m) {
    if (!framed) return;
    m.magpie = SH;
    try { window.parent.postMessage(m, C.origin); } catch (e) {}
  }
  // what comment mode and the pins say goes to whoever shows them: the
  // shell, or a shared copy's link page, which tells the page no comment's
  // words and nobody's name: its scripts could read them.
  function toPins(m) {
    if (linked) toLink(m);
    else toShell(m);
  }
  function setPins(list) {
    cpins = Array.isArray(list) ? list.slice(0, 500) : [];
    stale = true;
    measured = 0;
    if (!ca) place();
  }
  function reveal(path) {
    var el = find(path);
    if (el && el.scrollIntoView) el.scrollIntoView({ block: "center", behavior: "smooth" });
  }
  function pinsFromLink(d) {
    if (d.type === "mode") setCMode(!!d.on);
    else if (d.type === "pins") setPins(d.list);
    else if (d.type === "reveal") reveal(d.path);
  }
  function whenShell() {
    if (shellUp) return Promise.resolve(true);
    if (!framed) return Promise.resolve(false);
    // as long as claude.use waits for a viewer: a busy computer's shell
    // answers late, and a page that stopped waiting would be refused
    return new Promise(function (res) {
      shellWait.push(res);
      setTimeout(function () { res(shellUp); }, 10000);
    });
  }
  // an element's anchor path: from the nearest id, else from body, by
  // each element's place among its kind
  var idRe = /^[A-Za-z][\w-]*$/;
  function pathOf(node) {
    var parts = [];
    for (var e = node; e && e.nodeType === 1; e = e.parentElement) {
      if (e === document.documentElement) break;
      if (e === document.body) { parts.unshift("body"); break; }
      if (e.id && idRe.test(e.id) && document.querySelectorAll("#" + e.id).length === 1) { parts.unshift("#" + e.id); break; }
      var i = 1, s = e;
      while ((s = s.previousElementSibling)) if (s.tagName === e.tagName) i++;
      parts.unshift(e.tagName.toLowerCase() + ":nth-of-type(" + i + ")");
    }
    return parts.join(">") || "body";
  }
  function find(path) {
    try { return path ? document.querySelector(path) : null; } catch (e) { return null; }
  }
  function labelOf(e) {
    var w = e.getAttribute("aria-label") || e.getAttribute("alt") || e.getAttribute("title") || "";
    if (!w) w = (e.innerText || e.textContent || "").replace(/\s+/g, " ").trim();
    if (!w) w = e.tagName.toLowerCase();
    return w.length > 60 ? w.slice(0, 59) + "…" : w;
  }
  function quoteIn(e) {
    var sel = window.getSelection && window.getSelection();
    if (!sel || sel.isCollapsed || !sel.rangeCount) return "";
    var r = sel.getRangeAt(0);
    if (!e.contains(r.commonAncestorContainer) && !r.commonAncestorContainer.contains(e)) return "";
    var q = String(sel).replace(/\s+/g, " ").trim();
    return q.length > 500 ? q.slice(0, 499) + "…" : q;
  }
  function targetOf(e) {
    if (!e || e.nodeType !== 1) e = e && e.parentElement;
    if (!e || e.closest("[data-uncommentable]")) return null;
    return e.closest("[data-comment-target]") || e;
  }
  function anchorAt(e, cx, cy) {
    var r = e.getBoundingClientRect();
    var x = r.width ? (cx - r.left) / r.width : 0.5, y = r.height ? (cy - r.top) / r.height : 0.5;
    return { path: pathOf(e), x: Math.min(1, Math.max(0, x)), y: Math.min(1, Math.max(0, y)) };
  }
  // where each pin goes, in the frame's own coordinates: its point (x, y),
  // and the corner (left, top) of the box it is drawn in, with the corner
  // of the box that points back (tip). The box has its tip at the point
  // where that covers no words, and stands beside the nearest ones else;
  // where the page has no room for it, over as little of them as can be.
  // It is kept as a distance from the point, so scrolling measures nothing;
  // a page that changes is measured again, twice a second at most.
  var PIN = 26, REACH = 120, placing = false, seats = {}, stale = true, measured = 0, again = 0;
  function pointOf(p) {
    var e = find(p.path), r = e && e.getBoundingClientRect();
    return r && (r.width || r.height) ? { x: r.left + p.x * r.width, y: r.top + p.y * r.height, r: r } : null;
  }
  // the words within reach of any of the points, a box for each run of them
  // on a line, about as tall as its letters
  function wordsNear(points) {
    var out = [], left = 20000, range = document.createRange();
    function near(top, bottom) {
      return points.some(function (p) { return p && bottom > p.y - REACH && top < p.y + REACH; });
    }
    function add(r) {
      if (!r.width || !r.height || !near(r.top, r.bottom)) return;
      var o = { l: r.left, r: r.right, t: r.top + r.height * 0.15, b: r.bottom - r.height * 0.15 }, was = out[out.length - 1];
      if (was && Math.abs(was.t - o.t) < 3 && Math.abs(was.b - o.b) < 3 && o.l > was.l && o.l - was.r < 10) was.r = Math.max(was.r, o.r);
      else out.push(o);
    }
    // 1 takes a node, 2 leaves it out with what is in it, 3 goes into it
    var walk = document.createTreeWalker(document.body, 5, { acceptNode: function (n) {
      if (--left < 0) return 2;
      if (n.nodeType === 3) return /\S/.test(n.data) ? 1 : 3;
      if (/^(script|style|template|noscript)$/i.test(n.tagName)) return 2;
      var r = n.getBoundingClientRect();
      if ((r.width || r.height) && !near(r.top, Math.max(r.bottom, r.top + (n.scrollHeight || 0)))) return 2;
      return /^(input|textarea|select)$/i.test(n.tagName) ? 1 : 3;
    } });
    for (var n = walk.nextNode(); n; n = walk.nextNode()) {
      if (n.nodeType === 1) { add(n.getBoundingClientRect()); continue; }
      range.selectNodeContents(n);
      [].forEach.call(range.getClientRects(), add);
    }
    return out;
  }
  function measure(points) {
    var all = document.body && points.some(Boolean) ? wordsNear(points) : [], taken = [];
    var doc = document.documentElement, sx = window.scrollX, sy = window.scrollY;
    var tall = Math.max(doc.scrollHeight, window.innerHeight);
    seats = {};
    cpins.forEach(function (pin, i) {
      var p = points[i];
      if (!p) return;
      // the page's own edges; what is off to its side is not to be found
      var wide = p.x + sx <= doc.clientWidth ? doc.clientWidth : doc.scrollWidth;
      var best = null, words = all.filter(function (o) { return o.b > p.y - REACH - 2 * PIN && o.t < p.y + REACH + 2 * PIN; });
      function over(o, x, y) {
        return Math.max(0, Math.min(o.r, x + PIN) - Math.max(o.l, x)) * Math.max(0, Math.min(o.b, y + PIN) - Math.max(o.t, y));
      }
      function offer(x, y, more) {
        if (x + sx < 0 || x + sx + PIN > wide || y + sy < 0 || y + sy + PIN > tall) return;
        var hid = 0, dx = Math.max(x - p.x, 0, p.x - x - PIN), dy = Math.max(y - p.y, 0, p.y - y - PIN);
        words.forEach(function (o) { hid += over(o, x, y); });
        taken.forEach(function (o) { hid += over(o, x, y); });
        var cost = Math.sqrt(dx * dx + dy * dy) + more + (hid > 4 ? 1e5 + 10 * hid : 0);
        if (!best || cost < best.cost) best = { cost: cost, x: x, y: y };
      }
      [[-4, 4 - PIN], [4 - PIN, 4 - PIN], [-4, -4], [4 - PIN, -4]].forEach(function (d) { offer(p.x + d[0], p.y + d[1], 0); });
      words.forEach(function (o) {
        var mid = (o.t + o.b) / 2;
        if (o.r < p.r.left || o.l > p.r.right || mid < p.r.top || mid > p.r.bottom || Math.abs(mid - p.y) > REACH) return;
        // beside a line rather than over or under it: it is that line's then
        for (var k = 0; k < 3; k++) {
          var by = 3 + k * (PIN + 2);
          offer(k ? o.r + by : Math.min(o.r + by, wide - sx - PIN), mid - PIN / 2, 0);
          offer(k ? o.l - by - PIN : Math.max(o.l - by - PIN, -sx), mid - PIN / 2, 0);
        }
        var x = Math.max(o.l, Math.min(p.x - PIN / 2, o.r - PIN));
        offer(x, o.t - 1 - PIN, 60);
        offer(x, o.b + 1, 60);
      });
      if (!best) best = { x: Math.max(-sx, Math.min(p.x - 4, wide - sx - PIN)), y: Math.max(-sy, p.y + 4 - PIN) };
      taken.push({ l: best.x, r: best.x + PIN, t: best.y, b: best.y + PIN });
      seats[pin.id] = { x: best.x - p.x, y: best.y - p.y, tip: (p.y < best.y + PIN / 2 - 1 ? "t" : "b") + (p.x > best.x + PIN / 2 ? "r" : "l") };
    });
  }
  function place() {
    if (placing) return;
    placing = true;
    requestAnimationFrame(function () {
      placing = false;
      var map = {}, points = cpins.map(pointOf), now = Date.now();
      if (stale && now - measured >= 500) {
        stale = false;
        measured = now;
        measure(points);
      } else if (stale && !again) again = setTimeout(function () { again = 0; place(); }, 500 - (now - measured));
      cpins.forEach(function (p, i) {
        var at = points[i], s = seats[p.id];
        map[p.id] = at && s ? { x: at.x, y: at.y, left: at.x + s.x, top: at.y + s.y, tip: s.tip } : at && { x: at.x, y: at.y };
      });
      toPins({ type: "placed", map: map });
    });
  }
  // the page isn't as it was measured
  function moved() {
    stale = true;
    if (cpins.length) place();
  }
  function setCMode(on, byKey) {
    var changed = cmode !== on;
    cmode = on;
    if (ca) {
      if (cstyle) { cstyle.remove(); cstyle = null; }
      if (changed) {
        try { byKey !== undefined ? ca.mode(on, { byKey: !!byKey }) : ca.mode(on); } catch (e) { fail(null, e); }
      }
      if (on && caPlacedMap) caSendPlaced();
      return;
    }
    if (on && !cstyle) {
      cstyle = document.createElement("style");
      cstyle.textContent = "*{cursor:crosshair!important}[data-uncommentable],[data-uncommentable] *{cursor:default!important}";
      (document.head || document.documentElement).appendChild(cstyle);
    } else if (!on && cstyle) {
      cstyle.remove();
      cstyle = null;
      toPins({ type: "hover", rect: null });
    }
  }
  if (framed) {
    window.addEventListener("message", function (e) {
      var d = e.data;
      if (e.source !== window.parent || e.origin !== C.origin || !d || d.magpie !== SH) return;
      switch (d.type) {
        case "hi":
          applyGrants(d.grants, d.delegated);
          if (typeof d.theme === "string") applyTheme(d.theme);
          shellFollowUI = !!d.followUI;
          shellUp = true;
          shellWait.splice(0).forEach(function (f) { f(true); });
          break;
        case "theme":
          if (typeof d.theme === "string") applyTheme(d.theme);
          break;
        case "find":
          runPageFind(String(d.query || ""), Number(d.dir) || 0);
          break;
        case "find-clear":
          clearPageFind();
          break;
        case "print":
          try { window.print(); } catch (e) {}
          break;
        case "trace-inspect":
          setTraceInspect(!!d.on);
          break;
        case "hot-snapshot":
          handleHotSnapshot(d);
          break;
        case "hot-update":
          handleHotUpdate(d);
          break;
        case "hot-restore":
          hotGen = d.gen | 0;
          hotFrom = d.from && typeof d.from === "object" ? freeze(Object.assign({}, d.from)) : null;
          hotData = d.data && typeof d.data === "object" ? d.data : {};
          hotRestored = true;
          runHotReady();
          restoreScrollFocus(d.scroll, d.focus);
          break;
        case "mode":
          caAreas = !!d.on && !!d.areas;
          setCMode(!!d.on, d.byKey);
          break;
        case "pins":
          setPins(d.list);
          break;
        case "reveal":
          reveal(d.path);
          break;
        case "ca-threads":
          caThreads = Array.isArray(d.threads) ? d.threads : [];
          if (ca && ca.threads) try { ca.threads(caThreads.map(function (x) { return Object.assign({}, x); })); } catch (e) { fail(null, e); }
          break;
        case "ca-composing":
          caComposing = !!d.on;
          if (ca && ca.composing) try { ca.composing(caComposing); } catch (e) { fail(null, e); }
          break;
        case "ca-claude":
          if (ca && ca.claude && d.info) try { ca.claude(d.info); } catch (e) { fail(null, e); }
          break;
        case "ca-reveal":
          if (ca && ca.reveal && typeof d.id === "string") try { ca.reveal(d.id); } catch (e) { fail(null, e); }
          break;
        case "ca-move":
          if (ca && ca.move && typeof d.id === "string") {
            Promise.resolve().then(function () { return ca.move(d.id, { x: Number(d.x) + (window.scrollX || 0), y: Number(d.y) + (window.scrollY || 0) }); }).then(function (r) {
              if (!r || typeof r !== "object" || typeof r.anchor !== "string") return toShell({ type: "ca-moved", n: d.n, id: d.id, refused: true });
              toShell({ type: "ca-moved", n: d.n, id: d.id, anchor: r.anchor, label: r.label, detail: r.detail });
            }, function () { toShell({ type: "ca-moved", n: d.n, id: d.id, refused: true }); });
          } else {
            toShell({ type: "ca-moved", n: d.n, id: d.id, refused: true });
          }
          break;
        case "ca-ui":
          if (cui) {
            cuiState = d.state || { comments: {}, composer: null };
            try { cui.change(cuiSnapshot()); } catch (e) { fail(null, e); }
          }
          break;
        case "ca-ui-done":
          if (cwait[d.req]) cwait[d.req](d);
          break;
        case "composed":
          if (cwait[d.req]) cwait[d.req](d);
          break;
        case "sent":
          if (cwait[d.req]) cwait[d.req](d);
          break;
        case "comment-done":
          if (cwait[d.req]) cwait[d.req](d);
          break;
        case "ask":
          askListeners(d);
          break;
        case "export-request":
          if (typeof d.request === "string" && d.request) exportReqs.add(d.request);
          break;
        case "saved":
          if (swait[d.req]) swait[d.req](d);
          break;
        case "tts-audio":
          if (twait[d.req]) twait[d.req](d);
          break;
        case "tts-stop":
          if (reading) viewerStop();
          break;
        case "tts-sound":
          ttsSoundUpdate(!!d.drawn, !!d.on);
          break;
        case "tts-sound-done":
          if (twait[d.req]) twait[d.req](d);
          break;
        case "dict-state":
          dictState(d);
          break;
        case "dict-partial":
          if (dstate === "listening" || dstate === "finishing") demit("partial", freeze({ text: String(d.text || "") }));
          break;
        case "dict-final":
          dictFinal(String(d.text || ""));
          break;
        case "grants":
          applyGrants(d.grants, d.delegated);
          if (d.req && pwait[d.req]) pwait[d.req]();
          break;
        case "paste-done":
          if (pasteWait[d.req]) pasteWait[d.req](d);
          break;
        case "ui-state":
          ["share", "comment", "people"].forEach(function (k) {
            if (d[k] !== undefined) uiLastState[k] = d[k];
          });
          uiListeners.forEach(function (sub) { sub.notify(); });
          break;
        case "perms-closed":
          if (pwait[d.req]) pwait[d.req]();
          break;
        case "mcp-done":
          if (mwait[d.req]) mwait[d.req](d);
          break;
        case "files-done":
          if (fwait[d.req]) fwait[d.req](d);
          break;
        case "room-can-sent":
        case "room-sent":
          if (rwait[d.req]) rwait[d.req](d);
          break;
        case "room-send-status":
          roomSendStatus(d);
          break;
        case "room-follow":
          if (followCmd) followCmd("follow", d.peer);
          break;
        case "room-follow-stop":
          if (followCmd) followCmd("stop");
          break;
        case "call-done":
          if (callWait[d.req]) callWait[d.req](d);
          break;
        case "call-ev":
          handleCallEvent(d.ev);
          break;
        case "desktop-done":
          if (desktopWait[d.req]) desktopWait[d.req](d);
          break;
        case "desktop-ev":
          handleDesktopEvent(d.ev);
          break;
        case "abort":
          if (asking[d.id]) asking[d.id].abort();
          break;
      }
    });
    // -- in-page find highlight (triggered by shell Find bar) ------------
    var findMarks = [], findIdx = -1, findQuery = "";
    function clearPageFind(notify) {
      findMarks.forEach(function (m) {
        var p = m.parentNode;
        if (!p) return;
        p.replaceChild(document.createTextNode(m.textContent || ""), m);
        p.normalize();
      });
      findMarks = [];
      findIdx = -1;
      findQuery = "";
      if (notify !== false) toShell({ type: "find-result", total: 0, current: 0 });
    }
    function focusFindMark(idx) {
      findMarks.forEach(function (m, i) {
        if (i === idx) {
          m.setAttribute("data-magpie-find-active", "1");
          m.style.background = "#ff9f0a";
          m.style.color = "#000";
        } else {
          m.removeAttribute("data-magpie-find-active");
          m.style.background = "rgba(255,214,10,.55)";
          m.style.color = "inherit";
        }
      });
      if (findMarks[idx] && findMarks[idx].scrollIntoView) {
        try { findMarks[idx].scrollIntoView({ block: "center", behavior: "smooth" }); } catch (e) {}
      }
    }
    function runPageFind(q, dir) {
      q = String(q || "");
      if (!q) { clearPageFind(true); return; }
      var low = q.toLowerCase();
      if (low === findQuery && findMarks.length) {
        if (dir !== 0) {
          findIdx = (findIdx + (dir > 0 ? 1 : -1) + findMarks.length) % findMarks.length;
          focusFindMark(findIdx);
        }
        toShell({ type: "find-result", total: findMarks.length, current: findIdx + 1 });
        return;
      }
      clearPageFind(false);
      findQuery = low;
      if (!document.body || typeof document.createTreeWalker !== "function") {
        toShell({ type: "find-result", total: 0, current: 0 });
        return;
      }
      var skip = { SCRIPT: 1, STYLE: 1, NOSCRIPT: 1, TEXTAREA: 1, INPUT: 1, SELECT: 1 };
      var walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT, {
        acceptNode: function (node) {
          if (!node.nodeValue || !node.parentElement) return NodeFilter.FILTER_REJECT;
          var p = node.parentElement;
          while (p) {
            if (skip[p.tagName] || p.hasAttribute("data-magpie-find")) return NodeFilter.FILTER_REJECT;
            p = p.parentElement;
          }
          return node.nodeValue.toLowerCase().indexOf(low) >= 0 ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP;
        }
      });
      var nodes = [];
      for (var cur = walker.nextNode(); cur && nodes.length < 500; cur = walker.nextNode()) nodes.push(cur);
      nodes.forEach(function (tn) {
        var text = tn.nodeValue || "", lower = text.toLowerCase(), pos = 0;
        var frag = document.createDocumentFragment();
        while (pos < text.length && findMarks.length < 500) {
          var hit = lower.indexOf(low, pos);
          if (hit < 0) break;
          if (hit > pos) frag.appendChild(document.createTextNode(text.slice(pos, hit)));
          var mk = document.createElement("mark");
          mk.setAttribute("data-magpie-find", "1");
          mk.style.cssText = "background:rgba(255,214,10,.55);color:inherit;border-radius:2px;padding:0 1px";
          mk.textContent = text.slice(hit, hit + q.length);
          frag.appendChild(mk);
          findMarks.push(mk);
          pos = hit + q.length;
        }
        if (pos < text.length) frag.appendChild(document.createTextNode(text.slice(pos)));
        if (tn.parentNode) tn.parentNode.replaceChild(frag, tn);
      });
      if (findMarks.length) {
        findIdx = dir < 0 ? findMarks.length - 1 : 0;
        focusFindMark(findIdx);
        toShell({ type: "find-result", total: findMarks.length, current: findIdx + 1 });
      } else {
        toShell({ type: "find-result", total: 0, current: 0 });
      }
    }
  }
  if (framed || linked) {
    // comment mode: a click on the page is a comment there, or drag >=12px for an area box
    var drag = null, suppressClick = false;
    var swallow = function (e) {
      if (!cmode || ca || !e.isTrusted) return;
      e.preventDefault();
      e.stopImmediatePropagation();
    };
    window.addEventListener("pointerdown", function (e) {
      if (!cmode || ca || !e.isTrusted) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      if (e.button === 0) drag = { sx: e.clientX, sy: e.clientY, x: e.clientX, y: e.clientY, moved: false };
    }, true);
    window.addEventListener("pointermove", function (e) {
      if (!cmode || ca || !drag) return;
      drag.x = e.clientX;
      drag.y = e.clientY;
      var dx = drag.x - drag.sx, dy = drag.y - drag.sy;
      if (!drag.moved && Math.hypot(dx, dy) >= 12) {
        drag.moved = true;
        hovered = null;
        toPins({ type: "hover", rect: null });
      }
      if (drag.moved) {
        toPins({ type: "drag-box", rect: { x: Math.min(drag.sx, drag.x), y: Math.min(drag.sy, drag.y), w: Math.abs(dx), h: Math.abs(dy) } });
      }
    }, true);
    window.addEventListener("pointerup", function (e) {
      if (!cmode || ca || !e.isTrusted) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      var d = drag;
      drag = null;
      if (!d || !d.moved) return;
      toPins({ type: "drag-box", rect: null });
      var x = Math.min(d.sx, e.clientX), y = Math.min(d.sy, e.clientY);
      var w = Math.abs(e.clientX - d.sx), h = Math.abs(e.clientY - d.sy);
      var cx = x + w / 2, cy = y + h / 2;
      var tgt = targetOf(document.elementFromPoint(cx, cy) || e.target);
      if (!tgt) return;
      var tr = tgt.getBoundingClientRect();
      var anc = anchorAt(tgt, x, y);
      anc.w = Math.min(1, Math.max(0.01, w / (tr.width || 1)));
      anc.h = Math.min(1, Math.max(0.01, h / (tr.height || 1)));
      suppressClick = true;
      setTimeout(function () { suppressClick = false; }, 100);
      toPins({ type: "compose", anchor: anc, at: { x: x + w, y: y + h }, label: labelOf(tgt), quote: quoteIn(tgt) });
    }, true);
    ["mousedown", "mouseup", "dblclick", "auxclick", "submit"].forEach(function (k) { window.addEventListener(k, swallow, true); });
    window.addEventListener("click", function (e) {
      if (!cmode || ca || !e.isTrusted) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      if (suppressClick) { suppressClick = false; return; }
      var tgt = targetOf(e.target);
      if (!tgt) return;
      toPins({ type: "compose", anchor: anchorAt(tgt, e.clientX, e.clientY), at: { x: e.clientX, y: e.clientY }, label: labelOf(tgt), quote: quoteIn(tgt) });
    }, true);
    var hovered = null;
    window.addEventListener("mousemove", function (e) {
      if (!cmode || ca || (drag && drag.moved)) return;
      var tgt = targetOf(e.target);
      if (tgt === hovered) return;
      hovered = tgt;
      var r = tgt && tgt !== document.body && tgt.getBoundingClientRect();
      toPins({ type: "hover", rect: r ? { x: r.left, y: r.top, w: r.width, h: r.height } : null });
    }, true);
    window.addEventListener("keydown", function (e) {
      if (e.key === "Escape" && (cmode || Object.keys(swait).length || dstate === "starting" || Object.keys(pwait).length || Object.keys(desktopWait).length || Object.keys(mwait).some(function (k) { return mwait[k].asks; }))) toPins({ type: "escape" });
    }, true);
    window.addEventListener("scroll", function () { if (ca && caPlacedMap) caSchedulePlaced(); else if (cpins.length) place(); if (cmode && !ca && hovered) { hovered = null; toPins({ type: "hover", rect: null }); } }, true);
    window.addEventListener("resize", function () { if (ca && caPlacedMap) caSchedulePlaced(); else moved(); });
    window.addEventListener("load", moved, true); // a picture's too
    var hello = function () {
      if (framed) toShell({ type: "hello", follows: follows, devices: declaredDevices, desktop: !!served.desktop });
      if (typeof MutationObserver === "function") {
        new MutationObserver(moved).observe(document.documentElement, { subtree: true, childList: true, attributes: true, characterData: true });
      }
    };
    if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", hello);
    else hello();
  }

  // -- comments -----------------------------------------------------------
  // the page writes threads, as the viewer; the shell shows them, so
  // nothing here reads them back
  function cErr(code, message) {
    var e = new Error(message || code);
    e.name = "CommentsError";
    e.code = code;
    return e;
  }
  var cdecl = C.caps.comments || {}, composerOnly = !!cdecl.composer_only, cgrant = "prompt";
  function ccall(op, body) {
    return post("comments", Object.assign({ t: C.token, op: op, version: version }, body), cErr, "unavailable");
  }
  // a write goes through the shell, which asks the viewer the first time
  // and writes with its own token: the page's writes nothing
  function cwrite(op, body) {
    return shellAsk({ type: "comment", op: op, body: Object.assign({ version: version }, body) }).then(function (d) {
      if (d.error) throw cErr(d.error.code || "unavailable", d.error.message);
      return d.result || {};
    });
  }
  function checkText(s) {
    if (typeof s !== "string" || !s.trim()) return Promise.reject(cErr("invalid", "a comment's text is a non-empty string"));
    if (new TextEncoder().encode(s).length > 4096) return Promise.reject(cErr("invalid", "a comment is at most 4 KiB as UTF-8"));
    if (/[\u0000-\u0008\u000b-\u001f\u007f]/.test(s)) return Promise.reject(cErr("invalid", "a comment has no control characters but newlines and tabs"));
    return null;
  }
  function checkAnchor(a) {
    return a && typeof a === "object" && typeof a.path === "string" && a.path && typeof a.x === "number" && typeof a.y === "number";
  }
  // where a composer the page opens points: like a click, at what the
  // viewer sees. An element (or range) out of view comes into it, and the
  // point is the middle of its visible part (a range's: under it)
  function shown(e, range) {
    var rectOf = function () { return (range || e).getBoundingClientRect(); };
    var r = rectOf();
    if (!(r.bottom > 0 && r.top < innerHeight && r.right > 0 && r.left < innerWidth) && e.scrollIntoView) {
      e.scrollIntoView({ block: "nearest", inline: "nearest" });
      r = rectOf();
    }
    var mid = function (a, b, max) { return (Math.max(a, 0) + Math.min(b, max)) / 2; };
    return { x: mid(r.left, r.right, innerWidth), y: range ? Math.min(Math.max(r.bottom, 0), innerHeight) : mid(r.top, r.bottom, innerHeight) };
  }
  function shellAsk(m) {
    return whenShell().then(function (up) {
      if (!up) throw cErr("unavailable", "comments open in magpie's viewer: open the page in its own tab");
      var req = ++creq;
      return new Promise(function (res) {
        cwait[req] = function (d) { delete cwait[req]; res(d); };
        m.req = req;
        toShell(m);
      });
    });
  }
  function askListeners(d) {
    var ctl = new AbortController(), i = 0, ls = askers.slice();
    asking[d.id] = ctl;
    var req = freeze({ text: String(d.text || ""), anchor: d.anchor == null ? null : String(d.anchor), label: d.label || undefined });
    function next() {
      if (i >= ls.length || ctl.signal.aborted) return Promise.resolve({ handled: false });
      var l = ls[i++];
      return Promise.resolve().then(function () { return l(req, { signal: ctl.signal }); }).then(function (a) {
        return a && a.handled ? a : next();
      }, next);
    }
    next().then(function (a) {
      delete asking[d.id];
      var reply = a && typeof a.reply === "string" ? a.reply.slice(0, 500) : undefined;
      toShell({ type: "answer", id: d.id, handled: !!(a && a.handled), reply: reply });
    });
  }
  var comments = {
    openComposer: function (target) {
      var e = target && (target.element || target.range && target.range.commonAncestorContainer);
      if (e && e.nodeType !== 1) e = e.parentElement;
      if (!e || !e.isConnected) return Promise.reject(cErr("invalid", "openComposer takes {element} or {range} in this document"));
      var tgt = targetOf(e);
      if (!tgt) return Promise.resolve(freeze({ opened: false }));
      var at = shown(e, target.range);
      var quote = target.range ? String(target.range).replace(/\s+/g, " ").trim().slice(0, 500) : "";
      return shellAsk({ type: "compose", anchor: anchorAt(tgt, at.x, at.y), at: at, label: labelOf(tgt), quote: quote }).then(function (d) {
        return freeze({ opened: !!d.opened });
      });
    },
    anchorFor: function (e) {
      if (!e || e.nodeType !== 1 || !e.isConnected) return Promise.reject(cErr("invalid", "anchorFor takes an element in this document"));
      return Promise.resolve(freeze({ path: pathOf(e), x: 0.5, y: 0.5 }));
    },
    onSendToClaude: function (l) {
      if (typeof l !== "function") throw new TypeError("onSendToClaude takes a function");
      askers.push(l);
      return function () { var i = askers.indexOf(l); if (i >= 0) askers.splice(i, 1); };
    },
  };
  if (!composerOnly) {
    comments.create = function (o) {
      var bad = checkText(o && o.text);
      if (bad) return bad;
      if (!checkAnchor(o.anchor)) return Promise.reject(cErr("invalid", "create takes the anchor anchorFor gave"));
      var e = find(o.anchor.path);
      return cwrite("create", { anchor: { path: o.anchor.path, x: o.anchor.x, y: o.anchor.y }, label: e ? labelOf(e) : "", text: o.text }).then(function (j) {
        return freeze({ threadId: j.threadId, commentId: j.commentId });
      });
    };
    comments.reply = function (id, text) {
      var bad = checkText(text);
      if (bad) return bad;
      if (typeof id !== "string" || !id) return Promise.reject(cErr("invalid", "reply takes a threadId"));
      return cwrite("reply", { thread: id, text: text }).then(function (j) { return freeze({ commentId: j.commentId }); });
    };
    // the viewer sends it from the shell's composer, written for them:
    // the page alone sends nothing to the agent
    comments.sendToClaude = function (o) {
      var bad = checkText(o && o.text);
      if (bad) return bad;
      var m = { type: "send", text: o.text };
      if (o.threadId) m.threadId = String(o.threadId);
      else if (checkAnchor(o.anchor)) {
        var e = find(o.anchor.path);
        m.anchor = { path: o.anchor.path, x: o.anchor.x, y: o.anchor.y };
        m.label = e ? labelOf(e) : "";
        if (e) m.at = shown(e);
      } else return Promise.reject(cErr("invalid", "sendToClaude takes {anchor, text} or {threadId, text}"));
      return shellAsk(m).then(function (d) {
        if (d.error) throw cErr(d.error, d.error === "consent_required" ? "the viewer didn't send it" : d.error === "claude_unavailable" ? "no agent can take it; nothing was posted" : "it can't be sent from here");
        return freeze({ threadId: d.threadId, commentId: d.commentId });
      });
    };
    comments.canSendToClaude = function () {
      return ccall("can", {}).then(function (j) { return j.can || "off"; }, function () { return "off"; });
    };
    comments.resolve = function (id, resolved) {
      return cwrite("resolve", { thread: String(id), resolved: !!resolved }).then(function () {});
    };
    comments["delete"] = function (id) {
      return cwrite("delete", { thread: String(id) }).then(function () {});
    };
  }
  var ca = null, caThreads = [], caComposing = false, caAreas = false, caPlacedMap = null, caPlacedRAF = false, caZoom, caFrames = [];
  var cui = null, cuiState = { comments: {}, composer: null }, cuiAt = new Map(), cuiLit = new Set(), cuiCompAt = null;
  function caSendPlaced() {
    if (!ca || !caPlacedMap) return;
    var map = {};
    Object.keys(caPlacedMap).forEach(function (k) {
      var pt = caPlacedMap[k];
      map[k] = pt ? { x: pt.x - (window.scrollX || 0), y: pt.y - (window.scrollY || 0) } : null;
    });
    var msg = { type: "ca-placed", map: map };
    if (caZoom !== undefined && !cui) msg.zoom = caZoom;
    if (caFrames.length && !cui) msg.frames = caFrames.map(function (f) { return Object.assign({}, f, { x: f.x - (window.scrollX || 0), y: f.y - (window.scrollY || 0) }); });
    toShell(msg);
  }
  function caSchedulePlaced() {
    if (caPlacedRAF) return;
    caPlacedRAF = true;
    requestAnimationFrame(function () { caPlacedRAF = false; caSendPlaced(); });
  }
  function caDomAnchor(el, ev) {
    if (!el || el.nodeType !== 1 || !el.isConnected) throw new TypeError("domAnchor takes an Element in the document");
    var p = pathOf(el), r = el.getBoundingClientRect();
    var hasEv = ev && typeof ev === "object" && typeof ev.clientX === "number" && typeof ev.clientY === "number";
    var cx = hasEv ? ev.clientX : (r.left + r.right) / 2;
    var cy = hasEv ? ev.clientY : (r.top + r.bottom) / 2;
    return [p, { x: cx + (window.scrollX || 0), y: cy + (window.scrollY || 0) }];
  }
  function caPointOf(target) {
    if (target && target.nodeType === 1) {
      if (!target.isConnected) return null;
      if (target.closest("[data-uncommentable]")) return { excluded: true };
      var r = target.getBoundingClientRect();
      return { vx: (r.left + r.right) / 2, vy: (r.top + r.bottom) / 2, el: target };
    }
    if (target && typeof target === "object" && typeof target.x === "number" && typeof target.y === "number" && isFinite(target.x) && isFinite(target.y)) {
      return { vx: target.x - (window.scrollX || 0), vy: target.y - (window.scrollY || 0) };
    }
    return null;
  }
  function caValidName(name) {
    return typeof name === "string" && name.length > 0 && new TextEncoder().encode(name).length <= 256 && !/[\u0000-\u001f\u007f\u200b\ufeff]/.test(name);
  }
  function cuiSnapshot() {
    var commentsOut = {};
    var src = (cuiState && cuiState.comments) || {};
    Object.keys(src).forEach(function (id) {
      var item = Object.assign({}, src[id]);
      if (cuiAt.has(id)) item.at = Object.assign({}, cuiAt.get(id));
      if (cuiLit.has(id)) item.hovered = true;
      commentsOut[id] = item;
    });
    var comp = cuiState && cuiState.composer ? Object.assign({}, cuiState.composer) : null;
    if (comp && cuiCompAt && cuiCompAt.anchor === comp.anchor && cuiCompAt.at) comp.at = Object.assign({}, cuiCompAt.at);
    return { comments: commentsOut, composer: comp };
  }
  function cuiSyncPlaced() {
    var map = {};
    cuiAt.forEach(function (pt, id) { map[id] = pt; });
    if (cuiCompAt && cuiCompAt.at) map.composer = cuiCompAt.at;
    caPlacedMap = map;
    caSchedulePlaced();
  }
  if (cdecl.customAnchors) {
    comments.customAnchors = function (handlers) {
      if (!handlers || typeof handlers !== "object" || typeof handlers.mode !== "function" || typeof handlers.threads !== "function" || typeof handlers.reveal !== "function" ||
        (handlers.composing !== undefined && typeof handlers.composing !== "function") ||
        (handlers.drafts !== undefined && typeof handlers.drafts !== "function") ||
        (handlers.claude !== undefined && typeof handlers.claude !== "function") ||
        (handlers.posted !== undefined && typeof handlers.posted !== "function") ||
        (handlers.move !== undefined && typeof handlers.move !== "function") ||
        (handlers.hotkey !== undefined && typeof handlers.hotkey !== "boolean") ||
        (handlers.pinsOutsideMode !== undefined && typeof handlers.pinsOutsideMode !== "boolean")) {
        return Promise.reject(cErr("invalid", "customAnchors takes {mode, threads, reveal} callbacks"));
      }
      if (ca) return Promise.reject(cErr("invalid", "a customAnchors or ui registration is already live - release() it first"));
      var reg = {
        mode: handlers.mode, threads: handlers.threads, reveal: handlers.reveal,
        composing: handlers.composing, drafts: handlers.drafts, claude: handlers.claude,
        posted: handlers.posted, move: handlers.move,
      };
      ca = reg;
      if (cstyle) { cstyle.remove(); cstyle = null; }
      toShell({
        type: "ca-reg", on: true,
        claude: !!reg.claude, drafts: !!reg.drafts, posted: !!reg.posted, move: !!reg.move,
        hotkey: !!handlers.hotkey, pinsOutsideMode: !!handlers.pinsOutsideMode,
      });
      var alive = function () { return ca === reg; };
      Promise.resolve().then(function () {
        if (!alive()) return;
        if (cmode) try { reg.mode(true); } catch (e) { fail(null, e); }
        if (caComposing && reg.composing) try { reg.composing(true); } catch (e) { fail(null, e); }
      });
      var handle = {
        compose: function (anchorName, target, opts) {
          if (!alive()) return Promise.reject(cErr("invalid", "this customAnchors registration was released"));
          if (!caValidName(anchorName)) return Promise.reject(cErr("invalid", "compose takes a non-empty anchor name of at most 256 bytes"));
          var pt = caPointOf(target);
          if (!pt) return Promise.reject(cErr("invalid", "compose takes an Element or a {x, y} point in document CSS px"));
          if (pt.excluded) return Promise.resolve(freeze({ opened: false }));
          var o = opts && typeof opts === "object" ? opts : {};
          var anc = pt.el ? { path: pathOf(pt.el), x: 0.5, y: 0.5, name: anchorName } : { name: anchorName, x: 0.5, y: 0.5 };
          return shellAsk({
            type: "ca-compose", anchor: anc, at: { x: pt.vx, y: pt.vy },
            label: typeof o.label === "string" ? o.label : "",
            detail: typeof o.detail === "string" ? o.detail : "",
            area: !!o.area,
          }).then(function (d) { return freeze({ opened: !!d.opened }); });
        },
        open: function (id, target) {
          if (!alive()) return Promise.reject(cErr("invalid", "this customAnchors registration was released"));
          if (typeof id !== "string" || !id || id.length > 256) return Promise.reject(cErr("invalid", "open takes a thread id"));
          var pt = caPointOf(target);
          if (!pt || pt.excluded) return Promise.reject(cErr("invalid", "open takes an Element or a {x, y} point in document CSS px"));
          toShell({ type: "ca-open", id: id, at: { x: pt.vx, y: pt.vy } });
          return Promise.resolve();
        },
        placed: function (map, opts) {
          if (!alive() || !map || typeof map !== "object") return;
          var next = {};
          Object.keys(map).forEach(function (k) {
            if (!k || k.length > 256) return;
            var pt = map[k];
            if (pt === null && k === "composer") { next[k] = null; return; }
            if (pt && typeof pt === "object" && typeof pt.x === "number" && typeof pt.y === "number" && isFinite(pt.x) && isFinite(pt.y)) {
              next[k] = { x: pt.x, y: pt.y };
            }
          });
          caZoom = opts && typeof opts.zoom === "number" && opts.zoom > 0 ? opts.zoom : undefined;
          caFrames = opts && Array.isArray(opts.frames) ? opts.frames.slice(0, 256) : [];
          caPlacedMap = next;
          caSchedulePlaced();
        },
        domAnchor: caDomAnchor,
        enterMode: function () { if (alive() && !cmode) toShell({ type: "ca-enter" }); },
        exitMode: function () { if (alive() && cmode) toShell({ type: "ca-exit" }); },
        openClaude: function (id) { if (alive() && typeof id === "string" && id && id.length <= 256) toShell({ type: "ca-claude-open", id: id }); },
        stopClaude: function (id, opts) { if (alive() && typeof id === "string" && id && id.length <= 256) toShell({ type: "ca-claude-stop", id: id, keep: !!(opts && opts.keep) }); },
        release: function () {
          if (!alive()) return;
          ca = null; caThreads = []; caPlacedMap = null;
          toShell({ type: "ca-reg", on: false });
        },
        get areas() { return alive() && caAreas; },
      };
      return Promise.resolve(handle);
    };
    comments.ui = function (handlers) {
      if (!handlers || typeof handlers !== "object" || typeof handlers.change !== "function" || (handlers.move !== undefined && typeof handlers.move !== "function")) {
        return Promise.reject(cErr("invalid", "ui takes {change, move?}"));
      }
      if (ca) return Promise.reject(cErr("invalid", "a customAnchors or ui registration is already live - release() it first"));
      var noop = function () {};
      var reg = { mode: noop, threads: noop, reveal: noop, move: handlers.move };
      ca = reg;
      cui = { change: handlers.change };
      cuiState = { comments: {}, composer: null };
      cuiAt = new Map(); cuiLit = new Set(); cuiCompAt = null;
      toShell({ type: "ca-reg", on: true, ui: true, move: !!handlers.move });
      var alive = function () { return ca === reg; };
      return Promise.resolve({
        set: function (patch) {
          if (!alive()) return Promise.reject(cErr("invalid", "this ui registration was released"));
          if (!patch || typeof patch !== "object") return Promise.reject(cErr("invalid", "set takes {comments?, composer?}"));
          var wire = {};
          if (patch.comments && typeof patch.comments === "object") {
            var wc = {};
            Object.keys(patch.comments).forEach(function (id) {
              var it = patch.comments[id];
              if (!it || typeof it !== "object") return;
              if (it.at === null) cuiAt.delete(id);
              else if (it.at && typeof it.at.x === "number" && typeof it.at.y === "number") cuiAt.set(id, { x: it.at.x, y: it.at.y });
              if (typeof it.hovered === "boolean") { if (it.hovered) cuiLit.add(id); else cuiLit.delete(id); }
              if (it.display !== undefined) wc[id] = { display: it.display };
            });
            if (Object.keys(wc).length) wire.comments = wc;
          }
          if (patch.composer === null) {
            wire.composer = null;
            cuiCompAt = null;
          } else if (patch.composer && typeof patch.composer === "object") {
            if (!caValidName(patch.composer.anchor) || typeof patch.composer.sendToClaude !== "boolean") {
              return Promise.reject(cErr("invalid", "composer takes {anchor, sendToClaude, at?, label?, detail?, area?} or null"));
            }
            var pt = patch.composer.at ? { x: patch.composer.at.x, y: patch.composer.at.y } : null;
            cuiCompAt = { anchor: patch.composer.anchor, at: pt };
            wire.composer = {
              anchor: { name: patch.composer.anchor, x: 0.5, y: 0.5 },
              at: pt ? { x: pt.x - (window.scrollX || 0), y: pt.y - (window.scrollY || 0) } : undefined,
              label: patch.composer.label || "", detail: patch.composer.detail || "",
              sendToClaude: patch.composer.sendToClaude,
            };
          }
          cuiSyncPlaced();
          if (!Object.keys(wire).length) return Promise.resolve(cuiSnapshot());
          return shellAsk({ type: "ca-ui-set", patch: wire }).then(function (d) {
            if (d.error) throw cErr(d.error.code || "upstream_error", d.error.message);
            if (d.state) cuiState = d.state;
            return cuiSnapshot();
          });
        },
        focus: function (id, on) {
          if (!alive()) return Promise.reject(cErr("invalid", "this ui registration was released"));
          if (typeof id !== "string" || !id || (on !== "card" && on !== "reply")) return Promise.reject(cErr("invalid", 'focus takes (id, "card" | "reply")'));
          return shellAsk({ type: "ca-ui-set", patch: { focus: { id: id, on: on } } }).then(function (d) { return !!(d && d.landed); });
        },
        domAnchor: caDomAnchor,
        release: function () {
          if (!alive()) return;
          ca = null; cui = null; caPlacedMap = null; cuiAt.clear(); cuiLit.clear(); cuiCompAt = null;
          toShell({ type: "ca-reg", on: false });
        },
      });
    };
  }
  freeze(comments);

  // -- downloads ----------------------------------------------------------
  // the page offers a file; the shell asks the viewer, at magpie's origin,
  // and saves it only when they accept. The page never downloads itself.
  var swait = {}, sreq = 0, exportReqs = new Set();
  function sErr(code, message) {
    var e = new Error(message || code);
    e.name = "DownloadsError";
    e.code = code;
    return e;
  }
  var dTypes = { gif: "image/gif", png: "image/png", jpg: "image/jpeg", jpeg: "image/jpeg", webp: "image/webp", mp4: "video/mp4", webm: "video/webm", mov: "video/quicktime", txt: "text/plain;charset=utf-8", json: "application/json", md: "text/markdown;charset=utf-8",
    docx: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", pptx: "application/vnd.openxmlformats-officedocument.presentationml.presentation", epub: "application/epub+zip", csv: "text/csv;charset=utf-8", ics: "text/calendar;charset=utf-8", ttf: "font/ttf", html: "text/html;charset=utf-8", svg: "image/svg+xml", pdf: "application/pdf",
    xlsx: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", zip: "application/zip", fig: "application/octet-stream" };
  // the name as the viewer is shown it: no invisible characters or path,
  // one space for a run of them, at most 240 bytes of UTF-8
  function cleanName(n) {
    n = n.replace(/[\u0000-\u001f\u007f-\u009f­​-‏‪-‮⁠-⁯﻿]/g, "").replace(/[\/\\:*?"<>|]/g, "_").replace(/\s+/g, " ").trim().replace(/^\.+/, "");
    var enc = new TextEncoder();
    if (enc.encode(n).length > 240) {
      var dot = n.lastIndexOf("."), ext = dot > 0 ? n.slice(dot) : "", base = dot > 0 ? n.slice(0, dot) : n;
      var chars = Array.from(base);
      while (chars.length && enc.encode(chars.join("") + ext).length > 240) chars.pop();
      n = chars.join("").trim() + ext;
    }
    return n;
  }
  var downloads = freeze({
    save: function (o) {
      if (!o || typeof o !== "object") return Promise.reject(sErr("bad_request", "save takes {filename, data}"));
      var reqId;
      if (o.request !== undefined) {
        if (typeof o.request !== "string" || !o.request || o.request.length > 64) return Promise.reject(sErr("bad_request", "request must be a non-empty string of at most 64 characters"));
        if (!exportReqs.has(o.request)) return Promise.reject(sErr("request_unknown", "no export was asked of this page"));
        reqId = o.request;
      }
      if (typeof o.filename !== "string" || o.filename.length > 512) return Promise.reject(sErr("bad_request", "filename is a string of at most 512 characters"));
      var name = cleanName(o.filename), dot = name.lastIndexOf("."), ext = dot > 0 ? name.slice(dot + 1).toLowerCase() : "";
      if (!ext || !dTypes[ext]) return Promise.reject(sErr("rejected_extension", "the extension is one of " + Object.keys(dTypes).join(" ")));
      if (ext === "mov") return Promise.reject(sErr("not_signed", "a mov is saved only with content credentials, which a page's own file has none of: offer mp4 or webm"));
      var d = o.data, blob;
      try {
        if (typeof d === "string") blob = new Blob([d], { type: dTypes[ext] });
        else if (typeof Blob === "function" && d instanceof Blob) blob = d.type === dTypes[ext] ? d : new Blob([d], { type: dTypes[ext] });
        else if (d instanceof ArrayBuffer) blob = new Blob([d.slice(0)], { type: dTypes[ext] });
        else if (ArrayBuffer.isView(d)) blob = new Blob([new Uint8Array(d.buffer, d.byteOffset, d.byteLength).slice()], { type: dTypes[ext] });
      } catch (e) {
        return Promise.reject(sErr("bad_request", "the data can't be read: " + e.message));
      }
      if (!blob || !blob.size) return Promise.reject(sErr("bad_request", "data is a non-empty string, Blob, ArrayBuffer or view"));
      if (blob.size > 64 << 20) return Promise.reject(sErr("too_large", "a file is at most 64 MiB"));
      return whenShell().then(function (up) {
        if (!up) throw sErr("unavailable", "files are saved from magpie's viewer: open the page in its own tab");
        if (reqId) exportReqs.delete(reqId);
        var req = ++sreq;
        return new Promise(function (res, rej) {
          swait[req] = function (a) {
            delete swait[req];
            if (a.status === "saved") res(freeze({ status: "saved" }));
            else rej(sErr(a.error || "declined", a.error === "rate_limited" ? "another file is waiting for the viewer" : "the viewer didn't save it"));
          };
          var msg = { type: "save", req: req, filename: name, size: blob.size, blob: blob };
          if (reqId) msg.request = reqId;
          toShell(msg);
        });
      });
    },
  });

  // -- tts ----------------------------------------------------------------
  // The page's text read aloud: the shell, holding its own token, asks
  // magpie for each line's audio, and it plays here, in the frame the
  // viewer clicked in. The shell draws the Stop; Escape here stops too.
  var VOICES = ["buttery", "airy", "glassy", "rounded"];
  var TTS_LANGS = freeze(["en", "zh", "ja", "ko", "es", "fr", "de", "it", "pt", "ru", "ar", "hi", "nl", "pl", "sv", "tr", "vi", "th", "id", "uk"]);
  var twait = {}, treq = 0, tstate = "idle", reading = null, trate = 1, coolUntil = 0;
  var tl = { state: [], line: [], position: [], sound: [] };
  var soundState = null, soundWatch = null;
  function ttsSoundUpdate(drawn, on) {
    soundState = freeze({ drawn: !!drawn, on: !!on });
    emit("sound", soundState);
  }
  function tErr(code, message, more) {
    var e = new Error(message || code);
    e.name = "TTSError";
    e.code = code;
    if (more) Object.keys(more).forEach(function (k) { e[k] = more[k]; });
    return e;
  }
  function emit(kind, v) {
    tl[kind].slice().forEach(function (f) { try { f(v); } catch (e) { setTimeout(function () { throw e; }); } });
  }
  function on(kind) {
    return function (fn) {
      if (typeof fn !== "function") throw tErr("invalid_argument", "pass a function");
      tl[kind].push(fn);
      return function () { var i = tl[kind].indexOf(fn); if (i >= 0) tl[kind].splice(i, 1); };
    };
  }
  function setState(st, reason) {
    if (st === tstate && !reason) return;
    tstate = st;
    toShell({ type: "tts-state", state: st });
    emit("state", freeze(reason ? { state: st, reason: reason } : { state: st }));
  }
  function clampRate(r, why) {
    if (r === undefined) return undefined;
    if (typeof r !== "number" || !isFinite(r)) throw tErr("invalid_argument", why + " is a number, 1 being normal");
    return Math.min(1.5, Math.max(0.7, r));
  }
  // a call's lines, checked: a string, a line, or up to 100 lines
  function linesOf(what, o) {
    o = o === undefined ? {} : o;
    if (!o || typeof o !== "object") throw tErr("invalid_argument", "options are an object");
    var list = typeof what === "string" || what && !Array.isArray(what) && typeof what === "object" ? [what] : what;
    if (!Array.isArray(list) || !list.length || list.length > 100) throw tErr("invalid_argument", "speak takes text, a line {text}, or 1 to 100 lines");
    return list.map(function (l) {
      if (typeof l === "string") l = { text: l };
      if (!l || typeof l !== "object" || typeof l.text !== "string") throw tErr("invalid_argument", "a line is {text, voice?, rate?, language?, id?}");
      var text = l.text.trim(), n = Array.from(text).length;
      if (!n || n > 2000) throw tErr("invalid_argument", "a line's text is 1 to 2,000 characters");
      var voice = l.voice !== undefined ? l.voice : o.voice !== undefined ? o.voice : "buttery";
      if (VOICES.indexOf(voice) < 0) throw tErr("invalid_argument", "voice is one of " + VOICES.join(", "));
      var lang = l.language !== undefined ? l.language : o.language;
      if (lang !== undefined && (typeof lang !== "string" || !/^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$/.test(lang))) throw tErr("invalid_argument", "language is a tag such as \"en\" or \"pt-BR\"");
      if (l.id !== undefined && (typeof l.id !== "string" || !l.id || l.id.length > 64)) throw tErr("invalid_argument", "a line's id is a string of 1 to 64 characters");
      var rate = clampRate(l.rate !== undefined ? l.rate : o.rate, "rate");
      return { text: text, voice: voice, language: lang, id: l.id, rate: rate };
    });
  }
  // the gesture: once the viewer has clicked or typed in the page; after
  // they stopped a reading, not for a few seconds
  function gestureGate() {
    var ua = navigator.userActivation;
    if (ua && !ua.hasBeenActive) return tErr("no_gesture", "tts speaks once the viewer has clicked or typed in the page");
    var wait = coolUntil - Date.now();
    if (wait > 0) return tErr("no_gesture", "the viewer just stopped the reading", { retryAfterMs: wait });
    return null;
  }
  // the viewer is dictating: nothing speaks over them
  function busyGate() {
    return dstate !== "idle" ? tErr("busy", "the viewer is dictating") : null;
  }
  function fetchLine(r, i) {
    var line = r.lines[i];
    if (!line || line.audio) return line && line.audio;
    var req = ++treq;
    line.audio = new Promise(function (res) {
      twait[req] = function (d) { delete twait[req]; res(d); };
      var msg = { type: "tts-line", req: req, text: line.text, voice: line.voice };
      if (line.language) msg.language = line.language;
      toShell(msg);
    });
    return line.audio;
  }
  // a call's promise: it resolves once its own lines are spoken
  function callOf(r, lines) {
    return new Promise(function (res, rej) {
      var c = { left: lines.length, ms: 0, res: res, rej: rej };
      lines.forEach(function (l) { l.call = c; r.lines.push(l); });
      r.calls.push(c);
    });
  }
  function endReading(r, reason, err) {
    if (reading !== r) return;
    reading = null;
    clearTimeout(r.pauseTimer);
    if (r.el) {
      r.el.pause();
      r.el.removeAttribute("src");
      r.el.load();
    }
    if (r.url) URL.revokeObjectURL(r.url);
    document.removeEventListener("visibilitychange", r.onHide);
    r.calls.forEach(function (c) {
      if (c.left > 0) c.rej(err || tErr("stopped", "the reading ended: " + reason, { reason: reason }));
    });
    setState("idle", reason);
  }
  function viewerStop() {
    coolUntil = Date.now() + 6000;
    endReading(reading, "viewer_stopped");
  }
  var failReasons = { rate_limited: 1, not_granted: 1, unavailable: 1, upstream_error: 1 };
  function playFrom(r, i) {
    if (reading !== r) return;
    if (i >= r.lines.length) return endReading(r, "completed");
    var line = r.lines[i];
    Promise.resolve(fetchLine(r, i)).then(function (d) {
      if (reading !== r) return;
      if (!d || d.error || !(d.blob instanceof Blob)) {
        var code = d && failReasons[d.error] ? d.error : "upstream_error";
        endReading(r, code, tErr(code, (d && d.message) || "the line couldn't be read aloud", d && d.retryAfterMs ? { retryAfterMs: d.retryAfterMs } : null));
        return;
      }
      if (r.url) URL.revokeObjectURL(r.url);
      r.url = URL.createObjectURL(d.blob);
      var a = r.el;
      a.src = r.url;
      a.playbackRate = line.rate || trate;
      a.onended = function () {
        if (reading !== r) return;
        var c = line.call;
        c.ms += Math.round((a.duration || a.currentTime || 0) * 1000);
        if (--c.left === 0) c.res(freeze({ playedMs: c.ms }));
        playFrom(r, i + 1);
      };
      a.ontimeupdate = function () {
        if (reading === r) emit("position", freeze({ ms: Math.round(a.currentTime * 1000), line: i }));
      };
      a.onerror = function () { endReading(r, "upstream_error", tErr("upstream_error", "the audio couldn't be played")); };
      var p = a.play();
      (p && p.then ? p : Promise.resolve()).then(function () {
        if (reading !== r) return;
        if (r.paused) { a.pause(); return; }
        setState("speaking");
        emit("line", freeze(line.id !== undefined ? { line: i, id: line.id } : { line: i }));
        fetchLine(r, i + 1);
      }, function (e) {
        if (reading !== r) return;
        if (e && e.name === "NotAllowedError") endReading(r, "interrupted", tErr("no_gesture", "the browser wants a click in the page before it plays sound"));
        else endReading(r, "interrupted", tErr("upstream_error", "the audio couldn't be played"));
      });
    });
  }
  function startReading(lines) {
    var r = { lines: [], calls: [], el: new Audio(), paused: false };
    r.el.preload = "auto";
    r.onHide = function () { if (document.visibilityState === "hidden") endReading(r, "hidden"); };
    document.addEventListener("visibilitychange", r.onHide);
    reading = r;
    var p = callOf(r, lines);
    setState("starting");
    whenShell().then(function (up) {
      if (reading !== r) return;
      if (!up) return endReading(r, "unavailable", tErr("unavailable", "the page reads aloud in magpie's viewer: open it in its own tab"));
      playFrom(r, 0);
    });
    return p;
  }
  var tts = freeze({
    speak: function (what, o) {
      var lines;
      try { lines = linesOf(what, o); } catch (e) { return Promise.reject(e); }
      var g = busyGate() || gestureGate();
      if (g) return Promise.reject(g);
      if (reading) endReading(reading, "replaced");
      return startReading(lines);
    },
    add: function (what, o) {
      var lines;
      try { lines = linesOf(what, o); } catch (e) { return Promise.reject(e); }
      if (!reading) {
        var g = busyGate() || gestureGate();
        if (g) return Promise.reject(g);
        return startReading(lines);
      }
      return callOf(reading, lines);
    },
    stop: function () {
      if (reading) endReading(reading, "stopped");
      return Promise.resolve();
    },
    pause: function () {
      var r = reading;
      if (!r || r.paused) return Promise.resolve();
      r.paused = true;
      r.el.pause();
      r.pauseTimer = setTimeout(function () { endReading(r, "time_limit"); }, 5 * 60 * 1000);
      setState("paused");
      return Promise.resolve();
    },
    resume: function () {
      var r = reading;
      if (!r || !r.paused) return Promise.resolve();
      r.paused = false;
      clearTimeout(r.pauseTimer);
      if (r.el.src && !r.el.ended) {
        var p = r.el.play();
        if (p && p.catch) p.catch(function () { endReading(r, "interrupted", tErr("no_gesture", "the browser wants a click in the page before it plays sound")); });
      }
      setState(r.el.src ? "speaking" : "starting");
      return Promise.resolve();
    },
    setRate: function (rate) {
      try { trate = clampRate(rate, "rate"); } catch (e) { return Promise.reject(e); }
      if (reading && reading.el) reading.el.playbackRate = trate;
      return Promise.resolve(trate);
    },
    active: function () { return tstate !== "idle"; },
    voices: function () { return Promise.resolve(freeze(VOICES.map(function (v) { return freeze({ id: v, default: v === "buttery" }); }))); },
    languages: function () { return Promise.resolve(TTS_LANGS); },
    soundButton: function (el, opts) {
      if (el !== null && !(el instanceof Element)) return Promise.reject(tErr("invalid_argument", "soundButton() takes an element or null"));
      var tone = opts && typeof opts === "object" ? opts.tone : undefined;
      if (tone !== undefined && tone !== "light" && tone !== "dark") return Promise.reject(tErr("invalid_argument", 'tone must be "light" or "dark"'));
      if (soundWatch !== null) { clearInterval(soundWatch); soundWatch = null; }
      var rectOf = function () {
        var r = el && el.isConnected ? el.getBoundingClientRect() : null;
        return r && r.width > 0 && r.height > 0 ? { x: r.x, y: r.y, w: r.width, h: r.height, tone: tone } : null;
      };
      var last = JSON.stringify(rectOf());
      return whenShell().then(function (up) {
        if (!up) return false;
        var req = ++treq;
        return new Promise(function (res) {
          twait[req] = function (d) {
            delete twait[req];
            var drawn = !!(d && d.drawn);
            if (drawn && el !== null) {
              soundWatch = setInterval(function () {
                var r = rectOf(), cur = JSON.stringify(r);
                if (cur !== last) { last = cur; toShell({ type: "tts-sound-button", rect: r }); }
              }, 100);
            }
            res(drawn);
          };
          toShell({ type: "tts-sound-button", req: req, rect: rectOf() });
        });
      });
    },
    mute: function () {
      if (reading) endReading(reading, "stopped");
      toShell({ type: "tts-mute" });
      ttsSoundUpdate(!!(soundState && soundState.drawn), false);
      return Promise.resolve();
    },
    onSound: function (fn) {
      if (typeof fn !== "function") throw new TypeError("handler must be a function");
      tl.sound.push(fn);
      var alive = true;
      Promise.resolve().then(function () {
        if (alive && soundState !== null) try { fn(soundState); } catch (e) { setTimeout(function () { throw e; }); }
      });
      return function () { alive = false; var i = tl.sound.indexOf(fn); if (i >= 0) tl.sound.splice(i, 1); };
    },
    onState: on("state"),
    onLine: on("line"),
    onPosition: on("position"),
  });
  // an Escape nothing in the page claimed stops the reading
  window.addEventListener("keydown", function (e) {
    if (e.key !== "Escape" || !reading || e.defaultPrevented) return;
    var t = e.target;
    if (t && t.nodeType === 1 && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))) return;
    viewerStop();
  });

  // -- dictation ----------------------------------------------------------
  // The viewer's speech as text: the shell, at magpie's origin, asks the
  // viewer, holds the microphone, shows its own Listening and Stop, and
  // hands this page the words, never the sound. The state is the shell's;
  // this keeps the page's promises and listeners.
  var dstate = "idle", dgrant = "prompt", dstart = null, dnext = null, dstops = [], dlast = "";
  var dl = { state: [], partial: [], final: [] }, pwait = {}, preq = 0;
  var DREASONS = { stopped: 1, viewer_stopped: 1, hidden: 1, time_limit: 1, not_granted: 1, dismissed: 1, unavailable: 1, rate_limited: 1, upstream_error: 1 };
  function dErr(code, message, more) {
    var e = new Error(message || code);
    e.name = "DictationError";
    e.code = code;
    if (more) Object.keys(more).forEach(function (k) { e[k] = more[k]; });
    return e;
  }
  function demit(kind, v) {
    dl[kind].slice().forEach(function (f) { try { f(v); } catch (e) { setTimeout(function () { throw e; }); } });
  }
  function dOn(kind) {
    return function (fn) {
      if (typeof fn !== "function") throw dErr("invalid_argument", "pass a function");
      dl[kind].push(fn);
      var off = function () { var i = dl[kind].indexOf(fn); if (i >= 0) dl[kind].splice(i, 1); };
      // a listener added mid-session hears where it is, once
      if (kind === "state" && dstate !== "idle") {
        var now = dstate;
        setTimeout(function () { if (dl.state.indexOf(fn) >= 0 && dstate === now) fn(freeze({ state: now })); }, 0);
      }
      return off;
    };
  }
  // a settled piece, with the space that joins it to the last one; none
  // between CJK characters or before closing punctuation
  var CJK = /[⺀-鿿가-힯豈-﫿＀-￯　-〿]/;
  function dictFinal(text) {
    if (dstate !== "listening" && dstate !== "finishing") return;
    text = text.trim();
    if (!text) return;
    var a = dlast.slice(-1), b = text.charAt(0);
    if (dlast && !/\s/.test(a) && !CJK.test(a) && !CJK.test(b) && !/^[,.;:!?)\]}%'’"”]/.test(b)) text = " " + text;
    dlast = text;
    demit("partial", freeze({ text: "" }));
    demit("final", freeze({ text: text }));
  }
  function dictState(d) {
    var st = d.state;
    if (st !== "idle" && st !== "starting" && st !== "listening" && st !== "finishing") return;
    if (st !== "idle") {
      if (st === dstate) return;
      dstate = st;
      demit("state", freeze({ state: st }));
      if (st === "listening" && dstart) { var w = dstart; dstart = null; w.res(); }
      return;
    }
    if (dstate === "idle") return;
    var reason = DREASONS[d.reason] ? d.reason : "upstream_error";
    dstate = "idle";
    if (dstart) {
      var s = dstart;
      dstart = null;
      var code = reason === "stopped" || reason === "viewer_stopped" || reason === "hidden" || reason === "time_limit" ? "stopped" : reason;
      s.rej(dErr(code, d.message || "dictation ended: " + reason, { reason: reason }));
    }
    demit("state", freeze({ state: "idle", reason: reason }));
    dstops.splice(0).forEach(function (f) { f(); });
    if (dnext) { var n = dnext; dnext = null; begin(n); }
  }
  function begin(w) {
    if (reading) endReading(reading, "interrupted");
    dstart = w;
    dictState({ state: "starting" });
    whenShell().then(function (up) {
      if (dstart !== w) return;
      if (!up) return dictState({ state: "idle", reason: "unavailable", message: "the page takes dictation in magpie's viewer: open it in its own tab" });
      toShell({ type: "dict-start", language: w.lang });
    });
  }
  var dictation = freeze({
    start: function (o) {
      if (o !== undefined && (!o || typeof o !== "object")) return Promise.reject(dErr("invalid_argument", "options are an object"));
      var lang = o && o.language;
      if (lang !== undefined && (typeof lang !== "string" || !/^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8}){0,4}$/.test(lang))) return Promise.reject(dErr("invalid_argument", "language is a BCP 47 tag such as \"es\" or \"es-MX\""));
      if (dstate === "listening") return Promise.resolve();
      if (dstate === "starting" && dstart) return dstart.p;
      if (dnext) return dnext.p;
      var ua = navigator.userActivation;
      if (ua && !ua.isActive) return Promise.reject(dErr("no_gesture", "call start() from the viewer's click or key press, before anything is awaited"));
      var w = { lang: lang };
      w.p = new Promise(function (res, rej) { w.res = res; w.rej = rej; });
      if (dstate === "finishing") dnext = w;
      else begin(w);
      return w.p;
    },
    stop: function () {
      if (dnext) { var n = dnext; dnext = null; n.rej(dErr("stopped", "stopped before it was listening", { reason: "stopped" })); }
      if (dstate === "idle") return Promise.resolve();
      var p = new Promise(function (res) { dstops.push(res); });
      if (dstate === "starting" && !shellUp) dictState({ state: "idle", reason: "stopped" });
      else toShell({ type: "dict-stop" });
      return p;
    },
    active: function () { return dstate !== "idle"; },
    onPartial: dOn("partial"),
    onFinal: dOn("final"),
    onState: dOn("state"),
  });
  // an Escape nothing in the page claimed stops listening, as the
  // shell's Stop does
  window.addEventListener("keydown", function (e) {
    if (e.key !== "Escape" || (dstate !== "listening" && dstate !== "finishing") || e.defaultPrevented) return;
    var t = e.target;
    if (t && t.nodeType === 1 && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))) return;
    toShell({ type: "dict-stop", viewer: true });
  });

  // -- MCP ----------------------------------------------------------------
  // The tools of the MCP servers in magpie's Library that the page's
  // manifest names. The shell, at magpie's origin, asks the viewer about
  // each server once and makes the calls with its own token; this keeps
  // the page's cache, its watches and their polling.
  var MAN = [].concat(C.caps.mcp && C.caps.mcp.servers || [], C.caps.mcp && C.caps.mcp.artifactServers || []).filter(function (s) { return s && typeof s.server === "string"; });
  var mgrant = {}, mwait = {}, mreq = 0, mnotes = {}, mcache = {}, mflights = {}, mwatches = {}, mwatchN = 0;
  var MDENIALS = { not_in_manifest: 1, needs_reauth: 1, server_not_connected: 1, blocked_by_policy: 1, approval_required: 1 };
  var MREPLY = 130000, MWEEK = 604800000, MGC = 300000, MFLOOR = 30000, MWATCHES = 64, MINPUT = 1 << 20;
  function mErr(code, message, more) {
    var e = new Error(message || code);
    e.name = "McpError";
    e.code = code;
    if (more) ["server", "retryable", "retryAfterMs", "result"].forEach(function (k) { if (more[k] !== undefined) e[k] = more[k]; });
    if (e.retryAfterMs > 60000) e.retryAfterMs = 60000;
    return e;
  }
  function mGrants(g) {
    if (!g || typeof g !== "object" || Array.isArray(g)) return;
    var was = mgrant;
    mgrant = {};
    Object.keys(g).forEach(function (k) { if (g[k] === "granted" || g[k] === "denied") mgrant[k] = g[k]; });
    // a server the viewer stopped allowing answers nothing more from the cache
    Object.keys(was).concat(Object.keys(mgrant)).forEach(function (s) { if (mgrant[s] === "denied" && was[s] !== "denied") mDrop(s); });
  }
  function inManifest(server) {
    for (var i = 0; i < MAN.length; i++) if (MAN[i].server === server) return MAN[i];
    return null;
  }
  // one request to the shell; rejects with the shell's error, cancelled on
  // the signal, upstream_error when the shell stops answering
  function viaMcp(m, signal) {
    return whenShell().then(function (up) {
      if (!up) throw mErr("capability_disabled", "the page calls MCP tools in magpie's viewer: open it in its own tab");
      if (signal && signal.aborted) throw mErr("cancelled", "the call was cancelled", { server: m.server });
      var req = ++mreq;
      return new Promise(function (res, rej) {
        var timer = setTimeout(function () { end(); rej(mErr("upstream_error", "magpie's viewer didn't answer in " + MREPLY / 1000 + "s", { server: m.server })); }, MREPLY);
        var onAbort = function () { end(); toShell({ type: "mcp-cancel", req: req }); rej(mErr("cancelled", "the call was cancelled", { server: m.server })); };
        function end() {
          delete mwait[req];
          clearTimeout(timer);
          if (signal) signal.removeEventListener("abort", onAbort);
        }
        mwait[req] = function (d) {
          end();
          if (d.error) rej(mErr(String(d.error.code || "upstream_error"), String(d.error.message || ""), d.error));
          else res(d.result || {});
        };
        mwait[req].asks = m.op === "call" && m.ask && mgrant[m.server] !== "granted";
        if (signal) signal.addEventListener("abort", onAbort);
        m.type = "mcp";
        m.req = req;
        toShell(m);
      });
    });
  }
  // the input as plain JSON, or the error the call rejects with
  var mcpFileArgsOK = !!(served.assets || served.files);
  function checkFileArg(fv) {
    if (!mcpFileArgsOK) return "capability_disabled";
    if (typeof fv === "string") {
      if (!served.assets) return "capability_disabled";
      return fv.length > 0 && fv.length <= 256 ? "" : "bad_request";
    }
    if (!fv || typeof fv !== "object" || Array.isArray(fv)) return "bad_request";
    var hasAsset = typeof fv.asset === "string" && fv.asset || typeof fv.assetId === "string" && fv.assetId;
    var hasPath = typeof fv.path === "string" && fv.path;
    if (!!hasAsset === !!hasPath) return "bad_request";
    if (hasAsset && !served.assets) return "capability_disabled";
    if (hasPath && !served.files) return "capability_disabled";
    if (fv.encoding !== undefined && fv.encoding !== "utf8" && fv.encoding !== "base64" && fv.encoding !== "dataUrl") return "bad_request";
    return "";
  }
  function plainErr(v, depth) {
    if (depth > 100) return "bad_request";
    if (v === null || typeof v === "string" || typeof v === "boolean") return "";
    if (typeof v === "number") return isFinite(v) ? "" : "bad_request";
    if (typeof v !== "object") return "bad_request";
    var proto = Object.getPrototypeOf(v);
    if (Array.isArray(v)) {
      if (proto !== Array.prototype) return "bad_request";
      for (var i = 0; i < v.length; i++) { var a = plainErr(v[i], depth + 1); if (a) return a; }
      return "";
    }
    if (proto !== Object.prototype && proto !== null) return "bad_request";
    var ks = Object.keys(v);
    if (ks.length === 1 && ks[0] === "$file") return checkFileArg(v.$file);
    for (var j = 0; j < ks.length; j++) {
      if (v[ks[j]] === undefined) continue;
      var b = plainErr(v[ks[j]], depth + 1);
      if (b) return b;
    }
    return "";
  }
  function inputOf(server, input) {
    if (input === undefined || input === null) return { input: undefined, id: "{}" };
    var bad = plainErr(input, 0);
    if (bad === "capability_disabled") return { err: mErr(bad, "file arguments aren't served here: send the bytes inline, as base64", { server: server }) };
    if (bad || typeof input !== "object" || Array.isArray(input)) return { err: mErr("bad_request", "input is a plain JSON object", { server: server }) };
    var s = JSON.stringify(input);
    if (new TextEncoder().encode(s).length > MINPUT) return { err: mErr("bad_request", "input is at most 1 MiB as JSON", { server: server }) };
    return { input: JSON.parse(s), id: canon(input) };
  }
  // order-insensitive JSON: one call however its members are ordered
  function canon(v) {
    if (v === null || typeof v !== "object") return JSON.stringify(v);
    if (Array.isArray(v)) return "[" + v.map(function (x) { return x === undefined ? "null" : canon(x); }).join(",") + "]";
    return "{" + Object.keys(v).filter(function (k) { return v[k] !== undefined; }).sort().map(function (k) { return JSON.stringify(k) + ":" + canon(v[k]); }).join(",") + "}";
  }
  function keyOf(server, tool, id) { return JSON.stringify([server, tool]) + id; }
  function noteOf(server, tool) { return mnotes[JSON.stringify([server, tool])]; }
  function note(server, tools) {
    (tools || []).forEach(function (t) {
      if (t && typeof t.name === "string" && t.annotations && typeof t.annotations === "object") mnotes[JSON.stringify([server, t.name])] = t.annotations;
    });
  }
  // how a call is cached: null for not at all; known: whether the tool's
  // hints are known yet (a call learns them)
  function policy(server, tool, c, watch) {
    if (c === false) return null;
    var n = noteOf(server, tool), ro = n ? n.readOnlyHint : undefined;
    if (ro === false) return null;
    if (c && typeof c === "object") {
      var gc = c.gcTime === undefined ? MGC : Math.min(Number(c.gcTime) || 0, MWEEK);
      if (!(gc > 0)) return null;
      var st = Math.min(Math.max(Number(c.staleTime) || 0, 0), gc);
      return { staleTime: st, gcTime: gc, refresh: !watch && !!c.refresh };
    }
    if (ro === true || watch) return { staleTime: 0, gcTime: MGC };
    return null;
  }
  // a result as the page gets it: its own copy, with payload, and the
  // cache's marker when it came from the cache
  function deliver(raw, cache) {
    var r = JSON.parse(raw);
    if (!r || typeof r !== "object" || Array.isArray(r)) return r;
    if (r.structuredContent !== undefined) r.payload = r.structuredContent;
    else {
      var first = Array.isArray(r.content) ? r.content.filter(function (b) { return b && b.type === "text" && typeof b.text === "string"; })[0] : null;
      if (first) { try { r.payload = JSON.parse(first.text); } catch (e) { r.payload = first.text; } }
    }
    if (cache) r.cache = cache;
    return r;
  }
  function mStore(key, server, tool, raw, p) {
    var was = mcache[key];
    if (was) clearTimeout(was.timer);
    var e = { server: server, tool: tool, raw: raw, at: Date.now(), staleTime: p.staleTime, gcTime: p.gcTime };
    e.timer = setTimeout(function () { if (mcache[key] === e) delete mcache[key]; }, p.gcTime);
    mcache[key] = e;
    feed(key, { type: "data", result: deliver(raw) });
  }
  function mDrop(server, tool, key) {
    Object.keys(mcache).forEach(function (k) {
      var e = mcache[k];
      if (server !== undefined && e.server !== server || tool !== undefined && e.tool !== tool || key !== undefined && k !== key) return;
      clearTimeout(mcache[k].timer);
      delete mcache[k];
    });
  }
  function fresh(key) {
    var e = mcache[key];
    return e && Date.now() - e.at < e.gcTime ? e : null;
  }
  // run a call, kept by the page's cache option (copt) as judged once
  // the tool's hints are known; share: one flight per identity at a time
  function run(server, tool, inp, key, copt, share, ask, signal, watch) {
    var shared = share && !signal;
    if (shared && mflights[key]) return mflights[key];
    var f = viaMcp({ op: "call", server: server, tool: tool, input: inp.input, ask: ask, watch: !!watch }, signal).then(function (j) {
      if (j.annotations) note(server, [{ name: tool, annotations: j.annotations }]);
      var r = j.result;
      if (r && typeof r === "object" && !Array.isArray(r)) delete r.cache;
      var raw = JSON.stringify(r === undefined ? null : r);
      // the hints are known now: a write is never kept
      var q = policy(server, tool, copt, watch);
      if (q) mStore(key, server, tool, raw, q);
      return raw;
    }, function (e) {
      if (MDENIALS[e.code]) mDrop(server);
      throw e;
    });
    if (shared) {
      mflights[key] = f;
      var clear = function () { if (mflights[key] === f) delete mflights[key]; };
      f.then(clear, clear);
    }
    return f;
  }
  function badArgs(server, tool) {
    if (typeof server !== "string" || !server || typeof tool !== "string" || !tool) return mErr("bad_request", "server and tool are strings", { server: typeof server === "string" ? server : undefined });
    return null;
  }
  function callTool(server, tool, input, o) {
    var bad = badArgs(server, tool);
    if (bad) return Promise.reject(bad);
    if (o !== undefined && (o === null || typeof o !== "object")) return Promise.reject(mErr("bad_request", "options are an object", { server: server }));
    o = o || {};
    if (o.cache !== undefined && o.cache !== false && (o.cache === null || typeof o.cache !== "object")) return Promise.reject(mErr("bad_request", "cache is false or an object", { server: server }));
    var signal = o.signal;
    if (signal !== undefined && !(signal && typeof signal.aborted === "boolean" && typeof signal.addEventListener === "function")) return Promise.reject(mErr("bad_request", "signal is an AbortSignal", { server: server }));
    if (signal && signal.aborted) return Promise.reject(mErr("cancelled", "the call was cancelled", { server: server }));
    var inp = inputOf(server, input);
    if (inp.err) return Promise.reject(inp.err);
    var key = keyOf(server, tool, inp.id);
    // p: how it is cached as far as the hints known yet tell
    var p = policy(server, tool, o.cache);
    if (p && !p.refresh) {
      var e = fresh(key);
      if (e && Date.now() - e.at < p.staleTime) return later(function () { return deliver(e.raw, { storedAt: e.at, revalidating: false }); });
    }
    var share = !!p && !p.refresh;
    // a call with a signal joins a flight already up, and leaves it alone
    var f = share && signal && mflights[key] ? race(mflights[key], signal, server) : run(server, tool, inp, key, o.cache, share, true, signal);
    return f.then(function (raw) { return deliver(raw); });
  }
  function race(f, signal, server) {
    return new Promise(function (res, rej) {
      var onAbort = function () { rej(mErr("cancelled", "the call was cancelled", { server: server })); };
      signal.addEventListener("abort", onAbort);
      f.then(function (v) { signal.removeEventListener("abort", onAbort); res(v); }, function (e) { signal.removeEventListener("abort", onAbort); rej(e); });
    });
  }

  // -- watches --
  function feed(key, ev) {
    var w = mwatches[key];
    if (!w) return;
    w.list.slice().forEach(function (x) { if (!x.gone) x.send(ev); });
  }
  function hear(handler) {
    return function (ev) {
      try { handler(ev); } catch (e) { setTimeout(function () { throw e; }); }
    };
  }
  function refetch(key) {
    var w = mwatches[key];
    if (!w || !w.list.length) return;
    var x = w.list[0];
    w.last = Date.now();
    run(x.server, x.tool, x.inp, key, x.copt, true, false, null, true).then(null, function (e) {
      feed(key, { type: "error", error: e });
    });
  }
  function pollTool(key) {
    var w = mwatches[key];
    if (!w) return;
    clearTimeout(w.timer);
    w.timer = null;
    var every = 0;
    w.list.forEach(function (x) { if (x.every && (!every || x.every < every)) every = x.every; });
    w.every = every;
    if (!every || document.hidden) return;
    w.timer = setTimeout(function () { refetch(key); pollTool(key); }, Math.max(every - (Date.now() - (w.last || 0)), 0) || every);
  }
  document.addEventListener("visibilitychange", function () {
    Object.keys(mwatches).forEach(function (key) {
      var w = mwatches[key];
      if (document.hidden) { clearTimeout(w.timer); w.timer = null; return; }
      // back: catch up on what the poll missed
      if (w.every && Date.now() - (w.last || 0) >= w.every) refetch(key);
      pollTool(key);
    });
  });
  function watchTool(server, tool, input, handler, o) {
    if (typeof handler !== "function") throw new TypeError("watchTool's handler is a function");
    var send = hear(handler), gone = false;
    var fail = function (e) { setTimeout(function () { if (!gone) send({ type: "error", error: e }); }, 0); return function () { gone = true; }; };
    var bad = badArgs(server, tool);
    if (bad) return fail(bad);
    if (o !== undefined && (o === null || typeof o !== "object")) return fail(mErr("bad_request", "options are an object", { server: server }));
    o = o || {};
    var n = noteOf(server, tool);
    if (n && n.readOnlyHint === false) return fail(mErr("bad_request", tool + " declares it changes things: watch reads only, and call an action once with callTool", { server: server }));
    var inp = inputOf(server, input);
    if (inp.err) return fail(inp.err);
    if (mwatchN >= MWATCHES) return fail(mErr("bad_request", "a page keeps at most " + MWATCHES + " watches: unsubscribe the ones it no longer shows", { server: server }));
    var key = keyOf(server, tool, inp.id);
    var w = mwatches[key] || (mwatches[key] = { list: [], timer: null, last: 0, every: 0 });
    for (var i = 0; i < w.list.length; i++) if (w.list[i].handler === handler) return fail(mErr("bad_request", "this handler already watches this call", { server: server }));
    var copt = o.cache && typeof o.cache === "object" ? { staleTime: o.cache.staleTime, gcTime: o.cache.gcTime } : undefined;
    var p = policy(server, tool, copt, true) || { staleTime: 0, gcTime: MGC };
    var every = Number(o.refetchInterval) > 0 ? Math.max(Number(o.refetchInterval), MFLOOR) : 0;
    var x = { server: server, tool: tool, inp: inp, copt: copt, handler: handler, every: every, send: function (ev) { if (!x.gone) send(ev); } };
    w.list.push(x);
    mwatchN++;
    setTimeout(function () {
      if (x.gone) return;
      var e = fresh(key), stale = !e || Date.now() - e.at >= p.staleTime;
      if (e) x.send({ type: "data", result: deliver(e.raw, { storedAt: e.at, revalidating: stale }) });
      if (stale) refetch(key);
      pollTool(key);
    }, 0);
    return function () {
      if (x.gone) return;
      x.gone = true;
      mwatchN--;
      w.list.splice(w.list.indexOf(x), 1);
      if (!w.list.length) { clearTimeout(w.timer); if (mwatches[key] === w) delete mwatches[key]; } else pollTool(key);
    };
  }
  function invalidate(server, tool, input) {
    if (server !== undefined && typeof server !== "string" || tool !== undefined && typeof tool !== "string") return Promise.reject(mErr("bad_request", "server and tool are strings"));
    if (tool !== undefined && server === undefined) return Promise.reject(mErr("bad_request", "a tool needs its server"));
    var key;
    if (input !== undefined) {
      if (server === undefined || tool === undefined) return Promise.reject(mErr("bad_request", "an input needs its server and tool"));
      var inp = inputOf(server, input);
      if (inp.err) return Promise.reject(inp.err);
      key = keyOf(server, tool, inp.id);
    }
    mDrop(server, tool, key);
    Object.keys(mwatches).forEach(function (k) {
      var x = mwatches[k].list[0];
      if (x && (server === undefined || x.server === server) && (tool === undefined || x.tool === tool) && (key === undefined || k === key)) refetch(k);
    });
    return later(function () {});
  }
  function listTools(server) {
    if (server !== undefined && typeof server !== "string") return Promise.reject(mErr("bad_request", "server is a string"));
    return viaMcp({ op: "list", server: server }).then(function (j) {
      var out = (Array.isArray(j.servers) ? j.servers : []).map(function (s) {
        var tools = (Array.isArray(s.tools) ? s.tools : []).map(function (t) {
          var x = { name: String(t.name), description: String(t.description || "") };
          if (t.annotations && typeof t.annotations === "object") x.annotations = t.annotations;
          return x;
        });
        note(s.server, tools);
        var st = s.authStatus === "connected" || s.authStatus === "needs_reauth" ? s.authStatus : "unknown";
        return { server: String(s.server), kind: "connector", authStatus: st, tools: tools };
      });
      var res = { servers: out };
      if (server === undefined && j.fileArgs === true) res.fileArgs = true;
      return deepFreeze(res);
    });
  }
  function describeTool(server, tool) {
    var bad = badArgs(server, tool);
    if (bad) return Promise.reject(bad);
    return viaMcp({ op: "describe", server: server, tool: tool }).then(function (j) {
      note(server, [j]);
      return deepFreeze(j);
    });
  }
  var NOT_TOOLS = { then: 1, toJSON: 1 };
  function serverOf(name) {
    if (typeof name !== "string" || !name) return Promise.reject(mErr("bad_request", "name is a string"));
    return listTools(name).then(function (l) {
      var s = l.servers.filter(function (x) { return x.server === name; })[0];
      if (s && s.authStatus === "needs_reauth") throw mErr("needs_reauth", name + " needs signing in again in magpie's Library", { server: name });
      if (!s || !s.tools.length) throw mErr("server_not_connected", "no MCP server named " + name + " can be reached from this page", { server: name });
      var h = Object.create(null);
      s.tools.forEach(function (t) {
        if (NOT_TOOLS[t.name] || t.name in Object.prototype || !/^[A-Za-z0-9_.-]+$/.test(t.name)) return;
        h[t.name] = function (input, o) {
          return callTool(name, t.name, input, o).then(function (r) { return r && r.payload !== undefined ? r.payload : r; });
        };
      });
      return freeze(h);
    });
  }
  function listResources(server) {
    if (typeof server !== "string" || !server) return Promise.reject(mErr("bad_request", "server is a string"));
    return viaMcp({ op: "list_resources", server: server, ask: true }).then(function (j) { return deepFreeze((j && j.result) || {}); });
  }
  function readResource(server, uri) {
    if (typeof server !== "string" || !server || typeof uri !== "string" || !uri) return Promise.reject(mErr("bad_request", "server and uri are strings"));
    return viaMcp({ op: "read_resource", server: server, uri: uri, ask: true }).then(function (j) { return deepFreeze((j && j.result) || {}); });
  }
  function listPrompts(server) {
    if (typeof server !== "string" || !server) return Promise.reject(mErr("bad_request", "server is a string"));
    return viaMcp({ op: "list_prompts", server: server, ask: true }).then(function (j) { return deepFreeze((j && j.result) || {}); });
  }
  function getPrompt(server, name, args) {
    if (typeof server !== "string" || !server || typeof name !== "string" || !name) return Promise.reject(mErr("bad_request", "server and prompt name are strings"));
    return viaMcp({ op: "get_prompt", server: server, prompt: name, input: args || {}, ask: true }).then(function (j) { return deepFreeze((j && j.result) || {}); });
  }
  var mcpObj = {
    callTool: callTool, watchTool: watchTool, invalidate: invalidate,
    listTools: listTools, server: serverOf, describeTool: describeTool,
  };
  Object.defineProperties(mcpObj, {
    listResources: { value: listResources, enumerable: false },
    readResource: { value: readResource, enumerable: false },
    listPrompts: { value: listPrompts, enumerable: false },
    getPrompt: { value: getPrompt, enumerable: false },
  });
  var mcp = freeze(mcpObj);

  // -- files --------------------------------------------------------------
  // The files of the folder the page's version names. The shell, at
  // magpie's origin, asks the viewer once and makes the calls with its own
  // token; magpie checks each path again, inside that folder alone.
  var fgrant = "prompt", fwait = {}, freq = 0;
  var FREAD = 25 << 20, FTEXT = 12 << 10;
  var FCODES = { not_found: 1, not_granted: 1, changed: 1, rate_limited: 1, too_large: 1, declined: 1, bad_request: 1, unavailable: 1, capability_disabled: 1, capability_removed: 1, transform_error: 1 };
  function fErr(code, message, more) {
    var e = new Error(message || code);
    e.name = "FilesError";
    e.code = FCODES[code] ? code : "unavailable";
    if (more && typeof more.retryAfterMs === "number" && more.retryAfterMs > 0) e.retryAfterMs = Math.min(more.retryAfterMs, 60000);
    return e;
  }
  function viaFiles(m) {
    return whenShell().then(function (up) {
      if (!up) throw fErr("capability_disabled", "the page reads files in magpie's viewer: open it in its own tab");
      var req = ++freq;
      return new Promise(function (res, rej) {
        // a download waits for the viewer, a read for its bytes
        var timer = setTimeout(function () { delete fwait[req]; rej(fErr("unavailable", "magpie's viewer didn't answer")); }, m.op === "download" ? 15 * 60000 : 130000);
        fwait[req] = function (d) {
          delete fwait[req];
          clearTimeout(timer);
          if (d.error) rej(fErr(String(d.error.code || "unavailable"), String(d.error.message || ""), d.error));
          else res(d.result || {});
        };
        m.type = "files";
        m.req = req;
        toShell(m);
      });
    });
  }
  function filesPathArg(p, what) {
    if (typeof p !== "string" || p.length > 4096) throw fErr("bad_request", what + " is a path string, as an entry gives it");
    return p;
  }
  function filesNum(v, what, most) {
    if (v === undefined) return undefined;
    if (typeof v !== "number" || !isFinite(v) || v < 0 || Math.floor(v) !== v || v > most) throw fErr("bad_request", what + " is a whole number from 0 to " + most);
    return v;
  }
  function filesList(o) {
    try {
      if (o !== undefined && (o === null || typeof o !== "object")) throw fErr("bad_request", "list takes {path, recursive, cursor}");
      o = o || {};
      var m = { op: "list", path: o.path === undefined ? "" : filesPathArg(o.path, "path"), recursive: !!o.recursive };
      if (o.cursor !== undefined) m.cursor = filesPathArg(o.cursor, "cursor");
    } catch (e) { return Promise.reject(e); }
    return viaFiles(m).then(function (j) {
      var out = { entries: (Array.isArray(j.entries) ? j.entries : []).map(function (e) {
        return freeze({ path: String(e.path), isDirectory: !!e.isDirectory, size: Number(e.size) || 0 });
      }) };
      if (typeof j.cursor === "string" && j.cursor) out.cursor = j.cursor;
      freeze(out.entries);
      return freeze(out);
    });
  }
  function filesRead(path, o) {
    var m;
    try {
      if (o !== undefined && (o === null || typeof o !== "object")) throw fErr("bad_request", "read's options are {offset, length}");
      o = o || {};
      m = { op: "read", path: filesPathArg(path, "path"), offset: filesNum(o.offset, "offset", Number.MAX_SAFE_INTEGER), length: filesNum(o.length, "length", FREAD) };
      if (m.path === "") throw fErr("bad_request", "read takes a file's path");
    } catch (e) { return Promise.reject(e); }
    return viaFiles(m).then(function (j) {
      var b = j.bytes instanceof ArrayBuffer ? new Uint8Array(j.bytes) : new Uint8Array(0);
      return freeze({ bytes: b, size: Number(j.size) || 0, revision: String(j.revision || "") });
    });
  }
  function filesDownload(path) {
    try {
      path = filesPathArg(path, "path");
      if (path === "") throw fErr("bad_request", "download takes a file's path");
    } catch (e) { return Promise.reject(e); }
    return viaFiles({ op: "download", path: path }).then(function () { return freeze({ status: "saved" }); });
  }
  // two tools for sample: Claude lists the folder and reads its text files
  function filesTools() {
    var listTool = {
      name: "list_project_files",
      description: "Lists the files and folders of the project. path is a folder (omit it for the top level); recursive lists everything below it; cursor continues a list that said there is more.",
      inputSchema: { type: "object", properties: { path: { type: "string" }, recursive: { type: "boolean" }, cursor: { type: "string" } } },
      execute: function (input) {
        input = input || {};
        return filesList({ path: typeof input.path === "string" ? input.path : undefined, recursive: !!input.recursive, cursor: typeof input.cursor === "string" && input.cursor ? input.cursor : undefined }).then(function (r) {
          var lines = r.entries.map(function (e) { return e.isDirectory ? e.path + "/" : e.path + " (" + e.size + " bytes)"; });
          if (r.cursor) lines.push("(more: call again with cursor " + JSON.stringify(r.cursor) + ")");
          return lines.join("\n") || "(empty)";
        });
      }
    };
    var readTool = {
      name: "read_project_file",
      description: "Reads a text file of the project, about 12 KB at a time. offset is the byte to start at; the answer says where the next part starts.",
      inputSchema: { type: "object", properties: { path: { type: "string" }, offset: { type: "integer", minimum: 0 } }, required: ["path"] },
      execute: function (input) {
        input = input || {};
        var off = typeof input.offset === "number" && input.offset >= 0 ? Math.floor(input.offset) : 0;
        return filesRead(String(input.path || ""), { offset: off, length: FTEXT }).then(function (r) {
          var b = r.bytes;
          for (var i = 0; i < Math.min(b.length, 8000); i++) if (b[i] === 0) return "(" + input.path + " isn't a text file: " + r.size + " bytes)";
          // end at a whole character
          var end = b.length;
          if (off + end < r.size) {
            var i = end - 1, k = 0;
            while (i >= 0 && k < 3 && (b[i] & 0xc0) === 0x80) { i--; k++; }
            if (i >= 0 && b[i] >= 0xc0 && end - i < (b[i] >= 0xf0 ? 4 : b[i] >= 0xe0 ? 3 : 2)) end = i;
          }
          var text = new TextDecoder().decode(b.subarray(0, end));
          var next = off + end;
          return next < r.size ? text + "\n(" + (r.size - next) + " more bytes: call again with offset " + next + ")" : text;
        });
      }
    };
    return Promise.resolve(freeze([freeze(listTool), freeze(readTool)]));
  }
  var files = freeze({ list: filesList, read: filesRead, download: filesDownload, asSampleTools: filesTools });

  // -- permissions --------------------------------------------------------
  // dictation, paste, declared browser devices, files, comments declared in
  // full (the page writes as the viewer) and each MCP server ("mcp:<server>";
  // "mcp" for all of them) are the viewer's to allow, once for each artifact,
  // in the shell; every other capability is granted with the page
  var netOrigins = (C.caps.network && Array.isArray(C.caps.network.origins))
    ? C.caps.network.origins.filter(function (s) { return typeof s === "string"; })
    : [];
  var cAsks = served.comments && !composerOnly;
  var anyDevice = declaredDevices.length > 0 && framed;
  var asksViewer = served.dictation || served.call || served.mcp || served.files || cAsks || served.paste || anyDevice || (served.network && netOrigins.length > 0) || served.desktop;
  function mState(server) {
    if (!served.mcp || !shellUp) return "unavailable";
    if (server === null) {
      if (!MAN.length) return "unavailable";
      var all = MAN.map(function (m) { return mgrant[m.server] || "prompt"; });
      return all.every(function (g) { return g === "granted"; }) ? "granted" : all.indexOf("prompt") >= 0 ? "prompt" : "denied";
    }
    return inManifest(server) ? mgrant[server] || "prompt" : "unavailable";
  }
  function isDeviceCap(n) { return DEVICE_CAPS.indexOf(n) >= 0; }
  function states(names) {
    var out = {};
    var all = names || Object.keys(C.caps).concat(served.mcp ? MAN.map(function (m) { return "mcp:" + m.server; }) : []);
    all.forEach(function (n) {
      if (n === "mcp" || n.indexOf("mcp:") === 0) out[n] = mState(n === "mcp" ? null : n.slice(4));
      else if (served[n] && (n === "user" || C.caps[n] || (n === "artifact" || n === "self") && publishing)) {
        if (n === "dictation") out[n] = shellUp ? dgrant : "unavailable";
        else if (n === "paste") out[n] = shellUp ? pgrant : "unavailable";
        else if (isDeviceCap(n)) out[n] = shellUp ? (devGrants[n] || "prompt") : "unavailable";
        else if (n === "files") out[n] = shellUp ? fgrant : "unavailable";
        else if (n === "comments" && cAsks) out[n] = shellUp ? cgrant : "unavailable";
        else out[n] = "granted";
      } else if (names) out[n] = "unavailable";
      if (!names && out[n] === "unavailable") delete out[n];
    });
    return freeze(out);
  }
  function viaShell(type, more) {
    var req = ++preq;
    return new Promise(function (res) {
      pwait[req] = function () { delete pwait[req]; res(); };
      toShell(Object.assign({ type: type, req: req }, more || {}));
    });
  }
  var permissions = freeze({
    state: function (name) {
      var one = arguments.length > 0;
      return (asksViewer ? whenShell() : Promise.resolve()).then(function () {
        return one ? states([String(name)])[String(name)] : states(null);
      });
    },
    // one question at a time: dictation, paste, devices, files, comments, then MCP servers
    request: function (names) {
      var list = names ? [].concat(names).map(String) : null;
      return (asksViewer ? whenShell() : Promise.resolve()).then(function () {
        var ask = served.dictation && shellUp && dgrant === "prompt" && (!list || list.indexOf("dictation") >= 0);
        return ask ? viaShell("dict-ask") : null;
      }).then(function () {
        var ask = served.paste && shellUp && pgrant === "prompt" && (!list || list.indexOf("paste") >= 0);
        return ask ? viaShell("paste-ask") : null;
      }).then(function () {
        if (!anyDevice || !shellUp) return null;
        var wantDevs = declaredDevices.filter(function (dc) {
          return (!list || list.indexOf(dc) >= 0) && (devGrants[dc] || "prompt") === "prompt";
        });
        return wantDevs.length ? viaShell("dev-ask", { devices: wantDevs }) : null;
      }).then(function () {
        var ask = served.files && shellUp && fgrant === "prompt" && (!list || list.indexOf("files") >= 0);
        return ask ? viaShell("files-ask") : null;
      }).then(function () {
        var ask = cAsks && shellUp && cgrant === "prompt" && (!list || list.indexOf("comments") >= 0);
        return ask ? viaShell("comments-ask") : null;
      }).then(function () {
        if (!served.mcp || !shellUp) return;
        var want = MAN.filter(function (m) { return !list || list.indexOf("mcp") >= 0 || list.indexOf("mcp:" + m.server) >= 0; }).filter(function (m) { return !mgrant[m.server]; });
        if (want.length) return viaShell("mcp-ask", { servers: want.map(function (m) { return m.server; }) });
      }).then(function () { return states(list); });
    },
    manage: function () {
      if (!asksViewer) return Promise.reject(dbError("unavailable", "this page has nothing for the viewer to allow: what it may do is set when it is published"));
      return whenShell().then(function (up) {
        if (!up) throw dbError("unavailable", "the Permissions panel is in magpie's viewer: open the page in its own tab");
        return viaShell("perms", {
          serves: {
            dictation: !!served.dictation,
            call: !!served.call,
            paste: !!served.paste,
            devices: declaredDevices.slice(),
            mcp: !!served.mcp,
            files: !!served.files,
            comments: !!cAsks,
            network: netOrigins.slice(),
            desktop: !!served.desktop,
          }
        });
      }).then(function () {});
    },
  });

  // -- browser device permission shims (camera/microphone/geolocation/midi/motion/screenshare/speech) --
  (function installDeviceShims() {
    if (!anyDevice || window.__frameDeviceShim) return;
    window.__frameDeviceShim = true;
    var declSet = {};
    declaredDevices.forEach(function (dc) { declSet[dc] = true; });
    function notAllowed() {
      return typeof DOMException === "function"
        ? new DOMException("The viewer has not allowed this artifact to use this device.", "NotAllowedError")
        : Object.assign(new Error("The viewer has not allowed this artifact to use this device."), { name: "NotAllowedError" });
    }
    function gateDevices(need, proceed) {
      return whenShell().then(function (up) {
        if (up && need.every(function (dc) { return !!devDelegated[dc]; })) return proceed();
        return permissions.request(need).then(function (res) {
          var allGranted = need.every(function (dc) { return res && res[dc] === "granted"; });
          if (allGranted && need.every(function (dc) { return !!devDelegated[dc]; })) return proceed();
          if (allGranted) {
            return new Promise(function (_, rej) { setTimeout(function () { rej(notAllowed()); }, 10000); });
          }
          throw notAllowed();
        });
      });
    }
    var md = navigator && navigator.mediaDevices;
    if (md) {
      if (typeof md.getUserMedia === "function" && (declSet.camera || declSet.microphone)) {
        var origGUM = md.getUserMedia.bind(md);
        md.getUserMedia = function (constraints) {
          var need = [];
          if (constraints && constraints.video && declSet.camera) need.push("camera");
          if (constraints && constraints.audio && declSet.microphone) need.push("microphone");
          return need.length ? gateDevices(need, function () { return origGUM(constraints); }) : origGUM(constraints);
        };
      }
      if (typeof md.getDisplayMedia === "function" && declSet.screenshare) {
        var origGDM = md.getDisplayMedia.bind(md);
        md.getDisplayMedia = function (constraints) {
          return gateDevices(["screenshare"], function () { return origGDM(constraints); });
        };
      }
    }
    var geo = navigator && navigator.geolocation;
    if (geo && declSet.geolocation) {
      var origPos = geo.getCurrentPosition && geo.getCurrentPosition.bind(geo);
      var origWatch = geo.watchPosition && geo.watchPosition.bind(geo);
      var geoDenied = function (errCb) {
        if (typeof errCb === "function") errCb({ code: 1, message: "User denied Geolocation", PERMISSION_DENIED: 1, POSITION_UNAVAILABLE: 2, TIMEOUT: 3 });
      };
      geo.getCurrentPosition = function (okCb, errCb, opts) {
        gateDevices(["geolocation"], function () { if (origPos) origPos(okCb, errCb, opts); }).catch(function () { geoDenied(errCb); });
      };
      var watchSeq = 0;
      geo.watchPosition = function (okCb, errCb, opts) {
        var id = ++watchSeq;
        gateDevices(["geolocation"], function () { if (origWatch) origWatch(okCb, errCb, opts); }).catch(function () { geoDenied(errCb); });
        return id;
      };
    }
    if (navigator && typeof navigator.requestMIDIAccess === "function" && declSet.midi) {
      var origMIDI = navigator.requestMIDIAccess.bind(navigator);
      navigator.requestMIDIAccess = function (opts) {
        return gateDevices(["midi"], function () { return origMIDI(opts); });
      };
    }
    if (declSet.speech) {
      ["SpeechRecognition", "webkitSpeechRecognition"].forEach(function (k) {
        var proto = window[k] && window[k].prototype;
        if (proto && typeof proto.start === "function") {
          var origStart = proto.start;
          proto.start = function () {
            var self = this;
            gateDevices(["speech"], function () { return origStart.call(self); }).catch(function () {
              var ev = new Event("error");
              Object.defineProperty(ev, "error", { value: "not-allowed" });
              if (self.dispatchEvent) { self.dispatchEvent(ev); self.dispatchEvent(new Event("end")); }
            });
          };
        }
      });
    }
    if (declSet.motion) {
      var motionEvents = { devicemotion: 1, deviceorientation: 1, deviceorientationabsolute: 1 };
      var motionAsked = false;
      var origAdd = window.addEventListener.bind(window);
      window.addEventListener = function (type, listener, opts) {
        if (motionEvents[type] && !motionAsked && !devDelegated.motion) {
          motionAsked = true;
          gateDevices(["motion"], function () {}).catch(function () {});
        }
        return origAdd(type, listener, opts);
      };
      ["DeviceMotionEvent", "DeviceOrientationEvent"].forEach(function (k) {
        var ctor = window[k];
        if (ctor && typeof ctor.requestPermission === "function") {
          var origPerm = ctor.requestPermission.bind(ctor);
          ctor.requestPermission = function () {
            return gateDevices(["motion"], origPerm).catch(function () { return "denied"; });
          };
        }
      });
    }
  })();

  // -- room ---------------------------------------------------------------
  // Whoever has the page open now (contract 0.2.99's room): one socket
  // for the page, its lobby ("") and the named rooms it joined. On this
  // computer the socket is magpie's (<api>/live, artifacts_room.go), and
  // every peer is the same person in another tab; on a shared copy the
  // link's page holds the socket to usemagpie.ai and relays it, and the
  // room's other messages tell the store which documents changed.
  // Messages are site/live.js's: join, leave, emit, presence from here;
  // hi, joined, peer, gone, msg, changed, error back.
  var ROOM_RE = /^[a-z0-9][a-z0-9_.-]{0,47}$/, TOPIC_RE = /^[a-z][a-z0-9_.-]{0,47}$/;
  var MAX_DATA = 4096, MAX_DEPTH = 8, MAX_ROOMS = 16, NONE = freeze([]);
  var wire = { up: false, started: false, ws: null, wait: 1000 };
  var rooms = new Map(), refN = 0, dead = null, dropTold = false;
  var bucket = { n: 80, at: 0 };
  function roomError(code, message) {
    var e = new Error(message || code);
    e.name = "RoomError";
    e.code = code;
    return e;
  }
  function wsURL() {
    var u = new URL(C.api + "/live", location.href);
    u.protocol = u.protocol === "https:" ? "wss:" : "ws:";
    u.searchParams.set("t", C.token);
    return u.href;
  }
  function wireSend(m) {
    if (!wire.up) return false;
    if (C.shared) {
      return toLink({ type: "live", msg: m });
    }
    try { wire.ws.send(JSON.stringify(m)); } catch (e) { return false; }
    return true;
  }
  function wireStart() {
    if (wire.started) return;
    wire.started = true;
    if (C.shared) {
      // the link's page says {t: "open"} when its socket is up (again)
      sayHello();
      return;
    }
    dial();
  }
  function dial() {
    if (dead) return;
    var ws;
    try { ws = new WebSocket(wsURL()); } catch (e) { return redial(); }
    wire.ws = ws;
    ws.onopen = function () { wire.wait = 1000; heardLive({ t: "open" }); };
    ws.onmessage = function (e) {
      var m;
      try { m = JSON.parse(e.data); } catch (_) { return; }
      if (m && typeof m === "object") heardLive(m);
    };
    ws.onclose = function (e) {
      if (wire.ws !== ws) return;
      wire.ws = null;
      heardLive({ t: "closed" });
      // the artifact is gone, or this page's token isn't its any more
      if (e.code === 4001 || e.code === 4003) return die("revoked", "the page's room is closed");
      redial();
    };
  }
  function redial() {
    setTimeout(dial, wire.wait);
    wire.wait = Math.min(wire.wait * 2, 30000);
  }

  // a value a room carries: JSON's own kinds, at most MAX_DEPTH deep
  function plainObj(v) { return v !== null && typeof v === "object" && Object.getPrototypeOf(v) === Object.prototype; }
  function jsonish(v, d) {
    if (v === null || typeof v === "string" || typeof v === "boolean") return true;
    if (typeof v === "number") return isFinite(v);
    if (d > MAX_DEPTH || typeof v !== "object") return false;
    if (Array.isArray(v)) return v.every(function (x) { return jsonish(x, d + 1); });
    if (!plainObj(v)) return false;
    for (var k in v) if (Object.prototype.hasOwnProperty.call(v, k) && !jsonish(v[k], d + 1)) return false;
    return true;
  }
  function depthOf(v, d) {
    d = d || 0;
    if (d > MAX_DEPTH) return d;
    if (v && typeof v === "object") {
      var m = d + 1;
      for (var k in v) m = Math.max(m, depthOf(v[k], d + 1));
      return m;
    }
    return d;
  }
  function size(v) { return new TextEncoder().encode(JSON.stringify(v)).length; }
  var badKey = { __proto__: 1, constructor: 1, prototype: 1 };
  function budget() {
    var now = Date.now();
    bucket.n = Math.min(80, bucket.n + (now - (bucket.at || now)) / 1000 * 40);
    bucket.at = now;
    if (bucket.n < 1) return false;
    bucket.n -= 1;
    return true;
  }
  function tick(fn) { Promise.resolve().then(fn); }

  function peerOf(p) {
    return freeze({ peer: String(p.peer), by: p.by == null ? null : String(p.by), isMe: !!p.isMe, sameTab: !!p.sameTab, kind: p.kind === "agent" ? "agent" : "viewer", guest: !!p.guest, presence: deepFreeze(plainObj(p.presence) ? p.presence : {}), updatedAt: +p.updatedAt || 0 });
  }
  // one room: the lobby (name "") or a named one
  function Room(name) {
    this.name = name;
    this.state = "idle"; // joining, in, ended, left
    this.ref = 0;
    this.peers = new Map();
    this.snap = NONE;
    this.changed = { joined: new Map(), left: new Map(), updated: new Map() };
    this.flushing = false;
    this.peerFns = new Set();
    this.topicFns = new Map();
    this.connFns = new Set();
    this.followFns = new Set();
    this.lastUp = false;
    this.mine = {};
    this.patch = null;
    this.sendAt = 0;
    this.ended = null;
    this.waiters = [];
  }
  Room.prototype.up = function () { return !dead && wire.up && this.state === "in"; };
  Room.prototype.join = function () {
    if (dead || !wire.up || this.state === "ended" || this.state === "left") return;
    this.ref = ++refN;
    this.state = "joining";
    wireSend({ t: "join", room: this.name, ref: this.ref });
  };
  Room.prototype.mark = function (kind, p) {
    var c = this.changed, id = p.peer;
    if (kind === "joined") {
      if (c.left.has(id)) { c.left.delete(id); c.updated.set(id, p); } else c.joined.set(id, p);
    } else if (kind === "left") {
      if (c.joined.has(id)) c.joined.delete(id); else { c.updated.delete(id); c.left.set(id, p); }
    } else if (c.joined.has(id)) c.joined.set(id, p);
    else c.updated.set(id, p);
    this.dirty();
  };
  Room.prototype.dirty = function () {
    var self = this;
    this.snap = null;
    if (this.flushing) return;
    this.flushing = true;
    var go = function () { self.flush(); };
    if (typeof requestAnimationFrame === "function" && document.visibilityState !== "hidden") requestAnimationFrame(go);
    else setTimeout(go, 50);
  };
  Room.prototype.list = function () {
    if (!this.snap) this.snap = freeze(Array.from(this.peers.values()));
    return this.snap;
  };
  Room.prototype.flush = function () {
    this.flushing = false;
    var c = this.changed;
    if (!c.joined.size && !c.left.size && !c.updated.size) return;
    var change = freeze({ peers: this.list(), joined: freeze(Array.from(c.joined.values())), left: freeze(Array.from(c.left.values())), updated: freeze(Array.from(c.updated.values())) });
    this.changed = { joined: new Map(), left: new Map(), updated: new Map() };
    this.peerFns.forEach(function (l) { if (l.started) l.fn(change); });
  };
  // the room as joined: who is new, gone or changed since what was known
  Room.prototype.reconcile = function (list) {
    var self = this, now = new Map();
    list.forEach(function (raw) { var p = peerOf(raw); now.set(p.peer, p); });
    this.peers.forEach(function (p, id) { if (!now.has(id)) { self.peers.delete(id); self.mark("left", p); } });
    now.forEach(function (p, id) {
      var was = self.peers.get(id);
      if (p.sameTab && Object.keys(self.mine).length) p = self.withMine(p);
      self.peers.set(id, p);
      if (!was) self.mark("joined", p);
      else if (was.updatedAt !== p.updatedAt || JSON.stringify(was.presence) !== JSON.stringify(p.presence)) self.mark("updated", p);
    });
  };
  Room.prototype.withMine = function (p) {
    return freeze(Object.assign({}, p, { presence: deepFreeze(JSON.parse(JSON.stringify(this.mine))), updatedAt: Date.now() }));
  };
  // offline: only this page is left, as far as it knows
  Room.prototype.alone = function () {
    var self = this;
    this.peers.forEach(function (p, id) { if (!p.sameTab) { self.peers.delete(id); self.mark("left", p); } });
  };
  Room.prototype.connection = function () {
    var up = this.up();
    if (up === this.lastUp) return;
    this.lastUp = up;
    this.connFns.forEach(function (l) { if (l.started) l.fn(up); });
  };
  // the room ends: each listener hears why once
  Room.prototype.end = function (code, message) {
    if (this.state === "ended" || this.state === "left") return;
    this.state = "ended";
    this.ended = { code: code, message: message };
    var e = { code: code, message: message };
    [this.peerFns, this.connFns, this.followFns].forEach(function (set) { set.forEach(function (l) { if (l.onError) try { l.onError(e); } catch (x) { fail(null, x); } }); set.clear(); });
    this.topicFns.forEach(function (set) { set.forEach(function (l) { if (l.onError) try { l.onError(e); } catch (x) { fail(null, x); } }); });
    this.topicFns.clear();
    this.alone();
    this.waiters.splice(0).forEach(function (w) { w.no(roomError(code, message)); });
  };
  Room.prototype.refused = function () {
    if (dead) return roomError(dead.code, dead.message);
    if (this.state === "ended") return roomError(this.ended.code, this.ended.message);
    if (this.state === "left") return roomError("invalid_argument", "this page left room " + JSON.stringify(this.name) + ": join it again");
    return null;
  };
  Room.prototype.emit = function (topic, data) {
    var no = this.refused();
    if (no) return Promise.reject(no);
    if (typeof topic !== "string" || !TOPIC_RE.test(topic)) return Promise.reject(roomError("invalid_argument", "a topic is ^[a-z][a-z0-9_.-]{0,47}$"));
    if (data !== undefined && (!jsonish(data, 0) || depthOf(data) > MAX_DEPTH)) return Promise.reject(roomError("invalid_argument", "data is JSON: plain objects, arrays, strings, finite numbers, booleans and null, " + MAX_DEPTH + " deep at most"));
    if (data !== undefined && size(data) > MAX_DATA) return Promise.reject(roomError("invalid_argument", "data is " + MAX_DATA + " bytes of JSON at most"));
    var topics = C.caps.room && plainObj(C.caps.room.topics) ? C.caps.room.topics : {};
    var need = topics[topic] || "admin";
    if (level < (LEVELS[need] != null ? LEVELS[need] : LEVELS.admin)) return Promise.reject(roomError("not_permitted", "only " + need + " and up send on " + topic + ": open it in the declaration, room: {topics: {" + topic + ": \"interact\"}}"));
    // dropped while nobody is reached, never queued
    if (!this.up()) return Promise.resolve();
    if (!budget()) {
      if (!dropTold) {
        dropTold = true;
        fail(null, roomError("rate_limited", "emits past about 40 a second are dropped"));
      }
      return Promise.resolve();
    }
    var m = { t: "emit", room: this.name, topic: topic };
    if (data !== undefined) m.data = data;
    wireSend(m);
    return Promise.resolve();
  };
  Room.prototype.presence = function (patch) {
    var no = this.refused();
    if (no) return Promise.reject(no);
    if (!plainObj(patch)) return Promise.reject(roomError("invalid_argument", "a presence patch is a plain object"));
    var merged = Object.assign({}, this.mine);
    for (var k in patch) {
      if (!Object.prototype.hasOwnProperty.call(patch, k)) continue;
      if (badKey[k] === 1) return Promise.reject(roomError("invalid_argument", k + " can't be a key"));
      var v = patch[k];
      if (v === null) { delete merged[k]; continue; }
      if (!jsonish(v, 1)) return Promise.reject(roomError("invalid_argument", "presence." + k + " isn't JSON: plain objects, arrays, strings, finite numbers, booleans and null"));
      merged[k] = v;
    }
    if (depthOf(merged) > MAX_DEPTH) return Promise.reject(roomError("invalid_argument", "presence nests " + MAX_DEPTH + " deep at most"));
    if (size(merged) > MAX_DATA) return Promise.reject(roomError("invalid_argument", "presence is " + MAX_DATA + " bytes of JSON at most, merged"));
    this.mine = JSON.parse(JSON.stringify(merged));
    var self = this;
    // shown here at once
    this.peers.forEach(function (p, id) {
      if (!p.sameTab) return;
      var q = self.withMine(p);
      self.peers.set(id, q);
      self.mark("updated", q);
    });
    // sent whole, about 30 times a second
    if (!this.patch) {
      var wait = Math.max(0, this.sendAt + 33 - Date.now());
      setTimeout(function () { self.sendPresence(); }, wait);
    }
    this.patch = true;
    return Promise.resolve();
  };
  Room.prototype.sendPresence = function () {
    if (!this.patch) return;
    this.patch = null;
    if (!this.up()) return; // sent again on the next join
    this.sendAt = Date.now();
    var whole = {}, self = this;
    // the room merges: what was set and since removed goes as null
    (this.sent || []).forEach(function (k) { if (!(k in self.mine)) whole[k] = null; });
    Object.assign(whole, this.mine);
    this.sent = Object.keys(this.mine);
    wireSend({ t: "presence", room: this.name, patch: whole });
  };
  Room.prototype.on = function (topic, fn, onError) {
    if (typeof fn !== "function") throw new TypeError("room.on(topic, handler): the handler is a function");
    var l = { fn: fn, onError: typeof onError === "function" ? onError : null, dead: false }, self = this;
    var no = typeof topic !== "string" || !TOPIC_RE.test(topic) ? roomError("invalid_argument", "a topic is ^[a-z][a-z0-9_.-]{0,47}$") : this.refused();
    if (no) {
      tick(function () { if (!l.dead && l.onError) l.onError({ code: no.code, message: no.message }); });
      return function () { l.dead = true; };
    }
    if (!this.topicFns.has(topic)) this.topicFns.set(topic, new Set());
    this.topicFns.get(topic).add(l);
    return function () {
      l.dead = true;
      var set = self.topicFns.get(topic);
      if (set) set.delete(l);
    };
  };
  Room.prototype.onPeers = function (fn, onError) {
    if (typeof fn !== "function") throw new TypeError("onPeers(handler): the handler is a function");
    var l = { fn: fn, onError: typeof onError === "function" ? onError : null, started: false }, self = this;
    var no = this.refused();
    if (no) {
      tick(function () { if (l.onError) l.onError({ code: no.code, message: no.message }); });
      return function () { l.onError = null; };
    }
    this.peerFns.add(l);
    tick(function () {
      if (!self.peerFns.has(l)) return;
      // what is waiting goes to the others first, so this one's first
      // delivery is the room so far and nothing of it comes again
      if (self.flushing) self.flush();
      l.started = true;
      var all = self.list();
      fn(freeze({ peers: all, joined: all, left: NONE, updated: NONE }));
    });
    return function () { self.peerFns.delete(l); };
  };
  Room.prototype.onConnection = function (fn, onError) {
    if (typeof fn !== "function") throw new TypeError("onConnection(handler): the handler is a function");
    var l = { fn: fn, onError: typeof onError === "function" ? onError : null, started: false }, self = this;
    var no = this.refused();
    if (no) {
      tick(function () { if (l.onError) l.onError({ code: no.code, message: no.message }); });
      return function () { l.onError = null; };
    }
    this.connFns.add(l);
    tick(function () {
      if (!self.connFns.has(l)) return;
      l.started = true;
      fn(self.up());
    });
    return function () { self.connFns.delete(l); };
  };
  Room.prototype.onFollow = function (fn, onError) {
    if (typeof fn !== "function") throw new TypeError("room.onFollow requires a handler function");
    var l = { fn: fn, onError: typeof onError === "function" ? onError : null, dead: false }, self = this;
    var no = this.refused();
    if (no) {
      tick(function () { if (!l.dead && l.onError) l.onError({ code: no.code, message: no.message }); });
      return function () { l.dead = true; };
    }
    this.followFns.add(l);
    return function () { l.dead = true; self.followFns.delete(l); };
  };
  Room.prototype.heard = function (m) {
    switch (m.t) {
      case "joined": {
        if (m.ref !== this.ref || this.state !== "joining") return;
        this.state = "in";
        this.reconcile(Array.isArray(m.peers) ? m.peers : []);
        if (Object.keys(this.mine).length) { this.sent = []; this.patch = true; this.sendPresence(); }
        this.waiters.splice(0).forEach(function (w) { w.yes(); });
        break;
      }
      case "peer": {
        if (!m.peer || this.state !== "in") return;
        var p = peerOf(m.peer), was = this.peers.has(p.peer);
        if (p.sameTab && Object.keys(this.mine).length) p = this.withMine(p);
        this.peers.set(p.peer, p);
        this.mark(was ? "updated" : "joined", p);
        break;
      }
      case "gone": {
        var q = this.peers.get(String(m.peer));
        if (!q) return;
        this.peers.delete(q.peer);
        this.mark("left", q);
        break;
      }
      case "msg": {
        var set = this.topicFns.get(m.topic);
        if (!set || !set.size || !m.from) return;
        var f = m.from;
        var msg = freeze({ peer: String(f.peer), by: f.by == null ? null : String(f.by), isMe: !!f.isMe, sameTab: !!f.sameTab, kind: f.kind === "agent" ? "agent" : "viewer", guest: !!f.guest, topic: m.topic, data: m.data === undefined ? undefined : deepFreeze(m.data) });
        Array.from(set).forEach(function (l) { if (!l.dead) try { l.fn(msg); } catch (e) { fail(null, e); } });
        break;
      }
    }
    this.connection();
  };

  // heardLive is each message of the socket, or the relay's
  function heardLive(m) {
    if (m.t === "open") {
      var was = wire.up;
      wire.up = true;
      rooms.forEach(function (r) { r.join(); });
      // a shared copy's writes made while its socket was away
      if (C.shared && !was) heard(null);
      return;
    }
    if (m.t === "closed") {
      if (!wire.up) return;
      wire.up = false;
      rooms.forEach(function (r) {
        if (r.state === "in" || r.state === "joining") r.state = "idle";
        r.alone();
        r.connection();
      });
      return;
    }
    if (m.t === "changed") return heard(Array.isArray(m.paths) ? m.paths.map(String) : null);
    if (m.t === "server" && onSharedServer) return onSharedServer(m);
    if (m.t === "error") {
      var code = String(m.code || "upstream_error"), message = String(m.message || code);
      if (m.ref == null) {
        if (code === "revoked" || code === "not_granted") die(code, message);
        return;
      }
      rooms.forEach(function (r) {
        if (r.ref !== m.ref || r.state !== "joining") return;
        if (r.name === "" && (code === "not_granted" || code === "revoked" || code === "not_permitted")) return die(code === "not_permitted" ? "not_granted" : code, message);
        // a room joined before that can't be joined again ends
        rooms.delete(r.name);
        r.end(code, message);
      });
      return;
    }
    if (typeof m.room !== "string") return;
    var r = rooms.get(m.room);
    if (r) r.heard(m);
  }
  // die: this page load can't be in the room
  function die(code, message) {
    if (dead) return;
    dead = { code: code, message: message };
    rooms.forEach(function (r) { r.end(code, message); r.connection(); });
  }
  function lobby() {
    var r = rooms.get("");
    if (!r) {
      r = new Room("");
      rooms.set("", r);
      wireStart();
      r.join();
    }
    return r;
  }
  function named(r) {
    return freeze({
      name: r.name,
      emit: function (topic, data) { return r.emit(topic, data); },
      on: function (topic, fn, onError) { return r.on(topic, fn, onError); },
      presence: function (patch) { return r.presence(patch); },
      peers: function () { return r.list(); },
      onPeers: function (fn, onError) { return r.onPeers(fn, onError); },
      connected: function () { return r.up(); },
      onConnection: function (fn, onError) { return r.onConnection(fn, onError); },
      leave: function () {
        if (r.state === "left") return Promise.resolve();
        var was = r.state;
        r.state = "left";
        r.peerFns.clear();
        r.connFns.clear();
        r.topicFns.clear();
        if (rooms.get(r.name) === r) rooms.delete(r.name);
        if (was === "in" || was === "joining") wireSend({ t: "leave", room: r.name });
        r.waiters.splice(0).forEach(function (w) { w.no(roomError("invalid_argument", "left before it was joined")); });
        return Promise.resolve();
      },
    });
  }
  function joinRoom(name) {
    if (dead) return Promise.reject(roomError(dead.code, dead.message));
    if (typeof name !== "string" || !ROOM_RE.test(name)) return Promise.reject(roomError("invalid_argument", "a room's name is ^[a-z0-9][a-z0-9_.-]{0,47}$"));
    lobby();
    var r = rooms.get(name);
    if (r && r.face) return r.joining;
    var n = 0;
    rooms.forEach(function (x) { if (x.name) n++; });
    if (n >= MAX_ROOMS) return Promise.reject(roomError("limit_reached", "a page is in " + MAX_ROOMS + " rooms at most: leave one first"));
    r = new Room(name);
    r.face = named(r);
    rooms.set(name, r);
    r.joining = new Promise(function (yes, no) {
      var t = setTimeout(function () {
        if (r.state === "in") return;
        if (rooms.get(name) === r) rooms.delete(name);
        if (r.state === "joining") wireSend({ t: "leave", room: name });
        r.state = "left";
        no(roomError("upstream_error", "no answer within 10 seconds"));
      }, 10000);
      r.waiters.push({ yes: function () { clearTimeout(t); yes(r.face); }, no: function (e) { clearTimeout(t); if (rooms.get(name) === r) rooms.delete(name); no(e); } });
    });
    r.joining.catch(function () {});
    r.join();
    return r.joining;
  }
  // a shared copy hears its documents' changes on the relay, room or not
  if (waitsSession) fromShare = heardLive;
  // -- room follow & sendToClaudeSession ----------------------------------
  var rwait = {}, rreq = 0, rsendListeners = new Map(), rsendN = 0, followCmd = null;
  var RSEND_KEY = /^[A-Za-z_][A-Za-z0-9_-]{0,63}$/;
  function checkRoomSendData(v, depth) {
    if (v === null || typeof v === "boolean") return "";
    if (typeof v === "number") return isFinite(v) ? "" : "data must contain only finite numbers";
    if (typeof v === "string") {
      if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f\u2028\u2029\u200b-\u200f\ufeff]/.test(v)) return "data has a control or invisible character";
      return "";
    }
    if (typeof v !== "object" || depth >= MAX_DEPTH) return "data must be plain JSON data up to " + MAX_DEPTH + " levels deep";
    if (Array.isArray(v)) {
      if (v.length > 64) return "array has more than 64 entries";
      for (var i = 0; i < v.length; i++) { var e = checkRoomSendData(v[i], depth + 1); if (e) return e; }
      return "";
    }
    if (!plainObj(v)) return "data must be a plain object";
    var ks = Object.keys(v);
    if (ks.length > 64) return "object has more than 64 keys";
    for (var j = 0; j < ks.length; j++) {
      var k = ks[j];
      if (!RSEND_KEY.test(k) || badKey[k] === 1 || k in Object.prototype) return "key " + JSON.stringify(k) + " is not a valid identifier";
      var err = checkRoomSendData(v[k], depth + 1);
      if (err) return err;
    }
    return "";
  }
  function roomSendStatus(d) {
    var fn = typeof d.id === "string" ? rsendListeners.get(d.id) : null;
    if (!fn || typeof d.state !== "string") return;
    var ev = { state: d.state };
    if (typeof d.reason === "string" && d.reason) ev.reason = d.reason;
    if (d.state === "done" || d.state === "failed" || d.state === "cancelled") rsendListeners.delete(d.id);
    try { fn(freeze(ev)); } catch (e) { fail(null, e); }
  }
  function roomSendToClaude(data, opts) {
    if (!plainObj(data)) return Promise.reject(roomError("invalid_argument", "room.sendToClaudeSession takes one plain object"));
    var bad = checkRoomSendData(data, 0);
    if (bad) return Promise.reject(roomError("invalid_argument", bad));
    var raw = JSON.stringify(data);
    if (new TextEncoder().encode(raw).length > MAX_DATA) return Promise.reject(roomError("invalid_argument", "data may be at most " + MAX_DATA + " bytes of JSON"));
    var clean = JSON.parse(raw);
    if (!Object.keys(clean).length) return Promise.reject(roomError("invalid_argument", "nothing to send: the object has no fields"));
    if (opts !== undefined && (!opts || typeof opts !== "object" || Array.isArray(opts))) return Promise.reject(roomError("invalid_argument", "options must be a plain object"));
    var o = opts || {};
    if (o.onStatus !== undefined && typeof o.onStatus !== "function") return Promise.reject(roomError("invalid_argument", "onStatus must be a function"));
    var deliver = o.deliver === "send" ? "send" : "stage";
    var attachPresence = o.attachPresence !== false;
    if (C.shared || !framed) return Promise.reject(roomError("claude_unavailable", "no agent session is beside this view"));
    return whenShell().then(function (up) {
      if (!up) throw roomError("claude_unavailable", "no agent session is beside this view");
      var id = "s" + (++rsendN) + "-" + Math.random().toString(36).slice(2, 10);
      if (o.onStatus) {
        if (rsendListeners.size >= 32) rsendListeners.delete(rsendListeners.keys().next().value);
        rsendListeners.set(id, o.onStatus);
      }
      var req = ++rreq;
      return new Promise(function (res, rej) {
        rwait[req] = function (d) {
          delete rwait[req];
          if (d.error) {
            rsendListeners.delete(id);
            rej(roomError(d.error.code || "claude_unavailable", d.error.message || "could not send to agent"));
            return;
          }
          var to = d.to === "session" || d.to === "new" ? d.to : "pane";
          if (to === "pane") { rsendListeners.delete(id); res(freeze({ to: to })); }
          else res(freeze({ to: to, id: id }));
        };
        toShell({ type: "room-send", req: req, id: id, data: clean, deliver: deliver, attachPresence: attachPresence, presence: attachPresence ? lobby().mine : undefined });
      });
    });
  }
  function roomCanSend() {
    if (C.shared || !framed) return Promise.resolve("unsupported");
    return whenShell().then(function (up) {
      if (!up) return "unsupported";
      var req = ++rreq;
      return new Promise(function (res) {
        var timer = setTimeout(function () { delete rwait[req]; res("no_session"); }, 5000);
        rwait[req] = function (d) { clearTimeout(timer); delete rwait[req]; res(typeof d.can === "string" ? d.can : "no_session"); };
        toShell({ type: "room-can-send", req: req });
      });
    });
  }
  var shellFollowUI = false;
  function makeRoomFollow() {
    var active = null, target = null, docId = Math.random().toString(36).slice(2, 8), lastSent = "", lastPeersSig = "", timer = 0, lastPres = null, missed = 0;
    var followOf = function (p) { return (p && p.presence && p.presence.follow && typeof p.presence.follow === "object") ? p.presence.follow : {}; };
    var sync = function () {
      var others = lobby().list().filter(function (p) { return !p.sameTab; });
      var someoneFollowing = target === null && others.some(function (p) { return !!followOf(p).of; });
      if (framed) {
        var brief = others.map(function (p) { return { peer: p.peer, name: (p.presence && p.presence.name) || p.by || p.peer.slice(0, 6), color: (p.presence && p.presence.color) || "" }; });
        var psig = JSON.stringify([brief, target]);
        if (psig !== lastPeersSig) { lastPeersSig = psig; toShell({ type: "room-peers", peers: brief, following: target }); }
      }
      var f = null;
      if (active) {
        f = { doc: docId };
        if (target !== null) f.of = target;
        if (someoneFollowing) {
          var center = document.elementFromPoint(window.innerWidth / 2, window.innerHeight / 2) || document.body;
          var r = center ? center.getBoundingClientRect() : { top: 0, height: 1 };
          var se = document.scrollingElement || document.documentElement;
          f.at = pathOf(center || document.body);
          f.y = (window.innerHeight / 2 - r.top) / (r.height || 1);
          f.s = se.scrollTop / (se.scrollHeight - se.clientHeight || 1);
        }
      }
      var sig = JSON.stringify([f, others.map(function (p) { return followOf(p).doc; })]);
      if (sig !== lastSent) { lastSent = sig; lobby().presence({ follow: f }).catch(function () {}); }
    };
    var notify = function (peer) {
      if (!active || !active.go) return;
      try { active.go(peer); } catch (e) { fail(null, e); }
    };
    var setTarget = function (peerId) {
      if (peerId === target) return;
      target = peerId; lastPres = null; missed = 0;
      sync();
      if (peerId === null) notify(null);
    };
    var step = function () {
      if (!active) { timer = 0; return; }
      if (target !== null) {
        var peer = lobby().list().filter(function (p) { return p.peer === target; })[0];
        var fl = followOf(peer);
        if (peer && fl.doc && !fl.of) {
          missed = 0;
          var presSig = JSON.stringify(Object.keys(peer.presence || {}).filter(function (k) { return k !== "follow"; }).map(function (k) { return [k, peer.presence[k]]; }));
          if (presSig !== lastPres) { lastPres = presSig; notify(peer); }
          if (typeof fl.at === "string") {
            var el = find(fl.at);
            if (el && el.getBoundingClientRect) {
              el.scrollIntoView({ block: "center", behavior: "instant" });
              var r = el.getBoundingClientRect();
              window.scrollBy({ top: r.top + Number(fl.y || 0) * r.height - window.innerHeight / 2, behavior: "instant" });
            } else if (typeof fl.s === "number") {
              var se = document.scrollingElement || document.documentElement;
              se.scrollTo({ top: fl.s * (se.scrollHeight - se.clientHeight), behavior: "instant" });
            }
          }
        } else if (++missed > 10 || (peer && fl.of && lastPres !== null)) {
          setTarget(null);
        }
      }
      sync();
      timer = setTimeout(step, 200);
    };
    followCmd = function (cmd, peerId) {
      if (!active) return;
      if (cmd === "stop") setTarget(null);
      else if (cmd === "follow" && typeof peerId === "string") setTarget(peerId);
    };
    ["wheel", "pointerdown", "keydown"].forEach(function (ev) {
      window.addEventListener(ev, function (e) { if (e.isTrusted && target !== null) setTarget(null); }, { capture: true, passive: true });
    });
    return function (fn) {
      if (fn != null && typeof fn !== "function") throw new TypeError("room.follow takes a function, or nothing");
      var cur = { go: fn || null };
      active = cur; lastPres = null;
      sync();
      if (!timer) step();
      return function () {
        if (active === cur) {
          setTarget(null);
          active = null;
          if (timer) { clearTimeout(timer); timer = 0; }
          sync();
        }
      };
    };
  }
  var roomNS = {
    emit: function (topic, data) { return lobby().emit(topic, data); },
    on: function (topic, fn, onError) { return lobby().on(topic, fn, onError); },
    presence: function (patch) { return lobby().presence(patch); },
    peers: function () { return lobby().list(); },
    onPeers: function (fn, onError) { return lobby().onPeers(fn, onError); },
    connected: function () { return lobby().up(); },
    onConnection: function (fn, onError) { return lobby().onConnection(fn, onError); },
    onFollow: function (fn, onError) { return lobby().onFollow(fn, onError); },
    followControls: function () {
      var no = lobby().refused();
      if (no) return Promise.reject(no);
      return whenShell().then(function (up) {
        return up && shellFollowUI && !!(C.caps.room && C.caps.room.followView) ? "host" : "none";
      });
    },
    join: joinRoom,
    sendToClaudeSession: roomSendToClaude,
    canSendToClaudeSession: roomCanSend,
  };
  if (C.caps.room && C.caps.room.followView === true) {
    roomNS.follow = makeRoomFollow();
  }
  var room = freeze(roomNS);

  // -- paste --------------------------------------------------------------
  function pasteErr(code, message) {
    var e = new Error(message || code);
    e.name = "PasteError";
    e.code = code;
    return e;
  }
  var paste = freeze({
    read: function () {
      return whenShell().then(function (up) {
        if (!up) throw pasteErr("unavailable", "paste requires magpie's viewer");
        var req = ++pasteReq;
        return new Promise(function (res, rej) {
          var timer = setTimeout(function () { delete pasteWait[req]; rej(pasteErr("unavailable", "the platform did not answer")); }, 130000);
          pasteWait[req] = function (d) {
            clearTimeout(timer);
            delete pasteWait[req];
            if (d.error) return rej(pasteErr(d.error.code || "unavailable", d.error.message || "could not paste"));
            var raw = d.result;
            if (!raw || typeof raw !== "object") return rej(pasteErr("empty", "nothing to paste"));
            var out = {};
            if (typeof raw.text === "string" && raw.text !== "") out.text = raw.text;
            if (raw.image instanceof Blob) {
              out.image = raw.image;
            } else if (raw.image && raw.image.bytes) {
              out.image = new Blob([raw.image.bytes], { type: raw.image.type || "image/png" });
            }
            if (out.image && typeof raw.imageAlt === "string" && raw.imageAlt !== "") {
              out.imageAlt = Array.from(raw.imageAlt).slice(0, 250).join("");
            }
            if (out.text === undefined && out.image === undefined) return rej(pasteErr("empty", "nothing to paste"));
            res(freeze(out));
          };
          toShell({ type: "paste-read", req: req });
        });
      });
    },
  });

  // -- network ------------------------------------------------------------
  var network = freeze({
    origins: function () { return Promise.resolve(freeze(netOrigins.slice())); },
  });

  // -- reads --------------------------------------------------------------
  var readsAliases = new Set();
  function syncReadsAliases() {
    if (!readsAliases) readsAliases = new Set();
    readsAliases.clear();
    var rc = C.caps.reads;
    if (!rc || typeof rc !== "object") return;
    if (Array.isArray(rc.aliases)) rc.aliases.forEach(function (a) { if (typeof a === "string" && a) readsAliases.add(a); });
    if (rc.sources && typeof rc.sources === "object") {
      if (Array.isArray(rc.sources)) rc.sources.forEach(function (it) { if (it && typeof it.alias === "string" && it.alias) readsAliases.add(it.alias); });
      else Object.keys(rc.sources).forEach(function (k) { if (k) readsAliases.add(k); });
    }
  }
  syncReadsAliases();
  var readsStreams = new Map(); // alias -> { es, poll, listeners: Set }
  function readsCall(alias, op, body) {
    var t = C.token;
    return post("reads", Object.assign({ t: t, alias: alias, op: op }, body), dbError, "unavailable").catch(function (e) {
      if (e.code !== "expired" || !C.shared) throw e;
      return renewed(t).then(function () {
        if (C.token === t) throw dbError("unavailable", "the page's session ended");
        return post("reads", Object.assign({ t: C.token, alias: alias, op: op }, body), dbError, "unavailable");
      });
    });
  }
  function readsListen(alias, l, error) {
    var entry = readsStreams.get(alias);
    if (!entry) {
      entry = { es: null, poll: null, listeners: new Set() };
      readsStreams.set(alias, entry);
      var notify = function (paths) {
        entry.listeners.forEach(function (x) { if (!paths || x.touches(paths)) x.refresh(); });
      };
      if (!C.shared) {
        entry.es = stream("/reads/events?alias=" + encodeURIComponent(alias), function (m) {
          if (m.error) {
            var err = dbError(m.error.code || "unavailable", m.error.message || "source unavailable");
            Array.from(entry.listeners).forEach(function (x) {
              x.dead = true;
              entry.listeners.delete(x);
              fail(x.error, err);
            });
            return;
          }
          notify(Array.isArray(m.paths) ? m.paths : null);
        }, function (again) {
          if (entry.poll) { clearInterval(entry.poll); entry.poll = null; }
          if (again) notify(null);
        }, function () {
          if (!entry.poll) entry.poll = setInterval(function () { notify(null); }, 30000);
        });
      } else {
        entry.poll = setInterval(function () { notify(null); }, 5000);
      }
    }
    l.error = error;
    entry.listeners.add(l);
    l.refresh();
    return function () {
      l.dead = true;
      entry.listeners.delete(l);
      if (!entry.listeners.size) {
        if (entry.es) { entry.es.close(); entry.es = null; }
        if (entry.poll) { clearInterval(entry.poll); entry.poll = null; }
        readsStreams.delete(alias);
      }
    };
  }
  function makeReadsSource(alias) {
    function rDocRef(path) {
      checkPath(path, true);
      var id = path.slice(path.lastIndexOf("/") + 1);
      return freeze({
        id: id,
        path: path,
        get: function () { return readsCall(alias, "get", { path: path }).then(function (j) { return docSnap(id, j.doc, false); }); },
        onSnapshot: function (next, error) {
          if (typeof next !== "function") throw new TypeError("reads onSnapshot requires a handler function");
          var lastKey = null, l;
          l = reader(function () {
            return readsCall(alias, "get", { path: path }).then(function (j) {
              if (l.dead) return;
              var k = key(j.doc);
              if (k === lastKey) return;
              lastKey = k;
              next(docSnap(id, j.doc, false));
            });
          }, error);
          l.touches = function (paths) { return paths.indexOf(path) >= 0; };
          return readsListen(alias, l, error);
        },
        collection: function (sub) { return rCollRef(path + "/" + checkSegs(sub)); },
      });
    }
    function rQuery(coll, q) {
      function run() {
        if (q.orderBy.length > 1) return Promise.reject(dbError("invalid_argument", "a query has at most one orderBy"));
        var o = q.orderBy[0] || {}, lim = q.limit;
        if (lim !== undefined && (typeof lim !== "number" || lim !== Math.floor(lim) || lim < 1 || lim > 1000)) {
          return Promise.reject(dbError("invalid_argument", "a limit is 1 to 1000"));
        }
        return readsCall(alias, "query", { collection: coll, where: q.where, orderBy: o.field || "", desc: !!o.desc, limit: lim || 0 }).then(function (j) { return j.docs || []; });
      }
      return {
        where: function (field, op, value) { return rQuery(coll, Object.assign({}, q, { where: q.where.concat([{ field: String(field), op: String(op), value: value }]) })); },
        orderBy: function (field, dir) { return rQuery(coll, Object.assign({}, q, { orderBy: q.orderBy.concat([{ field: String(field), desc: dir === "desc" }]) })); },
        limit: function (n) { return rQuery(coll, Object.assign({}, q, { limit: n })); },
        get: function () { return run().then(function (docs) { return querySnap(docs.map(function (d) { return docSnap(d.id, d, false); }), null); }); },
        onSnapshot: function (next, error) {
          if (typeof next !== "function") throw new TypeError("reads onSnapshot requires a handler function");
          var prev = null, byPath = new Map(), l;
          l = reader(function () {
            return run().then(function (docs) {
              if (l.dead) return;
              var now = new Map(), changed = !prev || prev.docs.length !== docs.length;
              var snaps = docs.map(function (d, i) {
                var k = key(d), was = byPath.get(d.path);
                var s = was && was.k === k ? was.s : docSnap(d.id, d, false);
                now.set(d.path, { k: k, s: s, i: i });
                if (!prev || prev.docs[i] !== s) changed = true;
                return s;
              });
              if (!changed) return;
              var changes = [];
              byPath.forEach(function (v, p) { if (!now.has(p)) changes.push(freeze({ type: "removed", doc: v.s, oldIndex: v.i, newIndex: -1 })); });
              now.forEach(function (v, p) {
                var was = byPath.get(p);
                if (!was) changes.push(freeze({ type: "added", doc: v.s, oldIndex: -1, newIndex: v.i }));
                else if (was.s !== v.s || was.i !== v.i) changes.push(freeze({ type: "modified", doc: v.s, oldIndex: was.i, newIndex: v.i }));
              });
              byPath = now;
              prev = querySnap(snaps, freeze(changes));
              next(prev);
            });
          }, error);
          l.touches = function (paths) { return paths.some(function (p) { return parentOf(p) === coll; }); };
          return readsListen(alias, l, error);
        },
      };
    }
    function rCollRef(path) {
      checkPath(path, false);
      return freeze(Object.assign({}, rQuery(path, { where: [], orderBy: [] }), {
        path: path,
        doc: function (id) {
          if (typeof id !== "string" || !id) throw new TypeError("reads collection.doc(): a document id must be a string");
          return rDocRef(path + "/" + checkSegs(id));
        },
      }));
    }
    return freeze({
      doc: function (p) { return rDocRef(checkPath(p, true)); },
      collection: function (p) { return rCollRef(checkPath(p, false)); },
    });
  }
  var reads = freeze({
    source: function (alias) {
      var a = String(alias);
      if (!readsAliases.has(a)) throw new TypeError('reads source(): "' + a + '" is not an alias this artifact declared');
      return makeReadsSource(a);
    },
  });

  // -- embed --------------------------------------------------------------
  var embedCfg = (C.caps.embed && typeof C.caps.embed === "object") ? C.caps.embed : {};
  var embedPins = Array.isArray(embedCfg.pins) ? embedCfg.pins.filter(function (p) { return p && typeof p === "object" && typeof p.path === "string"; }) : [];
  var embedBase = C.home
    ? (/\/a\/$/.test(C.home) ? C.home : C.home.replace(/[^/]+\/$/, ""))
    : (C.api || "").replace(/[^/]+\/_api$/, "");
  var embedSelfId = C.id || "";
  var embedChain = [];
  var embedDepth = 0;
  var embedChildInput = null;
  try {
    var wn = JSON.parse(String(window.name || "{}"));
    if (wn && Array.isArray(wn.__magpie_embed_chain)) embedChain = wn.__magpie_embed_chain;
    if (wn && typeof wn.__magpie_embed_depth === "number") embedDepth = wn.__magpie_embed_depth;
    if (wn && wn.__magpie_embed_input !== undefined) embedChildInput = deepFreeze(wn.__magpie_embed_input);
  } catch (e) {}
  var embedRefRe = /(?:^|\/a\/)([a-z2-7]{26}|[a-z2-7]{16})(?:@(\d+))?(?:\/|$)/;
  function parseEmbedRef(raw) {
    if (typeof raw !== "string") return null;
    var s = raw.split("#")[0].split("?")[0].trim();
    var m = embedRefRe.exec(s);
    if (!m) return null;
    return { id: m[1], version: m[2] ? Number(m[2]) : 0 };
  }
  function embedIsCyclic(id) {
    if (!id) return false;
    return id === embedSelfId || embedChain.indexOf(id) >= 0 || embedDepth >= 4;
  }
  function embedURL(ref) {
    var base = embedBase || "/a/";
    if (base.charAt(base.length - 1) !== "/") base += "/";
    return base + ref.id + (ref.version > 0 ? "@" + ref.version : "") + "/";
  }
  var embedInputFns = new Set();
  var embedChildTakes = { scrolls: false, drags: false };
  var inEmbedFrame = embedDepth > 0;
  if (window.parent !== window) {
    window.addEventListener("message", function (e) {
      if (e.source !== window.parent || !e.data || typeof e.data !== "object") return;
      if (e.data.__frame_embed_init && typeof e.data.__frame_embed_init === "object") {
        var init = e.data.__frame_embed_init;
        inEmbedFrame = true;
        if (typeof init.depth === "number") embedDepth = init.depth;
        if (Array.isArray(init.chain)) embedChain = init.chain;
        if (init.takes && typeof init.takes === "object") {
          embedChildTakes.scrolls = !!init.takes.scrolls;
          embedChildTakes.drags = !!init.takes.drags;
        }
        if (init.input !== undefined) {
          embedChildInput = deepFreeze(init.input);
          embedInputFns.forEach(function (fn) { try { fn(embedChildInput); } catch (x) { fail(null, x); } });
        }
      }
      if (Object.prototype.hasOwnProperty.call(e.data, "__frame_embed_input")) {
        inEmbedFrame = true;
        embedChildInput = e.data.__frame_embed_input === undefined ? null : deepFreeze(e.data.__frame_embed_input);
        embedInputFns.forEach(function (fn) { try { fn(embedChildInput); } catch (x) { fail(null, x); } });
      }
      if (e.data.__frame_embed_takes && typeof e.data.__frame_embed_takes === "object") {
        inEmbedFrame = true;
        embedChildTakes.scrolls = !!e.data.__frame_embed_takes.scrolls;
        embedChildTakes.drags = !!e.data.__frame_embed_takes.drags;
      }
    });
    window.addEventListener("keydown", function (e) {
      if (!inEmbedFrame || !e || typeof e.key !== "string") return;
      if (e.key === "Escape" || e.metaKey || e.ctrlKey) {
        try { window.parent.postMessage({ __frame_embed_key: e.key }, "*"); } catch (_) {}
      }
    });
    window.addEventListener("wheel", function (e) {
      if (!inEmbedFrame || (!embedChildTakes.scrolls && !e.ctrlKey)) return;
      var w = Math.max(1, window.innerWidth || 1), h = Math.max(1, window.innerHeight || 1);
      var payload = { x: e.clientX / w, y: e.clientY / h, deltaX: e.deltaX, deltaY: e.deltaY };
      try { window.parent.postMessage(e.ctrlKey ? { __frame_embed_zoom: payload } : { __frame_embed_pan: payload }, "*"); } catch (_) {}
    }, { passive: true });
    try { window.parent.postMessage({ __frame_embed_hello: true }, "*"); } catch (_) {}
  }
  var EMBED_MAX_LIVE = 16;
  var embedLivePool = [];
  function embedPoolAdd(entry) {
    var idx = embedLivePool.indexOf(entry);
    if (idx >= 0) embedLivePool.splice(idx, 1);
    embedLivePool.push(entry);
    while (embedLivePool.length > EMBED_MAX_LIVE) {
      var oldest = embedLivePool.shift();
      if (oldest && oldest !== entry && typeof oldest.park === "function") oldest.park();
    }
  }
  function embedPoolRemove(entry) {
    var idx = embedLivePool.indexOf(entry);
    if (idx >= 0) embedLivePool.splice(idx, 1);
  }
  var embedPicRoots = new WeakMap();
  var embedPicFrames = new Map();
  var embedPicOffscreen = new Set();
  var embedPicIO = null;
  function embedEnsurePicIO() {
    if (embedPicIO || typeof IntersectionObserver !== "function") return embedPicIO;
    embedPicIO = new IntersectionObserver(function (entries) {
      for (var i = 0; i < entries.length; i++) {
        var el = entries[i].target;
        var fr = embedPicFrames.get(el);
        embedPicOffscreen.delete(el);
        if (!fr) continue;
        var sr = embedPicRoots.get(el);
        if (entries[i].isIntersecting) {
          if (sr && !fr.parentNode) sr.appendChild(fr);
        } else if (fr.parentNode) {
          embedPicOffscreen.add(el);
        }
      }
      if (embedPicOffscreen.size > 12) {
        var excess = Array.from(embedPicOffscreen).slice(0, embedPicOffscreen.size - 12);
        for (var j = 0; j < excess.length; j++) {
          embedPicOffscreen.delete(excess[j]);
          var oldFr = embedPicFrames.get(excess[j]);
          if (oldFr && oldFr.parentNode) oldFr.remove();
        }
      }
    }, { rootMargin: "200px" });
    return embedPicIO;
  }
  function embedPicture(el, linkOrId) {
    var ref = typeof linkOrId === "string" ? parseEmbedRef(linkOrId) : null;
    if (!(el instanceof HTMLElement) || !ref) {
      var err = new TypeError("picture needs an element and an artifact's link or id.");
      err.code = "invalid";
      return Promise.reject(err);
    }
    if (embedIsCyclic(ref.id)) {
      var cerr = new TypeError("picture cannot embed a cyclic artifact.");
      cerr.code = "invalid";
      return Promise.reject(cerr);
    }
    var sr = embedPicRoots.get(el) || el.shadowRoot;
    if (!sr) {
      try { sr = el.attachShadow({ mode: "open" }); } catch (e) {
        var serr = new TypeError("picture needs an element of its own, with no shadow root.");
        serr.code = "invalid";
        return Promise.reject(serr);
      }
    }
    embedPicRoots.set(el, sr);
    var st = document.createElement("style");
    st.textContent = ":host{display:block;position:relative;overflow:hidden;min-height:150px}iframe{position:absolute;inset:0;width:100%;height:100%;border:0;border-radius:inherit;pointer-events:none;color-scheme:light}";
    sr.replaceChildren(st, document.createElement("slot"));
    var fr = document.createElement("iframe");
    fr.setAttribute("sandbox", "allow-scripts");
    fr.inert = true;
    fr.referrerPolicy = "no-referrer";
    fr.title = el.title || "Artifact preview";
    fr.name = JSON.stringify({ __magpie_embed_depth: embedDepth + 1, __magpie_embed_chain: embedChain.concat(embedSelfId ? [embedSelfId] : []), __magpie_embed_picture: true });
    fr.src = embedURL(ref) + "#picture_" + ref.id;
    embedPicFrames.set(el, fr);
    var io = embedEnsurePicIO();
    if (io) {
      io.unobserve(el);
      io.observe(el);
    } else {
      sr.appendChild(fr);
    }
    return Promise.resolve(freeze({
      remove: function () {
        if (embedPicFrames.get(el) === fr) {
          embedPicFrames.delete(el);
          embedPicOffscreen.delete(el);
          if (embedPicIO) embedPicIO.unobserve(el);
          fr.remove();
          st.remove();
        }
      },
    }));
  }
  function embedRender(el, target) {
    if (!(el instanceof HTMLElement)) {
      var err = new TypeError("render needs an element.");
      err.code = "invalid";
      return Promise.reject(err);
    }
    var status = { status: "loading" }, statusFns = new Set(), msgFns = new Set(), keyFns = new Set(), zoomFns = new Set(), msgBuf = [];
    var root = el.shadowRoot || el.attachShadow({ mode: "open" });
    var iframe = null, chipEl = null, gone = false, curRefKey = "", takesSpec = null, zoomEnabled = true, lastInput;
    var poolEntry = {
      park: function () {
        if (gone || !iframe) return;
        iframe.remove();
        iframe = null;
        setStatus("fallback", "over_cap");
      },
    };
    function setStatus(st, reason) {
      status = reason ? { status: st, reason: reason } : { status: st };
      statusFns.forEach(function (fn) { try { fn(Object.assign({}, status)); } catch (e) { fail(null, e); } });
    }
    function extractTarget(t) {
      if (typeof t === "string") return t;
      if (t && typeof t === "object") {
        if (typeof t.slug === "string") return t.slug;
        if (typeof t.id === "string") return t.id;
        if (typeof t.url === "string") return t.url;
        if (t.input && typeof t.input === "object") {
          if (typeof t.input.slug === "string") return t.input.slug;
          if (typeof t.input.id === "string") return t.input.id;
          if (typeof t.input.url === "string") return t.input.url;
        }
      }
      return "";
    }
    function extractInput(t) {
      if (!t || typeof t !== "object") return undefined;
      if (t.input && typeof t.input === "object") return t.input;
      if (t.data !== undefined) return t.data;
      return undefined;
    }
    function sendTakes() {
      if (iframe && iframe.contentWindow && takesSpec) {
        try { iframe.contentWindow.postMessage({ __frame_embed_takes: takesSpec }, "*"); } catch (_) {}
      }
    }
    function sendInput(val) {
      if (iframe && iframe.contentWindow && val !== undefined) {
        try { iframe.contentWindow.postMessage({ __frame_embed_input: val }, "*"); } catch (_) {}
      }
    }
    function onWinMsg(e) {
      if (!iframe || e.source !== iframe.contentWindow || !e.data || typeof e.data !== "object") return;
      if (e.data.__frame_embed_hello === true) {
        try {
          iframe.contentWindow.postMessage({
            __frame_embed_init: {
              depth: embedDepth + 1,
              chain: embedChain.concat(embedSelfId ? [embedSelfId] : []),
              input: lastInput,
              takes: takesSpec,
            },
          }, "*");
        } catch (_) {}
      }
      if (typeof e.data.__frame_embed_emit === "string") {
        try {
          var parsed = JSON.parse(e.data.__frame_embed_emit);
          if (msgFns.size === 0) {
            if (msgBuf.length < 64) msgBuf.push(parsed);
          } else {
            msgFns.forEach(function (fn) { try { fn(parsed); } catch (x) { fail(null, x); } });
          }
        } catch (x) {}
      }
      if (e.data.__frame_embed_child && typeof e.data.__frame_embed_child.height === "number" && e.data.__frame_embed_child.height > 0) {
        iframe.style.height = Math.ceil(e.data.__frame_embed_child.height) + "px";
      }
      if (typeof e.data.__frame_embed_key === "string") {
        var k = e.data.__frame_embed_key;
        keyFns.forEach(function (fn) { try { fn(k); } catch (x) { fail(null, x); } });
      }
      if (e.data.__frame_embed_zoom || e.data.__frame_embed_pan) {
        var isZoom = !!e.data.__frame_embed_zoom;
        var zp = e.data.__frame_embed_zoom || e.data.__frame_embed_pan;
        if (zoomEnabled && zp && typeof zp === "object" && !el.closest("[inert]")) {
          var rect = iframe.getBoundingClientRect();
          try {
            el.dispatchEvent(new WheelEvent("wheel", {
              bubbles: true, cancelable: true, composed: true,
              ctrlKey: isZoom,
              deltaX: Number(zp.deltaX) || 0,
              deltaY: Number(zp.deltaY) || 0,
              clientX: rect.left + (Number(zp.x) || 0) * rect.width,
              clientY: rect.top + (Number(zp.y) || 0) * rect.height,
            }));
          } catch (_) {}
          var zEv = freeze({ type: isZoom ? "zoom" : "pan", x: Number(zp.x) || 0, y: Number(zp.y) || 0, deltaX: Number(zp.deltaX) || 0, deltaY: Number(zp.deltaY) || 0 });
          zoomFns.forEach(function (fn) { try { fn(zEv); } catch (x) { fail(null, x); } });
        }
      }
      if (e.data.__frame_embed_drag !== undefined) {
        var dEv = freeze({ type: "drag", detail: e.data.__frame_embed_drag });
        zoomFns.forEach(function (fn) { try { fn(dEv); } catch (x) { fail(null, x); } });
      }
      if (e.data.__frame_embed_status && typeof e.data.__frame_embed_status === "object") {
        var st = e.data.__frame_embed_status.status;
        var rsn = typeof e.data.__frame_embed_status.reason === "string" ? e.data.__frame_embed_status.reason : undefined;
        if (st === "blocked" || st === "fallback" || st === "live" || st === "loading") {
          if (st === "blocked" && rsn !== "needs_allow") iframe.style.height = "0px";
          setStatus(st, rsn);
        }
      }
    }
    window.addEventListener("message", onWinMsg);
    function renderChip(spec) {
      if (chipEl) { chipEl.remove(); chipEl = null; }
      if (!spec || spec === false) return;
      var label = typeof spec === "string" ? spec : (spec.label || spec.title || "");
      var href = typeof spec === "object" && typeof spec.href === "string" ? spec.href : "";
      if (!label && !href) return;
      var node = href ? document.createElement("a") : document.createElement("div");
      node.className = "mp-embed-chip";
      node.textContent = label || "Open";
      if (href && /^https?:|^\/a\//i.test(href)) {
        node.href = href;
        node.target = "_blank";
        node.rel = "noreferrer";
      }
      node.style.cssText = "position:absolute;top:8px;right:8px;z-index:2;padding:3px 9px;border-radius:999px;font:500 11px/1.4 system-ui,sans-serif;background:rgba(15,23,42,.78);color:#f8fafc;text-decoration:none;backdrop-filter:blur(6px)";
      if (root.host && getComputedStyle(root.host).position === "static") root.host.style.position = "relative";
      chipEl = node;
      root.appendChild(node);
    }
    function mount(t) {
      if (gone) return;
      var raw = extractTarget(t);
      var ref = parseEmbedRef(raw);
      var nextInput = extractInput(t);
      if (!ref) {
        embedPoolRemove(poolEntry);
        root.textContent = "";
        iframe = null;
        chipEl = null;
        curRefKey = "";
        setStatus("fallback", "failed");
        return;
      }
      if (embedIsCyclic(ref.id)) {
        embedPoolRemove(poolEntry);
        root.textContent = "";
        iframe = null;
        chipEl = null;
        curRefKey = "";
        setStatus("fallback", "nested");
        return;
      }
      var refKey = ref.id + "@" + ref.version;
      if (iframe && curRefKey === refKey && status.status === "live") {
        lastInput = nextInput;
        sendInput(nextInput);
        return;
      }
      curRefKey = refKey;
      lastInput = nextInput;
      setStatus("loading");
      var fr = document.createElement("iframe");
      fr.setAttribute("sandbox", "allow-scripts allow-forms allow-modals allow-popups");
      fr.referrerPolicy = "no-referrer";
      fr.title = el.title || "Embedded artifact";
      fr.style.cssText = "display:block;width:100%;min-height:240px;height:100%;border:0;border-radius:10px";
      var frameMeta = { __magpie_embed_depth: embedDepth + 1, __magpie_embed_chain: embedChain.concat(embedSelfId ? [embedSelfId] : []) };
      if (nextInput !== undefined) frameMeta.__magpie_embed_input = nextInput;
      fr.name = JSON.stringify(frameMeta);
      fr.addEventListener("load", function () {
        if (!gone && iframe === fr) {
          setStatus("live");
          sendTakes();
          sendInput(lastInput);
        }
      });
      fr.addEventListener("error", function () { if (!gone && iframe === fr) setStatus("fallback", "failed"); });
      fr.src = embedURL(ref);
      iframe = fr;
      if (chipEl) root.replaceChildren(fr, chipEl);
      else root.replaceChildren(fr);
      embedPoolAdd(poolEntry);
    }
    mount(target);
    return Promise.resolve(freeze({
      get status() { return status.status; },
      onStatus: function (fn) { statusFns.add(fn); try { fn(Object.assign({}, status)); } catch (e) { fail(null, e); } return function () { statusFns.delete(fn); }; },
      onMessage: function (fn) {
        msgFns.add(fn);
        if (msgBuf.length) {
          var pending = msgBuf.splice(0);
          for (var i = 0; i < pending.length; i++) {
            try { fn(pending[i]); } catch (x) { fail(null, x); }
          }
        }
        return function () { msgFns.delete(fn); };
      },
      onKey: function (fn) { keyFns.add(fn); return function () { keyFns.delete(fn); }; },
      takes: function (spec) {
        if (spec && typeof spec === "object") {
          takesSpec = { scrolls: !!spec.scrolls, drags: !!spec.drags };
          sendTakes();
        }
      },
      chip: function (spec) { renderChip(spec); },
      zooms: function (arg) {
        if (typeof arg === "boolean") { zoomEnabled = arg; return; }
        if (typeof arg === "function") {
          zoomFns.add(arg);
          return function () { zoomFns.delete(arg); };
        }
      },
      update: function (next) { mount(next); },
      remove: function () {
        gone = true;
        embedPoolRemove(poolEntry);
        window.removeEventListener("message", onWinMsg);
        if (iframe) { iframe.remove(); iframe = null; }
        if (chipEl) { chipEl.remove(); chipEl = null; }
        root.textContent = "";
      },
    }));
  }
  var embed = freeze({
    list: function () { return Promise.resolve(deepFreeze(embedPins.map(function (p) { return Object.assign({}, p); }))); },
    render: embedRender,
    picture: embedPicture,
    input: function () { return embedChildInput; },
    onInput: function (fn) { embedInputFns.add(fn); return function () { embedInputFns.delete(fn); }; },
    fit: function (h) {
      if (window.parent !== window) {
        try { window.parent.postMessage({ __frame_embed_child: { height: typeof h === "number" && h > 0 ? h : document.documentElement.scrollHeight } }, "*"); } catch (e) {}
      }
    },
    emit: function (data) {
      var s = JSON.stringify(data);
      if (s === undefined) throw new TypeError("emit needs JSON.");
      if (window.parent !== window) {
        try { window.parent.postMessage({ __frame_embed_emit: s }, "*"); } catch (e) {}
      }
    },
  });
  if (served.embed && typeof customElements !== "undefined" && !customElements.get("artifact-embed")) {
    var pinById = new Map();
    embedPins.forEach(function (p) {
      if (p.uuid) pinById.set(p.uuid.toLowerCase(), p);
      if (p.id) pinById.set(p.id.toLowerCase(), p);
    });
    var pinCache = new Map();
    function isNestedEmbed(el) {
      for (var cur = el; ;) {
        var r = cur.getRootNode && cur.getRootNode();
        if (!(r instanceof ShadowRoot)) return false;
        if (r.host && r.host.localName === "artifact-embed") return true;
        cur = r.host;
      }
    }
    function rewritePinURLs(frag, baseUrl) {
      var isRel = function (u) { return !/^[a-z][a-z0-9+.-]*:/i.test(u) && !u.startsWith("#") && !u.startsWith("//"); };
      frag.querySelectorAll("[src],[href],[poster]").forEach(function (n) {
        if (n.localName === "artifact-embed") return;
        ["src", "href", "poster"].forEach(function (a) {
          var v = n.getAttribute(a);
          if (v && isRel(v)) try { n.setAttribute(a, new URL(v, baseUrl).href); } catch (e) {}
        });
      });
    }
    function loadPin(pin) {
      var key = pin.path;
      if (pinCache.has(key)) return pinCache.get(key);
      var base = new URL(pin.path.endsWith("/") ? pin.path : pin.path + "/", document.baseURI);
      var p = fetch(new URL("index.html", base).href).then(function (r) {
        if (!r.ok) throw new Error("pin fetch " + r.status);
        return r.text();
      }).then(function (html) {
        var doc = new DOMParser().parseFromString(html, "text/html");
        var tpl = doc.querySelector("template[shadowrootmode]");
        if (!tpl) throw new Error("pin has no template[shadowrootmode]");
        rewritePinURLs(tpl.content, base);
        return { tpl: tpl, base: base.href };
      });
      p.catch(function () { pinCache.delete(key); });
      pinCache.set(key, p);
      return p;
    }
    var embedDOMReady = document.readyState === "loading"
      ? new Promise(function (res) { document.addEventListener("DOMContentLoaded", function () { res(); }, { once: true }); })
      : Promise.resolve();
    customElements.define("artifact-embed", class extends HTMLElement {
      static get observedAttributes() { return ["src"]; }
      constructor() { super(); this._seq = 0; }
      connectedCallback() { if (this._seq === 0) this._load(); }
      attributeChangedCallback() { if (this._seq > 0) this._load(); }
      _emit(state, detail) {
        var seq = this._seq;
        this.dataset.state = state;
        var evDetail = Object.assign({ state: state }, detail || {});
        embedDOMReady.then(() => {
          if (seq === this._seq) {
            this.dispatchEvent(new CustomEvent("claude:embed", { bubbles: true, detail: evDetail }));
          }
        });
      }
      _load() {
        var seq = ++this._seq;
        var src = (this.getAttribute("src") || "").trim();
        if (!src || isNestedEmbed(this)) {
          if (this.shadowRoot) this.shadowRoot.textContent = "";
          this._emit("unresolved");
          return;
        }
        var pin = pinById.get(src.toLowerCase());
        if (pin) {
          this.dataset.state = "loading";
          loadPin(pin).then((loaded) => {
            if (seq !== this._seq) return;
            var sr = this.shadowRoot || this.attachShadow({ mode: "open" });
            sr.replaceChildren(loaded.tpl.content.cloneNode(true));
            this._emit("ready", { uuid: pin.uuid || pin.id, id: pin.id || pin.uuid });
          }, () => {
            if (seq !== this._seq) return;
            if (this.shadowRoot) this.shadowRoot.textContent = "";
            this._emit("error", { uuid: pin.uuid || pin.id, id: pin.id || pin.uuid });
          });
          return;
        }
        var ref = parseEmbedRef(src);
        if (!ref || embedIsCyclic(ref.id)) {
          if (this.shadowRoot) this.shadowRoot.textContent = "";
          this._emit("unresolved");
          return;
        }
        this.dataset.state = "loading";
        var sr = this.shadowRoot || this.attachShadow({ mode: "open" });
        var fr = document.createElement("iframe");
        fr.setAttribute("sandbox", "allow-scripts allow-forms allow-modals allow-popups");
        fr.referrerPolicy = "no-referrer";
        fr.title = this.title || "Embedded artifact";
        fr.style.cssText = "display:block;width:100%;min-height:240px;height:100%;border:0;border-radius:10px";
        fr.name = JSON.stringify({ __magpie_embed_depth: embedDepth + 1, __magpie_embed_chain: embedChain.concat(embedSelfId ? [embedSelfId] : []) });
        fr.addEventListener("load", () => { if (seq === this._seq) this._emit("ready", { id: ref.id }); });
        fr.addEventListener("error", () => { if (seq === this._seq) this._emit("error", { id: ref.id }); });
        fr.src = embedURL(ref);
        sr.replaceChildren(fr);
      }
    });
  }

  // -- session ------------------------------------------------------------
  function sessionErr(code, message) {
    var e = new Error(message || code);
    e.name = "SessionError";
    e.code = code;
    return e;
  }
  var sessES = null, sessPoll = null, sessCache = null, sessSubs = new Set();
  function sessDeliver(msgs, problem) {
    sessCache = [Array.isArray(msgs) ? msgs : [], problem];
    Array.from(sessSubs).forEach(function (fn) {
      if (sessSubs.has(fn)) {
        try { fn(sessCache[0], sessCache[1]); } catch (e) { fail(null, e); }
      }
    });
  }
  function sessFetchAll() {
    post("session", { t: C.token, op: "list" }, sessionErr, "unavailable").then(function (j) {
      sessDeliver(Array.isArray(j && j.messages) ? j.messages : [], undefined);
    }, function (e) {
      sessDeliver([], e && e.code ? e.code : "unavailable");
    });
  }
  function sessConnect() {
    if (sessES || sessPoll || !sessSubs.size) return;
    if (!C.shared) {
      // magpie tells every message on opening, so none that came while the
      // stream was down is missed
      sessES = stream("/session/events", function (m) {
        if (Array.isArray(m.messages)) sessDeliver(m.messages, m.problem);
      }, function () {
        if (sessPoll) { clearInterval(sessPoll); sessPoll = null; }
      }, function () {
        if (!sessPoll) sessPoll = setInterval(sessFetchAll, 15000);
      });
    } else {
      sessFetchAll();
      sessPoll = setInterval(sessFetchAll, 3000);
    }
  }
  function sessDisconnect() {
    if (sessSubs.size) return;
    if (sessES) { sessES.close(); sessES = null; }
    if (sessPoll) { clearInterval(sessPoll); sessPoll = null; }
    sessCache = null;
  }
  var agentSession = freeze({
    open: function (thread) {
      if (thread !== undefined && typeof thread !== "string") throw new TypeError("thread must be a string");
      var th = thread || undefined;
      return freeze({
        send: function (text, opts) {
          if (typeof text !== "string" || !text.trim()) return Promise.reject(sessionErr("invalid_request", "message text must be a non-empty string"));
          var o = opts && typeof opts === "object" ? opts : {};
          return post("session", {
            t: C.token,
            op: "send",
            thread: th || "",
            text: text,
            modelTier: typeof o.modelTier === "string" ? o.modelTier : "",
            model: typeof o.model === "string" ? o.model : "",
          }, sessionErr, "upstream_error").then(function (j) {
            if (!sessES && sessSubs.size) sessFetchAll();
            return deepFreeze(j);
          });
        },
        warm: function () {
          return post("session", { t: C.token, op: "warm" }, sessionErr, "unavailable").then(function () {}, function () {});
        },
        onMessages: function (fn) {
          if (typeof fn !== "function") throw new TypeError("handler must be a function");
          var wrap = function (msgs, problem) {
            var filtered = th === undefined ? msgs : msgs.filter(function (m) { return (m.thread || "") === th; });
            fn(JSON.parse(JSON.stringify(filtered)), problem);
          };
          sessSubs.add(wrap);
          if (sessSubs.size === 1) sessConnect();
          else if (sessCache) Promise.resolve().then(function () { if (sessSubs.has(wrap) && sessCache) wrap(sessCache[0], sessCache[1]); });
          return function () {
            if (sessSubs.delete(wrap) && sessSubs.size === 0) sessDisconnect();
          };
        },
        stop: function (id) {
          return post("session", { t: C.token, op: "stop", thread: th || "", id: typeof id === "string" ? id : "" }, sessionErr, "unavailable").then(function () {});
        },
      });
    },
  });

  // -- trace --------------------------------------------------------------
  var setTraceInspect = function () {};
  var trace = (function makeTrace() {
    var SYM_PLACES = Symbol.for("claude.places");
    var SYM_TRACED = Symbol.for("claude.traced");
    var evalFn = function (v, arg) { return typeof v === "function" ? v(arg) : v; };
    var flatten = function (v) {
      if (v && v.call && !v.later) return flatten(v());
      var arr = v && v.records !== undefined ? v.records : v;
      if (Array.isArray(arr)) {
        var out = [];
        arr.forEach(function (x) { out = out.concat(flatten(x)); });
        return out;
      }
      return v && !v.onInspect ? [v] : [];
    };
    var isInspecting = function () { return !!(document.documentElement && document.documentElement.hasAttribute("data-inspecting")); };
    var placed = function (x) { var p = window[SYM_PLACES]; return (p && typeof p.placed === "function" ? p.placed(x) : null) || {}; };
    var pathOfRef = function (x) {
      if (!x) return "";
      if (x.ref || (x.path && x.get)) {
        var p = window[SYM_PLACES];
        return (p && typeof p.path === "function" ? p.path(x) : null) || (x.ref || x).path;
      }
      return x.path !== undefined ? x.path : x;
    };
    function resolveList(kind, items, fieldSpec) {
      var fields = flatten(fieldSpec), list = flatten(items);
      var extra = list.length > 200 && !list[200][SYM_TRACED] ? list.splice(200) : [];
      var out = [];
      list.forEach(function (it) {
        if (it[SYM_TRACED]) {
          var v = it.valueOf();
          var hasOther = Object.keys(v).some(function (k) { return !/^(from|writes|code)$/.test(k); });
          if ((v.code && v.code.trim) || hasOther) out.push(it);
          else out = out.concat(evalFn(v[kind] || v.from || []));
          return;
        }
        var p = pathOfRef(it);
        if (typeof p === "string" && p.trim()) {
          (fields.length ? fields : [undefined]).forEach(function (f) {
            out.push(Object.assign({ path: p, field: f }, placed(it)));
          });
        } else if (p && typeof p.code === "string" && p.code.trim()) {
          out.push(p);
        } else {
          out.push({ label: "Not traced" });
        }
      });
      if (extra.length) {
        var firstPath = String(pathOfRef(extra[0]) || "");
        out.push(Object.assign({ path: firstPath.slice(0, firstPath.lastIndexOf("/") + 1), label: extra.length + " more" }, placed(extra[0])));
      }
      return out;
    }
    var ATTRS = ["from", "writes", "label", "value", "props", "code", "draft", "at"].map(function (k) {
      return {
        k: k,
        enumerable: true,
        get: function () {
          try {
            var v = evalFn(this.valueOf()[k]);
            if (v === undefined) v = null;
            if (k === "code" && v && v.stack) {
              return JSON.stringify(String(v.stack).replace(/\?\S*(?=:\d+:\d+)/g, "").split(/[\s(@)]/).filter(function (s) { return /:\d+:\d+$/.test(s); }).slice(2, 5));
            }
            return JSON.stringify(k === "code" && v !== null ? [].concat(v) : v);
          } catch (e) { fail(null, e); return "null"; }
        },
      };
    });
    function TraceNode(parent, kind, target, fieldSpec, dp, df) {
      this._p = parent;
      this._k = kind;
      this._t = target;
      this._f = fieldSpec;
      this._err = null;
      var pathVal = dp !== undefined ? dp : parent && parent["data-path"];
      var fieldVal = df !== undefined ? df : parent && parent["data-field"];
      if (typeof pathVal === "string" && pathVal.trim()) {
        this["data-path"] = pathVal;
        if (fieldVal) this["data-field"] = String(fieldVal);
      }
      if (parent && isInspecting()) {
        this._err = new Error();
        for (var i = 0; i < ATTRS.length; i++) {
          if (this[SYM_TRACED](ATTRS[i].k)) Object.defineProperty(this, "data-trace-" + ATTRS[i].k, ATTRS[i]);
        }
      }
    }
    TraceNode.prototype[SYM_TRACED] = function (k, tgt) {
      tgt = tgt !== undefined ? tgt : this._t;
      if (k === "code" || k === this._k) return true;
      if (!this._k && placed(tgt)[k]) return true;
      if (this._k === "with" && tgt && (tgt[SYM_TRACED] ? tgt[SYM_TRACED](k) : tgt[k] !== undefined)) return true;
      return !!(this._p && this._p[SYM_TRACED](k));
    };
    TraceNode.prototype.shows = function (target, field) {
      var p = target && pathOfRef(target);
      if (field && (field.map || field.call)) return new TraceNode(this, "from", target, field);
      if (target && typeof p === "string" && p.trim()) return new TraceNode(this, "", target, 0, p, field == null ? null : field);
      return new TraceNode(this, "with", p && typeof p.code === "string" && p.code.trim() ? p : null, 0);
    };
    TraceNode.prototype.from = function (src, field) { return new TraceNode(this, "from", src, field); };
    TraceNode.prototype.writes = function (dst, field) { return new TraceNode(this, "writes", dst, field); };
    TraceNode.prototype.with = function (extra) {
      var dp = extra && extra["data-path"];
      return new TraceNode(this, "with", extra && !extra.onInspect ? extra : null, 0, dp, dp ? (extra["data-field"] == null ? null : extra["data-field"]) : undefined);
    };
    TraceNode.prototype.on = function (el) {
      if (!el || el.canvas) { if (el && typeof el.trace === "function") el.trace(this); return el; }
      if (typeof el.setAttribute === "function") {
        if (el.trace) {
          for (var oldK in el.trace) if (Object.prototype.hasOwnProperty.call(el.trace, oldK) && !(oldK in this)) el.removeAttribute(oldK);
        }
        for (var k in this) if (k.indexOf("data-") === 0) el.setAttribute(k, this[k]);
      } else if (!el.trace && !this._err) {
        this._err = new Error();
      }
      el.trace = this;
      return el;
    };
    TraceNode.prototype.valueOf = function (arg) {
      var k = this._k;
      var base = this._p ? this._p.valueOf(arg) : {};
      var own = null;
      if (k === "with") {
        var r = evalFn(this._t, arg);
        own = r && typeof r.valueOf === "function" ? r.valueOf(arg) : r;
      } else if (k) {
        own = {};
        var self = this;
        own[k] = function () { return resolveList(k, self._t, self._f); };
      }
      var merged = Object.assign({}, base, own || {});
      ["from", "writes"].forEach(function (fk) {
        if (base[fk] && own && own[fk]) merged[fk] = function () { return [].concat(evalFn(base[fk]), evalFn(own[fk])); };
      });
      if (!k) {
        merged.path = this["data-path"];
        merged.field = this["data-field"];
        Object.assign(merged, placed(this._t));
      }
      if (this._err && (!merged.code || merged.code.stack)) merged.code = this._err;
      return merged;
    };
    TraceNode.prototype.toJSON = function () {
      var v = this.valueOf();
      ["from", "writes", "props"].forEach(function (k) { if (v[k] !== undefined) v[k] = evalFn(v[k]); });
      if (v.code && v.code.stack) delete v.code;
      return JSON.parse(JSON.stringify(v));
    };
    TraceNode.prototype[Symbol.toPrimitive] = function () {
      var t = !this._err && isInspecting() ? new TraceNode(this, "with", 0, 0) : this;
      var out = "";
      for (var k in t) {
        if (k.indexOf("data-") === 0) {
          out += " " + k + "='" + String(t[k]).replace(/['&<]/g, function (ch) { return "&#" + ch.charCodeAt(0) + ";"; }) + "'";
        }
      }
      return out;
    };
    var traceTip = null, traceStyle = null, traceMove = null;
    setTraceInspect = function (on) {
      var root = document.documentElement;
      if (!root) return;
      if (!on) {
        root.removeAttribute("data-inspecting");
        if (traceMove) { document.removeEventListener("pointermove", traceMove, true); traceMove = null; }
        if (traceStyle) { traceStyle.remove(); traceStyle = null; }
        if (traceTip) { traceTip.remove(); traceTip = null; }
        return;
      }
      root.setAttribute("data-inspecting", "1");
      if (!traceStyle) {
        traceStyle = document.createElement("style");
        traceStyle.setAttribute("data-magpie-trace-ui", "1");
        traceStyle.textContent = "[data-path],[data-trace-from],[data-trace-writes],[data-trace-label]{outline:1.5px dashed #0a84ff!important;outline-offset:2px!important;cursor:help!important}#__magpie_trace_tip{position:fixed;z-index:2147483647;pointer-events:none;max-width:340px;padding:8px 10px;border-radius:8px;background:rgba(18,20,24,.94);color:#f5f7fa;font:11.5px/1.45 ui-monospace,SFMono-Regular,Menlo,monospace;box-shadow:0 8px 24px rgba(0,0,0,.35);white-space:pre-wrap;word-break:break-word;display:none}";
        (document.head || root).appendChild(traceStyle);
      }
      if (!traceTip) {
        traceTip = document.createElement("div");
        traceTip.id = "__magpie_trace_tip";
        traceTip.setAttribute("data-magpie-trace-ui", "1");
        (document.body || root).appendChild(traceTip);
      }
      if (!traceMove) {
        traceMove = function (ev) {
          if (!traceTip) return;
          var cur = ev.target, hit = null;
          while (cur && cur.nodeType === 1) {
            if (cur.trace || (cur.hasAttribute && (cur.hasAttribute("data-path") || cur.hasAttribute("data-trace-from") || cur.hasAttribute("data-trace-writes") || cur.hasAttribute("data-trace-label")))) {
              hit = cur;
              break;
            }
            cur = cur.parentElement;
          }
          if (!hit) { traceTip.style.display = "none"; return; }
          var info = {};
          if (hit.trace && typeof hit.trace.toJSON === "function") {
            try { info = hit.trace.toJSON(); } catch (_) {}
          }
          ["data-path", "data-field", "data-trace-label", "data-trace-from", "data-trace-writes"].forEach(function (attr) {
            var val = hit.getAttribute && hit.getAttribute(attr);
            if (val != null && info[attr] === undefined) info[attr] = val;
          });
          var lines = [];
          if (info.label || info["data-trace-label"]) lines.push("label: " + (info.label || info["data-trace-label"]));
          if (info.path || info["data-path"]) lines.push("path: " + (info.path || info["data-path"]) + (info.field || info["data-field"] ? "." + (info.field || info["data-field"]) : ""));
          if (info.from) lines.push("from: " + (typeof info.from === "string" ? info.from : JSON.stringify(info.from)));
          if (info.writes) lines.push("writes: " + (typeof info.writes === "string" ? info.writes : JSON.stringify(info.writes)));
          if (!lines.length) lines.push(JSON.stringify(info));
          traceTip.textContent = lines.join("\n");
          traceTip.style.display = "block";
          var x = Math.min(window.innerWidth - 356, Math.max(8, ev.clientX + 14));
          var y = Math.min(window.innerHeight - 140, Math.max(8, ev.clientY + 14));
          traceTip.style.left = x + "px";
          traceTip.style.top = y + "px";
        };
        document.addEventListener("pointermove", traceMove, true);
      }
    }
    var rootNode = new TraceNode(null, "with", 0, 0);
    return freeze({
      shows: rootNode.shows.bind(rootNode),
      from: rootNode.from.bind(rootNode),
      writes: rootNode.writes.bind(rootNode),
      with: rootNode.with.bind(rootNode),
      on: function (el) { return new TraceNode(rootNode, "with", 0, 0).on(el); },
      canvas: function (el, info) { if (el) el.inspect = Object.assign({}, el.inspect, info); },
      inspecting: isInspecting,
      onInspect: function (fn) {
        if (typeof fn !== "function") throw new TypeError("onInspect takes a function");
        var cur = isInspecting(), el = document.documentElement;
        var mo = el && typeof MutationObserver === "function" ? new MutationObserver(function () {
          var next = isInspecting();
          if (next !== cur) { cur = next; fn(next); }
        }) : null;
        if (mo) mo.observe(el, { attributeFilter: ["data-inspecting"] });
        return function () { if (mo) mo.disconnect(); };
      },
      toString: function () { return ""; },
    });
  })();

  // -- ui -----------------------------------------------------------------
  var uiHelloSent = false;
  function ensureUIHello() {
    if (!uiHelloSent && framed) {
      uiHelloSent = true;
      whenShell().then(function (up) { if (up) toShell({ type: "ui-hello" }); });
    }
  }
  function makeUIControl(kind, opts) {
    if (!opts || typeof opts.change !== "function" || (opts.at !== undefined && !(opts.at instanceof HTMLElement))) {
      return Promise.reject(dbError("invalid_argument", "ui." + kind + "() needs a change function. If you pass at, it must be an HTML element."));
    }
    ensureUIHello();
    var alive = true, lastSig = null;
    var sub = {
      kind: kind,
      notify: function () {
        if (!alive) return;
        var val = uiLastState[kind] !== undefined ? JSON.parse(JSON.stringify(uiLastState[kind])) : null;
        if (kind === "people" && served.room && val) {
          var peers = lobby().list();
          if (peers.length) {
            val.total = peers.length;
            val.faces = peers.slice(0, 4).map(function (p) { return { initials: p.isMe ? "Y" : "P", color: colorOf(p.peer) }; });
          }
        }
        var sig = JSON.stringify(val);
        if (sig === lastSig) return;
        lastSig = sig;
        try { opts.change(val); } catch (e) { fail(null, e); }
      },
    };
    uiListeners.add(sub);
    sub.notify();
    return Promise.resolve(freeze({
      set: function (patch) {
        if (!alive || !patch || typeof patch !== "object") return Promise.resolve();
        var msg = { type: "ui-action", kind: kind };
        if (patch.open !== undefined) msg.open = !!patch.open;
        if (patch.menu !== undefined) msg.menu = !!patch.menu;
        if (patch.list !== undefined) msg.list = !!patch.list;
        if (kind === "comment" && Object.prototype.hasOwnProperty.call(patch, "avoid")) {
          if (patch.avoid === null) {
            msg.popupAt = null;
          } else if (typeof Element === "function" && patch.avoid instanceof Element) {
            var ar = patch.avoid.getBoundingClientRect();
            msg.popupAt = {
              x: Math.max(0, Math.round(ar.x)),
              y: Math.max(0, Math.round(ar.y)),
              width: Math.max(0, Math.round(ar.width)),
              height: Math.max(0, Math.round(ar.height)),
            };
          }
        }
        toShell(msg);
        return Promise.resolve();
      },
      release: function () {
        alive = false;
        uiListeners.delete(sub);
      },
    }));
  }
  function makeUIComposer(opts) {
    var o = opts && typeof opts === "object" ? opts : {};
    if ((o.in !== undefined && !(o.in instanceof Element)) || (o.change !== undefined && typeof o.change !== "function")) {
      return Promise.reject(dbError("invalid_argument", "composer takes {in, change}: an element and a function"));
    }
    var host = o.in || null, wrap = null, input = null, btn = null, working = false, focused = false, alive = true, about = o.about;
    function emit() {
      if (!alive || typeof o.change !== "function") return;
      var empty = !input || !input.value.trim();
      var h = wrap ? Math.max(44, Math.round(wrap.getBoundingClientRect().height)) : 44;
      try { o.change({ working: working, empty: empty, focused: focused, height: h }); } catch (e) { fail(null, e); }
    }
    if (host) {
      wrap = document.createElement("div");
      wrap.style.cssText = "display:flex;align-items:center;gap:6px;padding:6px 8px;border-radius:12px;border:1px solid rgba(128,128,128,.28);background:Canvas;color:CanvasText;box-sizing:border-box;min-height:44px;width:100%";
      input = document.createElement("input");
      input.type = "text";
      input.placeholder = "Ask…";
      input.style.cssText = "flex:1;min-width:0;border:0;outline:0;background:transparent;color:inherit;font:14px/1.3 system-ui,sans-serif";
      btn = document.createElement("button");
      btn.type = "button";
      btn.textContent = "Send";
      btn.style.cssText = "border:0;border-radius:8px;padding:5px 10px;background:#0a84ff;color:#fff;font:500 13px/1 system-ui,sans-serif;cursor:pointer";
      var send = function () {
        var txt = input.value.trim();
        if (!txt || working) return;
        input.value = "";
        working = true;
        btn.disabled = true;
        emit();
        var done = function () { working = false; btn.disabled = false; emit(); };
        if (served.session) {
          agentSession.open().send(txt).then(done, done);
        } else if (served.comments && !composerOnly) {
          comments.sendToClaude({ anchor: { path: "body", x: 0.5, y: 0.5 }, text: txt }).then(done, done);
        } else {
          done();
        }
      };
      input.addEventListener("input", emit);
      input.addEventListener("focus", function () { focused = true; emit(); });
      input.addEventListener("blur", function () { focused = false; emit(); });
      input.addEventListener("keydown", function (e) { if (e.key === "Enter") { e.preventDefault(); send(); } else if (e.key === "Escape") wrap.dispatchEvent(new Event("cancel", { bubbles: true })); });
      btn.addEventListener("click", send);
      wrap.appendChild(input);
      wrap.appendChild(btn);
      host.appendChild(wrap);
      emit();
    } else if (typeof o.change === "function") {
      emit();
    }
    return Promise.resolve(freeze({
      set: function (patch) {
        if (!alive || !patch || typeof patch !== "object") return Promise.resolve();
        if (patch.about !== undefined) about = patch.about;
        if (patch.mode === "open" && input) input.focus();
        if (patch.mode === "hidden" && wrap) wrap.hidden = true;
        if (patch.mode === "open" && wrap) wrap.hidden = false;
        emit();
        return Promise.resolve();
      },
      release: function () {
        alive = false;
        if (wrap) { wrap.remove(); wrap = null; }
        if (typeof o.change === "function") try { o.change(null); } catch (e) {}
      },
    }));
  }
  var ui = freeze({
    share: function (o) { return makeUIControl("share", o); },
    comment: function (o) { return makeUIControl("comment", o); },
    people: function (o) { return makeUIControl("people", o); },
    composer: makeUIComposer,
  });
  if (served.ui && typeof customElements !== "undefined") {
    var UI_STYLE = ":host{display:inline-flex;vertical-align:middle}:host([hidden]){display:none!important}button{all:unset;box-sizing:border-box;display:inline-flex;align-items:center;gap:6px;height:28px;padding:0 10px;border-radius:8px;font:13px/1 system-ui,sans-serif;cursor:pointer;background:color-mix(in srgb,currentColor 6%,transparent)}:host([open]) button{background:color-mix(in srgb,currentColor 14%,transparent)}";
    ["share", "comment", "people"].forEach(function (kind) {
      var tag = "claude-" + kind;
      if (customElements.get(tag)) return;
      customElements.define(tag, class extends HTMLElement {
        constructor() {
          super();
          var sr = this.attachShadow({ mode: "open" });
          var st = document.createElement("style");
          st.textContent = UI_STYLE;
          this._btn = document.createElement("button");
          this._btn.type = "button";
          this._state = null;
          this._ctl = null;
          sr.append(st, document.createElement("slot"), this._btn);
          this._btn.addEventListener("click", () => {
            if (this._ctl && this._state && !this._state.disabled) {
              this._ctl.set({ open: !this._state.open });
            }
          });
        }
        connectedCallback() {
          this._p = ui[kind]({
            at: this,
            change: (s) => {
              this._state = s;
              this.hidden = !s;
              if (!s) return;
              this.toggleAttribute("open", !!s.open);
              this.toggleAttribute("disabled", !!s.disabled);
              if (s.count != null) this.setAttribute("count", String(s.count));
              if (s.total != null) this.setAttribute("total", String(s.total));
              if (s.badge) this.setAttribute("badge", String(s.badge));
              else this.removeAttribute("badge");
              this._btn.textContent = kind === "people" ? (s.label || "People") + " (" + (s.total || 1) + ")" : (s.label || kind) + (s.count ? " " + s.count : "");
            },
          });
          this._p.then((ctl) => { this._ctl = ctl; });
        }
        disconnectedCallback() {
          if (this._p) this._p.then((ctl) => ctl.release());
        }
      });
    });
    if (!customElements.get("claude-header")) {
      customElements.define("claude-header", class extends HTMLElement {
        constructor() {
          super();
          var sr = this.attachShadow({ mode: "open" });
          var st = document.createElement("style");
          st.textContent = ":host{display:flex;align-items:center;gap:6px;padding:4px 8px}div{display:flex;align-items:center;gap:4px;margin-inline-start:auto}";
          var right = document.createElement("div");
          ["people", "comment", "share"].forEach(function (k) { right.appendChild(document.createElement("claude-" + k)); });
          sr.append(st, document.createElement("slot"), right);
        }
      });
    }
    if (!customElements.get("claude-composer")) {
      customElements.define("claude-composer", class extends HTMLElement {
        constructor() {
          super();
          var sr = this.attachShadow({ mode: "open" });
          var st = document.createElement("style");
          st.textContent = ":host{display:block;max-width:100%}@media print{:host{display:none}}";
          this._seat = document.createElement("div");
          sr.append(st, this._seat, document.createElement("slot"));
        }
        connectedCallback() {
          this._p = ui.composer({
            in: this._seat,
            grows: "up",
            about: this.about,
            change: (s) => { this.toggleAttribute("available", !!s); },
          });
        }
        disconnectedCallback() {
          if (this._p) this._p.then((ctl) => ctl.release());
        }
      });
    }
  }

  // -- endpoints (contract 0.2.110) ---------------------------------------
  var epErr = function (code, message) {
    var e = new Error(message || code);
    e.name = "EndpointsError";
    e.code = code;
    return e;
  };
  var endpoints = (function () {
    var METHODS = { GET: 1, POST: 1, PUT: 1, PATCH: 1, DELETE: 1 };
    var PATH_RE = /^\/[A-Za-z0-9._~!$&'()*+,;=:@%/-]*$/;
    var HDR_RE = /^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/;
    var cachedRaw = null, cachedSpec = null, cachedCompiled = null;
    function getSpec() {
      var rawCfg = C.caps.endpoints && typeof C.caps.endpoints === "object" ? C.caps.endpoints : {};
      if (cachedSpec && cachedRaw === rawCfg) return { spec: cachedSpec, compiled: cachedCompiled };
      cachedRaw = rawCfg;
      var pathsCopy = {};
      if (rawCfg.paths && typeof rawCfg.paths === "object" && !Array.isArray(rawCfg.paths)) {
        try {
          var parsed = JSON.parse(JSON.stringify(rawCfg.paths));
          if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
            Object.keys(parsed).forEach(function (k) {
              if (parsed[k] && typeof parsed[k] === "object" && !Array.isArray(parsed[k])) pathsCopy[k] = parsed[k];
            });
          }
        } catch (e) {}
      }
      var infoObj = rawCfg.info && typeof rawCfg.info === "object" ? rawCfg.info : {};
      cachedSpec = deepFreeze({
        openapi: typeof rawCfg.openapi === "string" ? rawCfg.openapi : "3.1.0",
        info: { title: typeof infoObj.title === "string" ? infoObj.title : "", version: typeof infoObj.version === "string" ? infoObj.version : "" },
        paths: pathsCopy
      });
      cachedCompiled = Object.keys(cachedSpec.paths).filter(function (p) { return p.indexOf("/") === 0; }).map(function (p) {
        var methods = {};
        Object.keys(cachedSpec.paths[p] || {}).forEach(function (m) {
          var up = m.toUpperCase();
          if (METHODS[up]) methods[up] = 1;
        });
        var clean = p.length > 1 && p.slice(-1) === "/" ? p.slice(0, -1) : p;
        var segs = clean.slice(1).split("/").map(function (s) { return /^\{.+\}$/.test(s) ? null : s; });
        return { segs: segs, methods: methods };
      });
      return { spec: cachedSpec, compiled: cachedCompiled };
    }
    function matchesSpec(method, p) {
      var compiled = getSpec().compiled;
      if (!compiled.length) return true;
      var clean = p.length > 1 && p.slice(-1) === "/" ? p.slice(0, -1) : p;
      var segs = clean.slice(1).split("/");
      return compiled.some(function (r) {
        return r.methods[method] && r.segs.length === segs.length && r.segs.every(function (s, i) { return s === null ? segs[i] !== "" : s === segs[i]; });
      });
    }
    function b64ToU8(b64) {
      var s = atob(b64);
      var out = new Uint8Array(s.length);
      for (var i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
      return out;
    }
    function u8ToB64(u8) {
      var s = "";
      for (var i = 0; i < u8.length; i++) s += String.fromCharCode(u8[i]);
      return btoa(s);
    }
    function toResponse(raw) {
      if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
      var status = raw.status;
      if (typeof status !== "number" || Math.floor(status) !== status || status < 200 || status > 599) return null;
      var empty = status === 204 || status === 205 || status === 304;
      var hdrs = new Headers();
      if (raw.headers && typeof raw.headers === "object") {
        Object.keys(raw.headers).forEach(function (k) {
          var v = raw.headers[k];
          if (typeof v === "string" && HDR_RE.test(k) && !/^set-cookie2?$/i.test(k) && !/[\r\n\0]/.test(v)) hdrs.append(k, v);
        });
      }
      if (empty) return new Response(null, { status: status, headers: hdrs });
      if (raw.isBase64 && typeof raw.bodyBase64 === "string") {
        if (!hdrs.has("content-type")) hdrs.set("content-type", "application/octet-stream");
        return new Response(b64ToU8(raw.bodyBase64), { status: status, headers: hdrs });
      }
      if (Array.isArray(raw.chunks)) {
        if (!hdrs.has("content-type")) hdrs.set("content-type", "text/event-stream; charset=utf-8");
        var enc = new TextEncoder();
        var stream = new ReadableStream({
          start: function (controller) {
            raw.chunks.forEach(function (ch) { controller.enqueue(enc.encode(String(ch))); });
            controller.close();
          }
        });
        return new Response(stream, { status: status, headers: hdrs });
      }
      var ct = (hdrs.get("content-type") || "").toLowerCase();
      if (typeof raw.body === "string" && ct && ct.indexOf("application/json") < 0) {
        return new Response(raw.body, { status: status, headers: hdrs });
      }
      if (!hdrs.has("content-type")) hdrs.set("content-type", "application/json");
      return new Response(JSON.stringify(raw.body === undefined ? null : raw.body), { status: status, headers: hdrs });
    }
    function encodeEndpointBody(b) {
      if (typeof FormData === "function" && b instanceof FormData) {
        var fields = {}, fileJobs = [];
        b.forEach(function (val, key) {
          if (typeof Blob === "function" && val instanceof Blob) {
            fileJobs.push(val.arrayBuffer().then(function (ab) {
              var u8 = new Uint8Array(ab);
              if (u8.length > 524288) throw epErr("invalid_request", "FormData file exceeds 512 KiB");
              return { name: String(key), filename: typeof val.name === "string" ? val.name : String(key), contentType: val.type || "application/octet-stream", dataBase64: u8ToB64(u8) };
            }));
          } else {
            fields[String(key)] = String(val);
          }
        });
        return Promise.all(fileJobs).then(function (files) { return { formFields: fields, formFiles: files }; });
      }
      if (b instanceof Uint8Array || b instanceof ArrayBuffer) {
        var u8 = b instanceof Uint8Array ? b : new Uint8Array(b);
        if (u8.length > 524288) return Promise.reject(epErr("invalid_request", "binary body exceeds 512 KiB"));
        return Promise.resolve({ bodyBase64: u8ToB64(u8) });
      }
      var bs;
      try { bs = JSON.stringify(b); } catch (e) { return Promise.reject(epErr("invalid_request", "body must be JSON-serializable")); }
      if (typeof bs !== "string" || bs.length > 65536) return Promise.reject(epErr("invalid_request", "body must be JSON-serializable and <=64 KiB"));
      return Promise.resolve({ body: JSON.parse(bs) });
    }
    return freeze({
      openapi: function () { return Promise.resolve(getSpec().spec); },
      fetch: function (p, init) {
        if (typeof p !== "string" || p.indexOf("/") !== 0) return Promise.reject(epErr("invalid_request", 'path must be a string starting with "/"'));
        if (p.length > 200) return Promise.reject(epErr("invalid_request", "path exceeds 200 characters"));
        if (!PATH_RE.test(p)) return Promise.reject(epErr("invalid_request", "path may hold only URL path characters"));
        if (init !== undefined && (!init || typeof init !== "object" || Array.isArray(init))) return Promise.reject(epErr("invalid_request", "init must be an object"));
        var o = init || {};
        var method = o.method === undefined ? "GET" : String(o.method).toUpperCase();
        if (!METHODS[method]) return Promise.reject(epErr("invalid_request", "method must be GET, POST, PUT, PATCH, or DELETE"));
        var reqBody = { t: C.token, method: method, path: p };
        if (o.query !== undefined) {
          if (!o.query || typeof o.query !== "object" || Array.isArray(o.query)) return Promise.reject(epErr("invalid_request", "query must be a plain object of strings"));
          var qs = JSON.stringify(o.query), qobj = JSON.parse(qs), qkeys = Object.keys(qobj);
          if (qkeys.length > 32 || qs.length > 16384 || qkeys.some(function (k) { return !k || k.length > 64 || typeof qobj[k] !== "string"; })) {
            return Promise.reject(epErr("invalid_request", "query must have at most 32 string entries (<=16 KiB)"));
          }
          reqBody.query = qobj;
        }
        if (o.headers && typeof o.headers === "object" && !Array.isArray(o.headers)) {
          var hdrMap = {};
          Object.keys(o.headers).slice(0, 32).forEach(function (hk) {
            if (HDR_RE.test(hk) && typeof o.headers[hk] === "string") hdrMap[hk.toLowerCase()] = o.headers[hk];
          });
          if (Object.keys(hdrMap).length) reqBody.headers = hdrMap;
        }
        if (o.body !== undefined && method === "GET") return Promise.reject(epErr("invalid_request", "a GET carries no body"));
        if (!matchesSpec(method, p)) return Promise.reject(epErr("invalid_request", "no endpoint for " + method + " " + p + " is declared by this artifact"));
        var sig = o.signal;
        if (sig != null && !(sig instanceof AbortSignal)) return Promise.reject(epErr("invalid_request", "signal must be an AbortSignal"));
        if (sig && sig.aborted) return Promise.reject(epErr("cancelled", "the call was cancelled"));
        var url = C.shared && session ? session.api + "/endpoints" : C.api + "/endpoints";
        var tok = C.shared && session ? session.token : C.token;
        reqBody.t = tok;
        var prep = o.body !== undefined ? encodeEndpointBody(o.body) : Promise.resolve({});
        return prep.then(function (extra) {
          Object.assign(reqBody, extra);
          return fetch(url, { method: "POST", body: JSON.stringify(reqBody), headers: { "Content-Type": "text/plain" }, cache: "no-store", signal: sig });
        }).then(function (r) {
          return r.json().catch(function () { return { error: { code: "upstream_error", message: "status " + r.status } }; }).then(function (j) {
            if (j && j.error) throw epErr(j.error.code || "tool_error", j.error.message || "endpoint error");
            var resp = toResponse(j);
            if (!resp) throw epErr("tool_error", "handler returned a malformed response");
            return resp;
          });
        }, function (e) {
          if (e && e.name === "AbortError") throw epErr("cancelled", "the call was cancelled");
          throw epErr("upstream_error", (e && e.message) || "endpoint unreachable");
        });
      }
    });
  })();

  // -- server (local-first sync engine, contract 0.2.110) -----------------
  var server = (function () {
    var cfg = C.caps.server && typeof C.caps.server === "object" ? C.caps.server : {};
    var scope = cfg.scope || "artifact";
    var seq = 0, journal = [], state = {}, computed = {}, texts = {}, files = {}, unsent = [];
    // told: the newest seq heard of, which a sync already on its way may
    // have left before
    var syncState = "idle", es = null, syncing = null, told = 0;
    var jSubs = new Set(), uSubs = new Set(), cSubs = new Set(), sSubs = new Set(), tSubs = {}, fSubs = new Set();
    var lazyCache = {}, followingPeer = null;
    function canonJSON(v) {
      if (v === null || typeof v !== "object") return JSON.stringify(v);
      if (Array.isArray(v)) return "[" + v.map(canonJSON).join(",") + "]";
      var ks = Object.keys(v).sort();
      return "{" + ks.map(function (k) { return JSON.stringify(k) + ":" + canonJSON(v[k]); }).join(",") + "}";
    }
    function fnvHex(str) {
      var h = 2166136261 >>> 0;
      for (var i = 0; i < str.length; i++) { h ^= str.charCodeAt(i); h = Math.imul(h, 16777619) >>> 0; }
      return ("00000000" + h.toString(16)).slice(-8);
    }
    function digestHash() {
      var raw = canonJSON({ state: state, texts: texts, files: Object.keys(files).sort() });
      if (typeof crypto !== "undefined" && crypto.subtle && typeof crypto.subtle.digest === "function") {
        return crypto.subtle.digest("SHA-256", new TextEncoder().encode(raw)).then(function (buf) {
          var arr = new Uint8Array(buf), out = "";
          for (var i = 0; i < arr.length; i++) out += (arr[i] < 16 ? "0" : "") + arr[i].toString(16);
          return out;
        });
      }
      return Promise.resolve("fnv_" + fnvHex(raw));
    }
    var UKEY = "magpie.srv." + (C.id || "local") + ".unsent";
    try {
      var saved = localStorage.getItem(UKEY);
      if (saved) { var parsed = JSON.parse(saved); if (Array.isArray(parsed)) unsent = parsed; }
    } catch (e) {}
    function persistUnsent() {
      try {
        if (unsent.length) localStorage.setItem(UKEY, JSON.stringify(unsent));
        else localStorage.removeItem(UKEY);
      } catch (e) {}
      uSubs.forEach(function (fn) { try { fn(unsent.slice()); } catch (e) { fail(null, e); } });
    }
    function setSyncState(next) {
      if (syncState === next) return;
      syncState = next;
      sSubs.forEach(function (fn) { try { fn(syncState); } catch (e) { fail(null, e); } });
    }
    function emitText(k) {
      if (!tSubs[k]) return;
      var val = texts[k] || "";
      tSubs[k].forEach(function (fn) { try { fn(val); } catch (e) { fail(null, e); } });
    }
    function applySnap(snap) {
      if (!snap || typeof snap !== "object") return;
      if (typeof snap.seq === "number") seq = Math.max(seq, snap.seq);
      if (snap.state && typeof snap.state === "object") state = snap.state;
      if (snap.computed && typeof snap.computed === "object") {
        computed = snap.computed;
        cSubs.forEach(function (fn) { try { fn(Object.assign({}, computed)); } catch (e) { fail(null, e); } });
      }
      if (snap.texts && typeof snap.texts === "object") {
        var prevTexts = texts;
        texts = snap.texts;
        Object.keys(texts).forEach(function (k) { if (prevTexts[k] !== texts[k]) emitText(k); });
      }
      if (snap.files && typeof snap.files === "object") files = snap.files;
      if (Array.isArray(snap.journal) && snap.journal.length) {
        var known = {};
        journal.forEach(function (o) { known[o.id] = 1; });
        var added = [];
        snap.journal.forEach(function (o) { if (!known[o.id]) { journal.push(o); added.push(o); } });
        if (added.length) jSubs.forEach(function (fn) { try { fn(added.slice()); } catch (e) { fail(null, e); } });
      }
    }
    function srvPost(body) {
      var url = C.shared && session ? session.api + "/server" : C.api + "/server";
      var tok = C.shared && session ? session.token : C.token;
      return fetch(url, { method: "POST", body: JSON.stringify(Object.assign({ t: tok }, body)), headers: { "Content-Type": "text/plain" }, cache: "no-store" })
        .then(function (r) {
          return r.json().catch(function () { return { error: { code: "unavailable", message: "status " + r.status } }; });
        })
        .then(function (j) {
          if (j && j.error) throw dbError(j.error.code || "unavailable", j.error.message || "server error");
          return j;
        });
    }
    function ensureSSE() {
      if (C.shared) {
        onSharedServer = function (m) {
          if (typeof m.seq === "number" && m.seq > seq) { told = m.seq; doSync(); }
        };
        return;
      }
      if (es) return;
      // magpie tells its seq on opening, so what came while the stream was
      // down is synced too
      es = stream("/server/events", function (m) {
        if (typeof m.seq === "number" && m.seq > seq) { told = m.seq; doSync(); }
      });
    }
    // A sync takes at most 200 ops (server_sync.go) and 1 MiB with all else
    // in it; what is left goes next. most is halved when one is refused, to
    // find the op that was: it is dropped, as it would be refused for good
    // and hold back everything queued after it.
    var most = 200;
    function nextBatch() {
      var n = 0, size = 0, enc = new TextEncoder();
      while (n < unsent.length && n < most) {
        size += enc.encode(JSON.stringify(unsent[n])).length + 1;
        if (n && size > 900000) break;
        n++;
      }
      return unsent.slice(0, n);
    }
    function refused(err) {
      return ["limit_reached", "quota_exceeded", "invalid_argument"].indexOf(err && err.code) >= 0;
    }
    function doSync() {
      if (syncing) return syncing;
      var more = false, dropped = null;
      ensureSSE();
      setSyncState("syncing");
      var batch = nextBatch();
      syncing = srvPost({ op: batch.length ? "sync" : "get", sinceSeq: seq, ops: batch }).then(function (snap) {
        if (batch.length) {
          var sentIds = {};
          batch.forEach(function (o) { sentIds[o.id] = 1; });
          unsent = unsent.filter(function (o) { return !sentIds[o.id]; });
          persistUnsent();
        }
        applySnap(snap);
        var behind = told > seq;
        told = 0;
        if (unsent.length || behind) more = true;
        else { most = 200; setSyncState("synced"); }
        return snap;
      }, function (err) {
        if (batch.length && refused(err)) {
          more = true;
          if (batch.length > 1) { most = batch.length >> 1; return; }
          unsent = unsent.filter(function (o) { return o !== batch[0]; });
          most = 200;
          persistUnsent();
          dropped = err;
          console.warn("server: " + err.message);
          return;
        }
        setSyncState("offline");
        throw err;
      }).finally(function () { syncing = null; }).then(function (snap) {
        if (!more) return snap;
        return dropped ? doSync().then(function () { throw dropped; }) : doSync();
      });
      return syncing;
    }
    function enqueue(op) {
      var item = Object.assign({ id: "op_" + Date.now().toString(36) + "_" + Math.random().toString(36).slice(2, 8) }, op);
      // Optimistic local apply
      if (item.kind === "text" && item.key && item.textOp) {
        var cur = texts[item.key] || "";
        if (typeof item.textOp.set === "string") texts[item.key] = item.textOp.set;
        else {
          var idx = Math.max(0, Math.min(cur.length, item.textOp.index | 0));
          var del = Math.max(0, Math.min(cur.length - idx, item.textOp.delete | 0));
          texts[item.key] = cur.slice(0, idx) + String(item.textOp.insert || "") + cur.slice(idx + del);
        }
        emitText(item.key);
      } else if ((item.kind === "set" || !item.kind) && item.key) {
        state[item.key] = item.value;
      } else if (item.kind === "delete" && item.key) {
        delete state[item.key];
      }
      unsent.push(item);
      persistUnsent();
      return doSync().then(function () { return item; }, function () { return item; });
    }
    return freeze({
      scope: scope,
      sync: doSync,
      state: function () { return Object.assign({}, state); },
      onState: function (fn) { sSubs.add(fn); return function () { sSubs.delete(fn); }; },
      journal: freeze({
        append: function (op) { return enqueue(op && typeof op === "object" ? op : { kind: "custom", value: op }); },
        list: function (since) {
          var s = Number(since) || 0;
          return journal.filter(function (o) { return (o.seq || 0) > s; });
        },
        onAppend: function (fn) { jSubs.add(fn); return function () { jSubs.delete(fn); }; }
      }),
      unsent: freeze({
        list: function () { return unsent.slice(); },
        count: function () { return unsent.length; },
        flush: doSync,
        onChange: function (fn) { uSubs.add(fn); return function () { uSubs.delete(fn); }; }
      }),
      computed: freeze({
        get: function (k) { return computed[k]; },
        all: function () { return Object.assign({}, computed); },
        onChange: function (fn) { cSubs.add(fn); return function () { cSubs.delete(fn); }; }
      }),
      text: freeze({
        get: function (k) { return texts[k] || ""; },
        set: function (k, v) { return enqueue({ kind: "text", key: String(k), textOp: { set: String(v) } }); },
        splice: function (k, index, delCount, insert) { return enqueue({ kind: "text", key: String(k), textOp: { index: index | 0, delete: delCount | 0, insert: String(insert || ""), baseSeq: seq } }); },
        onChange: function (k, fn) {
          k = String(k);
          (tSubs[k] = tSubs[k] || new Set()).add(fn);
          return function () { if (tSubs[k]) tSubs[k].delete(fn); };
        }
      }),
      files: freeze({
        list: function () { return doSync().then(function () { return Object.values(files); }); },
        put: function (name, data, contentType) {
          return srvPost({ op: "file_put", name: String(name), text: String(data || ""), contentType: contentType || "text/plain" }).then(function (r) {
            if (r && r.file) files[r.file.name] = r.file;
            return r.file;
          });
        },
        get: function (name) { return doSync().then(function () { return files[String(name)] || null; }); },
        delete: function (name) {
          return srvPost({ op: "file_delete", name: String(name) }).then(function (r) {
            delete files[String(name)];
            return !!(r && r.deleted);
          });
        }
      }),
      lazy: freeze({
        load: function (key, loader) {
          key = String(key);
          if (Object.prototype.hasOwnProperty.call(lazyCache, key)) return lazyCache[key];
          var p = (typeof loader === "function" ? Promise.resolve().then(function () { return loader(key); }) : doSync().then(function () {
            return Object.prototype.hasOwnProperty.call(state, key) ? state[key] : (Object.prototype.hasOwnProperty.call(files, key) ? files[key] : null);
          }));
          lazyCache[key] = p;
          return p;
        },
        loaded: function () { return Object.keys(lazyCache); },
        invalidate: function (key) {
          if (key === undefined) lazyCache = {};
          else delete lazyCache[String(key)];
        }
      }),
      digest: freeze({
        hash: digestHash,
        verify: function (expected) {
          return digestHash().then(function (h) { return h === String(expected || ""); });
        }
      }),
      capture: freeze({
        snapshot: function () {
          return deepFreeze({
            seq: seq,
            state: JSON.parse(JSON.stringify(state)),
            computed: JSON.parse(JSON.stringify(computed)),
            texts: JSON.parse(JSON.stringify(texts)),
            files: JSON.parse(JSON.stringify(files)),
            capturedAt: new Date().toISOString()
          });
        },
        restore: function (snap) {
          if (!snap || typeof snap !== "object") return Promise.reject(dbError("invalid_argument", "restore requires a snapshot object"));
          var ops = [];
          var targetState = snap.state && typeof snap.state === "object" ? snap.state : {};
          Object.keys(state).forEach(function (k) {
            if (!Object.prototype.hasOwnProperty.call(targetState, k)) ops.push({ kind: "delete", key: k });
          });
          Object.keys(targetState).forEach(function (k) {
            ops.push({ kind: "set", key: k, value: targetState[k] });
          });
          var targetTexts = snap.texts && typeof snap.texts === "object" ? snap.texts : {};
          Object.keys(targetTexts).forEach(function (k) {
            ops.push({ kind: "text", key: k, textOp: { set: String(targetTexts[k]) } });
          });
          return ops.reduce(function (p, op) { return p.then(function () { return enqueue(op); }); }, Promise.resolve()).then(function () { return doSync(); });
        }
      }),
      follow: freeze({
        follow: function (peerId) {
          followingPeer = peerId ? String(peerId) : null;
          fSubs.forEach(function (fn) { try { fn(followingPeer); } catch (e) { fail(null, e); } });
          return followingPeer;
        },
        unfollow: function () {
          followingPeer = null;
          fSubs.forEach(function (fn) { try { fn(null); } catch (e) { fail(null, e); } });
        },
        following: function () { return followingPeer; },
        onFollow: function (fn) { fSubs.add(fn); return function () { fSubs.delete(fn); }; }
      })
    });
  })();

  // -- call (full-duplex voice session, contract 0.2.110) -----------------
  var callReqN = 0, callWait = {}, handleCallEvent = function () {};
  var voiceCall = (function () {
    var curState = "idle", starting = false, activeTools = null, sharedSrc = null, sharedFrameTimer = null, lastFrameSig = "", lastFrameAt = 0;
    var stateSubs = new Set();
    var evNames = { user: "onUser", reply: "onReply", replyText: "onReplyText", word: "onWord", record: "onRecord", error: "onError", switch: "onSwitch", closing: "onClosing", share: "onShare", end: "onEnd" };
    var evSubs = {};
    Object.keys(evNames).forEach(function (k) { evSubs[k] = new Set(); });
    function callErr(code, msg) { var e = new Error(msg || code); e.name = "CallError"; e.code = code; return e; }
    function emit(set, payload) {
      Array.from(set).forEach(function (fn) { try { fn(payload); } catch (e) { fail(null, e); } });
    }
    function stopFrameLoop() {
      if (sharedFrameTimer) { clearInterval(sharedFrameTimer); sharedFrameTimer = null; }
      lastFrameSig = "";
      lastFrameAt = 0;
    }
    function pumpSharedFrame(force) {
      if (!sharedSrc || curState === "idle" || document.hidden) return;
      grabSharedFrame().then(function (f) {
        if (!f || !f.data || !sharedSrc || curState === "idle") return;
        var sig = f.data.length + ":" + f.data.slice(0, 64) + ":" + f.data.slice(-64);
        var now = Date.now();
        if (!force && sig === lastFrameSig && now - lastFrameAt < 5000) return;
        lastFrameSig = sig;
        lastFrameAt = now;
        shellCall("frame", [f]).catch(function () {});
      });
    }
    function setShared(next) {
      stopFrameLoop();
      if (sharedSrc && sharedSrc.stream) sharedSrc.stream.getTracks().forEach(function (tr) { tr.stop(); });
      sharedSrc = next;
      if (next) {
        if (next.stream && typeof next.stream.getVideoTracks === "function") {
          next.stream.getVideoTracks().forEach(function (tr) {
            tr.addEventListener("ended", function () {
              if (sharedSrc === next) {
                setShared(null);
                shellCall("share", [null]).catch(function () {});
              }
            }, { once: true });
          });
        }
        setTimeout(function () { if (sharedSrc === next) pumpSharedFrame(true); }, 150);
        sharedFrameTimer = setInterval(function () { if (sharedSrc === next) pumpSharedFrame(false); }, 1000);
      }
      emit(evSubs.share, { source: next ? next.source : null, stream: next ? next.stream : null });
    }
    function setState(st, reason) {
      if (st === curState) return;
      curState = st;
      starting = false;
      if (st === "idle") {
        if (activeTools) { activeTools.ctl.abort(); activeTools = null; }
        setShared(null);
      }
      emit(stateSubs, reason === undefined ? { state: st } : { state: st, reason: reason });
      if (st === "idle") emit(evSubs.end, { reason: reason });
    }
    function shellCall(method, args) {
      return whenShell().then(function (up) {
        if (!up) throw callErr("unavailable", "calls require Magpie's viewer shell");
        var req = ++callReqN;
        return new Promise(function (res, rej) {
          callWait[req] = function (d) {
            delete callWait[req];
            if (d.error) rej(callErr(d.error.code || "unavailable", d.error.message || "call failed"));
            else res(d.result);
          };
          toShell({ type: "call-rpc", req: req, method: method, args: args || [] });
        });
      });
    }
    function grabSharedFrame() {
      if (!sharedSrc) return Promise.resolve(null);
      try {
        var c = document.createElement("canvas");
        var el = sharedSrc.el;
        if (!el) return Promise.resolve(null);
        var w = el.videoWidth || el.naturalWidth || el.width || 640;
        var h = el.videoHeight || el.naturalHeight || el.height || 360;
        var scale = Math.min(1, 1024 / Math.max(w, h, 1));
        c.width = Math.max(1, Math.round(w * scale));
        c.height = Math.max(1, Math.round(h * scale));
        c.getContext("2d").drawImage(el, 0, 0, c.width, c.height);
        var dataUrl = c.toDataURL("image/jpeg", 0.72);
        var comma = dataUrl.indexOf(",");
        return Promise.resolve(comma >= 0 ? { data: dataUrl.slice(comma + 1), mime: "image/jpeg" } : null);
      } catch (e) { return Promise.resolve(null); }
    }
    handleCallEvent = function (ev) {
      if (!ev || typeof ev !== "object") return;
      if (ev.type === "state" && typeof ev.state === "string") {
        setState(ev.state, ev.reason);
        return;
      }
      if (ev.type === "unshared") { setShared(null); return; }
      if (ev.type === "look") {
        grabSharedFrame().then(function (f) { if (f) shellCall("frame", [f]).catch(function () {}); });
        return;
      }
      if (ev.type === "tool" && activeTools && ev.name) {
        var td = activeTools.map[ev.name];
        var ctl = activeTools.ctl;
        if (!td) {
          shellCall("toolResult", [{ id: ev.id, content: "Error: unknown tool " + ev.name, isError: true }]).catch(function () {});
          return;
        }
        Promise.resolve().then(function () { return td.execute(ev.input || {}, { signal: ctl.signal }); }).then(function (val) {
          var txt = typeof val === "string" ? val : JSON.stringify(val === undefined ? null : val);
          if (txt.length > 32768) txt = "Error: result too large (" + txt.length + " bytes > 32768)";
          return shellCall("toolResult", [{ id: ev.id, content: txt, isError: false }]);
        }, function (err) {
          return shellCall("toolResult", [{ id: ev.id, content: "Error: " + ((err && err.message) || String(err)), isError: true }]);
        }).catch(function () {});
        return;
      }
      if (evSubs[ev.type]) {
        var copy = Object.assign({}, ev);
        delete copy.type;
        emit(evSubs[ev.type], copy);
      }
    };
    var ns = {
      start: function (opts) {
        if (!opts || typeof opts !== "object" || typeof opts.prompt !== "string" || !opts.prompt.trim()) {
          return Promise.reject(callErr("invalid_argument", "start takes {prompt, ...options}"));
        }
        if (new TextEncoder().encode(opts.prompt).length > 32768) return Promise.reject(callErr("invalid_argument", "prompt is at most 32 KB"));
        var toolDefs = [], toolMap = {};
        if (Array.isArray(opts.tools)) {
          if (opts.tools.length > 16) return Promise.reject(callErr("invalid_argument", "at most 16 tools per call"));
          for (var i = 0; i < opts.tools.length; i++) {
            var td = opts.tools[i];
            if (!td || typeof td.name !== "string" || typeof td.description !== "string" || typeof td.execute !== "function") {
              return Promise.reject(callErr("invalid_argument", "each tool needs name, description, execute"));
            }
            toolMap[td.name] = td;
            toolDefs.push({ name: td.name, description: td.description, inputSchema: td.inputSchema || { type: "object", properties: {} } });
          }
        }
        if (opts.signal && !(opts.signal instanceof AbortSignal)) return Promise.reject(callErr("invalid_argument", "signal must be an AbortSignal"));
        if (opts.signal && opts.signal.aborted) return Promise.reject(callErr("ended", "signal already aborted"));
        var sent = { prompt: opts.prompt, tools: toolDefs };
        ["language", "voice", "speed", "timeZone", "noTools", "replies", "history", "redial", "opening", "model"].forEach(function (k) {
          if (opts[k] !== undefined) sent[k] = opts[k];
        });
        activeTools = { map: toolMap, ctl: new AbortController() };
        starting = true;
        if (opts.signal) opts.signal.addEventListener("abort", function () { ns.end().catch(function () {}); }, { once: true });
        return shellCall("start", [sent]).catch(function (e) {
          starting = false;
          if (curState === "idle" && activeTools) { activeTools.ctl.abort(); activeTools = null; }
          throw e;
        });
      },
      end: function () { return shellCall("end", []); },
      active: function () { return curState !== "idle" || starting; },
      state: function () { return Promise.resolve(curState); },
      onState: function (fn) {
        if (typeof fn !== "function") throw new TypeError("handler must be a function");
        stateSubs.add(fn);
        if (curState !== "idle") Promise.resolve().then(function () { if (stateSubs.has(fn)) fn({ state: curState }); });
        return function () { stateSubs.delete(fn); };
      },
      share: function (target) {
        if (target === null) {
          setShared(null);
          return shellCall("share", [null]).then(function () { return true; });
        }
        var getSrc;
        if (target === "screen" && navigator.mediaDevices && navigator.mediaDevices.getDisplayMedia) {
          getSrc = navigator.mediaDevices.getDisplayMedia({ video: { frameRate: { ideal: 5 } } }).then(function (stream) {
            var v = document.createElement("video"); v.muted = true; v.playsInline = true; v.srcObject = stream; v.play().catch(function () {});
            return { source: "screen", stream: stream, el: v };
          });
        } else if (target === "camera" && navigator.mediaDevices && navigator.mediaDevices.getUserMedia) {
          getSrc = navigator.mediaDevices.getUserMedia({ video: { width: { ideal: 1280 } } }).then(function (stream) {
            var v = document.createElement("video"); v.muted = true; v.playsInline = true; v.srcObject = stream; v.play().catch(function () {});
            return { source: "camera", stream: stream, el: v };
          });
        } else if (target instanceof HTMLCanvasElement || target instanceof HTMLVideoElement || target instanceof HTMLImageElement) {
          getSrc = Promise.resolve({ source: "app", stream: null, el: target });
        } else {
          return Promise.reject(callErr("invalid_argument", 'share takes "screen", "camera", canvas/video/img element, or null'));
        }
        return getSrc.then(function (src) {
          return shellCall("share", [src.source]).then(function (ok) {
            if (!ok) { if (src.stream) src.stream.getTracks().forEach(function (tr) { tr.stop(); }); return false; }
            setShared(src);
            return true;
          });
        }, function () {
          throw callErr("not_granted", "could not share source");
        });
      }
    };
    ["interrupt", "mute", "holdTurn", "endTurn", "type", "note", "setLanguage", "setVoice", "setSpeed", "canShare"].forEach(function (verb) {
      ns[verb] = function (arg) { return shellCall(verb, arg === undefined ? [] : [arg]); };
    });
    Object.keys(evNames).forEach(function (k) {
      ns[evNames[k]] = function (fn) {
        if (typeof fn !== "function") throw new TypeError("handler must be a function");
        evSubs[k].add(fn);
        return function () { evSubs[k].delete(fn); };
      };
    });
    return freeze(ns);
  })();

  // -- desktop (native Magpie window & OS bridge, contract 0.2.110) -------
  var desktopReqN = 0, desktopWait = {}, handleDesktopEvent = function () {};
  var desktop = (function () {
    var handles = {}, hidN = 0;
    function dErr(e) {
      var msg = e && e.code ? e.code + ": " + (e.message || "") : (e && e.message) || String(e);
      var err = new Error(msg);
      if (e && e.code) err.code = e.code;
      return err;
    }
    function rpc(mod, method) {
      var args = Array.prototype.slice.call(arguments, 2);
      return whenShell().then(function (up) {
        if (!up) throw dErr({ code: "EPERM", message: "desktop requires Magpie's viewer shell" });
        var req = ++desktopReqN;
        return new Promise(function (res, rej) {
          desktopWait[req] = function (d) {
            delete desktopWait[req];
            if (d.error) rej(dErr(d.error));
            else res(d.value);
          };
          toShell({ type: "desktop-rpc", req: req, module: mod, method: method, args: args });
        });
      });
    }
    function allocHandle(prefix, initListeners) {
      var id = prefix + "-" + (++hidN) + "-" + Math.random().toString(36).slice(2, 7);
      var map = {};
      (initListeners || []).forEach(function (pair) { map[pair[0]] = [pair[1]]; });
      handles[id] = { listeners: map, backlog: {} };
      return id;
    }
    function onHandle(id, ev, fn) {
      var h = handles[id];
      if (!h) return;
      (h.listeners[ev] = h.listeners[ev] || []).push(fn);
      var back = h.backlog[ev] || [];
      delete h.backlog[ev];
      back.forEach(function (p) { dispatchHandle(h, ev, p); });
    }
    function dispatchHandle(h, ev, payload) {
      var ls = h.listeners[ev];
      if (!ls || !ls.length) return false;
      var callArgs = ev === "exit" && payload && typeof payload === "object"
        ? (payload.exitCode !== undefined ? [{ exitCode: payload.exitCode }] : [payload.code, payload.signal])
        : (ev === "error" ? [dErr(payload)] : [payload]);
      ls.slice().forEach(function (fn) { try { fn.apply(null, callArgs); } catch (e) { fail(null, e); } });
      return true;
    }
    handleDesktopEvent = function (ev) {
      if (!ev || typeof ev !== "object" || !handles[ev.id]) return;
      var h = handles[ev.id];
      if (!dispatchHandle(h, ev.event, ev.payload)) {
        (h.backlog[ev.event] = h.backlog[ev.event] || []).push(ev.payload);
      }
    };
    function wrapMethods(mod, names) {
      var out = {};
      names.split(" ").forEach(function (m) {
        out[m] = function () { return rpc.apply(null, [mod, m].concat(Array.prototype.slice.call(arguments))); };
      });
      return freeze(out);
    }
    var osBase = wrapMethods("os", "platform arch info");
    var osNS = Object.assign({}, osBase);
    "release hostname homedir tmpdir username cpus totalmem uptime".split(" ").forEach(function (k) {
      osNS[k] = function () { return rpc("os", "info").then(function (info) { return info && info[k]; }); };
    });
    var shortcuts = {};
    var menuClickId = "", trayClickId = "";
    function packMenu(items, cbMap) {
      if (!Array.isArray(items)) throw new TypeError("A menu template is an array of menu items.");
      return items.map(function (it) {
        var copy = Object.assign({}, it);
        if (typeof it.click === "function") {
          var cid = "c" + (Object.keys(cbMap).length + 1);
          cbMap[cid] = it.click;
          copy.click = cid;
        }
        if (Array.isArray(it.submenu)) copy.submenu = packMenu(it.submenu, cbMap);
        return copy;
      });
    }
    var ns = freeze({
      fs: wrapMethods("fs", "readFile writeFile appendFile readdir stat lstat exists mkdir rm rmdir rename copyFile realpath"),
      os: freeze(osNS),
      shell: wrapMethods("shell", "openPath showItemInFolder trashItem"),
      window: wrapMethods("window", "setOptions getOptions place show hide getBounds setBounds print setIgnoreMouseEvents setVisibleOnAllWorkspaces setDraggableRegions"),
      notification: wrapMethods("notification", "show"),
      dialog: wrapMethods("dialog", "showOpenDialog showSaveDialog"),
      clipboard: wrapMethods("clipboard", "readText writeText clear readImage"),
      screen: wrapMethods("screen", "getCursorScreenPoint getAllDisplays"),
      install: (function () {
        var o = {
          state: function () { return rpc("install", "state"); },
          request: function () { return rpc("install", "request"); },
        };
        Object.defineProperty(o, "uninstall", { value: function () { return rpc("install", "uninstall"); }, enumerable: false });
        return freeze(o);
      })(),
      permissions: freeze({
        state: function (tier) { return tier === undefined ? rpc("permissions", "state") : rpc("permissions", "state", tier); },
        request: function (tier) { return rpc("permissions", "request", tier || "app"); },
        manage: function () { return permissions.manage(); }
      }),
      childProcess: freeze({
        exec: function (cmd, opts) { return rpc("childProcess", "exec", cmd, opts); },
        spawn: function (cmd, args, opts) {
          var id = allocHandle("cp");
          var pidP = rpc("childProcess", "spawn", id, cmd, args || [], opts || {}).then(function (r) { return r && r.pid; }, function (e) {
            handleDesktopEvent({ id: id, event: "error", payload: { message: e.message } });
            return null;
          });
          var onceStarted = function (m) {
            var rest = Array.prototype.slice.call(arguments, 1);
            return pidP.then(function () { return rpc.apply(null, ["childProcess", m, id].concat(rest)); });
          };
          return {
            pid: pidP,
            stdout: { on: function (ev, fn) { if (ev === "data") onHandle(id, "stdout", fn); } },
            stderr: { on: function (ev, fn) { if (ev === "data") onHandle(id, "stderr", fn); } },
            stdin: { write: function (d) { return onceStarted("write", d); }, end: function () { return onceStarted("end"); } },
            on: function (ev, fn) { if (ev === "exit" || ev === "close" || ev === "error") onHandle(id, ev === "close" ? "exit" : ev, fn); },
            kill: function (sig) { return onceStarted("kill", sig); }
          };
        }
      }),
      pty: freeze({
        spawn: function (cmd, args, opts) {
          var id = allocHandle("pty");
          var pidP = rpc("pty", "spawn", id, cmd, args || [], opts || {}).then(function (r) { return r && r.pid; }, function (e) {
            handleDesktopEvent({ id: id, event: "error", payload: { message: e.message } });
            return null;
          });
          var onceStarted = function (m) {
            var rest = Array.prototype.slice.call(arguments, 1);
            return pidP.then(function () { return rpc.apply(null, ["pty", m, id].concat(rest)); });
          };
          return {
            pid: pidP,
            onData: function (fn) { onHandle(id, "data", fn); },
            onExit: function (fn) { onHandle(id, "exit", fn); },
            onError: function (fn) { onHandle(id, "error", fn); },
            write: function (d) { return onceStarted("write", d); },
            resize: function (cols, rows) { return onceStarted("resize", cols, rows); },
            kill: function () { return onceStarted("kill"); }
          };
        }
      }),
      globalShortcut: freeze({
        register: function (accel, cb) {
          var id = allocHandle("gs", [["pressed", function () { if (typeof cb === "function") cb(); }]]);
          return rpc("globalShortcut", "register", id, accel).then(function (ok) {
            if (ok) { if (shortcuts[accel]) delete handles[shortcuts[accel]]; shortcuts[accel] = id; }
            else delete handles[id];
            return ok;
          });
        },
        unregister: function (accel) {
          return rpc("globalShortcut", "unregister", accel).then(function () {
            if (shortcuts[accel]) { delete handles[shortcuts[accel]]; delete shortcuts[accel]; }
          });
        },
        unregisterAll: function () {
          return rpc("globalShortcut", "unregisterAll").then(function () {
            Object.keys(shortcuts).forEach(function (k) { delete handles[shortcuts[k]]; delete shortcuts[k]; });
          });
        }
      }),
      Menu: freeze({
        setApplicationMenu: function (tpl) {
          if (tpl == null) {
            return rpc("Menu", "setApplicationMenu", null).then(function (r) { if (menuClickId) { delete handles[menuClickId]; menuClickId = ""; } return r; });
          }
          var cbs = {}, items = packMenu(tpl, cbs);
          var id = allocHandle("menu", [["click", function (ev) { if (ev && cbs[ev.item]) cbs[ev.item](ev); }]]);
          return rpc("Menu", "setApplicationMenu", id, items).then(function (r) {
            if (menuClickId) delete handles[menuClickId];
            menuClickId = id;
            return r;
          });
        },
        popup: function (tpl) {
          var cbs = {}, items = packMenu(tpl, cbs);
          var id = allocHandle("menu", [["click", function (ev) { if (ev && cbs[ev.item]) cbs[ev.item](ev); }]]);
          // the choice comes over the event stream, maybe after this answer
          return rpc("Menu", "popup", id, items).finally(function () { setTimeout(function () { delete handles[id]; }, 10000); });
        }
      }),
      app: freeze({
        dock: freeze({
          setIcon: function (icon) { return rpc("app", "setDockIcon", icon); },
          setBadge: function (badge) { return rpc("app", "setDockBadge", badge); },
          setProgress: function () { return Promise.resolve(false); },
          setMenu: function () { return Promise.resolve(false); }
        })
      }),
      tray: freeze({
        set: function (opts) {
          var o = opts && typeof opts === "object" ? Object.assign({}, opts) : {};
          var cbs = {};
          var packedMenu = Array.isArray(o.menu) ? packMenu(o.menu, cbs) : o.menu;
          var onClick = typeof o.click === "function" ? o.click : null;
          delete o.click;
          if (o.menu !== undefined) o.menu = packedMenu;
          var id = allocHandle("tray", [["click", function (ev) { if (ev && cbs[ev.item]) cbs[ev.item](ev); }], ["pressed", function () { if (onClick) onClick(); }]]);
          return rpc("tray", "set", id, o).then(function (r) {
            if (trayClickId) delete handles[trayClickId];
            trayClickId = id;
            return r;
          });
        },
        remove: function () {
          return rpc("tray", "remove").then(function () { if (trayClickId) { delete handles[trayClickId]; trayClickId = ""; } });
        }
      })
    });
    if (served.desktop) {
      try { window.__claudeDesktop = ns; window.claudeArtifacts = ns; } catch (e) {}
      // Observe CSS app-region: drag / no-drag elements so frameless desktop windows stay draggable.
      var dragLast = "", dragScheduled = false;
      function collectDragRegions() {
        dragScheduled = false;
        if (!document.body) return;
        var regs = [];
        var all = document.body.querySelectorAll("*");
        for (var i = 0; i < all.length && regs.length < 128; i++) {
          var el = all[i];
          var cs = window.getComputedStyle ? getComputedStyle(el) : null;
          var ar = cs ? (cs.getPropertyValue("app-region") || cs.getPropertyValue("-webkit-app-region") || cs.getPropertyValue("--app-region") || "").trim().toLowerCase() : "";
          if (ar !== "drag" && ar !== "no-drag") {
            var stAttr = el.getAttribute && el.getAttribute("style");
            if (stAttr) {
              var sm = /(?:^|;)\s*(?:-webkit-)?app-region\s*:\s*(drag|no-drag)\b/i.exec(stAttr);
              if (sm) ar = sm[1].toLowerCase();
            }
          }
          if (ar !== "drag" && ar !== "no-drag" && el.getAttribute) {
            var da = (el.getAttribute("data-app-region") || "").trim().toLowerCase();
            if (da === "drag" || da === "no-drag") ar = da;
            else if (el.hasAttribute("data-wails-drag")) ar = "drag";
          }
          if (ar !== "drag" && ar !== "no-drag") continue;
          var r = el.getBoundingClientRect();
          if (r.width <= 0 || r.height <= 0) continue;
          regs.push({ x: Math.round(r.left), y: Math.round(r.top), width: Math.round(r.width), height: Math.round(r.height), draggable: ar === "drag" });
        }
        var key = JSON.stringify(regs);
        if (key === dragLast) return;
        var prev = dragLast;
        dragLast = key;
        if (regs.length || prev) rpc("window", "setDraggableRegions", regs).catch(function () {});
      }
      function scheduleDragRegions() {
        if (dragScheduled) return;
        dragScheduled = true;
        setTimeout(collectDragRegions, 120);
      }
      if (typeof MutationObserver === "function") {
        var initDrag = function () {
          scheduleDragRegions();
          if (document.body) new MutationObserver(scheduleDragRegions).observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ["style", "class"] });
        };
        if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", initDrag);
        else initDrag();
        window.addEventListener("resize", scheduleDragRegions);
      }
    }
    return ns;
  })();

  // -- claude.use ---------------------------------------------------------
  // what each name is, if this view serves it: a shared copy knows once
  // its session is here
  var impls = { db: db, user: user, permissions: permissions, artifact: artifact, self: artifact, assets: assets, sample: sample, comments: comments, downloads: downloads, tts: tts, dictation: dictation, mcp: mcp, files: files, room: room, paste: paste, network: network, reads: reads, embed: embed, ui: ui, trace: trace, session: agentSession, endpoints: endpoints, server: server, call: voiceCall, desktop: desktop };
  var memo = {};
  function use(name) {
    name = String(name);
    if (!Object.prototype.hasOwnProperty.call(impls, name)) return later(function () { return null; });
    if (memo[name]) return memo[name];
    var wait = C.shared && (name === "db" || name === "user" || name === "room" || name === "endpoints" || name === "server" || name === "sample" || name === "reads") ? whenSession(10000) : Promise.resolve();
    return (memo[name] = wait.then(function () {
      return later(function () {
        if (!served[name]) return null;
        // the lobby is joined as soon as the page asks for its room
        if (name === "room") lobby();
        return impls[name];
      });
    }));
  }
  var claudeObj = { use: use };
  Object.defineProperty(claudeObj, "hot", { value: hot, writable: false, configurable: false, enumerable: false });
  Object.defineProperty(window, "claude", { value: freeze(claudeObj), writable: false, configurable: false, enumerable: true });
})
