// Update all on the Agents page: every agent with a newer CLI updated in
// turn, the bar saying which one is on and how it went (cliAll,
// paintUpdateAll). app.js imports this when Update all is clicked
// (updateAllCLIs), so it weighs nothing on the core.

// how an Update all went, with each agent's versions from and to: on the
// bar (paintUpdateAll) only while cliAll is set, which only this file does
window.updatedSay = function () {
  const ok = cliAll.n - cliAll.failed.length, list = cliAll.changed.join(", ");
  if (!cliAll.failed.length) return t("{n} agents updated: {list}", { n: ok, list });
  const names = cliAll.failed.map((f) => f.name).join(", ");
  return ok ? t("{ok} of {n} agents updated: {list} · {failed} didn't: {names}", { ok, n: cliAll.n, list, failed: cliAll.failed.length, names })
    : t("{ok} of {n} agents updated · {failed} didn't: {names}", { ok, n: cliAll.n, failed: cliAll.failed.length, names });
};

window.updateAllNow = async function () {
  if (cliAll && cliAll.done < cliAll.n) return;
  const ups = updatable();
  if (!ups.length) return;
  cliAll = { n: ups.length, done: 0, now: ups[0].name, failed: [], changed: [] };
  for (const a of ups) {
    cliAll.now = a.name;
    paintUpdateAll();
    const err = await updateCLI(a, null, true);
    if (err) cliAll.failed.push({ name: a.name, msg: err });
    cliAll.done++;
  }
  paintUpdateAll();
  if (!cliAll.failed.length) status(updatedSay(), "ok");
  else status(cliAll.failed.map((f) => f.msg).join(" · "), "err", 12000);
};
