// Providers' lines for the sign-ins magpie found but leaves alone, so
// nobody wonders why an agent that is clearly logged in is not in the
// list: the ones the user removed. app.js imports this when Providers
// draws them (renderExcluded), so it weighs nothing on the core.
// said is a reason magpie sends in sentences (Exclusion.Say: a count, paths
// and the store Codex keeps its sign-in in, so no table has it whole) in
// the reader's language, each slot's value too where i18n.js has it
// (saddestasianman on X: a Chinese window showed it in English)
const said = (ws) => ws.map((w) => t(w.text, Object.fromEntries(Object.entries(w.vars || {}).map(([k, v]) => [k, t(v)])))).join(/^(zh|ja)/.test(locale) ? "" : " ");
window.renderExcluded = function renderExcluded() {
  const box = $("#excluded");
  box.replaceChildren();
  for (const x of providers.excluded || []) {
    if (x.quiet) continue; // dismissed: the Add sheet offers it back (#116)
    const r = el("div", "excluded");
    r.append(icon(x.agentIcon), el("span", "", ""));
    r.lastChild.append(el("b", "", t(x.signedOut ? "{agent}'s saved accounts aren't offered. " : "{agent} is signed in, but stays out of this list. ", { agent: x.agentName })), x.signedOut ? (x.say ? said(x.say) : x.why) : t(x.why));
    if (x.provider) {
      const back = el("button", "link", t("Add it back"));
      back.onclick = () => providerAction("show", { id: x.provider }, t("{name} added back", { name: x.agentName }));
      const quiet = el("button", "link", t("Don't remind me"));
      quiet.title = t("Hide this line; Add a provider still offers it back");
      quiet.onclick = () => providerAction("quiet", { id: x.provider });
      const out = el("button", "link", t("Sign out"));
      out.title = t("magpie signs out the accounts it keeps for {name}; adding it again signs in afresh", { name: x.agentName });
      out.onclick = () => forgetAsk("askForgetAccount", x);
      r.lastChild.append(" ", back, " · ", quiet, " · ", out);
    }
    // an agent signed out here (a banned account logged out, say) lists
    // its saved accounts nowhere else, so this is where they are removed
    // the keychain didn't give Codex's sign-in (#2367): read it once more,
    // the refusal magpie kept dropped, rather than wait it out or restart
    if (x.retry) {
      const again = el("button", "link", t("Try again"));
      again.title = t("Ask the macOS keychain for {agent}'s sign-in again", { agent: x.agentName });
      again.onclick = () => providerAction("keychain-retry", {}, t("{agent}'s sign-in was read from the keychain", { agent: x.agentName }));
      r.lastChild.append(" ", again);
    }
    if (x.signedOut && x.users?.length) {
      const rm = el("button", "link", t("Remove"));
      rm.title = t("magpie forgets the accounts it saved; {agent}'s own files are left as they are", { agent: x.agentName });
      rm.onclick = () => forgetAsk("askForgetSaved", x);
      r.lastChild.append(x.retry ? " · " : " ", rm);
    }
    box.append(r);
  }
};
