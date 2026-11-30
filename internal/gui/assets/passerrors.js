// A provider of a key's Errors menu and Streaming switch in its editor's
// Advanced, drawn before the anchor app.js leaves for them. Errors
// (ne9ko9 on Discord): magpie handles them (asked again, the next provider
// tried, said as the agent's API says it), or they pass through as the
// vendor sent them, asked once. Streaming (Jacknam23118929 on X): off,
// every reply is asked whole and magpie streams it to an agent that asked
// for a stream, for a relay whose streams hang. app.js imports this when
// the editor draws the rows, so it weighs nothing on the core.
window.passErrorsRows = function rows(at, d, p) {
  const ERR = [["", "magpie handles"], ["pass", "Pass through"]];
  const now = () => ERR[d.passErrors ? 1 : 0];
  const b = el("button", "sess-pick pass-errors");
  b.type = "button";
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  b.replaceChildren(el("span", "", t(now()[1])), svg(CHEV, 11, 1.6));
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, ERR.map(([v, name]) => ({ v, name })), now()[0], (v) => {
      d.passErrors = v === "pass";
      b.firstChild.textContent = t(now()[1]);
    }, "Errors", "sess-menu");
  };
  // on the draft only once changed: a Save that leaves it out keeps what
  // was saved, and an editor opened and left alone has nothing to discard
  const [stk, scb] = tick(t("Ask the provider to stream replies"), !(d.streamOff ?? !!p?.streamOff));
  stk.classList.add("stream-off");
  scb.onchange = () => { d.streamOff = !scb.checked; };
  at.before(...field(t("Errors"), b), ...field(t("Streaming"), stk, t("Off: each reply is asked for whole, and magpie streams it to the agent. For a relay whose streams hang.")));
};
