// Which model answered each account (蛋仔 on Discord: many ChatGPT
// accounts, some answering as a weaker model under the name asked for).
// Only the backend's word says another model answered: its openai-model
// header, or the model the reply names (gateway/served_check.go). A
// reply's speed is told beside the provider's other accounts, as a
// speed: slow and right is not another model. The account rows read the
// calls already made, and send nothing; a check asks each account picked
// once, at the thinking level picked, when the user says so. There a
// ChatGPT account whose reply names another top_p than the other accounts'
// says so in a line of its own, a hint and no verdict (#9435,
// gateway/served_top_p.go). A ChatGPT account asked alone has no others to
// be set beside (zyh6036 on X, #9435): it is told the model the backend
// said answered, or that it said none, and no speed, no top_p and no
// all-clear. It weighs nothing on the core.

// servedStats: each provider's read, and when, so a redraw asks again
// only after a minute
const servedStats = {};
const tps = (n) => t("{n} tok/s", { n: Math.round(n) });

const markOf = (a) => {
  if (a.verdict === "moved") {
    return [t("Another model"), t("The backend said {served} answered {moved} of this account's latest {n} {model} requests", { served: a.served, moved: a.moved, n: a.latest, model: a.model })];
  }
  return [a.verdict === "slower" ? t("Slower") : t("Faster"), t("{model} wrote {tps} here and {others} on the other accounts, over {n} requests. Speed alone doesn't prove another model.", { model: a.model, tps: tps(a.tps), others: tps(a.others_tps), n: a.speed_n })];
};

// servedMarks puts a word on each of list's account rows that the calls
// made say answered as another model, or far slower or faster than the
// others; the title says what it rests on
window.servedMarks = async (list, p) => {
  let got = servedStats[p.id];
  if (!got || Date.now() - got.at > 60e3) {
    try { got = servedStats[p.id] = { at: Date.now(), data: await api("served/stats", { provider: p.id }) }; } catch { return; }
  }
  const by = {};
  for (const a of got.data?.accounts || []) {
    // one account on is told by the backend's word alone
    if (!a.verdict || p.servedCheck === 1 && a.verdict !== "moved") continue;
    const k = String(a.account).toLowerCase();
    // another model is the word; a speed only where none was moved
    if (!by[k] || a.verdict === "moved" && by[k][0].verdict !== "moved") by[k] = [a];
    else if ((a.verdict === "moved") === (by[k][0].verdict === "moved")) by[k].push(a);
  }
  for (const row of list.querySelectorAll(".acc[data-account-id]")) {
    row.querySelector(".served-mark")?.remove();
    const as = by[String(row.dataset.accountId).toLowerCase()];
    const who = row.querySelector(".acc-line > .acct-who");
    if (!as || !who) continue;
    const [word] = markOf(as[0]);
    const m = el("span", "served-mark " + (as[0].verdict === "moved" ? "moved" : "speed"));
    m.append(el("span", "sdot"), el("span", "sword", word));
    m.title = as.map((a) => markOf(a)[1]).join("\n");
    who.after(m);
  }
};

const said = (x) => {
  if (!x) return t("Testing…");
  if (!x.ok) return x.wrong ? t("Wrong answer") + " · " + ledTook(x.ms) : x.error || t("No answer");
  return [x.moved ? t("Answered by {model}", { model: x.served }) : t("Right"), ledTook(x.ms),
    x.tps ? tps(x.tps) : "", x.unlike === "slower" ? t("slower than the others") : x.unlike === "faster" ? t("faster than the others") : ""].filter(Boolean).join(" · ");
};
const dot = (x) => "tdot " + (!x ? "wait" : !x.ok ? "bad" : x.moved ? "warn" : "ok");

// loneSaid is what one account's check says: whose answer the backend said
// it was, and no more. Not told is not all right, so it says that too. A
// wrong count is a fact of its own in no warning's colour: the right model
// gets one wrong too, and no other account is there to hold it against.
const loneSaid = (x) => {
  if (!x || !x.ok && !x.wrong) return said(x);
  const by = x.moved ? x.served : x.named;
  return (x.moved ? t("Another model") + " · " : "") + (by ? t("The backend said {model} answered", { model: by }) : t("The backend didn't say which model answered, so there is no telling whether it was another model."));
};
const loneDot = (x) => !x ? dot(x) : "tdot " + (x.moved ? "warn" : x.ok || x.wrong ? "" : "bad");

// levelsOf are the levels model can be asked at, those the user keeps,
// lowest first; none for a model that takes none or whose levels aren't known
const levelsOf = (p, model) => {
  const m = (p.models || []).find((m) => m.id === model);
  if (!m || m.reasonless) return [];
  return levelOrder((m.kept || !m.given && m.efforts || []).map((value) => ({ value }))).map((o) => o.value);
};

// checkServed asks model once on p's accounts that are on, three at a
// time, and lists in a menu under anchor what each was answered by, whether
// its answer was right, and how fast. Which of them, and at what thinking
// level, is picked first (噜噜噜~ on Discord: one level is said to answer as
// another model and the next not), all of them at the model's own default
// until then. One account whose model has no level leaves nothing to pick.
// A ChatGPT account asked alone (res.lone) says which model the backend
// said answered, and no more.
window.checkServed = (p, model, anchor) => {
  const user = p.account.user, some = (p.testPicks || []).filter((k) => k.note !== "Off");
  const on = some.length ? some : [{ id: user, name: accountShownOf(p, user) }];
  const levels = levelsOf(p, model);
  let who = on.map((k) => k.id), effort = "";
  const eye = () => protoMenu.box.querySelector(".pm-head").append(hideAccounts.eye(on.flatMap((k) => [k.id, k.name]), p.id));

  const pick = () => {
    openProtoMenu(anchor, [
      ...(on.length > 2 ? [{ v: "\x01", name: "All accounts", note: "", group: on.map((k) => k.id) }] : []),
      ...on.map((k) => ({ v: k.id, literalName: true, name: k.name, note: "" })),
      { v: "\x02", go: true, always: true, name: "Check", note: "" },
    ], who, (ids) => { who = ids; ids.length ? ask() : pick(); }, model, "model-account-menu served-pick", "left", false, on.length > 9 ? "Find an account" : "");
    eye();
    if (!levels.length) return;
    const { box } = protoMenu, row = el("div", "sp-level"), strip = segs([["", t("Default")], ...levels.map((l) => [l, t(l)])], effort, (v) => { effort = v; });
    strip.setAttribute("role", "group");
    strip.setAttribute("aria-label", t("Thinking"));
    row.append(el("span", "sp-word", t("Thinking")), strip);
    box.querySelector(".pm-head").after(row);
    box.placed();
  };

  const ask = async () => {
    const asked = on.filter((k) => who.includes(k.id)), one = asked.length === 1;
    const name = model + (effort ? " · " + t(effort) : "");
    openProtoMenu(anchor, [...asked.map((k) => ({ v: k.id, literalName: true, name: k.name, note: "Testing…" })), { v: "\x02", name: "Check again", note: "" }], null,
      (v) => { if (v === "\x02") on.length > 1 || levels.length ? pick() : ask(); }, one ? name : t("{model} on each account", { model: name }), "model-account-menu acct-tests served-tests");
    eye();
    const menu = protoMenu, { box } = menu, again = box.querySelector(".pm-item:last-child");
    again.classList.add("pm-go");
    again.disabled = true;
    let res;
    const show = (i, x) => {
      const note = box.querySelectorAll(".pm-item .pm-note")[i], lone = res?.lone;
      note.replaceChildren(el("span", (lone ? loneDot : dot)(x)), (lone ? loneSaid : said)(x));
      const why = lone && x.wrong ? t("Wrong answer") : x?.others_top_p ? t("The reply's top_p is {mine}, the other accounts' {others}. It may not be the same setup; a hint only.", { mine: x.top_p, others: x.others_top_p }) : "";
      if (why) note.after(el("span", "pm-why", why));
    };
    asked.forEach((_, i) => show(i, null));
    const done = (xs) => {
      asked.forEach((_, i) => show(i, xs[i]));
      again.disabled = false;
      // the answers are taller than the wait was: placed again where they
      // would run past the window's foot
      if (protoMenu === menu && box.offsetTop + box.offsetHeight > innerHeight - 8) box.placed();
    };
    try {
      res = await api("served/check", { provider: p.id, model, ...(effort && { effort }), ...(asked.length < on.length && { accounts: who }) });
    } catch (e) {
      done(asked.map(() => ({ ok: false, error: e.message })));
      return statusErr(e);
    }
    const got = res?.accounts || [];
    const xs = asked.map((k) => got.find((x) => String(x.account).toLowerCase() === String(k.id).toLowerCase()) || { ok: false, error: t("No answer") });
    done(xs);
    delete servedStats[p.id];
    if (one) {
      const [x] = xs;
      // the menu says it all; the foot only once that is shut
      if (protoMenu !== menu) status(name + ": " + (res.lone ? (x.wrong ? t("Wrong answer") + " · " : "") + loneSaid(x) : said(x)), x.moved || !x.ok && !(res.lone && x.wrong) ? "err" : "");
      return;
    }
    const n = xs.length, moved = xs.filter((x) => x.ok && x.moved).length, bad = xs.filter((x) => !x.ok).length;
    if (!moved && !bad) return status(t("{model} answered right on each of {n} accounts, and no other model answered", { model: name, n }), "ok");
    const line = [moved ? t("{model} was answered by another model on {moved} of {n} accounts", { model: name, moved, n }) : "",
      bad ? t("{model} answered wrong or not at all on {bad} of {n} accounts", { model: name, bad, n }) : ""].filter(Boolean).join(" · ");
    status(line, "err", statusShown(line, 8000));
  };

  return on.length > 1 || levels.length ? pick() : ask();
};
