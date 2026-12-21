// Settings' Daily check-in row per plugin that checks in itself
// (auth.checkin, renderPluginCheckins), each in a group its provider's
// editor shows (PROV_PREFS). Imported when Settings is drawn, out of
// app.js.
// ciLines, how each account went, is checkinnow.js's
import "./checkinnow.js";
// remountProvPrefs: the provider editor's groups again, where it is open
function remountProvPrefs() {
  const m = provPrefMount;
  if (m?.slots[0].isConnected) return mountProvPrefs(m.slots, m.agent);
  homeProvPrefRows();
  provPrefMount = null;
}
window.renderPluginCheckins = function renderPluginCheckins(s) {
  const ps = s.checkinPlugins || [];
  homeProvPrefRows();
  $("#pluginCheckinList").replaceChildren(...ps.map((p) => {
    const row = el("div", "row pref");
    const who = el("div", "who");
    const sub = el("div", "sub", [t("Has the {name} plugin check each signed-in account in once a day", { name: p.name || p.id }),
      ...ciLines(p.checkins)].filter(Boolean).join(" · "));
    who.append(el("div", "name", (p.name || p.id) + " · " + t("Daily check-in")), sub);
    const segBox = el("div");
    segBox.append(segs([["off", t("Off")], ["on", t("On")]], p.on ? "on" : "off", async (v) => {
      try {
        prefs = await writingPrefs(api("settings/plugin-checkin", { provider: p.id, on: v === "on" }));
        state.settings = prefs;
        renderPluginCheckins(prefs);
      } catch (err) {
        statusErr(err);
      }
    }));
    row.append(who, segBox);
    // a group each, shown in its provider's editor (PROV_PREFS)
    const g = el("div", "list prefs ci-plugin");
    g.dataset.provider = p.id;
    g.dataset.feature = "warmups";
    g.append(row, ...checkinAtRow(s, p.on, "plugin:" + p.id), ...checkinAccountRows(s, "plugin:" + p.id), ...checkinNowRow(s, "plugin:" + p.id));
    return g;
  }));
  // the replaced groups stay gone
  if (provPrefMount) provPrefMount.own = provPrefMount.own.filter((g) => !g.classList.contains("ci-plugin"));
  remountProvPrefs();
};
