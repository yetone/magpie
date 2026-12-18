// Update all on the Agents page: every agent with a newer CLI updated in
// turn, the bar saying which one is on and how it went (cliAll,
// paintUpdateAll). app.js imports this when Update all is clicked
// (updateAllCLIs), so it weighs nothing on the core.

// the bar's words while cliAll is set, which only this file does
// (paintUpdateAll): the agent being updated and a busy button while one
// runs, else how it went, every change and error in full on hover
window.updatingSay = function (say, parts, running) {
  if (running) {
    say.textContent = t("Updating {agent}… ({i} of {n})", { agent: cliAll.now, i: cliAll.done + 1, n: cliAll.n });
    const b = el("button", "ag-up ag-up-all busy");
    b.type = "button";
    b.setAttribute("aria-busy", "true");
    b.append(svg(CLI_SPIN, 11, 1.8), el("span", "", t("Updating…")));
    parts.push(b);
    return;
  }
  say.textContent = updatedSay();
  // one line, cut short when narrow: every change and error in full here
  say.title = [...cliAll.changed, ...cliAll.failed.map((f) => f.msg)].join("\n");
};

// how an Update all went, with each agent's versions from and to
function updatedSay() {
  const ok = cliAll.n - cliAll.failed.length, list = cliAll.changed.join(", ");
  if (!cliAll.failed.length) return t("{n} agents updated: {list}", { n: ok, list });
  const names = cliAll.failed.map((f) => f.name).join(", ");
  return ok ? t("{ok} of {n} agents updated: {list} · {failed} didn't: {names}", { ok, n: cliAll.n, list, failed: cliAll.failed.length, names })
    : t("{ok} of {n} agents updated · {failed} didn't: {names}", { ok, n: cliAll.n, failed: cliAll.failed.length, names });
}

window.updateAllNow = async function () {
  if (cliAll && cliAll.done < cliAll.n) return;
  const ups = updatable();
  if (!ups.length) return;
  cliAll = { n: ups.length, done: 0, now: ups[0].name, failed: [], changed: [] };
  for (const a of ups) {
    cliAll.now = a.name;
    paintUpdateAll();
    const err = await updateCLI(a, null, true);
    if (err) cliAll.failed.push({ name: a.name, msg: err, out: cliFails[a.id] });
    cliAll.done++;
  }
  paintUpdateAll();
  if (!cliAll.failed.length) status(updatedSay(), "ok");
  else {
    // what each failed one printed, behind one Details
    const outs = cliAll.failed.map((f) => f.out).filter(Boolean);
    status(cliAll.failed.map((f) => f.msg).join(" · "), "err", 12000, outs.length ? cliDetails(outs) : undefined);
  }
};
