// StepFun's Step Plan and Baidu Qianfan's Token Plan Personal bookmarklet
// sign-in forms (stepfun_plan.go, qianfan_plan.go). app.js imports this
// when such a provider's editor opens, so it weighs nothing on the core.
window.renderStepPlan = function renderStepPlan(sp, id, n) {
  n ||= { route: "stepfun", bm: "magpie · StepFun", state: t("Signed in · the Usage page shows the Step Plan"),
    open: t("Sign in to StepFun in your browser ↗"), ok: t("Signed in to StepFun") };
  const box = el("div", "stepplan");
  if (sp.signedIn) {
    const row = el("div", "pair");
    const side = el("div", "side");
    const out = el("button", "text", t("Sign out"));
    out.onclick = async () => {
      try { providers = await api(n.route + "/" + encodeURIComponent(id) + "/signout", {}); renderProviders(); } catch (e) { statusErr(e); }
    };
    side.append(out);
    row.append(el("span", "state", n.state), side);
    box.append(row);
    return box;
  }
  const steps = el("ol", "steps");
  const s1 = el("li");
  const open = el("button", "link", n.open);
  open.onclick = () => api("open", { url: sp.url });
  s1.append(open);
  const s2 = el("li");
  // dragged to the bookmarks bar it is a bookmark; a click here does nothing
  const bm = el("a", "bookmarklet", n.bm);
  bm.href = sp.bookmarklet;
  bm.onclick = (e) => e.preventDefault();
  const cp = el("button", "link", t("copy it"));
  cp.onclick = () => copy(sp.bookmarklet, t("Bookmarklet"), cp);
  s2.append(document.createTextNode(t("Drag ")), bm, document.createTextNode(t(" to the bookmarks bar (or ")), cp, document.createTextNode(t(" as a bookmark's URL), then click it on the signed-in page")));
  const s3 = el("li");
  const pair = el("div", "pair");
  const paste = input("", t("paste what it copied"), "password");
  const go = el("button", "text", t("Save"));
  const save = async () => {
    if (!paste.value.trim()) return;
    go.disabled = paste.disabled = true;
    try {
      providers = await api(n.route + "/" + encodeURIComponent(id) + "/session", { text: paste.value });
      renderProviders();
      status(n.ok, "ok");
    } catch (e) {
      go.disabled = paste.disabled = false;
      statusErr(e);
    }
  };
  go.onclick = save;
  paste.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") save(); };
  paste.onpaste = () => setTimeout(save);
  const side = el("div", "side");
  side.append(go);
  pair.append(paste, side);
  s3.append(pair);
  steps.append(s1, s2, s3);
  box.append(steps);
  return box;
};

window.stepPlanField = (p) => {
  const sp = p.stepPlan;
  return field(t("Step Plan allowances"), renderStepPlan(sp, p.id), !sp.keyReads && t("A key tells only the balance. The Step Plan's 5-hour, weekly and credit windows are told only to a StepFun sign-in: bring yours here once and magpie keeps it (for 30 days), used for nothing else."));
};

window.qianfanPlanField = (p) => {
  const sp = p.qianfanPlan;
  return field(t("Token Plan usage"), qianfanSteps(sp, p.id, sp.ended), qianfanWhy());
};

// qianfanSteps: the console's sign-in steps (open it, drag the bookmarklet,
// paste), the provider's or, with n.ref, one key's own account's
// (keyedit.js, which shows them under the key's Advanced with the same
// words and why)
window.qianfanSteps = (sp, id, ended, n = {}) => {
  const box = renderStepPlan(ended ? { ...sp, signedIn: false } : sp, id, {
    route: "qianfan", bm: "magpie · Qianfan", state: t("Signed in · the Usage page shows the Token Plan"),
    open: t("Sign in to the Baidu Cloud console in your browser ↗"), ok: t("Signed in to the Baidu Cloud console"),
  });
  if (ended) box.prepend(el("div", "state ended", t("Baidu Cloud ended this sign-in. Bring a new one:")));
  const paste = box.querySelector("input");
  if (paste && n.ref) {
    // a key's: its own field's name, what it copied posted with the key's
    // ref, Save with nothing in it pointing there, Escape leaving the key
    const go = paste.closest(".pair").querySelector("button");
    paste.placeholder = n.paste;
    paste.setAttribute("aria-label", n.paste);
    const save = () => {
      if (!paste.value.trim()) return paste.focus(NO_SCROLL);
      go.classList.add("busy");
      accountAction("qianfan/" + encodeURIComponent(id) + "/session", { ref: n.ref, text: paste.value }, n.ok);
    };
    go.onclick = save;
    paste.onpaste = () => setTimeout(save);
    paste.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") save(); else if (e.key === "Escape") n.cancel?.(); };
  }
  return box;
};
window.qianfanWhy = () => t("A key tells nothing of the plan's usage. Its month is told only to a sign-in on Baidu Cloud's console: bring yours here once and magpie keeps it, used for nothing else. If magpie can't use what the bookmarklet copied, paste the Cookie header of the console's request from your browser's developer tools.");
