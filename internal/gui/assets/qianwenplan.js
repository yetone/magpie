// The Qwen AI platform's Token Plan, and Alibaba Cloud Bailian's in
// Beijing, the same service: its usage is told to a sign-in on the
// platform (or, for Bailian's, to the account's AccessKey, which makes
// this field go: alibaba_usage.go), approved in the user's browser and
// kept per provider id, and per key for a key of another account (ref,
// the key's id: keyedit.js's fold; qianwen_plan.go). app.js imports this
// when such a provider's editor opens, and quotafix.js when a card's
// notice starts the sign-in, so it weighs nothing on the core.
window.qianwenPlanField = (p) => field(t("Token Plan allowances"), renderQianwenPlan(p), p.qianwenPlan.bailian
  // Bailian's editor: the AccessKey under Advanced reads Bailian's own
  // console, and the Qwen sign-in is the other way (cxzlw on Discord)
  ? t("Give the Alibaba Cloud account's AccessKey under Advanced and the plan's usage is read from Bailian's console, as Alibaba's own bl CLI reads it. Or sign in to the Qwen AI platform: in Beijing it is the same service. magpie uses either only to read usage.")
  : t("The plan's usage is told only to a sign-in on the Qwen AI platform. magpie keeps it for this and nothing else."));

// renderQianwenPlan: a sign-in to the Qwen AI platform, approved in the
// user's browser, per provider id, and with more than one key each key's
// own beneath it, for a key of another account: it was only in the key's
// Change key box, where cxzlw (Discord) didn't find it (qianwen_plan.go)
function renderQianwenPlan(p) {
  const qp = p.qianwenPlan, id = p.id;
  const box = el("div", "stepplan");
  const path = "qianwen/" + encodeURIComponent(id);
  const row = el("div", "pair");
  const side = el("div", "side");
  if (qp.signedIn) {
    const out = el("button", "text", t("Sign out"));
    out.onclick = async () => {
      try { providers = await api(path + "/signout", {}); renderProviders(); } catch (e) { statusErr(e); }
    };
    side.append(out);
    row.append(el("span", "state", qp.account ? t("Signed in as {user}", { user: qp.account }) : t("Signed in")), side);
    box.append(row);
  } else if (qianwenWaiting.has(id)) {
    const stop = el("button", "text", t("Cancel"));
    stop.onclick = () => qianwenCancel(id);
    side.append(stop);
    row.append(el("span", "state", t("Approve the sign-in in your browser…")), side);
    box.append(row);
  } else {
    const go = el("button", "link", t("Sign in to the Qwen AI platform ↗"));
    go.onclick = async () => {
      go.disabled = true;
      try {
        await qianwenSignIn(id);
      } catch (e) {
        go.disabled = false;
        statusErr(e);
      }
    };
    box.append(go);
  }
  if ((p.keyList || []).length > 1) for (const k of p.keyList) box.append(qianwenKeyRow(p, k));
  return box;
}

// qianwenKeyRow: one key's own sign-in, named by the key; a key without
// one is read with the provider's
function qianwenKeyRow(p, k) {
  const row = el("div", "pair qw-key");
  const fill = () => {
    const side = el("div", "side"), who = keyShown(k), a = k.qianwen;
    let state = who;
    if (a) {
      state = who + " · " + (a.who ? t("Signed in as {user}", { user: a.who }) : t("Signed in"));
      const out = el("button", "text", t("Sign out"));
      out.onclick = async () => {
        try { providers = await api(qianwenRoute(p.id, "/signout"), { ref: k.id }); renderProviders(); } catch (e) { statusErr(e); }
      };
      side.append(out);
    } else if (qianwenWaiting.has(qianwenAt(p.id, k.id))) {
      state = who + " · " + t("Approve the sign-in in your browser…");
      const stop = el("button", "text", t("Cancel"));
      stop.onclick = () => { qianwenCancel(p.id, k.id); fill(); };
      side.append(stop);
    } else {
      const go = el("button", "link", t("Sign in to the Qwen AI platform ↗"));
      go.title = t("Sign in as the account this key belongs to: this key's plan usage is read with it");
      go.onclick = async () => {
        go.disabled = true;
        try {
          // ended without signing in (Cancel, a failure): the link again
          await qianwenSignIn(p.id, (r) => r?.state !== "done" && row.isConnected && fill(), k.id);
          fill();
        } catch (e) {
          go.disabled = false;
          statusErr(e);
        }
      };
      side.append(go);
    }
    row.replaceChildren(el("span", "state", state), side);
  };
  fill();
  return row;
}

// qianwenWaiting: the sign-ins waiting on their approval, by provider id,
// or id#ref for a key's own (qianwenAt), each with what else waits for it
// to end (a Usage or panel card's notice, quotafix.js, which reads the
// card again; a key's fold, which says so)
const qianwenWaiting = new Map();
const qianwenAt = (id, ref) => ref ? id + "#" + ref : id;
window.qianwenPending = (id, ref) => qianwenWaiting.has(qianwenAt(id, ref));

// qianwenRoute is the sign-in's path: the provider's, or its key ref's
const qianwenRoute = (id, tail, ref) => "qianwen/" + encodeURIComponent(id) + tail + (ref ? "?ref=" + encodeURIComponent(ref) : "");

// qianwenSignIn starts the provider's sign-in, or its key ref's own,
// opens its approval page in the browser and waits on it: the editor's
// link and a card's notice start this same one. then runs once it ends,
// however it ends.
window.qianwenSignIn = async (id, then, ref) => {
  const at = qianwenAt(id, ref);
  const waiting = qianwenWaiting.get(at);
  if (waiting) return void (then && waiting.push(then));
  const r = await api(qianwenRoute(id, "/signin", ref), {});
  qianwenWaiting.set(at, then ? [then] : []);
  api("open", { url: r.url }).catch(() => {});
  // the editor, where it is drawn, says it waits (the panel has none); a
  // key's fold says so itself, keeping the key's box open
  if (!ref && mode === "window" && providers) renderProviders();
  qianwenWatch(id, ref);
};

// qianwenCancel stops the provider's sign-in under way, or its key ref's
window.qianwenCancel = (id, ref) => {
  qianwenEnd(id, { state: "canceled" }, ref);
  api(qianwenRoute(id, "/signin/cancel", ref), {}).catch(() => {});
};

// qianwenEnd: the sign-in ended (s.state done, failed or canceled); the
// editor, where it is drawn, and whatever waited on it are told
async function qianwenEnd(id, s, ref) {
  const at = qianwenAt(id, ref);
  const then = qianwenWaiting.get(at) || [];
  qianwenWaiting.delete(at);
  if (s?.state === "done") {
    if (mode === "window" && providers) try { providers = await api("providers"); } catch (_) { /* keep the last known list */ }
    status(t("Signed in to the Qwen AI platform"), "ok");
  } else if (s?.error) {
    statusErr(new Error(s.error));
  }
  // a key's own that didn't sign in leaves its box open, its fold says so
  if (mode === "window" && providers && (!ref || s?.state === "done")) renderProviders();
  for (const f of then) f(s);
}

// qianwenWatch waits on the provider's sign-in, or its key ref's, which
// magpie finishes once the user approves it in their browser
async function qianwenWatch(id, ref) {
  const path = qianwenRoute(id, "/signin", ref), at = qianwenAt(id, ref);
  const waiting = qianwenWaiting.get(at);
  while (qianwenWaiting.get(at) === waiting) {
    await new Promise((r) => setTimeout(r, 1500));
    if (qianwenWaiting.get(at) !== waiting) return;
    let s;
    try { s = await api(path); } catch (_) { continue; }
    if (s?.state === "pending") continue;
    return qianwenEnd(id, s, ref);
  }
}
