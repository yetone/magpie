// Plugins' updates, loaded when they're needed (plugins.js), not with the
// core.
//
// pmAuto: an installed plugin's own Automatic updates switch, the last of
// its page's facts (@ApocalypseYun on X: 插件能不能允许用户来设置是否自动
// 更新呢？). Off by default for anyone else's, on for the magpie
// community's; what the user picks is kept in plugins.json (autoUpdate)
// and the hourly look follows it (plugin.AutoUpdates). A plugin a
// subscription was moved onto still gets the version that subscription
// needs while it is off (the mover's min). A folder has no versions, and
// one pinned to a version stays at it: no switch.
(() => {
  window.pmAuto = (fact, pkg, { entryOf, refresh, isPath }) => {
    const e = entryOf(pkg);
    if (!e || isPath(e.spec) || e.pinned) return;
    const box = el("span", "v");
    fact(t("Automatic updates"), box);
    const after = async () => (await refresh(), entryOf(pkg));
    const draw = (e) => {
      const on = !!e.auto;
      const sw = libSwitch("pm-auto", on, t("Automatic updates"));
      const moved = (e.moved || []).map((id) => SUBS.find((x) => x.agent === id)?.name || id);
      sw.title = on ? t("Updates by itself within the hour") : moved.length ? t("Waits for you to update it. {names} still gets the version it needs", { names: moved.join(t(", ")) }) : t("Waits for you to update it");
      sw.onclick = async (ev) => {
        ev.stopPropagation();
        sw.disabled = true;
        try {
          await api("plugins/autoupdate", { spec: e.spec, value: on ? "off" : "on" });
          const now = await after();
          if (box.isConnected && now) draw(now);
        } catch (err) {
          sw.disabled = false;
          statusErr(err);
        }
      };
      box.replaceChildren(sw);
    };
    draw(e);
  };

  // Check for updates' answer, in the status line: how many have an
  // update, or that every one checked is up to date, and why any couldn't
  // be checked (whyText, plugins.js's)
  window.pmChecked = (plugins, whyText) => {
    const asked = plugins.filter((c) => c.status === "update" || c.status === "current" || c.status === "unknown");
    const ups = asked.filter((c) => c.status === "update" && !c.off).length;
    const unknown = asked.filter((c) => c.status === "unknown");
    if (asked.length && unknown.length === asked.length) {
      status(t("Couldn't check for updates: {error}", { error: whyText(unknown[0]) }), "err", 8000);
      return;
    }
    // with some not checked, "every plugin" isn't known to be up to
    // date: only the ones checked are (#1942)
    let msg = ups ? (ups === 1 ? t("1 plugin has an update") : t("{n} plugins have updates", { n: ups }))
      : unknown.length ? t("No updates for the plugins checked") : t("Every plugin is up to date");
    if (unknown.length) {
      msg += " · " + t("{n} couldn't be checked: {error}", { n: unknown.length, error: whyText(unknown[0]) });
      status(msg, "warn", 8000);
    } else status(msg, "ok");
  };
})();
