// A saved Codex account's tick, under ⋯ until ticked, then on its line:
// Access token only (magpie never renews it). app.js imports this when it
// draws a Codex account that isn't the one in use (renderAccounts), so it
// weighs nothing on the core; at is the hidden place it goes in.
window.codexTicks = function (a, l, at) {
  const [ao, cb] = tick(t("Access token only"), !!l.accessOnly);
  ao.classList.add("acc-access-only");
  ao.title = t("magpie never renews this sign-in, so another computer signed in to it stays signed in. Once its access token expires, import it again.");
  cb.onchange = () => accountAction("login/" + (cb.checked ? "access-only" : "renewed"), { agent: a.agent, user: l.user });
  at.replaceWith(ao);
};
