// What a change to an agent says. Past a short line, the rest (why it is
// on the model it was connected on, and its notice: the shell profiles
// magpie wrote agy's function into, the command for a terminal open
// before) waits in the agent's Details, to be read and copied; the
// status line says only what changed, with a Details that opens them
// (keshen754041 on X: six lines in a toast, gone before they were read).
// app.js's saidOk imports this for every agent's change, so it weighs
// nothing on the core.

// connectedSaid: what the switch connected an agent on, and why (#726:
// switched on, Codex kept its last pick, Claude Code started on a Sonnet
// through magpie and Antigravity on some model, with nothing to say why).
// c is agent.Connection: how the model was chosen. It is said whole, and
// short: only the model, the why left to Details.
const CONN_WAS = "{agent} is connected to magpie · on {model} through magpie, the model it was on";
const CONNECTED_HOW = {
  again: "{agent} is connected to magpie · back on {model}, what it was on when it was switched off",
  same: CONN_WAS,
  alike: CONN_WAS,
  default: "{agent} is connected to magpie · on {model} through magpie: it had no model set, so the first of its own",
  first: "{agent} is connected to magpie · on {model} through magpie: magpie doesn't serve the model it was on",
  remote: "{agent} is connected to magpie · on {model}, as on the remote magpie",
};
function connectedSaid(a, c) {
  const plain = t("{agent} is connected to magpie", { agent: a.name });
  if (a.native && c?.how === "joined") return [plain, plain];
  if (c?.how === "joined") return [t("{agent} is connected to magpie · it stays on its own last pick; magpie's models join its {cmd}", { agent: a.name, cmd: PICKS_IN[kindOf(a)] || "/model" })];
  const now = state.agents.find((x) => x.id === a.id);
  const f = now && startField(now);
  const model = f?.value ? optionFor(f, f.value)?.label || f.value : "";
  return CONNECTED_HOW[c?.how] && model ? [t(CONNECTED_HOW[c.how], { agent: a.name, model }), t("{agent} is connected to magpie · on {model}", { agent: a.name, model })] : [plain, plain];
}

// weigh: a line's length as read, a CJK character counting two. Up to
// SHORT, about two lines of the status line, a change is said whole: a
// restart notice of a line stays in sight.
const SHORT = 160;
const weigh = (s) => [...s].reduce((n, c) => n + (c.codePointAt(0) > 0x2e7f ? 2 : 1), 0);

// noteHome: the agent has a Details to keep what a change said: its row
// opened in the panel, its sheet in the window
function noteHome(a) {
  const n = state.agents?.find((x) => x.id === a.id);
  return !!n?.wired && !n.cliMissing && (mode === "panel" ? !n.import && !(n.launch && !n.fields.length) : connectKind(n) === "ok");
}

// agentSaid: a change to a said, whole when that is short or a has no
// Details, else its short line with the rest kept for a's Details. msg is
// the change said whole (null for a connect, said from c).
window.agentSaid = function (a, msg, ms, notice, c) {
  let short = msg;
  if (msg == null) {
    [msg, short = msg] = connectedSaid(a, c);
    if (ms === undefined && msg !== t("{agent} is connected to magpie", { agent: a.name })) ms = 7000;
  }
  agentNotes.delete(a.id);
  const full = notice ? withNotice(msg, notice) : msg;
  if (weigh(full) <= SHORT || !noteHome(a)) return status(full, notice ? "warn" : "ok", notice ? 9000 : ms);
  const n = state.agents.find((x) => x.id === a.id) || a;
  agentNotes.set(a.id, { said: msg !== short ? msg : "", notice });
  // started from a function magpie gave the shells (agy): how, in a word
  const line = notice && n.typed ? short + " · " + t("type {bin} in a new terminal", { bin: n.typed }) : short;
  const b = el("button", "status-act", t("Details"));
  b.type = "button";
  b.onclick = (e) => openNote(a.id, e);
  status(line, notice ? "warn" : "ok", notice ? 9000 : 7000, b);
  // open already, it shows it now
  if (mode === "panel" || agentExpanded === a.id) renderAgents();
};

// noteLines: what was kept, as the reader's language says it, to select
// or copy whole
window.noteLines = function (a) {
  const { said, notice } = agentNotes.get(a.id);
  const words = [said, notice && tNotice(notice)].filter(Boolean);
  const box = el("div", "ag-vl ag-said");
  box.append(...words.map((w) => el("p", "", w)));
  const cp = el("button", "ag-quiet", t("Copy"));
  cp.type = "button";
  cp.onclick = (e) => { e.stopPropagation(); copy(words.join("\n"), t("Details"), cp); };
  box.append(cp);
  return box;
};

// openNote: the agent's Details opened from the status line, and brought
// into view once its sheet has opened (a click of the reader's, so the
// view may move)
async function openNote(id, e) {
  e.stopPropagation();
  const go = scrollOnPurpose(e, 2500);
  if (mode !== "panel" && view !== "agents" && (await show("agents")) === false) return;
  const row = () => document.querySelector(`#agents .row.agent[data-id="${CSS.escape(id)}"]`);
  if (mode === "panel") { if (panelOpenAgent !== id) row()?.click(); }
  else if (agentExpanded !== id) row()?.querySelector(":scope > .ag-link")?.click();
  const until = performance.now() + 2000;
  const seek = () => {
    const s = row()?.querySelector(".ag-said");
    if (!s && performance.now() < until) return requestAnimationFrame(seek);
    if (s && go) setTimeout(() => s.scrollIntoView({ block: "nearest", behavior: calm() ? "auto" : "smooth" }), calm() ? 0 : 360);
  };
  seek();
}
