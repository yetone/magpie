// The asks before an account is forgotten or signed out (askForgetSaved,
// askForgetAccount, askSignOutLogin). app.js imports this when one is asked
// (forgetAsk), so it weighs nothing on the core.

// askForgetSaved asks before magpie drops the accounts it saved of an agent
// signed out here, as a reset asks; it forgets only magpie's copies, never
// the agent's own files or keychain. It is the reset's dialog, so the
// backdrop and Escape close it the same way.
export function askForgetSaved(x) {
  const ed = el("div", "editor forget-ask");
  const head = el("div", "ehead");
  head.append(icon(x.agentIcon), el("b", "", t(x.users.length === 1 ? "Remove {agent}'s saved account?" : "Remove {agent}'s {n} saved accounts?", { agent: x.agentName, n: x.users.length })));
  ed.append(head);
  ed.append(el("p", "lib-confirm", t("magpie forgets its copy of {users}. {agent}'s own files and sign-in, and the account itself, are left as they are.", { users: x.users.map((u) => agentShown(x.agent, u)).join(", "), agent: x.agentName })));
  const bar = el("div", "bar");
  const go = el("button", "text primary danger-fill", t("Remove"));
  go.onclick = async (e) => {
    e.stopPropagation();
    go.disabled = true;
    go.classList.add("busy");
    for (const [i, user] of x.users.entries()) {
      const last = i === x.users.length - 1;
      if (!await accountAction("login/forget", { agent: x.agent, user }, last ? t("{user} removed", { user: x.users.map((u) => agentShown(x.agent, u)).join(", ") }) : "", true)) {
        go.disabled = false;
        go.classList.remove("busy");
        return;
      }
    }
    closeConfirmAsk();
  };
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelAsk;
  bar.append(el("span", "grow"), cancel, go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  cancel.focus();
}

// askForgetAccount asks before magpie signs a removed account out for
// good: what magpie keeps of its sign-ins goes, so adding it again signs in
// afresh rather than bringing the old account back (#694). The vendor's
// account itself is left as it is.
export function askForgetAccount(x) {
  const ed = el("div", "editor forget-ask");
  const head = el("div", "ehead");
  head.append(icon(x.agentIcon), el("b", "", t("Sign {name} out of magpie?", { name: x.agentName })));
  ed.append(head);
  ed.append(el("p", "lib-confirm", t("magpie signs out the accounts it keeps for {name} and forgets them; adding {name} again signs in afresh. The account itself is left as it is.", { name: x.agentName })));
  // the one Codex is signed in to goes last, and Codex with it (ForgetLogin)
  if (x.agent === "codex") ed.append(el("p", "lib-confirm", t("Codex itself is signed out too, as codex logout does.")));
  const bar = el("div", "bar");
  const go = el("button", "text primary danger-fill", t("Sign out"));
  go.onclick = async (e) => {
    e.stopPropagation();
    go.disabled = true;
    go.classList.add("busy");
    // failed, the ask stays with the error in it rather than close over it
    // (#874: the error showed for a blink as the ask closed)
    if (await providerAction("forget", { id: x.provider }, t("{name} signed out", { name: x.agentName }))) closeConfirmAsk();
    else go.disabled = false;
  };
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelAsk;
  bar.append(el("span", "grow"), cancel, go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  cancel.focus(NO_SCROLL);
}

// askSignOutLogin asks before Codex is signed out of its only account, as
// codex logout does: its sign-in file goes and magpie forgets the account.
// It is the reset's dialog, so the backdrop and Escape close it the same way,
// back to the provider's editor it was asked from.
export function askSignOutLogin(a, l) {
  const ed = el("div", "editor forget-ask");
  const head = el("div", "ehead");
  head.append(icon(a.agentIcon), el("b", "", t("Sign {agent} out of {user}?", { agent: a.agentName, user: agentShown(a.agent, l.user) })));
  ed.append(head);
  ed.append(el("p", "lib-confirm", t("{agent} is signed out, as codex logout does, and magpie forgets the account. Sign in again to use it; an open {agent} may need quitting and opening again. The account itself is left as it is.", { agent: a.agentName })));
  const bar = el("div", "bar");
  const go = el("button", "text primary danger-fill", t("Sign out"));
  go.onclick = async (e) => {
    e.stopPropagation();
    go.disabled = true;
    go.classList.add("busy");
    if (await accountAction("login/forget", { agent: a.agent, user: l.user }, t("{agent} signed out of {user}", { agent: a.agentName, user: agentShown(a.agent, l.user) }), true)) closeConfirmAsk();
    else go.disabled = false;
  };
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelAsk;
  bar.append(el("span", "grow"), cancel, go);
  ed.append(bar);
  ed.back = renderProviders; // the provider's editor it was asked from
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  cancel.focus(NO_SCROLL);
}
