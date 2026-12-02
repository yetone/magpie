// Sign-ins that ask one value before they start. app.js imports this only
// when one is asked for (signAsk), so it weighs nothing on the core.

// Copilot's enterprise on GHE.com: its host, asked before its sign-in starts
window.copilotGHESheet = function () {
  const box = el("div", "signing copilot-ghe");
  const tt = el("span", "tt");
  box.append(tt);
  const flow = signing;
  const label = t("Your enterprise on GHE.com");
  tt.append(el("span", "n", label),
    el("span", "s", t("The address you sign in to GitHub at, like acme.ghe.com. An account on github.com doesn't need it.")));
  const form = el("form", "callback-form");
  const inp = input(flow.host || "", "acme.ghe.com");
  inp.setAttribute("aria-label", label);
  const go = el("button", "text primary", t("Sign in"));
  go.type = "submit";
  go.disabled = !GHE_HOST.test(inp.value.trim());
  const why = el("span", "s why", "");
  inp.oninput = () => { flow.host = inp.value; go.disabled = !GHE_HOST.test(inp.value.trim()); why.textContent = ""; };
  const submit = (e) => {
    e.preventDefault();
    if (signing !== flow) return;
    const host = inp.value.trim().replace(/^https?:\/\//i, "").replace(/\/$/, "").toLowerCase();
    if (!GHE_HOST.test(host)) { why.textContent = t("Type your enterprise's <name>.ghe.com"); return; }
    startSignIn("copilot", true, host);
  };
  form.onsubmit = submit;
  go.onclick = submit;
  form.append(inp, go);
  tt.append(form, why);
  const close = el("button", "text", t("Cancel"));
  close.onclick = cancelSignIn;
  const back = el("button", "text", "github.com");
  back.title = t("Sign in on github.com instead");
  back.onclick = () => startSignIn("copilot", true);
  box.append(close, back);
  setTimeout(() => { if (inp.isConnected) inp.focus({ preventScroll: true }); });
  return box;
};

// a Claude account from the token `claude setup-token` prints (sfss5362 on
// X; claude_setup_token.go)
window.claudeTokenSheet = function () {
  const box = el("div", "signing claude-token");
  const tt = el("span", "tt");
  box.append(tt);
  const flow = signing;
  const label = t("Add a Claude account by setup-token");
  tt.append(el("span", "n", label),
    el("span", "s", t("Paste the token {cmd} printed. magpie gives it to Claude Code for this account's requests only; Claude Code itself stays signed in as it is.", { cmd: "claude setup-token" })),
    el("span", "s", t("A setup-token can't tell its email or allowance: the account is named by the token, and its allowance shows once a reply tells it.")));
  const form = el("form", "callback-form");
  const inp = input(flow.token || "", "sk-ant-oat01-…", "password");
  inp.setAttribute("aria-label", label);
  const go = el("button", "text primary", t("Add"));
  go.type = "submit";
  go.disabled = !inp.value.trim() || !!flow.busy;
  const why = el("span", "s why", flow.error || "");
  inp.oninput = () => { flow.token = inp.value; go.disabled = !inp.value.trim(); why.textContent = ""; };
  const submit = async (e) => {
    e.preventDefault();
    if (signing !== flow || flow.busy || !inp.value.trim()) return;
    flow.busy = true;
    go.disabled = true;
    try {
      const r = await api("signin/claude-token", { token: inp.value });
      if (signing !== flow) return;
      await signedIn({ agent: "claude", user: r.user, token: true });
    } catch (err) {
      if (signing !== flow) return;
      flow.busy = false;
      flow.error = err.message;
      renderProviders();
    }
  };
  form.onsubmit = submit;
  go.onclick = submit;
  form.append(inp, go);
  tt.append(form, why);
  const close = el("button", "text", t("Cancel"));
  close.onclick = cancelSignIn;
  box.append(close);
  setTimeout(() => { if (inp.isConnected) inp.focus({ preventScroll: true }); });
  return box;
};

// siteChoices: the sites a subscription's sign-in offers: a moved one's
// those its plugin has a way for (an older plugin has no Z.ai China), the
// built-in's those it signs in to itself
function siteChoices(sub) {
  if (!sub.plugin || !sub.moved) return (sub.sites || []).filter(([id]) => id !== "zai_cn");
  return (sub.sites || []).filter(([, label, , word]) => sub.plugin.methods.some((m) => (m.label || "").includes(word || label)));
}

// Before anything opens (startSignIn): a subscription's ban warning, or, for
// the Add sheet's Claude and ChatGPT, where it is signed in, this computer or
// another (0xYaCo on X)
window.chooseSheet = function (sub) {
  const box = el("div", "signing");
  const tt = el("span", "tt");
  const risk = signing.state === "risk";
  if (risk) {
    box.append(el("span", "mark", "!"));
    tt.append(el("span", "n", t("{name} accounts can be suspended", { name: sub.name })));
    if (sub.hint) tt.append(el("span", "s", t(sub.hint)));
    tt.append(el("span", "s", t(sub.riskNote || AGY_RISK)));
  } else tt.append(el("span", "n", t("Sign in to {name}", { name: sub.name })));
  box.append(tt);
  const go = el("button", "text primary", t(risk ? "Sign in anyway" : "Sign in on this computer"));
  const o = { user: signing.forUser, proxy: signing.picked };
  go.onclick = () => startSignIn(sub.agent, true, undefined, o);
  const close = el("button", "text", t("Cancel"));
  close.onclick = cancelSignIn;
  const away = awayWay(sub, "text");
  const imp = sub.importable && risk;
  // its buttons go under the words once they're more than two
  if (away || imp) box.classList.add("choose");
  box.append(close);
  if (imp) {
    const b = el("button", "text", importSay(sub.agent).instead || t("Import instead…"));
    b.title = importSay(sub.agent).from;
    b.onclick = () => startImport(sub.agent);
    box.append(b);
  }
  if (away) box.append(away);
  box.append(go);
  return box;
};

// ZCode's sites, asked before its sign-in starts (startSignIn)
window.siteSheet = function (sub) {
  const box = el("div", "signing");
  const tt = el("span", "tt");
  // ZCode: a Z.ai account or a BigModel (智谱) one, a team's seat included
  tt.append(el("span", "n", t("Where is your {name} account?", { name: sub.name })),
    el("span", "s", t("Sign in where your GLM Coding Plan was bought, a team's plan too: z.ai, or bigmodel.cn for Zhipu.")));
  box.classList.add("site-pick");
  box.append(tt);
  const close = el("button", "text", t("Cancel"));
  close.onclick = cancelSignIn;
  box.append(close);
  const sites = el("div", "sites");
  const flow = signing;
  for (const [id, label, host] of siteChoices(sub)) {
    const b = el("button", "text primary", t(label));
    b.dataset.site = id;
    b.title = host;
    b.onclick = () => startSignIn(sub.agent, true, id, { user: flow.forUser, proxy: flow.picked });
    sites.append(b);
  }
  box.append(sites);
  // a plugin's other ways, after the sites: ZCode's app's own sign-in
  // (Jinyu: use the account ZCode is signed in to), its API key
  if (sub.plugin && sub.moved) {
    const labels = sub.sites.map(([, label, , word]) => word || label);
    const ways = el("div", "ways");
    sub.plugin.methods.forEach((m, i) => {
      if (labels.some((l) => (m.label || "").includes(l))) return;
      const b = el("button", "link", inLang(m.labels, t(m.label || (m.type === "api" ? "API key" : "Browser"))));
      b.dataset.method = String(i);
      b.onclick = () => startPluginSignIn(sub, i, {}, { user: flow.forUser, proxy: flow.picked });
      ways.append(b);
    });
    if (ways.childElementCount) box.append(ways);
  }
  return box;
};
