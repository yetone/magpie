// The advice shown once a load when the terminal's `magpie` is a copied
// file, not the installer's link (#531). app.js imports this only when
// /api/state names such a copy (cliBehindOnce), so it weighs nothing on
// the core.
window.cliBehindAsk = function (path) {
  if (!$("#modal").hidden) return; // a dialog opened while this loaded: it waits for the next load
  const ed = el("div", "editor");
  const head = el("div", "ehead");
  head.append(el("b", "", t("The `magpie` command is a copy")));
  ed.append(head);
  ed.append(el("p", "lib-confirm", t("The `magpie` command at {path} is a copied file, not the installer's link to the app: it won't follow the app's updates, and an old copy can break what a new one fixed. Re-run the installer, or link it by hand.", { path })));
  const bar = el("div", "bar");
  const quiet = el("button", "text", t("Hide until the next version"));
  quiet.onclick = async (e) => {
    e.stopPropagation();
    try { await api("cli-behind/quiet", {}); } catch (err) { return statusErr(err); }
    closeConfirmAsk();
  };
  const ok = el("button", "text primary", t("OK"));
  ok.onclick = cancelAsk;
  bar.append(el("span", "grow"), quiet, ok);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  ok.focus(NO_SCROLL);
};
