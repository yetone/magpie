// Settings › Network's proxy rows for plugin downloads, updates and sync, below
// the vendors' proxy. app.js imports this when Settings is drawn, so it
// weighs nothing on the core.

// plugin downloads' proxy (JonahFu on X); plugins' vendor requests follow the one above
const pluginProxyState = { custom: false }, updateProxyState = { custom: false }, syncProxyState = { custom: false };
window.renderPluginProxy = function renderPluginProxy(s, keep) {
  for (const [key, state, sub] of [
    ["pluginProxy", pluginProxyState, (p) => [t("Plugins, npm and GitHub go through the proxy above"), t("Plugins, npm and GitHub go direct"), t("Plugins, npm and GitHub go through {proxy}", p)]],
    ["updateProxy", updateProxyState, (p) => [t("Updates go through the proxy above"), t("Updates go direct"), t("Updates go through {proxy}", p)]], // moonlityu on X
    ["syncProxy", syncProxyState, (p) => [t("Sync goes through the proxy above"), t("Sync goes direct"), t("Sync goes through {proxy}", p)]], // yue_chen_0218 on X
  ]) {
    const v = (s[key] || "").trim();
    const cur = !v ? "auto" : v === "direct" ? "off" : v.startsWith("@") ? "saved" : "custom";
    // each mode's own line, pointed at: Custom's with the address last
    // set, if there is one, Saved's with the proxy it picks
    const c = cur === "custom" ? v : (s[key + "Custom"] || "").trim(), w = (proxy) => sub({ proxy });
    const said = { auto: w()[0], off: w()[1], custom: c && w(proxyDisplay(c))[2], saved: w(savedProxyName(cur === "saved" ? v : firstSavedRef()))[2] };
    $("#" + key + "Sub").textContent = said[cur];
    proxyRow(s, keep, {
      key, box: $("#" + key + "Segs"), cur, state, said,
      modes: withSavedMode([["auto", t("Same as above")], ["off", t("Direct")], ["custom", t("Custom")]], cur === "saved"),
      again: () => renderPluginProxy(s, keep),
    });
  }
};
