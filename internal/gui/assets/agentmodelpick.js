// A provider row's agent model buttons and the picker they open. app.js
// imports this before drawing Providers, so the page-specific code stays out
// of the core script budget. A signed-out provider names the agent on each
// model button; the row's own "Signed out" says the sign-in problem, and the
// button's tooltip says it again (#8394).

function modelField(a) {
  const agent = state.agents.find((x) => x.id === a.id);
  return agent?.fields.find((f) => f.key === "model") || null;
}
function ofProvider(p) { return new RegExp(`^(magpie/)?${p.id.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}/`); }

// Pick one of this provider's models for an agent, straight from the row.
function pickForAgent(a, p, btn, ev) {
  const agent = state.agents.find((x) => x.id === a.id);
  const field = modelField(a);
  if (!field) return;
  // on a routing group: the whole picker, the group first, not only this
  // provider's models — picking one would take the agent off the group
  if (a.group) return openPicker(agent, field, btn, ev);
  const pre = ofProvider(p);
  if (!field.options.some((o) => pre.test(o.value))) {
    ev.stopPropagation();
    status(t("{p} exposes no models yet — pick some below", { p: p.name }), "warn");
    reEdit(p.id);
    return;
  }
  openPicker(agent, field, btn, ev, (o) => pre.test(o.value));
}
window.pickForAgent = pickForAgent;

window.agentModelUses = function (p, lapsed) {
  const uses = el("div", "uses");
  const signInAgain = lapsed ? t("Current provider needs sign-in again") : "";
  if (lapsed) uses.classList.add("lapsed");
  for (const a of p.agents.filter((x) => x.current)) {
    const b = el("button", "use");
    b.title = a.group ? t("{name} · {model}, through the routing group {group} — click to change", { name: a.name, model: a.model, group: a.group })
      : t("{name} · {model} — click to change", { name: a.name, model: a.model });
    if (lapsed) {
      const label = t("{agent} · Change model", { agent: a.name });
      b.classList.add("use-labelled");
      b.title += "\n" + signInAgain;
      b.setAttribute("aria-label", label);
      b.append(icon(a.icon), el("span", "use-label", label));
    } else {
      b.append(icon(a.icon));
    }
    b.onclick = (ev) => pickForAgent(a, p, b, ev);
    uses.append(b);
  }
  return uses;
};
