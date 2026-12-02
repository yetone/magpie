// Update all on the Agents page: every agent with a newer CLI updated in
// turn, the bar saying which one is on and how it went (cliAll,
// paintUpdateAll). app.js imports this when Update all is clicked
// (updateAllCLIs), so it weighs nothing on the core.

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
