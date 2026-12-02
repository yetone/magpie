// Settings › General › Gateway mode, magpie web's alone: Automatic, On or
// Off, and why it is on or off now (gatewaymode.go's gatewayWhy). app.js
// hides the row in the app's windows and imports this when Settings is
// drawn in a browser, so it weighs nothing on the core.

window.renderGatewayMode = function renderGatewayMode(s) {
  $("#gatewayModeSegs").replaceChildren(segs([["auto", t("Automatic")], ["on", t("On")], ["off", t("Off")]], s.gatewayMode || "auto", (v) =>
    writingPrefs(api("settings/gateway-mode", { mode: v === "auto" ? "" : v })).then((ns) => {
      prefs = ns;
      setGatewayMode(!!ns.gatewayOn);
      renderSettings();
    }).catch(settingsErr)));
  const now = s.gatewayMode ? "" : {
    flag: t("Now on: magpie web was started with --gateway"),
    container: t("Now on: magpie runs in a container"),
    "no-agents": t("Now on: no agents on this computer"),
  }[s.gatewayWhy] || t("Now off: agents found on this computer");
  $("#gatewayModeSub").textContent = [t("Only what a gateway for other computers needs: no Agents page, nor this computer's agents' settings or sessions"), now].filter(Boolean).join(" · ");
};
