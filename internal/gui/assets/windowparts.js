// The window's page comes without the scripts of the Library's and Routing's
// pages, the two largest it has but for its own: panel_page.go serves them as
// type="late", each in its place, and adds this one after them. Their pages
// are here all the same, empty (magpie.later): in the sidebar's order, by the
// name and with the tabs they have. The scripts are read as a page of theirs
// is first opened, or a button that opens one is pressed; the plugin's own
// page then takes the empty one's place (kernel.js) and is shown, its script
// having run. A window that opens on one of them has its script in the
// page's own order, as if it had never been late.
//
// The stylesheets that only one page wears (pageStyles) are links of
// rel="late", and come the same way: a page is shown once its own is here.
(() => {
  const { late, styles, read } = window.lateParts;
  const LIBRARY = ["plugins/library/library.css", "plugins/library/artifacts.js", "plugins/library/client.js"];
  const ROUTING = ["plugins/routing/routing.css", "plugins/routing/client.js"];
  const PAGES = {
    artifacts: LIBRARY, library: LIBRARY, routing: ROUTING, groups: ROUTING, gallery: ROUTING,
    sessions: ["plugins/sessions/sessions.css"], masking: ["plugins/redact/redact.css"], skydive: ["plugins/skydive/page.css"],
  };
  const isStyle = (f) => f.endsWith(".css");
  const tags = (files) => (files || []).flatMap((f) => late('script[type="late"], link[rel="late"]', f));
  const kept = (k) => { try { return localStorage.getItem(k) || ""; } catch { return ""; } };
  const list = (s) => String(s || "").split(",").map((x) => x.trim()).filter(Boolean);

  magpie.later("library", { key: "artifacts", title: "Artifacts" });
  magpie.later("library", {
    key: "library",
    title: "Library",
    // those it showed last time (libTabs), for the sidebar's list of them
    tabs() {
      const few = !!gatewayMode || kept("magpie.libAgentless") === "1";
      const off = few ? [] : list(kept("magpie.libUntaken")), hide = list(window.bootPrefs?.pluginConfig?.library?.hide);
      const all = libTabs(few).filter(([id]) => !off.includes(id)), shown = all.filter(([id]) => !hide.includes(id));
      return shown.length ? shown : all.slice(0, 1);
    },
  });
  // the button that hides the accounts is one of three app.js keeps alike,
  // from its start on: this one is put into the page once that is there
  magpie.later("routing", {
    key: "routing",
    title: "Routing",
    html: `<button class="text rt-mask" id="rtMask" aria-pressed="false" data-tt="Mask the accounts on every page — email addresses, account names, and the names and addresses you gave providers — for a screenshot to share"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9.9 4.2A10.4 10.4 0 0 1 12 4c6.5 0 10 8 10 8a17.6 17.6 0 0 1-2.2 3.2M6.6 6.6C3.9 8.4 2 12 2 12s3.5 8 10 8a9.7 9.7 0 0 0 5.4-1.6M9.9 9.9a3 3 0 0 0 4.2 4.2M2 2l20 20"/></svg><span data-t>Hide accounts</span></button>`,
  });
  magpie.later("routing", { key: "groups", title: "Routing groups" });
  magpie.later("routing", { key: "gallery", title: "Group gallery", under: "groups", loads: "providers" });

  // the page the window opens on (start.js), or a link's that one of them reads
  const asks = new URLSearchParams(location.search);
  const first = new Set(tags(PAGES[asks.get("view") || kept("magpie.lastView")]));
  if (asks.get("libshared")) for (const tag of tags(LIBRARY)) first.add(tag);
  if (asks.get("newgroup") || asks.get("shared")) for (const tag of tags(ROUTING)) first.add(tag);
  for (const tag of first) {
    // its stylesheet comes in while the scripts run; show() waits for it
    if (tag.localName === "link") { styles(tag.getAttribute("href").split("?")[0]).catch(() => {}); continue; }
    document.write(tag.outerHTML.replace(' type="late"', ""));
    tag.remove();
  }

  // load: these scripts run and their pages drawn; v, the page they are for
  const load = async (files, v) => {
    if (!tags(files).length) return;
    const mask = $("#rtMask");
    window.pageComing = v;
    try {
      const css = Promise.all(files.filter(isStyle).map(styles));
      await Promise.all([css, (async () => { for (const f of files) if (!isStyle(f)) await read(f); })()]);
      // a page's script draws it once the window's own have all run
      if (document.readyState === "loading") await new Promise((ok) => document.addEventListener("DOMContentLoaded", ok, { once: true }));
    } finally {
      window.pageComing = "";
    }
    const made = $("#rtMask");
    if (mask && made !== mask) made?.replaceWith(mask);
  };
  document.addEventListener("pointerdown", (e) => {
    if (e.button === 0) load(PAGES[e.target.closest?.("[data-view]")?.dataset.view]).catch(() => {});
  }, true);

  // What other pages ask of Routing's script, till it has put its own there
  for (const name of ["openRoute", "newGroupWith", "routingOpenGroup", "routingGroupsFor", "routingAddMember"]) {
    const ask = window[name] = async (...args) => {
      try {
        await load(ROUTING, /Group(With)?$/.test(name) ? "groups" : "");
        if (window[name] === ask) throw new Error(t("This page stopped working"));
      } catch (err) {
        statusErr(err);
        return null;
      }
      return window[name](...args);
    };
  }
  // the groups read, for the settings' search (finder.js)
  window.routingRead = async () => { await load(ROUTING); await window.groupsRead; };

  const start = magpie.start;
  magpie.start = () => {
    magpie.start = start;
    // Plugins › Built-in › Library's Sections, the script's own (sectionsLink)
    const ask = featWho.library = async (line, f, who) => {
      if (!f.on || f.broken || !f.schema?.properties?.hide) return;
      try { await load(LIBRARY); } catch { return; }
      if (featWho.library === ask) return;
      const own = document.createElement("div");
      featWho.library(own, f, who);
      line.prepend(...own.childNodes);
      if (!line.parentNode && line.childNodes.length) who.append(line);
    };
    const page = window.show;
    let asked = 0;
    window.show = (v) => {
      const my = ++asked, files = PAGES[magpie.replacing?.(v) || v];
      window.comingView = "";
      if (!tags(files).length) return page(v);
      window.comingView = v; // leaveGone() judges it, not the page left
      const jump = jumpNext;
      jumpNext = false;
      return load(files, v).then(() => {
        if (my !== asked) return false; // another page was asked for since
        window.comingView = "";
        jumpNext = jump;
        return page(v);
      }, (err) => {
        statusErr(err);
        if (my === asked) { window.comingView = ""; leaveGone(); }
        return false;
      });
    };
    start();
  };
})();
