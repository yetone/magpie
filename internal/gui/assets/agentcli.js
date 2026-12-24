// An agent's CLI, updated or uninstalled, each the way it was installed
// (agent/cliupdate.go, agent/uninstall.go), and the note of an old omp's row
// (agent/omp_version.go). app.js imports this when one of them is asked
// (updateCLI, askUninstall, ompOldNote), so it weighs nothing on the core.

// versionChange: "Pi 1.0.9 → 1.1.0", or the name and the version now
// when the one before isn't known or is the same
const versionChange = (name, from, to) => from && to && from !== to ? `${name} ${from} → ${to}` : [name, to].filter(Boolean).join(" ");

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
  delete cliFails[a.id];
  const command = cliInfo[a.id]?.command;
  watchRuns();
  try {
    const c = await api("agents/cli/" + encodeURIComponent(a.id), {});
    cliInfo[a.id] = c;
    if (cliAll && quiet) cliAll.changed.push(versionChange(a.name, from, c.version));
    if (!quiet) status(from && from !== c.version ? t("{agent} updated: {from} → {v}", { agent: a.name, from, v: c.version })
      : t("{agent} updated to {v}", { agent: a.name, v: c.version }), "ok");
    return "";
  } catch (e) {
    // what it printed, whole, a click away (pota on Discord)
    if (e.output) cliFails[a.id] = { name: a.name, command: e.command || command, output: e.output };
    if (!quiet) status(e.message, "err", 12000, e.output && cliDetails([cliFails[a.id]]));
    cliBusy.delete(a.id);
    await loadCLIs(); // what it is now
    return e.message;
  } finally {
    cliBusy.delete(a.id);
    paintCLI(a.id);
    paintUpdateAll();
  }
};


// While an update runs, its row says for how long, and the last line its
// command printed, or the command until it prints one: "Updating…" alone
// sat there for minutes while a download or Homebrew's own update said
// nothing (pota on Discord). Asked every second while one runs, drawn in
// place so the row keeps its height; nothing more when none runs.
let cliRuns = {}, cliWatching = false;
const runClock = (ms) => { const s = Math.floor(ms / 1000); return Math.floor(s / 60) + ":" + String(s % 60).padStart(2, "0"); };
window.cliRunTag = function (id, b, box) {
  const r = cliRuns[id];
  if (!r || !b.classList.contains("busy")) return;
  // after the pill, which keeps its width: the line gets what room is left
  let log = box.querySelector(".ag-log");
  if (!log) b.after(log = el("span", "ag-log"));
  log.replaceChildren(el("span", "ag-t", runClock(r.elapsed)), " · " + (r.line || r.command));
  log.title = [r.command, r.line].filter(Boolean).join("\n");
};
async function watchRuns() {
  if (cliWatching) return;
  cliWatching = true;
  try {
    while (cliBusy.size) {
      try { cliRuns = (await api("agents/cli/running")) || {}; } catch { cliRuns = {}; }
      for (const id of cliBusy) {
        for (const b of document.querySelectorAll(`#agents .row.agent[data-id="${CSS.escape(id)}"] .ag-up.busy`)) cliRunTag(id, b, b.parentNode);
      }
      await new Promise((go) => setTimeout(go, 1000));
    }
  } finally { cliWatching = false; cliRuns = {}; }
}

// what failed updates printed, by agent id, for Details (an Update all
// gathers its own)
window.cliFails = {};
// cliDetails: the status line's Details for failed updates
window.cliDetails = function (fails) {
  const b = el("button", "status-act", t("Details"));
  b.type = "button";
  b.onclick = (e) => { e.stopPropagation(); updateOutput(fails); };
  return b;
};
// updateOutput: each failed update's command and everything it printed,
// to select or copy
function updateOutput(fails) {
  const ed = el("div", "editor disconnect-ask uninstall-ask update-out");
  const head = el("div", "ehead");
  head.append(el("b", "", fails.length > 1 ? t("{n} updates didn't finish", { n: fails.length }) : t("{agent}'s update didn't finish", { agent: fails[0].name })));
  ed.append(head);
  for (const f of fails) {
    if (fails.length > 1) ed.append(el("p", "ag-note", f.name));
    const out = el("pre", "un-out", f.output);
    ed.append(el("code", "ag-code un-cmd", f.command || ""), out);
  }
  const bar = el("div", "bar");
  const text = fails.map((f) => [fails.length > 1 && f.name, f.command && "$ " + f.command, f.output].filter(Boolean).join("\n")).join("\n\n");
  const cp = el("button", "text", t("Copy"));
  cp.onclick = (e) => { e.stopPropagation(); copy(text, t("Details"), cp); };
  const close = el("button", "text primary", t("Close"));
  close.onclick = cancelAsk;
  bar.append(el("span", "grow"), cp, close);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  for (const o of ed.querySelectorAll(".un-out")) o.scrollTop = o.scrollHeight; // the end says why
  close.focus(NO_SCROLL);
}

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

// ompOldNote says in o, beside omp's version on its row, that an older omp
// here keeps max or native compaction out of models.yml for every omp, the
// one whose version the row shows too (TomXPRIME on #11351 and #11363). It
// says "another omp" when it isn't that one: "omp 16.2.12 is too old" beside
// "omp 19.8.14" read as a contradiction. Its tip has which omp, and how they
// come back; the version's has it too.
window.ompOldNote = function (o, { version: shown, path: at, ompOld: { version: v, path = "", max, compaction } }) {
  const other = shown ? shown !== v : at !== path;
  o.textContent = v && other
    ? t(!compaction ? "No Max: another omp here, {v}, is too old" : max ? "No Max or native compaction: another omp here, {v}, is too old" : "No native compaction: another omp here, {v}, is too old", { v })
    : v ? t(!compaction ? "No Max: omp {v} is too old" : max ? "No Max or native compaction: omp {v} is too old" : "No native compaction: omp {v} is too old", { v })
    : other ? t(!compaction ? "No Max: another omp's version can't be read" : max ? "No Max or native compaction: another omp's version can't be read" : "No native compaction: another omp's version can't be read")
    : t(!compaction ? "No Max: omp's version can't be read" : max ? "No Max or native compaction: omp's version can't be read" : "No native compaction: omp's version can't be read");
  o.title = [
    v ? t("Every omp here reads the same models.yml, and omp {v} at {path} is too old.", { v, path })
      : t("Every omp here reads the same models.yml, and magpie can't read the version of the one at {path}, so it counts as an old one.", { path }),
    max && t("Max needs omp 16.4.0: an older one refuses the whole file over it, so magpie's models go up to xhigh."),
    compaction && t("Native compaction needs omp 16.2.13: without it omp writes the summary with its own model."),
    t("It comes back once that omp is updated or removed."),
  ].filter(Boolean).join("\n");
  const ver = o.parentNode?.querySelector(".ag-ver");
  if (ver) ver.title += "\n" + o.title;
  o.hidden = false;
};
