// The sheet that brings accounts in from another tool's export, and
// runImport, which sends them. app.js imports this when an import is begun
// (startImport), so it weighs nothing on the core.

const importStatus = { added: "Added", updated: "Updated with this sign-in", exists: "Already in magpie", failed: "Not added" };

window.renderLoginImport = function (sub) {
  const box = el("div", "signing import");
  const tt = el("span", "tt");
  if (signing.state === "importing") {
    box.append(el("span", "spinner"));
    const say = importSay(sub.agent);
    tt.append(el("span", "n", say.checking), el("span", "s", say.checks));
    box.append(tt);
    return box;
  }
  if (signing.state === "imported") {
    box.append(el("span", "mark", "✓"));
    tt.append(el("span", "n", t("Import finished")));
    const rs = el("span", "results");
    for (const r of signing.results || []) {
      const row = el("span", "res " + r.status);
      // a file that held no account is named, not passed over
      const who = r.user || (r.file && signing.names?.[r.file - 1]) || "";
      row.append(el("span", "u", who), el("span", "st", t(importStatus[r.status] || r.status)));
      if (r.error) { row.title = r.error; row.append(el("span", "why", r.error)); }
      rs.append(row);
    }
    tt.append(rs);
    box.append(tt);
    const done = el("button", "text", t("Done"));
    done.onclick = cancelSignIn;
    // the next batch is one click away, beside the last one's results,
    // rather than behind Done (#2131: several Antigravity exports in a row)
    const more = el("button", "text primary", t("Import more…"));
    more.onclick = () => startImport(sub.agent, signing.accessOnly);
    box.append(done, more);
    return box;
  }
  box.append(el("span", "mark", "↑"));
  const say = importSay(sub.agent);
  tt.append(el("span", "n", say.title || t("Import {name} accounts", { name: sub.name })), el("span", "s", say.intro));
  if (say.spent) {
    const spent = el("span", "s", signing.accessOnly ? say.kept : say.spent);
    tt.append(spent);
    if (say.kept) {
      const [ao, cb] = tick(t("Access token only"), !!signing.accessOnly);
      ao.classList.add("import-access-only");
      cb.onchange = () => { signing.accessOnly = cb.checked; spent.textContent = cb.checked ? say.kept : say.spent; };
      tt.append(ao);
    }
  }
  if (sub.risk) tt.append(el("span", "s", t(sub.riskNote || AGY_RISK)));
  const area = el("textarea");
  area.rows = 3;
  area.spellcheck = false;
  area.autocomplete = "off";
  area.placeholder = t("…or paste it here");
  area.value = signing.text || "";
  const file = el("input");
  file.type = "file";
  file.multiple = true;
  file.accept = ".json,.txt,application/json,text/plain";
  file.hidden = true;
  const names = el("span", "fname", signing.files.map((f) => f.name).join(", "));
  const go = el("button", "text primary", t("Import"));
  const ready = () => { go.disabled = !(signing.files.length || signing.text.trim()); };
  area.oninput = () => { signing.text = area.value; ready(); };
  file.onchange = async () => {
    const picked = [];
    for (const f of file.files) {
      if (f.size > 4 << 20) { status(t("{name} is too big to be an export", { name: f.name }), "err"); continue; }
      picked.push({ name: f.name, text: await f.text() });
    }
    signing.files = picked;
    names.textContent = picked.map((f) => f.name).join(", ");
    ready();
  };
  const pick = el("button", "link", t("Choose files…"));
  pick.onclick = () => file.click();
  const acts = el("span", "acts");
  acts.append(pick, names, file);
  tt.append(acts, area);
  if (signing.error) tt.append(el("span", "s why", signing.error));
  box.append(tt);
  go.onclick = () => runImport(sub.agent);
  ready();
  const close = el("button", "text", t("Cancel"));
  close.onclick = cancelSignIn;
  box.append(close, go);
  return box;
};

// runImport: the files and the pasted text to magpie, which checks each
// account with the vendor; the sheet then says what became of each
async function runImport(agent) {
  const files = signing.files.map((f) => f.text);
  // each file's name, to say which one held no account (a result's file)
  const names = signing.files.map((f) => f.name);
  if (signing.text.trim()) { files.push(signing.text); names.push(t("The pasted text")); }
  if (!files.length) return;
  const behind = signing.behind, accessOnly = agent === "codex" && !!signing.accessOnly;
  signing = { agent, state: "importing", names, behind, accessOnly };
  renderProviders();
  try {
    const r = await api("signin/import", accessOnly ? { agent, files, accessOnly } : { agent, files });
    if (signing?.agent !== agent) return;
    providers = r.providers;
    const added = r.results.filter((x) => x.status === "added" || x.status === "updated");
    signing = { agent, state: "imported", results: r.results, names, behind };
    delete loginUsage[agent];
    const p = providers.providers.find((x) => x.account?.agent === agent);
    if (p && added.length) {
      editing = p.id; draft = null; adding = false; presetQuery = "";
      justAdded = added[0].user;
      setTimeout(() => { justAdded = ""; }, 2000);
    }
    renderProviders();
    const failed = r.results.filter((x) => x.status === "failed").length;
    status(t("{n} added, {m} not added", { n: added.length, m: failed }), added.length || !failed ? "ok" : "err");
    state = await api("state");
    renderAgents();
  } catch (e) {
    if (signing?.agent !== agent) return;
    signing = { agent, state: "import", text: "", files: [], error: e.message, behind, accessOnly };
    renderProviders();
  }
}
