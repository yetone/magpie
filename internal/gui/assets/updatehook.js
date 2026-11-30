// The update webhook of a magpie in a container (Sunwuyuan on Discord):
// Watchtower's /v1/update, a Portainer or Dokploy redeploy webhook, or the
// user's own script, which pulls the new image and recreates the container.
// The version row's Update asks it (hookRow), and Settings › About folds its
// address and token under Advanced (drawHookFold). The page is told only
// the address's host and whether a token is set, never either value. app.js
// and updatesource.js import this in a container only, so it weighs nothing
// on the core.

// hookRow draws the version row of an update the webhook is asked for:
// u.hook says where it goes and how the last ask went
window.hookRow = function (r, u, sub, btn, check) {
  const h = u.hook, host = h.host, v = u.latest;
  const ask = (b) => {
    b.disabled = true;
    b.classList.add("busy");
    api(updatePath("update/install"), {}).then((n) => r.isConnected && renderUpdate(r, n), statusTErr);
  };
  sub.title = "";
  if (h.state === "sending") {
    sub.textContent += " · " + t("Asking {host} to update the container…", { host });
    // Watchtower answers once the container is new, which may be this one
    // gone: the row asks again each second till it answers or is gone (a
    // Check meanwhile moves the row's seq on, and this stops)
    const at = seqOf(r), on = () => r.isConnected && seqOf(r) === at;
    setTimeout(() => on() && api(updatePath("update")).then((n) => on() && renderUpdate(r, n), () => {}), 1000);
    btn(t("Update"), null, true);
    return;
  }
  if (h.state === "sent") {
    sub.textContent += " · " + t("{host} took it and updates the container to {v}", { host, v });
    btn(t("Check"), check);
    return;
  }
  if (h.state === "error") {
    sub.textContent += " · " + (h.code ? t("{host} answered {code}", { host, code: h.code })
      : h.timeout ? t("{host} didn't answer in 3 minutes; the update may still be under way there", { host })
      : t("Couldn't reach {host}: {detail}", { host, detail: h.detail || "" }));
    sub.classList.add("wraps");
    const b = btn(t("Try again"), () => ask(b));
    return;
  }
  sub.textContent += " · " + t("Update asks {host} to update the container", { host });
  const b = btn(t("Update"), () => ask(b));
};

// hookOpen: the fold was left open; hookEditing: the fields are out
let hookOpen = false, hookEditing = false;
window.drawHookFold = function (about, s) {
  about.parentNode.querySelector(":scope > .update-hook-fold")?.remove();
  const [fold, list] = advFold({ cls: "update-hook-fold", open: hookOpen || hookEditing, keep: (o) => { hookOpen = o; }, inner: "list prefs" });
  const r = el("div", "row pref update-hook-row");
  const who = el("div", "who"), val = el("div", "val");
  who.append(el("div", "name", t("Update webhook")));
  const sub = el("div", "sub", t("Update asks it to update this container, as Watchtower's /v1/update does"));
  who.append(sub);
  r.append(who, val);
  list.append(r);
  about.after(fold);
  const save = (body) => writingPrefs(api("settings/update-hook", body))
    .then((ns) => { prefs = ns; hookEditing = false; renderSettings(); status(t("Saved"), "ok", 1500); });
  if (hookEditing) {
    const addr = input("", "http://watchtower:8080/v1/update");
    addr.className = "words update-hook-input";
    addr.setAttribute("aria-label", t("Webhook address"));
    const tok = input("", t("Token (optional)"), "password");
    tok.className = "words update-hook-token";
    tok.setAttribute("aria-label", t("Token (optional)"));
    const ok = el("button", "text", t("Save"));
    ok.onclick = () => {
      const hook = addr.value.trim();
      if (!hook) return addr.focus(NO_SCROLL);
      save({ hook, token: tok.value.trim() }).catch((e) => { sub.textContent = t(e.message); sub.classList.add("err"); });
    };
    const cancel = el("button", "text", t("Cancel"));
    cancel.onclick = () => { hookEditing = false; drawHookFold(about, s); };
    for (const i of [addr, tok]) i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") ok.onclick(); else if (e.key === "Escape") cancel.onclick(); };
    val.append(addr, tok, cancel, ok);
    queueMicrotask(() => addr.isConnected && addr.focus(NO_SCROLL));
    return;
  }
  const edit = el("button", "text", t(s.updateHookHost ? "Change" : "Set up"));
  edit.onclick = () => { hookEditing = true; drawHookFold(about, s); };
  if (!s.updateHookHost) return val.append(edit);
  // MAGPIE_UPDATE_HOOK's, which one set here takes the place of
  if (s.updateHookEnv) sub.textContent = t("From MAGPIE_UPDATE_HOOK; one set here takes its place");
  val.append(el("code", "", s.updateHookHost + (s.updateHookTokenSet ? " · " + t("with a token") : "")), edit);
  if (s.updateHookEnv) return;
  const off = el("button", "text", t("Remove"));
  off.onclick = () => save({ hook: "" }).catch(statusTErr);
  val.append(off);
};
