// A key's pencil, Change key (#1869): its new value pasted in place of
// the masked one, Enter posting keys/replace, Escape leaving it. Moved out
// of app.js, which imports this when the pencil (or a double-click on the
// row) is first used, so it weighs nothing on the core.
//
// Under it, when the provider reads balances (p.keyBalanceAuth), an
// Advanced fold with the key's own account's User ID and access token
// (Kylin_Cloud on X: one relay, keys of two accounts, both showing one
// account's balance, the provider's token being that account's). They
// are posted to keys/balance and read in place of the provider's for this
// key's balance (provider/key_balance_auth.go); a saved token is never
// sent back, only that there is one. Changed by few, so folded, open
// when the key has them.
//
// Likewise, when the provider is on Volcengine Ark (p.keyAccessKey) and
// has more than one key, a fold with the AccessKey ID and Secret of the
// key's own account (HeavenZhi on X: Ark keys of several accounts in one
// provider, every key showing the plan of the account whose access key
// the provider has). Posted to keys/accesskey; the key's plan is read
// with them, on a card of its own (provider/key_access_key.go). A key
// without one keeps the provider's.
//
// And on Baidu Qianfan's Token Plan Personal (p.qianfanPlan), with more
// than one key, a fold that takes the Baidu Cloud console sign-in of the
// key's own account (enocxzlw on X: two accounts' keys in one provider,
// its one sign-in showing one account's usage), pasted as the provider's
// is in its Token Plan usage field. Posted to qianfan/{id}/session with
// the key's ref; its plan is read with it, on a card of its own
// (provider/qianfan_plan.go). A key without one keeps the provider's.
//
// And on the Qwen AI platform's Token Plan (p.qianwenPlan, Alibaba Cloud
// Bailian's in Beijing too), with more than one key, a fold that signs in
// to the platform as the key's own account (cxzlw on Discord: like
// Qianfan's), approved in the browser as the provider's is. Started at
// qianwen/{id}/signin?ref= the key's id; its plan is read with it, on a
// card of its own (provider/qianwen_plan.go).
window.keyEdit = (row, p, k, name) => {
  if (row.querySelector(".key-value-in")) return;
  row.querySelector(".key-note")?.remove();
  const i = input("", t("Paste the key's new value"), "password");
  i.className = "rename-in key-value-in";
  let over = false;
  let ni = null;
  const done = async (save) => {
    if (over) return;
    over = true;
    const nextKey = i.value.trim();
    const nextName = ni ? ni.value.trim() : (k.name || "").trim();
    const nameChanged = !!ni && nextName !== (k.name || "").trim();
    if (!save || (!nextKey && !nameChanged)) {
      renderProviders();
      return;
    }
    if (nextKey && !nameChanged) {
      accountAction("keys/replace", { id: p.id, ref: k.id, key: nextKey }, t("{key} now uses its new value", { key: keyShown(k) }));
      return;
    }
    if (!nextKey && nameChanged) {
      accountAction("keys/rename", { id: p.id, ref: k.id, name: nextName });
      return;
    }
    // rename first while ref is still k.id; ReplaceKey keeps the new name
    try {
      await api("keys/rename", { id: p.id, ref: k.id, name: nextName });
    } catch (e) {
      statusErr(e);
      renderProviders();
      return;
    }
    accountAction("keys/replace", { id: p.id, ref: k.id, key: nextKey }, t("{key} now uses its new value", { key: nextName || k.masked }));
  };
  const adv = p.keyBalanceAuth ? balanceAuth(p, k, () => done(false))
    : p.keyAccessKey && ((p.keyList || []).length > 1 || k.accessKey) ? accessKey(p, k, () => done(false))
    : p.qianfanPlan && ((p.keyList || []).length > 1 || k.qianfan) ? qianfanSignIn(p, k, () => done(false))
    : p.qianwenPlan && ((p.keyList || []).length > 1 || k.qianwen) ? qianwenKeySignIn(p, k) : null;
  // also let the pencil edit the key's note/name beside rotating the key
  // (marovole on X); keep a named row that also opens a tall Advanced fold
  // compact so narrow viewports don't wrap the fold off-screen
  if (!adv || !k.name) {
    ni = input(k.name || "", t("Name (optional), e.g. Team"));
    ni.className = "rename-in key-name-in";
    ni.setAttribute("aria-label", t("Rename"));
  }
  const onKey = (ev) => { ev.stopPropagation(); if (ev.key === "Enter") done(true); else if (ev.key === "Escape") done(false); };
  i.onkeydown = onKey;
  if (ni) ni.onkeydown = onKey;
  // focus going into the fold leaves the box open, and so does a press on
  // its bookmarklet, which WebKit doesn't focus and a drag needs: the
  // focus comes back to the key's field when it ends
  let held = false;
  const back = () => {
    if (!held) return;
    held = false;
    if (i.isConnected && document.activeElement !== ni && !adv.contains(document.activeElement)) i.focus(NO_SCROLL);
  };
  adv?.addEventListener("mousedown", (e) => {
    if (!e.target.closest("a.bookmarklet")) return;
    held = true;
    document.addEventListener("mouseup", back, { once: true, capture: true });
  });
  adv?.addEventListener("dragend", back);
  const keepOpen = (t) => t === i || (ni && t === ni) || (adv && (held || adv.contains(t)));
  const onBlur = (ev) => keepOpen(ev.relatedTarget) || done(!!i.value.trim() || (!!ni && ni.value.trim() !== (k.name || "").trim()));
  i.onblur = onBlur;
  if (ni) ni.onblur = onBlur;
  const shown = row.querySelector(".plan.mono");
  if (shown) shown.replaceWith(i);
  else name.after(i);
  if (ni) i.after(ni);
  if (adv) row.append(adv);
  i.focus(NO_SCROLL);
};

function balanceAuth(p, k, cancel) {
  const a = k.balanceAuth, who = keyShown(k);
  const [box, inner] = advFold({ cls: "key-bal-auth", editor: true, open: !!a });
  const user = input(a?.user || "", t("User ID"));
  user.inputMode = "numeric";
  user.setAttribute("aria-label", t("User ID"));
  const tok = input("", t(a ? "Access token saved" : "Access token"), "password");
  tok.setAttribute("aria-label", t("Access token"));
  tok.title = t("The access token of the account this key belongs to, from the site's personal settings: this key's balance is read with it");
  const save = el("button", "text primary", t("Save"));
  const go = () => {
    if (!tok.value.trim() && !a) return tok.focus(NO_SCROLL);
    save.classList.add("busy");
    accountAction("keys/balance", { id: p.id, ref: k.id, token: tok.value, user: user.value }, t("{key}'s balance is read with its own access token", { key: who }));
  };
  save.onclick = go;
  for (const f of [user, tok]) f.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") go(); else if (e.key === "Escape") cancel(); };
  inner.append(user, tok, save);
  if (a) {
    const rm = el("button", "text quiet", t("Remove"));
    rm.onclick = () => accountAction("keys/balance", { id: p.id, ref: k.id, clear: true }, t("{key}'s balance is read as the provider's", { key: who }));
    inner.append(rm);
  }
  // a click on the fold's summary or buttons keeps the focus where it is,
  // so the key's box doesn't close under it; its fields take it
  box.onmousedown = (e) => e.target.closest("input") || e.preventDefault();
  return box;
}

function accessKey(p, k, cancel) {
  const a = k.accessKey, who = keyShown(k);
  const [box, inner] = advFold({ cls: "key-access-key", editor: true, open: !!a });
  const id = input(a?.id || "", t("AccessKey ID"));
  id.setAttribute("aria-label", t("AccessKey ID"));
  id.spellcheck = false;
  const sec = input("", t(a ? "Secret Access Key saved" : "Secret Access Key"), "password");
  sec.setAttribute("aria-label", t("Secret Access Key"));
  sec.title = t("The access key of the Volcengine account this key belongs to: this key's plan usage is read with it");
  const save = el("button", "text primary", t("Save"));
  const go = () => {
    if (!id.value.trim()) return id.focus(NO_SCROLL);
    if (!sec.value.trim() && (!a || id.value.trim() !== a.id)) return sec.focus(NO_SCROLL);
    save.classList.add("busy");
    accountAction("keys/accesskey", { id: p.id, ref: k.id, accessKeyID: id.value, secret: sec.value }, t("{key}'s plan is read with its own access key", { key: who }));
  };
  save.onclick = go;
  for (const f of [id, sec]) f.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") go(); else if (e.key === "Escape") cancel(); };
  inner.append(id, sec, save);
  if (a) {
    const rm = el("button", "text quiet", t("Remove"));
    rm.onclick = () => accountAction("keys/accesskey", { id: p.id, ref: k.id, clear: true }, t("{key}'s plan is read with the provider's access key", { key: who }));
    inner.append(rm);
  }
  // as in balanceAuth: a click on the fold keeps the key's box open
  box.onmousedown = (e) => e.target.closest("input") || e.preventDefault();
  return box;
}

function qianfanSignIn(p, k, cancel) {
  const a = k.qianfan, who = keyShown(k), route = "qianfan/" + encodeURIComponent(p.id);
  const [box, inner] = advFold({ cls: "key-qianfan", editor: true, open: !!a });
  const rm = () => {
    const b = el("button", "text quiet", t("Remove"));
    b.onclick = () => accountAction(route + "/signout", { ref: k.id }, t("{key}'s plan is read with the provider's console sign-in", { key: who }));
    return b;
  };
  if (a && !a.ended) inner.append(el("span", "state", t("Signed in to the Baidu Cloud console")), rm());
  else {
    // the provider's own steps and why (qianfanplan.js, which the editor
    // has loaded), for the account this key belongs to: the bookmarklet is
    // dragged to the bookmarks bar from here as from there
    const fill = () => {
      const steps = qianfanSteps({ ...p.qianfanPlan, signedIn: false }, p.id, a?.ended, {
        ref: k.id, paste: t("This key's account's console sign-in"), cancel,
        ok: t("{key}'s plan is read with its own console sign-in", { key: who }),
      });
      steps.querySelector("input").title = t("Sign in to the Baidu Cloud console as the account this key belongs to, run the bookmarklet there and paste what it copied: this key's plan usage is read with it");
      inner.append(steps, el("div", "hint", qianfanWhy()));
      if (a) inner.append(rm());
    };
    if (window.qianfanSteps) fill();
    else import("./qianfanplan.js").then(fill, () => {});
  }
  // as in balanceAuth: a click on the fold keeps the key's box open; the
  // bookmarklet takes the press, or it couldn't be dragged (keyEdit keeps
  // the box open through it)
  box.onmousedown = (e) => e.target.closest("input, a.bookmarklet") || e.preventDefault();
  return box;
}

function qianwenKeySignIn(p, k) {
  const a = k.qianwen, who = keyShown(k);
  const [box, inner] = advFold({ cls: "key-qianwen", editor: true, open: !!a });
  const fill = () => {
    inner.replaceChildren();
    if (a) {
      const rm = el("button", "text quiet", t("Remove"));
      rm.onclick = () => accountAction("qianwen/" + encodeURIComponent(p.id) + "/signout", { ref: k.id }, t("{key}'s plan is read with the provider's sign-in", { key: who }));
      inner.append(el("span", "state", a.who ? t("Signed in as {user}", { user: a.who }) : t("Signed in")), rm);
      return;
    }
    if (window.qianwenPending?.(p.id, k.id)) {
      const stop = el("button", "text", t("Cancel"));
      stop.onclick = () => { qianwenCancel(p.id, k.id); fill(); };
      inner.append(el("span", "state", t("Approve the sign-in in your browser…")), stop);
      return;
    }
    const go = el("button", "link", t("Sign in to the Qwen AI platform ↗"));
    go.title = t("Sign in as the account this key belongs to: this key's plan usage is read with it");
    go.onclick = async () => {
      go.disabled = true;
      try {
        // ended without signing in (Cancel, a failure): the fold again
        await qianwenSignIn(p.id, (r) => r?.state !== "done" && box.isConnected && fill(), k.id);
        fill();
      } catch (e) {
        go.disabled = false;
        statusErr(e);
      }
    };
    inner.append(go);
  };
  if (window.qianwenSignIn) fill();
  else import("./qianwenplan.js").then(fill, () => {});
  // as in balanceAuth: a click on the fold keeps the key's box open
  box.onmousedown = (e) => e.preventDefault();
  return box;
}
