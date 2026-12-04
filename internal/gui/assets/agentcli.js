// An agent's CLI, updated or uninstalled, each the way it was installed
// (agent/cliupdate.go, agent/uninstall.go). app.js imports this when either
// is asked (updateCLI, askUninstall), so it weighs nothing on the core.

// updateCLINow updates one agent's CLI; "" when it went well, else why
// not. Quiet (Update all) leaves the saying to the caller. Each version it went
// from and to is said once (37FlowAI on X: "Pi 从 v1.0x 更新到 v1.10").
window.updateCLINow = async function (a, btn, quiet = false) {
  if (cliBusy.has(a.id)) return t("{agent} is already being updated", { agent: a.name });
  const from = cliInfo[a.id]?.version;
  cliBusy.add(a.id);
  if (btn) paintCLIButton(btn, cliInfo[a.id] || {}, true); // in place: what was clicked stays
  else paintCLI(a.id);
  paintUpdateAll();
  try {
    const c = await api("agents/cli/" + encodeURIComponent(a.id), {});
    cliInfo[a.id] = c;
    if (cliAll && quiet) cliAll.changed.push(versionChange(a.name, from, c.version));
    if (!quiet) status(from && from !== c.version ? t("{agent} updated: {from} → {v}", { agent: a.name, from, v: c.version })
      : t("{agent} updated to {v}", { agent: a.name, v: c.version }), "ok");
    return "";
  } catch (e) {
    if (!quiet) status(e.message, "err", 12000);
    cliBusy.delete(a.id);
    await loadCLIs(); // what it is now
    return e.message;
  } finally {
    cliBusy.delete(a.id);
    paintCLI(a.id);
    paintUpdateAll();
  }
};


// askUninstallNow: the command that runs, the agent's sessions kept unless
// the user ticks them along, and what the command printed when it fails
// (haha1897 on X). Its folder, settings and sign-in stay.
window.askUninstallNow = function (a) {
  const c = cliInfo[a.id] || {};
  const ed = el("div", "editor disconnect-ask uninstall-ask");
  const head = el("div", "ehead");
  head.append(icon(a.icon), el("b", "", t("Uninstall {agent}?", { agent: a.name })));
  const cmd = el("code", "ag-code un-cmd", c.uninstall);
  const notes = [el("p", "ag-note", t("{agent}'s own folder, settings and sign-in stay.", { agent: a.name }))];
  if (a.wired) notes.push(el("p", "ag-note", t("magpie is taken out of its config, as Disconnect does.")));
  if (c.admin) notes.push(el("p", "ag-note", t("Windows asks for an administrator first.")));
  const [keep, box] = tick(t("Also remove {agent}'s sessions from magpie", { agent: a.name }), false);
  keep.classList.add("un-sessions");
  const err = el("p", "un-err");
  const out = el("pre", "un-out");
  err.hidden = out.hidden = true;
  ed.append(head, cmd, ...notes, keep, err, out);
  const bar = el("div", "bar");
  const go = el("button", "text primary danger-fill", t("Uninstall"));
  go.onclick = async (e) => {
    e.stopPropagation();
    go.disabled = box.disabled = true;
    go.classList.add("busy");
    err.hidden = out.hidden = true;
    try {
      const r = await api("agents/uninstall/" + encodeURIComponent(a.id), { sessions: box.checked });
      closeConfirmAsk();
      if (r.still) status(t("{agent} is still found at {path}: another copy, installed some other way. magpie left it as it is.", { agent: a.name, path: r.still }), "warn", 12000);
      else if (r.disconnectError) status(t("{agent} was uninstalled, but magpie couldn't be taken out of its config: {why}", { agent: a.name, why: r.disconnectError }), "warn", 12000);
      else saidOk(r.trashed?.deleted.length ? t("{agent} was uninstalled, and {n} of its sessions moved to magpie's trash", { agent: a.name, n: r.trashed.deleted.length }) : t("{agent} was uninstalled", { agent: a.name }));
      try { state = await api("state"); } catch {}
      renderAgents();
      loadCLIs();
    } catch (x) {
      go.disabled = box.disabled = false;
      go.classList.remove("busy");
      err.textContent = x.output ? t("The uninstall didn't finish. This is what it printed:") : x.message;
      err.hidden = false;
      if (x.output) { out.textContent = x.output; out.hidden = false; out.scrollTop = out.scrollHeight; }
    }
  };
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelAsk;
  bar.append(el("span", "grow"), cancel, go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  cancel.focus(NO_SCROLL);
};
