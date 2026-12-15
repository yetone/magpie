// The notices under Codex's accounts after a switch: its background
// app-server (codexDaemon) or the Codex app (codexApp) still signed in as
// the account before. app.js imports this when the providers state says
// so, so the core doesn't carry them.

// renderCodexDaemon: Codex's background app-server, on the account before a
// switch (user); a restart ends its sessions, so only on a press
const renderCodexDaemon = (user) => {
  const box = codexNote("", t("Codex's background service is still signed in as {user}", { user: agentShown("codex", user) }),
    t("Restart it to use the new account. Running Codex sessions will be interrupted."));
  const later = el("button", "text", t("Later"));
  later.onclick = () => accountAction("codex/daemon/dismiss", {});
  const go = el("button", "text primary", t("Restart"));
  go.title = "codex app-server daemon restart";
  go.onclick = () => { go.classList.add("busy"); accountAction("codex/daemon/restart", {}, t("Codex's background service restarted")); };
  box.append(later, go);
  return box;
};

// renderCodexApp: the Codex app, on the account before a switch (user) till
// its app-server restarts; Restart does it now, asked first (nb5p_hQ on X)
const renderCodexApp = (user) => {
  const box = codexNote("", t("The Codex app is still signed in as {user}", { user: agentShown("codex", user) }),
    t("It shows that account's usage limits until it is quit and opened again. Quit it and open it again to use the new account."));
  const ok = el("button", "text", t("Got it"));
  ok.onclick = () => accountAction("codex/daemon/dismiss-app", {});
  const go = el("button", "text primary", t("Restart"));
  go.onclick = async () => {
    if (!(await confirmRestart(t("The Codex app"), t("Its app-server restarts and signs in to the new account; its window stays. A running turn stops.")))) return;
    go.classList.add("busy");
    accountAction("codex/daemon/restart-app", {}, t("Codex app-server restarted"), true, tNotice);
  };
  box.append(ok, go);
  return box;
};

window.codexSwitched = (pv) => [pv.codexDaemon && renderCodexDaemon(pv.codexDaemon), pv.codexApp && renderCodexApp(pv.codexApp)].filter(Boolean);
