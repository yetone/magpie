// A provider editor's Decisions URL under Advanced (#5749: shin4's ask,
// IceCodeNew's reference): where an OpenAI API key's Decisions API is
// asked (provider.Decisions, POST {it}/decisions) apart from its chat
// address. Empty, the default and every provider saved before it, it is
// asked under the chat address as it always was, which is its
// placeholder. Offered to an OpenAI key's provider
// (provider.TakesDecisions) and to the OpenAI preset's Add. app.js
// imports this when it draws the editor, so it weighs nothing on the core.
// The draft holds it from here on (a Save sends it), the saved one at
// first; one never drawn is left out of the Save, which keeps it.
// typed, the Endpoints row's Decisions address follows it.
window.decisionsRow = function (draft, p, at, chat, typed) {
  draft.decisions ??= p?.decisions || "";
  const f = input(draft.decisions, chat || "https://api.openai.com/v1", "url");
  f.classList.add("decisions-url");
  f.oninput = () => { draft.decisions = f.value; typed?.(); };
  at.replaceWith(...field(t("Decisions URL"), f, t("Where this key asks OpenAI's Decisions API. Empty, it goes where chat does.")));
  // Endpoints' Decisions row, now this is here to draw it
  typed?.();
};

// Endpoints' Decisions row (renderEndpoints), its own result tested with
// the others (new_niu_ma on X). Keyed by the address it shows, the saved
// provider's decisionsUrl, which only an OpenAI API key's has; nothing
// else asks PROTOS for that key. formtests.js puts the "decisions" result
// in its slot
PROTOS.push(["decisionsUrl", "Decisions", "OpenAI Decisions — what a routing group asks as a turn begins"]);

// refreshEndpoints': where the Decisions API is asked, at the Decisions
// URL typed, else where it is saved while chat is too
window.decisionsAt = function (draft, p, src) {
  const dz = (draft.decisions ?? p?.decisions ?? "").trim();
  if (p?.decisionsUrl) src.decisionsUrl = dz ? dz.replace(/\/+$/, "") + "/decisions" : src.chat === p.chat ? p.decisionsUrl : "";
};

// formtests.js' testBody: the Decisions models added and ticked
// (retrievalrows.js), the one ticked first tested, and the Decisions URL
// typed, so Endpoints' Test asks the form as it stands
window.decisionsTyped = function (draft, body) {
  if (draft.decisionIds) Object.assign(body, { decisionIds: draft.decisionIds, hiddenApiModels: draft.hiddenApiModels });
  if (draft.decisions?.trim()) body.decisions = draft.decisions.trim();
};
