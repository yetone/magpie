// The Agents page's search (#agQ in #agHead). app.js shows the box in the
// window once the list is long (agentsBox) and imports this the first time
// it does, so it weighs nothing on the core.
//
// It finds every agent, folded and hidden ones too, whose name or id says
// each word, spaces, dots, dashes and case aside ("claudecode",
// "gemini cli"). What it finds is one list in the page's order: the ones in
// use, then those not set up, then the hidden ones, each drawn as it is in
// its fold. While it has words renderAgents draws no fold, no Show more and
// no Manage bar, and agentHandle lets no row drag or move with Alt+Arrow,
// since only some of a row's neighbours are in view. Beside the sidebar the
// box sits in the title bar, as Settings' does; else at the end of the
// page's tabs. ⌘F (Ctrl+F) reaches it through findHere.

const squash = (s) => String(s || "").toLowerCase().replace(/[\s._-]+/g, "");
const says = (a, words) => {
  const own = squash(a.name) + "|" + squash(a.id);
  return words.every((w) => own.includes(squash(w)));
};

// renderAgents: draws what was found in list with its own row, and says so
// when nothing was
self.agentsFound = (list, used, folded, agentRow) => {
  const words = agQuery.split(/\s+/).filter(Boolean);
  const hits = [...used, ...folded.filter((a) => !isHidden(a)), ...folded.filter(isHidden)].filter((a) => says(a, words));
  for (const a of hits) list.append(agentRow(a, !used.includes(a)));
  const none = $("#agNone");
  none.hidden = hits.length > 0;
  none.textContent = none.hidden ? "" : t("No agent matches “{q}”", { q: agQuery });
};

{
  const q = $("#agQ"), v = $("#view-agents"), head = $("#agHead");
  const find = () => {
    agQuery = q.value.trim();
    renderAgents();
  };
  q.oninput = find;
  // Escape empties it, then leaves it
  q.onkeydown = (e) => {
    if (e.key !== "Escape") return;
    e.preventDefault();
    e.stopPropagation();
    if (q.value) {
      q.value = "";
      find();
    } else q.blur();
  };
  // held at the top as the list scrolls: a hairline once something is under
  v.addEventListener("scroll", () => head.classList.toggle("stuck", v.scrollTop > 0), { passive: true });
  headRoom.observe(head);
  // words typed before this came in
  if (q.value.trim()) find();
}
