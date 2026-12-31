// Remove, asked of a plugin that has options: the dialog every Remove asks
// in (confirmRemoval), with a tick box that deletes them too. They are kept
// otherwise for when the plugin is installed again (plugins.json's left), a
// key typed on its page among them, and nothing said so. plugins.js imports
// this the first time such a plugin's Remove is pressed.

// ask answers false for no, else { all }: true with the box ticked, else
// undefined, which leaves it out of what plugins/remove is sent.
export async function ask(name, why) {
  if (confirmationPending) return false;
  const yes = confirmRemoval(name, why), d = confirmationPending;
  const line = el("label", "confirm-also"), tick = el("input"), bar = d.querySelector(".bar");
  tick.type = "checkbox";
  line.append(tick, el("span", "", t("Delete its settings too, any keys in them included. Otherwise they are kept for when you install it again")));
  bar.before(line);
  // the dialog's own Tab goes round its two buttons: the box is a third stop
  const stops = [tick, ...bar.querySelectorAll("button")];
  d.addEventListener("keydown", (ev) => {
    if (ev.key !== "Tab") return;
    ev.preventDefault();
    ev.stopImmediatePropagation();
    stops[(stops.indexOf(document.activeElement) + (ev.shiftKey ? stops.length - 1 : 1)) % stops.length].focus();
  }, true);
  return await yes && { all: tick.checked || undefined };
}
