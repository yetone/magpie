// A provider's Sessions at once (gakiclin1 on X: its conversations held
// to a number, as its requests are), drawn in its editor's Concurrency
// rows after Requests per minute, and what a limit typed there wrong
// says. app.js imports this when the editor draws the rows, so it weighs
// nothing on the core; draft.maxSessions is put in the draft with the
// other limits, so a Save before this has run keeps what was saved.
window.sessionsField = function sessionsField() {
  const b = input(draft.maxSessions ?? "", t("No limit"), "number");
  b.classList.add("max-sessions");
  b.min = "0";
  b.max = "1000";
  b.step = "1";
  b.inputMode = "numeric";
  b.oninput = () => { draft.maxSessions = b.value; };
  return field(t("Sessions at once"), b, t("How many conversations each key or account serves at once; a new one past them goes to the next account, or is turned away when none has room. One ends after 30 minutes idle; a request without a session holds a place as long. 0 or empty is no limit"));
};

window.queueError = function queueError(ed, bad) {
  const [sel, msg] = {
    maxRPM: ["input.rpm", "Requests per minute: a whole number from 0 to 10000"],
    maxSessions: ["input.max-sessions", "Sessions at once: a whole number from 0 to 1000"],
    firstToken: ["input.first-token", "Slow to start: a whole number of seconds from 0 to 600"],
    queueLimit: ["input.queue-limit", "Queue size: a whole number from 0 to 10000"],
  }[bad] || ["input.queue-wait", "Queue wait: a whole number of seconds from 0 to 3600"];
  focusStill(ed.querySelector(sel));
  return editorError(t(msg), "warn");
};
