// Settings › General › Gateway mode, magpie web's alone: Automatic, Off or
// On, and why it is on or off now (gatewaymode.go's gatewayWhy). app.js
// hides the row in the app's windows and imports this when Settings is
// drawn in a browser, so it weighs nothing on the core.

window.renderGatewayMode = function renderGatewayMode(s) {
  $("#gatewayModeSegs").replaceChildren(segs([["auto", t("Automatic")], ["off", t("Off")], ["on", t("On")]], s.gatewayMode || "auto", (v) =>
    writingPrefs(api("settings/gateway-mode", { mode: v === "auto" ? "" : v })).then((ns) => {
      prefs = ns;
      setGatewayMode(!!ns.gatewayOn, ns.gatewayWhy);
      renderSettings();
    }).catch(settingsErr)));
  const now = s.gatewayMode ? "" : {
    flag: t("Now on: magpie web was started with --gateway"),
    container: t("Now on: magpie runs in a container"),
    "no-agents": t("Now on: no agents on this computer"),
  }[s.gatewayWhy] || t("Now off: agents found on this computer");
  // with no agent here the Agents page stays, to install one from
  const what = s.gatewayOn && s.gatewayWhy === "no-agents"
    ? t("Only what a gateway for other computers needs: not this computer's agents' settings or sessions")
    : t("Only what a gateway for other computers needs: no Agents page, nor this computer's agents' settings or sessions");
  $("#gatewayModeSub").textContent = [what, now].filter(Boolean).join(" · ");
};
