// Claude Desktop's sessions listed the same on and off magpie (#12126): the
// switch in its opened row, connected or not, and, while it is on, what
// stopped it and Undo. agentrows.js imports this before the row opens.
window.deskSessions = function (a, kv) {
  const s = a.deskSessions;
  if (!s) return;
  const out = [agSwitchLine("ag-sessions", !!s.on, t("The same list on and off magpie"), t("Going on with one sends the whole conversation to that side's vendor. Last-used Anthropic account only."), async (on) => {
    state = await api("settings/desktop-sessions", { on });
    status(on ? t("Saved — quit and reopen Claude Desktop to see it") : t("Saved"), "ok");
  })];
  const said = s.apart ? t("Nothing is kept the same while the Separate app is on.")
    : s.stopped ? t("Stopped, with nothing written: magpie can't read {path}, or doesn't know its form.", { path: s.stopped }) : "";
  if (said) {
    const l = el("div", "ag-vl ag-sessions-said" + (s.apart ? "" : " ag-warn ag-menu-cap"));
    if (!s.apart) l.append(el("span", "ag-dot"));
    l.append(el("span", "", said));
    out.push(l);
  }
  if (s.undo) {
    const l = el("div", "ag-vl ag-sessions-undo");
    const b = el("button", "ag-quiet", t("Undo"));
    b.type = "button";
    b.title = t("Takes back what magpie wrote in both lists, and turns this off. A session changed since stays as it is.");
    b.onclick = async () => {
      if (b.disabled) return;
      b.disabled = true;
      try {
        const r = await api("settings/desktop-sessions/undo", {});
        state = r.state;
        renderAgents();
        status(t("Undone: {n} sessions are as they were", { n: r.back }), "ok");
      } catch (err) {
        b.disabled = false;
        status(t(err.message), "err");
      }
    };
    l.append(b);
    out.push(l);
  }
  kv(t("Sessions"), ...out);
};
