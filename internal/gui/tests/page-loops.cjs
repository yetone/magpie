// A size watch (ResizeObserver) whose callback changes a size it watches is
// told again in the same frame, and past a depth the rest waits for the next.
// WebKit logs "ResizeObserver loop completed with undelivered notifications."
// then, and Playwright gives that as a page error; Chromium says nothing.
// Nothing is lost or drawn wrong, and it comes with the load, so any test that
// asks for no page errors went red on it now and then, in WebKit only: some
// 100 files each had a filter of their own (#9155).
//
// loopNoticeAside(page) keeps that one message from the page's "pageerror"
// listeners. A test about a page whose sizes must settle at once asks for it:
// loopNoticeCounts(page).
const notice = /^ResizeObserver loop completed with undelivered notifications/;
const counts = new WeakSet();

function loopNoticeAside(page) {
  const emit = page.emit;
  page.emit = function (event, ...args) {
    if (event === "pageerror" && !counts.has(page) && notice.test(args[0].message)) return false;
    return emit.call(this, event, ...args);
  };
}

const loopNoticeCounts = (page) => { counts.add(page); };

module.exports = { loopNoticeAside, loopNoticeCounts };
