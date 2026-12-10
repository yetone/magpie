// Add another Claude Code (FremontDango on Discord: several Claude Code
// instances from magpie): a config folder of its own, ~/.claude-<name>,
// made empty, so nothing of ~/.claude's sign-in or settings goes with it,
// and listed as its own row (claude#<name>), whose menu starts it: Open in
// terminal, Copy launch command (agentLine). Made while Claude Code is on
// magpie, it is connected too (POST /api/agents/claude-folder). Imported
// from the claude row's menu, out of app.js.

// claudeFolderName is a name the server takes as it is: what its row is
// called back (claudeDirName), up to 32 characters
const claudeFolderName = (v) => /^[a-z0-9](?:[a-z0-9_-]{0,30}[a-z0-9])?$/.test(v);

window.askClaudeFolder = function askClaudeFolder() {
  const ed = el("div", "editor claude-folder-ask");
  const head = el("div", "ehead");
  head.append(icon("claudecode-color"), el("b", "", t("Add another Claude Code")));
  const name = input("", "work");
  name.maxLength = 32;
  const wrap = el("div", "claude-folder-name");
  wrap.append(el("span", "", "~/.claude-"), name);
  const err = el("p", "editor-error");
  err.setAttribute("role", "alert");
  const bar = el("div", "bar");
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelAsk;
  const go = el("button", "text primary", t("Add"));
  const typed = () => name.value.trim().toLowerCase();
  const check = () => { go.disabled = !claudeFolderName(typed()); err.textContent = ""; };
  name.oninput = check;
  name.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter" && !go.disabled) go.click(); };
  go.onclick = async (e) => {
    e.stopPropagation();
    if (go.disabled) return;
    go.disabled = true;
    go.classList.add("busy");
    try {
      state = await api("agents/claude-folder", { name: typed() });
      closeConfirmAsk();
      // a row with nothing set yet is under the fold: it opens to show it
      if (arrangeAgents().folded.some((a) => a.id === state.added && !hiddenIds().includes(a.id))) showAllAgents = true;
      renderAgents();
      const a = state.agents.find((x) => x.id === state.added);
      if (a) saidOk(t("Added {name}", { name: a.name }));
    } catch (x) {
      err.textContent = t(x.message);
      go.classList.remove("busy");
      go.disabled = false;
    }
  };
  bar.append(el("span", "grow"), cancel, go);
  ed.append(head, el("p", "lib-confirm", t("Its own folder: it signs in and keeps its settings apart from ~/.claude")), ...field(t("Name"), wrap), err, bar);
  check();
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  name.focus(NO_SCROLL);
};
