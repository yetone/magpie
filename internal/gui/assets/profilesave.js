// ＋ Save current's name field: the button opens it beside itself and then
// reads Save, which saves as Enter does; Escape or a click away closes it.
// app.js imports this when ＋ Save current is pressed, so it weighs nothing
// on the core.
window.profSave = function () {
  const open = saveField();
  if (open) {
    if (open.value.trim()) profileAction("save", open.value.trim());
    else open.focus(NO_SCROLL);
    return;
  }
  const input = el("input", "chip-input");
  input.placeholder = t("Profile name");
  input.onkeydown = (e) => {
    if (e.key === "Enter" && input.value.trim()) profileAction("save", input.value.trim());
    else if (e.key === "Escape") closeSave(input);
    e.stopPropagation();
  };
  input.onblur = () => setTimeout(() => closeSave(input), 100);
  saveCurrent.before(input);
  $(".profiles").classList.add("naming"); // for the panel's hint: :has() came in Safari 15.4 (#220)
  saveCurrent.textContent = t("Save");
  input.focus(NO_SCROLL);
};
