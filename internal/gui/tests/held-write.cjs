// holdWrite: a settings write the page posts, held back until the test
// lets it go, for a hide that is to say so at the press, not once the
// write answers (chen on Discord, 12-18: the Routing panel's Hide said so
// 3s and more late, the server's answer drawn first). Routed after the
// test's own server, so this route is asked first (Playwright tries the
// newest first): let go, the request goes on to that server
// (route.fallback); failed, it is answered 500 with the error's text.
//
//   const w = await holdWrite(page, "/api/settings/savings");
//   await click(); await w.asked(); ... said while held ...
//   w.go(); or w.fail("disk full");
async function holdWrite(page, pathname) {
  let release, seen = 0, onAsk = () => {};
  const held = new Promise((ok) => (release = ok));
  await page.route((u) => u.pathname === pathname, async (r) => {
    seen++;
    onAsk();
    const err = await held;
    if (err) return r.fulfill({ status: 500, json: { error: err } });
    return r.fallback();
  });
  return {
    // the write was posted and is held
    asked: () => (seen ? Promise.resolve() : new Promise((ok) => (onAsk = ok))),
    count: () => seen,
    go: () => release(""),
    fail: (err) => release(err),
  };
}

// until: what the test's server saw comes true (a write let go reaches it
// after this route), checked every 20ms for up to 5s
async function until(ok, ms = 5000) {
  for (const end = Date.now() + ms; !ok(); ) {
    if (Date.now() > end) throw new Error("not seen in " + ms + "ms: " + ok);
    await new Promise((r) => setTimeout(r, 20));
  }
}

module.exports = { holdWrite, until };
