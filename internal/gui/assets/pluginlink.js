// A plugin's sheet, opened from outside the Plugins page: a
// magpie://plugin?name=<package or github:owner/repo> link (the window
// comes up on Plugins with ?plugin=, importlink.go) or a plugin page's
// magpie.openPlugin(name) (pluginpages.js), where the sheet comes up over
// the page the reader is on. Also builds the shareable usemagpie.ai/p/…
// link and button on a plugin's detail sheet. It only opens the sheet: what
// the plugin is, who published it and its README, and Install for the
// reader to press. plugins.js imports this lazily, so it weighs nothing on
// the core. The sheet's risk mark (pluginRisk) comes with it.
import "./riskmark.js";

// a package's name as npm takes a new one, as plugin.NPMName: no
// version, path, git repository or URL
const NAME = /^(@[a-z0-9][a-z0-9._~-]*\/)?[a-z0-9][a-z0-9._~-]*$/;
export const packageName = (s) => typeof s === "string" && s.length <= 214 && NAME.test(s);

// a GitHub repository spec (github:owner/repo), as plugin.GitHubSpec: no
// ref, path traversal or .git suffix
const GITHUB = /^github:([A-Za-z0-9][A-Za-z0-9_.-]{0,38})\/([A-Za-z0-9_.-]{1,100})$/;
export const githubSpec = (s) => {
  if (typeof s !== "string" || s.length > 214) return false;
  const m = GITHUB.exec(s);
  return !!m && !m[1].includes("..") && !m[2].includes("..") && m[2] !== "." && m[2] !== ".." && !m[2].toLowerCase().endsWith(".git");
};
export const linkName = (s) => packageName(s) || githubSpec(s);

// canonical shareable spec for a plugin detail sheet: an npm package name
// or github:owner/repo (stripping any pinned #ref or github.com URL form);
// "" for local folders or non-GitHub git URLs
export function shareSpec(pkg) {
  if (typeof pkg !== "string") return "";
  if (packageName(pkg) || githubSpec(pkg)) return pkg;
  const s = pkg.split("#")[0];
  const m = /^(?:github:|(?:git\+)?(?:https?|ssh|git):\/\/(?:[^@/\s]+@)?(?:www\.|ssh\.)?github\.com(?::\d+(?=\/))?[/:])([^/#\s]+\/[^/#\s]+?)(?:\.git)?(?:\/.*)?$/i.exec(s)
    || /^([A-Za-z0-9][A-Za-z0-9_.-]{0,38}\/[A-Za-z0-9_.-]{1,100})$/.exec(s);
  const gh = m && "github:" + m[1].replace(/\.git$/i, "");
  return gh && githubSpec(gh) ? gh : "";
}

export function shareURL(pkg) {
  const s = shareSpec(pkg);
  if (!s) return "";
  return "https://usemagpie.ai/p/" + (s.startsWith("github:") ? "github/" + s.slice(7) : s);
}

const SHARE = "M8 3v7 M5.5 5.5 8 3 10.5 5.5 M3.5 9v4h9v-4";
export function shareButton(pkg) {
  const url = shareURL(pkg);
  if (!url) return null;
  const b = el("button", "pm-share");
  b.type = "button";
  b.dataset.url = url;
  const reset = () => {
    b.classList.remove("done");
    b.title = t("Copy a link that opens this plugin in magpie");
    b.replaceChildren(svg(SHARE, 12, 1.5), el("span", "", t("Share")));
  };
  reset();
  let timer = 0;
  b.onclick = async (ev) => {
    ev.stopPropagation();
    const ok = await copyQuietly(url) || copyByCommand(url);
    if (!ok) {
      status(t("Couldn't copy. Select it here and copy it yourself: {text}", { text: url }), "err");
      return;
    }
    status(t("Plugin link copied"), "ok");
    b.classList.remove("done");
    void b.offsetWidth;
    b.classList.add("done");
    b.title = t("Copied");
    b.replaceChildren(svg(CHECK, 12, 1.7), el("span", "", t("Copied")));
    clearTimeout(timer);
    timer = setTimeout(() => { if (b.isConnected) reset(); }, 1500);
  };
  return b;
}

const SHIELD = "M8 2.3 13 4v3.8c0 3-2.1 5.1-5 5.9-2.9-.8-5-2.9-5-5.9V4z M5.8 8l1.6 1.6 2.9-3";
function unlisted(pkg) {
  const w = el("p", "pm-note warn");
  w.append(svg(SHIELD, 12, 1.5), el("span", "", t("Opened from a link: magpie doesn't list {name}, and magpie doesn't review it. Read what it does before you install it.", { name: pkg })));
  return w;
}

// a plugin someone tagged on GitHub (l.github), from its repository
// (git) or from npm, as its author published it there from the repository
export function unofficial(l, git, topic) {
  const w = el("p", "pm-note warn");
  const from = git
    ? "Unofficial: {owner} tagged it {topic} on GitHub, and magpie doesn't review it. It is installed from the repository as it stands, and runs with your sign-in or your requests."
    : "Unofficial: {owner} tagged it {topic} on GitHub, and magpie doesn't review it. It is installed from npm, as its author published it from the repository, and runs with your sign-in or your requests.";
  w.append(svg(SHIELD, 12, 1.5), el("span", "", t(from, { owner: l.github.owner, topic })));
  return w;
}

// got is plugins.js's: it ensures mine and listings are loaded and gives
// [listings, waitTagged(), what npm said of each package, detail(l)]
export async function open(pkg, got) {
  // the window's own ?plugin=, which a reload doesn't open again; only in
  // the main window, not the panel
  if (pkg instanceof URLSearchParams) {
    const q = pkg;
    pkg = q.get("plugin");
    q.delete("plugin");
    history.replaceState(null, "", "?" + q);
    if (mode === "window") return open(pkg, got).catch(statusErr);
    return;
  }
  if (!linkName(pkg)) throw new Error(JSON.stringify(String(pkg).slice(0, 100)) + " is not an npm package's name or github:owner/repo");
  const [a, waitTagged, npm, detail] = await got();
  const gh = githubSpec(pkg) ? pkg.slice(7).toLowerCase() : "";
  const match = (list) => (list || []).find((x) => x.package === pkg || (gh && (x.package.toLowerCase() === pkg.toLowerCase() || x.github?.repo?.toLowerCase() === gh)));
  let l = match(a);
  if (l) return detail(l);
  l = match(await waitTagged());
  if (l) return detail(l);
  if (gh) {
    const repo = pkg.slice(7);
    const [owner, name] = repo.split("/");
    await detail({ package: pkg, name, npm: { publisher: owner, repository: "https://github.com/" + repo, weekly: 0 }, note: unlisted(pkg) });
    return;
  }
  if (!npm[pkg]?.version) {
    try { Object.assign(npm, (await api("plugins/npm?names=" + encodeURIComponent(pkg))).npm || {}); } catch {}
  }
  // one the market doesn't list: the sheet says nobody reviewed it
  await detail({ package: pkg, name: pkg, npm: npm[pkg], note: unlisted(pkg) });
}

// how often a page may open a sheet
const OPEN_MS = 1500;

// a plugin page's (or panel's) magpie.openPlugin, p its pluginpages.js
// record: only from one the reader is looking at, over no other dialog,
// and once each OPEN_MS, so a page can't keep throwing sheets up. A
// refused name spends the turn too.
export async function fromPage(p, m) {
  const seen = p.context ? !!p.frame?.isConnected && !!p.frame.offsetParent : view === p.entry.key && p.shown !== false;
  if (!seen || document.hidden) throw new Error("magpie.openPlugin: only a page the reader is looking at opens a plugin");
  const dlg = $("#modal");
  if (dlg && !dlg.hidden && !dlg.classList.contains("out") && !dlg.querySelector(".pm-detail")) throw new Error("magpie.openPlugin: a dialog is open");
  if (Date.now() - (p.opened || 0) < OPEN_MS) throw new Error("magpie.openPlugin: one each " + OPEN_MS / 1e3 + "s");
  if (!window.pluginOpen) throw new Error("magpie.openPlugin: the Plugins page is off");
  p.opened = Date.now();
  await window.pluginOpen(m.params?.name);
  return { opened: true };
}
