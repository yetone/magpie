// An account stopped for a while (infiniter on Discord: an account whose
// month's free allowance is spent, turned off by hand and on again by
// memory). app.js imports this when an account's tick is turned off, so
// it weighs nothing on the core: the tick opens the app menu, how long,
// and the account is used again by itself once that time is up
// (provider.SetLoginOffFor).

// hours, and the menu's words; 0 is off until turned on again, as before
const OFF_FOR = [[0, "Until turned on again"], [1, "For 1 hour"], [24, "For 1 day"], [168, "For 7 days"], [720, "For 30 days"]];

window.offForMenu = function (e, dot, a, l) {
  e.stopPropagation();
  if (dot.classList.contains("open")) return closeProtoMenu();
  openProtoMenu(dot, OFF_FOR.map(([v, name]) => ({ v: String(v), name, note: "" })), null,
    (v) => accountAction("login/off", { agent: a.agent, user: l.user, hours: +v }), "Stop using this account", "sess-menu off-for");
};
