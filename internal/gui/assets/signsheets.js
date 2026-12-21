// Sign-ins that ask one value before they start, and the proxy every
// sign-in goes through. app.js imports this when a sign-in starts or is
// asked for (signAsk), so it weighs nothing on the core.

// riskNoteOf
import "./riskmark.js";

// A Copilot account with data residency signs in at <name>.ghe.com (#723).
const GHE_HOST = /^(https?:\/\/)?[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.ghe\.com\/?$/i;

// A sign-in goes through its account's proxy (#1663); another can be
// picked. proxyShown hides the name and password. modelorder.js names
// proxies too, and imports this file for it.
window.proxyShown = function (u) {
  if (String(u || "").startsWith("@")) return savedProxyName(u);
  return String(u || "").replace(/^([a-z][a-z0-9+.-]*:\/\/)[^@/]*@/i, "$1");
};
window.proxyName = function (v) {
  return !v ? t("Global proxy") : v === "direct" ? t("Direct") : proxyShown(v);
};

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
    tt.append(el("span", "s", riskNoteOf(sub.agent)));
  } else tt.append(el("span", "n", t("Sign in to {name}", { name: sub.name })));
  window.signProxyRow(sub, tt);
  // Download Claude Code automatically (claudeapart.js), loaded for Claude's
  // sign-in only, so no other sheet waits on it
  if (sub.agent === "claude" && !sub.plugin) {
    const at = el("span");
    tt.append(at);
    import("./claudeapart.js").then(() => at.isConnected && at.replaceWith(window.claudeDlRow()), () => {});
  }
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
  window.signProxyRow(sub, tt);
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

// The proxy a sign-in goes through (#1663), picked and tested before it
// starts (YaCo on Discord: set the proxy, test it, then sign in) or while
// it waits. One that fails fails the sign-in: it never goes direct in the
// proxy's place (netproxy), and Direct is a pick, not a fallback.
const preStart = (f) => ["risk", "where", "site", "method"].includes(f.state);
// the proxy it goes through: the one picked, else as the server picks it
const signProxyOf = (f) => f.proxy ?? f.picked ?? signInProxyOf(f.agent, f.forUser);

// signInThrough: proxy v picked. Before the sign-in starts it is kept for
// the start; one under way starts again through it.
function signInThrough(sub, v) {
  const f = signing;
  if (preStart(f)) {
    signing = { ...f, picked: v, proxy: v, askProxy: false };
    return renderProviders();
  }
  // one for another computer stays one (YaCo on Discord)
  const o = { user: f?.forUser, proxy: v, linkOnly: f?.linkAsked };
  if (!sub.plugin) return startSignIn(sub.agent, true, f?.site, o); // which ends this one
  if (f?.id && signingOpen()) api("signin/" + f.id + "/cancel", {}).catch(() => {});
  startPluginSignIn(sub, f?.method, f?.inputs || {}, o);
}

// signInProxyChoices: global, none, the subscription's, its accounts', or
// typed; no global while the subscription has its own and accounts.
function signInProxyChoices(sub) {
  const p = providers?.providers?.find((x) => x.account?.agent === sub.agent);
  const own = (p?.proxy || "").trim();
  const me = String(signing.forUser || "").trim().toLowerCase();
  const others = (p?.account?.logins || []).some((l) => String(l.user || "").trim().toLowerCase() !== me);
  const opts = [];
  const seen = new Set(["", "direct"]);
  const add = (v, note) => {
    if (seen.has(v)) return;
    seen.add(v);
    opts.push({ v, name: proxyShown(v), literalName: true, note });
  };
  if (!own || own === "direct" || !others) opts.push({ v: "", name: "Global proxy", note: "Follows the proxy in Settings" });
  opts.push({ v: "direct", name: "Direct", note: "Through no proxy" });
  if (own) add(own, t("{name}'s proxy", { name: sub.name }));
  for (const [u, v] of Object.entries(p?.accountProxies || {})) add((v || "").trim(), t("{user}'s proxy", { user: u }));
  for (const x of savedProxyList()) add("@" + x.id, "");
  add(signProxyOf(signing), "");
  opts.push({ v: "\x01", name: "Custom…", note: "http://, https:// or socks5://" });
  return opts;
}

// signInProxyLink: the proxy the sign-in goes through, a link that picks
// another.
function signInProxyLink(sub) {
  const cur = signProxyOf(signing);
  const b = el("button", "link via", t("Proxy: {proxy}", { proxy: proxyName(cur) }));
  // the whole address too, which a narrow sheet cuts short
  b.title = proxyName(cur) + "\n" + t("The sign-in goes through this proxy, as the account's requests will. One picked here is kept as the account's.");
  menuOpener(b);
  b.onclick = (e) => {
    e.stopPropagation();
    const flow = signing;
    openProtoMenu(b, signInProxyChoices(sub), flow.askProxy ? "\x01" : cur, (v) => {
      if (signing !== flow) return;
      if (v === "\x01") { flow.askProxy = true; return renderProviders(); }
      if (v === cur && !flow.askProxy) return;
      signInThrough(sub, v);
    }, "Sign in through");
  };
  return b;
}

// signInProxyForm: a proxy typed in to sign in through.
function signInProxyForm(sub) {
  const flow = signing;
  const form = el("form", "callback-form proxy-ask");
  const label = t("Proxy");
  const inp = input(flow.customProxy || "", "http://127.0.0.1:7890");
  inp.setAttribute("aria-label", label);
  inp.autocomplete = "off";
  inp.onkeydown = (e) => e.stopPropagation();
  const go = el("button", "text primary", t(preStart(flow) ? "Use" : "Sign in through it"));
  go.type = "submit";
  go.disabled = !inp.value.trim();
  const login = proxyLoginRow(inp, (v) => { flow.customProxy = v; }, () => { go.disabled = !inp.value.trim(); });
  // the fields' keys stay out of the sheet's, as the address's are
  for (const f of login.querySelectorAll("input")) f.onkeydown = inp.onkeydown;
  const submit = (e) => {
    e.preventDefault();
    const v = (flow.customProxy || "").trim();
    if (signing !== flow || !v) return;
    signInThrough(sub, v);
  };
  form.onsubmit = submit;
  go.onclick = submit;
  form.append(inp, go, login);
  setTimeout(() => { if (inp.isConnected) inp.focus({ preventScroll: true }); });
  return form;
}

// the last Test: { agent, v, busy } while it runs, then { agent, v, out }
let signTest = null;
const signTestOf = (sub) => signTest?.agent === sub.agent && signTest.v === signProxyOf(signing) ? signTest : null;

// signTestBtn: the sign-in's proxy checked through it alone, as the
// sign-in will go
function signTestBtn(sub) {
  const mine = signTestOf(sub);
  const b = el("button", "link proxy-test", t(mine?.busy ? "Testing…" : "Test"));
  b.type = "button";
  b.disabled = !!mine?.busy;
  b.onclick = async (e) => {
    e.stopPropagation();
    const run = signTest = { agent: sub.agent, v: signProxyOf(signing), busy: true };
    renderProviders();
    let out;
    try {
      await import("./proxies.js");
      // a built-in's sign-in hosts are asked through it too
      out = await api("proxies/test", { choice: run.v, ...(sub.plugin ? {} : { agent: sub.agent, site: signing?.site || "" }) });
    } catch (err) { out = { ok: false, error: t(err.message) }; }
    if (signTest !== run) return;
    signTest = { agent: run.agent, v: run.v, out };
    if (signing?.agent === run.agent) renderProviders();
  };
  return b;
}

// signTestLine: what the Test found, for the proxy shown. A proxy that
// failed says the sign-in won't go direct in its place.
function signTestLine(sub) {
  const out = signTestOf(sub)?.out;
  if (!out) return null;
  let s = window.proxyCheckLine(out);
  if (out.direct && signTest.v !== "direct") s += " · " + t("Direct");
  if (!out.ok && !out.direct) s += ". " + t("The sign-in won't go direct in its place. Pick Direct to sign in without a proxy.");
  const line = el("span", "s proxy-check" + (out.ok ? "" : " why"), s);
  line.setAttribute("role", "status");
  return line;
}

// signProxyRow: the proxy link and its Test in acts, put in tt (already
// there when late), then the typed proxy's form and what the Test found
window.signProxyRow = function (sub, tt, acts = el("span", "acts"), late) {
  acts.append(signInProxyLink(sub), signTestBtn(sub));
  if (late) return;
  tt.append(acts);
  if (signing.askProxy) tt.append(signInProxyForm(sub));
  const line = signTestLine(sub);
  if (line) tt.append(line);
};

// cliGot: how far the download of the CLI a sign-in installs first is,
// under "Installing {cli}…" (tmr11235 on X: OpenCode is 113 MB, and the
// spinner alone read as stuck)
window.cliGot = function (tt, st) {
  const done = fmtBytes(st.installDone), total = fmtBytes(st.installTotal);
  tt.append(el("span", "s cli-got", st.installTotal > 0 ? t("{done} of {total} downloaded", { done, total }) : t("{done} downloaded", { done })));
};

// signingKept: a sign-in's site, way, account and proxy across updates
function signingKept() {
  return { site: signing.site, method: signing.method, inputs: signing.inputs, forUser: signing.forUser, picked: signing.picked, askProxy: signing.askProxy, customProxy: signing.customProxy, openError: signing.openError, linkOnly: signing.linkOnly, linkAsked: signing.linkAsked };
}

window.followSignInNow = async function (id) {
  while (signing?.id === id && signingOpen()) {
    await new Promise((r) => setTimeout(r, 800));
    let st;
    try { st = await api("signin/" + id); } catch (e) {
      // magpie has no such sign-in any more (its 404 is plain text): it
      // restarted, or another sign-in to the same subscription took its
      // place. Asking again would spin forever (Bjing on Discord).
      if (e.status != 404 || signing?.id != id) continue;
      signing = { ...signing, state: "failed", error: t("magpie stopped waiting for this sign-in: it restarted, or another sign-in to this subscription took its place. Try again.") };
      return renderProviders();
    }
    if (signing?.id !== id) continue;
    if (st.state === "waiting" || st.state === "installing") {
      // the CLI it needed is in: now the vendor's page can open
      if (signing.state === "installing" && st.state === "waiting" && st.url && !st.opened && !signing.linkOnly) {
        signInPage(st.url, id);
      }
      if (signing.state !== st.state || signing.url !== st.url || signing.code !== st.code || signing.installDone !== st.installDone) {
        signing = { ...st, ...signingKept(), callbackURL: signing.callbackURL, callbackSubmitting: signing.callbackSubmitting, callbackSubmitted: signing.callbackSubmitted, callbackError: signing.callbackError };
        renderProviders();
        copyCodeOnce();
      }
      continue;
    }
    if (st.state === "done") return signedIn(st);
    // a failed one keeps its site and way, for Try again
    signing = st.state === "canceled" ? null : { ...st, ...signingKept() };
    renderProviders();
  }
};
