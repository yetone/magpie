// An account or an API key stopped for a while (infiniter on Discord: an
// account whose month's free allowance is spent, turned off by hand and on
// again by memory; then nine keys the same way; then a whole provider,
// KaCli Core H on Discord). app.js imports this when an account's or a
// key's tick, a key's Switch off, or a provider's switch is pressed, so it
// weighs nothing on the core: the control opens the app menu, how long,
// and the account, key or provider is used again by itself once that time
// is up (provider.SetLoginOffFor, SetKeyOffFor, SetOffFor).

// hours, and the menu's words; 0 is off until turned on again, as before
const OFF_FOR = [[0, "Until turned on again"], [1, "For 1 hour"], [24, "For 1 day"], [168, "For 7 days"], [720, "For 30 days"]];

// offForOpen opens the menu on at, titled head; post(hours) stops it
function offForOpen(e, at, head, post) {
  e.stopPropagation();
  if (at.classList.contains("open")) return closeProtoMenu();
  openProtoMenu(at, OFF_FOR.map(([v, name]) => ({ v: String(v), name, note: "" })), null, (v) => post(+v), head, "sess-menu off-for");
}

window.offForMenu = function (e, dot, a, l) {
  offForOpen(e, dot, "Stop using this account", (hours) => accountAction("login/off", { agent: a.agent, user: l.user, hours }));
};

// a key's, from its tick or its Switch off (at)
window.keyOffForMenu = function (e, at, p, k) {
  offForOpen(e, at, "Stop using this key", (hours) => {
    if (at.classList.contains("key-switch")) at.classList.add("busy");
    accountAction("keys/off", { id: p.id, ref: k.id, hours });
  });
};

// a provider's, from its switch on the Providers page or the Routing
// page's heading (at): switched off, and said with when it is back
window.providerOffForMenu = function (e, at, p) {
  offForOpen(e, at, "Stop using this provider", async (hours) => {
    await switchProvider(p, false, at, hours);
    const back = hours > 0 && providers?.providers?.find((x) => x.id === p.id)?.offUntil;
    if (back) saidMoved(t("{name} is off until {time}, then on again by itself", { name: p.name, time: restBack(back) }));
  });
};
