// The dot on Plugins in the sidebar. app.js imports this at start, so the
// core doesn't carry it (core_budget_test.go). It says two things:
// - a plugin's update waits for the reader (someone else's plugin, or one
//   pinned; the community's update by themselves): Installed under Plugins
//   reads "1 update" in its count's place (navSubs, pluginUpdates);
// - a plugin partner Discover hasn't shown yet, whose plugin the reader
//   doesn't have (yetone: 插件有新的赞助商上线的时候…在侧边栏有一个小点):
//   Discover under Plugins gets the dot too, and the page's own Discover
//   tab where there is no sidebar (app.css). Discover showing them ends it
//   (pluginpartners.js, provider.NoticePartners).
// One dot, its title naming both.

let fresh = [];
let ups = "";
const navBtn = () => mode === "window" && document.querySelector('#nav button[data-view="plugins"]');
const said = () => (fresh.length ? t("New in Partners: {names}", { names: fresh.map((pa) => pa.name).join(", ") }) : "");

// draw the dot from what is known; app.js calls it when /api/providers
// comes, pluginpartners.js when Discover has shown the partners
window.pluginPartnerDot = () => {
  const was = fresh.map((pa) => pa.id).join();
  fresh = ((providers || providersEarly?.got)?.pluginPartners || []).filter((pa) => pa.new && partnerShown(pa));
  const b = navBtn();
  if (b) {
    const title = [ups, said()].filter(Boolean).join("\n");
    b.classList.toggle("has-dot", !!title);
    if (title) b.title = title;
    else b.removeAttribute("title");
  }
  document.getElementById("view-plugins")?.classList.toggle("partner-new", fresh.length > 0);
  if (fresh.map((pa) => pa.id).join() !== was) {
    navSubsAt = "";
    navSubs();
  }
};

// the updates waiting, read again on focus, every 15 minutes and when
// plugins.js has changed what is installed
window.renderPluginDot = async () => {
  if (!navBtn()) return;
  const u = await api("plugins/updates").catch(() => null);
  const n = u?.waiting?.length || 0;
  if (pluginUpdates !== n) {
    pluginUpdates = n;
    navSubs();
  }
  ups = n ? t(n === 1 ? "An update for {name} is out" : "Updates for {n} plugins are out", { n, name: u.waiting[0].package }) : "";
  pluginPartnerDot();
};

// Discover under Plugins in the sidebar (navSubs): the dot, saying who
window.navSubNew = (b, s) => {
  if (b.dataset.seg !== "discover" || !b.closest("#view-plugins") || !fresh.length) return;
  s.title = said();
  s.append(el("i", "nav-new"));
};

renderPluginDot();
pluginPartnerDot();
window.addEventListener("focus", () => renderPluginDot());
setInterval(() => renderPluginDot(), 15 * 60 * 1000);
