// The menu of a usage window's meter on an account's row (willz on
// Discord): the account's cap, none, a share or an amount of this window's
// own, and Keep pace beside them (chet030714 on X: stop while more of the
// window is used than is free so far, so it lasts until it resets).
// app.js imports this when a meter is first clicked (windowCapMeter), or
// the account's cap (accountCapPill), so it weighs nothing on the core.

// a cap is 0.1–99.9, one decimal place at most, "," taken for "."
const capOf = (v) => /^(\d+(\.\d)?|\.\d)$/.test(v = v.replace(/[\s%]/g, "").replace(",", ".")) && v >= 0.1 && v <= 99.9 ? +v : null;

// Which models the account's caps stop (provider.AccountCapModels, qzcn2 on
// X: a plan shared by a team, whose dearest model alone stops at 80%): one
// list for all of its caps, on both menus once a cap or Keep pace is set.
// None with a cap on Claude's usage credits alone (capsByModel).
const STOPS = -4;
function stopsOpt(p, user) {
  if (!capsByModel(p, user)) return [];
  const ids = capStopsOf(p, user) || [];
  return [{ v: STOPS, name: "Stops", note: ids.length > 1 ? t("{n} models", { n: ids.length }) : ids.length ? modelNames(p, ids) : t("All models") }];
}
function pickStops(b, p, user) {
  const who = refShown(p, user), now = capStopsOf(p, user) || [];
  const ids = [...new Set([...(p.models || []).filter((m) => m.on).map((m) => m.id), ...now])];
  openProtoMenu(b, [{ v: "", name: "All models", note: "" }, ...ids.map((id) => ({ v: id, name: modelNames(p, [id]), find: id, literalName: true, note: "" }))], now,
    (v) => accountAction("provider/accountcap", { id: p.id, account: user, capModels: v }, v.length ? t("The cap of {who} stops only {models}", { who, models: modelNames(p, v) }) : t("The cap of {who} stops every model", { who })),
    "Stops", "sess-menu", "left", false, ids.length > 8 ? "Search models" : "");
}

window.windowCapMenu = function (b, p, user, w, { ids, own, amount, paced, name, unit, amountText }) {
  const cap = accountCapOf(p, user), who = refShown(p, user);
  const post = (body, said) => accountAction("provider/windowcap", { id: p.id, account: user, window: w.capId, ...w.tiers && { windows: ids }, ...body }, said);
  const set = (v) => post({ cap: v },
    v === 0 && !w.ownCap ? t("{window} of {who} follows the account's cap", { window: name, who })
      : !(v % 100) ? t("{window} of {who} has no cap", { window: name, who })
      : t("{who} stops at {n}% of {window}", { who, n: v, window: name }));
  const other = () => pillNumber(b, own && own < 100 ? String(own) : "", "0.1–99.9", "acap-in", t("Cap for {window}, in percent", { window: name }), capOf, t("A cap is a share from 0.1% to 99.9%, one decimal place at most"), own, set);
  const setAmount = (v) => post({ amount: v }, t("{who} stops at {n} of {window}", { who, n: amountText(v), window: name }));
  const amountOf = (v) => { v = Number(v.replace(/[\s,]/g, "")); return v > 0 && Number.isFinite(v) ? v : null; };
  const otherAmount = () => pillNumber(b, amount ? String(amount) : "", unit, "acap-in", t("Cap for {window}, in {unit}", { window: name, unit }), amountOf, t("An amount above 0"), amount, setAmount);
  const mine = own && own < 100 ? own : 0;
  const shares = CAP_SHARES.includes(mine) || !mine ? CAP_SHARES : [...CAP_SHARES, mine].sort((a, c) => a - c);
  const opts = [
    ...w.ownCap ? [] : [{ v: 0, name: cap ? t("Account's cap · {n}%", { n: cap }) : t("Account's cap · none"), note: t("As the account's other windows"), literalName: true }],
    { v: w.ownCap ? 0 : 100, name: "No cap on this window", note: "Use this window to 100%" },
  ];
  for (const n of shares) opts.push({ v: n, name: n + "%", note: "", literalName: true });
  opts.push({ v: -1, name: "Other…", note: "A share of your own, 0.1–99.9%" });
  if (unit) opts.push({ v: -2, name: t("Amount…"), note: amount ? amountText(amount) : t("At most this much {unit}", { unit }), literalName: true });
  // beside the cap, not one of them: both can be on, and whichever comes
  // first stops the account. Only on a window whose time is known (canPace)
  if (paced || (w.tiers || [w]).some((x) => x.canPace)) opts.push({ v: -3, name: "Keep pace", note: "Stops while its use is ahead of time", ticked: paced });
  if (!w.extra) opts.push(...stopsOpt(p, user));
  openProtoMenu(b, opts, amount ? -2 : w.ownCap ? own % 100 : own, (v) => {
    if (v === STOPS) return pickStops(b, p, user);
    if (v === -1) return other();
    if (v === -2) return otherAmount();
    if (v === -3) return post({ pace: !paced }, paced ? t("{window} of {who} is no longer kept to its pace", { window: name, who }) : t("{window} of {who} is kept to its pace", { window: name, who }));
    if (v !== own || amount) set(v);
  }, t("Cap for {window}", { window: name }), "sess-menu");
};

// The menu of an account's or key's usage cap, one for all its windows.
window.accountCapMenu = function (pill, p, user, cap) {
  const who = refShown(p, user);
  const set = (v) => accountAction("provider/accountcap", { id: p.id, account: user, cap: v },
    v ? t("{who} stops at {n}% of each window", { who, n: v }) : t("{who} has no usage cap", { who }));
  // a share of the user's own, typed where the pill was
  const other = () => pillNumber(pill, cap ? String(cap) : "", "0.1–99.9", "acap-in", t("Usage cap, in percent"), capOf, t("A cap is a share from 0.1% to 99.9%, one decimal place at most"), cap, set);
  const shares = CAP_SHARES.includes(cap) || !cap ? CAP_SHARES : [...CAP_SHARES, cap].sort((a, b) => a - b);
  const opts = [{ v: 0, name: "No cap", note: "Use each window to 100%" }];
  for (const n of shares) opts.push({ v: n, name: n + "%", note: "", literalName: true });
  opts.push({ v: -1, name: "Other…", note: "A share of your own, 0.1–99.9%" });
  // Keep pace is a window's, on its meter. With no meter on the row (its
  // reading failed, or a key's with Usage switched off) a window kept to
  // its pace could not be let go: here it is turned off, for all of them
  const paced = pill.closest(".acc")?.querySelector(".aq-set:not(.aq-resets)") ? [] : Object.keys(p.accountWindowPaces?.[String(user).toLowerCase()] || {});
  if (paced.length) opts.push({ v: -3, name: "Keep pace", note: "Stops while its use is ahead of time", ticked: true });
  opts.push(...stopsOpt(p, user));
  openProtoMenu(pill, opts, cap, (v) => {
    if (v === STOPS) return pickStops(pill, p, user);
    if (v === -1) return other();
    if (v === -3) return accountAction("provider/windowcap", { id: p.id, account: user, window: paced[0], windows: paced, pace: false }, t("{who} is no longer kept to its pace", { who }));
    if (v !== cap) set(v);
  }, "Usage cap", "sess-menu");
};
