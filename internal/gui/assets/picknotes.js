// The notes a model picker's filter adds under its list for models it
// finds and doesn't offer, said why rather than missing without a word.
// app.js imports this the first time a model picker is filtered (its
// keptNotes), so it weighs nothing on the core.

// keptVia: the groups this picker offers that have m
const keptVia = (m) => m.groups.map((g) => pick.options.find((o) => o.ref === g && o.group === ROUTING_GROUPS)).filter(Boolean);

// keptNote: a model of a provider set to "Only through routing groups", or
// one in a group of a provider that hides those (m.grouped), found by the
// picker's filter. It isn't offered: in a group, that group
// is, picked here at a click; in none, nothing uses it, and a click makes
// a group of it.
function keptNote(m) {
  const li = el("li", "kept");
  li.append(icon(m.icon || "generic"));
  const words = el("span", "kept-words");
  const model = m.name || m.id;
  words.append(el("b", "", model));
  const via = keptVia(m);
  const act = el("button", "text action");
  if (via.length) {
    words.append(el("span", "", t(m.grouped ? "{provider} lists {model} only through its routing groups: agents reach it by picking {group}." : "{provider} is used only through routing groups: agents reach {model} by picking {group}.", { provider: m.provider, model, group: via.map((o) => o.label || o.value).join(", ") })));
    act.textContent = t("Pick {group}", { group: via[0].label || via[0].value });
    act.onclick = (ev) => { ev.stopPropagation(); commit(via[0].value); };
  } else {
    words.append(el("span", "", t("{provider} is used only through routing groups, and {model} is in none, so no agent can use it. Make a group of it, or change “Only through routing groups” in {provider}'s models.", { provider: m.provider, model })));
    act.textContent = t("Make a routing group of it");
    act.dataset.feature = "routing groups";
    act.onclick = (ev) => {
      ev.stopPropagation();
      closePicker();
      if (mode !== "window") api("window/main?view=groups&newgroup=" + encodeURIComponent(m.id), {}).catch(statusErr);
      else window.newGroupWith?.(m.id, m.name, ev);
    };
  }
  li.append(words, act);
  return li;
}

// keptAgentNote: a provider that only switches its agent's own sign-in
// (provider.KeptToAgent, "Only switch agy's sign-in"), some model of which
// the filter finds: none of its models is offered, as no request goes to
// it through magpie; a click opens it in Providers, where that is
// unticked (Zaneyunlive on X: Antigravity CLI's models were missing from
// a routing group's picker, its Providers row saying "2 models").
function keptAgentNote(k) {
  const li = el("li", "kept kept-agent");
  li.append(icon(k.icon || "generic"));
  const words = el("span", "kept-words");
  words.append(el("b", "", k.provider), el("span", "", t("Only switches {agent}'s sign-in, so its models don't go through magpie. To use them here, untick Only switch {agent}'s sign-in under its accounts.", { agent: k.agent })));
  const act = el("button", "text action", t("Open {name} in Providers", { name: k.provider }));
  act.onclick = (ev) => {
    ev.stopPropagation();
    closePicker();
    if (mode !== "window") api("window/main?view=providers&edit=" + encodeURIComponent(k.providerId), {}).catch(statusErr);
    else openProvider(k.providerId);
  };
  li.append(words, act);
  return li;
}

// pickNotes: the notes for q, the filter's words in lower case: up to
// three models kept for routing groups, then each provider kept to its
// agent's sign-in that has a model q finds, or whose name it finds. The
// agent's own picker offers its models straight, so says none of it.
window.pickNotes = (q) => {
  // each of q's words, as the picker finds a model (#9274)
  const has = (...s) => hasWords(s.join(" "), q);
  const notes = (state?.unlisted || []).filter((m) => has(m.id, m.name) && (!m.grouped || keptVia(m).length)).slice(0, 3).map(keptNote);
  const own = [pick?.agent?.id, pick?.agent?.name];
  const seen = new Set();
  for (const k of state?.keptToAgent || []) {
    if (seen.has(k.providerId) || own.includes(k.agent) || !has(k.id, k.name, k.provider)) continue;
    seen.add(k.providerId);
    notes.push(keptAgentNote(k));
  }
  return notes;
};
