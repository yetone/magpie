// The Skydive page: ChatGPT's real-time use of this Mac, switched on and set.
//
// A page the skydive plugin adds to the window (kernel.js), its words in
// i18n.js beside this file. This file registers the page, before app.js;
// page.js, after app.js, is its code, page.css its look. The floating window
// that talks to ChatGPT is a page of its own (window.html).
//
// Only the Mac app's own window has it: boot.js says so (bootPrefs.skydive).
// Anywhere else (a browser's tab, Windows, Linux) the sidebar's button goes
// before anything reads the sidebar.
{
  const button = document.querySelector('#nav [data-view="skydive"]');
  if (!window.bootPrefs?.skydive) button?.remove();
  else {
    if (button) button.hidden = (window.bootPrefs.featuresOff || []).includes("skydive");
    magpie.plugin("skydive", (ctx) => {
      ctx.slots.add("page", {
        key: "skydive",
        title: "Skydive",
        html: `<div id="skyPage"></div>`,
        open() { return skydivePage.open(); },
        refresh() { return skydivePage.open(); },
        reload() { return skydivePage.open(); },
        relang() { skydivePage.relang(); },
        leave() { skydivePage.leave(); },
      });
    });
  }
}
