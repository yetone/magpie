// A plugin's card names buttons of its own (auth.usage's actions: its
// vendor's banked resets used, its top-up page opened), which the plugin
// runs on the user's click (auth.action), never on its own. app.js
// imports this when a card has them (cardActs), so it weighs nothing on
// the core. The labels and questions are the plugin's own words, in the
// window's language when the plugin gives them in it (inLang).
window.cardActsFill = function (row, q) {
  const panel = row.classList.contains("pq-acts");
  for (const a of q.actions) {
    const b = el("button", panel ? "pq-use" : "text", inLang(a.labels, a.label));
    b.type = "button";
    b.onclick = (e) => {
      e.stopPropagation();
      if (a.confirm) cardActAsk(q, a);
      else cardActRun(q, a, b);
    };
    row.append(b);
  }
};

// cardActAsk asks the plugin's question before its action runs
function cardActAsk(q, a) {
  const ed = el("div", "editor card-act-ask");
  const head = el("div", "ehead");
  head.append(icon(q.icon || q.provider), el("b", "", inLang(a.labels, a.label)));
  ed.append(head);
  ed.append(el("p", "lib-confirm", inLang(a.confirms, a.confirm)));
  ed.append(shownEl("p", "lib-confirm card-act-who", quotaShown(q)));
  const bar = el("div", "bar");
  const go = el("button", "text primary", inLang(a.labels, a.label));
  go.onclick = (e) => {
    e.stopPropagation();
    cardActRun(q, a, go, true);
  };
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelAsk;
  bar.append(el("span", "grow"), cancel, go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  go.focus();
}

// cardActRun has the plugin run a; what came of it is said, the page it
// gives opened, and the cards read again. A press already running isn't
// sent again.
async function cardActRun(q, a, b, asked) {
  b.disabled = true;
  b.classList.add("busy");
  const who = quotaShown(q).text + " · " + inLang(a.labels, a.label);
  try {
    const out = await api("usage/plugin-action", { provider: q.provider, user: q.user || "", id: a.id });
    if (asked) closeConfirmAsk();
    status(who + ": " + (inLang(out.messages, out.message) || t("Done")), "ok");
    if (out.url) api("open", { url: out.url }).catch(() => {});
    loadQuotas();
  } catch (err) {
    // the question stays, to try again or cancel
    status(who + ": " + err.message, "err");
  } finally {
    b.disabled = false;
    b.classList.remove("busy");
  }
}
