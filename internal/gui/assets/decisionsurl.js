// Where an OpenAI API key's Decisions API is asked (provider.Decisions,
// POST {it}/decisions; #5749: shin4's ask, IceCodeNew's reference), shown,
// tested and changed on one row, Endpoints' Decisions (new_niu_ma on X:
// the address and its Test were there and the field to change it at the
// foot of Advanced). Empty, the default and every provider saved before
// it, it is asked under the chat address as it always was. Offered to an
// OpenAI key's provider (provider.TakesDecisions) and to the OpenAI
// preset's Add; a custom provider has no Endpoints and has it under More
// endpoints. app.js and moreurls.js import this when they draw such an
// editor, so it weighs nothing on the core. The draft holds the address; a
// Save sends it.

const OPENAI = "https://api.openai.com/v1";

// decisionsBase: an address as OpenAI's and Responses' rows show theirs,
// without the endpoint asked under it. One pasted whole, …/v1/decisions,
// is …/v1, as provider.DecisionsBaseOf keeps it
const decisionsBase = (u) => {
  u = withScheme(u, "https").replace(/\/+$/, "");
  return (u.match(/^([a-z][\w+.-]*:\/\/[^/]+(?:\/.*?)?)\/+decisions$/i)?.[1] || u).replace(/^(https?:\/\/api\.openai\.com)$/i, "$1/v1");
};

// Endpoints' Decisions row (renderEndpoints), its own result tested with
// the others: keyed by the address cell decisionsAt puts there, which
// nothing else asks PROTOS for. formtests.js puts the "decisions" result
// in its slot
PROTOS.push(["decisionsUrl", "Decisions", "OpenAI Decisions — what a routing group asks as a turn begins"]);

// refreshEndpoints': the address the Decisions API is asked at, as the
// rows beside it show theirs until its pencil or the address is pressed.
// Then it is a field: Enter or leaving it keeps what is typed, Escape
// what was there, and emptied it goes back to the default, where chat is
// at OpenAI. A key whose chat goes to a relay asks no Decisions API until
// it is given an address.
window.decisionsAt = function (draft, p, src) {
  if (!(p ? p.takesDecisions : draft.preset === "openai" || draft.decisions)) return;
  const base = hostOf(src.chat) === "api.openai.com" ? decisionsBase(src.chat) : "";
  const cell = src.decisionsUrl = el("span", "ep-at");
  const at = () => decisionsBase(draft.decisions) || base;
  const show = () => {
    const url = el("code", at() ? "" : "unset", at() || t("Not set"));
    const pen = el("button", "key-edit");
    pen.type = "button";
    pen.title = t("Edit");
    pen.setAttribute("aria-label", t("Decisions URL"));
    pen.append(svg(PENCIL, 12, 1.4));
    pen.onclick = edit;
    // a drag over it selects it to copy, as the other rows' addresses
    url.onclick = () => { if (getSelection().isCollapsed) edit(); };
    cell.replaceChildren(url, pen);
    return pen;
  };
  const edit = () => {
    const was = draft.decisions, shown = at();
    const f = input(shown, base || OPENAI, "url");
    f.className = "decisions-url";
    f.setAttribute("aria-label", t("Decisions URL"));
    // kept as it is typed, for a Save or a Test that doesn't leave the
    // field; the default left as it was stays the default
    f.oninput = () => { draft.decisions = f.value === shown ? was : f.value; };
    let key;
    f.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key !== "Enter" && e.key !== "Escape" || e.isComposing) return;
      e.preventDefault();
      if (e.key === "Escape") { f.value = shown; draft.decisions = was; }
      key = true;
      f.blur();
    };
    f.onblur = () => {
      // another window's turn, to copy the address there: still being typed
      if (document.activeElement === f) return;
      const url = decisionsBase(f.value);
      draft.decisions = url === shown ? was : url;
      // the rows that go by it (Server certificate) read it again
      cell.dispatchEvent(new Event("input", { bubbles: true }));
      // a result for the address before isn't this one's
      if (at() !== shown) { const res = cell.nextElementSibling; res.className = "res"; res.replaceChildren(); if (res.nextElementSibling?.classList.contains("copy")) res.nextElementSibling.remove(); }
      const pen = show();
      if (key) pen.focus(NO_SCROLL);
    };
    cell.replaceChildren(f);
    f.focus(NO_SCROLL);
    f.select();
  };
  show();
};

// a custom provider's, among its other addresses under More endpoints
// (moreurls.js)
window.decisionsRow = function (draft) {
  const f = input(draft.decisions, draft.chat || OPENAI, "url");
  f.classList.add("decisions-url");
  f.oninput = () => { draft.decisions = f.value; };
  f.onchange = () => { f.value = decisionsBase(f.value); f.dispatchEvent(new Event("input", { bubbles: true })); };
  return field(t("Decisions URL"), f, t("Where this key asks OpenAI's Decisions API. Empty, it goes where chat does."));
};

// formtests.js' testBody: the Decisions models added and ticked
// (retrievalrows.js), the one ticked first tested, and the Decisions URL
// typed, "" for one emptied, so Endpoints' Test asks the form as it stands
window.decisionsTyped = function (draft, body) {
  if (draft.decisionIds) Object.assign(body, { decisionIds: draft.decisionIds, hiddenApiModels: draft.hiddenApiModels });
  if (draft.decisions != null) body.decisions = draft.decisions.trim();
};
