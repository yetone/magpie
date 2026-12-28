// The hover hint beside Switch {agent}'s account automatically (the owner,
// 11-11): how magpie switches the agent's account, and why that is the
// agent's own use of the account. It says what is sent and by whom, and
// promises nothing about bans: what an account may be used for is the
// vendor's call. Its lines rest out of sight in the accounts list, and
// settingshints.js shows them in its card. Only where the switch moves the
// sign-in: under the gateway it moves Claude Code's requests instead.
// app.js imports this when it draws the switch, so the core doesn't
// carry it, nor the switch itself (autoSwitchBox).

// autoSwitchTip puts the hint's lines in box and its mark after the
// switch's name in head, for p's agent (Codex or Claude Code)
window.autoSwitchTip = function (box, head, p) {
  const m = p.signInMoves;
  if (!m || !(m.mode === "moves" || m.mode === "kept" && !m.routed) || box.querySelector(":scope > .hint")) return;
  const codex = p.account?.agent === "codex";
  const lines = codex
    ? [t("When the account runs low, magpie signs Codex in to your next account, as codex login does. Sessions already open keep their account until they are restarted."),
      t("Requests still come from Codex itself. Use only accounts that are yours: sharing one is against OpenAI's terms.")]
    : [t("When the account runs low, magpie signs Claude Code in to your next account, as /login does. Sessions already open keep their account until they are restarted."),
      t("Requests still go from Claude Code straight to Anthropic, unchanged. Use only accounts that are yours: sharing one is against Anthropic's terms.")];
  box.classList.add("hint-row");
  box.append(...lines.map((s) => el("p", "hint", s)));
  const mark = el("span", "as-tip");
  mark.setAttribute("aria-hidden", "true"); // a screen reader reads the lines
  mark.append(svg(INFO_I, 13, 1.6));
  // a press on it is not one on the switch's label
  mark.onclick = (e) => e.preventDefault();
  head.querySelector(".as-name")?.after(mark);
};

// signInMovesLine is how magpie moves the agent's sign-in, said under the
// switch while it is on (provider.SignInMovesOf)
function signInMovesLine(p, agent) {
  const m = p.signInMoves;
  if (!m) return "";
  if (m.mode === "gateway") return gatewayMovesLine(agent);
  if (m.mode !== "moves") return "";
  const on = m.soonest
    ? m.share >= 100
      ? t("When the account {agent} is signed in to is used up, magpie signs it in to the ticked account with room whose weekly allowance resets soonest.", { agent })
      : t("When the account {agent} is signed in to reaches {share}%, magpie signs it in to the ticked account with room whose weekly allowance resets soonest.", { agent, share: m.share })
    : m.share >= 100
    ? t("When the account {agent} is signed in to is used up, magpie signs it in to the next ticked account with room.", { agent })
    : t("When the account {agent} is signed in to reaches {share}%, magpie signs it in to the next ticked account with room.", { agent, share: m.share });
  return on + (locale === "zh" || locale === "zh-TW" || locale === "ja" ? "" : " ") + (m.back ? t("It goes back to the first once that has room again.") : t("It stays on that one till it runs low too."));
}

// nextAccountRow is which account the switch goes to under Only switch its
// sign-in: the next in order, or the one whose week resets soonest, whose
// rest is lost first (nidhogg1024 on X). Only with two or more it could go
// to; with one there is nothing to choose.
function nextAccountRow(a, p, ls) {
  const now = p.switchNext || "";
  if (!now && ls.filter((l) => !l.active && l.on && !l.lapsed && !l.accessOnly && !l.pi).length < 2) return null;
  const opts = [{ v: "", name: "In order" }, { v: "soonest", name: "Soonest weekly reset" }];
  const pick = el("button", "sess-pick next-by" + (now ? " set" : ""));
  pick.type = "button";
  pick.title = t("Next account");
  pick.dataset.value = now;
  menuOf(pick);
  pick.append(el("span", "", t(opts.find((o) => o.v === now)?.name || now)), svg(CHEV, 11, 1.6));
  pick.onclick = (e) => {
    e.stopPropagation();
    if (pick.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(pick, opts, now, (v) => {
      if (v !== now) accountAction("provider/switchnext", { id: p.id, switchNext: v }, t("Saved"));
    }, "Next account", "sess-menu");
  };
  const row = el("div", "as-keep");
  row.append(el("span", "", t("Next account")), pick);
  return row;
}

// autoSwitchBox is Switch {agent}'s account automatically for a's accounts
// ls on provider p, kept the account the agent stays signed in to while it
// is off: the switch, the line on how the sign-in moves, or the account to
// stay on. Under Only switch its sign-in, the switch turns its automatic
// switching on and off instead: Codex's (#8542), and Claude Code's, which
// was held on there, so a user who wanted one account used up first was
// moved to the next anyway (xiaoyumuxi on Discord).
window.autoSwitchBox = function (a, p, ls, kept) {
  const autoOnly = !!p.switchOnly;
  const box = el("div", "auto-switch"), on = autoOnly ? p.autoSwitch !== false : !p.keepLogin;
  const head = el("label", "as-head");
  const name = el("span", "as-name", t("Switch {agent}'s account automatically", { agent: a.agentName }));
  const sw = libSwitch("use-credits", on, name.textContent);
  head.append(name, sw);
  box.append(head);
  let keepAs = kept;
  const post = (keepLogin) => {
    const body = { id: p.id, keepLogin };
    if (keepLogin && keepAs) body.keepLoginAs = keepAs;
    accountAction("provider/keeplogin", body, !keepLogin ? t("magpie moves {agent} to an account with room again", { agent: a.agentName })
      : keepAs ? t("{agent} stays signed in to {user}", { agent: a.agentName, user: shownText(p, keepAs) }) : t("{agent} stays signed in to the first account", { agent: a.agentName }));
  };
  sw.onclick = () => {
    sw.disabled = true;
    if (autoOnly) accountAction("provider/autoswitch", { id: p.id, autoSwitch: !on }, t("Saved"));
    else post(on);
  };
  if (on) {
    const say = signInMovesLine(p, a.agentName);
    if (say) box.append(el("div", "sign-in-moves", say));
    const next = autoOnly && nextAccountRow(a, p, ls);
    if (next) box.append(next);
  } else if (!autoOnly) {
    const opts = [{ v: "", name: t("the first account"), note: "", literalName: true }];
    for (const l of ls) if (!l.lapsed && !l.accessOnly && !l.pi) opts.push({ v: l.user, name: shownText(p, l.user), note: "", literalName: true });
    const as = el("button", "sess-pick keep-as" + (keepAs ? " set" : ""));
    as.type = "button";
    as.title = t("The account {agent} stays signed in to", { agent: a.agentName });
    as.dataset.value = keepAs;
    menuOf(as);
    as.append(el("span", "", keepAs ? shownText(p, keepAs) : t("the first account")), svg(CHEV, 11, 1.6));
    as.onclick = (e) => {
      e.stopPropagation();
      if (as.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(as, opts, keepAs, (v) => {
        if (v === keepAs) return;
        keepAs = v;
        as.dataset.value = v;
        as.classList.toggle("set", !!v);
        as.firstChild.textContent = v ? shownText(p, v) : t("the first account");
        post(true);
      }, "Account to stay signed in to", "sess-menu");
    };
    const keepRow = el("div", "as-keep");
    keepRow.append(el("span", "", t("Keep {agent} signed in to", { agent: a.agentName })), as);
    box.append(keepRow);
  }
  autoSwitchTip(box, head, p);
  return box;
};
