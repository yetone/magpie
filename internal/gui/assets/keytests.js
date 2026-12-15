// Test models on a provider with several ticked keys asks each model on
// every one of them (provider.TestEveryKey; RainsFlyToDead on X: it used
// the first key that serves each model, so a dead key, or one its vendor
// doesn't serve some models on, went unseen). app.js imports this once
// such a test answers; it weighs nothing on the core.
//
// keyTestsSaid takes the answers by key into got, the editor's results by
// model: a model's dot is green when a key answered it, as agents are
// served then, and its title names each key that didn't, with why. It
// says on the status line each key that answered no
// model, with why (a key refused is dead), and each that left some models
// unanswered, with which; or that every key answered every model.
// refusedBy keeps the keys turned away from the model (Result.Refused:
// the key may not use it, not a rate limit, an outage or a timeout) for
// keyFit.
window.keyTestsSaid = (p, ids, keys, got) => {
  const name = (k) => shownText(p, "", k.id, k.name);
  const answered = (x) => x.queued ? queuedSaid(x) : x.protocol ? t("Answered via {api} in {took}", { api: apiLabel(x.protocol), took: ledTook(x.ms) }) : t("Answered in {took}", { took: ledTook(x.ms) });
  ids.forEach((id, i) => {
    const xs = keys.map((k) => k.results[i]), x = xs.find((y) => y.ok) || xs[0];
    const bad = keys.filter((k) => !k.results[i].ok).map((k) => name(k) + ": " + testSaid(k.results[i]));
    const refusedBy = keys.filter((k) => k.results[i].refused).map((k) => k.id);
    got[id] = bad.length ? { ...x, byKey: [...(x.ok ? [answered(x)] : []), ...bad].join("\n"), refusedBy } : x;
  });
  const said = [];
  for (const k of keys) {
    const bad = ids.filter((_, i) => !k.results[i].ok);
    if (!bad.length) continue;
    const models = bad.length > 3 ? t("{names} and {n} more", { names: bad.slice(0, 3).join(", "), n: bad.length - 3 }) : bad.join(", ");
    said.push(bad.length === ids.length ? t("{key}: no model answered; {error}", { key: name(k), error: testSaid(k.results.find((x) => !x.ok)) })
      : t("{key} didn't answer {models}", { key: name(k), models }));
  }
  if (!said.length) return status(t("All {n} models answered on each of {k} keys", { n: ids.length, k: keys.length }), "ok");
  const line = said.join(" · ");
  status(line, "err", statusShown(line, 8000));
};

// keyFits: each key of p a test of every key turned away from some of the
// models its own list serves (all of them, with none), and the list it
// keeps without them; none where that would leave it no model.
const keyFits = (p) => {
  const got = modelTests[p.id] || {}, out = [];
  for (const k of p.keyList || []) {
    const no = Object.keys(got).filter((id) => got[id]?.refusedBy?.includes(k.id));
    if (!no.length) continue;
    const own = accountModelsOf(p, k.id), was = own.length ? own : acctOffered(p);
    const keep = was.filter((id) => !no.includes(id)), drop = was.filter((id) => no.includes(id));
    if (keep.length && drop.length) out.push({ k, keep, drop });
  }
  return out;
};
const fitSaid = ({ k, drop }, all) => t("{who} no longer serves {models}", { who: keyShown(k), models: all || drop.length <= 3 ? drop.join(", ") : t("{names} and {n} more", { names: drop.slice(0, 3).join(", "), n: drop.length - 3 }) });
// keyFit draws, after the editor's Working only (at), the action that
// sets each key's own models from the test (RainsFlyToDead on X: keys of
// one provider may differ in the models they may use): a key keeps those
// it wasn't turned away from, its own list narrowed, never widened. It
// is the key's model list as its pill sets it, so the pill undoes it.
window.keyFit = (p, at) => {
  const fits = keyFits(p);
  let b = at.parentNode?.querySelector(".key-fit");
  if (!fits.length) return b?.remove();
  if (!b) {
    b = el("button", "text action key-fit", t("Keys: working only"));
    at.after(b);
  }
  b.title = fits.map((f) => fitSaid(f, true)).join("\n");
  b.onclick = async () => {
    b.classList.add("busy");
    const offered = acctOffered(p), last = fits.at(-1);
    try {
      for (const f of fits.slice(0, -1)) await api("provider/accountmodels", { id: p.id, account: f.k.id, allow: f.keep, offered });
    } catch (e) { b.classList.remove("busy"); statusErr(e); return loadProviders(); }
    await accountAction("provider/accountmodels", { id: p.id, account: last.k.id, allow: last.keep, offered }, fits.map((f) => fitSaid(f)).join(" · "));
  };
};
