// Baidu Qianfan's Token Plan Personal: its month is told only to a sign-in
// on Baidu Cloud's console, brought by the bookmarklet and paste StepFun's
// Step Plan uses (renderStepPlan) and kept per provider id
// (qianfan_plan.go). A sign-in the console has ended (sp.ended) asks for a
// new one with the same steps, saying why. app.js imports this when such a
// provider's editor opens, so it weighs nothing on the core.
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
