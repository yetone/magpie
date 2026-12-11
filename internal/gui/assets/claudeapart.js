// Keep accounts apart from Claude Code (#9811): the Claude provider's
// accounts all kept in magpie's own folders, and Claude Code's own sign-in
// on this computer never read or switched (provider.SetClaudeIsolated
// through provider/isolated). It takes effect at once, as Only switch
// does. app.js imports this when a Claude editor's Advanced draws
// (apartRow), so it weighs nothing on the core.
window.apartField = function (p) {
  const [l, c] = tick(t("Keep accounts apart from Claude Code"), !!p.isolated);
  c.onchange = () => accountAction("provider/isolated", { id: p.id, isolated: c.checked },
    t(c.checked ? "magpie no longer reads or switches Claude Code's own sign-in" : "magpie reads and switches Claude Code's sign-in again"));
  return field(t("Claude Code's sign-in"), l, t("magpie never reads or switches Claude Code's own sign-in: each account is signed in in magpie, and the order only says which the gateway uses first."));
};
