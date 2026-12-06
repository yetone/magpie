// The Qwen AI platform's Token Plan: its usage is told only to a sign-in
// on the platform, approved in the user's browser and kept per provider
// id (qianwen_plan.go). app.js imports this when such a provider's
// editor opens, and quotafix.js when a card's notice starts the sign-in,
// so it weighs nothing on the core.
window.qianwenPlanField = (p) => field(t("Token Plan allowances"), renderQianwenPlan(p.qianwenPlan, p.id), t("The plan's usage is told only to a sign-in on the Qwen AI platform. magpie keeps it for this and nothing else."));

// renderQianwenPlan: a sign-in to the Qwen AI platform, approved in the
// user's browser, per provider id (qianwen_plan.go)
function renderQianwenPlan(qp, id) {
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
    return box;
  }
  if (qianwenWaiting.has(id)) {
    const stop = el("button", "text", t("Cancel"));
    stop.onclick = () => {
      qianwenEnd(id, { state: "canceled" });
      api(path + "/signin/cancel", {}).catch(() => {});
    };
    side.append(stop);
    row.append(el("span", "state", t("Approve the sign-in in your browser…")), side);
    box.append(row);
    return box;
  }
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
  return box;
}

// qianwenWaiting: the providers whose sign-in is waiting on its approval,
// each with what else waits for it to end (a Usage or panel card's
// notice, quotafix.js, which reads the card again)
const qianwenWaiting = new Map();
window.qianwenPending = (id) => qianwenWaiting.has(id);

// qianwenSignIn starts the provider's sign-in, opens its approval page in
// the browser and waits on it: the editor's link and a card's notice start
// this same one. then runs once it ends, however it ends.
window.qianwenSignIn = async (id, then) => {
  const waiting = qianwenWaiting.get(id);
  if (waiting) return void (then && waiting.push(then));
  const r = await api("qianwen/" + encodeURIComponent(id) + "/signin", {});
  qianwenWaiting.set(id, then ? [then] : []);
  api("open", { url: r.url }).catch(() => {});
  // the editor, where it is drawn, says it waits (the panel has none)
  if (mode === "window" && providers) renderProviders();
  qianwenWatch(id);
};

// qianwenEnd: the sign-in ended (s.state done, failed or canceled); the
// editor, where it is drawn, and whatever waited on it are told
async function qianwenEnd(id, s) {
  const then = qianwenWaiting.get(id) || [];
  qianwenWaiting.delete(id);
  if (s?.state === "done") {
    if (mode === "window" && providers) try { providers = await api("providers"); } catch (_) { /* keep the last known list */ }
    status(t("Signed in to the Qwen AI platform"), "ok");
  } else if (s?.error) {
    statusErr(new Error(s.error));
  }
  if (mode === "window" && providers) renderProviders();
  for (const f of then) f(s);
}

// qianwenWatch waits on the provider's sign-in, which magpie finishes
// once the user approves it in their browser
async function qianwenWatch(id) {
  const path = "qianwen/" + encodeURIComponent(id) + "/signin";
  const waiting = qianwenWaiting.get(id);
  while (qianwenWaiting.get(id) === waiting) {
    await new Promise((r) => setTimeout(r, 1500));
    if (qianwenWaiting.get(id) !== waiting) return;
    let s;
    try { s = await api(path); } catch (_) { continue; }
    if (s?.state === "pending") continue;
    return qianwenEnd(id, s);
  }
}
