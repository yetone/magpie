// Claude Code's auto mode model: its line in Details, the advisor's after
// it, and Manual mode with its questions checked first by that model
// (HSILIN9527 on X; agent's claude_check.go): one switch, at the foot of
// the picker the model is picked in. Off until the user turns it on, and it
// says whose check it is. app.js draws the lines, and the switch when that
// picker opens.
const CHECK_NAME = "Check actions in Manual mode";
const CHECK_SAYS = "Claude Code runs in Manual mode: what the model picked here finds clearly safe runs, and you are asked about the rest. In claude -p, what it doesn't find safe doesn't run. It is that model's check, not Anthropic's, and each one is a request to it.";
const checkField = (a) => a.own?.find((f) => f.key === "action_check");
window.autoModeLines = (a, line, fieldBtn) => {
  const of = (label, name, hint) => {
    const f = a.fields.find((f) => f.label === label && (f.options.length || f.value));
    return f ? [line(el("span", "ag-tier", name), fieldBtn(f, "ag-pick"), el("span", "ag-hint", hint))] : [];
  };
  return [
    // the model its auto mode classifier runs on; unset, Claude Code's own
    ...of(AUTO_MODE, t("Auto mode"), t(checkField(a)?.value ? "checks what Claude Code would ask you, in Manual mode" : "the model that checks each action in auto mode")),
    // the model its advisor (/advisor) asks; unset, off
    ...of(ADVISOR, t("Advisor"), "/advisor"),
  ];
};
window.actionCheckFoot = (a) => {
  const f = checkField(a), opened = pick, pop = $("#pop");
  if (!f || opened?.field.label !== AUTO_MODE || opened.agent.id !== a.id) return;
  pop.querySelector(":scope > .check-foot")?.remove();
  const on = f.value === "on", offered = on || f.options.some((o) => o.value === "on");
  // why it can't be turned on, or what to know of it here
  const note = f.options[0]?.note;
  const foot = el("div", "check-foot"), who = el("div", "who");
  who.append(el("div", "name", t(CHECK_NAME)), el("div", "sub", t(offered ? CHECK_SAYS : note)));
  if (offered && note) who.append(el("div", "sub", t(note)));
  const s = libSwitch("check-sw", on, t(CHECK_NAME));
  s.disabled = !offered;
  s.onclick = async () => {
    const lit = (is) => { s.classList.toggle("on", is); s.setAttribute("aria-checked", String(is)); };
    s.disabled = true;
    lit(!on);
    try {
      state = await api("set", { agent: a.id, field: f.key, value: on ? "" : "on" });
      if (pick === opened) closePicker();
      renderAgents();
      saidOk(t("{agent} action check → {value}", { agent: a.name, value: t(on ? "off" : "on") }), undefined, a);
    } catch (e) {
      s.disabled = false;
      lit(on);
      statusErr(e);
    }
  };
  foot.append(who, s);
  pop.append(foot);
};
