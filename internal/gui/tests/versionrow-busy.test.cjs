// Run with Node's test runner: node --test internal/gui/tests/versionrow-busy.test.cjs
// #10810: getUpdate and fromGitHub must hold updateBusy and advance updateSeq
// across their awaited requests (matching check() in app.js), release
// updateBusy in finally before redrawing, and skip stale completions.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { test } = require("node:test");

const src = fs.readFileSync(path.resolve(__dirname, "../assets/versionrow.js"), "utf8");

function harness(apiImpl) {
  const buttons = [{ disabled: false, classList: { add() {}, remove() {} } }];
  const row = {
    isConnected: true,
    querySelector(sel) {
      if (sel === ".val") return { querySelectorAll: () => buttons };
      if (sel === ".who .sub") return { textContent: "", classList: { add() {} } };
      return null;
    },
  };
  const updateSeq = new WeakMap();
  const rendered = [];
  const settingsRendered = [];
  const errors = [];
  const ctx = {
    window: {},
    updateBusy: false,
    updateLast: { at: 1 },
    prefs: null,
    updateSeq,
    seqOf: (r) => updateSeq.get(r) || 0,
    updatePath: (p) => p,
    installFrom: () => ({ from: "settings" }),
    writingPrefs: (p) => p,
    t: (s) => s,
    api: (...a) => apiImpl(...a),
    renderUpdate: (r, u) => rendered.push({ busy: ctx.updateBusy, seq: ctx.seqOf(r), u }),
    renderSettings: () => settingsRendered.push({ busy: ctx.updateBusy, last: ctx.updateLast }),
    statusTErr: (e) => errors.push(e.message),
  };
  vm.createContext(ctx);
  vm.runInContext(src, ctx);
  return { ctx, row, buttons, rendered, settingsRendered, errors };
}

test("getUpdate holds updateBusy, advances updateSeq, blocks re-entry, and drops stale completion", async () => {
  let resolveInstall;
  let calls = 0;
  const h = harness(() => {
    calls++;
    return new Promise((r) => { resolveInstall = r; });
  });
  h.ctx.updateSeq.set(h.row, 5);

  const p1 = h.ctx.window.getUpdate(h.row, { current: "0.1.1" });
  assert.equal(h.ctx.updateBusy, true, "updateBusy held during install");
  assert.equal(h.ctx.seqOf(h.row), 6, "updateSeq bumped to invalidate in-flight renders");
  assert.equal(h.buttons[0].disabled, true);

  // Concurrent call while busy is ignored
  await h.ctx.window.getUpdate(h.row, { current: "0.1.1" });
  assert.equal(calls, 1, "re-entrant getUpdate blocked while updateBusy");

  // External superseding updateSeq change causes stale completion to skip redraw
  h.ctx.updateSeq.set(h.row, 9);
  resolveInstall({ state: "downloading", latest: "0.1.2" });
  await p1;
  assert.equal(h.ctx.updateBusy, false, "updateBusy cleared even on stale completion");
  assert.equal(h.rendered.length, 0, "stale completion did not overwrite row");
});

test("getUpdate clears updateBusy before renderUpdate on both success and error", async () => {
  const okH = harness(() => Promise.resolve({ state: "downloading", latest: "0.1.2" }));
  await okH.ctx.window.getUpdate(okH.row, { current: "0.1.1" });
  assert.equal(okH.rendered.length, 1);
  assert.equal(okH.rendered[0].busy, false);
  assert.equal(okH.rendered[0].seq, 2);
  assert.equal(okH.rendered[0].u.state, "downloading");

  const errH = harness(() => Promise.reject(new Error("boom")));
  await errH.ctx.window.getUpdate(errH.row, { current: "0.1.1" });
  assert.equal(errH.rendered.length, 1);
  assert.equal(errH.rendered[0].busy, false);
  assert.equal(errH.rendered[0].seq, 2);
  assert.deepEqual({ ...errH.rendered[0].u }, { state: "error", error: "boom", current: "0.1.1" });
});

test("fromGitHub holds updateBusy and updateSeq, resets in finally, and handles success/error/stale", async () => {
  // Error path: updateBusy released before renderUpdate, error reported
  let rejectMirror;
  const errH = harness(() => new Promise((_, rej) => { rejectMirror = rej; }));
  const pErr = errH.ctx.window.fromGitHub(errH.row);
  assert.equal(errH.ctx.updateBusy, true);
  assert.equal(errH.ctx.seqOf(errH.row), 1);
  rejectMirror(new Error("mirror failed"));
  await pErr;
  assert.equal(errH.ctx.updateBusy, false);
  assert.deepEqual(errH.errors, ["mirror failed"]);
  assert.equal(errH.rendered.length, 1);
  assert.equal(errH.rendered[0].busy, false);
  assert.equal(errH.rendered[0].seq, 2);

  // Success path: clears updateLast and calls renderSettings with updateBusy === false
  const okH = harness(() => Promise.resolve({ mirror: "" }));
  await okH.ctx.window.fromGitHub(okH.row);
  assert.equal(okH.ctx.updateBusy, false);
  assert.equal(okH.ctx.updateLast, null);
  assert.equal(okH.settingsRendered.length, 1);
  assert.equal(okH.settingsRendered[0].busy, false);
  assert.equal(okH.ctx.seqOf(okH.row), 2);

  // Stale path: skips renderSettings when seq advanced externally, still clears updateBusy
  let resolveInst;
  const staleH = harness((p) => p === "update/install" ? new Promise((r) => { resolveInst = r; }) : Promise.resolve({ mirror: "" }));
  const pStale = staleH.ctx.window.fromGitHub(staleH.row);
  await new Promise((r) => setImmediate(r));
  assert.equal(staleH.ctx.updateBusy, true);
  staleH.ctx.updateSeq.set(staleH.row, 99);
  resolveInst({});
  await pStale;
  assert.equal(staleH.ctx.updateBusy, false);
  assert.equal(staleH.ctx.updateLast, null);
  assert.equal(staleH.settingsRendered.length, 0);
});
