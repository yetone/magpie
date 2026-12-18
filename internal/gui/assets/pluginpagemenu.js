// A plugin's page tab in the sidebar, right-clicked (or its menu key):
// the row menu, with Remove (chen on Discord: a plugin removed without
// finding it on Plugins). It asks in the dialog the plugin's row on
// Plugins asks in, and removes it the same way (plugins.js pmRemove);
// a plugin a subscription runs on names it, in the words of the row's
// own ask. What it says is read when the menu opens, so it is never a
// stale page's. pluginpages.js imports this on the first right-click.
const BIN = "M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.5 9h6l.5-9";

export async function open(b, page, ev) {
  const at = { x: ev.clientX, y: ev.clientY }, rm = window.pmRemove;
  closeAgentMenu();
  if (!rm) return;
  const e = ((await api("plugins")).plugins || []).find((x) => x.spec === page.spec);
  if (!e || !b.isConnected) return;
  const n = rm.shownName(e);
  const moved = (e.moved || []).map((id) => SUBS.find((x) => x.agent === id)?.name || id);
  const why = moved.length
    ? t("{names} stops working until the plugin is installed again. Its accounts are kept.", { names: moved.join(t(", ")) })
    : t("Removes the plugin and what it installed; its sign-ins are kept until you sign out");
  closeAgentMenu();
  openRowMenu(b, [{ name: t("Remove {name}…", { name: n }), literal: true, icon: BIN, off: rm.busy.size > 0, run: () => rm.ask(e, n, why) }], at);
}
