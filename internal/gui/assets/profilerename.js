// A profile's Rename (#2721, erlinerd): the details' name becomes a field
// holding it, Enter renames through profileAction (its pending chip and
// rollback), Escape or a click away puts the name back. app.js imports
// this when Rename is pressed, so it weighs nothing on the core.
window.profRename = function (d, p) {
  const name = d.querySelector(".pd-name");
  if (!name) return;
  const input = el("input", "chip-input pd-rename-input");
  input.value = p.name;
  input.setAttribute("aria-label", t("Profile name"));
  // while it is open the field has the head, × aside: In use, Apply and
  // Rename left a narrow panel's field no room to type in
  const rest = [...d.querySelectorAll(".pd-cur, .pd-apply, .pd-rename")];
  const show = (on) => rest.forEach((b) => (b.hidden = !on));
  show(false);
  const back = () => { if (input.isConnected) { input.replaceWith(name); show(true); } };
  input.onkeydown = (e) => {
    e.stopPropagation(); // Escape is the field's, not the details'
    const to = input.value.trim();
    if (e.key === "Enter" && to && to !== p.name) { input.onblur = null; profileAction("rename", p.name, false, to); }
    else if (e.key === "Enter" || e.key === "Escape") back();
  };
  input.onblur = () => setTimeout(() => document.hasFocus() && back(), 100); // the window put away keeps it
  name.replaceWith(input);
  input.focus(NO_SCROLL);
  input.select();
};

// A name being typed stays through a fresh read of the state, the panel
// shown again or the window come back (gpt666666 on X: the panel put away
// by a click in the browser, and the name half typed was gone).
// renderProfiles asks before it draws, and calls what this gives with the
// profile open after: its Rename is drawn again with the text and caret.
window.profRenameKeep = function (chips) {
  const was = chips.querySelector(".pd-rename-input");
  const name = was?.closest(".prof-detail")?.getAttribute("aria-label");
  if (!was) return;
  return (p) => {
    const d = chips.querySelector(":scope > .prof-detail");
    if (!d || p?.name !== name) return;
    profRename(d, p);
    const input = d.querySelector(".pd-rename-input");
    input.value = was.value;
    input.setSelectionRange(was.selectionStart, was.selectionEnd);
  };
};
