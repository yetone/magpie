// The tests a provider's form asks before its Save. In the Add form they
// asked nothing, as the test action took only a saved provider (star_flow_ai
// on X: a model could be tested only once the provider was saved and its
// form opened again). Now an Add form's test goes with new: the server
// makes the provider its Save would, from the preset or the provider it
// copies (that one's key standing for a key not typed), and writes nothing.
// app.js imports this at a Test's click, a model chip's right-click and
// a Detect APIs' answer; it weighs nothing on the core.

// testBody: the form as it stands (asTyped), and for one not yet saved
// (no id) what its provider is made from; an OpenAI key's Decisions
// models and URL as typed (decisionsurl.js, new_niu_ma on X)
const testBody = (p) => {
  const b = p.id ? asTyped() : { ...asTyped(), new: true, preset: draft.preset || "", name: draft.name || "", copyOf: draft.copyOf || "" };
  self.decisionsTyped?.(draft, b);
  return b;
};

// endpointTest: Test under Endpoints, a tiny request through each one, its
// result in each endpoint's slot
window.endpointTest = async (p, slots) => {
  for (const s of Object.values(slots)) { s.className = "res wait"; s.textContent = "…"; if (s.nextElementSibling?.classList.contains("copy")) s.nextElementSibling.remove(); }
  const at = draft?.decisions;
  try {
    const r = await provTest(p.id, testBody(p));
    for (const x of r.results) {
      // the Decisions API's row is keyed by its address (decisionsurl.js);
      // one changed since isn't the one tested
      const dec = x.protocol === "decisions", s = slots[dec ? "decisionsUrl" : x.protocol];
      if (!s || dec && draft?.decisions !== at) continue;
      s.nextElementSibling?.classList.contains("copy") && s.nextElementSibling.remove();
      if (x.unserved) {
        // the vendor serves this key nothing on this API (sub2api's
        // "This group does not allow /v1/messages dispatch"): no fault
        // of the key, whose models go by its other APIs
        s.className = "res";
        s.replaceChildren(el("span", "", t("Not served for this key")));
        s.title = x.error;
        continue;
      }
      s.className = "res " + (x.ok ? "ok" : "bad");
      s.replaceChildren();
      s.append(svg(x.ok ? CHECK : "M4.5 4.5l7 7M11.5 4.5l-7 7", 10, 2));
      const result = x.ok ? ledTook(x.ms) : testSaid(x);
      const said = x.account ? t("Tested {user}: {result}", { user: shownText(p, x.account), result }) : result;
      s.append(el("span", "", said));
      // a long account's name leaves the time no room in the row
      s.title = x.ok ? (x.account ? said + "\n" : "") + t("model {model}", { model: x.model }) : x.status ? tHint(x.error) : testSaid(x);
      // a failed test's words can be copied whole, to hand to an agent
      // (imwritingbugs on X)
      s.nextElementSibling?.classList.contains("copy") && s.nextElementSibling.remove();
      if (!x.ok) s.after(copyBtn(x.status ? `${x.status} · ${x.error}` : x.error, t("Error")));
    }
    // one nothing was asked at (a relay's key given no Decisions URL)
    for (const s of Object.values(slots)) if (s.classList.contains("wait")) { s.className = "res"; s.textContent = ""; }
  } catch (e) { for (const s of Object.values(slots)) { s.className = "res"; s.textContent = ""; } testErr(e); }
};

// the Add form's model results by model, kept for the draft they were
// asked for (not in it: a draft changed reads as unsaved)
const tried = new WeakMap();

// testsSaid says on the status line how ids answered a test of them all,
// results in their order: the first that didn't, with why and how many
// more, or that each did. The editor's Test models says its own so too.
window.testsSaid = (ids, results) => {
  const i = results.findIndex((x) => !x.ok), x = results[i], bad = results.filter((x) => !x.ok).length;
  // a queued model didn't answer, though it isn't a failure either
  const k = results.findIndex((x) => x.queued);
  status(x ? t("{n} of {all} models didn't answer; {model}: {error}", { n: bad, all: ids.length, model: ids[i], error: testSaid(x) })
    : k >= 0 ? ids[k] + ": " + queuedSaid(results[k])
    : t("All {n} models answered", { n: ids.length }), x ? "err" : k >= 0 ? "" : "ok");
};

// addFormTest: the Add form's Test models, its models as picked or typed
// (draft.extra), each sent a tiny request, as the editor's Test models
// does; ids, one model's right-click. draw puts the dots on the chips.
window.addFormTest = async (draw, ids) => {
  const body = testBody({});
  if (!body.chat && !body.responses && !body.anthropic && !body.gemini && !body.decide && !body.vertex) { status(t("Type the base URL first"), "warn"); return; }
  ids ||= (draft.extra || []).filter((id, i, all) => id && all.indexOf(id) === i);
  if (!ids.length) { status(t("Pick a model first."), "err"); return; }
  const d = draft, got = tried.get(d) || {};
  tried.set(d, got);
  for (const id of ids) got[id] = null;
  draw();
  try {
    const r = await provTest("", { ...body, test: ids });
    r.results.forEach((x, i) => { got[ids[i]] = x; });
    if (ids.length === 1) {
      const x = r.results[0], api = x.protocol ? apiLabel(x.protocol) : "", took = ledTook(x.ms), model = ids[0], error = testSaid(x);
      status(x.queued ? model + ": " + queuedSaid(x) : x.ok ? (api ? t("{model} answered via {api} in {took}", { model, api, took }) : t("{model} answered in {took}", { model, took }))
        : api ? t("{model} didn't answer via {api}: {error}", { model, api, error }) : t("{model} didn't answer: {error}", { model, error }), x.queued ? "" : x.ok ? "ok" : "err");
    } else testsSaid(ids, r.results);
  } catch (e) { for (const id of ids) delete got[id]; testErr(e); }
  if (draft === d) draw();
};

// addTested: a fetched model chip's dot, how its model answered, as the
// editor's chips have
window.addTested = (c, id) => {
  const got = tried.get(draft);
  if (!got || !(id in got)) return;
  const x = got[id];
  c.append(el("span", "tdot " + (!x ? "wait" : x.queued ? "queued" : x.ok ? "ok" : "bad")));
  const via = x?.protocol ? apiLabel(x.protocol) : "";
  c.title = !x ? t("Testing…") : x.queued ? queuedSaid(x) : x.ok ? (via ? t("Answered via {api} in {took}", { api: via, took: ledTook(x.ms) }) : t("Answered in {took}", { took: ledTook(x.ms) })) : (via ? via + " · " : "") + testSaid(x);
};

// addChipMenu: a fetched model chip's right-click, as the editor's: test
// that model alone, or copy its id
window.addChipMenu = (e, c, id, draw) => {
  const again = agentMenu?.anchor === c || protoMenu?.anchor === c;
  closeAgentMenu();
  closeProtoMenu();
  if (again) return;
  openRowMenu(c, [{ name: "Test this model", icon: PLAY_ICON, run: () => addFormTest(draw, [id]) },
    { name: "Copy model ID", icon: COPY_ICON, tip: id, run: () => copy(id, id, null, t("Model ID {model} copied", { model: id })) }], { x: e.clientX, y: e.clientY });
};

// detectRows: Detect APIs' results under its buttons, an API to a row:
// its URL and how it answered. Drawn once a detection is back, so it
// weighs nothing on the core (app.js' detectAPIs)
window.detectRows = (out, results) => {
  for (const x of results) {
    const e = el("div", "ep");
    e.dataset.api = x.protocol;
    const [, label, hint] = PROTOS.find(([k]) => k === x.protocol) || [x.protocol, x.protocol, ""];
    const pl = el("span", "pl", label);
    pl.title = t(hint);
    const res = el("span", "res " + (x.ok ? "ok" : "bad"));
    res.append(svg(x.ok ? CHECK : CROSS, 10, 2));
    const why = testSaid(x);
    res.append(el("span", "", x.ok ? ledTook(x.ms) : why));
    res.title = (x.model ? t("model {model}", { model: x.model }) : "") + (x.ok ? "" : "\n" + why);
    e.append(pl, el("code", "", x.base || "—"), res);
    if (!x.ok) e.append(copyBtn(why, t("Error")));
    out.append(e);
  }
};
