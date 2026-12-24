// Once a page's next document is asked for, by a reload, a goto or a link,
// and until it comes, WebKit sends no read the page still asks for (the next
// one after one that was cut off, one in pagehide). It logs "… due to access
// control checks." for each, and Playwright gives that as a page error, even
// when the page catches the refusal. Chromium says nothing. So a test that
// leaves its page went red now and then, in WebKit only, some 40 files one at
// a time (#9680).
//
// goingReadsAside(page) keeps those from the page's "pageerror" listeners,
// and nothing else. All three must hold:
//
//   - it is that message;
//   - it says where in the script the read was asked, as one refused before
//     it was sent does. One that was sent and refused by its answer (another
//     origin that doesn't allow the page, a sign-in's redirect) names no
//     place;
//   - the page is going: its next document was asked for, and hasn't come or
//     failed.
//
// On a page that stays, the message is a read that failed, and is told.
const refused = /due to access control checks/;

function goingReadsAside(page) {
  let next = null; // the request of the document the page is going to
  const bare = (url) => url.split("#")[0];
  page.on("request", (r) => { if (r.isNavigationRequest() && r.frame() === page.mainFrame()) next = r; });
  page.on("requestfailed", (r) => { if (r === next) next = null; });
  // the page's own pushState or #hash on its way out navigates too, but not
  // to the next document
  page.on("framenavigated", (f) => { if (next && f === page.mainFrame() && bare(f.url()) === bare(next.url())) next = null; });
  const emit = page.emit;
  page.emit = function (event, ...args) {
    if (event === "pageerror" && next && goingRead(args[0])) return false;
    return emit.call(this, event, ...args);
  };
}

// The message is split at its first ": " when Playwright makes an Error of
// it, so what the page logged is whole in the stack.
const goingRead = (e) => refused.test(e.message) && /\n\s+at /.test(e.stack || "");

module.exports = { goingReadsAside };
