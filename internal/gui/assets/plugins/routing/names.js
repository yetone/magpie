// What a request was for, who answered it and how long its classifiers took,
// in the words both the Routing page and the Usage page's Requests use. Apart
// from routing/client.js, which the window reads only as a page of its own
// opens (windowparts.js): the Usage page asks for these without it.

// what a call was for when it isn't a turn of the conversation, as
// Codex names it (x-openai-subagent): its own guardian review of an
// approval, a thread's title, memories… — each on the model Codex picks
// for it, so a list of Luna calls under a Sol composer reads as it is
// (the Usage page's Requests say it too, #714).
// A web search is magpie's own, run for a model that can't search on the
// model it searches with (a DeepSeek chat showing GPT calls, #314)
function knownKind(k) { return Object.hasOwn(REQUEST_KINDS, k) ? REQUEST_KINDS[k] : null; }
function kindName(k) { return knownKind(k) ? t(knownKind(k).name) : k; }
// The catalog is generated from usage.PurposeKinds; unknown names stay literal.
function purposeOf(kind) { return !kind ? "unmarked" : knownKind(kind)?.purpose || "kind:" + kind; }
function purposeOptions(ids, selected) {
  return [...new Set([...ids, ...(selected ? [selected] : [])])].sort().map((id) => {
    const kind = id.slice(5);
    return { v: id, name: id === "unmarked" ? t("Unmarked") : kindName(kind), note: id === "unmarked"
      ? t("No purpose was recorded; this may be a conversation turn or an older record.")
      : knownKind(kind) ? "" : t("Unrecognized request purpose") };
  });
}

// ClinePass names a reply by its virtual model config
// (vmc/cw-glm-53-fallbacks, vmc/deepseek-v4p1-flash-1017-contributor-
// fallbacks): usage.ClineServing reads the model asked for in it, so a
// ClinePass reply marked swapped named another model's config and is said
// as any swap is, here and on the Usage page's Requests (leon38998 on
// Discord, 12-03); who answered is its Upstream tag
function swapWhy(tr) {
  return t("The vendor was asked for {sent}, but its reply says {served} answered: likely another model. The same model under a dated name or spelled otherwise isn't marked.", { sent: tr.model, served: tr.served });
}

function routedWhy(tr) {
  return t("{sent} is a routing group of the remote magpie, and it routed the request to {served}: the group picking one of its models, not the vendor swapping the model.", { sent: tr.model, served: tr.served });
}

// decidingMs: the ms a request waited on its group's classifier, and on
// those of the groups in it, before its first try; an answer given
// before for the same message took no asking (Classified.cached)
function decidingMs(r) {
  let ms = 0;
  for (const x of [r.rule, ...(r.nested || []).map((n) => n.rule)]) {
    const c = x?.classified;
    if (c && !c.cached && c.ms > 0) ms += c.ms;
  }
  return ms;
}

// routeOf: a request's route, for the Usage page's details, read once,
// from this window's routes (liveRoute, once the Routing page's script is
// read) or the routing history (null when neither has it): what a group's
// classifiers took, and the model its usage said it was counted against
// (counted), are kept there and not in the ledger
const routesRead = new Map();
function routeOf(id, time) {
  const r = window.liveRoute?.(id);
  if (r) return Promise.resolve(r);
  if (!routesRead.has(id)) {
    routesRead.set(id, fetch("api/gateway/route?id=" + encodeURIComponent(id) + "&day=" + encodeURIComponent(String(time).slice(0, 10)))
      .then((res) => res.ok ? res.json() : null).catch(() => null));
  }
  return routesRead.get(id);
}

// routeDeciding: how long a request waited on its groups' classifiers,
// which the Usage page's details split out of "In magpie"
function routeDeciding(id, time) {
  return routeOf(id, time).then((x) => x ? decidingMs(x) : 0);
}
