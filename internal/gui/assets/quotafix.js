// A card whose plan's usage is told only to a web sign-in, one click from
// its notice (@Mon01759765219 on X: the tray panel's 「需要登录千问 AI
// 平台」 could not be clicked, and only the editor's small link signed in).
// app.js's quotaFixAt imports this for a card whose error may be one:
// the Usage page's card gets the button beside its words, and the tray
// panel's, full or Minimal, its words turned into the button, so the card
// keeps its size. A Qwen AI platform plan's sign-in starts at once, the
// one the editor's link starts (qianwenplan.js), and the card is read
// again when it ends: a card read with a key's own sign-in
// (q.signInKey) signs that key in. A Baidu Cloud console's or a StepFun
// sign-in is brought by a bookmarklet and pasted in the editor, so those
// open the provider's editor, in the main window from the panel.
const QWEN = /^(this plan's usage is told only to a sign-in on|signed out of) the Qwen AI platform/;
const BROUGHT = /^signed out of the Baidu Cloud console|^signed out of StepFun|sign in to StepFun in the provider's settings$/;

// quotaFix makes e, the notice of q, the way to its sign-in: on the Usage
// page (page) a button after its words, before its refresh; in the
// panel e itself, its words and lines as they were, a button to the
// keyboard and to a screen reader as well
window.quotaFix = (q, e, page) => {
  const id = q.provider, err = q.error || "";
  if (!e.isConnected) return;
  const qwen = id && QWEN.test(err);
  if (!qwen && !(id && BROUGHT.test(err))) {
    // the Usage page's card: the access key its plan needs (#1821), or
    // the vendor's page for a balance it tells no key (seeAt)
    const key = q.needsAccessKey && id;
    if (!page || !(key || q.seeAt)) return;
    const go = el("button", "quota-fix", t(key ? "Open settings" : "Open the console ↗"));
    go.type = "button";
    go.onclick = (ev) => { ev.stopPropagation(); key ? openProvider(id, { advanced: true }) : api("open", { url: q.seeAt }).catch(() => {}); };
    return void at(e, go);
  }
  const b = page ? el("button", "quota-fix", t(qwen ? "Sign in" : "Open settings")) : e;
  if (page) b.type = "button";
  else {
    b.classList.add("pq-fix");
    b.setAttribute("role", "button");
    b.tabIndex = 0;
    b.onkeydown = (ev) => {
      if (ev.key !== "Enter" && ev.key !== " ") return;
      ev.preventDefault();
      b.click();
    };
  }
  b.title = qwen ? t("Sign in to the Qwen AI platform ↗") : t("Open settings");
  const busy = (on) => page ? (b.disabled = on) : b.setAttribute("aria-disabled", on);
  const wait = () => { busy(true); b.textContent = t("Approve the sign-in in your browser…"); };
  if (qwen && window.qianwenPending?.(id, q.signInKey)) wait();
  b.onclick = async (ev) => {
    ev.stopPropagation();
    if (b.getAttribute("aria-disabled") === "true") return;
    if (!qwen) return void (mode === "window" ? openProvider(id) : api("window/main?view=providers&edit=" + encodeURIComponent(id), {}).catch(statusErr));
    busy(true);
    try {
      await import("./qianwenplan.js");
      // read again when it ends: signed in, the windows; else the notice
      await qianwenSignIn(id, () => quotaRefresh(q).click(), q.signInKey);
      wait();
    } catch (err) {
      busy(false);
      statusErr(err);
    }
  };
  if (page) at(e, b);
};

// at puts the Usage page's button b after its notice's words, before its
// refresh
const at = (e, b) => {
  e.insertBefore(b, e.querySelector(".quota-refresh"));
  b.before(" ");
};

// quotaPlugin puts the link to the community plugin that serves window w
// another way (QuotaWindow.Plugin, its words pluginSays) on the window's
// second line, quota's reset line: the plugin on the Plugins page while
// it isn't installed, its sign-in while it isn't signed in, and nothing
// once it is, nor while the providers list can't be read (dalek on
// Discord asked how to spend Mistral's Vibe month: the Mistral Vibe
// plugin is how).
window.quotaPlugin = async (w, quota) => {
  if (!providers) {
    prefetchProviders();
    await Promise.resolve(providersEarly?.read || loadProviders.first).catch(() => {});
  }
  const ps = providers || providersEarly?.got;
  if (!ps || !quota.isConnected) return;
  const p = ps.plugins?.find((x) => x.pid === w.plugin);
  if (p?.signedIn) return;
  let r = quota.querySelector(".quota-reset");
  if (!r) quota.append(r = el("div", "quota-reset"));
  const b = el("button", "quota-fix", t(w.pluginSays));
  b.type = "button";
  b.onclick = (ev) => { ev.stopPropagation(); p ? pluginSignIn(p.id, ev) : openPlugins(w.plugin); };
  r.append(b);
};
