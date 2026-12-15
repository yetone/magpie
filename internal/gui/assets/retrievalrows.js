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
  return [["Embedding models", p.embedIds, "/v1/embeddings", null, "embedding"], ["Rerank models", p.rerankIds, "/v1/rerank", null, "rerank"], ["Speech to text", p.transcribeIds, "/v1/audio/transcriptions", p.audioNames, "transcription"], ["Text to speech", p.speechIds, "/v1/audio/speech", p.audioNames, "speech"]].flatMap(([l, ids, path, names, kind]) => {
    if (!ids?.length) return [];
    const how = p.id ? t("Call them on {path}, e.g. as {model}", { path, model: p.id + "/" + ids[0] }) : t("Call them on {path}", { path });
    // a model's right-click copies its id, and tests an embedding or rerank
    // one; what it makes isn't asked, as their list says it
    if (!inline && self.mediaChips) return field(t(l), mediaChips("mchips apimodels", ids, "hiddenApiModels", { ...p, marksKinds: false }, names, kind), how);
    const d = el("div", "mchips still");
    d.append(...ids.map((id) => {
      const c = el("span", "mchip", names?.[id] || id);
      if (names?.[id]) c.title = id;
      return c;
    }));
    if (!inline) return field(t(l), d, how);
    const g = el("div", "rgroup");
    g.append(el("div", "rkind", t(l)), d, el("div", "hint", how));
    return [g];
  });
};
