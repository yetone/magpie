// A provider editor's WebSocket row under Advanced › Connection (#5781,
// #9074, #10767): picks between Default (showing the provider's effective
// default: Auto for OpenAI's API and built-in ChatGPT/Codex, Off for relays),
// Auto, Every turn (on), and Off. When the host is currently in an auto HTTP
// fallback window (p.socketFallback), shows the reason and next retry time
// under the picker. app.js imports this when it draws the editor, so it
// weighs nothing on the core; show is handed the row's showSocket.
// Vertex's and Mistral's Responses APIs have no socket (provider.TakesSocket),
// so their editors have no row and save none, saved or picked from the
// preset (pr): it returns socketable narrowed so, for app.js's save.
window.socketRow = function ({ p, pr, draft, at, socketable: can = () => !!p?.takesSocket, addressOf = () => "", show = () => {} }) {
  const MODES = ["", "auto", "on", "off"];
  const socketable = () => !["google-vertex", "mistral"].includes(p?.preset || pr?.id) && can();
  const def = () => {
    if ((p?.preset || pr?.id) === "remote-magpie") return false;
    if (p?.account) return p.socketDefault ?? !!p.takesSocket;
    return /^\s*https:\/\/api\.openai\.com(?:[:/?#]|\s*$)/i.test(addressOf("responses"));
  };
  const cur = () => MODES.includes(draft.socket) ? draft.socket : "";
  const labelOf = (v) => v === "auto" ? t("Auto") : v === "on" ? t("Every turn") : v === "off" ? t("Off") : t("Default ({mode})", { mode: t(def() ? "Auto" : "Off") });
  const pick = el("button", "sess-pick socket-pick");
  pick.type = "button";
  menuOpener(pick);
  pick.setAttribute("aria-label", t("WebSocket"));
  const fbEl = el("div", "socket-fallback");
  fbEl.hidden = true;
  const paint = () => {
    const v = cur(), d = def();
    pick.dataset.value = v;
    pick.classList.toggle("set", !!v);
    pick.replaceChildren(el("span", "", labelOf(v)), svg(CHEV, 11, 1.6));
    const fb = p?.socketFallback, until = fb?.until ? new Date(fb.until) : null;
    const sameHost = !p || !!p.account || hostOf(addressOf("responses")) === hostOf(p.responses || "");
    const effAuto = v === "auto" || (!v && d);
    if (effAuto && sameHost && until && until > Date.now()) {
      fbEl.textContent = fb.reason
        ? t("Using HTTP until {when} ({in}) · {reason}", { when: resetClock(until), in: untilText(until), reason: fb.reason })
        : t("Using HTTP until {when} ({in})", { when: resetClock(until), in: untilText(until) });
      fbEl.title = until.toLocaleString(intlLang());
      fbEl.hidden = false;
    } else {
      fbEl.textContent = "";
      fbEl.title = "";
      fbEl.hidden = true;
    }
  };
  pick.onclick = (e) => {
    e.stopPropagation();
    if (pick.classList.contains("open")) return closeProtoMenu();
    const d = def(), v = cur();
    const opts = [
      { v: "", name: labelOf(""), literalName: true, note: d ? "Use this provider's default: try WebSocket first, fall back to HTTP" : "Use this provider's default: HTTP only" },
      { v: "auto", name: "Auto", note: "Try WebSocket first, fall back to HTTP for a while after a failed handshake" },
      { v: "on", name: "Every turn", note: "Try WebSocket on every eligible turn, falling back to HTTP if it fails" },
      { v: "off", name: "Off", note: "HTTP only" },
    ];
    openProtoMenu(pick, opts, v, (next) => {
      if (next === v) return;
      draft.socket = next;
      paint();
      pick.dispatchEvent(new Event("change", { bubbles: true }));
    }, "WebSocket", "sess-menu", "left");
  };
  const box = el("div", "socket-box");
  box.append(pick, fbEl);
  const srow = field(t("WebSocket"), box);
  at.replaceWith(...srow);
  paint();
  show(() => {
    for (const e of srow) e.style.display = socketable() ? "" : "none";
    paint();
  });
  return socketable;
};
