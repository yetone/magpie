// A model tested on one account, or on every account at once, with an
// answer for each (CNYellowMaster on X: an Antigravity account can be
// refused while its allowance still reads fine). Each test is one small
// request, sent only on the user's click, three accounts at a time. The
// provider's model chips and an account's own chips (acctmodels.js) load
// this on their right-click; it weighs nothing on the core.

// acctTests: the answers by provider, account (or key) and model; null
// while one is asked
const acctTests = window.acctTests = window.acctTests || {};
const POOL = 3;

const said = (x) => !x ? t("Testing…") : x.queued ? queuedSaid(x)
  : x.ok ? (x.protocol ? t("Answered via {api} in {took}", { api: apiLabel(x.protocol), took: ledTook(x.ms) }) : t("Answered in {took}", { took: ledTook(x.ms) }))
  : (x.protocol ? apiLabel(x.protocol) + " · " : "") + testSaid(x);
const dot = (x) => "tdot " + (!x ? "wait" : x.queued ? "queued" : x.ok ? "ok" : "bad");
const kept = (p, ref) => (acctTests[p.id] = acctTests[p.id] || {})[ref] = acctTests[p.id][ref] || {};
const ask = async (p, id, ref) => (await provTest(p.id, { ...(editing === p.id ? asTyped() : {}), test: [id], account: ref })).results[0];

// acctChipDot: how id answered on ref, on its chip in ref's own picker
window.acctChipDot = (c, p, ref, id) => {
  const got = acctTests[p.id]?.[ref];
  if (!got || !(id in got)) return;
  c.append(el("span", dot(got[id])));
  c.title = (c.title && id + "\n") + said(got[id]);
};

// testOnAccount asks id on ref alone, and says how it answered
window.testOnAccount = async (p, id, ref, name, redraw) => {
  const got = kept(p, ref);
  got[id] = null;
  redraw();
  try {
    const x = got[id] = await ask(p, id, ref), model = id, took = ledTook(x.ms), error = testSaid(x);
    status((x.queued ? model + ": " + queuedSaid(x) : x.ok ? t("{model} answered in {took}", { model, took }) : t("{model} didn't answer: {error}", { model, error })) + " · " + name, x.queued ? "" : x.ok ? "ok" : "err");
  } catch (e) { delete got[id]; testErr(e); }
  redraw();
};

// testEveryAccount asks id on each of p's accounts (p.testPicks), and
// lists each one's answer in a menu under anchor as it comes; a pick there
// asks that one again. The model's chip then gets every account's answer
// in its title, and each account's own chip its own.
window.testEveryAccount = async (p, id, anchor, redraw) => {
  const picks = p.testPicks || [], name = (k) => shownText(p, "", k.id, k.name);
  const all = modelTests[p.id] = modelTests[p.id] || {};
  for (const k of picks) kept(p, k.id)[id] = null;
  all[id] = null;
  // drawn again once every account has answered: a redraw takes the
  // chip the menu stands under out of the page
  openProtoMenu(anchor, picks.map((k) => ({ v: k.id, literalName: true, name: k.name, note: "Testing…" })), null,
    (v) => testOnAccount(p, id, v, name(picks.find((k) => k.id === v)), redraw), t("{model} on each account", { model: id }), "model-account-menu acct-tests");
  protoMenu.box.querySelector(".pm-head").append(hideAccounts.eye(picks.flatMap((k) => [k.id, k.name]), p.id));
  const menu = protoMenu;
  const show = (i, x) => {
    if (protoMenu !== menu) return;
    const note = menu.box.querySelectorAll(".pm-item .pm-note")[i];
    note?.replaceChildren(el("span", dot(x)), (picks[i].note ? t(picks[i].note) + " · " : "") + said(x));
    // an answer is taller than the wait was: placed again where the menu
    // would run past the window's foot
    const { box } = menu;
    if (box.offsetTop + box.offsetHeight > innerHeight - 8) box.placed();
  };
  picks.forEach((_, i) => show(i, null));
  const got = new Array(picks.length);
  let next = 0, stopped = null;
  const one = async () => {
    while (next < picks.length && !stopped) {
      const i = next++;
      try { got[i] = await ask(p, id, picks[i].id); }
      catch (e) { if (e.stopped) { stopped = e; break; } got[i] = { ok: false, error: e.message }; }
      kept(p, picks[i].id)[id] = got[i];
      show(i, got[i]);
    }
  };
  await Promise.all(Array.from({ length: Math.min(POOL, picks.length) }, one));
  if (stopped) {
    for (const [i, k] of picks.entries()) if (!got[i]) delete kept(p, k.id)[id];
    delete all[id];
    redraw();
    return testErr(stopped);
  }
  const bad = picks.map((k, i) => [k, got[i]]).filter(([, x]) => !x.ok);
  const x = got.find((y) => y.ok) || got[0];
  all[id] = { ...x, byKey: picks.map((k, i) => name(k) + ": " + said(got[i])).join("\n") };
  redraw();
  if (!bad.length) return status(t("{model} answered on each of {n} accounts", { model: id, n: picks.length }), "ok");
  const line = [t("{model} answered on {ok} of {n} accounts", { model: id, ok: picks.length - bad.length, n: picks.length }), ...bad.map(([k, y]) => name(k) + ": " + said(y))].join(" · ");
  status(line, "err", statusShown(line, 8000));
};
