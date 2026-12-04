// Settings › General › Open at login's line for a launch agent switched off
// in System Settings. app.js imports this when Settings is drawn, so it
// weighs nothing on the core.

// renderLoginAllow: Open at login switched off in System Settings, its
// launch agent still there (#2120, Anoninz). On stays picked, as the record
// is, and writing it again doesn't undo the user's switch, so the row says
// it won't open and opens Login Items, where it is allowed again. Coming
// back to the window reads the settings again (load), so the line goes once
// it is allowed there.
const loginItemsURL = "x-apple.systempreferences:com.apple.LoginItems-Settings.extension";
window.renderLoginAllow = function renderLoginAllow(s) {
  const who = $("#loginRow .who");
  let sub = who.querySelector(".login-allow");
  if (!s.loginAllow) { sub?.remove(); return; }
  if (!sub) {
    sub = document.createElement("div");
    sub.className = "sub wraps login-allow";
    who.append(sub);
  }
  // the row is hidden on a page served to another computer (web), which
  // has no System Settings to open
  const open = document.createElement("button");
  open.type = "button";
  open.className = "login-allow-open";
  open.textContent = t("Open Login Items");
  open.onclick = () => api("open", { url: loginItemsURL }).catch(statusTErr);
  sub.replaceChildren(t("Switched off in System Settings’ Login Items, so magpie won’t open at login"), " ", open);
};
