// A page that goes on to its local service, in the desktop window: a
// service whose frame-ancestors keeps this window out (`*` doesn't
// take wails://) leaves the frame blank, with nothing the window can
// see, so the server reads the service's headers (pageframed.go) and
// the page says why instead (maohy915 on X: 窗口预热 was empty on a
// Mac). A browser's page reaches its service through the server, and
// isn't asked about. pluginpages.js imports this once such a page says
// hello, so it weighs nothing on the core.
window.framedCheck = async function (p, titled, broke) {
  const f = p.frame;
  let r;
  try { r = await api("plugin-pages/framed", { spec: p.entry.spec }); } catch { return; }
  if (!r?.refused || p.frame !== f || !f?.isConnected) return;
  const why = t("{name}'s page can't be shown in magpie's window: its local service allows only other windows to frame it ({policy}). Update the plugin; if it is up to date, tell its author.", { name: titled(p.entry), policy: r.refused });
  console.error(`[magpie] ${p.entry.name}: page ${p.entry.key}: ${why}`);
  broke(p.entry.key, why);
};
