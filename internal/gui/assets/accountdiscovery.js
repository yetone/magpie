// Settings' Subscription accounts row (#1535) and Open sign-in pages in
// the browser (max2020 on Discord), drawn by app.js's renderSettings
// through modDraw the first time Settings shows them, out of the core.
window.renderDiscovery = function (s, keep) {
  const box = $("#discoveryList");
  const r = el("div", "row pref");
  const who = el("div", "who");
  who.append(el("div", "name", t("Subscription accounts")),
    el("div", "sub", s.noAccountsEnv
      ? t("Off for this run: MAGPIE_NO_ACCOUNTS is set")
      : t("Read the accounts your agents are signed in to (Claude Code, Codex, Copilot, Cursor and others: their files and the Keychain) and serve them. Off, magpie reads none of them; API-key providers work as before")));
  const val = el("div", "val");
  const on = !s.noAccountDiscovery && !s.noAccountsEnv;
  val.append(segs([["off", t("Off")], ["on", t("On")]], on ? "on" : "off", async (v) => {
    if ((v === "on") === on) return;
    // Off takes every subscription out of magpie at once, and a click that
    // didn't mean that left a user with none working and no word why
    // (#1761): it asks first, naming the subscriptions that stop
    if (v === "off" && !(await confirmAction(t("Turn off subscription accounts?"), await discoveryOffWarning(), t("Turn them off")))) {
      renderSettings();
      return;
    }
    writingPrefs(api("settings/account-discovery", { off: v === "off" }))
      .then((ns) => { prefs = state.settings = ns; renderSettings(); refreshAfterSync(); })
      .catch(settingsErr);
  }));
  r.append(who, val);
  // sign-in pages left to a browser the user picks (max2020 on Discord)
  const o = el("div", "row pref");
  o.id = "signInOpenRow";
  const ow = el("div", "who");
  ow.append(el("div", "name", t("Open sign-in pages in the browser")),
    el("div", "sub", t("Adding an account opens its sign-in page in your default browser. Off, magpie only shows the link, to copy into the browser you sign in with")));
  const ov = el("div", "val");
  ov.append(segsOO(!s.signInLinkOnly, (v) => savePrefs({ ...keep, signInLinkOnly: !v })));
  o.append(ow, ov);
  box.replaceChildren(r);
  $("#signInOpenList").replaceChildren(o);
};
