// The dialog every "Get a key" goes through before a page opens (a
// preset's, a custom provider's or a plugin's keysUrl, a search API's
// keysURL, Command Code's keys page). openKeysPage in app.js imports this
// on the first click, so it weighs nothing on the core.
//
// It names the host the address itself parses to, then the whole address,
// and never the name a plugin or preset gives the page, so a plugin can't
// pass elsewhere off as its vendor's console: an IDN host shows as the
// punycode the browser will go to, and an address with a user name
// (https://vendor.com@elsewhere.net is elsewhere's) or that isn't http(s)
// opens nothing. Under the address it says the page isn't magpie's, so
// what it says is the user's to check. Cancel opens nothing; then runs on
// Open, before the browser is asked. Resolves to whether it was opened.
//
// A partner's /go link opens at once, unasked: usemagpie.ai is magpie's,
// and it sends the browser only to an address in magpie's own partner list
// (goTarget in site/worker.js), never to one the link names. It is the
// parsed address that is judged, so a look-alike host, plain http or
// another page of the site still asks.
window.keysPageOpen = async function (url, then) {
  let u;
  try { u = new URL(String(url || "").trim()); } catch { return false; }
  if (!/^https?:$/.test(u.protocol) || !u.hostname || u.username || u.password) return false;
  if (!(u.origin === "https://usemagpie.ai" && u.pathname.startsWith("/go/")) && !await ask(u)) return false;
  then?.();
  try {
    await api("open", { url: u.href });
  } catch (e) {
    statusErr(e);
    return false;
  }
  return true;
};

// ask shows the dialog for u and resolves to whether Open was pressed
function ask(u) {
  const host = el("span", "link-host", u.host);
  const what = document.createDocumentFragment();
  // the page is the vendor's, not magpie's: magpie vouches for nothing on it
  what.append(host, el("span", "link-url", u.href), el("span", "link-note", t("This page isn't magpie's. Check what it says for yourself.")));
  const asked = confirmAction(t("Open this page in your browser?"), what, t("Open"));
  // opening a page is no removal: its Open isn't red. The dialog is the
  // one holding this host, never another dialog already up
  host.closest("dialog")?.querySelector(".danger-fill")?.classList.remove("danger-fill");
  return asked;
}
