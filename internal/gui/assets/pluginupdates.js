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
// one pinned to a version stays at it: no switch. Then its Last checked
// (pmLooked below).
(() => {
  window.pmAuto = (fact, pkg, o) => {
    autoSwitch(fact, pkg, o);
    if (o.check) pmLooked(fact, pkg, o);
  };
  const autoSwitch = (fact, pkg, { entryOf, refresh, isPath }) => {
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

  // pmLooked: an installed plugin's Last checked, among its page's facts:
  // when npm or its repository was last asked for its newest version, by
  // the hourly look or a Check, and a Check of its own (an X user: a
  // plugin from GitHub showed no way to update it, nor when it was last
  // checked). A look that got no answer says Couldn't check, why on its
  // hover: not reached is not up to date. A folder has no versions. busy:
  // Check for updates or an install running (plugins.js).
  let checking = "";
  const pmLooked = (fact, pkg, { entryOf, isPath, check, busy, whyText }) => {
    const e0 = entryOf(pkg);
    if (!e0 || isPath(e0.spec)) return;
    const box = el("span", "v pm-looked");
    fact(t("Last checked"), box);
    const when = (at) => {
      const d = new Date(at);
      const today = d.toDateString() === new Date().toDateString();
      return d.toLocaleString(intlLang(), today ? { hour: "2-digit", minute: "2-digit" } : { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
    };
    const draw = () => {
      const e = entryOf(pkg) || e0;
      const lk = e.looked || {};
      const at = lk.at ? new Date(lk.at) : null, failed = lk.failed ? new Date(lk.failed) : null;
      // a look that answered clears the failure before it (plugin.Look)
      const bad = !!failed;
      const parts = [el("span", "when", bad ? when(lk.failed) : at ? when(lk.at) : "—")];
      if (bad) {
        const c = el("span", "pm-chip warn");
        c.append(el("span", "dot"), el("span", "", t("Couldn't check")));
        c.title = whyText({ spec: e.spec, why: lk.why, error: lk.error, limited: lk.limited }) + (at ? "\n" + t("Last checked {time}", { time: when(lk.at) }) : "");
        parts.push(c);
      }
      const now = checking === e.spec;
      const b = el("button", "text pm-recheck" + (now ? " busy" : ""));
      if (now) b.append(el("span", "spin"));
      b.append(el("span", "", now ? t("Checking…") : t("Check")));
      b.disabled = !!(checking || busy());
      b.onclick = async (ev) => {
        ev.stopPropagation();
        checking = e.spec;
        draw();
        try { await check(e.spec); } finally { checking = ""; }
        if (box.isConnected) draw();
      };
      parts.push(b);
      box.replaceChildren(...parts);
    };
    draw();
    return draw;
  };

  // one plugin's Check, in the status line: its update, that it is up to
  // date, or why it couldn't be checked
  const checkedOne = (c, nm, whyText) => {
    if (!c) return;
    if (c.status === "unknown") status(t("Couldn't check for updates: {error}", { error: whyText(c) }), "err", 8000);
    else if (c.status === "update" && c.head) status(t("{have} installed, {repo} is at {head}", { have: c.commit, repo: c.spec, head: c.head }), "ok");
    else if (c.status === "update") status(t("v{have} installed, v{v} on npm", { have: c.version, v: c.latest }), "ok");
    else if (c.status === "current") status(t("{name} is up to date", { name: nm }), "ok");
  };

  // Check for updates' answer, in the status line: how many have an
  // update, or that every one checked is up to date, and why any couldn't
  // be checked (whyText, plugins.js's). one: the name of the one plugin
  // its own Check asked for.
  window.pmChecked = (plugins, whyText, one) => {
    if (one) return checkedOne(plugins[0], one, whyText);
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
