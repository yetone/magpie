// Settings › General › Quick panel shortcut: the row's field, which listens
// for a combination once clicked, and its clear button. The recording
// itself (keyRec, and the keydown listener that takes the combination
// ahead of the window's own keys) stays in app.js. app.js imports this
// when Settings is drawn, so it weighs nothing on the core.

window.renderPanelKey = function renderPanelKey(s) {
  const k = s.panelKeys || {}, box = $("#panelKey"), sub = $("#panelKeyRow .sub"), cur = s.panelShortcut || "";
  $("#panelKeyRow").hidden = web;
  sub.hidden = k.can && !(cur && k.taken === cur);
  sub.textContent = k.can ? t("Another app already uses this shortcut") : t("Set it in your desktop's keyboard settings, to run {command}", { command: k.command });
  const b = el("button", "key-rec" + (keyRec ? " on" : ""), keyRec ? t("Type shortcut") : cur ? keyName(cur) : t("Record shortcut"));
  b.type = "button";
  b.disabled = !k.can;
  b.onclick = () => { keyRec = !keyRec; renderSettings(); };
  b.onblur = () => setTimeout(() => { if (keyRec && !box.contains(document.activeElement)) { keyRec = false; renderSettings(); } });
  const x = el("button", "key-clear", svg(CROSS, 10, 2));
  x.type = "button";
  x.setAttribute("aria-label", x.title = t("Clear"));
  x.hidden = !cur;
  x.onclick = () => { keyRec = false; prefWrite(api("settings/panel-shortcut", { shortcut: "" })); };
  box.replaceChildren(b, x);
  if (keyRec) b.focus(NO_SCROLL);
};
