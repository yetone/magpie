// Each click appends its write to the open list's save queue. Wait through
// the last answer before checking the fixture's posts and the rendered list.
const saved = (page) => page.waitForFunction(() => agentModels.saving.then(() => true));

// Closing a changed list reads a fresh state and redraws the rows in the
// same turn. Some fixtures deliberately hold this read across a picker click.
const currentState = (page) => page.evaluateHandle(() => state);
const redrawn = (page, before) => page.waitForFunction((old) => state !== old, before);

// A cancelled open leaves no box both before and after the answer. Keep the
// actual opens for this group of clicks so we can check after all have ended.
async function watchOpens(page) {
  await page.evaluate(() => {
    const open = window.openAgentModels;
    window.modelOpens = [];
    window.openAgentModels = (...args) => {
      const done = open(...args);
      window.modelOpens.push(done);
      return done;
    };
  });
}
const opensDone = (page) => page.waitForFunction(async () => {
  const opens = window.modelOpens.splice(0);
  if (!opens.length) return false;
  await Promise.all(opens);
  return true;
});

module.exports = { saved, currentState, redrawn, watchOpens, opensDone };
