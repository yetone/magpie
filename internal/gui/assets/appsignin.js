// The Switch accounts only menu of an app whose own sign-in magpie keeps
// (WorkBuddy, Kevendryr on X; provider.AppSignIns): the accounts the app
// has been signed in to, Add an account… and Forget an account…. A pick
// signs the app in to that one again; no request goes through magpie.
// appSignInEntry imports this on the first click, so it weighs nothing on
// the core for everyone else.

window.appSignInMenu = function (a, b) {
  const ls = a.signIns, on = ls.find((l) => l.active), ag = { agent: a.name };
  const opts = ls.map((l) => ({ v: "u:" + l.uid, name: l.user, literalName: true, note: l.lapsed ? "Sign-in required" : "" }));
  const more = t("Sign in to another account in {agent}; magpie keeps each one it is signed in to", ag);
  opts.push({ v: "add", name: "Add an account…", note: more });
  const others = ls.filter((l) => !l.active);
  if (others.length) opts.push({ v: "forget", name: "Forget an account…", note: "" });
  const act = async (action, l) => {
    try {
      state = await api("agents/signin/" + a.id, { action, uid: l.uid });
    } catch (e) {
      statusErr(e);
      return;
    }
    if (action === "switch") {
      accountSwitched = { agent: a.id, user: l.user, at: performance.now() };
      status(t("{agent} is now signed in as {user}", { ...ag, user: l.user }));
    }
    renderAgents();
  };
  openProtoMenu(b, opts, "u:" + (on?.uid || ""), (v) => {
    const l = ls.find((x) => "u:" + x.uid === v);
    if (v === "add") status(more);
    else if (v === "forget") {
      // the second menu: only one not signed in now can be forgotten
      openProtoMenu(b, others.map((x) => ({ v: "u:" + x.uid, name: x.user, literalName: true, note: "" })), "", async (w) => {
        const x = others.find((o) => "u:" + o.uid === w);
        if (x && await confirmAction(t("Forget {name}?", { name: x.user }), t("magpie forgets this account; {agent} stays signed in as it is. Sign in to it in {agent} again to have it back.", ag), t("Forget"))) act("forget", x);
      }, "Forget an account…", "sess-menu", "right");
    } else if (l && !l.active) act("switch", l);
  }, "Switch accounts only", "sess-menu", "right");
};
