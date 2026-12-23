// A provider of a key's Errors and Streaming menus and Thinking switch in its
// editor's Advanced, drawn before the anchor app.js leaves for them. Errors
// (ne9ko9 on Discord): magpie handles them (asked again, the next provider
// tried, said as the agent's API says it), or they pass through as the
// vendor sent them, asked once. Streaming (Jacknam23118929 on X): off,
// every reply is asked whole and magpie streams it to an agent that asked
// for a stream, for a relay whose streams hang. Thinking (mx_albert on
// Discord; provider.ReplayReasoning): a conversation's earlier thinking goes
// back to a Chat server magpie doesn't know to want it. app.js imports this
// when the editor draws the rows, so it weighs nothing on the core.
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
  // was saved, and an editor opened and left alone has nothing to discard.
  // Three modes (#10980): Default (follow request), Stream only (upgrade
  // non-streaming to SSE and gather back to JSON), Whole replies only (ask
  // whole and stream to agents, for relays whose streams hang).
  const STREAM = [["", "Default"], ["only", "Stream only"], ["off", "Whole replies only"]];
  const curStream = () => {
    const off = d.streamOff ?? !!p?.streamOff;
    const only = d.streamOnly ?? !!p?.streamOnly;
    return STREAM[off ? 2 : only ? 1 : 0];
  };
  const sb = el("button", "sess-pick stream-off stream-mode");
  sb.type = "button";
  sb.setAttribute("aria-haspopup", "menu");
  sb.setAttribute("aria-expanded", "false");
  sb.replaceChildren(el("span", "", t(curStream()[1])), svg(CHEV, 11, 1.6));
  sb.onclick = (e) => {
    e.stopPropagation();
    if (sb.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(sb, STREAM.map(([v, name]) => ({ v, name })), curStream()[0], (v) => {
      d.streamOff = v === "off";
      d.streamOnly = v === "only";
      sb.firstChild.textContent = t(curStream()[1]);
    }, "Streaming", "sess-menu");
  };
  at.before(...field(t("Errors"), b), ...field(t("Streaming"), sb, t("Stream only: non-streaming requests are asked streamed and gathered back into JSON. Whole replies only: every reply is asked whole and streamed to the agent.")));
  // only a Chat address is sent it, so it shows once there is one, followed
  // as it is typed or its API picked; on the draft only once changed, as above
  const [tk, cb] = tick(t("Send earlier thinking back to the model"), d.replayReasoning ?? !!p?.replayReasoning);
  tk.classList.add("replay-thinking");
  cb.onchange = () => { d.replayReasoning = cb.checked; };
  const row = field(t("Thinking"), tk, t("For a model on your own server, such as Qwen on llama.cpp, that stops thinking after its first tool call. DeepSeek, and Kimi's own API, get it either way."));
  // it is about the models: under that heading once advgroups.js has sorted
  // the rows (it sorts this one there itself when it comes after)
  const box = at.parentNode, heads = [...box.querySelectorAll(":scope > .adv-head")], i = heads.findIndex((h) => h.textContent === t("Models"));
  for (const e of row) box.insertBefore(e, i < 0 ? at : heads[i + 1] || null);
  const paint = () => { for (const e of row) e.style.display = (d.chat ?? p?.chat ?? "").trim() ? "" : "none"; };
  paint();
  for (const on of ["input", "click"]) box.closest(".editor")?.addEventListener(on, paint);
};
