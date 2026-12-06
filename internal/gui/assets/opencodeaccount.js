// The OpenCode account whose token signs Zen's free models, as OpenCode
// signed in to it signs them: one for magpie, signed in to with
// OpenCode's own device sign-in, approved in the user's browser
// (opencode_account.go). app.js imports this when an OpenCode provider's
// editor opens, so it weighs nothing on the core.
window.openCodeAccountField = (p) => field(t("OpenCode account"), renderOpenCodeAccount(p.opencodeAccount), t("Free models are asked with this account, as OpenCode asks them."));

// the code to confirm on OpenCode's page while magpie waits, null when
// no sign-in is under way; it outlives a redraw of the editor
let openCodeWaiting = null;

function renderOpenCodeAccount(a) {
  const box = el("div", "stepplan opencode-account");
  const row = el("div", "pair");
  const side = el("div", "side");
  if (a?.signedIn && !a.ended) {
    const out = el("button", "text", t("Sign out"));
    out.onclick = async () => {
      try { providers = await api("opencode/signout", {}); renderProviders(); } catch (e) { statusErr(e); }
    };
    side.append(out);
    const who = [a.email, a.org].filter(Boolean).join(" · ");
    row.append(el("span", "state", who ? t("Signed in as {user}", { user: who }) : t("Signed in")), side);
    box.append(row);
    return box;
  }
  if (openCodeWaiting) {
    const stop = el("button", "text", t("Cancel"));
    stop.onclick = () => {
      openCodeWaiting = null;
      api("opencode/signin/cancel", {}).catch(() => {});
      renderProviders();
    };
    side.append(stop);
    row.append(el("span", "state", t("Confirm code {code} in your browser…", { code: openCodeWaiting })), side);
    box.append(row);
    return box;
  }
  if (a?.ended) box.append(el("span", "ended", t("OpenCode ended the sign-in: sign in again")));
  const go = el("button", "link", t("Sign in to OpenCode ↗"));
  go.onclick = async () => {
    go.disabled = true;
    try {
      const r = await api("opencode/signin", {});
      openCodeWaiting = r.code || "";
      api("open", { url: r.url }).catch(() => {});
      renderProviders();
      openCodeWatch(openCodeWaiting);
    } catch (e) {
      go.disabled = false;
      statusErr(e);
    }
  };
  box.append(go);
  return box;
}

// openCodeWatch waits on the sign-in, which magpie finishes once the user
// approves it in their browser
async function openCodeWatch(code) {
  while (openCodeWaiting === code) {
    await new Promise((r) => setTimeout(r, 1500));
    if (openCodeWaiting !== code) return;
    let s;
    try { s = await api("opencode/signin"); } catch (_) { continue; }
    if (s?.state === "pending") continue;
    openCodeWaiting = null;
    if (s?.state === "done") {
      try { providers = await api("providers"); } catch (_) { /* keep the last known list */ }
      status(t("Signed in to OpenCode"), "ok");
    } else if (s?.error) {
      statusErr(new Error(s.error));
    }
    renderProviders();
    return;
  }
}
