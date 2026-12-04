// Settings' Warm up now rows, Codex's and Claude's. app.js imports this
// when Settings is drawn, so it weighs nothing on the core.

// renderWarmNow is Warm up now: the scheduled warm-up's request to one account at once
const warmNowSaid = {};
window.renderWarmNow = function renderWarmNow(agent, users, rowId) {
  const row = $(rowId), sub = row.querySelector(".sub"), box = row.lastElementChild;
  users = users || [];
  row.hidden = !users.length;
  const said = warmNowSaid[agent];
  sub.textContent = said ? said.text : t("Sends the warm-up's one tiny request to an account now");
  sub.classList.toggle("err", !!said?.bad);
  const b = el("button", "text warm-now-go", t(users.length > 1 ? "Warm up…" : "Warm up"));
  b.type = "button";
  b.disabled = !!said?.busy;
  b.classList.toggle("busy", !!said?.busy);
  if (users.length > 1) b.setAttribute("aria-haspopup", "menu");
  const send = async (user) => {
    const say = (o) => { warmNowSaid[agent] = o; if ($(rowId).isConnected) renderWarmNow(agent, users, rowId); };
    // "" is All accounts (CoderMaurice on X): each in use and not in a
    // window already, what each came to on the one line
    const who = user || t("All accounts");
    say({ busy: true, text: t("Warming up {who}…", { who }) });
    let rs;
    try { rs = user ? (await api("warm-now", { agent, user }), [{ user }]) : (await api("warm-all", { agent })).results; } catch (e) { rs = [{ user: who, error: e.message }]; }
    const by = (f) => rs.filter(f).map((r) => r.user).join(", "), ok = by((r) => !r.skip && !r.error), on = by((r) => r.skip == "running"), bad = rs.filter((r) => r.error);
    const text = [ok && t("Warmed up {who} {when}", { who: ok, when: syncWhen(new Date().toISOString()) }), on && t("Already in a window: {who}", { who: on }),
      ...bad.map((r) => t("Couldn't warm up {who}: {why}", { who: r.user, why: r.error }))].filter(Boolean).join(" · ") || t("No account in use to warm up");
    say({ bad: !!bad.length, text });
    status(text, bad.length ? "err" : "ok");
    if (ok) loadQuotas(); // the windows it started
  };
  b.onclick = (e) => {
    e.stopPropagation();
    if (users.length === 1) return send(users[0]);
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, [{ v: "", name: "All accounts", note: "" }, ...users.map((u) => ({ v: u, name: u, note: "", literalName: true }))], null, send, "Warm up which account", "sess-menu", "right");
  };
  box.replaceChildren(b);
};
