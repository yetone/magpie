// Test models on a provider with several ticked keys asks each model on
// every one of them (provider.TestEveryKey; RainsFlyToDead on X: it used
// the first key that serves each model, so a dead key, or one its vendor
// doesn't serve some models on, went unseen). app.js imports this once
// such a test answers; it weighs nothing on the core.
//
// keyTestsSaid takes the answers by key into got, the editor's results by
// model: a model's dot is green when a key answered it, as agents are
// served then, and its title names each key that didn't, with why. It
// gives the status line, as status() takes it: each key that answered no
// model, with why (a key refused is dead), and each that left some models
// unanswered, with which; or that every key answered every model.
window.keyTestsSaid = (p, ids, keys, got) => {
  const name = (k) => shownText(p, "", k.id, k.name);
  const answered = (x) => x.queued ? queuedSaid(x) : x.protocol ? t("Answered via {api} in {took}", { api: apiLabel(x.protocol), took: ledTook(x.ms) }) : t("Answered in {took}", { took: ledTook(x.ms) });
  ids.forEach((id, i) => {
    const xs = keys.map((k) => k.results[i]), x = xs.find((y) => y.ok) || xs[0];
    const bad = keys.filter((k) => !k.results[i].ok).map((k) => name(k) + ": " + testSaid(k.results[i]));
    got[id] = bad.length ? { ...x, byKey: [...(x.ok ? [answered(x)] : []), ...bad].join("\n") } : x;
  });
  const said = [];
  for (const k of keys) {
    const bad = ids.filter((_, i) => !k.results[i].ok);
    if (!bad.length) continue;
    const models = bad.length > 3 ? t("{names} and {n} more", { names: bad.slice(0, 3).join(", "), n: bad.length - 3 }) : bad.join(", ");
    said.push(bad.length === ids.length ? t("{key}: no model answered; {error}", { key: name(k), error: testSaid(k.results.find((x) => !x.ok)) })
      : t("{key} didn't answer {models}", { key: name(k), models }));
  }
  if (!said.length) return [t("All {n} models answered on each of {k} keys", { n: ids.length, k: keys.length }), "ok"];
  const line = said.join(" · ");
  return [line, "err", statusShown(line, 8000)];
};
