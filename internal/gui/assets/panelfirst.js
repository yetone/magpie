// The tray panel's Usage tab puts a vendor's account first (RealZeroP27
// on X: switch Codex's account there, not on the Providers page). app.js
// draws the vendor's count as a button (panelFirstMenu) and imports this
// when it is pressed, so the menu weighs nothing on the core. The menu
// lists the accounts the provider editor can put first, the first
// ticked; a pick does what the editor's Make first or Use does
// (putFirst), and Manage accounts… opens the window's Providers.
window.panelFirstOpen = async function open(b, qs, f) {
  // the kept list drew it: the menu waits for a fresh read, as the
  // Agents row's account menu does (switchEntry)
  const s = panelAccts?.last && await api("providers").catch(() => null);
  if (s) {
    panelAccts = s;
    renderAgents();
    renderPanelQuota(true);
    const again = [...document.querySelectorAll("#panelQuota .pq-pick")].find((x) => x.closest(".pq-group")?.dataset.provider === qs[0].provider);
    return again?.click();
  }
  const opts = f.can.map((l) => ({ v: "u:" + l.user, name: agentShown(f.a.agent, l.user), literalName: true, note: accountPlan({ agent: f.a.agent, builtin: f.a.builtin, plan: l.plan }) }));
  opts.push({ v: "manage", name: "Manage accounts…", note: "" });
  openProtoMenu(b, opts, "u:" + (f.user || ""), (v) => {
    const l = f.can.find((x) => "u:" + x.user === v);
    if (v === "manage") api("window/main?view=providers", {}).catch(statusErr);
    else if (l && l.user !== f.user) putFirst(f.a, f.p, l).then(() => renderPanelQuota(true));
  }, "Use first", "sess-menu", "left");
};

// putFirst puts l first: the editor's Make first or Switch to this
// account, and a pick in the menu above. Kept signed in to one of the
// user's choosing (#524), it arranges the order; else it signs the agent
// in to l (login/switch).
window.putFirst = function (a, p, l) {
  const own = subOf(a.agent)?.own, user = shownText(p, l.user), on = !l.paused && (l.active || l.on), gw = t("The gateway now uses {user} first", { user }), as = t("{agent} is now signed in as {user}", { agent: a.agentName, user });
  // under Smart a new account renews last, so it waited for the others to
  // run low while it read First (dugujie62 on Discord): first: true
  // routes it In order. Only switch its sign-in has no order to say:
  // no request goes through magpie (the owner, 12-22)
  const note = !p?.switchOnly && (p?.account && !p.routing ? t("Routing is now In order: requests go to {user} first", { user }) : byQuotaOf(p) && firstNoteOf(p, l.user));
  if (keptLogin(p)) {
    const ls = loginsInOrder(a, p);
    return accountAction("provider/arrange", { id: p.id, accountOrder: [l.user, ...ls.filter((x) => x !== l).map((x) => x.user)], first: true }, note || gw);
  }
  return accountAction("login/switch", { agent: a.agent, user: l.user, first: true }, on && note ? (own ? "" : as + " ") + note : own ? gw : as);
};
