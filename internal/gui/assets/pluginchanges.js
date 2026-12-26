// What each version of a community plugin changed (plugins#1736), from the
// plugins repo's changes.json through /api/plugins/changes: an update's
// "What's new" in its row on Installed, the versions after the one
// installed, and every version under Changelog on a plugin's page; both
// folded. Loaded when the Plugins page has an update to say or opens a
// plugin (plugins.js), not with the core. Nothing known shows nothing: a
// folder plugin, a package the file doesn't name, a read that failed.
(() => {
  const ISSUES = "https://github.com/magpie-community/plugins/issues/";
  const got = new Map(); // package → its entries, newest first
  const asked = new Map(); // package → the answer coming, or come
  const open = new Set(); // the rows whose What's new the reader opened
  const md = import("./pluginmd.js").catch(() => {});
  const fine = (c) => c && typeof c.version === "string" && typeof c.text === "string" && c.text.trim();
  // "#1613" and "plugins#1613" were filed in the plugins repo; another
  // repo's "owner/repo#12", a link's text and code are left as they are
  const linked = (s) => s.replace(/(^|[^\w/[#&`])((?:plugins)?#(\d+))\b/g, (_, a, ref, n) => `${a}[${ref}](${ISSUES}${n})`);
  const day = (d) => /^\d{4}-\d{2}-\d{2}$/.test(d || "") ? new Date(d + "T12:00:00").toLocaleDateString(intlLang(), { year: "numeric", month: "short", day: "numeric" }) : "";
  const entry = (c) => {
    const li = el("div", "pm-chg");
    // public words out of the plugins' repository: a name in them is who
    // reported it, not an account of this user's that is called the same
    // (chen on Discord)
    li.dataset.noPii = "";
    const h = el("div", "pm-chg-h");
    h.append(el("span", "pm-ver", "v" + c.version));
    const d = day(c.date);
    if (d) h.append(el("span", "pm-chg-day", d));
    li.append(h, window.pluginMarkdown ? pluginMarkdown(linked(c.text)) : el("div", "pm-md", c.text));
    return li;
  };
  const fold = (label, l, pkg) => {
    const [d, body] = advFold({ cls: "pm-chgs", open: pkg && open.has(pkg), keep: pkg && ((o) => (o ? open.add(pkg) : open.delete(pkg))), inner: "pm-chgl", label });
    body.append(...l.map(entry));
    return d;
  };
  window.pmChanges = {
    // asks for the packages not asked about yet, all in one; true once a
    // package has entries it didn't have when asked (the page draws again)
    async ask(names) {
      const had = names.filter((n) => got.get(n)?.length);
      const want = names.filter((n) => !asked.has(n));
      if (want.length) {
        const r = api("plugins/changes?names=" + encodeURIComponent(want.join(","))).then((r) => r?.changes || {}, () => ({}));
        for (const n of want) {
          asked.set(n, r.then((ch) => {
            const l = Array.isArray(ch[n]) ? ch[n].filter(fine) : [];
            got.set(n, l);
            // none, or none yet: the repo may say more in a minute
            if (!l.length) setTimeout(() => asked.delete(n), 60e3);
          }));
        }
      }
      await Promise.all([md, ...names.map((n) => asked.get(n))]);
      return names.some((n) => !had.includes(n) && got.get(n)?.length);
    },
    // an update's: the versions after the one installed, up to the one out
    fold(pkg, have, latest, newer) {
      const l = (got.get(pkg) || []).filter((c) => newer(c.version, have) && !newer(c.version, latest));
      return l.length ? fold(t("What's new"), l, pkg) : null;
    },
    // a plugin's page: what every version it has notes for changed
    history(pkg, box) {
      this.ask([pkg]).then(() => {
        const l = got.get(pkg) || [];
        if (l.length && box.isConnected) box.replaceChildren(fold(t("Changelog"), l));
      });
    },
  };
})();
