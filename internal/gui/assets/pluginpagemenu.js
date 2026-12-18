// A plugin's page tab in the sidebar, right-clicked (or its menu key):
// the row menu, with View in Plugins and Remove (chen on Discord: a
// plugin found or removed without looking for it on Plugins). Remove asks
// in the dialog the plugin's row on Plugins asks in, and removes it the
// same way (plugins.js pmRemove); a plugin a subscription runs on names
// it, in the words of the row's own ask. What it says is read when the
// menu opens, so it is never a stale page's. pluginpages.js imports this
// on the first right-click.
const BIN = "M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.5 9h6l.5-9";
const GO = "M9 3.5h3.5V7M12.5 3.5 7 9M11 9.5v3H3.5V5h3";

export async function open(b, page, ev, titled) {
  const at = { x: ev.clientX, y: ev.clientY }, rm = window.pmRemove;
  closeAgentMenu();
  if (!rm) return;
  const e = ((await api("plugins")).plugins || []).find((x) => x.spec === page.spec);
  if (!e || !b.isConnected) return;
  // named as its tab is (chen on Discord: "移除 @magpie-community/page-
  // fingerprint…" under a tab that says 模型指纹), in the dialog too
  const n = titled(page) || rm.askName(e);
  const moved = (e.moved || []).map((id) => SUBS.find((x) => x.agent === id)?.name || id);
  const why = moved.length
    ? t("{names} stops working until the plugin is installed again. Its accounts are kept.", { names: moved.join(t(", ")) })
    : t("Removes the plugin and what it installed; its sign-ins are kept until you sign out");
  closeAgentMenu();
  openRowMenu(b, [
    { name: t("View in Plugins"), icon: GO, run: (c) => view(e.spec, c) },
    { name: t("Remove {name}…", { name: n }), literal: true, icon: BIN, off: rm.busy.size > 0, run: () => rm.ask(e, n, why) },
  ], at);
}

// Plugins › Installed with the plugin's row in sight and lit, as Settings'
// links light theirs (the flash). The list is drawn again as the plugins
// are read, so each row drawn for it in the next 3 seconds is lit, and the
// first one scrolled to: the reader's click asked for that scroll. A
// second View in Plugins ends the first's watch and puts its light out,
// so only the plugin asked for last is lit (chen on Discord: two rows lit
// at once when going on to another plugin).
let quit = null;
function view(spec, c) {
  quit?.();
  const go = scrollOnPurpose(c, 3000), v = $("#view-plugins");
  v.querySelectorAll(".pm-row.find-lit").forEach((x) => x.classList.remove("find-lit"));
  const lit = new WeakSet();
  let seen = false;
  const light = () => {
    const r = [...v.querySelectorAll(".pm-row")].find((x) => x.dataset.spec === spec);
    if (!r || lit.has(r)) return;
    lit.add(r);
    r.classList.add("find-lit");
    r.onanimationend = (x) => { if (x.target === r) r.classList.remove("find-lit"); };
    if (seen) return;
    seen = true;
    if (go) { r.scrollIntoView({ block: "center" }); arrived(v); }
  };
  const o = new MutationObserver(light);
  o.observe(v, { childList: true, subtree: true });
  const end = setTimeout(() => o.disconnect(), 3000);
  quit = () => { o.disconnect(); clearTimeout(end); };
  jumpFrom("plugins");
  window.pluginTabTo?.("installed", true);
  show("plugins").then(light);
}
