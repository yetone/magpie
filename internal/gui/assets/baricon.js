// Settings › Bar icon: magpie's icon in Omarchy's bar as a widget of its
// own, offered only in the app on Omarchy. app.js imports this when
// Settings is drawn there (bootPrefs.omarchy), so it weighs nothing on the
// core; the widget's state is read once, then again after each pick.
let barIcon = null;
window.renderBarIcon = function renderBarIcon() {
  if (!barIcon) return api("omarchy/widget").then((b) => { barIcon = b; renderBarIcon(); }).catch(() => {});
  $("#barIconRow").hidden = !barIcon.available || gatewayMode; // the desktop's, not a gateway's
  if ($("#barIconRow").hidden) return;
  $("#barIconSegs").replaceChildren(segs([["off", t("Off")], ["on", t("On")]], barIcon.on ? "on" : "off", (v) =>
    api("omarchy/widget", { on: v === "on" }).then((b) => { barIcon = b; renderBarIcon(); })
      .catch((e) => { statusTErr(e); renderBarIcon(); })));
};
