// A provider's embedding, rerank and audio models (heatonz on Discord, @rfiacne
// and solider1394 on X): agents don't chat with them, so they aren't among
// its Models. Each kind is listed by id with the path it is asked on, and
// for a saved provider a model id to send there. The editor draws them as
// rows of their own, each model ticked as its image models are (mediaChips,
// draft.hiddenApiModels): shown as plain pills, they read as unticked
// beside the image models, and a click did nothing (南京最清纯 on Discord).
// The add form's Fetch models (inline) lists them under its list. app.js
// imports this as either draws them (retrievalRows), so it weighs nothing
// on the core.
window.retrievalField = function (p, inline) {
  const rows = [["Embedding models", p.embedIds, "/v1/embeddings", null, "embedding"], ["Rerank models", p.rerankIds, "/v1/rerank", null, "rerank"], ["Speech to text", p.transcribeIds, "/v1/audio/transcriptions", p.audioNames, "transcription"], ["Text to speech", p.speechIds, "/v1/audio/speech", p.audioNames, "speech"]].flatMap(([l, ids, path, names, kind]) => {
    if (!ids?.length) return [];
    const how = p.id ? t("Call them on {path}, e.g. as {model}", { path, model: p.id + "/" + ids[0] }) : t("Call them on {path}", { path });
    // a model's right-click copies its id, and tests an embedding or rerank
    // one; what it makes isn't asked, as their list says it
    if (!inline && self.mediaChips) return field(t(l), mediaChips("mchips apimodels", ids, "hiddenApiModels", { ...p, marksKinds: false }, names, kind), how);
    const d = el("div", "mchips still");
    d.append(...ids.map((id) => {
      const c = el("span", "mchip");
      c.append(el("span", "", names?.[id] || id));
      if (names?.[id]) c.title = id;
      return c;
    }));
    if (!inline) return field(t(l), d, how);
    const g = el("div", "rgroup");
    g.append(el("div", "rkind", t(l)), d, el("div", "hint", how));
    return [g];
  });
  if (!inline && self.mediaChips && p.decisionModels?.length) rows.push(...decisionsField(p));
  return rows;
};

// decisionsField: an OpenAI key's Decisions models (new_niu_ma on X: its
// editor had rows for image, embedding and audio models and none for
// Decisions), gpt-6-luna and those its list marks, ticked as the others
// are (draft.hiddenApiModels), and ids added by hand (draft.decisionIds),
// ticked as they are added. The ticked ones are what /v1/decisions, System
// One and a routing group's classifier ask this key with.
function decisionsField(p) {
  const box = el("div", "stack decisions-models");
  draft.decisionIds ||= [...(p.decisionIds || [])];
  const draw = () => {
    const ids = [...new Set([...p.decisionModels, ...draft.decisionIds])];
    const chips = mediaChips("mchips apimodels", ids, "hiddenApiModels", { ...p, marksKinds: false }, null, "decision");
    const foot = el("div", "mfoot");
    const add = input("", t("add a model id…"));
    const go = el("button", "text action", t("Add model"));
    go.type = "button";
    go.disabled = true;
    const take = () => {
      const got = [...new Set(typedIds(add.value))];
      if (!got.length) return;
      draft.decisionIds = [...draft.decisionIds, ...got.filter((id) => !ids.includes(id))];
      // one added again that was unticked is ticked
      draft.hiddenApiModels = draft.hiddenApiModels.filter((id) => !got.includes(id));
      draw();
      box.querySelector(".mfoot input")?.focus();
    };
    go.onclick = take;
    add.oninput = () => { go.disabled = !add.value.trim(); };
    add.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key === "Enter") { e.preventDefault(); take(); }
      else if (e.key === "Escape") cancelEdit();
    };
    foot.append(add, go);
    box.replaceChildren(chips, foot);
  };
  draw();
  return field(t("Decisions models"), box, t("Call them on {path}, e.g. as {model}", { path: "/v1/decisions", model: p.id + "/" + p.decisionModels[0] }));
}
