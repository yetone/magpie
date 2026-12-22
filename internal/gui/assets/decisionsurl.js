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
window.decisionsRow = function (draft, p, at, chat) {
  draft.decisions ??= p?.decisions || "";
  const f = input(draft.decisions, chat || "https://api.openai.com/v1", "url");
  f.classList.add("decisions-url");
  f.oninput = () => { draft.decisions = f.value; };
  at.replaceWith(...field(t("Decisions URL"), f, t("Where this key asks OpenAI's Decisions API. Empty, it goes where chat does.")));
};
