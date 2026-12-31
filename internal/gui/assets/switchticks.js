// The ticks under an agent's accounts that only a Claude, Codex, Antigravity
// CLI or Antigravity (agy TUI) editor shows: Only switch {agent}'s sign-in, agy's
// Switch automatically under it (#1908), Restart the Codex app and
// Continue the task after switching.
// renderAccounts imports this when one of them applies, so it weighs
// nothing on the core for everyone else; so does agy's switch with Only
// switch off (switchEntry), for switchTurningOn, and any pick of another
// account in the switch menu, for switchAccountTo, and its Only switch row,
// for switchOnlyPicked.

// agyTip is what picking an account does under Only switch agy's sign-in: agy
// CLI's accounts serve no requests then (provider.KeptToAgent), agy TUI's,
// each on a home of its own, go on serving them (Paid_Lin on X).
const agyTip = (p) => t(p.id === "agy-tui" ? "Using an account signs agy and the Antigravity app in to it. magpie goes on serving requests on these accounts."
  : "Using an account signs agy and the Antigravity app in to it. Requests on these accounts don't go through magpie.");

// switchTicks(a, p, several): the rows to put under a's account list.
window.switchTicks = function (a, p, several) {
  const rows = [];
  const cx = a.agent === "codex", agy = a.agent === "agy-cli" || a.agent === "agy-tui", goesOn = a.agent === "agy-tui" && t("magpie goes on serving requests on these accounts"), ag = { agent: agy ? "agy" : a.agentName };
  // the rows mark the account agy's keyring names; one signed in outside
  // magpie, or a keyring magpie couldn't read, is said under them (#1762)
  if (agy && p.switchOnly && (a.agyPicked || a.agyUnread)) {
    const on = el("div", "agy-on", a.agyUnread ? t("magpie couldn't read which account agy is signed in to")
      : t("agy and the Antigravity app are signed in to {user}, not {picked}: signed in outside magpie", { user: shownText(p, a.agyOn), picked: shownText(p, a.agyPicked) }));
    if (a.agyUnread) on.title = a.agyUnread;
    rows.push(on);
  }
  if (cx && several || a.agent === "claude" || agy) {
    const [only, cb] = tick(t("Only switch {agent}'s sign-in", ag), p.switchOnly);
    const [tip, on, off] = cx ? [t("When an account is used up, magpie signs {agent} in to the next one, and requests go straight to OpenAI. Open {agent} sessions keep their account until reopened.", ag), t("magpie only switches {agent}'s sign-in; its requests go straight to OpenAI", ag), t("A connected {agent} fails over to your other accounts through magpie again", ag)]
      // agy's sign-in is the one the Antigravity app reads too (#1908)
      : [agy ? agyTip(p) : t("When an account is used up, magpie signs {agent} in to the next one. Requests on these accounts don't go through magpie.", ag), goesOn || t("magpie serves no requests on these accounts"), goesOn || t("magpie serves requests on these accounts again")];
    only.title = tip;
    cb.onchange = () => accountAction("provider/switchonly", { id: p.id, switchOnly: cb.checked }, cb.checked ? on : off);
    rows.push(el("div", "switch-only", only));
    if (agy && p.switchOnly) rows.push(agyAutoSwitch(p));
  }
  if (cx && (several || p.restartApp)) {
    const [re, cb] = tick(t("Restart the {agent} app when magpie switches its account back", ag), !!p.restartApp);
    re.title = t("Off, the {agent} app stays on its account until you restart it. A used-up account restarts it anyway.", ag);
    cb.onchange = () => accountAction("provider/restartapp", { id: p.id, restartApp: cb.checked }, t(cb.checked ? "magpie restarts the {agent} app when it switches accounts back" : "magpie leaves the {agent} app running when it switches accounts back", ag));
    rows.push(el("div", "restart-app", re));
  }
  // a Codex task the used-up account stopped, gone on with once magpie has
  // switched (AAAblwzw on X): the word sent is "Continue" in the user's
  // language; off sends none (provider/codex_continue.go)
  if (cx && several && p.switchOnly && p.autoSwitch !== false) {
    const [go, cb] = tick(t("Continue the task after switching"), !!p.codexContinue);
    cb.onchange = () => accountAction("provider/codexcontinue", { id: p.id, codexContinue: cb.checked ? t("Continue") : "" }, t("Saved"));
    rows.push(el("div", "codex-continue", go));
  }
  if (cx && several && state.agents?.some((x) => x.id === "pi")) rows.push(piAutoSwitch(a, p));
  return rows;
};

// piAutoSwitch: rotates Pi's own ChatGPT login (~/.pi/agent/auth.json) across
// eligible saved ChatGPT accounts when the one Pi uses runs low (ErEbus on
// Discord). Empty pool means all enabled accounts not held by Codex.
function piAutoSwitch(a, p) {
  const box = el("div", "auto-switch pi-auto-switch"), head = el("label", "as-head"), on = !!p.piAutoSwitch;
  const name = el("span", "as-name", t("Switch {agent}'s account automatically", { agent: "Pi" }));
  const sw = libSwitch("use-credits", on, name.textContent);
  head.title = t("When Pi's ChatGPT account runs low, magpie signs Pi in to the next eligible account with room (skipping the one Codex holds). Takes effect on Pi's next turn.");
  head.append(name, sw);
  box.append(head);
  sw.onclick = () => { sw.disabled = true; accountAction("provider/piautoswitch", { id: p.id, piAutoSwitch: !on }, t("Saved")); };
  if (on) {
    box.append(el("div", "sign-in-moves", head.title));
    const pool = Array.isArray(p.piPool) ? p.piPool : [];
    const has = (u) => pool.some((x) => x.toLowerCase() === u.toLowerCase());
    const row = el("div", "as-keep pi-pool"), chips = el("div", "chips");
    row.append(el("span", "", t("Pi candidate pool")));
    const allBtn = Object.assign(el("button", "chip" + (pool.length ? "" : " on"), t("All available")), { type: "button" });
    allBtn.setAttribute("aria-pressed", String(!pool.length));
    allBtn.onclick = () => { if (pool.length) accountAction("provider/pipool", { id: p.id, piPool: [] }, t("Saved")); };
    chips.append(allBtn);
    for (const l of (a.logins || [])) {
      if (l.lapsed || l.accessOnly) continue;
      const picked = has(l.user);
      const b = Object.assign(el("button", "chip" + (picked ? " on" : ""), shownText(p, l.user)), { type: "button" });
      b.dataset.user = l.user;
      b.setAttribute("aria-pressed", String(picked));
      b.onclick = () => {
        const next = picked ? pool.filter((x) => x.toLowerCase() !== l.user.toLowerCase()) : [...pool, l.user];
        accountAction("provider/pipool", { id: p.id, piPool: next }, t("Saved"));
      };
      chips.append(b);
    }
    row.append(chips);
    box.append(row);
  }
  return box;
}


// agyAutoSwitch: off by default, so agy stays on the account the user
// picked. On, when that account runs low, magpie signs agy in to the
// next of the switching plugin's accounts with room, once agy and the Antigravity
// app have quit (a running one writes its account back over a switch).
// Proxying agy's requests got accounts suspended, so this is all magpie
// does for agy under Only switch (#1908).
function agyAutoSwitch(p) {
  const box = el("div", "auto-switch"), head = el("label", "as-head"), on = !!p.autoSwitch;
  const name = el("span", "as-name", t("Switch {agent}'s account automatically", { agent: "agy" }));
  const sw = libSwitch("use-credits", on, name.textContent);
  head.title = t("When agy's account runs low, magpie signs agy in to the next one with room, once agy and the Antigravity app have quit.");
  head.append(name, sw);
  box.append(head);
  // a switch it waits to make: agy or the app runs on the spent account
  // (provider.AgyWaiting), so the switch that hasn't come is no mystery
  const w = p.agyWait;
  // the user's own pick that what runs held back (provider.AgyPick)
  if (w?.picked) box.append(el("div", "as-wait", agyPickSaid(w)));
  else if (w) box.append(el("div", "as-wait", t(w.app || w.pids?.length || p.id === "agy-tui"
    ? "{from} has used its allowance. magpie signs agy in to {to} once agy and the Antigravity app have quit"
    : "{from} has used its allowance. magpie signs agy in to {to} when the Antigravity CLI plugin's agy has ended, within ten minutes", { ...w, from: shownText(p, w.from), to: shownText(p, w.to) })));
  sw.onclick = () => { sw.disabled = true; accountAction("provider/autoswitch", { id: p.id, autoSwitch: !on }, t("Saved")); };
  return box;
}

// agyPickSaid is a pick of agy's account that something running held
// back, in the reader's language: made around the idle Antigravity app,
// quit and opened again, or what it waits for (provider.AgyPick, and
// provider.AgyWait's picked one)
window.agyPickSaid = function (k) {
  const by = providers?.providers?.some((x) => x.id === "agy-tui" && x.switchOnly) ? "agy-tui" : "agy-cli";
  const v = { user: agentShown(by, k.to), pids: (k.pids || []).join(", "), plugin: (k.plugin || []).join(", ") };
  if (k.restarted) return t(k.reopened
    ? "agy is now signed in as {user}. The Antigravity app was idle, so magpie quit it and opened it again on this account"
    : "agy is now signed in as {user}. magpie quit the Antigravity app, which was idle, but it didn't open again: open it yourself", v);
  const wait = t(k.stillOpen ? "The Antigravity app is still open; it may be asking something in its window. magpie signs agy in to {user} once it has quit"
    : k.turn ? "A turn is under way in agy or the Antigravity app. magpie signs agy in to {user} once it has finished"
    : k.pids?.length ? "agy (pid {pids}) is running on its account. magpie signs agy in to {user} once it has quit"
    : k.plugin?.length ? "The Antigravity CLI plugin's agy (pid {plugin}) is still on agy's account. magpie signs agy in to {user} once it has ended, within ten minutes"
    : "The Antigravity app is running on agy's account. magpie signs agy in to {user} once it has quit", v);
  return k.app && k.quits && !k.stillOpen ? wait + " " + t("Then, once it is idle, the Antigravity app is quit and opened again on this account.") : wait;
};

// a pick from agy's switch with Only switch off: it turns on first, asked,
// since magpie then serves no requests on agy CLI's accounts, and agy leaves
// the account it is on
window.switchTurningOn = async function (a, p, user, ag) {
  if (!await confirmAction(t("Only switch {agent}'s sign-in", ag), agyTip(p), t("Turn on"))) return;
  if (!await accountAction("provider/switchonly", { id: p.id, switchOnly: true }, "")) return;
  const on = switchable(a);
  if (on?.switchOnly) switchAccountTo(a, on, user);
};

// switchOnlyPicked turns p's Only switch over: a pick in the switch menu,
// told on (app.js's switchEntry) when that is so afterwards. agy TUI's
// accounts serve either way.
window.switchOnlyPicked = (p, on, ag) => accountAction("provider/switchonly", { id: p.id, switchOnly: !p.switchOnly }, p.id === "agy-tui" || !p.switchOnly ? on
  : p.id === "codex" ? t("A connected {agent} fails over to your other accounts through magpie again", ag) : t("magpie serves requests on these accounts again"));

// switchAccountTo signs a in to user, p's account: a pick in the switch
// menu (app.js's switchEntry) or agy's once Only switch is on
window.switchAccountTo = async function (a, p, user) {
  const said = t("{agent} is now signed in as {user}. New {agent} sessions use this account; one already open keeps its account until it is started again.", { agent: a.name, user: shownText(p, user) });
  // kept signed in to one of the user's choosing (#524): that choice moves
  if (!await (keptLogin(p) ? accountAction("provider/keeplogin", { id: p.id, keepLogin: true, keepLoginAs: user }, said) : accountAction("login/switch", { agent: p.id, user }, said))) return;
  accountSwitched = { agent: a.id, user, at: performance.now() };
  renderAgents();
};
