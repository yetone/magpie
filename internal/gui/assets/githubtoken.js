// Settings › Network and sharing › GitHub token: the token requests to
// GitHub's API carry, masked, and whether it is set here, GITHUB_TOKEN's /
// GH_TOKEN's, or refused. app.js imports this when Settings is drawn, so it
// weighs nothing on the core.

let githubTokenErr = "", githubTokenDraft = "";

window.renderGitHubToken = function renderGitHubToken(s) {
  const box = $("#githubList");
  box.replaceChildren();
  const r = el("div", "row pref github-token");
  const who = el("div", "who");
  const sub = el("div", "sub");
  who.append(el("div", "name", t("GitHub token")), sub);
  const val = el("div", "val");
  r.append(who, val);
  box.append(r);
  const set = (token) => writingPrefs(api("settings/github-token", { token }))
    .then((ns) => { prefs = ns; githubTokenErr = githubTokenDraft = ""; renderSettings(); status(t("Saved"), "ok", 1500); })
    .catch((e) => { githubTokenErr = t(e.message); statusTErr(e); renderSettings(); });
  const why = t("The library checks skills for updates with it: GitHub allows 5,000 requests an hour with a token, 60 without. It also installs skills from private repositories it can read; for public ones it needs no scopes.");
  if (s.githubTokenFrom === "settings") {
    sub.textContent = sub.title = s.githubTokenRefused ? t("GitHub refused this token: it may have expired or been revoked. Requests go without one (60 an hour) until it is replaced.") : why;
    sub.classList.toggle("err", !!s.githubTokenRefused);
    const x = el("button", "text", t("Remove"));
    x.onclick = () => set("");
    val.append(el("code", "", s.githubTokenMask || ""), x);
    return;
  }
  sub.textContent = githubTokenErr || (s.githubTokenFrom
    ? t("Using {env} from the environment ({mask}); a token set here comes first.", { env: s.githubTokenFrom, mask: s.githubTokenMask || "" }) + " " + why
    : why);
  if (githubTokenErr) sub.classList.add("err");
  sub.title = sub.textContent;
  const i = input(githubTokenDraft, "ghp_… / github_pat_…", "password");
  i.className = "words github-token-input";
  i.setAttribute("aria-label", t("GitHub token"));
  const save = el("button", "text", t("Save"));
  save.onclick = () => { const v = i.value.trim(); if (!v) return i.focus(); set(v); };
  i.oninput = () => { githubTokenDraft = i.value; };
  i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") save.onclick(); };
  const get = el("button", "link", t("Create one ↗"));
  get.onclick = () => api("open", { url: "https://github.com/settings/tokens/new?description=magpie" }).catch(() => {});
  val.append(i, get, save);
};
