// A saved Codex account's ticks, under ⋯ until ticked, then on its line:
// Access token only (magpie never renews it), and Use in Pi where Pi is
// found (Pi's own ChatGPT login signed in to it, ErEbus on Discord). The
// two are never on at once. app.js imports this when it draws a Codex
// account that isn't the one in use (renderAccounts), so it weighs
// nothing on the core; at is the hidden place they go in.
window.codexTicks = function (a, l, at) {
  const put = [];
  if (!l.pi && (l.accessOnly || !l.lapsed)) {
    const [ao, cb] = tick(t("Access token only"), !!l.accessOnly);
    ao.classList.add("acc-access-only");
    ao.title = t("magpie never renews this sign-in, so another computer signed in to it stays signed in. Once its access token expires, import it again.");
    cb.onchange = () => accountAction("login/" + (cb.checked ? "access-only" : "renewed"), { agent: a.agent, user: l.user });
    put.push(ao);
  }
  if (!l.accessOnly && state.agents?.some((x) => x.id === "pi")) {
    const [pt, cb] = tick(t("Use in Pi"), !!l.pi);
    pt.classList.add("acc-pi");
    pt.title = t("Pi signs in to this account and renews it itself; Codex isn't switched to it meanwhile");
    cb.onchange = () => accountAction("login/" + (cb.checked ? "pi" : "pi-off"), { agent: a.agent, user: l.user });
    put.push(pt);
  }
  at.replaceWith(...put);
};
