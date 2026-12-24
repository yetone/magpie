// A page error with no listener said nothing: a test that forgot its
// page.on("pageerror", …) stayed green while the page it drew threw (62 files
// of 2,513 had none, on 2026-12-24). unheardFails(page) throws such an error
// from the test's own process, where Node's runner fails the running test with
// it. A test that listens, on the page or for its context's "weberror", judges
// its errors itself, as before.
//
// opening() says the page is still the blank one every page opens as, which
// the test hasn't been given. Chromium runs a context's init scripts there
// too, and localStorage refuses them: that is no page of the test's.
function unheardFails(page, opening = () => false) {
  const raise = (e) => setImmediate(() => { throw e; });
  const emit = page.emit;
  page.emit = function (event, ...args) {
    const heard = emit.call(this, event, ...args);
    if (event === "pageerror" && !heard && !opening() && !page.context().listenerCount("weberror")) raise(args[0]);
    return heard;
  };
}

module.exports = { unheardFails };
