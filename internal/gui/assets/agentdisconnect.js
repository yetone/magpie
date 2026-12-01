// The ask before magpie is taken out of an agent's config
// (askDisconnectNow): what changes, read from a dry run, and what goes off
// magpie with it; and the ask before a pick takes an agent off magpie
// (askLeaveNow). app.js imports this when either is asked (askDisconnect,
// askLeave), so it weighs nothing on the core.

// alongNotes: what a's Disconnect takes off magpie with it (a.along,
// agent.Along), said before it is done: Codex's takes Orca, which runs
// it, and Orca's the engines magpie connected along with it, never the
// user's own (eerttreeeert on X)
const alongNotes = (a) => (a.along || []).map((n) => el("p", "ag-note ag-along", a.runs ? t("{app} runs {agent} on {agent}'s own settings, so {agent} goes off magpie too", { app: a.name, agent: n }) : t("{app} runs {agent} on {agent}'s own settings, so {app} goes off magpie too", { app: n, agent: a.name })));

// follows: a is on magpie through agents it runs that the user connected
// on their own rows, none of them along with it (no a.along), so its
// Disconnect would take theirs off; it isn't done, and followsAsk says
// how instead (agent.FollowsError; eerttreeeert on X)
const follows = (a) => a.wired && a.runs?.length > 0 && !a.along?.length;
function followsAsk(a) {
  const ed = el("div", "editor disconnect-ask follows-ask");
  const head = el("div", "ehead");
  head.append(icon(a.icon), el("b", "", a.name));
  const one = a.runs.length === 1;
  ed.append(head, el("p", "lib-confirm", one
    ? t("{app} runs {agent} on {agent}'s own settings, so it is on magpie exactly while {agent} is. To take {app} off magpie, disconnect {agent}. Nothing was changed", { app: a.name, agent: a.runs[0] })
    : t("{app} runs {agents} on their own settings, so it is on magpie only while each of them is. To take {app} off magpie, disconnect one of them. Nothing was changed", { app: a.name, agents: new Intl.ListFormat(intlLang()).format(a.runs) })));
  const bar = el("div", "bar");
  const ok = el("button", "text primary", t("OK"));
  ok.onclick = cancelAsk;
  bar.append(el("span", "grow"), ok);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  ok.focus(NO_SCROLL);
}

// askDisconnectNow takes magpie out of a's config once asked (agent.Disconnect)
window.askDisconnectNow = function (a) {
  if (follows(a)) return followsAsk(a);
  const ed = el("div", "editor disconnect-ask");
  const head = el("div", "ehead");
  head.append(icon(a.icon), el("b", "", t("Disconnect {agent} from magpie?", { agent: a.name })));
  ed.append(head);
  ed.append(el("p", "lib-confirm", t("{agent} goes back to how it was before it was connected; these are the places put back.", { agent: a.name })));
  // what changes, line by line, read from a dry run on a copy (preview.go);
  // where none can be had, the old words
  const said = el("p", "lib-confirm", t("magpie takes its endpoint, key, models and effort out of {agent}'s config, restoring what it had. Providers and accounts stay.", { agent: a.name }));
  const body = el("div", "ag-diff-wrap");
  const show = (changes) => {
    if (changes?.length) body.replaceChildren(changesList(changes, 1));
    else body.replaceChildren(said);
  };
  if (previews[a.id]) show(previews[a.id]);
  else body.append(el("div", "ag-diff-loading", t("Reading what changes…")));
  let previewBlocked = !!a.native, revision = "", offline = false;
  loadPreview(a).then((preview) => {
    show(preview.changes);
    revision = preview.revision;
    previewBlocked = !!a.native && !revision;
    go.disabled = previewBlocked;
  }, (err) => { if (!a.native) { show(null); return; } previewBlocked = true; go.disabled = true; body.replaceChildren(el("p", "lib-confirm", t(err.message))); });
  ed.append(body, ...alongNotes(a), el("p", "ag-note", t("The Library's MCP servers, skills and hooks stay")));
  if (kindOf(a) === "codex") ed.append(el("p", "ag-note", t("magpie's provider table stays, so sessions opened on magpie's models still open")));
  const bar = el("div", "bar");
  const go = el("button", "text primary danger-fill", t("Disconnect and restore"));
  go.disabled = previewBlocked;
  go.onclick = async (e) => {
    e.stopPropagation();
    if (previewBlocked) return;
    go.disabled = true;
    go.classList.add("busy");
    try {
      state = await api("agents/" + (offline ? "disconnect-offline/" : "disconnect/") + a.id, offline ? { revision } : {});
      closeConfirmAsk();
      delete previews[a.id];
      if (agentExpanded === a.id) agentExpanded = null;
      renderAgents();
      const msg = t(offline ? "Saved settings restored; magpie was removed from {agent}" : "{agent} no longer goes through magpie; its own settings are back", { agent: a.name });
      saidOk(msg);
    } catch (err) {
      go.disabled = false;
      go.classList.remove("busy");
      if (!offline && err.code === "runtime_unavailable" && err.offline === "disconnect" && revision) {
        offline = true;
        head.querySelector("b").textContent = t("Restore saved settings and remove magpie?");
        ed.querySelector(".lib-confirm").textContent = t("Restore saved settings and remove magpie without contacting Aside? Close Aside first if it is running.");
        go.textContent = t("Restore saved settings and remove magpie");
        cancel.focus(NO_SCROLL);
        return;
      }
      status(t(err.message), "err");
    }
  };
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelAsk;
  bar.append(reopenNote(a), el("span", "grow"), cancel, go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  cancel.focus(NO_SCROLL);
};

// askLeave: what such a pick does, and the way back, before it is made.
// Default isn't Disconnect: it leaves the agent as installed, where
// Disconnect puts back what it had before magpie, so both are offered.
window.askLeaveNow = function (a, field, value, opt) {
  if (value === "" && follows(a)) return followsAsk(a);
  const model = opt?.label || value;
  const ed = el("div", "editor disconnect-ask leave-ask");
  const head = el("div", "ehead");
  head.append(icon(a.icon), el("b", "", t("Take {agent} off magpie?", { agent: a.name })));
  ed.append(head);
  ed.append(el("p", "lib-confirm", value === "" && kindOf(a) === "reasonix"
    ? t("Restores {agent}'s previous {field} selection. Magpie's provider and private credential are removed when neither executor nor planner uses them.", { agent: a.name, field: t(field.label) })
    : value === ""
    ? t("Default is {agent} as installed: magpie's endpoint and models come out, and {agent} starts on its own default model. What it had before magpie isn't put back; Disconnect and restore does that.", { agent: a.name })
    : t("{model} is {agent}'s own model: {agent} asks {vendor} for it itself, with its own sign-in, not through magpie. Picking it takes {agent} off magpie, and it starts on {model}.", { agent: a.name, model, vendor: opt.direct })));
  const others = state.agents.some((x) => x.id !== a.id && onMagpie(x) && !isHidden(x));
  ed.append(el("p", "lib-confirm", others
    ? t("The switch that connects it to magpie goes off, and {agent} is listed under Not set up with the agents not connected. Switch it on again to go back through magpie.", { agent: a.name })
    : t("The switch that connects it to magpie goes off. Switch it on again to go back through magpie.")));
  const bar = el("div", "bar");
  const go = el("button", "text primary", value === "" ? t("Use default") : t("Use {model}", { model }));
  go.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); setPick(a, field, value, opt); };
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelAsk;
  bar.append(reopenNote(a), el("span", "grow"), cancel);
  if (value === "") {
    const restore = el("button", "text", t("Disconnect and restore"));
    restore.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); askDisconnect(a); };
    bar.append(restore);
  }
  bar.append(go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  cancel.focus(NO_SCROLL);
};
